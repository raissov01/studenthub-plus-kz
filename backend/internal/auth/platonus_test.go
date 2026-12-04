package auth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

const (
	testPlatonusKey  = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"
	testPlatonusPass = "Pa55-w0rd-NEVER-STORED"
)

// fakePlatonus is a mini Platonus: /rest/api/login answers 406 to Accept: application/json (like the real Tomcat),
// 400 + invalid for a wrong pair, success with sid + auth_token otherwise; /rest/probe needs the session headers.
type fakePlatonus struct {
	srv        *httptest.Server
	logins     atomic.Int64
	probes     atomic.Int64
	certWrites atomic.Int64
	trap       atomic.Int64 // hits of the redirect target
	mu         sync.Mutex
	acceptSeen []string
	onLogin    func()
	revoked    bool // /rest/probe answers 401 while set
	sidSeq     atomic.Int64
	// expireBelow: sessions numbered below it are expired (a token that ran out); newer logins work
	expireBelow atomic.Int64
	// newPass: the student changed the Platonus password to this (empty = testPlatonusPass)
	newPass atomic.Value
}

func newPlatonus(t *testing.T) *fakePlatonus {
	t.Helper()
	return newPlatonusWithLoginHook(t, nil)
}

func newPlatonusWithLoginHook(t *testing.T, beforeLogin func(string)) *fakePlatonus {
	t.Helper()
	f := &fakePlatonus{}
	trap := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { f.trap.Add(1) }))
	t.Cleanup(trap.Close)
	f.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/login":
			f.logins.Add(1)
			f.mu.Lock()
			f.acceptSeen = append(f.acceptSeen, r.Header.Get("Accept"))
			f.mu.Unlock()
			if r.Header.Get("Accept") == "application/json" {
				w.WriteHeader(http.StatusNotAcceptable)
				return
			}
			var in struct{ Login, Password string }
			_ = json.NewDecoder(r.Body).Decode(&in)
			if beforeLogin != nil {
				beforeLogin(in.Login)
			}
			switch {
			case strings.HasPrefix(in.Login, "redir"):
				http.Redirect(w, r, trap.URL+"/steal", http.StatusFound)
			case strings.HasPrefix(in.Login, "html"):
				w.Header().Set("Content-Type", "text/html")
				w.Write([]byte("<html>maintenance</html>"))
			case strings.HasPrefix(in.Login, "weird"):
				w.Write([]byte(`{"login_status":"locked"}`))
			case strings.HasPrefix(in.Login, "notokens"):
				w.Write([]byte(`{"login_status":"success"}`))
			case strings.HasPrefix(in.Login, "nostatus"): // a token without login_status is not a success
				w.Write([]byte(`{"sid":"sid-x","auth_token":"tok-x"}`))
			case strings.HasPrefix(in.Login, "onlysid"):
				w.Write([]byte(`{"login_status":"success","sid":"sid-x"}`))
			case strings.HasPrefix(in.Login, "down"):
				w.WriteHeader(http.StatusBadGateway)
			case in.Password != f.pass():
				w.WriteHeader(http.StatusBadRequest)
				w.Write([]byte(`{"login_status":"invalid"}`))
			default:
				n := f.sidSeq.Add(1)
				f.mu.Lock()
				onLogin := f.onLogin
				f.mu.Unlock()
				if onLogin != nil {
					onLogin()
				}
				http.SetCookie(w, &http.Cookie{Name: "JSESSIONID", Value: "js-SECRET"})
				http.SetCookie(w, &http.Cookie{Name: "plt_auth_cookie", Value: "pa-SECRET"})
				http.SetCookie(w, &http.Cookie{Name: "plt_lang", Value: "ru"})
				json.NewEncoder(w).Encode(map[string]any{"login_status": "success", "sid": fmt.Sprintf("sid-%d-SECRET", n), "auth_token": fmt.Sprintf("tok-%d-SECRET", n)})
			}
		case PlatonusHealthPath, "/rest/known", "/rest/test-certificate-write":
			if r.Method == http.MethodPost && r.URL.Path == "/rest/test-certificate-write" {
				f.certWrites.Add(1)
			}
			f.probes.Add(1)
			f.mu.Lock()
			revoked := f.revoked
			f.mu.Unlock()
			var n int64
			fmt.Sscanf(r.Header.Get("token"), "tok-%d-SECRET", &n)
			if revoked || n < f.expireBelow.Load() || r.Header.Get("sid") == "" || r.Header.Get("token") == "" ||
				!strings.Contains(r.Header.Get("Cookie"), "JSESSIONID=js-SECRET") || !strings.Contains(r.Header.Get("Cookie"), "plt_auth_cookie=pa-SECRET") ||
				strings.Contains(r.Header.Get("Cookie"), "plt_lang") {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Write([]byte(`{"personID":1}`))
		default: // like the real one: unknown paths are 403 with an nginx "404" page
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte("<html>404 Not Found nginx</html>"))
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakePlatonus) pass() string {
	if p, _ := f.newPass.Load().(string); p != "" {
		return p
	}
	return testPlatonusPass
}

// use points the bridge at the fake (id "testuni") and restores everything afterwards.
func (f *fakePlatonus) use(t *testing.T) PlatonusUniversity {
	t.Helper()
	oldReg, oldHTTP := platonusRegistry, platonusHTTP
	uni := PlatonusUniversity{ID: "testuni", Name: "Test", Names: map[string]string{"kk": "Test"}, BaseURL: f.srv.URL}
	platonusRegistry = []PlatonusUniversity{uni}
	c := f.srv.Client()
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	platonusHTTP = c
	t.Cleanup(func() { platonusRegistry, platonusHTTP = oldReg, oldHTTP })
	t.Setenv("FEATURE_PLATONUS_LOGIN", "true")
	t.Setenv("FEATURE_PLATONUS_IMPORT", "true")
	t.Setenv("PLATONUS_UNIVERSITIES", "testuni")
	t.Setenv("PLATONUS_SESSION_KEY", testPlatonusKey)
	return uni
}

func TestPlatonusLoginProtocol(t *testing.T) {
	f := newPlatonus(t)
	uni := f.use(t)
	ctx := context.Background()

	// the fake really 406s on Accept: application/json (the behaviour we must dodge)
	req, _ := http.NewRequest("POST", f.srv.URL+platonusLoginPath, strings.NewReader(`{}`))
	req.Header.Set("Accept", "application/json")
	if resp, err := platonusHTTP.Do(req); err != nil || resp.StatusCode != 406 {
		t.Fatalf("fake should answer 406: %v %v", resp, err)
	}
	f.acceptSeen = nil

	s, err := platonusLogin(ctx, uni, "student", testPlatonusPass)
	if err != nil || s.sid == "" || s.authToken == "" || s.login != "student" {
		t.Fatalf("success: %+v %v", s, err)
	}
	if len(f.acceptSeen) != 1 || f.acceptSeen[0] != "*/*" {
		t.Fatalf("Accept sent: %v", f.acceptSeen)
	}
	if _, err := platonusLogin(ctx, uni, "student", "wrong"); !errors.Is(err, errPlatonusCreds) {
		t.Fatalf("invalid: %v", err)
	}
	if _, err := platonusLogin(ctx, uni, "redirect-me", testPlatonusPass); !errors.Is(err, errPlatonusDown) || f.trap.Load() != 0 {
		t.Fatalf("redirect must not be followed: %v trap=%d", err, f.trap.Load())
	}
	for _, login := range []string{"html-page", "weird-status", "notokens-1", "nostatus-1", "onlysid-1"} {
		if _, err := platonusLogin(ctx, uni, login, testPlatonusPass); !errors.Is(err, errPlatonusUnexpected) {
			t.Fatalf("%s: want unexpected, got %v", login, err)
		}
	}
	if _, err := platonusLogin(ctx, uni, "down-1", testPlatonusPass); !errors.Is(err, errPlatonusDown) {
		t.Fatalf("5xx: %v", err)
	}
}

func TestPlatonusRegistryIsHTTPSHostOnly(t *testing.T) {
	for _, u := range platonusRegistry {
		h := u.Host()
		if !strings.HasPrefix(u.BaseURL, "https://") || strings.ContainsAny(h, ":/@") || strings.Trim(h, "0123456789.") == "" {
			t.Errorf("%s: %q must be a plain https hostname (no port, no IP)", u.ID, u.BaseURL)
		}
	}
}

func TestPlatonusSessionCrypto(t *testing.T) {
	key, _ := hex.DecodeString(testPlatonusKey)
	in := storedSession{Host: "platonus.kazatu.kz", SID: "sid-1", AuthToken: "tok-1", Cookies: map[string]string{"JSESSIONID": "j1"}}
	ct, err := encryptPlatonusSession(7, in, key)
	if err != nil || !strings.HasPrefix(ct, "v1:") || strings.Contains(ct, "sid-1") {
		t.Fatalf("encrypt: %q %v", ct, err)
	}
	out, err := decryptPlatonusSession(7, ct, key)
	if err != nil || out.SID != in.SID || out.AuthToken != in.AuthToken || out.Cookies["JSESSIONID"] != "j1" {
		t.Fatalf("round trip: %+v %v", out, err)
	}
	if _, err := decryptPlatonusSession(8, ct, key); err == nil {
		t.Fatal("another user's id must not decrypt the row")
	}
	parts := strings.Split(ct, ":")
	tampered := parts[0] + ":" + parts[1] + ":" + flipBase64(parts[2])
	if _, err := decryptPlatonusSession(7, tampered, key); err == nil {
		t.Fatal("tampered ciphertext decrypted")
	}
	if _, err := decryptPlatonusSession(7, "v2:"+parts[1]+":"+parts[2], key); err == nil {
		t.Fatal("unknown version decrypted")
	}
	other := bytes.Repeat([]byte{1}, 32)
	if _, err := decryptPlatonusSession(7, ct, other); err == nil {
		t.Fatal("wrong key decrypted")
	}
	if _, err := encryptPlatonusSession(7, in, nil); !errors.Is(err, ErrPlatonusNotConfigured) {
		t.Fatalf("missing key: %v", err)
	}
	if _, err := decryptPlatonusSession(7, ct, nil); !errors.Is(err, ErrPlatonusNotConfigured) {
		t.Fatalf("missing key on decrypt: %v", err)
	}
	t.Setenv("PLATONUS_SESSION_KEY", "")
	if PlatonusSessionKey() != nil {
		t.Fatal("empty key must be nil")
	}
	t.Setenv("PLATONUS_SESSION_KEY", "abc")
	if PlatonusSessionKey() != nil {
		t.Fatal("short key must be nil")
	}
}

func flipBase64(s string) string {
	b := []byte(s)
	if b[0] == 'A' {
		b[0] = 'B'
	} else {
		b[0] = 'A'
	}
	return string(b)
}

func TestMaskPlatonusLogin(t *testing.T) {
	for in, want := range map[string]string{"beknazar.li": "b.***li", "ab": "a.***", "": "***", "student01": "s.***01"} {
		if got := maskPlatonusLogin(in); got != want {
			t.Errorf("%q: %q want %q", in, got, want)
		}
	}
}

/* ---------- through the routes (needs Postgres) ---------- */

var tgSeq atomic.Int64

// platonusUser: a signed-in Telegram student who has given the consent.
func platonusUser(t *testing.T) *http.Cookie {
	t.Helper()
	w, out := loginWebApp(t, 7_100_000+tgSeq.Add(1))
	exec(t, `update users set consent_at = now(), is_adult = true where id = $1`, userIDOf(t, out))
	return sessionCookie(t, w)
}

func connBodyUni(uni, login, pass string) map[string]any {
	return map[string]any{"university": uni, "login": login, "password": pass, "import": []string{"session"}}
}
func connBody(login, pass string) map[string]any { return connBodyUni("testuni", login, pass) }

func platonusCall(t *testing.T, method, path string, body any, c *http.Cookie) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(body)
	r := httptest.NewRequest(method, path, bytes.NewReader(b))
	r.Header.Set("Origin", "https://studenthub-plus-kz.vercel.app")
	r.Host = "studenthub-plus-kz.vercel.app"
	r.Header.Set("X-Real-Ip", uniqueIP())
	if c != nil {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	mux().ServeHTTP(w, r)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func pErrCode(out map[string]any) string {
	if e, ok := out["error"].(map[string]any); ok {
		s, _ := e["code"].(string)
		return s
	}
	return ""
}

func userIDOf(t *testing.T, out map[string]any) int64 {
	t.Helper()
	u, _ := out["user"].(map[string]any)
	id, _ := u["id"].(float64)
	if id == 0 {
		t.Fatalf("no user id in %v", out)
	}
	return int64(id)
}

func TestPlatonusConnectStatusDisconnect(t *testing.T) {
	testdb.Need(t)
	f := newPlatonus(t)
	f.use(t)
	var logs bytes.Buffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	c := platonusUser(t)
	login := fmt.Sprintf("Stud%d.li", tgSeq.Load())

	if code, out := platonusCall(t, "GET", "/api/me/platonus", nil, c); code != 200 || out["connected"] != false || out["status"] != "none" {
		t.Fatalf("status before: %d %v", code, out)
	}
	code, out := platonusCall(t, "POST", "/api/me/platonus", connBody(login, testPlatonusPass), c)
	if code != 200 {
		t.Fatalf("connect: %d %v", code, out)
	}
	imp, _ := out["platonusImport"].(map[string]any)
	if imp["status"] != "active" {
		t.Fatalf("platonusImport: %v", out)
	}
	uid := userIDOf(t, out)

	code, st := platonusCall(t, "GET", "/api/me/platonus", nil, c)
	if code != 200 || st["connected"] != true || st["status"] != "active" || st["loginMask"] == "" || st["connectedAt"] == nil {
		t.Fatalf("status: %d %v", code, st)
	}
	raw, _ := json.Marshal(st)
	for _, secret := range []string{"SECRET", "ciphertext", "v1:", testPlatonusPass, "auth_token"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("status leaks %q: %s", secret, raw)
		}
	}

	// at rest: no plaintext password, login, sid or token in any column of the link or the user row
	var rowText string
	err := db.Tx(context.Background(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `select (select row(l.*)::text from platonus_links l where user_id = $1)
			|| (select row(u.*)::text from users u where id = $1)`, uid).Scan(&rowText)
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{testPlatonusPass, "SECRET", strings.ToLower(login)} {
		if strings.Contains(rowText, secret) {
			t.Fatalf("stored rows contain plaintext %q", secret)
		}
	}
	if strings.Contains(logs.String(), testPlatonusPass) || strings.Contains(logs.String(), "SECRET") {
		t.Fatalf("log leaks a secret: %s", logs.String())
	}

	// the Client: the session is attached, then Platonus drops every session -> one automatic re-login, still refused
	// -> expired
	conn, err := OpenPlatonusConn(context.Background(), uid)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Health(context.Background()); err != nil {
		t.Fatalf("health: %v", err)
	}
	// an unknown path is 403 while the session is fine: handed back as it is, the link stays active
	unknown, _ := http.NewRequest("GET", conn.URL("/rest/nope"), nil)
	if resp, err := conn.Do(unknown); err != nil || resp.StatusCode != 403 {
		t.Fatalf("unknown path: %v %v", resp, err)
	}
	if _, st := platonusCall(t, "GET", "/api/me/platonus", nil, c); st["status"] != "active" {
		t.Fatalf("a lone 403 must not expire the session: %v", st)
	}
	foreign, _ := http.NewRequest("GET", "https://evil.example/rest/known", nil)
	if _, err := conn.Do(foreign); err == nil || errors.Is(err, ErrSessionExpired) {
		t.Fatalf("a request to another host must be refused: %v", err)
	}
	plain, _ := http.NewRequest("GET", strings.Replace(conn.URL("/rest/known"), "https://", "http://", 1), nil)
	if _, err := conn.Do(plain); err == nil {
		t.Fatal("http must be refused")
	}
	logins := f.logins.Load()
	f.mu.Lock()
	f.revoked = true
	f.mu.Unlock()
	known, _ := http.NewRequest("GET", conn.URL("/rest/known"), nil)
	if _, err := conn.Do(known); !errors.Is(err, ErrSessionExpired) {
		t.Fatalf("want ErrSessionExpired, got %v", err)
	}
	if f.logins.Load() != logins+1 {
		t.Fatalf("automatic re-logins: %d, want exactly 1", f.logins.Load()-logins)
	}
	if _, st := platonusCall(t, "GET", "/api/me/platonus", nil, c); st["status"] != "expired" || st["connected"] != false {
		t.Fatalf("status after 401: %v", st)
	}
	if _, err := OpenPlatonusConn(context.Background(), uid); !errors.Is(err, ErrSessionExpired) {
		t.Fatalf("open expired: %v", err)
	}

	// signing in again (same Platonus account) makes it active
	f.mu.Lock()
	f.revoked = false
	f.mu.Unlock()
	if code, out := platonusCall(t, "POST", "/api/me/platonus", connBody(login, testPlatonusPass), c); code != 200 {
		t.Fatalf("reconnect: %d %v", code, out)
	}
	if _, st := platonusCall(t, "GET", "/api/me/platonus", nil, c); st["status"] != "active" {
		t.Fatalf("after reconnect: %v", st)
	}

	// a row copied to another user does not open
	c2 := platonusUser(t)
	_, who := platonusCall(t, "GET", "/api/me", nil, c2)
	_ = who
	var other int64
	err = db.Tx(context.Background(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `select max(id) from users`).Scan(&other)
	})
	if err != nil || other == uid {
		t.Fatalf("second user: %d %v", other, err)
	}
	exec(t, `insert into platonus_links(user_id,host,login_mask,session_ciphertext) select $2,host,login_mask,session_ciphertext from platonus_links where user_id=$1`, uid, other)
	if _, err := OpenPlatonusConn(context.Background(), other); err == nil || errors.Is(err, ErrSessionExpired) {
		t.Fatalf("copied row must fail to decrypt: %v", err)
	}

	// disconnect
	if code, out := platonusCall(t, "DELETE", "/api/me/platonus", nil, c); code != 200 || out["connected"] != false {
		t.Fatalf("disconnect: %d %v", code, out)
	}
	if n := count(t, `select count(*) from platonus_links where user_id = $1`, uid); n != 0 {
		t.Fatal("link row survived")
	}
	if _, err := OpenPlatonusConn(context.Background(), uid); !errors.Is(err, ErrPlatonusNotConnected) {
		t.Fatalf("open after disconnect: %v", err)
	}
	if code, _ := platonusCall(t, "GET", "/api/me/platonus", nil, nil); code != 401 {
		t.Fatalf("anonymous status: %d", code)
	}
}

func TestPlatonusTakenAndErrors(t *testing.T) {
	testdb.Need(t)
	f := newPlatonus(t)
	f.use(t)
	a, b := platonusUser(t), platonusUser(t)
	login := fmt.Sprintf("shared%d", tgSeq.Load())
	body := connBody(login, testPlatonusPass)
	if code, out := platonusCall(t, "POST", "/api/me/platonus", body, a); code != 200 {
		t.Fatalf("first link: %d %v", code, out)
	}
	if code, out := platonusCall(t, "POST", "/api/me/platonus", body, b); code != 409 || pErrCode(out) != "platonus_taken" {
		t.Fatalf("second link: %d %v", code, out)
	}

	cases := []struct {
		name, login, pass, uni string
		code                   int
		want                   string
	}{
		{"wrong password", "wrongpw1", "nope", "testuni", 401, "platonus_invalid"},
		{"unexpected html", "html-1", testPlatonusPass, "testuni", 502, "platonus_unexpected"},
		{"unknown status", "weird-1", testPlatonusPass, "testuni", 502, "platonus_unexpected"},
		{"token without status", "nostatus-2", testPlatonusPass, "testuni", 502, "platonus_unexpected"},
		{"no tokens", "notokens-1", testPlatonusPass, "testuni", 502, "platonus_unexpected"},
		{"unavailable", "down-1", testPlatonusPass, "testuni", 503, "platonus_unavailable"},
		{"redirect", "redir-1", testPlatonusPass, "testuni", 503, "platonus_unavailable"},
		{"unknown university", "x1", testPlatonusPass, "nope", 400, "platonus_university"},
	}
	for _, tc := range cases {
		code, out := platonusCall(t, "POST", "/api/me/platonus", connBodyUni(tc.uni, tc.login, tc.pass), b)
		if code != tc.code || pErrCode(out) != tc.want {
			t.Errorf("%s: %d %v", tc.name, code, out)
		}
	}
	if f.trap.Load() != 0 {
		t.Fatal("redirect was followed")
	}
}

func TestPlatonusMissingKeyAndSwitches(t *testing.T) {
	testdb.Need(t)
	f := newPlatonus(t)
	f.use(t)
	c := platonusUser(t)
	t.Setenv("PLATONUS_SESSION_KEY", "")
	before := f.logins.Load()
	code, out := platonusCall(t, "POST", "/api/me/platonus", connBody("nokey1", testPlatonusPass), c)
	if code != 503 || pErrCode(out) != "platonus_not_configured" || f.logins.Load() != before {
		t.Fatalf("missing key: %d %v logins %d->%d (the password must not leave the server)", code, out, before, f.logins.Load())
	}
	if code, out := platonusCall(t, "GET", "/api/me/platonus", nil, c); code != 503 || pErrCode(out) != "platonus_not_configured" {
		t.Fatalf("status without key: %d %v", code, out)
	}
	if code, out, ck := signIn(t, "nokey1", testPlatonusPass); code != 200 || ck == nil || out["platonusImport"] != nil {
		t.Fatalf("plain sign-in without storage key: %d %v", code, out)
	}
	if PlatonusConnectEnabled() {
		t.Fatal("connect must not be offered without the key")
	}
	t.Setenv("PLATONUS_SESSION_KEY", testPlatonusKey)
	t.Setenv("FEATURE_PLATONUS_IMPORT", "false")
	if code, _ := platonusCall(t, "GET", "/api/me/platonus", nil, c); code != 404 {
		t.Fatalf("import off: %d", code)
	}
	t.Setenv("FEATURE_PLATONUS_LOGIN", "false")
	if code, _ := platonusCall(t, "GET", "/api/me/platonus", nil, c); code != 404 {
		t.Fatalf("login off: %d", code)
	}
}

// Audit 2026-12-04 H2: with both switches off (and even without the session key) a student can still delete the
// stored encrypted session and password; nothing is sent to Platonus.
func TestPlatonusDisconnectWhileSwitchedOff(t *testing.T) {
	testdb.Need(t)
	f := newPlatonus(t)
	f.use(t)
	c := platonusUser(t)
	code, out := platonusCall(t, "POST", "/api/me/platonus", connBody(fmt.Sprintf("Off%d.li", tgSeq.Add(1)), testPlatonusPass), c)
	if code != 200 {
		t.Fatalf("connect: %d %v", code, out)
	}
	uid := userIDOf(t, out)
	links := func() (n int) {
		_ = db.Tx(context.Background(), func(tx pgx.Tx) error {
			return tx.QueryRow(context.Background(), `select count(*) from platonus_links where user_id = $1`, uid).Scan(&n)
		})
		return n
	}
	if links() != 1 {
		t.Fatal("no stored link after connect")
	}
	t.Setenv("FEATURE_PLATONUS_LOGIN", "false")
	t.Setenv("FEATURE_PLATONUS_IMPORT", "false")
	t.Setenv("PLATONUS_SESSION_KEY", "")
	before := f.logins.Load()
	if code, _ := platonusCall(t, "GET", "/api/me/platonus", nil, c); code != 404 {
		t.Fatalf("status while off: %d", code)
	}
	code, out = platonusCall(t, "DELETE", "/api/me/platonus", nil, c)
	if code != 200 || out["connected"] != false {
		t.Fatalf("disconnect while off: %d %v", code, out)
	}
	if links() != 0 {
		t.Fatal("the encrypted session/password row is still stored")
	}
	if f.logins.Load() != before {
		t.Fatal("disconnect called Platonus")
	}
	// idempotent, and still signed-in + same-origin only
	if code, _ := platonusCall(t, "DELETE", "/api/me/platonus", nil, c); code != 200 {
		t.Fatalf("second disconnect: %d", code)
	}
	if code, _ := platonusCall(t, "DELETE", "/api/me/platonus", nil, nil); code != 401 {
		t.Fatalf("anonymous disconnect: %d", code)
	}
}

func TestPlatonusPerLoginLimitAndReset(t *testing.T) {
	testdb.Need(t)
	f := newPlatonus(t)
	f.use(t)
	c := platonusUser(t)
	try := func(login, pass string) (int, string) {
		code, out := platonusCall(t, "POST", "/api/me/platonus", connBody(login, pass), c)
		return code, pErrCode(out)
	}
	ok := fmt.Sprintf("reset%d", tgSeq.Add(1))
	for i := 0; i < 4; i++ {
		if code, _ := try(ok, "bad"); code != 401 {
			t.Fatalf("try %d: %d", i, code)
		}
	}
	if code, e := try(ok, testPlatonusPass); code != 200 {
		t.Fatalf("5th (correct) try: %d %s", code, e)
	}
	// the correct login cleared the pair counter: wrong tries are counted afresh
	for i := 0; i < 4; i++ {
		if code, _ := try(ok, "bad"); code != 401 {
			t.Fatalf("after reset try %d: %d", i, code)
		}
	}
	locked := fmt.Sprintf("locked%d", tgSeq.Add(1))
	for i := 0; i < 5; i++ {
		try(locked, "bad")
	}
	before := f.logins.Load()
	if code, e := try(locked, testPlatonusPass); code != 429 || e != "rate_limited" || f.logins.Load() != before {
		t.Fatalf("6th try: %d %s", code, e)
	}
}

/* ---------- the review round ---------- */

func uniHits(t *testing.T, key string) int {
	t.Helper()
	return count(t, `select coalesce(sum(hits), 0)::int from rate_limits where key = $1`, key)
}

// A flood on one login must not eat the university's budget: only attempts that reach Platonus bump p:uni:.
func TestPlatonusLoginFloodDoesNotExhaustUniversity(t *testing.T) {
	testdb.Need(t)
	f := newPlatonus(t)
	f.use(t)
	c := platonusUser(t)
	uniKey := "p:uni:testuni"
	beforeHits, beforeCalls := uniHits(t, uniKey), f.logins.Load()
	login := fmt.Sprintf("flood%d", tgSeq.Add(1))
	limited := 0
	for i := 0; i < 40; i++ { // each from its own IP (platonusCall uses a fresh one)
		if code, _ := platonusCall(t, "POST", "/api/me/platonus", connBody(login, "bad"), c); code == 429 {
			limited++
		}
	}
	if limited != 35 {
		t.Fatalf("429s: %d, want 35 (5 real tries)", limited)
	}
	if d := uniHits(t, uniKey) - beforeHits; d != 5 || f.logins.Load()-beforeCalls != 5 {
		t.Fatalf("university counter +%d for %d real Platonus calls (want 5 and 5)", d, f.logins.Load()-beforeCalls)
	}
}

func TestPlatonusSubjectIsKeyed(t *testing.T) {
	t.Setenv("SESSION_SECRET", strings.Repeat("k", 48))
	a, err := PlatonusSubject("platonus.kazatu.kz", "25b0001@kazatu.edu.kz")
	if err != nil {
		t.Fatal(err)
	}
	plain := sha256.Sum256([]byte("platonus.kazatu.kz:25b0001@kazatu.edu.kz"))
	if len(a) != 64 || a == hex.EncodeToString(plain[:]) {
		t.Fatalf("subject must not be the plain sha256: %s", a)
	}
	if b, _ := PlatonusSubject("PLATONUS.kazatu.kz", "25b0001@kazatu.edu.kz"); a != b {
		t.Fatal("host case must not matter")
	}
	t.Setenv("PLATONUS_SUBJECT_KEY", testPlatonusKey)
	if c, _ := PlatonusSubject("platonus.kazatu.kz", "25b0001@kazatu.edu.kz"); c == a {
		t.Fatal("another key must give another subject")
	}
}

func signIn(t *testing.T, login, pass string, kinds ...string) (int, map[string]any, *http.Cookie) {
	t.Helper()
	body := connBodyUni("testuni", login, pass)
	if kinds == nil {
		delete(body, "import")
	} else {
		body["import"] = kinds
	}
	b, _ := json.Marshal(body)
	r := httptest.NewRequest("POST", "/api/auth/platonus", bytes.NewReader(b))
	r.Header.Set("Origin", "https://studenthub-plus-kz.vercel.app")
	r.Host = "studenthub-plus-kz.vercel.app"
	r.Header.Set("X-Real-Ip", uniqueIP())
	w := httptest.NewRecorder()
	mux().ServeHTTP(w, r)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	var ck *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == CookieName {
			ck = c
		}
	}
	return w.Code, out, ck
}

func TestPlatonusSignInSignupRelogin(t *testing.T) {
	testdb.Need(t)
	f := newPlatonus(t)
	f.use(t)
	login := fmt.Sprintf("Sign%d@Kazatu.edu.kz", tgSeq.Add(1))
	var synced []int64
	oldHook := OnPlatonusSessionStored
	t.Cleanup(func() { OnPlatonusSessionStored = oldHook })
	OnPlatonusSessionStored = func(uid int64) { synced = append(synced, uid) }

	// wrong password: no account, no cookie
	if code, out, ck := signIn(t, login, "bad"); code != 401 || ck != nil || pErrCode(out) != "platonus_invalid" {
		t.Fatalf("wrong password: %d %v", code, out)
	}
	// first sign-in = signup: no consent yet, so nothing is kept
	code, out, ck := signIn(t, login, testPlatonusPass)
	if code != 200 || ck == nil || out["needsConsent"] != true || out["platonusImport"] != nil {
		t.Fatalf("signup: %d %v", code, out)
	}
	if !ck.HttpOnly || !ck.Secure {
		t.Fatalf("cookie flags: %+v", ck)
	}
	uid := userIDOf(t, out)
	u := out["user"].(map[string]any)
	if u["email"] != nil || u["telegramId"] != nil || u["platonusLinked"] != true || u["universityVerified"] == nil {
		t.Fatalf("platonus-only account: %v", u)
	}
	if whoami(ck) != fmt.Sprint(uid) {
		t.Fatal("the cookie does not sign in")
	}
	if n := count(t, `select count(*) from audit_log where action = 'platonus_signup' and target_id = $1`, uid); n != 1 {
		t.Fatalf("platonus_signup audit rows: %d", n)
	}
	if n := count(t, `select count(*) from platonus_links where user_id = $1`, uid); n != 0 {
		t.Fatal("stored before the consent")
	}

	// the same account again, other case: same id, still no new signup
	code, out, _ = signIn(t, strings.ToUpper(login), testPlatonusPass)
	if code != 200 || userIDOf(t, out) != uid {
		t.Fatalf("re-login: %d %v", code, out)
	}
	if n := count(t, `select count(*) from audit_log where action = 'platonus_signup' and target_id = $1`, uid); n != 1 {
		t.Fatal("a re-login must not sign up again")
	}

	// opted in but consent not given yet: skipped, nothing stored
	code, out, _ = signIn(t, login, testPlatonusPass, "session")
	if imp, _ := out["platonusImport"].(map[string]any); code != 200 || imp["status"] != "skipped" {
		t.Fatalf("opt-in before consent: %d %v", code, out)
	}
	if n := count(t, `select count(*) from platonus_links where user_id = $1`, uid); n != 0 {
		t.Fatal("session stored before the consent")
	}
	// After general consent, only an explicit connection request stores credentials and starts sync.
	exec(t, `update users set consent_at = now(), is_adult = true where id = $1`, uid)
	for _, kinds := range [][]string{nil, {}, {"other"}} {
		code, out, ck = signIn(t, login, testPlatonusPass, kinds...)
		if code != 200 || ck == nil || whoami(ck) != fmt.Sprint(uid) || out["platonusImport"] != nil {
			t.Fatalf("plain sign-in (%v): %d %v", kinds, code, out)
		}
	}
	if n := count(t, `select count(*) from platonus_links where user_id = $1`, uid); n != 0 || len(synced) != 0 {
		t.Fatalf("unexpected retention or sync before opt-in: %d links, %v", n, synced)
	}
	code, out, _ = signIn(t, login, testPlatonusPass, "session")
	if imp, _ := out["platonusImport"].(map[string]any); code != 200 || imp["status"] != "active" {
		t.Fatalf("opt-in after consent: %d %v", code, out)
	}
	if n := count(t, `select count(*) from platonus_links where user_id = $1 and status = 'active' and password_ciphertext like 'pw1:%'`, uid); n != 1 {
		t.Fatal("session + password not stored")
	}

	// An unchecked sign-in preserves an existing connection, including its original credentials.
	exec(t, `update platonus_links set connected_at = '2000-01-01T00:00:00Z' where user_id = $1`, uid)
	code, out, ck = signIn(t, login, testPlatonusPass)
	if code != 200 || ck == nil || out["platonusImport"] != nil || len(synced) != 1 || synced[0] != uid {
		t.Fatalf("plain sign-in with existing link: %d %v, syncs %v", code, out, synced)
	}
	if n := count(t, `select count(*) from platonus_links where user_id = $1 and status = 'active'
		and connected_at = '2000-01-01T00:00:00Z' and password_ciphertext like 'pw1:%'`, uid); n != 1 {
		t.Fatal("existing connection was removed or replaced")
	}

	// a deleted account stays blocked
	exec(t, `update users set deleted_at = now() where id = $1`, uid)
	if code, out, ck := signIn(t, login, testPlatonusPass); code != 403 || ck != nil || pErrCode(out) != "account_blocked" {
		t.Fatalf("deleted: %d %v", code, out)
	}
}

func TestUsersHasIdentityCountsPlatonus(t *testing.T) {
	testdb.Need(t)
	err := db.Tx(context.Background(), func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), `insert into users (lang) values ('kk')`)
		return err
	})
	if err == nil {
		t.Fatal("a user without any identity must be refused")
	}
	exec(t, `insert into users (platonus_subject, lang) values (md5(random()::text) || md5(random()::text), 'kk')`)
}

func TestPlatonusUnlinkRules(t *testing.T) {
	testdb.Need(t)
	f := newPlatonus(t)
	f.use(t)

	// a Telegram student: DELETE forgets the session AND unlinks Platonus; they can connect again
	c := platonusUser(t)
	login := fmt.Sprintf("unlink%d", tgSeq.Add(1))
	code, out := platonusCall(t, "POST", "/api/me/platonus", connBody(login, testPlatonusPass), c)
	if code != 200 {
		t.Fatalf("connect: %d %v", code, out)
	}
	uid := userIDOf(t, out)
	if code, out := platonusCall(t, "DELETE", "/api/me/platonus", nil, c); code != 200 || out["signInKept"] != false {
		t.Fatalf("disconnect: %d %v", code, out)
	}
	if n := count(t, `select count(*) from users where id = $1 and platonus_subject is null and university_verified_id is null`, uid); n != 1 {
		t.Fatal("Platonus must be unlinked")
	}
	if code, out := platonusCall(t, "POST", "/api/me/platonus", connBody(login, testPlatonusPass), c); code != 200 {
		t.Fatalf("reconnect: %d %v", code, out)
	}

	// a Platonus-only account: the link is its only identity and stays; the session still goes
	code, so, ck := signIn(t, fmt.Sprintf("only%d", tgSeq.Add(1)), testPlatonusPass)
	if code != 200 {
		t.Fatal(so)
	}
	oid := userIDOf(t, so)
	exec(t, `update users set consent_at = now(), is_adult = true where id = $1`, oid)
	exec(t, `insert into platonus_links(user_id,host,login_mask,session_ciphertext) values ($1,'x.example','o.***','v1:x:y')`, oid)
	if code, out := platonusCall(t, "DELETE", "/api/me/platonus", nil, ck); code != 200 || out["signInKept"] != true {
		t.Fatalf("only identity: %d %v", code, out)
	}
	if n := count(t, `select count(*) from users where id = $1 and platonus_subject is not null`, oid); n != 1 {
		t.Fatal("the only identity must stay")
	}
	if n := count(t, `select count(*) from platonus_links where user_id = $1`, oid); n != 0 {
		t.Fatal("the session must be forgotten")
	}
}

func TestPlatonusDisabledUniversityIsNotUsed(t *testing.T) {
	testdb.Need(t)
	f := newPlatonus(t)
	f.use(t)
	c := platonusUser(t)
	_, out := platonusCall(t, "POST", "/api/me/platonus", connBody(fmt.Sprintf("dis%d", tgSeq.Add(1)), testPlatonusPass), c)
	uid := userIDOf(t, out)
	if _, err := OpenPlatonusConn(context.Background(), uid); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PLATONUS_UNIVERSITIES", "someone-else")
	if _, err := OpenPlatonusConn(context.Background(), uid); !errors.Is(err, ErrPlatonusNotConnected) {
		t.Fatalf("a switched-off university must not be used: %v", err)
	}
}

func TestPlatonusLinkMetadataReadableCiphertextNot(t *testing.T) {
	testdb.Need(t)
	f := newPlatonus(t)
	f.use(t)
	c := platonusUser(t)
	_, out := platonusCall(t, "POST", "/api/me/platonus", connBody(fmt.Sprintf("meta%d", tgSeq.Add(1)), testPlatonusPass), c)
	uid := userIDOf(t, out)
	err := db.WithUser(context.Background(), uid, func(tx pgx.Tx) error {
		// the exact statement of the data export (me.go "platonusLink")
		var rows []byte
		return tx.QueryRow(context.Background(), `select coalesce(jsonb_agg(to_jsonb(t)), '[]'::jsonb) from (select host, login_mask, status, connected_at, last_checked_at, expires_hint from platonus_links where user_id = app_user_id()) t`).Scan(&rows)
	})
	if err != nil {
		t.Fatalf("own metadata: %v", err)
	}
	err = db.WithUser(context.Background(), uid, func(tx pgx.Tx) error {
		var ct string
		return tx.QueryRow(context.Background(), `select session_ciphertext from platonus_links where user_id = app_user_id()`).Scan(&ct)
	})
	if err == nil {
		t.Fatal("app_user must not read the ciphertext")
	}
}

func TestGoogleUnlinkCountsPlatonusAsAnotherWayIn(t *testing.T) {
	testdb.Need(t)
	f := newPlatonus(t)
	f.use(t)
	t.Setenv("FEATURE_GOOGLE_LOGIN", "true")
	t.Setenv("GOOGLE_CLIENT_ID", "x.apps.googleusercontent.com")
	t.Setenv("GOOGLE_CLIENT_SECRET", "s")
	login := fmt.Sprintf("gl%d", tgSeq.Add(1))
	code, out, ck := signIn(t, login, testPlatonusPass)
	if code != 200 {
		t.Fatal(out)
	}
	uid := userIDOf(t, out)
	exec(t, `update users set google_sub = 'g-' || id::text where id = $1`, uid)
	if code, out := platonusCall(t, "DELETE", "/api/me/google", nil, ck); code != 200 || out["signedOut"] != true {
		t.Fatalf("unlink Google with Platonus as the other way in: %d %v", code, out)
	}
	if code, out := platonusCall(t, "DELETE", "/api/me/google", nil, ck); code != 401 {
		t.Fatalf("pre-unlink Platonus session should be ended: %d %v", code, out)
	}
	code, out, ck = signIn(t, login, testPlatonusPass)
	if code != 200 || userIDOf(t, out) != uid {
		t.Fatalf("sign in again with Platonus: %d %v", code, out)
	}
	if code, out := platonusCall(t, "DELETE", "/api/me/google", nil, ck); code != 200 || out["signedOut"] != false {
		t.Fatalf("second unlink is a no-op: %d %v", code, out)
	}
	if whoami(ck) != fmt.Sprint(uid) {
		t.Fatal("the no-op unlink ended a fresh session")
	}
}

/* ---------- automatic re-login (stored password) ---------- */

func connected(t *testing.T, f *fakePlatonus) (*http.Cookie, int64, string) {
	t.Helper()
	c := platonusUser(t)
	login := fmt.Sprintf("Relog%d.li", tgSeq.Add(1))
	code, out := platonusCall(t, "POST", "/api/me/platonus", connBody(login, testPlatonusPass), c)
	if code != 200 {
		t.Fatalf("connect: %d %v", code, out)
	}
	return c, userIDOf(t, out), login
}

func TestPlatonusAutoReloginOnExpiry(t *testing.T) {
	testdb.Need(t)
	f := newPlatonus(t)
	f.use(t)
	var logs bytes.Buffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	c, uid, _ := connected(t, f)
	var oldCT string
	_ = db.Tx(context.Background(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `select session_ciphertext from platonus_links where user_id = $1`, uid).Scan(&oldCT)
	})
	conn, err := OpenPlatonusConn(context.Background(), uid)
	if err != nil {
		t.Fatal(err)
	}
	// the token runs out
	f.expireBelow.Store(f.sidSeq.Load() + 1)
	logins := f.logins.Load()
	known, _ := http.NewRequest("GET", conn.URL("/rest/known"), nil)
	resp, err := conn.Do(known)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("retried call: %v %v", resp, err)
	}
	resp.Body.Close()
	if f.logins.Load() != logins+1 {
		t.Fatalf("re-logins %d", f.logins.Load()-logins)
	}
	var newCT string
	_ = db.Tx(context.Background(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `select session_ciphertext from platonus_links where user_id = $1 and status = 'active' and relogin_at is not null`, uid).Scan(&newCT)
	})
	if newCT == "" || newCT == oldCT {
		t.Fatal("new session not stored")
	}
	pinned, err := OpenPinnedPlatonusConn(context.Background(), uid)
	if err != nil || pinned.LinkGeneration() != conn.generation {
		t.Fatalf("refresh changed the explicit link generation: %v", err)
	}
	// another expiry within 10 minutes: no second re-login, the link is expired (password kept for later)
	f.expireBelow.Store(f.sidSeq.Load() + 1)
	conn2, err := OpenPlatonusConn(context.Background(), uid)
	if err != nil {
		t.Fatal(err)
	}
	known, _ = http.NewRequest("GET", conn2.URL("/rest/known"), nil)
	if _, err := conn2.Do(known); !errors.Is(err, ErrSessionExpired) {
		t.Fatalf("rate-limited re-login: %v", err)
	}
	if f.logins.Load() != logins+1 {
		t.Fatal("re-login not rate limited")
	}
	if n := count(t, `select count(*) from platonus_links where user_id = $1 and status = 'expired' and expired_reason = 'session' and password_ciphertext is not null`, uid); n != 1 {
		t.Fatal("expired state")
	}
	if strings.Contains(logs.String(), testPlatonusPass) || strings.Contains(logs.String(), "SECRET") {
		t.Fatalf("log leaks: %s", logs.String())
	}
	_, st := platonusCall(t, "GET", "/api/me/platonus", nil, c)
	raw, _ := json.Marshal(st)
	if strings.Contains(string(raw), testPlatonusPass) || strings.Contains(string(raw), "pw1:") || st["reason"] != "session" {
		t.Fatalf("status: %s", raw)
	}
}

func TestPinnedPlatonusCertificatePOSTDoesNotReloginOrReplay(t *testing.T) {
	testdb.Need(t)
	f := newPlatonus(t)
	f.use(t)
	_, uid, _ := connected(t, f)
	ctx := context.Background()
	conn, err := OpenPinnedPlatonusConn(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	f.expireBelow.Store(f.sidSeq.Load() + 1)
	logins := f.logins.Load()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, conn.URL("/rest/test-certificate-write"), strings.NewReader(`{"fixture":true}`))
	if err != nil {
		t.Fatal(err)
	}
	var prevented *PlatonusDispatchPrevented
	if _, err := conn.Do(req); !errors.Is(err, ErrSessionExpired) || errors.As(err, &prevented) {
		t.Fatalf("upstream expiry must remain ambiguous: %v", err)
	}
	if f.logins.Load() != logins || f.certWrites.Load() != 1 {
		t.Fatalf("expired mutation dispatched %d writes and %d re-logins", f.certWrites.Load(), f.logins.Load()-logins)
	}
	if _, err := OpenPinnedPlatonusConn(ctx, uid); !errors.Is(err, ErrSessionExpired) || f.logins.Load() != logins {
		t.Fatalf("opening an expired pinned session: %v", err)
	}
}

func TestPinnedPlatonusCertificatePOSTStopsAfterLinkReplacement(t *testing.T) {
	testdb.Need(t)
	f := newPlatonus(t)
	f.use(t)
	cookie, uid, _ := connected(t, f)
	ctx := context.Background()
	conn, err := OpenPinnedPlatonusConn(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	if code, _ := platonusCall(t, "DELETE", "/api/me/platonus", nil, cookie); code != 200 {
		t.Fatalf("unlink: HTTP %d", code)
	}
	code, _ := platonusCall(t, "POST", "/api/me/platonus", connBody("Another.Provider", testPlatonusPass), cookie)
	if code != 200 {
		t.Fatalf("replace link: HTTP %d", code)
	}
	logins := f.logins.Load()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, conn.URL("/rest/test-certificate-write"), strings.NewReader(`{"fixture":true}`))
	if err != nil {
		t.Fatal(err)
	}
	var prevented *PlatonusDispatchPrevented
	if _, err := conn.Do(req); !errors.As(err, &prevented) || !errors.Is(err, ErrSessionExpired) || f.certWrites.Load() != 0 || f.logins.Load() != logins {
		t.Fatalf("stale link dispatched a request: writes %d, relogins %d, err %v", f.certWrites.Load(), f.logins.Load()-logins, err)
	}
}

func TestPinnedPlatonusPDFReopensAfterExpiryInSameGeneration(t *testing.T) {
	testdb.Need(t)
	f := newPlatonus(t)
	f.use(t)
	_, uid, _ := connected(t, f)
	ctx := context.Background()
	original, err := OpenPinnedPlatonusReadConn(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	f.expireBelow.Store(f.sidSeq.Load() + 1)
	logins := f.logins.Load()
	get, err := http.NewRequestWithContext(ctx, http.MethodGet, original.URL("/rest/known"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := original.Do(get); !errors.Is(err, ErrSessionExpired) || f.logins.Load() != logins {
		t.Fatalf("expired read replayed or refreshed during dispatch: %v", err)
	}
	refreshed, err := OpenPinnedPlatonusReadConn(ctx, uid)
	if err != nil || refreshed.LinkGeneration() != original.LinkGeneration() || f.logins.Load() != logins+1 {
		t.Fatalf("read refresh changed generation or missed login: %v", err)
	}
	response, err := refreshed.Do(get)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || f.certWrites.Load() != 0 {
		t.Fatalf("refreshed read: status %d, certificate writes %d", response.StatusCode, f.certWrites.Load())
	}
}

func TestPlatonusRoutineRefreshCannotUseReplacementCredentials(t *testing.T) {
	testdb.Need(t)
	f := newPlatonus(t)
	f.use(t)
	ck, uid, _ := connected(t, f)
	ctx := context.Background()
	old, err := OpenPlatonusConn(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	if code, _ := platonusCall(t, "DELETE", "/api/me/platonus", nil, ck); code != 200 {
		t.Fatalf("unlink: HTTP %d", code)
	}
	if code, _ := platonusCall(t, "POST", "/api/me/platonus", connBody("Replacement.Provider", testPlatonusPass), ck); code != 200 {
		t.Fatalf("relink: HTTP %d", code)
	}
	logins := f.logins.Load()
	if err := old.Refresh(ctx); !errors.Is(err, ErrSessionExpired) || f.logins.Load() != logins {
		t.Fatalf("stale connection attempted refresh: %v", err)
	}
	current, err := OpenPinnedPlatonusConn(ctx, uid)
	if err != nil || current.LinkGeneration() == old.generation {
		t.Fatalf("stale refresh replaced or expired the new link: %v", err)
	}
}

func TestPlatonusRoutineRefreshCannotOverwriteLinkChangedDuringLogin(t *testing.T) {
	testdb.Need(t)
	f := newPlatonus(t)
	f.use(t)
	_, uid, _ := connected(t, f)
	ctx := context.Background()
	old, err := OpenPlatonusConn(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	const replacement = "v1:replacement:fixture"
	f.mu.Lock()
	f.onLogin = func() {
		exec(t, `update platonus_links set link_generation=gen_random_uuid(), session_ciphertext=$2 where user_id=$1`, uid, replacement)
	}
	f.mu.Unlock()
	if err := old.Refresh(ctx); !errors.Is(err, ErrSessionExpired) {
		t.Fatalf("stale refresh must lose the generation race: %v", err)
	}
	var ct string
	if err := db.QueryRow(ctx, `select session_ciphertext from platonus_links where user_id=$1`, uid).Scan(&ct); err != nil || ct != replacement {
		t.Fatalf("stale refresh wrote over the replacement session: %v", err)
	}
}

func TestPlatonusChangedPasswordDeletesIt(t *testing.T) {
	testdb.Need(t)
	f := newPlatonus(t)
	f.use(t)
	c, uid, _ := connected(t, f)
	conn, err := OpenPlatonusConn(context.Background(), uid)
	if err != nil {
		t.Fatal(err)
	}
	f.newPass.Store("another-password")
	t.Cleanup(func() { f.newPass.Store("") })
	f.expireBelow.Store(f.sidSeq.Load() + 1)
	if err := conn.Health(context.Background()); !errors.Is(err, ErrPlatonusPasswordChanged) || !errors.Is(err, ErrSessionExpired) {
		t.Fatalf("health: %v", err)
	}
	if n := count(t, `select count(*) from platonus_links where user_id = $1 and status = 'expired' and expired_reason = 'password_changed' and password_ciphertext is null`, uid); n != 1 {
		t.Fatal("password not deleted")
	}
	if _, st := platonusCall(t, "GET", "/api/me/platonus", nil, c); st["status"] != "expired" || st["reason"] != "password_changed" {
		t.Fatalf("status: %v", st)
	}
	if _, err := OpenPlatonusConn(context.Background(), uid); !errors.Is(err, ErrSessionExpired) {
		t.Fatalf("open: %v", err)
	}
	// app_user cannot read the column; disconnect wipes the row
	err = db.WithUser(context.Background(), uid, func(tx pgx.Tx) error {
		var s *string
		return tx.QueryRow(context.Background(), `select password_ciphertext from platonus_links where user_id = app_user_id()`).Scan(&s)
	})
	if err == nil {
		t.Fatal("app_user reads password_ciphertext")
	}
	if code, _ := platonusCall(t, "DELETE", "/api/me/platonus", nil, c); code != 200 || count(t, `select count(*) from platonus_links where user_id = $1`, uid) != 0 {
		t.Fatal("disconnect")
	}
}

func TestPlatonusCredsCrypto(t *testing.T) {
	t.Setenv("PLATONUS_SESSION_KEY", testPlatonusKey)
	t.Setenv("PLATONUS_PASSWORD_KEY", "")
	derived := PlatonusPasswordKey()
	if len(derived) != 32 || bytes.Equal(derived, PlatonusSessionKey()) {
		t.Fatal("derived key must differ from the session key")
	}
	ct, err := encryptPlatonusCreds(7, "25b@kazatu.edu.kz", []byte("p@ss"), derived)
	if err != nil || strings.Contains(ct, "p@ss") || strings.Contains(ct, "kazatu") {
		t.Fatalf("ct %q %v", ct, err)
	}
	if l, p, err := decryptPlatonusCreds(7, ct, derived); err != nil || l != "25b@kazatu.edu.kz" || string(p) != "p@ss" {
		t.Fatalf("round trip: %q %q %v", l, p, err)
	}
	if _, _, err := decryptPlatonusCreds(8, ct, derived); err == nil {
		t.Fatal("AAD: another user's row opened")
	}
	if _, _, err := decryptPlatonusCreds(7, ct, PlatonusSessionKey()); err == nil {
		t.Fatal("the session key opened the password")
	}
	t.Setenv("PLATONUS_PASSWORD_KEY", strings.Repeat("cd", 32))
	if bytes.Equal(PlatonusPasswordKey(), derived) {
		t.Fatal("PLATONUS_PASSWORD_KEY ignored")
	}
}
