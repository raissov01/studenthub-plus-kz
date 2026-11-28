package campusmap

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/moderation"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

var (
	sentMu sync.Mutex
	sent   = map[int64][]string{}
)

func TestMain(m *testing.M) {
	os.Setenv("SESSION_SECRET", strings.Repeat("m", 48))
	os.Setenv("RATE_WRITE_PER_MIN", "100000")
	os.Setenv("CAMPUS_MAP_REPORTS_PER_DAY", "3")
	moderation.Notify = func(_ context.Context, uid int64, text string) error {
		sentMu.Lock()
		sent[uid] = append(sent[uid], text)
		sentMu.Unlock()
		return nil
	}
	os.Exit(testdb.Main(m, "campusmap"))
}

var seq atomic.Int64

func ctxb() context.Context { return context.Background() }

func exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if err := db.Tx(ctxb(), func(tx pgx.Tx) error { _, err := tx.Exec(ctxb(), sql, args...); return err }); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func scalar[T any](t *testing.T, sql string, args ...any) T {
	t.Helper()
	var v T
	if err := db.Tx(ctxb(), func(tx pgx.Tx) error { return tx.QueryRow(ctxb(), sql, args...).Scan(&v) }); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func user(t *testing.T, role string, consent bool) int64 {
	t.Helper()
	testdb.Need(t)
	n := seq.Add(1)
	c := "now()"
	if !consent {
		c = "null"
	}
	return scalar[int64](t, `insert into users (telegram_id, name, consent_at, university, role) values ($1, $2, `+c+`, 'KATU', $3::user_role) returning id`,
		810000+n, "Карта Тестов "+strconv.FormatInt(n, 10), role)
}

func handler() http.Handler {
	m := http.NewServeMux()
	Routes(m)
	moderation.Routes(m, func(h http.Handler) http.Handler { return h })
	return m
}

func do(t *testing.T, method, path string, uid int64, body any) *httptest.ResponseRecorder {
	t.Helper()
	var rd io.Reader = bytes.NewReader(nil)
	if body != nil {
		raw, _ := json.Marshal(body)
		rd = bytes.NewReader(raw)
	}
	r := httptest.NewRequest(method, path, rd)
	r.Header.Set("Origin", "https://studenthub-plus-kz.vercel.app")
	r.Header.Set("Content-Type", "application/json")
	if uid != 0 {
		ver := scalar[int](t, "select session_version from users where id = $1", uid)
		tok, err := auth.Sign(auth.Claims{UserID: uid, Version: ver, Exp: time.Now().Add(time.Hour).Unix()})
		if err != nil {
			t.Fatal(err)
		}
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: tok})
	}
	w := httptest.NewRecorder()
	handler().ServeHTTP(w, r)
	return w
}

func must(t *testing.T, w *httptest.ResponseRecorder, code int) *httptest.ResponseRecorder {
	t.Helper()
	if w.Code != code {
		t.Fatalf("want %d, got %d: %s", code, w.Code, w.Body)
	}
	return w
}

func errCode(w *httptest.ResponseRecorder) string {
	var v struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &v)
	return v.Error.Code
}

func rep(target, reason, text string) map[string]any {
	return map[string]any{"target": target, "name": "Бас корпус", "reason": reason, "text": text}
}

func fixesNow(t *testing.T) []Fix {
	t.Helper()
	w := must(t, do(t, "GET", "/api/campus-map/fixes", 0, nil), 200)
	var v struct {
		Fixes []Fix `json:"fixes"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v.Fixes
}

func subOf(t *testing.T, reportID int64) int64 {
	return scalar[int64](t, `select submission_id from campus_map_reports where id = $1`, reportID)
}

/* ---------- no database ---------- */

func TestTargetShape(t *testing.T) {
	for _, ok := range []string{"b1", "b15", "c6", "g70000001118459641"} {
		if !ValidTarget(ok) {
			t.Errorf("%s refused", ok)
		}
	}
	for _, bad := range []string{"", "b", "x1", "b1;", "g12", "B1", "b1000", "g70000001118459641 ", "../b1"} {
		if ValidTarget(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestEditAndPatch(t *testing.T) {
	old := map[string]any{"report": 7.0, "target": "b1", "name": "Бас корпус", "reason": "name", "text": "", "fix_note": "ескі"}
	next, err := edit(old, map[string]any{"fix_name_kk": "  Бас   корпус (1) ", "fix_hours": "Дс–Жм 09:00–18:00", "fix_lat": "51,1870", "fix_lon": 71.4096, "fix_gone": false}, "")
	if err != nil {
		t.Fatal(err)
	}
	if next["target"] != "b1" || next["report"] != 7.0 || next["fix_note"] != nil {
		t.Fatalf("report fields changed or old fix kept: %v", next)
	}
	p := patchOf(next)
	if p["name"].(map[string]string)["kk"] != "Бас корпус (1)" || p["hours"] != "Дс–Жм 09:00–18:00" || p["gone"] != nil {
		t.Fatalf("patch: %v", p)
	}
	if at := p["at"].([]float64); at[0] != 71.4096 || at[1] != 51.187 {
		t.Fatalf("at is [lon, lat]: %v", at)
	}
	for _, bad := range []map[string]any{
		{"fix_lat": "51.18"},                      // one coordinate only
		{"fix_lat": 55.75, "fix_lon": 37.61},      // Moscow, not Astana
		{"fix_name_ru": strings.Repeat("а", 161)}, // too long
		{"fix_hours": 9},                          // not text
		{"fix_gone": "yes"},                       // not a bool
		{"fix_note": "a\x00b"},                    // control character
	} {
		if _, err := edit(old, bad, ""); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
	if len(patchOf(map[string]any{"target": "b1"})) != 0 {
		t.Fatal("empty correction made a patch")
	}
}

/* ---------- handlers ---------- */

func TestReportAuthAndValidation(t *testing.T) {
	st := user(t, "student", true)
	must(t, do(t, "POST", "/api/campus-map/reports", 0, rep("b1", "name", "")), 401)
	if w := do(t, "POST", "/api/campus-map/reports", user(t, "student", false), rep("b1", "name", "")); w.Code != 403 || errCode(w) != "consent_required" {
		t.Fatalf("no consent: %d %s", w.Code, w.Body)
	}
	if w := do(t, "POST", "/api/campus-map/reports", user(t, "employer", true), rep("b1", "name", "")); w.Code != 403 || errCode(w) != "students_only" {
		t.Fatalf("employer: %d %s", w.Code, w.Body)
	}
	for _, c := range []struct {
		body map[string]any
		code string
	}{
		{rep("x9", "name", ""), "bad_target"},
		{rep("b1", "wrong", ""), "bad_reason"},
		{rep("b1", "other", ""), "text_required"},
		{rep("b1", "hours", strings.Repeat("ә", 301)), "bad_text"},
		{map[string]any{"target": "b1", "name": strings.Repeat("н", 161), "reason": "name"}, "bad_target"},
	} {
		if w := do(t, "POST", "/api/campus-map/reports", st, c.body); w.Code != 400 || errCode(w) != c.code {
			t.Fatalf("%v: %d %s", c.body, w.Code, w.Body)
		}
	}
	if n := scalar[int](t, `select count(*) from campus_map_reports where user_id = $1`, st); n != 0 {
		t.Fatalf("refused reports were stored: %d", n)
	}
	// a hostile origin is refused by the shared write guard
	r := httptest.NewRequest("POST", "/api/campus-map/reports", strings.NewReader(`{}`))
	r.Header.Set("Origin", "https://evil.example")
	w := httptest.NewRecorder()
	handler().ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("hostile origin: %d", w.Code)
	}
}

func TestDailyLimit(t *testing.T) {
	st := user(t, "student", true)
	for i := 0; i < 3; i++ {
		must(t, do(t, "POST", "/api/campus-map/reports", st, rep("g70000001118459641", "hours", "Сенбі жабық")), 201)
	}
	if w := do(t, "POST", "/api/campus-map/reports", st, rep("b2", "name", "")); w.Code != 429 || errCode(w) != "limit" {
		t.Fatalf("4th report: %d %s", w.Code, w.Body)
	}
	// another student is not affected; the next Almaty day starts over
	must(t, do(t, "POST", "/api/campus-map/reports", user(t, "student", true), rep("b2", "name", "")), 201)
	Now = func() time.Time { return time.Now().Add(24 * time.Hour) }
	defer func() { Now = time.Now }()
	must(t, do(t, "POST", "/api/campus-map/reports", st, rep("b2", "name", "")), 201)
}

func TestModerationOverlayAndNotice(t *testing.T) {
	exec(t, `delete from campus_map_fixes`)
	admin := user(t, "admin", true)
	st := user(t, "student", true)
	w := must(t, do(t, "POST", "/api/campus-map/reports", st, map[string]any{"target": "b8", "name": "Сәулет корпусы", "reason": "name", "text": "Студенттер «6 корпус» дейді"}), 201)
	var created struct {
		ID int64 `json:"id"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &created)
	sub := subOf(t, created.ID)
	if k := scalar[string](t, `select kind from submissions where id = $1 and status = 'pending'`, sub); k != Kind {
		t.Fatalf("queue kind %s", k)
	}
	// the queue shows the report to a moderator
	if !strings.Contains(must(t, do(t, "GET", "/api/admin/queue?status=pending&kind="+Kind, admin, nil), 200).Body.String(), "6 корпус") {
		t.Fatal("report not in the queue")
	}
	// approving without a correction is refused: it would say «түзетілді» for nothing
	path := "/api/admin/queue/" + strconv.FormatInt(sub, 10)
	if w := do(t, "POST", path+"/approve", admin, map[string]any{}); w.Code != 409 || !strings.Contains(w.Body.String(), "no_fix") {
		t.Fatalf("approve without fix: %d %s", w.Code, w.Body)
	}
	if st := scalar[string](t, `select status::text from submissions where id = $1`, sub); st != "pending" {
		t.Fatalf("refused approval changed the queue item: %s", st)
	}
	// a student cannot write the correction
	must(t, do(t, "PATCH", path, st, map[string]any{"payload": map[string]any{"fix_name_kk": "x"}}), 403)
	must(t, do(t, "PATCH", path, admin, map[string]any{"payload": map[string]any{"fix_name_kk": "6 корпус", "fix_name_ru": "6 корпус"}}), 200)
	must(t, do(t, "POST", path+"/approve", admin, map[string]any{}), 200)
	f := fixesNow(t)
	if len(f) != 1 || f[0].Target != "b8" || f[0].Patch["name"].(map[string]any)["kk"] != "6 корпус" {
		t.Fatalf("overlay: %+v", f)
	}
	if s := scalar[string](t, `select status from campus_map_reports where id = $1`, created.ID); s != "fixed" {
		t.Fatalf("report status %s", s)
	}
	sentMu.Lock()
	msg := strings.Join(sent[st], "\n")
	sentMu.Unlock()
	if !strings.Contains(msg, "түзетілді") || !strings.Contains(msg, "Сәулет корпусы") {
		t.Fatalf("notice: %q", msg)
	}
	// the public overlay has no reporter and no report text
	raw := must(t, do(t, "GET", "/api/campus-map/fixes", 0, nil), 200)
	if strings.Contains(raw.Body.String(), "Студенттер") || strings.Contains(raw.Body.String(), strconv.FormatInt(st, 10)+`,`) {
		t.Fatalf("overlay leaks the report: %s", raw.Body)
	}
	if !strings.Contains(raw.Header().Get("Cache-Control"), "public") {
		t.Fatal("overlay not cacheable")
	}

	// a second approved report on the same place: fields merge, the newest wins
	w = must(t, do(t, "POST", "/api/campus-map/reports", st, map[string]any{"target": "b8", "name": "6 корпус", "reason": "place", "text": ""}), 201)
	_ = json.Unmarshal(w.Body.Bytes(), &created)
	sub2 := subOf(t, created.ID)
	p2 := "/api/admin/queue/" + strconv.FormatInt(sub2, 10)
	must(t, do(t, "PATCH", p2, admin, map[string]any{"payload": map[string]any{"fix_lat": "51.18640", "fix_lon": "71.41510", "fix_name_ru": "Корпус №6"}}), 200)
	must(t, do(t, "POST", p2+"/approve", admin, map[string]any{}), 200)
	f = fixesNow(t)
	name := f[0].Patch["name"].(map[string]any)
	if len(f) != 1 || name["ru"] != "Корпус №6" || name["kk"] != nil || f[0].Patch["at"] == nil {
		t.Fatalf("merged overlay: %+v", f)
	}

	// a rejection changes nothing on the map and tells the reason
	w = must(t, do(t, "POST", "/api/campus-map/reports", st, map[string]any{"target": "g70000001118459641", "name": "Столовая", "reason": "gone", "text": ""}), 201)
	_ = json.Unmarshal(w.Body.Bytes(), &created)
	sub3 := subOf(t, created.ID)
	must(t, do(t, "POST", "/api/admin/queue/"+strconv.FormatInt(sub3, 10)+"/reject", admin, map[string]any{"reason": "Асхана жұмыс істеп тұр"}), 200)
	if len(fixesNow(t)) != 1 {
		t.Fatal("rejection changed the overlay")
	}
	if s := scalar[string](t, `select status from campus_map_reports where id = $1`, created.ID); s != "rejected" {
		t.Fatalf("rejected report status %s", s)
	}
	sentMu.Lock()
	last := sent[st][len(sent[st])-1]
	sentMu.Unlock()
	if !strings.Contains(last, "Асхана жұмыс істеп тұр") {
		t.Fatalf("rejection notice: %q", last)
	}
}

func TestRLSExportAndDeletion(t *testing.T) {
	a, b := user(t, "student", true), user(t, "student", true)
	admin := user(t, "admin", true)
	w := must(t, do(t, "POST", "/api/campus-map/reports", a, rep("b3", "hours", "")), 201)
	var created struct {
		ID int64 `json:"id"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &created)
	count := func(uid int64, sql string, args ...any) int {
		var n int
		if err := db.WithUser(ctxb(), uid, func(tx pgx.Tx) error { return tx.QueryRow(ctxb(), sql, args...).Scan(&n) }); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if count(a, `select count(*) from campus_map_reports`) != 1 || count(b, `select count(*) from campus_map_reports`) != 0 {
		t.Fatal("RLS: own reports only")
	}
	for _, q := range []string{`select count(*) from campus_map_fixes`, `insert into campus_map_reports (user_id, target, reason) values (app_user_id(), 'b1', 'name')`} {
		if err := db.WithUser(ctxb(), b, func(tx pgx.Tx) error { _, err := tx.Exec(ctxb(), q); return err }); err == nil {
			t.Fatalf("app_user ran: %s", q)
		}
	}
	var out json.RawMessage
	if err := db.WithUser(ctxb(), a, func(tx pgx.Tx) error {
		var err error
		out, err = me.Rows(ctxb(), tx, `select target from campus_map_reports where user_id = app_user_id()`)
		return err
	}); err != nil || !strings.Contains(string(out), "b3") {
		t.Fatalf("export: %s %v", out, err)
	}
	// approved, then the reporter deletes the account: the report goes, the correction stays (unlinked)
	sub := subOf(t, created.ID)
	path := "/api/admin/queue/" + strconv.FormatInt(sub, 10)
	must(t, do(t, "PATCH", path, admin, map[string]any{"payload": map[string]any{"fix_hours": "Дс–Жм 08:00–20:00"}}), 200)
	must(t, do(t, "POST", path+"/approve", admin, map[string]any{}), 200)
	fixID := scalar[int64](t, `select id from campus_map_fixes where report_id = $1`, created.ID)
	if err := me.Delete(ctxb(), a); err != nil {
		t.Fatal(err)
	}
	if n := scalar[int](t, `select count(*) from campus_map_reports where user_id = $1`, a); n != 0 {
		t.Fatal("reports survived account deletion")
	}
	if n := scalar[int](t, `select count(*) from campus_map_fixes where id = $1 and report_id is null`, fixID); n != 1 {
		t.Fatal("the correction was lost or still linked")
	}
}

func TestUndoCorrection(t *testing.T) {
	exec(t, `delete from campus_map_fixes`)
	admin := user(t, "admin", true)
	st := user(t, "student", true)
	w := must(t, do(t, "POST", "/api/campus-map/reports", st, map[string]any{"target": "g70000001118459641", "name": "Столовая", "reason": "gone", "text": ""}), 201)
	var created struct {
		ID int64 `json:"id"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &created)
	path := "/api/admin/queue/" + strconv.FormatInt(subOf(t, created.ID), 10)
	must(t, do(t, "PATCH", path, admin, map[string]any{"payload": map[string]any{"fix_gone": true}}), 200)
	must(t, do(t, "POST", path+"/approve", admin, map[string]any{}), 200)
	if f := fixesNow(t); len(f) != 1 || f[0].Patch["gone"] != true {
		t.Fatalf("gone not applied: %+v", f)
	}
	// a student can neither list nor undo
	must(t, do(t, "GET", "/api/admin/campus-map/fixes", st, nil), 403)
	must(t, do(t, "DELETE", "/api/admin/campus-map/fixes/g70000001118459641", st, nil), 403)
	if !strings.Contains(must(t, do(t, "GET", "/api/admin/campus-map/fixes", admin, nil), 200).Body.String(), "g70000001118459641") {
		t.Fatal("admin list misses the correction")
	}
	must(t, do(t, "DELETE", "/api/admin/campus-map/fixes/bad;id", admin, nil), 400)
	must(t, do(t, "DELETE", "/api/admin/campus-map/fixes/g70000001118459641", admin, nil), 200)
	if len(fixesNow(t)) != 0 {
		t.Fatal("undo left the correction")
	}
	must(t, do(t, "DELETE", "/api/admin/campus-map/fixes/g70000001118459641", admin, nil), 404)
	if n := scalar[int](t, `select count(*) from audit_log where action = 'campus_map_fix_undo' and actor_id = $1`, admin); n != 1 {
		t.Fatalf("audit rows %d", n)
	}
}
