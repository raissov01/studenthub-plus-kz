package wabot

// The one-time link that opens a browser session on the account bound to a WhatsApp number, so the student can connect
// Platonus on the site (docs/WA_SIGNUP.md). 256-bit random token, stored only as an HMAC, 10 minutes, single use,
// bound to the account and to the chat it was given to. The password is typed on the site, never in WhatsApp.

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

// WebLinkTTL is how long a Platonus link works.
var WebLinkTTL = 10 * time.Minute

var errLinkInvalid = errors.New("wabot: link unknown, used, expired or no longer bound")

var reLinkToken = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

func newLinkToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// IssueWebLink replaces the account's open links with a new one for the account's current chat.
func IssueWebLink(ctx context.Context, s Settings, userID int64, chat string) (string, time.Time, error) {
	tok, err := newLinkToken()
	if err != nil {
		return "", time.Time{}, err
	}
	exp := Now().Add(WebLinkTTL)
	h := s.Hash("chat", chat)
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		var linked int
		if err := tx.QueryRow(ctx, `select 1 from wa_links where user_id = $1 and chat_hash = $2 for share`, userID, h).Scan(&linked); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `delete from wa_web_links where user_id = $1 or expires_at < $2::timestamptz - interval '1 day'`, userID, Now()); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `insert into wa_web_links (token_hash, user_id, chat_hash, expires_at) values ($1, $2, $3, $4)`,
			s.Hash("weblink", tok), userID, h, exp)
		return err
	})
	return tok, exp, err
}

// ConsumeWebLink uses the token up (one atomic UPDATE: of two parallel requests exactly one wins) and returns the
// account when the token was valid and the chat is still bound to that account. The token is spent either way.
func ConsumeWebLink(ctx context.Context, s Settings, token string) (*auth.User, error) {
	if !reLinkToken.MatchString(token) {
		return nil, errLinkInvalid
	}
	var u *auth.User
	good := false
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var uid int64
		var chatHash []byte
		err := tx.QueryRow(ctx, `update wa_web_links set used_at = $2
			where token_hash = $1 and used_at is null and expires_at > $2 returning user_id, chat_hash`, s.Hash("weblink", token), Now()).Scan(&uid, &chatHash)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		u, err = auth.ScanUser(tx.QueryRow(ctx, `select `+auth.UserColumns+` from users
			where id = $1 and deleted_at is null and consent_at is not null and role::text in ('student','ambassador')
			and exists(select 1 from wa_links l where l.user_id = $1 and l.chat_hash = $2)`, uid, chatHash))
		if errors.Is(err, pgx.ErrNoRows) {
			u = nil
			return nil // spent, but the account or the binding is gone
		}
		good = err == nil
		return err
	})
	if err != nil {
		return nil, err
	}
	if !good || u == nil {
		return nil, errLinkInvalid
	}
	return u, nil
}
