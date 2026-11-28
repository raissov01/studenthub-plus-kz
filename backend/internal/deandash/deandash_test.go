package deandash

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/analytics"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

func TestMain(m *testing.M) {
	os.Setenv("SESSION_SECRET", strings.Repeat("d", 48))
	os.Setenv("RATE_WRITE_PER_MIN", "10000")
	os.Setenv("FEATURE_DEANDASH", "true")
	os.Setenv("FEATURE_DOCREQ", "true")
	os.Exit(testdb.Main(m, "deandash"))
}

var almaty = func() *time.Location { l, _ := time.LoadLocation("Asia/Almaty"); return l }()

// a Wednesday noon in Almaty; the current week starts Monday 2026-11-09
var fixedNow = time.Date(2026, 11, 11, 12, 0, 0, 0, almaty)

func bg() context.Context { return context.Background() }

var seq atomic.Int64

// uniq gives every test its own universities so fixtures never mix.
func uniq(name string) string { return fmt.Sprintf("%s %d", name, seq.Add(1)) }

func exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if err := db.Tx(bg(), func(tx pgx.Tx) error { _, err := tx.Exec(bg(), sql, args...); return err }); err != nil {
		t.Fatal(err)
	}
}

func row(t *testing.T, sql string, args ...any) int64 {
	t.Helper()
	var id int64
	if err := db.Tx(bg(), func(tx pgx.Tx) error { return tx.QueryRow(bg(), sql, args...).Scan(&id) }); err != nil {
		t.Fatal(err)
	}
	return id
}

type stu struct {
	faculty string
	course  int
	created time.Time
}

func user(t *testing.T, role, univ string, s stu) int64 {
	t.Helper()
	testdb.Need(t)
	if s.created.IsZero() {
		s.created = fixedNow.AddDate(0, -2, 0)
	}
	var fac, course any
	if s.faculty != "" {
		fac = s.faculty
	}
	if s.course != 0 {
		course = s.course
	}
	id := row(t, `insert into users (telegram_id, name, consent_at, role, university, faculty, course, lang, created_at)
		values ($1, 'Айгерім Сапарова', now(), $2::user_role, $3, $4, $5, 'kk', $6) returning id`, 770000+seq.Add(1), role, univ, fac, course, s.created)
	if role == "university_staff" {
		exec(t, `insert into university_staff (user_id, university) values ($1, $2)`, id, univ)
	}
	return id
}

// joinCode: a unique valid study group code (^[A-HJ-NP-Z2-9]{8}$).
func joinCode() string {
	const abc = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	n := seq.Add(1)
	b := make([]byte, 8)
	for i := range b {
		b[i] = abc[n%32]
		n /= 32
	}
	return string(b)
}

func students(t *testing.T, univ string, n int, s stu) []int64 {
	out := make([]int64, n)
	for i := range out {
		out[i] = user(t, "student", univ, s)
	}
	return out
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

func call(t *testing.T, path string, uid int64) resp {
	t.Helper()
	r := httptest.NewRequest("GET", path, nil)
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
	return resp{w}
}

func dash(t *testing.T, univ string, uid int64) map[string]any {
	t.Helper()
	w := call(t, "/api/console/university/dashboard?university="+url.QueryEscape(univ), uid)
	if w.Code != 200 {
		t.Fatalf("dashboard: %d %s", w.Code, w.Body)
	}
	return w.json(t)
}

func withNow(t *testing.T, at time.Time) {
	old := Now
	Now = func() time.Time { return at }
	t.Cleanup(func() { Now = old })
}

func path(m any, keys ...string) any {
	for _, k := range keys {
		m = m.(map[string]any)[k]
	}
	return m
}

// ---------- pure rules ----------

func TestCellAndPairSuppression(t *testing.T) {
	js := func(v any) string { b, _ := json.Marshal(v); return strings.ReplaceAll(string(b), `\u003c`, "<") }
	for n, want := range map[int]string{0: "0", 1: `"< 5"`, 4: `"< 5"`, 5: "5", 120: "120"} {
		if got := js(cell(n)); got != want {
			t.Errorf("cell(%d) = %s, want %s", n, got, want)
		}
	}
	cases := []struct {
		num, den int
		want     string
	}{
		{0, 0, `{"num":0,"den":0,"rate":null}`},
		{3, 20, `{"num":"< 5","den":20,"rate":null}`},   // the part is small
		{17, 20, `{"num":"< 5","den":20,"rate":null}`},  // the rest (3) is small: 17 would give it away
		{0, 3, `{"num":"< 5","den":"< 5","rate":null}`}, // the whole is small
		{10, 20, `{"num":10,"den":20,"rate":50}`},       // fine
		{20, 20, `{"num":20,"den":20,"rate":100}`},      // everyone (rest 0) is not a small group
		{0, 12, `{"num":0,"den":12,"rate":0}`},          // nobody
		{9, 7, `{"num":7,"den":7,"rate":100}`},          // capped at the whole (a respondent left)
	}
	for _, c := range cases {
		got := js(pair(c.num, c.den))
		if got != c.want {
			t.Errorf("pair(%d,%d) = %s, want %s", c.num, c.den, got, c.want)
		}
	}
}

func sumShown(t *testing.T, rows []Row) (named int, other *Row) {
	for i, r := range rows {
		if r.Key == "other" {
			other = &rows[i]
			continue
		}
		for _, c := range []Cell{r.Students, r.Active, r.Planners} {
			if !c.Shown() && c.n != 0 {
				t.Fatalf("named row %q has a hidden cell: %+v", r.Key, r)
			}
		}
		named += r.Students.n
	}
	return named, other
}

func TestBreakdownComplementarySuppression(t *testing.T) {
	// one small faculty: alone in "other" it would be total − named = 3, so the next-smallest joins it
	in := map[string]counts{
		"agro": {students: 40, active: 30, planners: 20},
		"it":   {students: 12, active: 6, planners: 6},
		"vet":  {students: 3, active: 3, planners: 1},
	}
	rows := Breakdown(in)
	named, other := sumShown(t, rows)
	if other == nil || other.Students.n != 15 || !other.Students.Shown() {
		t.Fatalf("other = %+v, rows %+v", other, rows)
	}
	if named+other.Students.n != 55 {
		t.Fatalf("rows do not add up: %+v", rows)
	}
	for _, r := range rows {
		if r.Key == "vet" || r.Key == "it" {
			t.Fatalf("small faculty named: %+v", rows)
		}
	}
	// a faculty whose students minus planners is 1–4 is not named either (17 of 20 planning gives away 3)
	rows = Breakdown(map[string]counts{"a": {20, 20, 17}, "b": {30, 10, 10}, "c": {25, 10, 10}})
	for _, r := range rows {
		if r.Key == "a" {
			t.Fatalf("a should be folded: %+v", rows)
		}
	}
	// everything small: one "other" row, its small cells hidden
	rows = Breakdown(map[string]counts{"x": {2, 1, 1}, "y": {2, 2, 0}})
	if len(rows) != 1 || rows[0].Key != "other" || rows[0].Students.Shown() || rows[0].Active.Shown() || rows[0].Planners.Shown() {
		t.Fatalf("tiny: %+v", rows)
	}
	b, _ := json.Marshal(rows)
	if strings.Contains(string(b), `"x"`) || strings.Contains(string(b), `"y"`) {
		t.Fatalf("tiny groups named: %s", b)
	}
	// "other" of 6 students of whom 4 plan: planners hidden (6−4 = 2)
	rows = Breakdown(map[string]counts{"big": {50, 25, 25}, "s1": {3, 3, 2}, "s2": {3, 3, 2}})
	if len(rows) != 1 || rows[0].Key != "other" || rows[0].Students.n != 56 {
		t.Fatalf("other of 6 with 2 non-planners should have absorbed the next group: %+v", rows)
	}
	if len(Breakdown(map[string]counts{})) != 0 {
		t.Fatal("empty breakdown should have no rows")
	}
}

func TestWeekStartAlmaty(t *testing.T) {
	cases := []struct {
		at   time.Time
		want string
	}{
		{time.Date(2026, 11, 8, 23, 30, 0, 0, almaty), "2026-11-02"}, // Sunday night belongs to the old week
		{time.Date(2026, 11, 9, 0, 30, 0, 0, almaty), "2026-11-09"},  // Monday 00:30 Almaty = Sunday 19:30 UTC
		{time.Date(2026, 11, 8, 19, 30, 0, 0, time.UTC), "2026-11-09"},
		{time.Date(2026, 11, 8, 18, 59, 0, 0, time.UTC), "2026-11-02"},
		{time.Date(2026, 11, 15, 23, 59, 0, 0, almaty), "2026-11-09"},
	}
	for _, c := range cases {
		if got := WeekStart(c.at).Format(time.DateOnly); got != c.want {
			t.Errorf("WeekStart(%s) = %s, want %s", c.at.UTC(), got, c.want)
		}
	}
}

func TestMedianNeedsFive(t *testing.T) {
	if median([]float64{1, 2, 3, 4}) != nil {
		t.Fatal("median of 4 values must be hidden")
	}
	if m := median([]float64{5, 1, 3, 2, 4, 6}); m == nil || *m != 3.5 {
		t.Fatalf("median = %v", m)
	}
}

// ---------- access ----------

func TestScope(t *testing.T) {
	testdb.Need(t)
	withNow(t, fixedNow)
	a, b := uniq("Uni A"), uniq("Uni B")
	students(t, a, 6, stu{faculty: "agro", course: 1})
	students(t, b, 7, stu{faculty: "it", course: 2})
	staffA := user(t, "university_staff", a, stu{})
	stud := user(t, "student", a, stu{})
	admin := user(t, "admin", "", stu{})
	emp := user(t, "employer", a, stu{})
	// a staff role without a binding row is not staff
	unbound := row(t, `insert into users (telegram_id, name, consent_at, role, university, lang) values ($1, 'X', now(), 'university_staff', $2, 'kk') returning id`, 880000+seq.Add(1), a)

	if w := call(t, "/api/console/university/dashboard", 0); w.Code != 401 {
		t.Fatalf("anonymous: %d", w.Code)
	}
	for name, uid := range map[string]int64{"student": stud, "employer": emp, "unbound staff": unbound} {
		if w := call(t, "/api/console/university/dashboard", uid); w.Code != 403 {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
		if w := call(t, "/api/console/university/dashboard.csv", uid); w.Code != 403 {
			t.Errorf("%s csv: %d", name, w.Code)
		}
	}
	// staff of A: own university by default, B refused (JSON and CSV), no list of universities
	m := dash(t, "", staffA)
	if m["university"] != a || m["universities"] != nil {
		t.Fatalf("staff A: %v", m)
	}
	if w := call(t, "/api/console/university/dashboard?university="+url.QueryEscape(b), staffA); w.Code != 403 {
		t.Fatalf("staff A reading B: %d %s", w.Code, w.Body)
	}
	if w := call(t, "/api/console/university/dashboard.csv?university="+url.QueryEscape(b), staffA); w.Code != 403 || strings.Contains(w.Body.String(), b) {
		t.Fatalf("staff A csv of B: %d %s", w.Code, w.Body)
	}
	// admin: any university, with the list to pick from
	m = dash(t, b, admin)
	if m["university"] != b || path(m, "students") != float64(7) {
		t.Fatalf("admin B: %v", m)
	}
	list, _ := m["universities"].([]any)
	found := 0
	for _, x := range list {
		if x == a || x == b {
			found++
		}
	}
	if found != 2 {
		t.Fatalf("admin list misses universities: %v", list)
	}
	// bad input → 400, never 500
	for _, q := range []string{"weeks=3", "weeks=27", "weeks=abc", "weeks=1e3", "university=%00x", "university=" + strings.Repeat("я", 161)} {
		if w := call(t, "/api/console/university/dashboard?"+q, admin); w.Code != 400 {
			t.Errorf("%s: %d %s", q, w.Code, w.Body)
		}
	}
	if w := call(t, "/api/console/university/dashboard?weeks=26", staffA); w.Code != 200 {
		t.Fatalf("weeks=26: %d", w.Code)
	}
}

func TestSwitchedOffIs404(t *testing.T) {
	testdb.Need(t)
	t.Setenv("FEATURE_DEANDASH", "false")
	admin := user(t, "admin", "", stu{})
	for _, p := range []string{"/api/console/university/dashboard", "/api/console/university/dashboard.csv"} {
		if w := call(t, p, admin); w.Code != 404 {
			t.Fatalf("%s off: %d", p, w.Code)
		}
	}
}

// ---------- privacy ----------

func TestSmallUniversityEveryMetricSuppressed(t *testing.T) {
	testdb.Need(t)
	withNow(t, fixedNow)
	u := uniq("Tiny")
	ids := students(t, u, 4, stu{faculty: "agro", course: 1, created: fixedNow.AddDate(0, 0, -10)})
	staff := user(t, "university_staff", u, stu{})
	for _, id := range ids {
		exec(t, `insert into user_active_days (user_id, day) values ($1, '2026-11-10'), ($1, '2026-11-02'), ($1, '2026-11-08')`, id)
		exec(t, `insert into user_planning_days (user_id, day) values ($1, '2026-11-10')`, id)
	}
	g := row(t, `insert into study_groups (university, name, join_code, created_at) values ($1, 'АГ-21', $3, $2) returning id`, u, fixedNow.AddDate(0, 0, -1), joinCode())
	exec(t, `insert into study_group_members (group_id, user_id, role) values ($1, $2, 'starosta')`, g, ids[0])
	exec(t, `insert into group_broadcasts (group_id, author_id, body, created_at) values ($1, $2, 'Ертең сабақ жоқ', $3)`, g, ids[0], fixedNow.Add(-time.Hour))
	exec(t, `insert into student_verifications (user_id, method, status, university, verified_at, expires_at) values ($1, 'manual', 'verified', $2, now(), now() + interval '1 year')`, ids[1], u)
	rec := row(t, `insert into feedback_recipients (university, key, name_kk, name_ru) values ($1, 'psychologist', 'Психолог', 'Психолог') returning id`, u)
	exec(t, `insert into feedback_tickets (recipient_id, category, body, anonymous, token_hash, sla_due_at, created_at, updated_at)
		values ($1, 'question', 'Маған көмек керек, өте қиын', true, decode(md5(random()::text) || md5(random()::text), 'hex'), $2, $3, $3)`, rec, fixedNow.Add(48*time.Hour), fixedNow.Add(-2*time.Hour))

	w := call(t, "/api/console/university/dashboard", staff)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	body := w.Body.String()
	if strings.Contains(body, "Айгерім") || strings.Contains(body, "Сапарова") || strings.Contains(body, "көмек керек") {
		t.Fatalf("personal data or feedback text leaked: %s", body)
	}
	// every non-zero number about these 4 students must read "< 5"; walk the whole JSON
	var walk func(p string, v any)
	walk = func(p string, v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, vv := range x {
				walk(p+"."+k, vv)
			}
		case []any:
			for i, vv := range x {
				walk(fmt.Sprintf("%s[%d]", p, i), vv)
			}
		case float64:
			if x > 0 && !strings.HasSuffix(p, ".minGroup") && !strings.HasSuffix(p, ".weeks") && !strings.HasSuffix(p, ".id") {
				t.Errorf("%s = %v is shown for a university of 4 students", p, x)
			}
		}
	}
	walk("", w.json(t))
	m := w.json(t)
	if path(m, "students") != "< 5" || path(m, "voice", "feedback", "wellbeingRequests") != "< 5" ||
		path(m, "groups", "verified", "num") != "< 5" || path(m, "engagement", "planners", "rate") != nil {
		t.Fatalf("suppression: %s", body)
	}
	fac := path(m, "engagement", "byFaculty").([]any)
	if len(fac) != 1 || fac[0].(map[string]any)["key"] != "other" {
		t.Fatalf("faculty of 4 named: %v", fac)
	}
	// the CSV carries the same cells
	c := call(t, "/api/console/university/dashboard.csv", staff)
	if c.Code != 200 || !strings.HasPrefix(c.Header().Get("Content-Type"), "text/csv") {
		t.Fatalf("csv: %d", c.Code)
	}
	recs, err := csv.NewReader(bytes.NewReader(c.Body.Bytes())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range recs[1:] {
		if r[0] == "meta" {
			continue
		}
		for _, v := range r[3:5] {
			if v != "" && v != "0" && v != Hidden {
				t.Errorf("csv row %v shows %q", r, v)
			}
		}
		if strings.Contains(strings.Join(r, ","), "Айгерім") {
			t.Fatalf("name in csv: %v", r)
		}
	}
}

func TestBreakdownOverHTTPCannotBeDifferenced(t *testing.T) {
	testdb.Need(t)
	withNow(t, fixedNow)
	u := uniq("Diff")
	students(t, u, 20, stu{faculty: "agro", course: 1})
	students(t, u, 8, stu{faculty: "it", course: 2})
	students(t, u, 2, stu{faculty: "vet", course: 2})
	admin := user(t, "admin", "", stu{})
	m := dash(t, u, admin)
	if path(m, "students") != float64(30) {
		t.Fatalf("students: %v", path(m, "students"))
	}
	named := 0.0
	var other any
	for _, r := range path(m, "engagement", "byFaculty").([]any) {
		r := r.(map[string]any)
		if r["key"] == "vet" {
			t.Fatalf("faculty of 2 named: %v", r)
		}
		if r["key"] == "other" {
			other = r["students"]
			continue
		}
		named += r["students"].(float64)
	}
	if 30-named > 0 && 30-named < 5 {
		t.Fatalf("total − named = %v isolates a small group", 30-named)
	}
	if other != float64(10) { // vet (2) + it (8)
		t.Fatalf("other = %v", other)
	}
	// courses: course 2 has 10 students, course 1 has 20: both named
	for _, r := range path(m, "engagement", "byCourse").([]any) {
		if r.(map[string]any)["key"] == "other" {
			t.Fatalf("courses should all be named: %v", path(m, "engagement", "byCourse"))
		}
	}
}

// ---------- weeks ----------

func TestWeekBoundariesAlmaty(t *testing.T) {
	testdb.Need(t)
	withNow(t, fixedNow)
	u := uniq("Weeks")
	admin := user(t, "admin", "", stu{})
	// 5 groups on Sunday 23:30 Almaty (old week), 6 on Monday 00:30 Almaty (= Sunday 19:30 UTC, new week)
	sun := time.Date(2026, 11, 8, 23, 30, 0, 0, almaty)
	mon := time.Date(2026, 11, 8, 19, 30, 0, 0, time.UTC)
	for i := 0; i < 11; i++ {
		at := sun
		if i >= 5 {
			at = mon
		}
		exec(t, `insert into study_groups (university, name, join_code, created_at) values ($1, $2, $3, $4)`, u, fmt.Sprintf("Г-%d", i), joinCode(), at)
		// an imported official timetable group (FEATURE_KATU_TIMETABLE) of the same university and week: never counted
		exec(t, `insert into study_groups (university, name, join_code, created_at, source) values ($1, $2, $3, $4, 'katu_official')`, u, fmt.Sprintf("06-057-26-%02d", i), joinCode(), at)
	}
	// students who joined the week before, active on the boundary days
	ids := students(t, u, 6, stu{faculty: "agro", created: time.Date(2026, 10, 27, 10, 0, 0, 0, almaty)})
	for _, id := range ids {
		exec(t, `insert into user_active_days (user_id, day) values ($1, '2026-11-08'), ($1, '2026-11-09')`, id)
	}
	// a future row (after "now") never counts
	exec(t, `insert into user_active_days (user_id, day) values ($1, '2026-11-14')`, ids[0])
	m := dash(t, u, admin)
	if m["from"] != "2026-09-21" || m["today"] != "2026-11-11" {
		t.Fatalf("window: %v %v", m["from"], m["today"])
	}
	weeks := m["weekly"].([]any)
	if len(weeks) != 8 {
		t.Fatalf("weeks: %d", len(weeks))
	}
	byStart := map[string]map[string]any{}
	for _, w := range weeks {
		w := w.(map[string]any)
		byStart[w["start"].(string)] = w
	}
	if byStart["2026-11-02"]["groups"] != float64(5) || byStart["2026-11-09"]["groups"] != float64(6) {
		t.Fatalf("groups per week: %v / %v", byStart["2026-11-02"], byStart["2026-11-09"])
	}
	if byStart["2026-11-02"]["active"] != float64(6) || byStart["2026-11-09"]["active"] != float64(6) {
		t.Fatalf("active per week: %v / %v", byStart["2026-11-02"], byStart["2026-11-09"])
	}
	if byStart["2026-10-26"]["newStudents"] != float64(6) || byStart["2026-11-09"]["partial"] != true || byStart["2026-11-02"]["partial"] != false {
		t.Fatalf("new/partial: %v", weeks)
	}
	if path(m, "groups", "total") != float64(11) || path(m, "groups", "created") != float64(11) {
		t.Fatalf("groups: %v", m["groups"])
	}
	// weeks=4 starts 3 Mondays back
	w := call(t, "/api/console/university/dashboard?weeks=4&university="+url.QueryEscape(u), admin).json(t)
	if w["from"] != "2026-10-19" || len(w["weekly"].([]any)) != 4 {
		t.Fatalf("weeks=4: %v %d", w["from"], len(w["weekly"].([]any)))
	}
}

func TestRetentionPlanningAndSections(t *testing.T) {
	testdb.Need(t)
	withNow(t, fixedNow)
	u := uniq("Full")
	admin := user(t, "admin", "", stu{})
	joined := time.Date(2026, 10, 20, 9, 0, 0, 0, almaty)
	ids := students(t, u, 12, stu{faculty: "agro", course: 1, created: joined})
	for i, id := range ids {
		if i < 6 { // 6 back on day 1, 6 not
			exec(t, `insert into user_active_days (user_id, day) values ($1, '2026-10-21')`, id)
		}
		if i < 5 { // 5 back on day 7
			exec(t, `insert into user_active_days (user_id, day) values ($1, '2026-10-27')`, id)
		}
		if i < 7 {
			exec(t, `insert into user_planning_days (user_id, day) values ($1, '2026-11-10')`, id)
		}
	}
	// careers: 10 applications 20 days ago, 5 answered within 14 days, 1 after
	emp := row(t, `insert into employers(owner_user_id,name,bin,website,contact_name,status) values($1,'Dean Co',lpad($1::text,12,'0'),'https://example.org','Contact','verified') returning id`, admin)
	job := row(t, `insert into jobs(employer_id,title_kk,desc_kk,city,remote,pay,per,hours,sched_kk,apply_kk,minor_ok,status,expires_at)
		values($1,'Job','Job description with enough text','astana',true,1000,'hour',2,'Flexible','Apply here',false,'published',now()+interval '10 days') returning id`, emp)
	for i := 0; i < 10; i++ {
		var resp any
		if i < 5 {
			resp = fixedNow.AddDate(0, 0, -15)
		} else if i == 5 {
			resp = fixedNow.AddDate(0, 0, -1)
		}
		exec(t, `insert into applications(job_id,employer_id,user_id,shared_fields,status,created_at,responded_at) values($1,$2,$3,'{}','sent',$4,$5)`,
			job, emp, ids[i], fixedNow.AddDate(0, 0, -20), resp)
	}
	// docreq: 6 requests became ready after 2 h
	for i := 0; i < 6; i++ {
		id := row(t, `insert into doc_requests (user_id, university, doc_type, title_kk, title_ru, status, pickup, created_at) values ($1, $2, 'study', 'Анықтама', 'Справка', 'ready', '204', $3) returning id`,
			ids[i], u, fixedNow.Add(-10*time.Hour))
		exec(t, `insert into doc_request_events (request_id, status, at) values ($1, 'ready', $2)`, id, fixedNow.Add(-8*time.Hour))
	}
	// a survey answered by 6 of the 12
	sv := row(t, `insert into surveys (university, title, questions, status, marker_salt, published_at) values ($1, 'Асхана туралы', '[]', 'published', decode(md5(random()::text) || md5(random()::text), 'hex'), $2) returning id`, u, fixedNow.AddDate(0, 0, -3))
	for i := 0; i < 6; i++ {
		exec(t, `insert into survey_responses (survey_id, answers) values ($1, '{}')`, sv)
	}

	m := dash(t, u, admin)
	if r := path(m, "engagement", "day1"); fmt.Sprint(r) != "map[den:12 num:6 rate:50]" {
		t.Fatalf("day1: %v", r)
	}
	if r := path(m, "engagement", "day7"); fmt.Sprint(r) != "map[den:12 num:5 rate:41.7]" {
		t.Fatalf("day7: %v", r)
	}
	if r := path(m, "engagement", "planners"); fmt.Sprint(r) != "map[den:12 num:7 rate:58.3]" {
		t.Fatalf("planners: %v", r)
	}
	if r := path(m, "careers", "responded14"); fmt.Sprint(r) != "map[den:10 num:5 rate:50]" {
		t.Fatalf("responded14: %v", r)
	}
	if path(m, "careers", "applications") != float64(10) {
		t.Fatalf("applications: %v", m["careers"])
	}
	if path(m, "docreq", "ready") != float64(6) || path(m, "docreq", "medianHoursToReady") != float64(2) {
		t.Fatalf("docreq: %v", m["docreq"])
	}
	svs := path(m, "voice", "surveys").([]any)
	if len(svs) != 1 || fmt.Sprint(svs[0].(map[string]any)["responses"]) != "map[den:12 num:6 rate:50]" {
		t.Fatalf("surveys: %v", svs)
	}
	if r := path(m, "voice", "responses"); fmt.Sprint(r) != "map[den:12 num:6 rate:50]" {
		t.Fatalf("survey total: %v", r)
	}
	// a second survey with 2 answers: hidden, and so is the total (8 − 6 would give it away)
	sv2 := row(t, `insert into surveys (university, title, questions, status, marker_salt, published_at) values ($1, 'Жатақхана', '[]', 'closed', decode(md5(random()::text) || md5(random()::text), 'hex'), $2) returning id`, u, fixedNow.AddDate(0, 0, -2))
	exec(t, `insert into survey_responses (survey_id, answers) values ($1, '{}'), ($1, '{}')`, sv2)
	m = dash(t, u, admin)
	if r := path(m, "voice", "responses"); fmt.Sprint(r) != "map[den:24 num:< 5 rate:<nil>]" {
		t.Fatalf("survey total with a hidden survey: %v", r)
	}
	// docreq switched off: the section is null
	t.Setenv("FEATURE_DOCREQ", "false")
	if m := dash(t, u, admin); m["docreq"] != nil {
		t.Fatalf("docreq off: %v", m["docreq"])
	}
}

func TestEmptyUniversity(t *testing.T) {
	testdb.Need(t)
	withNow(t, fixedNow)
	u := uniq("Empty")
	staff := user(t, "university_staff", u, stu{})
	m := dash(t, "", staff)
	if path(m, "students") != float64(0) || len(m["weekly"].([]any)) != 8 || len(path(m, "voice", "surveys").([]any)) != 0 ||
		len(path(m, "engagement", "byFaculty").([]any)) != 0 || path(m, "engagement", "day1", "rate") != nil {
		t.Fatalf("empty: %v", m)
	}
	if c := call(t, "/api/console/university/dashboard.csv", staff); c.Code != 200 {
		t.Fatalf("empty csv: %d", c.Code)
	}
}

// ---------- recording planning days ----------

func TestIngestRecordsPlanningDayOnlyWhenOn(t *testing.T) {
	testdb.Need(t)
	u := uniq("Ingest")
	id := user(t, "student", u, stu{})
	other := user(t, "student", u, stu{})
	off := user(t, "student", u, stu{})
	send := func(uid int64, events string) int {
		body := `{"anon_id":"0b0c7f7e-1111-4222-8333-944455556666","events":[` + events + `]}`
		r := httptest.NewRequest("POST", "/api/events", strings.NewReader(body))
		r.Header.Set("Origin", "https://studenthub-plus-kz.vercel.app")
		r.Header.Set("X-Real-IP", fmt.Sprintf("198.18.%d.%d", uid%200, seq.Add(1)%200))
		if uid != 0 {
			tok, _ := auth.Sign(auth.Claims{UserID: uid, Version: 1, Exp: time.Now().Add(time.Hour).Unix()})
			r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: tok})
		}
		m := http.NewServeMux()
		analytics.Routes(m)
		w := httptest.NewRecorder()
		m.ServeHTTP(w, r)
		return w.Code
	}
	days := func(uid int64) int {
		return int(row(t, `select count(*) from user_planning_days where user_id = $1`, uid))
	}
	if c := send(id, `{"name":"timetable_view"},{"name":"task_done","props":{"source":"home"}}`); c != 204 {
		t.Fatalf("ingest: %d", c)
	}
	if c := send(other, `{"name":"visit"},{"name":"job_view","props":{"id":"j1"}}`); c != 204 {
		t.Fatalf("ingest: %d", c)
	}
	if c := send(0, `{"name":"deadline_saved","props":{"id":"o1"}}`); c != 204 {
		t.Fatalf("anonymous ingest: %d", c)
	}
	t.Setenv("FEATURE_DEANDASH", "false")
	if c := send(off, `{"name":"deadline_saved","props":{"id":"o1"}}`); c != 204 {
		t.Fatalf("ingest off: %d", c)
	}
	if days(id) != 1 || days(other) != 0 || days(off) != 0 {
		t.Fatalf("planning days: %d %d %d", days(id), days(other), days(off))
	}
	// no device id is linked to the account
	if n := row(t, `select count(*) from information_schema.columns where table_name = 'user_planning_days' and column_name not in ('user_id', 'day')`); n != 0 {
		t.Fatalf("user_planning_days has extra columns")
	}
}

func TestSeriesCannotBeSubtractedFromTotal(t *testing.T) {
	cs := []Cell{cell(3), cell(10), cell(7), cell(0)}
	ptrs := []*Cell{&cs[0], &cs[1], &cs[2], &cs[3]}
	SuppressSeries(ptrs)
	if cs[0].Shown() || cs[2].Shown() || !cs[1].Shown() || !cs[3].Shown() {
		t.Fatalf("series: %+v", cs)
	}
	// two small weeks adding to 6 are already safe together
	cs = []Cell{cell(3), cell(3), cell(9)}
	SuppressSeries([]*Cell{&cs[0], &cs[1], &cs[2]})
	if !cs[2].Shown() {
		t.Fatalf("series: %+v", cs)
	}
	// over HTTP: 3 new students one week, 6 another; the period total is 9
	testdb.Need(t)
	withNow(t, fixedNow)
	u := uniq("Series")
	admin := user(t, "admin", "", stu{})
	students(t, u, 3, stu{created: time.Date(2026, 10, 13, 10, 0, 0, 0, almaty)})
	students(t, u, 6, stu{created: time.Date(2026, 11, 3, 10, 0, 0, 0, almaty)})
	m := dash(t, u, admin)
	if path(m, "engagement", "newStudents") != float64(9) {
		t.Fatalf("total: %v", path(m, "engagement", "newStudents"))
	}
	for _, w := range m["weekly"].([]any) {
		if n, ok := w.(map[string]any)["newStudents"].(float64); ok && n > 0 {
			t.Fatalf("week %v shows %v new students: 9 − %v isolates the hidden week", w.(map[string]any)["start"], n, n)
		}
	}
}
