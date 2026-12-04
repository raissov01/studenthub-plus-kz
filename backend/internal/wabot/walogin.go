package wabot

// «WhatsApp арқылы кіру»: the site sends an 8-digit one-time code to the WhatsApp number of an account (docs/WA_SIGNUP.md).
// 5 minutes, single use, stored only as an HMAC, burned after 5 wrong tries, throttled per number and per IP. Whether a
// number has an account is never visible from outside: the same answers, the same throttles, the same time.

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"math/big"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

var (
	// LoginCodeTTL is how long a sign-in code works.
	LoginCodeTTL = 5 * time.Minute
	// LoginMaxAttempts: wrong tries after which a code is burned.
	LoginMaxAttempts = 5
	// LoginResendAfter: a new code for the same account no sooner than this.
	LoginResendAfter = time.Minute
	// LoginRequestsPerNumberDay caps the code requests of one number a day (3 an hour on top), so nobody can make the
	// bot message a student all day long (audit 2026-12-04 M6).
	LoginRequestsPerNumberDay = 6
)

// loginCodesPerDay is the service-wide cap of login codes actually sent a day (WA_LOGIN_CODES_PER_DAY, 2000): a
// list of real student numbers cannot turn the bot into a spammer whose number WhatsApp then bans. Only real sends
// count (numbers without an account do not), and a capped request answers exactly like any other.
func loginCodesPerDay() int { return config.Int("WA_LOGIN_CODES_PER_DAY", 2000) }

var (
	errInvalidPhone = errors.New("wabot: not a phone number")
	errCodeWrong    = errors.New("wabot: sign-in code wrong, used or expired")
	errThrottled    = errors.New("wabot: too many tries")
)

// NormalizePhone turns what the student typed («+7 701 123 45 67», «8701…», «701…») into digits; false when it is not a
// plausible number (10-15 digits).
func NormalizePhone(raw string) (string, bool) {
	var b strings.Builder
	for _, r := range raw {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '+' || r == ' ' || r == '-' || r == '(' || r == ')' || r == '.':
		default:
			return "", false
		}
	}
	d := b.String()
	switch {
	case len(d) == 11 && strings.HasPrefix(d, "8"):
		d = "7" + d[1:]
	case len(d) == 10 && strings.HasPrefix(d, "7"):
		d = "7" + d
	}
	if len(d) < 10 || len(d) > 15 || strings.HasPrefix(d, "0") {
		return "", false
	}
	return d, true
}

func loginChat(digits string) string { return digits + privateSuffix }

func (s Settings) loginCodeHash(userID int64, chatHash []byte, code string) []byte {
	return s.Hash("login", fmt.Sprintf("%d\x00%x\x00%s", userID, chatHash, code))
}

// LoginCodeLen is the length of a one-time code (8 digits: a guess over many numbers at once stays hopeless).
const LoginCodeLen = 8

func newLoginCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(100000000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%08d", n.Int64()), nil
}

// RequestLoginCode sends a code to the number when it belongs to an account that may sign in this way. It returns nil
// whether it did or not; only a throttled number gives errThrottled (counted the same for numbers without account).
func RequestLoginCode(ctx context.Context, s Settings, digits string) error {
	chat := loginChat(digits)
	if ok, _ := allow(ctx, "wa:login:req:"+s.HashHex("loginphone", chat), 3, time.Hour); !ok {
		return errThrottled
	}
	if ok, _ := allow(ctx, "wa:login:reqday:"+s.HashHex("loginphone", chat), LoginRequestsPerNumberDay, 24*time.Hour); !ok {
		return errThrottled
	}
	h := s.Hash("chat", chat)
	code, err := newLoginCode()
	if err != nil {
		return err
	}
	return db.Tx(ctx, func(tx pgx.Tx) error {
		var uid int64
		var lang string
		err := tx.QueryRow(ctx, `select u.id, u.lang from wa_links l join users u on u.id = l.user_id
			where l.chat_hash = $1 and u.deleted_at is null and u.consent_at is not null and u.role::text in ('student','ambassador')
			for update of u`, h).Scan(&uid, &lang)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		var recent bool
		if err := tx.QueryRow(ctx, `select exists(select 1 from wa_login_codes where user_id = $1 and used_at is null
			and created_at > $2)`, uid, Now().Add(-LoginResendAfter)).Scan(&recent); err != nil {
			return err
		}
		if recent {
			return nil
		}
		if ok, _ := allow(ctx, "wa:login:sent:all", loginCodesPerDay(), 24*time.Hour); !ok {
			log.Printf("wabot: login codes: daily cap %d reached, code not sent", loginCodesPerDay())
			return nil
		}
		if _, err := tx.Exec(ctx, `delete from wa_login_codes where user_id = $1`, uid); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `delete from wa_outbox where private_user_id = $1 and delivery_kind = 'login_code'`, uid); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `insert into wa_login_codes (user_id, chat_hash, code_hash, expires_at) values ($1, $2, $3, $4)`,
			uid, h, s.loginCodeHash(uid, h, code), Now().Add(LoginCodeTTL)); err != nil {
			return err
		}
		body := loginCodeText(lang, code)
		sealed, err := s.Seal(uid, body)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `insert into wa_outbox (chat_enc, body, delivery_kind, private_user_id, private_chat_hash)
			select l.chat_enc, $3, 'login_code', l.user_id, l.chat_hash from wa_links l where l.user_id = $1 and l.chat_hash = $2 for key share of l`,
			uid, h, sealed)
		return err
	})
}

func loginCodeText(lang, code string) string {
	min := int(LoginCodeTTL.Minutes())
	return tr(lang, fmt.Sprintf("SIVA сайтына кіру коды: *%s*. %d минут жарамды. Кодты ешкімге айтпаңыз. Сіз сұрамаған болсаңыз, елеместен қалдырыңыз.", code, min),
		fmt.Sprintf("Код входа на сайт SIVA: *%s*. Действует %d минут. Никому не говорите код. Если вы его не запрашивали, проигнорируйте сообщение.", code, min),
		fmt.Sprintf("SIVA sign-in code: *%s*. Valid for %d minutes. Never share it. If you did not ask for it, ignore this message.", code, min))
}

// dummyCode is compared when a number has no live code, so the answer takes the same path.
var dummyCode = make([]byte, 32)

// VerifyLoginCode checks the code of the number and uses it up. Every failure is errCodeWrong; errThrottled when the
// number was tried too often. It never tells whether the number has an account.
func VerifyLoginCode(ctx context.Context, s Settings, digits, code string) (*auth.User, error) {
	chat := loginChat(digits)
	h := s.Hash("chat", chat)
	if ok, _ := allow(ctx, "wa:login:ver:"+s.HashHex("loginphone", chat), 8, 15*time.Minute); !ok {
		return nil, errThrottled
	}
	// a number can be tried only so often per day. There is deliberately NO global lock: a service-wide counter would let a
	// few requests lock every student out. The 8-digit code, the 5 tries per code, these per-number caps and the IP limit
	// keep a guess at about 5 in 10^8 per number.
	if ok, _ := allow(ctx, "wa:login:verday:"+s.HashHex("loginphone", chat), 24, 24*time.Hour); !ok {
		return nil, errThrottled
	}
	if len(code) != LoginCodeLen {
		code = strings.Repeat("0", LoginCodeLen) // still takes the same path
	}
	var u *auth.User
	var wrong bool
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var id string
		var uid int64
		var want []byte
		var tries int
		err := tx.QueryRow(ctx, `select id::text, user_id, code_hash, attempts from wa_login_codes
			where chat_hash = $1 and used_at is null and expires_at > $2 for update`, h, Now()).Scan(&id, &uid, &want, &tries)
		if errors.Is(err, pgx.ErrNoRows) {
			_ = hmac.Equal(dummyCode, s.loginCodeHash(0, h, code))
			wrong = true
			return nil
		}
		if err != nil {
			return err
		}
		if !hmac.Equal(want, s.loginCodeHash(uid, h, code)) {
			_, err := tx.Exec(ctx, `update wa_login_codes set attempts = attempts + 1,
				used_at = case when attempts + 1 >= $2 then $3::timestamptz else null end where id = $1::uuid`, id, LoginMaxAttempts, Now())
			wrong = true
			return err
		}
		if _, err := tx.Exec(ctx, `update wa_login_codes set used_at = $2 where id = $1::uuid and used_at is null`, id, Now()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `delete from wa_outbox where private_user_id = $1 and delivery_kind = 'login_code'`, uid); err != nil {
			return err
		}
		u, err = auth.ScanUser(tx.QueryRow(ctx, `select `+auth.UserColumns+` from users
			where id = $1 and deleted_at is null and consent_at is not null and role::text in ('student','ambassador')
			and exists(select 1 from wa_links l where l.user_id = $1 and l.chat_hash = $2)`, uid, h))
		if errors.Is(err, pgx.ErrNoRows) {
			u, wrong = nil, true
			return nil
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	if wrong || u == nil {
		return nil, errCodeWrong
	}
	return u, nil
}
