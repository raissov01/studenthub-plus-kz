package verify

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

const kazatu = "Сейфуллин университеті"

func TestMain(m *testing.M) {
	os.Setenv("SESSION_SECRET", strings.Repeat("v", 48))
	os.Setenv("RATE_WRITE_PER_MIN", "10000")
	os.Setenv("MAIL_DEV_LOG", "true")
	os.Setenv("FEATURE_VERIFY", "")
	os.Exit(testdb.Main(m, "verify"))
}

func ctx() context.Context { return context.Background() }

var seq atomic.Int64

func newUser(t *testing.T, role string) int64 {
	t.Helper()
	var id int64
	err := db.Tx(ctx(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx(), `insert into users (telegram_id, name, consent_at, role, university) values ($1, 'Айгерім Бекова', now(), $2::user_role, $3) returning id`,
			880000+seq.Add(1), role, kazatu).Scan(&id)
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if err := db.Tx(ctx(), func(tx pgx.Tx) error { _, err := tx.Exec(ctx(), sql, args...); return err }); err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := db.Tx(ctx(), func(tx pgx.Tx) error { return tx.QueryRow(ctx(), sql, args...).Scan(&n) }); err != nil {
		t.Fatal(err)
	}
	return n
}

type resp struct{ *httptest.ResponseRecorder }

func (r resp) json(t *testing.T) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(r.Body.Bytes(), &m); err != nil {
		t.Fatalf("json: %v %s", err, r.Body)
	}
	return m
}

func (r resp) code() string {
	var m struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(r.Body.Bytes(), &m)
	return m.Error.Code
}

func raw(t *testing.T, method, path string, uid int64, body []byte, ctype string, ip string) resp {
	t.Helper()
	r := httptest.NewRequest(method, path, bytes.NewReader(body))
	r.Header.Set("Origin", "https://studenthub-plus-kz.vercel.app")
	if ctype != "" {
		r.Header.Set("Content-Type", ctype)
	}
	if ip != "" {
		r.Header.Set("X-Real-Ip", ip)
	}
	if uid != 0 {
		var ver int
		_ = db.Tx(ctx(), func(tx pgx.Tx) error {
			return tx.QueryRow(ctx(), "select session_version from users where id = $1", uid).Scan(&ver)
		})
		tok, err := auth.Sign(auth.Claims{UserID: uid, Version: ver, Exp: time.Now().Add(time.Hour).Unix()})
		if err != nil {
			t.Fatal(err)
		}
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: tok})
	}
	m := http.NewServeMux()
	Routes(m)
	w := httptest.NewRecorder()
	m.ServeHTTP(w, r)
	return resp{w}
}

func do(t *testing.T, method, path string, uid int64, body any) resp {
	t.Helper()
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	return raw(t, method, path, uid, b, "application/json", "")
}

// fixed codes for the email path
var (
	codeMu   sync.Mutex
	nextCode = "123456"
)

func init() {
	randomCode = func() (string, error) { codeMu.Lock(); defer codeMu.Unlock(); return nextCode, nil }
	Notify = func(ctx context.Context, userID int64, key, text string) error {
		notified.Store(key, text)
		return nil
	}
}

var notified sync.Map

// ---------- pure logic ----------

func TestCardTokenWindows(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	tok := MakeCardToken(42, now)
	if len(tok) != 2+cardTextLen || !strings.HasPrefix(tok, CardPrefix) {
		t.Fatalf("token shape %q", tok)
	}
	for _, d := range []int{-1, 0, 1} {
		at := now.Add(time.Duration(d*CardWindow) * time.Second)
		if uid, err := VerifyCardToken(tok, at); err != nil || uid != 42 {
			t.Fatalf("window %+d: %d %v", d, uid, err)
		}
	}
	// replay outside the window: W+2 and later are expired
	if _, err := VerifyCardToken(tok, now.Add(2*CardWindow*time.Second)); err != errCardExpired {
		t.Fatalf("W+2: %v", err)
	}
	if _, err := VerifyCardToken(tok, now.Add(time.Hour)); err != errCardExpired {
		t.Fatalf("an hour later: %v", err)
	}
	// a token from the future is not genuine
	if _, err := VerifyCardToken(tok, now.Add(-2*CardWindow*time.Second)); err != errCardInvalid {
		t.Fatalf("W-2 (future token): %v", err)
	}
	// forged signature: flip one character of the MAC, or sign another user id with the same MAC
	b := []byte(tok)
	if b[len(b)-1] == 'A' {
		b[len(b)-1] = 'B'
	} else {
		b[len(b)-1] = 'A'
	}
	if _, err := VerifyCardToken(string(b), now); err != errCardInvalid {
		t.Fatalf("forged MAC: %v", err)
	}
	other := MakeCardToken(43, now)
	if _, err := VerifyCardToken(other[:14]+tok[14:], now); err != errCardInvalid {
		t.Fatalf("spliced token: %v", err)
	}
	for _, bad := range []string{"", "sc", "xx" + tok[2:], tok + "A", strings.Repeat("\x00", 34), "sc" + strings.Repeat("!", 32)} {
		if _, err := VerifyCardToken(bad, now); err != errCardInvalid {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	// another key = another signature
	t.Setenv("CARD_TOKEN_SECRET", strings.Repeat("k", 40))
	if _, err := VerifyCardToken(tok, now); err != errCardInvalid {
		t.Fatalf("token under another key: %v", err)
	}
	if uid, err := VerifyCardToken(MakeCardToken(42, now), now); err != nil || uid != 42 {
		t.Fatalf("CARD_TOKEN_SECRET token: %d %v", uid, err)
	}
}

func TestDomainsAndExpiry(t *testing.T) {
	cases := map[string]bool{"kazatu.edu.kz": true, "stud.kazatu.edu.kz": true, "kazatu.kz": true, "KAZATU.EDU.KZ": true,
		"evilkazatu.kz": false, "kazatu.edu.kz.evil.com": false, "gmail.com": false, "": false, "edu.kz": false}
	for host, want := range cases {
		if got := UniversityAllows(kazatu, host); got != want {
			t.Errorf("%q: %v", host, got)
		}
	}
	if UniversityForDomain("stud.kazatu.edu.kz") != kazatu || UniversityForDomain("gmail.com") != "" {
		t.Fatal("UniversityForDomain")
	}
	if len(DomainsFor("Astana IT University")) != 0 {
		t.Fatal("unconfirmed universities must have no domains")
	}
	t.Setenv("VERIFY_DOMAINS_JSON", `{"Astana IT University": ["astanait.edu.kz"]}`)
	if UniversityForDomain("astanait.edu.kz") != "Astana IT University" || UniversityAllows(kazatu, "astanait.edu.kz") {
		t.Fatal("env domains")
	}
	loc := almaty()
	for in, want := range map[string]string{
		"2026-11-14": "2027-09-01", "2027-03-01": "2027-09-01", "2027-08-10": "2028-09-01", "2027-09-01": "2028-09-01",
	} {
		d, _ := time.ParseInLocation("2006-01-02", in, loc)
		if got := AcademicYearEnd(d.Add(12 * time.Hour)).In(loc).Format("2006-01-02"); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
	if ShortName("Айгерім Бекова") != "Айгерім Б." || ShortName("  ") != "" || ShortName("Dana") != "Dana" {
		t.Fatal("ShortName")
	}
}

// ---------- email path ----------

func TestEmailPath(t *testing.T) {
	testdb.Need(t)
	a, b := newUser(t, "student"), newUser(t, "student")
	if w := do(t, "POST", "/api/me/verification/email", 0, map[string]string{"university": kazatu, "email": "x@kazatu.edu.kz"}); w.Code != 401 {
		t.Fatalf("anonymous: %d", w.Code)
	}
	// domain mismatch, unknown domains, bad input
	w := do(t, "POST", "/api/me/verification/email", a, map[string]string{"university": kazatu, "email": "a@gmail.com"})
	if w.Code != 400 || w.code() != "domain_mismatch" || !strings.Contains(w.Body.String(), "kazatu.edu.kz") {
		t.Fatalf("mismatch: %d %s", w.Code, w.Body)
	}
	if w := do(t, "POST", "/api/me/verification/email", a, map[string]string{"university": "Astana IT University", "email": "a@astanait.edu.kz"}); w.Code != 400 || w.code() != "no_domains" {
		t.Fatalf("no domains: %d %s", w.Code, w.Body)
	}
	for _, body := range []string{`{`, `{"email": 5}`, `{"university":"` + kazatu + `","email":"not-an-email"}`, `{"university":"","email":"a@kazatu.edu.kz"}`,
		`{"university":"` + kazatu + `","email":"a\u0000@kazatu.edu.kz"}`, `{"university":"` + strings.Repeat("я", 200) + `","email":"a@kazatu.edu.kz"}`} {
		if w := raw(t, "POST", "/api/me/verification/email", a, []byte(body), "application/json", ""); w.Code != 400 {
			t.Fatalf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	if w := raw(t, "POST", "/api/me/verification/email", a, bytes.Repeat([]byte("x"), 100<<10), "application/json", ""); w.Code != 400 {
		t.Fatalf("huge body: %d", w.Code)
	}

	// happy path
	w = do(t, "POST", "/api/me/verification/email", a, map[string]string{"university": kazatu, "email": "A.Student@Stud.KazATU.edu.kz"})
	if w.Code != 202 {
		t.Fatalf("send: %d %s", w.Code, w.Body)
	}
	if w := do(t, "POST", "/api/me/verification/email", a, map[string]string{"university": kazatu, "email": "a.student@stud.kazatu.edu.kz"}); w.Code != 429 {
		t.Fatalf("second code within a minute: %d", w.Code)
	}
	if count(t, `select count(*) from student_verify_codes where user_id = $1 and code_hash <> convert_to('123456', 'UTF8')`, a) != 1 {
		t.Fatal("code not stored as an HMAC")
	}
	if w := do(t, "POST", "/api/me/verification/email/confirm", a, map[string]string{"code": "12345x"}); w.Code != 400 {
		t.Fatalf("malformed code: %d", w.Code)
	}
	w = do(t, "POST", "/api/me/verification/email/confirm", a, map[string]string{"code": "123456"})
	if w.Code != 200 {
		t.Fatalf("confirm: %d %s", w.Code, w.Body)
	}
	v := w.json(t)["verification"].(map[string]any)
	if v["status"] != "verified" || v["method"] != "email" || v["university"] != kazatu || v["verifiedUntil"] == nil {
		t.Fatalf("state: %v", v)
	}
	if ok, until, err := Status(ctx(), a); err != nil || !ok || until == nil || !until.Equal(AcademicYearEnd(time.Now())) {
		t.Fatalf("Status: %v %v %v", ok, until, err)
	}
	// the same mailbox cannot verify a second account
	if w := do(t, "POST", "/api/me/verification/email", b, map[string]string{"university": kazatu, "email": "a.student@stud.kazatu.edu.kz"}); w.Code != 409 || w.code() != "email_used" {
		t.Fatalf("email reuse: %d %s", w.Code, w.Body)
	}
	if w := do(t, "GET", "/api/me/verification", b, nil); w.Code != 200 || w.json(t)["verification"].(map[string]any)["status"] != "none" {
		t.Fatalf("b's state: %s", w.Body)
	}
}

func TestEmailCodeBruteForceLimit(t *testing.T) {
	testdb.Need(t)
	u := newUser(t, "student")
	if w := do(t, "POST", "/api/me/verification/email", u, map[string]string{"university": kazatu, "email": "brute@kazatu.edu.kz"}); w.Code != 202 {
		t.Fatalf("send: %d %s", w.Code, w.Body)
	}
	for i := 0; i < CodeMaxAttempts; i++ {
		if w := do(t, "POST", "/api/me/verification/email/confirm", u, map[string]string{"code": "000000"}); w.Code != 400 || w.code() != "invalid_code" {
			t.Fatalf("wrong %d: %d %s", i, w.Code, w.Body)
		}
	}
	if count(t, `select count(*) from student_verify_codes where user_id = $1`, u) != 0 {
		t.Fatal("code survived 5 wrong tries")
	}
	if w := do(t, "POST", "/api/me/verification/email/confirm", u, map[string]string{"code": "123456"}); w.Code != 400 {
		t.Fatalf("right code after the limit: %d %s", w.Code, w.Body)
	}
	// and the per-user check budget stops further guessing outright
	for i := 0; i < 10; i++ {
		do(t, "POST", "/api/me/verification/email/confirm", u, map[string]string{"code": "000000"})
	}
	if w := do(t, "POST", "/api/me/verification/email/confirm", u, map[string]string{"code": "000000"}); w.Code != 429 {
		t.Fatalf("check budget: %d", w.Code)
	}
	if ok, _, _ := Status(ctx(), u); ok {
		t.Fatal("verified by guessing")
	}
}

func TestExpiredCodeRefused(t *testing.T) {
	testdb.Need(t)
	u := newUser(t, "student")
	if w := do(t, "POST", "/api/me/verification/email", u, map[string]string{"university": kazatu, "email": "late@kazatu.kz"}); w.Code != 202 {
		t.Fatal(w.Code)
	}
	exec(t, `update student_verify_codes set expires_at = now() - interval '1 second' where user_id = $1`, u)
	if w := do(t, "POST", "/api/me/verification/email/confirm", u, map[string]string{"code": "123456"}); w.Code != 400 {
		t.Fatalf("expired code: %d", w.Code)
	}
}

// ---------- card ----------

func verifyNow(t *testing.T, uid int64) {
	t.Helper()
	exec(t, `insert into student_verifications (user_id, method, status, university, verified_at, expires_at) values ($1, 'manual', 'verified', $2, now(), now() + interval '200 days')`, uid, kazatu)
}

func TestCardTokenAndCheck(t *testing.T) {
	testdb.Need(t)
	t.Setenv("CARD_CHECKS_PER_MIN", "1000")
	verified, plain := newUser(t, "student"), newUser(t, "student")
	verifyNow(t, verified)
	if w := do(t, "GET", "/api/card/token", 0, nil); w.Code != 401 {
		t.Fatalf("anonymous token: %d", w.Code)
	}
	w := do(t, "GET", "/api/card/token", verified, nil)
	if w.Code != 200 {
		t.Fatalf("token: %d %s", w.Code, w.Body)
	}
	tk := w.json(t)
	tok := tk["token"].(string)
	if tk["verified"] != true || !strings.Contains(tk["url"].(string), "/v?t="+tok) || tk["secondsLeft"].(float64) > CardWindow {
		t.Fatalf("token body: %v", tk)
	}
	check := func(body any) map[string]any {
		t.Helper()
		w := do(t, "POST", "/api/card/check", 0, body)
		if w.Code != 200 {
			t.Fatalf("check: %d %s", w.Code, w.Body)
		}
		return w.json(t)
	}
	res := check(map[string]string{"token": tok, "purpose": "discount", "ref": "d1"})
	if res["result"] != "valid" || res["verified"] != true || res["name"] != "Айгерім Б." || res["university"] != kazatu || res["verifiedUntil"] == nil {
		t.Fatalf("valid: %v", res)
	}
	if strings.Contains(w.Body.String()+fmtAny(res), "Бекова") {
		t.Fatal("full surname leaked")
	}
	if count(t, `select count(*) from card_scans where user_id = $1 and purpose = 'discount' and ref = 'd1' and verified`, verified) != 1 {
		t.Fatal("scan not logged")
	}
	// unverified students have a card too; the check says so
	ptok := do(t, "GET", "/api/card/token", plain, nil).json(t)["token"].(string)
	if res := check(map[string]string{"token": ptok}); res["result"] != "valid" || res["verified"] != false || res["verifiedUntil"] != nil {
		t.Fatalf("unverified: %v", res)
	}
	// expired (replayed outside the window): no personal data at all
	old := MakeCardToken(verified, time.Now().Add(-5*time.Minute))
	if res := check(map[string]string{"token": old}); res["result"] != "expired" || res["name"] != nil || res["university"] != nil {
		t.Fatalf("expired: %v", res)
	}
	forged := tok[:len(tok)-2] + "AA"
	if forged == tok {
		forged = tok[:len(tok)-2] + "BB"
	}
	if res := check(map[string]string{"token": forged}); res["result"] != "invalid" || res["name"] != nil {
		t.Fatalf("forged: %v", res)
	}
	// a deleted account's card stops working
	gone := newUser(t, "student")
	gtok := MakeCardToken(gone, time.Now())
	exec(t, `update users set deleted_at = now() where id = $1`, gone)
	if res := check(map[string]string{"token": gtok}); res["result"] != "invalid" {
		t.Fatalf("deleted: %v", res)
	}
	for _, body := range []string{`{`, `{"token": 5}`, `{"token":"x","purpose":"spy"}`, `{"token":"x","ref":"a b"}`, `{"token":"` + strings.Repeat("a", 200) + `"}`, `{"token":"\u0000"}`} {
		if w := raw(t, "POST", "/api/card/check", 0, []byte(body), "application/json", ""); w.Code != 400 {
			t.Fatalf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	// hostile origin is refused like every write
	r := httptest.NewRequest("POST", "/api/card/check", strings.NewReader(`{"token":"`+tok+`"}`))
	r.Header.Set("Origin", "https://evil.example")
	mux := http.NewServeMux()
	Routes(mux)
	ww := httptest.NewRecorder()
	mux.ServeHTTP(ww, r)
	if ww.Code != 403 {
		t.Fatalf("bad origin: %d", ww.Code)
	}
}

func fmtAny(v any) string { b, _ := json.Marshal(v); return string(b) }

func TestCardCheckRateLimited(t *testing.T) {
	testdb.Need(t)
	t.Setenv("CARD_CHECKS_PER_MIN", "3")
	u := newUser(t, "student")
	tok := MakeCardToken(u, time.Now())
	for i := 0; i < 3; i++ {
		if w := raw(t, "POST", "/api/card/check", 0, []byte(`{"token":"`+tok+`"}`), "application/json", "203.0.113.77"); w.Code != 200 {
			t.Fatalf("check %d: %d", i, w.Code)
		}
	}
	if w := raw(t, "POST", "/api/card/check", 0, []byte(`{"token":"`+tok+`"}`), "application/json", "203.0.113.77"); w.Code != 429 || w.Header().Get("Retry-After") == "" {
		t.Fatalf("4th check from one IP: %d", w.Code)
	}
	// per card: many IPs cannot hammer one student's card either
	t.Setenv("CARD_CHECKS_PER_MIN", "1000")
	t.Setenv("CARD_CHECKS_PER_CARD_MIN", "2")
	v := newUser(t, "student")
	vt := MakeCardToken(v, time.Now())
	codes := []int{}
	for i := 0; i < 3; i++ {
		codes = append(codes, raw(t, "POST", "/api/card/check", 0, []byte(`{"token":"`+vt+`"}`), "application/json", "198.51.100."+string(rune('1'+i))).Code)
	}
	if codes[0] != 200 || codes[1] != 200 || codes[2] != 429 {
		t.Fatalf("per card: %v", codes)
	}
}

func TestCardNeedsConsentAndSwitch(t *testing.T) {
	testdb.Need(t)
	u := newUser(t, "student")
	exec(t, `update users set consent_at = null where id = $1`, u)
	if w := do(t, "GET", "/api/card/token", u, nil); w.Code != 403 {
		t.Fatalf("no consent: %d", w.Code)
	}
	t.Setenv("FEATURE_VERIFY", "off")
	for _, p := range []string{"/api/card/token", "/api/me/verification", "/api/console/verifications"} {
		if w := do(t, "GET", p, u, nil); w.Code != 404 {
			t.Fatalf("switch off %s: %d", p, w.Code)
		}
	}
	verifyNow(t, u)
	if ok, until, _ := Status(ctx(), u); ok || until != nil {
		t.Fatal("badge while switched off")
	}
}

// ---------- manual queue ----------

func pngBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 40, 30))
	for x := 0; x < 40; x++ {
		img.Set(x, x%30, color.RGBA{200, 10, 10, 255})
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestManualQueue(t *testing.T) {
	testdb.Need(t)
	t.Setenv("UPLOAD_DIR", t.TempDir())
	student, other, admin := newUser(t, "student"), newUser(t, "student"), newUser(t, "admin")
	staff, foreignStaff := newUser(t, "university_staff"), newUser(t, "university_staff")
	exec(t, `insert into university_staff (user_id, university, granted_by) values ($1, $2, $3), ($4, 'Astana IT University', $3)`, staff, kazatu, admin, foreignStaff)

	if w := do(t, "POST", "/api/me/verification/request", 0, map[string]string{}); w.Code != 401 {
		t.Fatalf("anonymous: %d", w.Code)
	}
	if w := do(t, "POST", "/api/me/verification/request", student, map[string]string{"note": strings.Repeat("ж", 301)}); w.Code != 400 {
		t.Fatalf("long note: %d", w.Code)
	}
	if w := raw(t, "POST", "/api/me/verification/request/photo", student, pngBytes(t), "image/png", ""); w.Code != 404 {
		t.Fatalf("photo without a request: %d %s", w.Code, w.Body)
	}
	w := do(t, "POST", "/api/me/verification/request", student, map[string]string{"note": "ВТ-21, 3 курс"})
	if w.Code != 201 || w.json(t)["verification"].(map[string]any)["status"] != "pending" {
		t.Fatalf("request: %d %s", w.Code, w.Body)
	}
	if w := do(t, "POST", "/api/me/verification/request", student, map[string]string{}); w.Code != 409 || w.code() != "already_pending" {
		t.Fatalf("second request: %d %s", w.Code, w.Body)
	}
	if w := raw(t, "POST", "/api/me/verification/request/photo", student, []byte("<svg/>"), "image/svg+xml", ""); w.Code != 400 {
		t.Fatalf("svg: %d", w.Code)
	}
	if w := raw(t, "POST", "/api/me/verification/request/photo", student, pngBytes(t), "image/png", ""); w.Code != 201 {
		t.Fatalf("photo: %d %s", w.Code, w.Body)
	}
	var photo string
	_ = db.Tx(ctx(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx(), `select photo from student_verifications where user_id = $1 and status = 'pending'`, student).Scan(&photo)
	})
	file := filepath.Join(PhotoDir(), photo)
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("photo not stored: %v", err)
	}

	// admin-only queue: a student and a moderator-less user get 403
	for _, p := range []string{"/api/console/verifications", "/api/console/verifications/1/photo"} {
		if w := do(t, "GET", p, other, nil); w.Code != 403 {
			t.Fatalf("student %s: %d", p, w.Code)
		}
	}
	if w := do(t, "POST", "/api/console/verifications/1", other, map[string]bool{"approve": true}); w.Code != 403 {
		t.Fatalf("student decide: %d", w.Code)
	}
	if w := do(t, "GET", "/api/console/verifications", 0, nil); w.Code != 401 {
		t.Fatalf("anonymous queue: %d", w.Code)
	}
	// admin sees it; staff of another university does not and cannot decide
	w = do(t, "GET", "/api/console/verifications", admin, nil)
	items := w.json(t)["items"].([]any)
	var id float64
	for _, it := range items {
		m := it.(map[string]any)
		if m["note"] == "ВТ-21, 3 курс" {
			id = m["id"].(float64)
			if m["hasPhoto"] != true || m["photoUrl"] == nil || m["name"] != "Айгерім Бекова" {
				t.Fatalf("item: %v", m)
			}
		}
	}
	if id == 0 {
		t.Fatalf("admin queue: %s", w.Body)
	}
	path := "/api/console/verifications/" + fmtAny(int64(id))
	if w := do(t, "GET", "/api/console/verifications", foreignStaff, nil); len(w.json(t)["items"].([]any)) != 0 {
		t.Fatalf("foreign staff sees: %s", w.Body)
	}
	if w := do(t, "POST", path, foreignStaff, map[string]bool{"approve": true}); w.Code != 403 {
		t.Fatalf("foreign staff decide: %d", w.Code)
	}
	if w := do(t, "GET", path+"/photo", foreignStaff, nil); w.Code != 403 {
		t.Fatalf("foreign staff photo: %d", w.Code)
	}
	if w := do(t, "GET", path+"/photo", staff, nil); w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("staff photo: %d %v", w.Code, w.Header())
	}
	// bad input
	for _, body := range []string{`{}`, `{"approve":"yes"}`, `{"approve":false}`, `{"approve":false,"reason":"   "}`, `{`} {
		if w := raw(t, "POST", path, staff, []byte(body), "application/json", ""); w.Code != 400 {
			t.Fatalf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	if w := do(t, "POST", "/api/console/verifications/999999999", admin, map[string]bool{"approve": true}); w.Code != 404 {
		t.Fatalf("missing: %d", w.Code)
	}
	if w := do(t, "POST", "/api/console/verifications/abc", admin, map[string]bool{"approve": true}); w.Code != 404 {
		t.Fatalf("bad id: %d", w.Code)
	}
	// staff of the student's university approves: verified, photo gone, notified, audited
	if w := do(t, "POST", path, staff, map[string]any{"approve": true}); w.Code != 200 {
		t.Fatalf("approve: %d %s", w.Code, w.Body)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("photo survived the decision: %v", err)
	}
	if count(t, `select count(*) from student_verifications where user_id = $1 and status = 'verified' and photo is null and reviewer_id = $2 and expires_at > now()`, student, staff) != 1 {
		t.Fatal("not verified")
	}
	if _, ok := notified.Load("verify-decision:" + fmtAny(int64(id))); !ok {
		t.Fatal("student not notified")
	}
	if count(t, `select count(*) from audit_log where action = 'student_verify_approve' and actor_id = $1 and target_id = $2`, staff, student) != 1 {
		t.Fatal("not audited")
	}
	if w := do(t, "POST", path, admin, map[string]any{"approve": false, "reason": "late"}); w.Code != 409 {
		t.Fatalf("decided twice: %d", w.Code)
	}
	if w := do(t, "POST", "/api/me/verification/request", student, map[string]string{}); w.Code != 409 || w.code() != "already_verified" {
		t.Fatalf("request while verified: %d %s", w.Code, w.Body)
	}

	// rejection with a reason, then a resubmit; an admin cannot judge their own request
	if w := do(t, "POST", "/api/me/verification/request", other, map[string]string{}); w.Code != 201 {
		t.Fatalf("other request: %d", w.Code)
	}
	var oid int64
	_ = db.Tx(ctx(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx(), `select id from student_verifications where user_id = $1 and status = 'pending'`, other).Scan(&oid)
	})
	if w := do(t, "POST", "/api/console/verifications/"+fmtAny(oid), admin, map[string]any{"approve": false, "reason": "Фото анық емес"}); w.Code != 200 {
		t.Fatalf("reject: %d %s", w.Code, w.Body)
	}
	st := do(t, "GET", "/api/me/verification", other, nil).json(t)["verification"].(map[string]any)
	if st["status"] != "rejected" || st["reason"] != "Фото анық емес" {
		t.Fatalf("rejected state: %v", st)
	}
	if w := do(t, "POST", "/api/me/verification/request", other, map[string]string{}); w.Code != 201 {
		t.Fatalf("resubmit after rejection: %d", w.Code)
	}
	if w := do(t, "DELETE", "/api/me/verification/request", other, nil); w.Code != 200 {
		t.Fatalf("cancel: %d", w.Code)
	}
	if w := do(t, "DELETE", "/api/me/verification/request", other, nil); w.Code != 404 {
		t.Fatalf("cancel twice: %d", w.Code)
	}
	if w := do(t, "POST", "/api/me/verification/request", admin, map[string]string{}); w.Code != 201 {
		t.Fatalf("admin request: %d", w.Code)
	}
	var aid int64
	_ = db.Tx(ctx(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx(), `select id from student_verifications where user_id = $1 and status = 'pending'`, admin).Scan(&aid)
	})
	if w := do(t, "POST", "/api/console/verifications/"+fmtAny(aid), admin, map[string]bool{"approve": true}); w.Code != 403 || w.code() != "own_request" {
		t.Fatalf("own request: %d %s", w.Code, w.Body)
	}
}

// ---------- Google Workspace ----------

func google(t *testing.T, uid int64, g auth.GoogleIdentity) {
	t.Helper()
	if err := db.Tx(ctx(), func(tx pgx.Tx) error { return googleIdentity(ctx(), tx, uid, g) }); err != nil {
		t.Fatal(err)
	}
}

func TestGoogleWorkspacePath(t *testing.T) {
	testdb.Need(t)
	// hd matches → verified instantly, university from the domain
	a := newUser(t, "student")
	google(t, a, auth.GoogleIdentity{Sub: "sub-a", Email: "25b78922@kazatu.edu.kz", HD: "kazatu.edu.kz", EmailVerified: true})
	if count(t, `select count(*) from student_verifications where user_id = $1 and status = 'verified' and method = 'google_workspace' and university = $2 and google_sub = 'sub-a'`, a, kazatu) != 1 {
		t.Fatal("hd match not verified")
	}
	// personal Gmail → not verified
	b := newUser(t, "student")
	google(t, b, auth.GoogleIdentity{Sub: "sub-b", Email: "someone@gmail.com", EmailVerified: true})
	// email_verified = false → rejected even with a matching hd
	google(t, b, auth.GoogleIdentity{Sub: "sub-b", Email: "b@kazatu.edu.kz", HD: "kazatu.edu.kz", EmailVerified: false})
	// an hd that disagrees with the mailbox (a forged-looking pair) → nothing
	google(t, b, auth.GoogleIdentity{Sub: "sub-b", Email: "b@gmail.com", HD: "kazatu.edu.kz", EmailVerified: true})
	if count(t, `select count(*) from student_verifications where user_id = $1`, b) != 0 {
		t.Fatal("verified without a university Workspace account")
	}
	// no hd, but the verified email's domain is a university's → verified
	c := newUser(t, "student")
	google(t, c, auth.GoogleIdentity{Sub: "sub-c", Email: "c@stud.kazatu.edu.kz", EmailVerified: true})
	if ok, _, _ := Status(ctx(), c); !ok {
		t.Fatal("verified email domain without hd")
	}
	// another university's domain maps to that university only when it is in its list
	d := newUser(t, "student")
	google(t, d, auth.GoogleIdentity{Sub: "sub-d", Email: "d@astanait.edu.kz", HD: "astanait.edu.kz", EmailVerified: true})
	if count(t, `select count(*) from student_verifications where user_id = $1`, d) != 0 {
		t.Fatal("unlisted university verified")
	}
	t.Setenv("VERIFY_DOMAINS_JSON", `{"Astana IT University": ["astanait.edu.kz"]}`)
	google(t, d, auth.GoogleIdentity{Sub: "sub-d", Email: "d@astanait.edu.kz", HD: "astanait.edu.kz", EmailVerified: true})
	if count(t, `select count(*) from student_verifications where user_id = $1 and status = 'verified' and university = 'Astana IT University'`, d) != 1 {
		t.Fatal("listed university not mapped")
	}

	// later sign-ins with the same Google account renew it into the next academic year; nothing else does
	exp := AcademicYearEnd(time.Now())
	Now = func() time.Time { return exp.Add(-10 * 24 * time.Hour) } // 10 days before the end
	defer func() { Now = time.Now }()
	google(t, a, auth.GoogleIdentity{Sub: "sub-a", Email: "25b78922@kazatu.edu.kz", HD: "kazatu.edu.kz", EmailVerified: true})
	var got time.Time
	_ = db.Tx(ctx(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx(), `select expires_at from student_verifications where user_id = $1 and status = 'verified'`, a).Scan(&got)
	})
	if !got.Equal(exp.AddDate(1, 0, 0)) {
		t.Fatalf("renewal: %v, want %v", got, exp.AddDate(1, 0, 0))
	}
	// unlinked Google (no more sign-ins): the row keeps its expiry, the reminder goes out, and then it runs out
	exec(t, `update student_verifications set expires_at = $2 where user_id = $1 and status = 'verified'`, c, exp)
	n := 0
	err := db.Tx(ctx(), func(tx pgx.Tx) error { var err error; n, err = Remind(ctx(), tx, Now()); return err })
	if err != nil || n < 1 {
		t.Fatalf("remind: %d %v", n, err)
	}
	Now = func() time.Time { return exp.Add(time.Hour) }
	if ok, _, _ := Status(ctx(), c); ok {
		t.Fatal("expired verification still counts")
	}
	if st := do(t, "GET", "/api/me/verification", c, nil).json(t)["verification"].(map[string]any); st["status"] != "expired" {
		t.Fatalf("expired state: %v", st)
	}
}

func TestReminderOnce(t *testing.T) {
	testdb.Need(t)
	u := newUser(t, "student")
	exec(t, `insert into student_verifications (user_id, method, status, university, verified_at, expires_at) values ($1, 'email', 'verified', $2, now(), now() + interval '13 days')`, u, kazatu)
	far := newUser(t, "student")
	exec(t, `insert into student_verifications (user_id, method, status, university, verified_at, expires_at) values ($1, 'email', 'verified', $2, now(), now() + interval '40 days')`, far, kazatu)
	run := func() int {
		n := 0
		if err := db.Tx(ctx(), func(tx pgx.Tx) error { var err error; n, err = Remind(ctx(), tx, time.Now()); return err }); err != nil {
			t.Fatal(err)
		}
		return n
	}
	run()
	if count(t, `select count(*) from student_verifications where user_id = $1 and reminded_at is not null`, u) != 1 ||
		count(t, `select count(*) from student_verifications where user_id = $1 and reminded_at is not null`, far) != 0 {
		t.Fatal("reminder targets")
	}
	if run() != 0 {
		t.Fatal("reminder sent twice")
	}
}

func TestStateIsOwnOnly(t *testing.T) {
	testdb.Need(t)
	a, b := newUser(t, "student"), newUser(t, "student")
	verifyNow(t, a)
	// RLS: b's session cannot read a's rows; the badge function says only yes/no
	var rows, badge int
	err := db.WithUser(ctx(), b, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx(), `select count(*) from student_verifications where user_id = $1`, a).Scan(&rows); err != nil {
			return err
		}
		return tx.QueryRow(ctx(), `select count(*) from (select 1 where app_student_verified($1)) t`, a).Scan(&badge)
	})
	if err != nil || rows != 0 || badge != 1 {
		t.Fatalf("rls: rows %d badge %d %v", rows, badge, err)
	}
	if count(t, `select count(*) from information_schema.role_table_grants where grantee = 'app_user' and table_name = 'student_verify_codes'`) != 0 {
		t.Fatal("codes readable by app_user")
	}
}
