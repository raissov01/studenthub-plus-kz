package tasks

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
	os.Setenv("CRON_SECRET", "cron-test-secret")
	os.Exit(testdb.Main(m, "tasks"))
}

var seq atomic.Int64

func bg() context.Context { return context.Background() }

// at is an Almaty wall-clock moment in November 2026.
func at(day, hour, minute int) time.Time { return time.Date(2026, 11, day, hour, minute, 0, 0, almaty) }

func withNow(t *testing.T, tm time.Time) {
	t.Helper()
	prev := Now
	Now = func() time.Time { return tm }
	t.Cleanup(func() { Now = prev })
}

func newUser(t *testing.T) int64 {
	t.Helper()
	testdb.Need(t)
	var id int64
	n := seq.Add(1)
	err := db.Tx(bg(), func(tx pgx.Tx) error {
		return tx.QueryRow(bg(), `insert into users (telegram_id, name, role, consent_at, bot_inactive)
			values ($1, $2, 'student', now(), true) returning id`, 770000+n, fmt.Sprintf("Студент%d", n)).Scan(&id)
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if err := db.Tx(bg(), func(tx pgx.Tx) error { _, err := tx.Exec(bg(), sql, args...); return err }); err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := db.Tx(bg(), func(tx pgx.Tx) error { return tx.QueryRow(bg(), sql, args...).Scan(&n) }); err != nil {
		t.Fatal(err)
	}
	return n
}

func raw(t *testing.T, method, path string, uid int64, body []byte, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, bytes.NewReader(body))
	r.Header.Set("Origin", "http://localhost")
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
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

func do(t *testing.T, method, path string, uid int64, body any) *httptest.ResponseRecorder {
	t.Helper()
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	return raw(t, method, path, uid, b, nil)
}

func errCode(w *httptest.ResponseRecorder) string {
	var v struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &v)
	return v.Error.Code
}

func inbox(t *testing.T, uid int64) int {
	return count(t, `select count(*) from notifications where user_id = $1 and category = 'deadlines'`, uid)
}

func runAt(t *testing.T, tm time.Time) Stats {
	t.Helper()
	st, err := RunReminders(bg(), tm)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestTimesAndText(t *testing.T) {
	eve, h2 := Times(at(20, 18, 0))
	if eve == nil || !eve.Equal(at(19, 19, 0)) || !h2.Equal(at(20, 16, 0)) {
		t.Fatalf("18:00: eve %v h2 %v", eve, h2)
	}
	// just after midnight: the 2-hour one is the evening before, still after 19:00
	eve, h2 = Times(at(20, 0, 30))
	if eve == nil || !eve.Equal(at(19, 19, 0)) || !h2.Equal(at(19, 22, 30)) {
		t.Fatalf("00:30: eve %v h2 %v", eve, h2)
	}
	// a UTC instant is placed on its Almaty day: 2026-11-19T20:00Z is 20 Nov 01:00 Almaty
	eve, _ = Times(time.Date(2026, 11, 19, 20, 0, 0, 0, time.UTC))
	if eve == nil || !eve.Equal(at(19, 19, 0)) {
		t.Fatalf("utc: eve %v", eve)
	}
	now := at(19, 19, 0)
	for _, c := range []struct {
		lang   string
		due    time.Time
		allDay bool
		want   string
	}{
		{"kk", at(20, 18, 0), false, "Еске салу: «СӨЖ 3» — мерзімі ертең 18:00."},
		{"ru", at(20, 18, 0), false, "Напоминание: «СӨЖ 3» — срок завтра 18:00."},
		{"kk", at(19, 23, 59), true, "Еске салу: «СӨЖ 3» — мерзімі бүгін."},
		{"ru", at(25, 9, 5), false, "Напоминание: «СӨЖ 3» — срок 25.11 09:05."},
	} {
		if got := Text(c.lang, "СӨЖ 3", c.due, c.allDay, now); got != c.want {
			t.Errorf("Text(%s, %v) = %q", c.lang, c.due, got)
		}
	}
}

func TestPutDeleteValidationAndOwnership(t *testing.T) {
	withNow(t, at(14, 12, 0))
	a, b := newUser(t), newUser(t)
	body := map[string]any{"title": "  СӨЖ 3:\tэссе ", "dueAt": at(20, 18, 0).Format(time.RFC3339)}
	if w := do(t, "PUT", "/api/me/task-reminders/dl1", 0, body); w.Code != 401 {
		t.Fatalf("anonymous: %d %s", w.Code, w.Body)
	}
	w := do(t, "PUT", "/api/me/task-reminders/dl1", a, body)
	if w.Code != 200 {
		t.Fatalf("put: %d %s", w.Code, w.Body)
	}
	var out struct {
		EveAt, H2At     time.Time
		EveSent, H2Sent bool
	}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if !out.EveAt.Equal(at(19, 19, 0)) || !out.H2At.Equal(at(20, 16, 0)) || out.EveSent || out.H2Sent {
		t.Fatalf("times: %s", w.Body)
	}
	// a retry (or an edit of the title) is the same row
	if w := do(t, "PUT", "/api/me/task-reminders/dl1", a, body); w.Code != 200 {
		t.Fatalf("retry: %d", w.Code)
	}
	if n := count(t, `select count(*) from task_reminders where user_id = $1 and title = 'СӨЖ 3: эссе'`, a); n != 1 {
		t.Fatalf("rows after retry: %d", n)
	}

	bad := []struct {
		key  string
		body string
		code string
	}{
		{"dl1", `{`, "bad_request"},
		{"dl1", `[]`, "bad_request"},
		{"dl1", `{"title":"x"}`, "bad_request"},
		{"dl1", `{"title":1,"dueAt":"2026-11-20T18:00:00+05:00"}`, "bad_request"},
		{"dl1", `{"title":"x","dueAt":20261120}`, "bad_request"},
		{"dl1", `{"title":"x\u0000","dueAt":"2026-11-20T18:00:00+05:00"}`, "bad_request"},
		{"dl1", `{"title":"   ","dueAt":"2026-11-20T18:00:00+05:00"}`, "invalid"},
		{"dl1", `{"title":"` + strings.Repeat("я", 201) + `","dueAt":"2026-11-20T18:00:00+05:00"}`, "invalid"},
		{"dl1", `{"title":"` + strings.Repeat("я", 5000) + `","dueAt":"2026-11-20T18:00:00+05:00"}`, "bad_request"},
		{"dl1", `{"title":"x","dueAt":"tomorrow"}`, "invalid"},
		{"dl1", `{"title":"x","dueAt":"2026-11-14T11:59:00+05:00"}`, "due_past"},
		{"dl1", `{"title":"x","dueAt":"2029-01-01T00:00:00+05:00"}`, "invalid"},
		{"dl1", `{"title":"x","dueAt":"2026-11-20T18:00:00+05:00","allDay":"yes"}`, "bad_request"},
		{"bad%20key", `{"title":"x","dueAt":"2026-11-20T18:00:00+05:00"}`, "bad_request"},
		{strings.Repeat("k", 65), `{"title":"x","dueAt":"2026-11-20T18:00:00+05:00"}`, "bad_request"},
	}
	for _, c := range bad {
		w := raw(t, "PUT", "/api/me/task-reminders/"+c.key, a, []byte(c.body), nil)
		if w.Code != 400 || errCode(w) != c.code {
			t.Errorf("%s %.60s: %d %s", c.key, c.body, w.Code, w.Body)
		}
	}
	if w := raw(t, "DELETE", "/api/me/task-reminders/bad%20key", a, nil, nil); w.Code != 400 {
		t.Fatalf("delete bad key: %d", w.Code)
	}

	// someone else's key is not found and stays; a write from a foreign site is refused
	if w := do(t, "DELETE", "/api/me/task-reminders/dl1", b, nil); w.Code != 404 {
		t.Fatalf("other user's delete: %d %s", w.Code, w.Body)
	}
	if w := raw(t, "DELETE", "/api/me/task-reminders/dl1", a, nil, map[string]string{"Origin": "https://evil.example"}); w.Code != 403 {
		t.Fatalf("foreign origin: %d", w.Code)
	}
	if count(t, `select count(*) from task_reminders where user_id = $1`, a) != 1 {
		t.Fatal("row lost")
	}
	// b may use the same key for its own task
	if w := do(t, "PUT", "/api/me/task-reminders/dl1", b, body); w.Code != 200 {
		t.Fatalf("same key, other user: %d", w.Code)
	}
	if w := do(t, "DELETE", "/api/me/task-reminders/dl1", a, nil); w.Code != 200 {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if w := do(t, "DELETE", "/api/me/task-reminders/dl1", a, nil); w.Code != 404 {
		t.Fatalf("second delete: %d", w.Code)
	}
	if count(t, `select count(*) from task_reminders where user_id = $1`, b) != 1 {
		t.Fatal("b's row was touched")
	}
	if w := do(t, "DELETE", "/api/me/task-reminders/dl1", 0, nil); w.Code != 401 {
		t.Fatalf("anonymous delete: %d", w.Code)
	}
}

func TestPutCapAndFeatureSwitch(t *testing.T) {
	withNow(t, at(14, 12, 0))
	u := newUser(t)
	exec(t, `insert into task_reminders (user_id, task_key, title, due_at, h2_at)
		select $1, 'k' || g, 't', now() + interval '3 days', now() + interval '2 days' from generate_series(1, $2::int) g`, u, MaxPerUser)
	body := map[string]any{"title": "one more", "dueAt": at(20, 18, 0).Format(time.RFC3339)}
	if w := do(t, "PUT", "/api/me/task-reminders/extra", u, body); w.Code != 400 || errCode(w) != "too_many" {
		t.Fatalf("cap: %d %s", w.Code, w.Body)
	}
	// an existing key may still be edited at the cap
	if w := do(t, "PUT", "/api/me/task-reminders/k1", u, body); w.Code != 200 {
		t.Fatalf("edit at cap: %d %s", w.Code, w.Body)
	}
	t.Setenv("FEATURE_ASSIGNMENTS", "false")
	if w := do(t, "PUT", "/api/me/task-reminders/k1", u, body); w.Code != 404 {
		t.Fatalf("switched off: %d", w.Code)
	}
	if w := raw(t, "GET", "/api/cron/tasks", 0, nil, map[string]string{"Authorization": "Bearer cron-test-secret"}); w.Code != 404 {
		t.Fatalf("cron switched off: %d", w.Code)
	}
}

func TestCronSendsEachReminderOnce(t *testing.T) {
	withNow(t, at(14, 12, 0))
	u := newUser(t)
	put := func(key string, due time.Time) {
		t.Helper()
		if w := do(t, "PUT", "/api/me/task-reminders/"+key, u, map[string]any{"title": "СӨЖ " + key, "dueAt": due.Format(time.RFC3339)}); w.Code != 200 {
			t.Fatalf("put %s: %d %s", key, w.Code, w.Body)
		}
	}
	put("a", at(20, 18, 0))
	if w := raw(t, "GET", "/api/cron/tasks", 0, nil, nil); w.Code != 401 {
		t.Fatalf("cron without secret: %d", w.Code)
	}
	if w := raw(t, "GET", "/api/cron/tasks", 0, nil, map[string]string{"Authorization": "Bearer wrong"}); w.Code != 401 {
		t.Fatalf("cron wrong secret: %d", w.Code)
	}
	runAt(t, at(19, 18, 59))
	if n := inbox(t, u); n != 0 {
		t.Fatalf("before the evening: %d", n)
	}
	runAt(t, at(19, 19, 0))
	runAt(t, at(19, 19, 10)) // a second run sends nothing
	if n := inbox(t, u); n != 1 {
		t.Fatalf("evening reminder: %d", n)
	}
	if n := count(t, `select count(*) from notifications where user_id = $1 and text = 'Еске салу: «СӨЖ a» — мерзімі ертең 18:00.' and link = '/calendar'`, u); n != 1 {
		t.Fatal("evening text")
	}
	runAt(t, at(20, 15, 59))
	runAt(t, at(20, 16, 0))
	runAt(t, at(20, 16, 10))
	if n := inbox(t, u); n != 2 {
		t.Fatalf("2-hour reminder: %d", n)
	}
	// through the HTTP cron too: nothing left to send
	w := raw(t, "GET", "/api/cron/tasks", 0, nil, map[string]string{"Authorization": "Bearer cron-test-secret"})
	if w.Code != 200 || inbox(t, u) != 2 {
		t.Fatalf("http cron: %d %s", w.Code, w.Body)
	}
	// moving the due date starts both reminders over
	withNow(t, at(20, 17, 0))
	put("a", at(22, 18, 0))
	runAt(t, at(21, 19, 0))
	if n := inbox(t, u); n != 3 {
		t.Fatalf("after moving the date: %d", n)
	}
}

func TestCronQuietHoursLateAndDone(t *testing.T) {
	withNow(t, at(14, 12, 0))
	u, off := newUser(t), newUser(t)
	put := func(uid int64, key string, due time.Time) {
		t.Helper()
		if w := do(t, "PUT", "/api/me/task-reminders/"+key, uid, map[string]any{"title": key, "dueAt": due.Format(time.RFC3339)}); w.Code != 200 {
			t.Fatalf("put %s: %d %s", key, w.Code, w.Body)
		}
	}
	// due 09:30: the 2-hour reminder (07:30) falls into the default quiet hours (22:00–08:00)
	put(u, "early", at(21, 9, 30))
	// the student switched «Дедлайндар» off
	exec(t, `insert into notify_prefs (user_id, deadlines) values ($1, false)`, off)
	put(off, "muted", at(21, 9, 30))
	runAt(t, at(20, 19, 0))
	if inbox(t, u) != 1 || inbox(t, off) != 0 {
		t.Fatalf("evening: %d %d", inbox(t, u), inbox(t, off))
	}
	if st := runAt(t, at(21, 7, 30)); st.Quiet < 1 {
		t.Fatalf("quiet not counted: %+v", st)
	}
	if inbox(t, u) != 1 {
		t.Fatal("sent in quiet hours")
	}
	runAt(t, at(21, 8, 0)) // quiet hours are over and it is still in time
	if inbox(t, u) != 2 || inbox(t, off) != 0 {
		t.Fatalf("after quiet hours: %d %d", inbox(t, u), inbox(t, off))
	}

	// a reminder that would land after the due moment is never sent: due 07:00, all quiet until 08:00
	put(u, "dawn", at(23, 7, 0))
	runAt(t, at(22, 19, 0)) // the evening one
	runAt(t, at(23, 5, 0))
	runAt(t, at(23, 8, 0))
	if n := inbox(t, u); n != 3 {
		t.Fatalf("dawn task: %d", n)
	}

	// saved 1 hour before the due moment: both reminders are already late, nothing is sent
	withNow(t, at(24, 17, 0))
	put(u, "late", at(24, 18, 0))
	runAt(t, at(24, 17, 10))
	if n := inbox(t, u); n != 3 {
		t.Fatalf("late task: %d", n)
	}

	// checked off (DELETE) before the reminder: nothing is sent
	withNow(t, at(24, 12, 0))
	put(u, "done", at(26, 18, 0))
	if w := do(t, "DELETE", "/api/me/task-reminders/done", u, nil); w.Code != 200 {
		t.Fatal(w.Code)
	}
	runAt(t, at(25, 19, 0))
	runAt(t, at(26, 16, 0))
	if n := inbox(t, u); n != 3 {
		t.Fatalf("done task: %d", n)
	}
	// past rows are pruned a day after their due moment
	runAt(t, at(28, 12, 0))
	if n := count(t, `select count(*) from task_reminders where user_id = $1`, u); n != 0 {
		t.Fatalf("not pruned: %d", n)
	}
}
