package wabot

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

var (
	// CodeTTL is how long a link code works.
	CodeTTL = 10 * time.Minute
	// SessionTTL: a private dialog (the certificate flow) is forgotten after this much silence.
	SessionTTL = 10 * time.Minute
	// Now is the clock (tests move it).
	Now = time.Now
)

var (
	errCodeInvalid = errors.New("wabot: code unknown, used or expired")
	errChatTaken   = errors.New("wabot: this WhatsApp is linked to another account")
)

// IssueCode replaces the student's open codes with a new one; only its hash is stored.
func IssueCode(ctx context.Context, s Settings, userID int64) (string, time.Time, error) {
	code, err := NewCode()
	if err != nil {
		return "", time.Time{}, err
	}
	exp := Now().Add(CodeTTL)
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `delete from wa_link_codes where user_id = $1 or expires_at < now() - interval '1 day'`, userID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `insert into wa_link_codes (code_hash, user_id, expires_at) values ($1, $2, $3)`, s.Hash("code", code), userID, exp)
		return err
	})
	return code, exp, err
}

// Redeem binds chat to the code's owner: the code must exist, be unused and unexpired; it is used up in the same
// transaction. A chat already bound to another account is refused (unlink there first); the owner's previous chat
// is replaced.
func Redeem(ctx context.Context, s Settings, code, chat string) (int64, error) {
	var uid int64
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `update wa_link_codes set used_at = now()
			where code_hash = $1 and used_at is null and expires_at > $2 returning user_id`, s.Hash("code", code), Now()).Scan(&uid)
		if errors.Is(err, pgx.ErrNoRows) {
			return errCodeInvalid
		}
		if err != nil {
			return err
		}
		h := s.Hash("chat", chat)
		var other int64
		err = tx.QueryRow(ctx, `select user_id from wa_links where chat_hash = $1`, h).Scan(&other)
		if err == nil && other != uid {
			return errChatTaken
		}
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		enc, err := s.Seal(uid, chat)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `insert into wa_links (user_id, chat_hash, chat_enc) values ($1, $2, $3)
			on conflict (user_id) do update set chat_hash = excluded.chat_hash, chat_enc = excluded.chat_enc, linked_at = now()`, uid, h, enc)
		return err
	})
	if errors.Is(err, errChatTaken) {
		// the code stays used: a code is single use whatever happens
		_ = db.Tx(ctx, func(tx pgx.Tx) error {
			_, e := tx.Exec(ctx, `update wa_link_codes set used_at = coalesce(used_at, now()) where code_hash = $1`, s.Hash("code", code))
			return e
		})
	}
	return uid, err
}

// LinkedUser is the account bound to chat (0 = none).
func LinkedUser(ctx context.Context, s Settings, chat string) (int64, error) {
	var uid int64
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select user_id from wa_links where chat_hash = $1`, s.Hash("chat", chat)).Scan(&uid)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return uid, err
}

// Unlink removes the student's binding, open codes, dialog and pending deliveries. Lock order, the same as IssueWebLink
// and the link code sender: the users row first, then the rows that hang on the binding, wa_links last. The opposite
// order (wa_links first) deadlocked with a confirmation code being sent for a Platonus link.
func Unlink(ctx context.Context, userID int64) error {
	return db.Tx(ctx, func(tx pgx.Tx) error {
		var locked int64
		if err := tx.QueryRow(ctx, `select id from users where id = $1 for no key update`, userID).Scan(&locked); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		for _, q := range []string{`delete from wa_web_links where user_id = $1`, `delete from wa_login_codes where user_id = $1`,
			`delete from wa_outbox where private_user_id = $1 and delivery_kind in ('login_code','link_code')`,
			`delete from wa_link_codes where user_id = $1`, `delete from wa_sessions where user_id = $1`, `delete from wa_cert_pending where user_id = $1`,
			`delete from wa_links where user_id = $1`} {
			if _, err := tx.Exec(ctx, q, userID); err != nil {
				return err
			}
		}
		return nil
	})
}

// onlyLoginIsWhatsApp: the account has no other way to sign in (no Telegram, email, Google or Platonus), so unlinking
// WhatsApp would lock the student out of it.
func onlyLoginIsWhatsApp(ctx context.Context, userID int64) (bool, error) {
	var sole bool
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select telegram_id is null and email is null and google_sub is null and platonus_subject is null
			from users where id = $1`, userID).Scan(&sole)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return sole, err
}

// Link is the student's binding as the settings screen shows it.
type Link struct {
	Linked        bool       `json:"linked"`
	LinkedAt      *time.Time `json:"linkedAt"`
	RemindLessons bool       `json:"remindLessons"`
}

// LoadLink reads the student's own row (RLS).
func LoadLink(ctx context.Context, userID int64) (Link, error) {
	var l Link
	err := db.WithUser(ctx, userID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select linked_at, remind_lessons from wa_links where user_id = $1`, userID).Scan(&l.LinkedAt, &l.RemindLessons)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Link{}, nil
	}
	l.Linked = err == nil
	return l, err
}

// SetRemindLessons turns the WhatsApp lesson reminder on or off; false when the student is not linked.
func SetRemindLessons(ctx context.Context, userID int64, on bool) (bool, error) {
	var n int64
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		t, err := tx.Exec(ctx, `update wa_links set remind_lessons = $2 where user_id = $1`, userID, on)
		n = t.RowsAffected()
		return err
	})
	return n == 1, err
}

// loadSession is the chat's dialog state, nil when none or expired.
func loadSession(ctx context.Context, s Settings, chat string, userID int64) (*Session, error) {
	var raw []byte
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select d.state from wa_sessions d join wa_links l on l.user_id=d.user_id and l.chat_hash=d.chat_hash
			where d.chat_hash=$1 and d.user_id=$2 and d.expires_at>$3`, s.Hash("chat", chat), userID, Now()).Scan(&raw)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ss Session
	if json.Unmarshal(raw, &ss) != nil {
		return nil, nil
	}
	return &ss, nil
}

// saveSession stores next (nil clears the dialog).
func saveSession(ctx context.Context, s Settings, chat string, userID int64, next *Session) error {
	h := s.Hash("chat", chat)
	return db.Tx(ctx, func(tx pgx.Tx) error {
		if next == nil {
			_, err := tx.Exec(ctx, `delete from wa_sessions where chat_hash=$1 and user_id=$2`, h, userID)
			return err
		}
		var linked int
		if err := tx.QueryRow(ctx, `select 1 from wa_links where chat_hash=$1 and user_id=$2 for share`, h, userID).Scan(&linked); err != nil {
			return err
		}
		raw, err := json.Marshal(next)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `insert into wa_sessions (chat_hash, user_id, state, expires_at) values ($1, $2, $3, $4)
			on conflict (chat_hash) do update set user_id = excluded.user_id, state = excluded.state, expires_at = excluded.expires_at`,
			h, userID, string(raw), Now().Add(SessionTTL))
		return err
	})
}

// loadUser is the account behind a binding; nil when it is gone (deleted) — the binding is then useless.
func loadUser(ctx context.Context, userID int64) (*auth.User, bool, error) {
	var u *auth.User
	var blocked bool
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		u, err = auth.ScanUser(tx.QueryRow(ctx, `select `+auth.UserColumns+` from users where id = $1 and deleted_at is null`, userID))
		if err != nil {
			return err
		}
		return tx.QueryRow(ctx, `select exists (select 1 from user_blocks where user_id = $1)`, userID).Scan(&blocked)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	return u, blocked, err
}

var reCertificateTrackingRef = regexp.MustCompile(`^[0-9a-f]{64}$`)

// addPending queues a provider application while its initiating chat is still linked.
func addPending(ctx context.Context, userID int64, appID int, langs, trackingRef string, chatHash []byte, due time.Time) (bool, error) {
	if !reCertificateTrackingRef.MatchString(trackingRef) || len(chatHash) != 32 {
		return false, nil
	}
	var queued bool
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		result, err := tx.Exec(ctx, `insert into wa_cert_pending
			(user_id, application_id, languages, next_at, tracking_ref, private_chat_hash)
			select l.user_id,$2,$3,$4,$5,l.chat_hash from wa_links l join users u on u.id=l.user_id
			where l.user_id=$1 and l.chat_hash=$6 and u.deleted_at is null and u.consent_at is not null
			and not exists(select 1 from user_blocks b where b.user_id=l.user_id) for share of l
			on conflict (user_id, application_id, tracking_ref, private_chat_hash) do nothing`,
			userID, appID, langs, due, trackingRef, chatHash)
		if err == nil {
			queued = result.RowsAffected() == 1
		}
		return err
	})
	return queued, err
}

func certificateChatLinked(ctx context.Context, uid int64, hash []byte) bool {
	var linked bool
	err := db.QueryRow(ctx, `select exists(select 1 from wa_links l join users u on u.id=l.user_id
		where l.user_id=$1 and l.chat_hash=$2 and u.deleted_at is null and u.consent_at is not null
		and not exists(select 1 from user_blocks b where b.user_id=l.user_id))`, uid, hash).Scan(&linked)
	return err == nil && linked
}

// chatOf is the bound chat id of the student ("" when not linked).
func chatOf(ctx context.Context, s Settings, userID int64) (string, error) {
	var enc string
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select chat_enc from wa_links where user_id = $1`, userID).Scan(&enc)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return s.Open(userID, enc)
}
