package oppremind

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

func TestMain(m *testing.M) {
	os.Setenv("SESSION_SECRET", strings.Repeat("t", 48))
	os.Setenv("RATE_WRITE_PER_MIN", "100000")
	os.Setenv("ALLOWED_HOSTS", "localhost")
	os.Exit(testdb.Main(m, "oppremind"))
}

var seq atomic.Int64

func bg() context.Context { return context.Background() }

func newUser(t *testing.T) int64 {
	t.Helper()
	testdb.Need(t)
	var id int64
	n := seq.Add(1)
	err := db.Tx(bg(), func(tx pgx.Tx) error {
		return tx.QueryRow(bg(), `insert into users (telegram_id, name, role, consent_at, bot_inactive)
			values ($1, $2, 'student', now(), true) returning id`, 880000+n, fmt.Sprintf("Студент%d", n)).Scan(&id)
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := db.Tx(bg(), func(tx pgx.Tx) error { return tx.QueryRow(bg(), sql, args...).Scan(&n) }); err != nil {
		t.Fatal(err)
	}
	return n
}

func do(t *testing.T, method, path string, uid int64, body any) *httptest.ResponseRecorder {
	t.Helper()
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	r := httptest.NewRequest(method, path, bytes.NewReader(b))
	r.Header.Set("Origin", "http://localhost")
	if uid != 0 {
		tok, err := auth.Sign(auth.Claims{UserID: uid, Version: 1, Exp: time.Now().Add(time.Hour).Unix()})
		if err != nil {
			t.Fatal(err)
		}
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: tok})
	}
	m := http.NewServeMux()
	Routes(m)
	w := httptest.NewRecorder()
	m.ServeHTTP(w, r)
	return w
}

func in(days int) string { return Now().In(almaty).AddDate(0, 0, days).Format("2006-01-02") }

func body(dl string) map[string]any {
	return map[string]any{"title": map[string]string{"kk": "Грант", "ru": "Грант РУ"}, "deadline": dl}
}

func TestRemindersAreCreatedOnlyOnRequest(t *testing.T) {
	u := newUser(t)
	// the student exists, has the site open, saved nothing server side: no reminder rows
	if n := count(t, `select count(*) from reminders where user_id = $1`, u); n != 0 {
		t.Fatalf("rows without an ask: %d", n)
	}
	if w := do(t, "PUT", "/api/me/opp-reminders/f-12", u, body(in(5))); w.Code != 200 {
		t.Fatalf("put: %d %s", w.Code, w.Body)
	}
	if w := do(t, "PUT", "/api/me/opp-reminders/f-12", u, body(in(6))); w.Code != 200 { // a retry or a moved deadline
		t.Fatalf("put again: %d", w.Code)
	}
	if n := count(t, `select count(*) from reminders where user_id = $1 and status = 'active' and title_ru = 'Грант РУ'`, u); n != 1 {
		t.Fatalf("one active row, got %d", n)
	}
	w := do(t, "GET", "/api/me/opp-reminders", u, nil)
	var got struct {
		Items []struct{ ID, Deadline string }
	}
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if len(got.Items) != 1 || got.Items[0].ID != "f-12" || got.Items[0].Deadline != in(6) {
		t.Fatalf("list: %s", w.Body)
	}
	if w := do(t, "DELETE", "/api/me/opp-reminders/f-12", u, nil); w.Code != 200 {
		t.Fatalf("delete: %d", w.Code)
	}
	if w := do(t, "DELETE", "/api/me/opp-reminders/f-12", u, nil); w.Code != 200 {
		t.Fatalf("delete is idempotent: %d", w.Code)
	}
	if n := count(t, `select count(*) from reminders where user_id = $1`, u); n != 0 {
		t.Fatalf("rows after off: %d", n)
	}
}

func TestRemindersAreOwnAndValidated(t *testing.T) {
	a, b := newUser(t), newUser(t)
	if w := do(t, "PUT", "/api/me/opp-reminders/x1", 0, body(in(5))); w.Code != 401 {
		t.Fatalf("anonymous: %d", w.Code)
	}
	do(t, "PUT", "/api/me/opp-reminders/x1", a, body(in(5)))
	if w := do(t, "GET", "/api/me/opp-reminders", b, nil); strings.Contains(w.Body.String(), "x1") {
		t.Fatalf("another student's reminder leaked: %s", w.Body)
	}
	do(t, "DELETE", "/api/me/opp-reminders/x1", b, nil) // does nothing to a's row
	if n := count(t, `select count(*) from reminders where user_id = $1`, a); n != 1 {
		t.Fatalf("a's row survived: %d", n)
	}
	for name, c := range map[string]struct {
		path string
		body any
		code int
	}{
		"past deadline": {"/api/me/opp-reminders/x2", body(in(-1)), 400},
		"bad date":      {"/api/me/opp-reminders/x2", body("2026-13-40"), 400},
		"bad id":        {"/api/me/opp-reminders/a%20b", body(in(5)), 400},
		"no title":      {"/api/me/opp-reminders/x2", map[string]any{"deadline": in(5)}, 400},
		"far future":    {"/api/me/opp-reminders/x2", body(in(365 * 5)), 400},
	} {
		if w := do(t, "PUT", c.path, a, c.body); w.Code != c.code {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
}

func TestReminderCap(t *testing.T) {
	u := newUser(t)
	for i := 0; i < MaxPerUser; i++ {
		if w := do(t, "PUT", fmt.Sprintf("/api/me/opp-reminders/c%d", i), u, body(in(10))); w.Code != 200 {
			t.Fatalf("put %d: %d", i, w.Code)
		}
	}
	if w := do(t, "PUT", "/api/me/opp-reminders/over", u, body(in(10))); w.Code != 400 {
		t.Fatalf("over the cap: %d", w.Code)
	}
	if w := do(t, "PUT", "/api/me/opp-reminders/c0", u, body(in(11))); w.Code != 200 {
		t.Fatalf("an existing one can still move: %d", w.Code)
	}
}
