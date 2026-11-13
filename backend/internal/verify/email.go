package verify

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/mail"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/ratelimit"
)

// Email codes: 6 digits, 15 minutes (as the shared code email says), 5 wrong tries, one live code per user.
const (
	CodeTTL         = 15 * time.Minute
	CodeMaxAttempts = 5
	CodeResendAfter = 60 * time.Second
)

var (
	MsgEmail      = httpx.Msg{KK: "Email адресі дұрыс емес.", RU: "Неверный email."}
	MsgUniversity = httpx.Msg{KK: "Университетті тізімнен таңдаңыз.", RU: "Выберите университет из списка."}
	MsgNoDomains  = httpx.Msg{KK: "Бұл университеттің поштасы әзірге тексерілмейді. Деканат не әкімші арқылы растаңыз.", RU: "Почту этого университета пока не проверяем. Подтвердите через деканат или администратора."}
	MsgDomain     = httpx.Msg{KK: "Бұл адрес таңдалған университеттің поштасы емес.", RU: "Этот адрес не принадлежит выбранному университету."}
	MsgEmailUsed  = httpx.Msg{KK: "Бұл университет поштасымен басқа аккаунт расталған.", RU: "С этой университетской почтой уже подтверждён другой аккаунт."}
	MsgMailOff    = httpx.Msg{KK: "Хат жіберу әзірге қосылмаған. Басқа тәсілді таңдаңыз.", RU: "Отправка писем пока не настроена. Выберите другой способ."}
	MsgCode       = httpx.Msg{KK: "Код қате не мерзімі өткен. Жаңа код сұраңыз.", RU: "Код неверный или устарел. Запросите новый."}
	MsgWait       = httpx.Msg{KK: "Жаңа кодты бір минуттан кейін сұраңыз.", RU: "Новый код можно запросить через минуту."}
)

func mailEnabled() bool { return mail.Enabled() }

func codeMAC(userID int64, email, code string) []byte {
	m := hmac.New(sha256.New, []byte("siva/student-verify-code/v1|"+config.Str("SESSION_SECRET", "")))
	m.Write([]byte(strconv.FormatInt(userID, 10) + "|" + email + "|" + code))
	return m.Sum(nil)
}

func emailKey(email string) string {
	m := hmac.New(sha256.New, []byte("siva/student-verify-email/v1|"+config.Str("SESSION_SECRET", "")))
	m.Write([]byte(email))
	return hex.EncodeToString(m.Sum(nil)[:12])
}

// randomCode is a uniform 6-digit code; tests replace it.
var randomCode = func() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

func validCode(s string) bool {
	if len(s) != 6 {
		return false
	}
	for i := 0; i < 6; i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func limited(w http.ResponseWriter, r *http.Request, key string, n int, window time.Duration) bool {
	ok, retry := ratelimit.Allow(r.Context(), key, n, window)
	if !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
		httpx.Error(w, r, http.StatusTooManyRequests, "rate_limited", httpx.MsgSlow)
	}
	return !ok
}

// emailUsed: another account holds a live verification with this address.
func emailUsed(ctx context.Context, tx q, userID int64, email string) (bool, error) {
	var used bool
	err := tx.QueryRow(ctx, `select exists (select 1 from student_verifications where lower(email) = $1 and user_id <> $2
		and status = 'verified' and expires_at > $3)`, email, userID, Now()).Scan(&used)
	return used, err
}

// sendEmailCode: POST /api/me/verification/email {university, email}.
func sendEmailCode(w http.ResponseWriter, r *http.Request, u *auth.User) {
	if u.NeedsConsent() {
		httpx.Error(w, r, http.StatusForbidden, "consent_required", me.MsgConsent)
		return
	}
	var body struct {
		University string `json:"university"`
		Email      string `json:"email"`
	}
	if err := httpx.Decode(r, &body, 2<<10); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	university := strings.TrimSpace(body.University)
	if university == "" || len(university) > 120 {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_university", MsgUniversity)
		return
	}
	email, ok := auth.NormalizeEmail(body.Email)
	if !ok {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_email", MsgEmail)
		return
	}
	if len(DomainsFor(university)) == 0 {
		httpx.Error(w, r, http.StatusBadRequest, "no_domains", MsgNoDomains)
		return
	}
	if !UniversityAllows(university, EmailDomain(email)) {
		httpx.JSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{
			"code": "domain_mismatch", "message": pick(r, MsgDomain), "domains": DomainsFor(university)}})
		return
	}
	if !mailEnabled() {
		httpx.Error(w, r, http.StatusServiceUnavailable, "mail_off", MsgMailOff)
		return
	}
	uid := strconv.FormatInt(u.ID, 10)
	if limited(w, r, "sv:send:u:"+uid, config.Int("VERIFY_CODES_PER_HOUR", 5), time.Hour) ||
		limited(w, r, "sv:send:e:"+emailKey(email), 3, time.Hour) {
		return
	}
	ctx := r.Context()
	var code string
	errUsed, errFresh := errors.New("used"), errors.New("fresh")
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		used, err := emailUsed(ctx, tx, u.ID, email)
		if err != nil {
			return err
		}
		if used {
			return errUsed
		}
		var fresh bool
		if err := tx.QueryRow(ctx, `select exists (select 1 from student_verify_codes where user_id = $1 and email = $2
			and created_at > $3)`, u.ID, email, Now().Add(-CodeResendAfter)).Scan(&fresh); err != nil {
			return err
		}
		if fresh {
			return errFresh
		}
		if code, err = randomCode(); err != nil {
			return err
		}
		now := Now()
		_, err = tx.Exec(ctx, `insert into student_verify_codes (user_id, university, email, code_hash, attempts, expires_at, created_at)
			values ($1, $2, $3, $4, 0, $5, $6) on conflict (user_id) do update set university = excluded.university,
			email = excluded.email, code_hash = excluded.code_hash, attempts = 0, expires_at = excluded.expires_at,
			created_at = excluded.created_at`, u.ID, university, email, codeMAC(u.ID, email, code), now.Add(CodeTTL), now)
		return err
	})
	switch {
	case errors.Is(err, errUsed):
		httpx.Error(w, r, http.StatusConflict, "email_used", MsgEmailUsed)
		return
	case errors.Is(err, errFresh):
		httpx.Error(w, r, http.StatusTooManyRequests, "code_recent", MsgWait)
		return
	case err != nil:
		fail(w, r, "send code", err)
		return
	}
	mail.Go(mail.Code(u.Lang, mail.StudentVerify, email, code))
	httpx.JSON(w, http.StatusAccepted, map[string]any{"sent": true, "email": maskEmail(email), "expiresInSec": int(CodeTTL.Seconds())})
}

var errBadCode = errors.New("bad code")

// confirmEmailCode: POST /api/me/verification/email/confirm {code}. Every wrong try counts (committed on its
// own); the fifth deletes the code, so guessing needs a new code, and new codes are rate-limited.
func confirmEmailCode(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var body struct {
		Code string `json:"code"`
	}
	if err := httpx.Decode(r, &body, 1<<10); err != nil || !validCode(strings.TrimSpace(body.Code)) {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_code", MsgCode)
		return
	}
	if limited(w, r, "sv:check:u:"+strconv.FormatInt(u.ID, 10), 10, 10*time.Minute) {
		return
	}
	ctx := r.Context()
	code := strings.TrimSpace(body.Code)
	var university, email string
	matched := false
	// the attempt counter must commit even when the code is wrong: the transaction never fails for a bad code
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var mac []byte
		var attempts int
		var expires time.Time
		err := tx.QueryRow(ctx, `select university, email, code_hash, attempts, expires_at from student_verify_codes
			where user_id = $1 for update`, u.ID).Scan(&university, &email, &mac, &attempts, &expires)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if !Now().Before(expires) || attempts >= CodeMaxAttempts {
			_, err := tx.Exec(ctx, `delete from student_verify_codes where user_id = $1`, u.ID)
			return err
		}
		if hmac.Equal(mac, codeMAC(u.ID, email, code)) {
			matched = true
			return nil
		}
		if attempts+1 >= CodeMaxAttempts {
			_, err = tx.Exec(ctx, `delete from student_verify_codes where user_id = $1`, u.ID)
		} else {
			_, err = tx.Exec(ctx, `update student_verify_codes set attempts = attempts + 1 where user_id = $1`, u.ID)
		}
		return err
	})
	if err == nil && !matched {
		err = errBadCode
	}
	if errors.Is(err, errBadCode) {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_code", MsgCode)
		return
	}
	if err != nil {
		fail(w, r, "check code", err)
		return
	}
	var photos []string
	errUsed := errors.New("used")
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `delete from student_verify_codes where user_id = $1`, u.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "select pg_advisory_xact_lock(hashtextextended($1, 0))", "student-verify-email:"+email); err != nil {
			return err
		}
		used, err := emailUsed(ctx, tx, u.ID, email)
		if err != nil {
			return err
		}
		if used {
			return errUsed
		}
		photos, _, err = markVerified(ctx, tx, u.ID, "email", university, &email, nil, Now())
		return err
	})
	if errors.Is(err, errUsed) {
		httpx.Error(w, r, http.StatusConflict, "email_used", MsgEmailUsed)
		return
	}
	if err != nil {
		fail(w, r, "verify email", err)
		return
	}
	removePhotos(photos)
	getState(w, r, u)
}
