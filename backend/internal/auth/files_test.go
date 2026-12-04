package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

// filesAsk is the edge Caddy's forward_auth call: GET (or HEAD) FilesPath with the original request's headers.
func filesAsk(t *testing.T, method string, mod func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, FilesPath, nil)
	r.Header.Set("X-Forwarded-Uri", "/files/swr/148_IELTS.pdf")
	r.Header.Set("Range", "bytes=0-262143")
	if mod != nil {
		mod(r)
	}
	w := httptest.NewRecorder()
	mux().ServeHTTP(w, r)
	return w
}

func withBearer(tok string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+tok) }
}

func TestFilesCheckAnonymousAndBadTokens(t *testing.T) {
	filesOK.reset()
	for name, mod := range map[string]func(*http.Request){
		"no session":   nil,
		"junk cookie":  withCookie(&http.Cookie{Name: CookieName, Value: "x.y"}),
		"junk bearer":  withBearer("x.y"),
		"empty bearer": func(r *http.Request) { r.Header.Set("Authorization", "Bearer ") },
		"basic auth":   func(r *http.Request) { r.SetBasicAuth("a", "b") },
	} {
		w := filesAsk(t, "GET", mod)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s: status %d, want 401", name, w.Code)
		}
		if cc := w.Header().Get("Cache-Control"); cc != "no-store" {
			t.Errorf("%s: Cache-Control %q", name, cc)
		}
	}
}

func TestFilesCheckCookieBearerBlockedDeleted(t *testing.T) {
	testdb.Need(t)
	filesOK.reset()
	tg := 7000 + ipSeq.Add(1)
	w, out := loginWebApp(t, tg)
	c := sessionCookie(t, w)
	tok := out["token"].(string)
	id := int64(out["user"].(map[string]any)["id"].(float64))

	// both session kinds pass, GET and HEAD; nothing is refreshed or set on the answer (Caddy drops a 2xx's headers)
	for name, mod := range map[string]func(*http.Request){"cookie": withCookie(c), "bearer": withBearer(tok)} {
		for _, m := range []string{"GET", "HEAD"} {
			filesOK.reset()
			rw := filesAsk(t, m, mod)
			if rw.Code != http.StatusNoContent || rw.Body.Len() != 0 {
				t.Fatalf("%s %s: status %d body %q", name, m, rw.Code, rw.Body)
			}
			if rw.Header().Get("Set-Cookie") != "" || rw.Header().Get(TokenHeader) != "" {
				t.Fatalf("%s %s: refreshed the session: %v", name, m, rw.Header())
			}
		}
	}
	// consent is not needed to read the library
	if count(t, "select count(*) from users where id = $1 and consent_at is null", id) != 1 {
		t.Fatal("fixture: the account should not have consented yet")
	}

	// a restricted account gets 403, also after it passed once (once the remembered pass runs out)
	exec(t, "insert into user_blocks (user_id, reason) values ($1, 'файлдарды таратты')", id)
	filesOK.reset()
	if rw := filesAsk(t, "GET", withCookie(c)); rw.Code != http.StatusForbidden {
		t.Fatalf("blocked: status %d %s", rw.Code, rw.Body)
	}
	exec(t, "delete from user_blocks where user_id = $1", id)

	// a deleted account: 401 once the remembered pass runs out
	if rw := filesAsk(t, "GET", withBearer(tok)); rw.Code != http.StatusNoContent {
		t.Fatalf("unblocked: status %d", rw.Code)
	}
	exec(t, "update users set deleted_at = now() where id = $1", id)
	if !filesOK.has(tok, time.Now().Add(filesOKFor-time.Second)) {
		t.Fatal("a pass should be remembered for filesOKFor")
	}
	if filesOK.has(tok, time.Now().Add(filesOKFor+time.Second)) {
		t.Fatal("a pass must expire after filesOKFor")
	}
	if rw := filesAsk(t, "GET", withBearer(tok)); rw.Code != http.StatusUnauthorized {
		t.Fatalf("deleted (pass expired): status %d", rw.Code)
	}
}

func TestFilesCheckStopsAtLogout(t *testing.T) {
	testdb.Need(t)
	filesOK.reset()
	w, _ := loginWebApp(t, 7500+ipSeq.Add(1))
	c := sessionCookie(t, w)
	if rw := filesAsk(t, "GET", withCookie(c)); rw.Code != http.StatusNoContent {
		t.Fatalf("signed in: status %d", rw.Code)
	}
	if lw := post(t, "/api/auth/logout", map[string]bool{}, func(r *http.Request) { r.AddCookie(c) }); lw.Code != 200 {
		t.Fatal(lw.Body)
	}
	// the same (copied) cookie is refused at once, not only after the remembered pass runs out
	if rw := filesAsk(t, "GET", withCookie(c)); rw.Code != http.StatusUnauthorized {
		t.Fatalf("after logout: status %d", rw.Code)
	}
}

func TestFilesOKCacheIsBounded(t *testing.T) {
	c := &okCache{m: map[[32]byte]time.Time{}}
	now := time.Now()
	for i := range filesOKMax + 10 {
		c.add(string(rune(i))+"tok", now)
	}
	if len(c.m) > filesOKMax {
		t.Fatalf("cache grew to %d", len(c.m))
	}
}
