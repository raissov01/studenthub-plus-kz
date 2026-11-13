package verify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// Student card QR.
//
// token = "sc" + base64url( user id (8 bytes) | window (4 bytes) | HMAC-SHA256(key, first 12 bytes)[:12] )
// window = unix seconds / 30. A token checks as valid in its window and the neighbouring ones (W-1..W+1:
// a scan at the turn, a few seconds of clock skew), and as expired from W+2 on. Nothing is written to
// validate a token; a screenshot is useless within a minute and a half at most.
//
// key = CARD_TOKEN_SECRET (32+ bytes). Without it: derived from SESSION_SECRET, or a fixed development key
// when that is missing too — both logged as a warning once. Rotating the key invalidates every live card.
const (
	CardWindow  = 30 // seconds
	CardPrefix  = "sc"
	cardRawLen  = 24
	cardTextLen = 32
)

var (
	MsgCardConsent = httpx.Msg{KK: "Студент картасы үшін алдымен деректерді өңдеуге келісім беріңіз.", RU: "Для студенческой карты сначала дайте согласие на обработку данных."}
	cardWarnOnce   sync.Once
)

const devCardKey = "siva-dev-only-card-key-do-not-use-in-production"

func cardKey() []byte {
	if k := config.Str("CARD_TOKEN_SECRET", ""); len(k) >= 32 {
		return []byte(k)
	}
	s := config.Str("SESSION_SECRET", "")
	if len(s) >= 32 {
		cardWarnOnce.Do(func() {
			log.Printf("verify: WARNING CARD_TOKEN_SECRET is not set (or shorter than 32 bytes); card tokens use a key derived from SESSION_SECRET")
		})
		m := hmac.New(sha256.New, []byte(s))
		m.Write([]byte("siva/student-card/v1"))
		return m.Sum(nil)
	}
	cardWarnOnce.Do(func() {
		log.Printf("verify: WARNING neither CARD_TOKEN_SECRET nor SESSION_SECRET is set; card tokens use the PUBLIC development key")
	})
	return []byte(devCardKey)
}

func cardMAC(head []byte) []byte {
	m := hmac.New(sha256.New, cardKey())
	m.Write(head)
	return m.Sum(nil)[:cardRawLen-12]
}

// CardWindowAt is the 30-second window index containing t.
func CardWindowAt(t time.Time) int64 { return t.Unix() / CardWindow }

// MakeCardToken signs the card token of userID for the window containing at.
func MakeCardToken(userID int64, at time.Time) string {
	head := make([]byte, 12, cardRawLen)
	binary.BigEndian.PutUint64(head[:8], uint64(userID))
	binary.BigEndian.PutUint32(head[8:12], uint32(CardWindowAt(at)))
	return CardPrefix + base64.RawURLEncoding.EncodeToString(append(head, cardMAC(head)...))
}

var (
	errCardInvalid = errors.New("card token invalid")
	errCardExpired = errors.New("card token expired")
	cardRe         = regexp.MustCompile(`^sc[A-Za-z0-9_-]{32}$`)
)

// VerifyCardToken returns the user id of a genuine token whose window is within one of now's.
func VerifyCardToken(tok string, now time.Time) (int64, error) {
	tok = strings.TrimSpace(tok)
	if !cardRe.MatchString(tok) {
		return 0, errCardInvalid
	}
	raw, err := base64.RawURLEncoding.DecodeString(tok[len(CardPrefix):])
	if err != nil || len(raw) != cardRawLen {
		return 0, errCardInvalid
	}
	if !hmac.Equal(raw[12:], cardMAC(raw[:12])) {
		return 0, errCardInvalid
	}
	uid := int64(binary.BigEndian.Uint64(raw[:8]))
	win := int64(binary.BigEndian.Uint32(raw[8:12]))
	cur := CardWindowAt(now)
	switch {
	case uid <= 0 || win > cur+1:
		return 0, errCardInvalid
	case win < cur-1:
		return 0, errCardExpired
	}
	return uid, nil
}

// CardURL is what the QR holds: the public check page, so any phone camera opens it.
func CardURL(token string) string { return config.SiteURL() + "/v?t=" + url.QueryEscape(token) }

// ShortName is the first name and the surname's initial ("Айгерім Б."); never the full surname.
func ShortName(name string) string {
	parts := strings.FieldsFunc(name, unicode.IsSpace)
	if len(parts) == 0 {
		return ""
	}
	out := parts[0]
	if len(parts) > 1 {
		r := []rune(parts[1])
		out += " " + string(unicode.ToUpper(r[0])) + "."
	}
	return out
}

// cardToken: GET /api/card/token — the current window's token. The card refreshes it every 30 s; offline it
// shows the last one only until validUntil.
func cardToken(w http.ResponseWriter, r *http.Request, u *auth.User) {
	if u.NeedsConsent() {
		httpx.Error(w, r, http.StatusForbidden, "consent_required", MsgCardConsent)
		return
	}
	now := Now()
	verified, until, err := Status(r.Context(), u.ID)
	if err != nil {
		fail(w, r, "card status", err)
		return
	}
	tok := MakeCardToken(u.ID, now)
	end := time.Unix((CardWindowAt(now)+1)*CardWindow, 0)
	httpx.JSON(w, http.StatusOK, map[string]any{
		"token": tok, "url": CardURL(tok), "validUntil": end.UTC(), "secondsLeft": int(end.Sub(now).Seconds()),
		"windowSec": CardWindow, "verified": verified, "verifiedUntil": until,
	})
}

// CheckResult is POST /api/card/check: minimal data, no photo, no surname, no email or IIN.
type CheckResult struct {
	Result        string     `json:"result"` // valid | expired | invalid
	Verified      bool       `json:"verified"`
	Name          string     `json:"name,omitempty"`
	University    string     `json:"university,omitempty"`
	VerifiedUntil *time.Time `json:"verifiedUntil,omitempty"`
	CheckedAt     time.Time  `json:"checkedAt"`
}

var refRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Check resolves a card token for a partner or an organizer and logs the scan (purpose check, discount or
// event; ref = the discount or event id).
func Check(ctx context.Context, tok, purpose, ref string, scanner *int64) (CheckResult, int64, error) {
	now := Now()
	res := CheckResult{Result: "invalid", CheckedAt: now.UTC()}
	uid, err := VerifyCardToken(tok, now)
	switch {
	case errors.Is(err, errCardExpired):
		res.Result = "expired"
		return res, 0, nil
	case err != nil:
		return res, 0, nil
	}
	var name, university *string
	var until *time.Time
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `select u.name, coalesce(v.university, u.university), v.expires_at
			from users u left join student_verifications v on v.user_id = u.id and v.status = 'verified' and v.expires_at > $2
			where u.id = $1 and u.deleted_at is null`, uid, now).Scan(&name, &university, &until)
		if err != nil {
			return err
		}
		var refArg *string
		if ref != "" {
			refArg = &ref
		}
		_, err = tx.Exec(ctx, `insert into card_scans (user_id, scanner_id, purpose, ref, verified, at) values ($1, $2, $3, $4, $5, $6)`,
			uid, scanner, purpose, refArg, until != nil, now)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return res, 0, nil // the account is gone
	}
	if err != nil {
		return res, 0, err
	}
	res.Result, res.Verified, res.VerifiedUntil = "valid", until != nil, until
	if name != nil {
		res.Name = ShortName(*name)
	}
	if university != nil {
		res.University = *university
	}
	return res, uid, nil
}

// checkCard: POST /api/card/check {token, purpose?, ref?} — public (a cashier's phone has no account), rate-
// limited per IP and per card.
func checkCard(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Token   string `json:"token"`
		Purpose string `json:"purpose"`
		Ref     string `json:"ref"`
	}
	if err := httpx.Decode(r, &body, 1<<10); err != nil || len(body.Token) > 128 {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	if body.Purpose == "" {
		body.Purpose = "check"
	}
	if (body.Purpose != "check" && body.Purpose != "discount" && body.Purpose != "event") || (body.Ref != "" && !refRe.MatchString(body.Ref)) {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	if limited(w, r, "card:ip:"+httpx.ClientIP(r), config.Int("CARD_CHECKS_PER_MIN", 30), time.Minute) {
		return
	}
	if uid, err := VerifyCardToken(body.Token, Now()); err == nil {
		if limited(w, r, "card:u:"+strconv.FormatInt(uid, 10), config.Int("CARD_CHECKS_PER_CARD_MIN", 20), time.Minute) {
			return
		}
	}
	var scanner *int64
	if u := auth.Current(r); u != nil {
		scanner = &u.ID
	}
	res, _, err := Check(r.Context(), body.Token, body.Purpose, body.Ref, scanner)
	if err != nil {
		fail(w, r, "card check", err)
		return
	}
	w.Header().Set("X-Robots-Tag", "noindex")
	httpx.JSON(w, http.StatusOK, res)
}
