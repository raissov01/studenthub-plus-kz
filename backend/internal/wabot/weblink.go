package wabot

// The one-time link that opens a browser session on the account bound to a WhatsApp number, so the student can connect
// Platonus on the site (docs/WA_SIGNUP.md). 256-bit random token, stored only as an HMAC, 10 minutes, single use,
// bound to the account and to the chat it was given to. The password is typed on the site, never in WhatsApp.
//
// The token alone never signs anyone in: an attacker could send their own link to a victim, who would then connect their
// Platonus to the attacker's account (login CSRF). So the page first shows whose account it is (peek, nothing spent),
// and «continue» makes the bot send an 8-digit confirmation code to the account's own chat; the token is spent only
// together with that code, which only the owner of the chat sees.

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

var (
	// WebLinkTTL is how long a Platonus link works.
	WebLinkTTL = 10 * time.Minute
	// LinkCodeTTL: the confirmation code sent to the chat.
	LinkCodeTTL = 5 * time.Minute
	// LinkCodeMaxAttempts: wrong codes after which the link is burned.
	LinkCodeMaxAttempts = 5
	// LinkResendAfter / LinkMaxSends: how often and how many times one link may ask the bot for a code.
	LinkResendAfter = time.Minute
	LinkMaxSends    = 3
)

var (
	errLinkInvalid   = errors.New("wabot: link unknown, used, expired or no longer bound")
	errLinkCodeWrong = errors.New("wabot: link confirmation code missing, wrong or expired")
	errLinkWait      = errors.New("wabot: a confirmation code was sent just now")
)

var reLinkToken = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

func newLinkToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// IssueWebLink replaces the account's open links with a new one for the account's current chat. Issuing is serialized
// per account (the users row is locked), so two parallel requests leave exactly one valid link.
func IssueWebLink(ctx context.Context, s Settings, userID int64, chat string) (string, time.Time, error) {
	tok, err := newLinkToken()
	if err != nil {
		return "", time.Time{}, err
	}
	exp := Now().Add(WebLinkTTL)
	h := s.Hash("chat", chat)
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		var locked int64
		if err := tx.QueryRow(ctx, `select id from users where id = $1 and deleted_at is null for no key update`, userID).Scan(&locked); err != nil {
			return err
		}
		var linked int
		if err := tx.QueryRow(ctx, `select 1 from wa_links where user_id = $1 and chat_hash = $2 for share`, userID, h).Scan(&linked); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `delete from wa_web_links where user_id = $1 or expires_at < $2::timestamptz - interval '1 day'`, userID, Now()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `delete from wa_outbox where private_user_id = $1 and delivery_kind = 'link_code'`, userID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `insert into wa_web_links (token_hash, user_id, chat_hash, expires_at) values ($1, $2, $3, $4)`,
			s.Hash("weblink", tok), userID, h, exp)
		return err
	})
	return tok, exp, err
}

type linkRow struct {
	uid      int64
	chatHash []byte
	codeHash []byte
	codeExp  *time.Time
	attempts int
	sends    int
	sentAt   *time.Time
}

// openLink reads the live row of the token (nil when unknown, used or expired); lock: take the row for update.
func openLink(ctx context.Context, tx pgx.Tx, s Settings, token string, lock bool) (*linkRow, error) {
	if !reLinkToken.MatchString(token) {
		return nil, nil
	}
	q := `select user_id, chat_hash, code_hash, code_expires_at, code_attempts, code_sends, code_sent_at from wa_web_links
		where token_hash = $1 and used_at is null and expires_at > $2`
	if lock {
		q += ` for update`
	}
	var r linkRow
	err := tx.QueryRow(ctx, q, s.Hash("weblink", token), Now()).Scan(&r.uid, &r.chatHash, &r.codeHash, &r.codeExp, &r.attempts, &r.sends, &r.sentAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &r, err
}

// linkOwner is the account of the link while it may still sign in this way and its chat is still bound; nil otherwise.
func linkOwner(ctx context.Context, tx pgx.Tx, r *linkRow) (*auth.User, string, error) {
	u, err := auth.ScanUser(tx.QueryRow(ctx, `select `+auth.UserColumns+` from users
		where id = $1 and deleted_at is null and consent_at is not null and role::text in ('student','ambassador')
		and exists(select 1 from wa_links l where l.user_id = $1 and l.chat_hash = $2)`, r.uid, r.chatHash))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	var enc string
	if err := tx.QueryRow(ctx, `select chat_enc from wa_links where user_id = $1`, r.uid).Scan(&enc); err != nil {
		return nil, "", err
	}
	return u, enc, nil
}

// LinkInfo is what the page shows before anything is spent: whose account the link opens.
type LinkInfo struct {
	UserID int64
	Name   string
	Tail   string // the last two digits of the bound number
}

// PeekWebLink describes the link without spending it.
func PeekWebLink(ctx context.Context, s Settings, token string) (LinkInfo, error) {
	var info LinkInfo
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		r, err := openLink(ctx, tx, s, token, false)
		if err != nil || r == nil {
			return err
		}
		u, enc, err := linkOwner(ctx, tx, r)
		if err != nil || u == nil {
			return err
		}
		info.UserID = u.ID
		if u.Name != nil {
			info.Name = *u.Name
		}
		if chat, err := s.Open(u.ID, enc); err == nil {
			d := strings.TrimSuffix(chat, privateSuffix)
			if len(d) >= 2 {
				info.Tail = d[len(d)-2:]
			}
		}
		return nil
	})
	if err != nil {
		return LinkInfo{}, err
	}
	if info.UserID == 0 {
		return LinkInfo{}, errLinkInvalid
	}
	return info, nil
}

func (s Settings) linkCodeHash(tokenHash []byte, code string) []byte {
	return s.Hash("linkcode", hex.EncodeToString(tokenHash)+"\x00"+code)
}

func linkCodeText(lang, code string) string {
	min := int(LinkCodeTTL.Minutes())
	return tr(lang, fmt.Sprintf("SIVA: Platonus қосуды растау коды *%s*. %d минут жарамды. Бұл кодты тек өзіңіз ашқан SIVA бетіне енгізіңіз, ешкімге айтпаңыз және жібермеңіз. Егер сізге басқа адам сілтеме жіберіп, осы кодты сұраса, бұл алаяқтық: елемеңіз.", code, min),
		fmt.Sprintf("SIVA: код подтверждения подключения Platonus *%s*. Действует %d минут. Вводите его только на странице SIVA, которую открыли сами, никому не называйте и не пересылайте. Если вам прислали чужую ссылку и просят этот код, это обман: игнорируйте.", code, min),
		fmt.Sprintf("SIVA: Platonus connection confirmation code *%s*. Valid for %d minutes. Enter it only on the SIVA page you opened yourself; never share or forward it. If someone sent you a link and asks for this code, it is a scam: ignore it.", code, min))
}

// SendLinkCode makes the bot send the confirmation code to the link's own chat. Nothing is spent; resends are limited.
func SendLinkCode(ctx context.Context, s Settings, token string) error {
	code, err := newLoginCode()
	if err != nil {
		return err
	}
	var wait bool
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		r, err := openLink(ctx, tx, s, token, true)
		if err != nil {
			return err
		}
		if r == nil {
			return errLinkInvalid
		}
		u, _, err := linkOwner(ctx, tx, r)
		if err != nil {
			return err
		}
		if u == nil {
			return errLinkInvalid
		}
		if r.sends >= LinkMaxSends || r.sentAt != nil && Now().Sub(*r.sentAt) < LinkResendAfter {
			wait = true
			return nil
		}
		th := s.Hash("weblink", token)
		if _, err := tx.Exec(ctx, `update wa_web_links set code_hash = $2, code_expires_at = $3, code_attempts = 0, code_sent_at = $4, code_sends = code_sends + 1
			where token_hash = $1`, th, s.linkCodeHash(th, code), Now().Add(LinkCodeTTL), Now()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `delete from wa_outbox where private_user_id = $1 and delivery_kind = 'link_code'`, u.ID); err != nil {
			return err
		}
		sealed, err := s.Seal(u.ID, linkCodeText(u.Lang, code))
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `insert into wa_outbox (chat_enc, body, delivery_kind, private_user_id, private_chat_hash)
			select l.chat_enc, $3, 'link_code', l.user_id, l.chat_hash from wa_links l where l.user_id = $1 and l.chat_hash = $2 for key share of l`,
			u.ID, r.chatHash, sealed)
		return err
	})
	if err != nil {
		return err
	}
	if wait {
		return errLinkWait
	}
	return nil
}

// ConsumeWebLink spends the token together with the confirmation code (one locked row: of two parallel requests exactly
// one wins) and returns the account. A wrong code counts against the link, which burns after LinkCodeMaxAttempts.
func ConsumeWebLink(ctx context.Context, s Settings, token, code string) (*auth.User, error) {
	if !reLinkToken.MatchString(token) {
		return nil, errLinkInvalid
	}
	var u *auth.User
	var outcome error
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		r, err := openLink(ctx, tx, s, token, true)
		if err != nil {
			return err
		}
		if r == nil {
			outcome = errLinkInvalid
			return nil
		}
		th := s.Hash("weblink", token)
		if r.codeHash == nil || r.codeExp == nil || !Now().Before(*r.codeExp) || r.attempts >= LinkCodeMaxAttempts || len(code) != LoginCodeLen {
			outcome = errLinkCodeWrong
			return nil
		}
		if !hmac.Equal(r.codeHash, s.linkCodeHash(th, code)) {
			_, err := tx.Exec(ctx, `update wa_web_links set code_attempts = code_attempts + 1,
				used_at = case when code_attempts + 1 >= $2 then $3::timestamptz else null end where token_hash = $1`, th, LinkCodeMaxAttempts, Now())
			outcome = errLinkCodeWrong
			return err
		}
		if _, err := tx.Exec(ctx, `update wa_web_links set used_at = $2 where token_hash = $1 and used_at is null`, th, Now()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `delete from wa_outbox where private_user_id = $1 and delivery_kind = 'link_code'`, r.uid); err != nil {
			return err
		}
		owner, _, err := linkOwner(ctx, tx, r)
		if err != nil {
			return err
		}
		if owner == nil {
			outcome = errLinkInvalid
			return nil
		}
		u = owner
		return nil
	})
	if err != nil {
		return nil, err
	}
	if outcome != nil || u == nil {
		if outcome == nil {
			outcome = errLinkInvalid
		}
		return nil, outcome
	}
	return u, nil
}
