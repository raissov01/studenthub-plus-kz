package subjectreviews

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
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

func TestMain(m *testing.M) {
	os.Setenv("SESSION_SECRET", strings.Repeat("r", 48))
	os.Setenv("RATE_WRITE_PER_MIN", "100000")
	os.Setenv("SUBJECT_REVIEWS_PER_DAY", "100000")
	os.Setenv("FEATURE_SUBJECT_REVIEWS", "true")
	moderation.Notify = func(context.Context, int64, string) error { return nil }
	os.Exit(testdb.Main(m, "subjectreviews"))
}

/* ---------- helpers ---------- */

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

// user: a consented account, created `age` ago (reports count only from accounts 7+ days old).
func user(t *testing.T, role string, age time.Duration) int64 {
	t.Helper()
	testdb.Need(t)
	n := seq.Add(1)
	return scalar[int64](t, `insert into users (telegram_id, name, consent_at, university, role, created_at)
		values ($1, $2, now(), 'KATU', $3::user_role, now() - $4::interval) returning id`,
		700000+n, "Студент Тестов "+strconv.FormatInt(n, 10), role, fmt.Sprintf("%d seconds", int(age.Seconds())))
}

const (
	codePhil = "PHIL 1101"
	codePy   = "PYaP 112252"
	codeMath = "MATH 2201"
)

// student: an account with a Platonus link (status) whose transcript has Философия and whose gradebook has Python
// (gradebook names map to codes through the names snapshot).
func student(t *testing.T, status string, age time.Duration) int64 {
	t.Helper()
	uid := user(t, "student", age)
	exec(t, `insert into platonus_links (user_id, host, login_mask, session_ciphertext, status) values ($1, 'platonus.kazatu.kz', 'b.***li', 'v1:x:y', $2)`, uid, status)
	transcript := `{"courses":[{"number":1,"terms":[{"name":"1","subjects":[{"name":"Философия","code":"PHIL 1101"}]}]}]}`
	names := `{"byCode":{"PHIL 1101":{"ru":"Философия","kk":"Философия"},"PYaP 112252":{"ru":"Программирование на языке Python","kk":"Python тілінде бағдарламалау"}},
		"byName":{"философия":"PHIL 1101","программирование на языке python":"PYaP 112252"}}`
	book := `{"year":2026,"term":1,"subjects":[{"name":"Программирование на языке Python (PYaP 112252-16-L)","groups":[{"code":"PYaP 112252-16-L","teacher":"Иванов И.И.","weeks":{}}]},
		{"name":"Философия","groups":[{"code":"PHIL-201-L","teacher":"Сидорова Сауле Маратовна","weeks":{}}]}]}`
	exec(t, `insert into platonus_snapshots (user_id, kind, data) values ($1, 'transcript', $2), ($1, 'names', $3), ($1, 'gradebook', $4)`, uid, transcript, names, book)
	return uid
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

func review(code string, d, u, l int, tip string) map[string]any {
	return map[string]any{"code": code, "term": "2025-1", "difficulty": d, "usefulness": u, "workload": l, "tip": tip}
}

func get(t *testing.T, uid int64, code string) Subject {
	t.Helper()
	w := must(t, do(t, "GET", "/api/subject-reviews?code="+urlq(code), uid, nil), 200)
	var s Subject
	if err := json.Unmarshal(w.Body.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func urlq(s string) string { return strings.ReplaceAll(s, " ", "%20") }

// approveTip decides the pending queue item of uid's review of code through the admin API.
func approveTip(t *testing.T, admin, uid int64, code string, approve bool) {
	t.Helper()
	sub := scalar[int64](t, `select tip_submission from subject_reviews where user_id = $1 and ru_code = $2`, uid, code)
	verb := "approve"
	body := map[string]any{}
	if !approve {
		verb, body["reason"] = "reject", "Мәтін пән туралы емес"
	}
	must(t, do(t, "POST", "/api/admin/queue/"+strconv.FormatInt(sub, 10)+"/"+verb, admin, body), 200)
}

// cleanSubject removes every review of code so a test starts from zero (codes are shared across tests).
func cleanSubject(t *testing.T, code string) {
	exec(t, `delete from subject_reviews where ru_code = $1`, code)
}

/* ---------- filter (no database) ---------- */

func TestTipFilter(t *testing.T) {
	teachers := []string{"Иванов И.И.", "Сидорова Сауле Маратовна", "Ким В."}
	cases := []struct {
		tip, problem string
	}{
		{"Лекцияны конспектілеп отырыңыз, емтихан тесттен.", ""},
		{"Ұлы Отан соғысы тақырыбын жақсы оқыңыз.", ""},
		{"Практикада Python-ды көп жазасыз, үйде қайталаңыз.", ""},
		{"Ивановтың лекциясына барыңыз", "teacher_name"},
		{"У Ивановой строго", "teacher_name"},
		{"Сидороваға уақытында тапсырыңыз", "teacher_name"},
		{"Сауле Маратовна жақсы түсіндіреді", "teacher_name"},
		{"Иван Петрович требует конспект", "teacher_name"}, // patronymic, not in the list
		{"Гүлнар апай қатал", "teacher_name"},              // honorific
		{"Ким строгий", "teacher_name"},                    // a short surname, whole word
		{"Кимоно керек емес", ""},                          // «Ким» only as a whole word
		{"Сәуле емес, Сауленің сабағы", "teacher_name"},    // a first name with an ending
		{"Денсаулық сақтау тақырыбы маңызды", ""},          // «Сауле» does not hit «саулық»
		{"Ивaнов (латын a) қатал", "teacher_name"},         // a Latin lookalike letter
		{"Жаз маған +7 701 234 56 78", "personal_data"},
		{"пишите на test@example.kz", "personal_data"},
		{"ЖСН 990101300123 керек", "personal_data"},
		{"конспект t.me/somechannel", "personal_data"},
		{"бұл пән сука қиын", "profanity"},
	}
	for _, c := range cases {
		got, words := tipProblem(c.tip, teachers)
		if got != c.problem {
			t.Errorf("%q: got %q (%v), want %q", c.tip, got, words, c.problem)
		}
		if got == "teacher_name" && len(words) == 0 {
			t.Errorf("%q: no words named", c.tip)
		}
	}
	if s, ok := cleanTip("  a   b \n\n\n c \n d \n e \n f "); !ok || s != "a b\nc\nd\ne f" {
		t.Errorf("cleanTip: %q %v", s, ok)
	}
	if _, ok := cleanTip(strings.Repeat("ә", 501)); ok {
		t.Error("cleanTip accepted 501 runes")
	}
	if got := cleanSubjectName("Философия (PHIL-201-L)"); got != "Философия" {
		t.Errorf("cleanSubjectName: %q", got)
	}
	if got := cleanSubjectName("Иностранный язык (английский)"); got != "Иностранный язык (английский)" {
		t.Errorf("cleanSubjectName kept words: %q", got)
	}
}

/* ---------- API ---------- */

func TestFeatureOff(t *testing.T) {
	uid := student(t, "active", 0)
	t.Setenv("FEATURE_SUBJECT_REVIEWS", "false")
	must(t, do(t, "GET", "/api/subject-reviews?code=PHIL%201101", uid, nil), 404)
	must(t, do(t, "PUT", "/api/subject-reviews", uid, review(codePhil, 3, 4, 2, "")), 404)
}

func TestEligibility(t *testing.T) {
	// no Platonus link at all
	plain := user(t, "student", 0)
	w := must(t, do(t, "PUT", "/api/subject-reviews", plain, review(codePhil, 3, 4, 2, "")), 403)
	if errCode(w) != "no_platonus" {
		t.Fatalf("no link: %s", w.Body)
	}
	if s := get(t, plain, codePhil); s.CanWrite || s.Why != "no_platonus" {
		t.Fatalf("no link can write: %+v", s)
	}
	// an expired link does not count
	expired := student(t, "expired", 0)
	if w := must(t, do(t, "PUT", "/api/subject-reviews", expired, review(codePhil, 3, 4, 2, "")), 403); errCode(w) != "no_platonus" {
		t.Fatalf("expired: %s", w.Body)
	}
	// a subject the student never took
	st := student(t, "active", 0)
	if w := must(t, do(t, "PUT", "/api/subject-reviews", st, review(codeMath, 3, 4, 2, "")), 403); errCode(w) != "not_taken" {
		t.Fatalf("not taken: %s", w.Body)
	}
	if s := get(t, st, codeMath); s.CanWrite || s.Why != "not_taken" {
		t.Fatalf("not taken can write: %+v", s)
	}
	// transcript subject, and a gradebook-only subject matched through the names map (name has a group code)
	must(t, do(t, "PUT", "/api/subject-reviews", st, review(codePhil, 3, 4, 2, "")), 200)
	must(t, do(t, "PUT", "/api/subject-reviews", st, review(codePy, 4, 5, 4, "")), 200)
	if s := get(t, st, codePy); !s.CanWrite || s.Mine == nil || s.Mine.Usefulness != 5 {
		t.Fatalf("gradebook subject: %+v", s)
	}
	// by name: the own names map resolves «Python тілінде бағдарламалау» to the code
	w = must(t, do(t, "GET", "/api/subject-reviews?name="+strings.ReplaceAll("Python тілінде бағдарламалау", " ", "%20"), st, nil), 200)
	var byName Subject
	_ = json.Unmarshal(w.Body.Bytes(), &byName)
	if byName.Code != codePy || byName.Mine == nil {
		t.Fatalf("by name: %s", w.Body)
	}
	// validation
	for _, b := range []map[string]any{review(codePhil, 0, 4, 2, ""), review(codePhil, 3, 6, 2, ""), {"code": codePhil, "term": "1999-1", "difficulty": 1, "usefulness": 1, "workload": 1},
		{"code": codePhil, "term": "2025-3", "difficulty": 1, "usefulness": 1, "workload": 1}, review("", 1, 1, 1, ""), review(codePhil, 1, 1, 1, strings.Repeat("а", 501))} {
		must(t, do(t, "PUT", "/api/subject-reviews", st, b), 400)
	}
	// consent first
	exec(t, `update users set consent_at = null where id = $1`, st)
	if w := must(t, do(t, "PUT", "/api/subject-reviews", st, review(codePhil, 3, 4, 2, "")), 403); errCode(w) != "consent_required" {
		t.Fatalf("consent: %s", w.Body)
	}
	must(t, do(t, "GET", "/api/subject-reviews?code=PHIL%201101", 0, nil), 401)
}

func TestOnePerSubjectEditDelete(t *testing.T) {
	admin := user(t, "admin", 0)
	st := student(t, "active", 0)
	must(t, do(t, "PUT", "/api/subject-reviews", st, review(codePhil, 2, 2, 2, "Семинарға дайындалыңыз.")), 200)
	must(t, do(t, "PUT", "/api/subject-reviews", st, review(codePhil, 5, 4, 3, "Семинарға дайындалыңыз.")), 200)
	if n := scalar[int](t, `select count(*) from subject_reviews where user_id = $1 and ru_code = $2`, st, codePhil); n != 1 {
		t.Fatalf("rows: %d", n)
	}
	m := get(t, st, codePhil).Mine
	if m == nil || m.Difficulty != 5 || m.TipStatus != "pending" {
		t.Fatalf("edited: %+v", m)
	}
	// the unchanged tip kept its single queue item
	if n := scalar[int](t, `select count(*) from submissions where kind = $1 and submitted_by = $2 and status = 'pending'`, KindTip, st); n != 1 {
		t.Fatalf("queue items after a ratings edit: %d", n)
	}
	// a new tip replaces the pending item
	must(t, do(t, "PUT", "/api/subject-reviews", st, review(codePhil, 5, 4, 3, "Әр апта эссе жазасыз.")), 200)
	if n := scalar[int](t, `select count(*) from submissions where kind = $1 and submitted_by = $2 and status = 'pending'`, KindTip, st); n != 1 {
		t.Fatalf("queue items after a tip edit: %d", n)
	}
	// rejected: the student sees why
	approveTip(t, admin, st, codePhil, false)
	if m := get(t, st, codePhil).Mine; m.TipStatus != "rejected" || m.TipReason == nil || *m.TipReason == "" {
		t.Fatalf("rejected: %+v", m)
	}
	// removing the tip keeps the ratings
	must(t, do(t, "PUT", "/api/subject-reviews", st, review(codePhil, 5, 4, 3, "")), 200)
	if m := get(t, st, codePhil).Mine; m.Tip != "" || m.TipStatus != "none" {
		t.Fatalf("tip removed: %+v", m)
	}
	// delete: the row and its pending queue item go
	must(t, do(t, "PUT", "/api/subject-reviews", st, review(codePhil, 5, 4, 3, "Кітапханадан оқулық алыңыз.")), 200)
	must(t, do(t, "DELETE", "/api/subject-reviews?code=PHIL%201101", st, nil), 200)
	if n := scalar[int](t, `select count(*) from subject_reviews where user_id = $1`+` and ru_code = $2`, st, codePhil); n != 0 {
		t.Fatal("review survived delete")
	}
	if n := scalar[int](t, `select count(*) from submissions where kind = $1 and submitted_by = $2 and status = 'pending'`, KindTip, st); n != 0 {
		t.Fatalf("pending queue item survived delete: %d", n)
	}
	must(t, do(t, "DELETE", "/api/subject-reviews?code=PHIL%201101", st, nil), 404)
}

func TestThresholdAndAnonymity(t *testing.T) {
	cleanSubject(t, codePhil)
	admin := user(t, "admin", 0)
	viewer := user(t, "student", 0)
	var authors []int64
	for i := 0; i < 5; i++ {
		authors = append(authors, student(t, "active", 0))
	}
	tips := []string{"Әр семинарға эссе дайындаңыз.", "Дереккөздерді ерте оқыңыз.", "", "Емтихан ауызша, сұрақтар алдын ала беріледі.", ""}
	for i, a := range authors[:4] {
		must(t, do(t, "PUT", "/api/subject-reviews", a, review(codePhil, 2+i%3, 4, 3, tips[i])), 200)
	}
	// 4 reviews: «Пікір аз», nothing about them
	s := get(t, viewer, codePhil)
	if s.Enough || s.Count != nil || s.Avg != nil || len(s.Tips) != 0 {
		t.Fatalf("below 5 shown: %+v", s)
	}
	must(t, do(t, "PUT", "/api/subject-reviews", authors[4], review(codePhil, 5, 2, 5, tips[4])), 200)
	s = get(t, viewer, codePhil)
	if !s.Enough || s.Count == nil || *s.Count != 5 || s.Avg == nil {
		t.Fatalf("5 reviews not shown: %+v", s)
	}
	// difficulty 2,3,4,2,5 -> 3.2; usefulness 4,4,4,4,2 -> 3.6; workload 3,3,3,3,5 -> 3.4
	if *s.Avg != (Averages{3.2, 3.6, 3.4}) {
		t.Fatalf("averages: %+v", *s.Avg)
	}
	// tips wait for a moderator
	if len(s.Tips) != 0 {
		t.Fatalf("unmoderated tips shown: %+v", s.Tips)
	}
	// the queue hides the author from the moderator too
	w := must(t, do(t, "GET", "/api/admin/queue?kind="+KindTip, admin, nil), 200)
	var q struct {
		Items []map[string]any `json:"items"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &q)
	if len(q.Items) < 3 {
		t.Fatalf("queue: %s", w.Body)
	}
	for _, it := range q.Items {
		if it["author"] != nil || it["submitted_by"] != nil || it["anonymous"] != true {
			t.Fatalf("queue shows the author: %v", it)
		}
	}
	for i, a := range authors[:4] {
		if tips[i] != "" {
			approveTip(t, admin, a, codePhil, true)
		}
	}
	w = must(t, do(t, "GET", "/api/subject-reviews?code=PHIL%201101", viewer, nil), 200)
	if err := json.Unmarshal(w.Body.Bytes(), &s); err != nil || len(s.Tips) != 3 {
		t.Fatalf("published tips: %s", w.Body)
	}
	// no author anywhere in what another student gets
	body := w.Body.String()
	for _, a := range authors {
		name := scalar[string](t, `select name from users where id = $1`, a)
		if strings.Contains(body, name) || strings.Contains(body, `"user_id"`) || strings.Contains(body, `"userId"`) {
			t.Fatalf("author leaked: %s", body)
		}
	}
	if s.Mine != nil || strings.Contains(body, "2025-1") {
		t.Fatalf("someone else's review or term shown: %s", body)
	}
	// the batch summary for gradebook cards: only subjects with enough reviews
	w = must(t, do(t, "GET", "/api/subject-reviews/summary?code=PHIL%201101&code=PYaP%20112252", viewer, nil), 200)
	var sum struct {
		Items map[string]struct {
			Count int `json:"count"`
		} `json:"items"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &sum)
	if sum.Items[codePhil].Count != 5 || len(sum.Items) != 1 {
		t.Fatalf("summary: %s", w.Body)
	}
	// SUBJECT_REVIEWS_MIN can raise k, never lower it
	t.Setenv("SUBJECT_REVIEWS_MIN", "2")
	if MinReviews() != 5 {
		t.Fatal("k lowered below 5")
	}
	t.Setenv("SUBJECT_REVIEWS_MIN", "6")
	if get(t, viewer, codePhil).Enough {
		t.Fatal("k=6 still shows 5 reviews")
	}
}

func TestTeacherNameAndPersonalDataRefused(t *testing.T) {
	st := student(t, "active", 0)
	// the student's own gradebook teacher
	w := must(t, do(t, "PUT", "/api/subject-reviews", st, review(codePy, 3, 4, 2, "Ивановтың практикасы қиын")), 400)
	if errCode(w) != "teacher_name" || !strings.Contains(w.Body.String(), "Ивановтың") {
		t.Fatalf("own teacher: %s", w.Body)
	}
	// a teacher of the same subject in another student's gradebook
	other := user(t, "student", 0)
	exec(t, `insert into platonus_links (user_id, host, login_mask, session_ciphertext) values ($1, 'platonus.kazatu.kz', 'x', 'v1:x:y')`, other)
	exec(t, `insert into platonus_snapshots (user_id, kind, data) values ($1, 'gradebook:2025:2', $2)`, other,
		`{"year":2025,"term":2,"subjects":[{"name":"Программирование на языке Python (PYaP 112252-40-Lab)","groups":[{"code":"x","teacher":"Жумабекова Г.","weeks":{}}]}]}`)
	if w := must(t, do(t, "PUT", "/api/subject-reviews", st, review(codePy, 3, 4, 2, "Жумабековаға зертханалықты уақытында тапсырыңыз")), 400); errCode(w) != "teacher_name" {
		t.Fatalf("other student's teacher: %s", w.Body)
	}
	w = do(t, "PUT", "/api/subject-reviews", st, review(codePy, 3, 4, 2, "Сұрақ болса +7 701 234 5678"))
	if w.Code != 400 || errCode(w) != "personal_data" {
		t.Fatalf("phone: %d %s", w.Code, w.Body)
	}
	if w := must(t, do(t, "PUT", "/api/subject-reviews", st, review(codePy, 3, 4, 2, "ИИН 990101300123")), 400); errCode(w) != "personal_data" {
		t.Fatalf("IIN: %s", w.Body)
	}
	// nothing was stored by the refused writes
	if n := scalar[int](t, `select count(*) from subject_reviews where user_id = $1`, st); n != 0 {
		t.Fatalf("refused review stored: %d", n)
	}
	must(t, do(t, "PUT", "/api/subject-reviews", st, review(codePy, 3, 4, 2, "Зертханалықтарды үйде алдын ала жазып алыңыз")), 200)
}

func TestRLSIsolation(t *testing.T) {
	a, b := student(t, "active", 0), student(t, "active", 0)
	must(t, do(t, "PUT", "/api/subject-reviews", a, review(codePhil, 3, 3, 3, "")), 200)
	count := func(uid int64, sql string, args ...any) int {
		var n int
		if err := db.WithUser(ctxb(), uid, func(tx pgx.Tx) error { return tx.QueryRow(ctxb(), sql, args...).Scan(&n) }); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if count(a, `select count(*) from subject_reviews where user_id = $1`, a) != 1 {
		t.Fatal("owner cannot read own review")
	}
	if count(b, `select count(*) from subject_reviews where user_id = $1`, a) != 0 {
		t.Fatal("RLS let another student read the review")
	}
	if count(b, `select count(*) from subject_reviews`) != 0 {
		t.Fatal("RLS let another student list reviews")
	}
	// app_user has no write grant at all: writes are the server's, after the eligibility check
	for _, q := range []string{
		`insert into subject_reviews (user_id, ru_code, term, difficulty, usefulness, workload) values (app_user_id(), 'X 1', '2025-1', 1, 1, 1)`,
		`update subject_reviews set difficulty = 1`,
		`delete from subject_reviews`,
	} {
		err := db.WithUser(ctxb(), b, func(tx pgx.Tx) error { _, err := tx.Exec(ctxb(), q); return err })
		if err == nil {
			t.Fatalf("app_user wrote: %s", q)
		}
	}
	if scalar[int](t, `select difficulty from subject_reviews where user_id = $1 and ru_code = $2`, a, codePhil) != 3 {
		t.Fatal("review changed")
	}
	// the data export has the own review only
	var out json.RawMessage
	err := db.WithUser(ctxb(), b, func(tx pgx.Tx) error {
		var err error
		out, err = me.Rows(ctxb(), tx, `select ru_code from subject_reviews where user_id = app_user_id()`)
		return err
	})
	if err != nil || string(out) != "[]" {
		t.Fatalf("export of b: %s %v", out, err)
	}
}

func TestReportHidesAndRequeues(t *testing.T) {
	cleanSubject(t, codePy)
	admin := user(t, "admin", 0)
	var authors []int64
	for i := 0; i < 5; i++ {
		authors = append(authors, student(t, "active", 0))
		tip := ""
		if i == 0 {
			tip = "Лабораторияларды алдын ала оқыңыз."
		}
		must(t, do(t, "PUT", "/api/subject-reviews", authors[i], review(codePy, 3, 4, 3, tip)), 200)
	}
	approveTip(t, admin, authors[0], codePy, true)
	viewer := user(t, "student", 0)
	s := get(t, viewer, codePy)
	if len(s.Tips) != 1 {
		t.Fatalf("published tip: %+v", s)
	}
	tipID := strconv.FormatInt(s.Tips[0].ID, 10)
	// a pending (unpublished) tip cannot be reported
	must(t, do(t, "POST", "/api/reports", viewer, map[string]any{"kind": KindTip, "id": "999999999", "reason": "Жеке деректер"}), 404)
	// three accounts older than 7 days hide it (REPORT_HIDE_AFTER = 3)
	for i := 0; i < 3; i++ {
		rep := user(t, "student", 8*24*time.Hour)
		w := must(t, do(t, "POST", "/api/reports", rep, map[string]any{"kind": KindTip, "id": tipID, "reason": "Оқытушы туралы жазылған"}), 200)
		hidden := strings.Contains(w.Body.String(), `"hidden":true`)
		if hidden != (i == 2) {
			t.Fatalf("report %d: %s", i, w.Body)
		}
	}
	if len(get(t, viewer, codePy).Tips) != 0 {
		t.Fatal("reported tip still shown")
	}
	if st := scalar[string](t, `select tip_status from subject_reviews where id = $1`, s.Tips[0].ID); st != "hidden" {
		t.Fatalf("status %s", st)
	}
	// back in the queue, marked as reported, still without the author
	sub := scalar[int64](t, `select tip_submission from subject_reviews where id = $1`, s.Tips[0].ID)
	if p := scalar[string](t, `select payload->>'reported' from submissions where id = $1 and status = 'pending'`, sub); p != "true" {
		t.Fatalf("requeued payload: %s", p)
	}
	// the moderator keeps it: shown again, the reports stop counting
	approveTip(t, admin, authors[0], codePy, true)
	if len(get(t, viewer, codePy).Tips) != 1 {
		t.Fatal("kept tip not shown again")
	}
	if n := scalar[int](t, `select count(*) from reports where target_kind = $1 and target_id = $2 and not dismissed`, KindTip, tipID); n != 0 {
		t.Fatalf("open reports after the decision: %d", n)
	}
	// the author's own tip in the reports list is dismissible like any other kind
	rep := user(t, "student", 8*24*time.Hour)
	must(t, do(t, "POST", "/api/reports", rep, map[string]any{"kind": KindTip, "id": tipID, "reason": "Тағы да шағым"}), 200)
	w := must(t, do(t, "GET", "/api/admin/reports", admin, nil), 200)
	if !strings.Contains(w.Body.String(), KindTip) {
		t.Fatalf("reports list: %s", w.Body)
	}
	must(t, do(t, "POST", "/api/admin/reports/dismiss", admin, map[string]any{"kind": KindTip, "id": tipID, "reason": "ok"}), 200)
}

func TestAccountDeletionCascades(t *testing.T) {
	st := student(t, "active", 0)
	must(t, do(t, "PUT", "/api/subject-reviews", st, review(codePhil, 3, 3, 3, "Конспект жүргізіңіз.")), 200)
	id := scalar[int64](t, `select id from subject_reviews where user_id = $1`, st)
	rep := user(t, "student", 8*24*time.Hour)
	exec(t, `insert into reports (target_kind, target_id, reporter_id, reason) values ($1, $2, $3, 'fixture')`, KindTip, strconv.FormatInt(id, 10), rep)
	if err := me.Delete(ctxb(), st); err != nil {
		t.Fatal(err)
	}
	if n := scalar[int](t, `select count(*) from subject_reviews where user_id = $1`, st); n != 0 {
		t.Fatal("reviews survived account deletion")
	}
	if n := scalar[int](t, `select count(*) from submissions where kind = $1 and payload->>'review' = $2`, KindTip, strconv.FormatInt(id, 10)); n != 0 {
		t.Fatal("queue item survived account deletion")
	}
	if n := scalar[int](t, `select count(*) from reports where target_kind = $1 and target_id = $2`, KindTip, strconv.FormatInt(id, 10)); n != 0 {
		t.Fatal("reports on the deleted tip survived")
	}
}
