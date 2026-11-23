package legacy

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "rewrite golden files")

func read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func golden(t *testing.T, name string, v any) {
	t.Helper()
	got, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	path := "testdata/" + name
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test -update)", err)
	}
	if string(want) != string(got) {
		t.Fatalf("%s differs from golden output; run `go test -update` and review the diff", name)
	}
}

const loginPage = `<html><head><title>Platonus</title></head><body>
<form action="/rest/api/login" method="post"><input name="login" type="text"><input name="password" type="password"></form></body></html>`

func TestGradebookGolden(t *testing.T) {
	gb, err := ParseGradebook(read(t, "current_progress_gradebook_student.html"))
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "gradebook.golden.json", gb)

	if gb.StudentID != "1001" || gb.Year != 2026 || gb.Term != 1 || len(gb.Years) != 2 || len(gb.Terms) != 4 || len(gb.Subjects) != 6 {
		t.Fatalf("header: %+v", gb)
	}
	s := gb.Subjects[0]
	if s.Name != "Вероятность и статистика в компьютерных науках" || len(s.Groups) != 3 {
		t.Fatalf("subject: %+v", s.Name)
	}
	if s.TK1Total.Raw != "80.0" || s.RK1.Value != 81 || s.R1.Value != 80.67 || s.TK2Total.Value != 21.08 ||
		s.AdmissionRating.Value != 40 || s.FinalControl.Raw != "недоп." || s.FinalPercent.Value != 0 || s.FinalLetter.Raw != "F" {
		t.Fatalf("subject columns: %+v", s)
	}
	if s.RK2.Kind != MarkEmpty {
		t.Fatalf("RK2 should be empty: %+v", s.RK2)
	}
	g := s.Groups[0]
	if g.Code != "VSKN 112152-17-L" || g.Teacher != "Преподавателев А.А." {
		t.Fatalf("group: %+v", g)
	}
	if g.Weeks[1].Kind != MarkNotHeld || g.Weeks[6].Value != 90 || g.Weeks[6].Kind != MarkNumber || g.Weeks[14].Kind != MarkEmpty || len(g.Weeks) != 15 {
		t.Fatalf("weeks: %+v", g.Weeks)
	}
	if g.TK1.Value != 90 || g.TK2.Raw != "0.0" {
		t.Fatalf("tk: %+v %+v", g.TK1, g.TK2)
	}
	// group 3 has weekly marks
	g3 := s.Groups[2]
	if g3.Weeks[3].Value != 72 || g3.Weeks[5].Value != 85 || g3.TK2.Value != 42.17 {
		t.Fatalf("group3: %+v", g3)
	}
	// 2-group subject
	if len(gb.Subjects[3].Groups) != 2 {
		t.Fatalf("groups of 4th subject: %d", len(gb.Subjects[3].Groups))
	}
	if _, ok := s.Columns["РК1"]; !ok {
		t.Fatalf("Columns map: %v", s.Columns)
	}
}

func TestGradebookSingleGroupAndMissingColumns(t *testing.T) {
	const page = `<form action="current_progress_gradebook_student"><input type="hidden" name="studentID" value="5">
<select name="year"><option value="2026" selected>2026 - 2027</option></select><select name="term"><option value="2" selected>2</option></select></form>
<table><thead><tr><td class="tableHeaderClass">Дисциплина</td><td class="tableHeaderClass">Учебный поток</td><td class="tableHeaderClass">1</td><td class="tableHeaderClass">РК1</td></tr></thead>
<tbody><tr class="subject"><td>Физика</td><td>F-1</td><td>95</td><td>90</td></tr></tbody></table>`
	gb, err := ParseGradebook(page)
	if err != nil {
		t.Fatal(err)
	}
	if gb.Term != 2 || len(gb.Subjects) != 1 {
		t.Fatalf("%+v", gb)
	}
	s := gb.Subjects[0]
	if s.Name != "Физика" || len(s.Groups) != 1 || s.Groups[0].Code != "F-1" || s.Groups[0].Weeks[1].Value != 95 || s.RK1.Value != 90 {
		t.Fatalf("%+v", s)
	}
	if s.Groups[0].Teacher != "" || s.FinalLetter.Raw != "" {
		t.Fatalf("missing columns must be zero values: %+v", s)
	}
}

func TestGradebookEmptyTerm(t *testing.T) {
	const page = `<form action="current_progress_gradebook_student"><select name="year"><option value="2025" selected>2025</option></select></form>`
	gb, err := ParseGradebook(page)
	if err != nil || len(gb.Subjects) != 0 || gb.Year != 2025 {
		t.Fatalf("%+v %v", gb, err)
	}
}

func TestDiffGradebook(t *testing.T) {
	old, _ := ParseGradebook(read(t, "current_progress_gradebook_student.html"))
	next, _ := ParseGradebook(read(t, "current_progress_gradebook_student.html"))
	if d := DiffGradebook(old, next); len(d) != 0 {
		t.Fatalf("identical gradebooks must not diff: %+v", d)
	}
	// new weekly mark + changed RK1 + derived average change
	g := &next.Subjects[0].Groups[0]
	g.Weeks[7] = parseMark("88")
	g.TK1 = parseMark("89.0")
	next.Subjects[0].RK1 = parseMark("85")
	next.Subjects[0].RK2 = parseMark("70") // was empty -> new
	d := DiffGradebook(old, next)
	find := func(col string, derived bool) *Change {
		for i := range d {
			if d[i].Column == col && d[i].Derived == derived {
				return &d[i]
			}
		}
		return nil
	}
	if c := find("7", false); c == nil || c.Kind != ChangeNew || c.Old != "н.п." || c.New != "88" || c.Group != "VSKN 112152-17-L" {
		t.Fatalf("week: %+v in %+v", c, d)
	}
	if c := find("РК1", false); c == nil || c.Kind != ChangeChanged || c.Old != "81" || c.New != "85" {
		t.Fatalf("rk1: %+v", c)
	}
	if c := find("РК2", false); c == nil || c.Kind != ChangeNew {
		t.Fatalf("rk2: %+v", c)
	}
	if c := find("ТК1", true); c == nil || c.Kind != ChangeChanged {
		t.Fatalf("tk1: %+v", c)
	}
	if len(d) != 4 {
		t.Fatalf("expected 4 changes, got %d: %+v", len(d), d)
	}
	// from nothing: every set mark is new; nil previous is allowed
	all := DiffGradebook(nil, old)
	if len(all) == 0 {
		t.Fatal("first snapshot should report set marks")
	}
	for _, c := range all {
		if c.Kind != ChangeNew {
			t.Fatalf("%+v", c)
		}
	}
	if DiffGradebook(old, nil) != nil {
		t.Fatal("nil next")
	}
}

func TestIUPGolden(t *testing.T) {
	iup, err := ParseIUP(read(t, "indcur.html"))
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "iup.golden.json", iup)
	if iup.StudentID != "1001" || len(iup.Periods) != 4 || len(iup.Warnings) != 9 {
		t.Fatalf("iup: periods=%d warnings=%d", len(iup.Periods), len(iup.Warnings))
	}
	p := iup.Periods[0]
	if p.Course != 1 || p.StudyYear != "2025-2026" || p.Period != 1 || p.Term != 1 || len(p.Subjects) != 7 || p.TotalCredits != 30 {
		t.Fatalf("period 0: %+v", p)
	}
	s := p.Subjects[1]
	if s.Number != 2 || s.Category != "ОК" || s.Code != "IKT 1103" || s.Credits != 5 || s.Control != "Экзамен" || s.Mark != "A-" ||
		len(s.Lessons) != 3 || s.Lessons[1].Kind != "Лабораторные работы" || s.Lessons[1].Hours != 30 {
		t.Fatalf("subject: %+v", s)
	}
	p3 := iup.Periods[2]
	if p3.Course != 2 || p3.Term != 1 || p3.Period != 3 {
		t.Fatalf("period 3: %+v", p3)
	}
	var elective *IUPSubject
	for i := range p3.Subjects {
		if p3.Subjects[i].Category == "КВ" {
			elective = &p3.Subjects[i]
		}
	}
	if elective == nil || !elective.Elective || elective.Mark != "" {
		t.Fatalf("elective: %+v", elective)
	}
	// practice rows keep "Итоговая оценка по практике" as control form and are subjects, not totals
	found := false
	for _, s := range iup.Periods[1].Subjects {
		if s.Code == "UP 1215" && s.Control == "Итоговая оценка по практике" && s.Mark == "A-" {
			found = true
		}
	}
	if !found {
		t.Fatal("practice subject missing")
	}
	if len(iup.Totals) == 0 {
		t.Fatal("totals missing")
	}
}

func TestCalendarGolden(t *testing.T) {
	cal, err := ParseCalendar(read(t, "calendarview.html"))
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "calendar.golden.json", cal)
	if cal.YearFrom != 2026 || cal.YearTo != 2027 || len(cal.Events) != 10 {
		t.Fatalf("calendar: %d events, years %d-%d", len(cal.Events), cal.YearFrom, cal.YearTo)
	}
	d := func(y int, m time.Month, day int) time.Time { return time.Date(y, m, day, 0, 0, 0, 0, time.UTC) }
	by := func(kind EventKind, sem string, n int) *Event {
		for i := range cal.Events {
			e := &cal.Events[i]
			if e.Kind == kind && strings.HasPrefix(e.Semester, sem) && e.Number == n {
				return e
			}
		}
		return nil
	}
	if e := by(EventSemester, "Осенний", 0); e == nil || !e.Start.Equal(d(2026, 9, 1)) || !e.End.Equal(d(2026, 12, 11)) || e.Weeks != 15 {
		t.Fatalf("autumn semester: %+v", e)
	}
	if e := by(EventBoundary, "Осенний", 1); e == nil || !e.Start.Equal(d(2026, 10, 12)) || !e.End.Equal(d(2026, 10, 16)) {
		t.Fatalf("RK1: %+v", e)
	}
	if e := by(EventExamSession, "Весенний", 0); e == nil || !e.Start.Equal(d(2027, 5, 3)) || !e.End.Equal(d(2027, 5, 14)) {
		t.Fatalf("spring session: %+v", e)
	}
	if e := by(EventPractice, "Весенний", 0); e == nil || !e.Start.Equal(d(2027, 5, 17)) {
		t.Fatalf("practice: %+v", e)
	}
	if e := by(EventFinalGrading, "Весенний", 0); e == nil || !e.End.Equal(d(2027, 6, 11)) {
		t.Fatalf("final grading: %+v", e)
	}
	for _, e := range cal.Events {
		if !e.HasDates() {
			t.Errorf("event without dates: %+v", e)
		}
	}
}

func TestCalendarDateTexts(t *testing.T) {
	from, to := 2026, 2027
	cases := []struct {
		in         string
		start, end time.Time
		ok         bool
	}{
		{"1 сентября", time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), true},
		{"12-16 октября", time.Date(2026, 10, 12, 0, 0, 0, 0, time.UTC), time.Date(2026, 10, 16, 0, 0, 0, 0, time.UTC), true},
		{"30 декабря - 5 января", time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC), true},
		{"27 июня – 31 августа", time.Date(2027, 6, 27, 0, 0, 0, 0, time.UTC), time.Date(2027, 8, 31, 0, 0, 0, 0, time.UTC), true},
		{"скоро", time.Time{}, time.Time{}, false},
		{"", time.Time{}, time.Time{}, false},
	}
	for _, c := range cases {
		s, e, ok := parseDateText(c.in, from, to)
		if ok != c.ok || !s.Equal(c.start) || !e.Equal(c.end) {
			t.Errorf("%q -> %v %v %v", c.in, s, e, ok)
		}
	}
}

func TestCalendarHolidayRows(t *testing.T) {
	const page = `<table><tr><td class="plainHeader"><b>Академический календарь<br>на 2026 - 2027 учебный год<br>cohort</b></td></tr></table>
<h4>Зимний семестр</h4><h5>Каникулы</h5><table><tr><td class="tdPeriodName">Зимние каникулы</td><td class="tdPeriod">28 декабря - 10 января</td></tr><tr><td class="tdPeriodName">Что-то странное</td><td class="tdPeriod">когда-нибудь</td></tr></table>`
	cal, err := ParseCalendar(page)
	if err != nil || len(cal.Events) != 2 {
		t.Fatalf("%v %+v", err, cal)
	}
	if e := cal.Events[0]; e.Kind != EventHoliday || e.End.Year() != 2027 || e.Start.Year() != 2026 {
		t.Fatalf("%+v", e)
	}
	if e := cal.Events[1]; e.Kind != EventHoliday || e.HasDates() || e.Raw != "когда-нибудь" {
		t.Fatalf("%+v", e)
	}
}

func TestSessionExpiredAndUnrecognized(t *testing.T) {
	parsers := map[string]func(string) error{
		"gradebook": func(s string) error { _, err := ParseGradebook(s); return err },
		"iup":       func(s string) error { _, err := ParseIUP(s); return err },
		"calendar":  func(s string) error { _, err := ParseCalendar(s); return err },
	}
	for name, p := range parsers {
		if err := p(loginPage); !errors.Is(err, ErrSessionExpired) {
			t.Errorf("%s: login page -> %v, want ErrSessionExpired", name, err)
		}
		for _, junk := range []string{"", "not html at all", "<html><body><h1>Oops</h1></body></html>", "<table><tr><td>x</td></tr></table>"} {
			err := p(junk)
			if !errors.Is(err, ErrUnrecognizedPage) {
				t.Errorf("%s: %q -> %v, want ErrUnrecognizedPage", name, junk, err)
			}
		}
	}
	// the real pages must not look like login pages and must not be recognised as each other
	if _, err := ParseGradebook(read(t, "calendarview.html")); err == nil {
		t.Error("calendar parsed as gradebook")
	}
	if _, err := ParseCalendar(read(t, "indcur.html")); err == nil {
		t.Error("iup parsed as calendar")
	}
}

type recDoer struct {
	last *http.Request
	h    http.Handler
}

func (r *recDoer) Do(req *http.Request) (*http.Response, error) {
	r.last = req
	req.AddCookie(&http.Cookie{Name: "JSESSIONID", Value: "x"})
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	resp := rec.Result()
	resp.Request = req
	return resp, nil
}

func TestFetchers(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie("JSESSIONID"); err != nil || c.Value != "x" {
			t.Error("cookie from Doer missing")
		}
		switch r.URL.Path {
		case "/current_progress_gradebook_student":
			w.Write([]byte(read(t, "current_progress_gradebook_student.html")))
		case "/indcur":
			w.Write([]byte(read(t, "indcur.html")))
		case "/calendarview":
			w.Write([]byte(read(t, "calendarview.html")))
		default:
			w.WriteHeader(404)
		}
	})
	d := &recDoer{h: h}
	ctx := context.Background()
	gb, err := FetchGradebook(ctx, d, "https://platonus.example/", 2026, 1, WithStudentID("1001"))
	if err != nil || len(gb.Subjects) != 6 {
		t.Fatalf("%v", err)
	}
	if got := d.last.URL.String(); got != "https://platonus.example/current_progress_gradebook_student?studentID=1001&term=1&year=2026" {
		t.Fatalf("url %s", got)
	}
	if _, err := FetchGradebook(ctx, d, "https://platonus.example", 0, 0); err != nil || d.last.URL.RawQuery != "" {
		t.Fatalf("default selection: %v %q", err, d.last.URL.RawQuery)
	}
	if _, err := FetchIUP(ctx, d, "https://platonus.example", WithIUPFilter(2, 1)); err != nil || d.last.URL.RawQuery != "courseNumber=2&studyYear=0&termNumber=1" {
		t.Fatalf("iup: %v %q", err, d.last.URL.RawQuery)
	}
	if cal, err := FetchCalendar(ctx, d, "https://platonus.example"); err != nil || len(cal.Events) == 0 {
		t.Fatalf("calendar: %v", err)
	}
}

func TestFetchSessionExpired(t *testing.T) {
	login := &recDoer{h: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(loginPage)) })}
	if _, err := FetchGradebook(context.Background(), login, "https://p.example", 0, 0); !errors.Is(err, ErrSessionExpired) {
		t.Fatalf("login page body: %v", err)
	}
	unauth := &recDoer{h: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) })}
	if _, err := FetchIUP(context.Background(), unauth, "https://p.example"); !errors.Is(err, ErrSessionExpired) {
		t.Fatalf("401: %v", err)
	}
	forbidden := &recDoer{h: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403) })}
	var he *HTTPError
	if _, err := FetchCalendar(context.Background(), forbidden, "https://p.example"); !errors.As(err, &he) || he.Status != 403 {
		t.Fatalf("403 must be a plain HTTP error (not necessarily expiry): %v", err)
	}
}
