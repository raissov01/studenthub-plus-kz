package client

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
)

const nginx404 = "<html>\r\n<head><title>404 Not Found</title></head>\r\n<body><center><h1>404 Not Found</h1></center><hr><center>nginx</center></body>\r\n</html>"

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// newTestClient starts a TLS server with h and returns a client wired to it.
func newTestClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	c, err := New(srv.URL, Creds{SID: "sid-secret", Token: "tok-secret", Cookies: []*http.Cookie{{Name: "JSESSIONID", Value: "abc"}}})
	if err != nil {
		t.Fatal(err)
	}
	c.HTTP.Transport = srv.Client().Transport
	return c
}

func serveJSON(b []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(b)
	}
}

func TestNewRequiresHTTPS(t *testing.T) {
	for _, u := range []string{"http://platonus.example", "", "ftp://x", "https://"} {
		if _, err := New(u, Creds{}); err == nil {
			t.Errorf("New(%q) accepted", u)
		}
	}
	c, err := New("https://platonus.example/", Creds{})
	if err != nil {
		t.Fatal(err)
	}
	if c.BaseURL != "https://platonus.example" || c.HTTP.Timeout.Seconds() != 15 {
		t.Errorf("bad defaults: %+v", c)
	}
}

func TestRequestHeaders(t *testing.T) {
	var mu sync.Mutex
	var got *http.Request
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = r
		mu.Unlock()
		_, _ = w.Write(fixture(t, "person.json"))
	})
	for lang, want := range map[string]string{"": "ru", "ru": "ru", "kz": "kz", "kk": "kz", "en": "en", "xx": "ru"} {
		c.Lang = lang
		if _, err := c.PersonID(context.Background()); err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		r := got
		mu.Unlock()
		if r.Header.Get("sid") != "sid-secret" || r.Header.Get("token") != "tok-secret" {
			t.Errorf("sid/token missing: %v", r.Header)
		}
		if r.Header.Get("Accept") != "*/*" {
			t.Errorf("Accept = %q", r.Header.Get("Accept"))
		}
		if r.Header.Get("Accept-Language") != want {
			t.Errorf("lang %q: Accept-Language = %q, want %q", lang, r.Header.Get("Accept-Language"), want)
		}
		if ck, err := r.Cookie("JSESSIONID"); err != nil || ck.Value != "abc" {
			t.Errorf("cookie missing: %v", err)
		}
	}
}

func TestPersonID(t *testing.T) {
	c := newTestClient(t, serveJSON(fixture(t, "person.json")))
	id, err := c.PersonID(context.Background())
	if err != nil || id != 1001 {
		t.Fatalf("id=%d err=%v", id, err)
	}
}

func TestErrorClassification(t *testing.T) {
	// handler(path) decides per call; the health check path is the student card (healthPath).
	tests := []struct {
		name    string
		handler http.HandlerFunc
		call    func(*Client) error
		want    error
	}{
		{"health 401 -> unauthorized", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) },
			func(c *Client) error { _, err := c.PersonID(context.Background()); return err }, ErrUnauthorized},
		{"health 403 json -> unauthorized", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(403)
			_, _ = w.Write([]byte(`{"error":"x"}`))
		},
			func(c *Client) error { _, err := c.PersonID(context.Background()); return err }, ErrUnauthorized},
		{"403 nginx-404 html -> not found, not auth", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403); _, _ = w.Write([]byte(nginx404)) },
			func(c *Client) error { _, err := c.StudentCard(context.Background()); return err }, ErrNotFound},
		{"404 -> not found", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) },
			func(c *Client) error { _, err := c.Transcript(context.Background()); return err }, ErrNotFound},
		{"data 403 + health 403 -> unauthorized", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403); _, _ = w.Write([]byte(`{}`)) },
			func(c *Client) error { _, err := c.StudentCard(context.Background()); return err }, ErrUnauthorized},
		{"data 403 + health ok -> forbidden", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == healthPath {
				_, _ = w.Write([]byte(`{"studentID":5}`))
				return
			}
			w.WriteHeader(403)
			_, _ = w.Write([]byte(`{}`))
		}, func(c *Client) error { _, err := c.Transcript(context.Background()); return err }, ErrForbidden},
		{"public personID 200 does not hide an expired token", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == personPath {
				_, _ = w.Write([]byte(`{"personID":5}`))
				return
			}
			w.WriteHeader(401)
		}, func(c *Client) error { _, err := c.Transcript(context.Background()); return err }, ErrUnauthorized},
		{"non-JSON 200 -> unexpected", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("<html>login</html>")) },
			func(c *Client) error { _, err := c.StudentCard(context.Background()); return err }, ErrUnexpected},
		{"schema mismatch -> unexpected", serveJSON([]byte(`{"personID":"abc"}`)),
			func(c *Client) error { _, err := c.PersonID(context.Background()); return err }, ErrUnexpected},
		{"missing personID -> unexpected", serveJSON([]byte(`{}`)),
			func(c *Client) error { _, err := c.PersonID(context.Background()); return err }, ErrUnexpected},
		{"missing transcript key -> unexpected", serveJSON([]byte(`{}`)),
			func(c *Client) error { _, err := c.Transcript(context.Background()); return err }, ErrUnexpected},
		{"500 -> unavailable", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) },
			func(c *Client) error { _, err := c.Transcript(context.Background()); return err }, ErrUnavailable},
		{"429 -> unavailable", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(429) },
			func(c *Client) error { _, err := c.Transcript(context.Background()); return err }, ErrUnavailable},
		{"redirect not followed -> unexpected", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/login" {
				t.Error("redirect was followed")
			}
			http.Redirect(w, r, "/login", http.StatusFound)
		}, func(c *Client) error { _, err := c.Transcript(context.Background()); return err }, ErrUnexpected},
		{"405 -> unexpected", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(405) },
			func(c *Client) error { _, err := c.Programmes(context.Background()); return err }, ErrUnexpected},
		{"oversized body -> unexpected", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(strings.Repeat("a", maxBody+10))) },
			func(c *Client) error { _, err := c.Transcript(context.Background()); return err }, ErrUnexpected},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := newTestClient(t, tc.handler)
			err := tc.call(c)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if err != nil && (strings.Contains(err.Error(), "sid-secret") || strings.Contains(err.Error(), "tok-secret")) {
				t.Errorf("error leaks credentials: %v", err)
			}
		})
	}
}

func TestNetworkErrorIsUnavailable(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	c, _ := New(srv.URL, Creds{SID: "s", Token: "t"})
	c.HTTP.Transport = srv.Client().Transport
	srv.Close()
	if _, err := c.PersonID(context.Background()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
}

func TestContextCancel(t *testing.T) {
	c := newTestClient(t, serveJSON(fixture(t, "person.json")))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.PersonID(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestStudentCard(t *testing.T) {
	var path string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_, _ = w.Write(fixture(t, "gpa_card.json"))
	})
	c.Lang = "kz"
	card, err := c.StudentCard(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if path != "/rest/integralGpa/selfStudentCard/kz" {
		t.Errorf("path = %s", path)
	}
	if card.Name != "Тестов Тест Тестович" || card.Status != "Обучающийся" || card.Course != 2 ||
		card.FacultyID != 7 || card.CafedraID != 31 || card.ProfessionID != 215 || card.SpecializationID != 402 ||
		card.GroupID != 5001 || card.DegreeID != 1 || card.StudyFormID != 1 {
		t.Errorf("card = %+v", card)
	}
	if card.AcademicGPA != 3.1 || card.IntegralGPA != 2.9 || card.ScientificGPA != 3.5 || card.SocialGPA != 1.0 {
		t.Errorf("gpa = %+v", card)
	}
	if len(card.TermMarks) != 1 || card.TermMarks[0].Year != 2025 || card.TermMarks[0].Academic.Letter != "B+" ||
		card.TermMarks[0].Integral.TraditionalNumeric != 4 {
		t.Errorf("termMarks = %+v", card.TermMarks)
	}
}

func TestTranscript(t *testing.T) {
	var path string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_, _ = w.Write(fixture(t, "transcript.json"))
	})
	tr, err := c.Transcript(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if path != "/rest/api/studentTranscript/ru" {
		t.Errorf("path = %s", path)
	}
	if tr.GPA != 3.1 || tr.CreditsTotal != 60 || tr.CreditsEarned != 60 || tr.ECTSEarned != 60 || tr.ECTSTotal != 120 || tr.CurrentCourse != 2 {
		t.Errorf("transcript = %+v", tr)
	}
	if len(tr.Courses) != 2 || tr.Courses[0].Number != 1 {
		t.Fatalf("courses = %+v", tr.Courses)
	}
	var subjects int
	var sawUnmarked, sawMarked bool
	for _, co := range tr.Courses {
		for _, tm := range co.Terms {
			for _, s := range tm.Subjects {
				subjects++
				if s.Name == "" || s.Code == "" || s.Credits == 0 || s.ECTS == 0 {
					t.Errorf("subject incomplete: %+v", s)
				}
				if s.Percentage == nil {
					sawUnmarked = true
					if s.Numeric != nil {
						t.Errorf("unmarked subject has numeric: %+v", s)
					}
				} else {
					sawMarked = true
					if s.Numeric == nil || s.Letter != "B" || s.Traditional != "Хорошо" {
						t.Errorf("marked subject: %+v", s)
					}
				}
			}
		}
	}
	if subjects != 26 || !sawMarked || !sawUnmarked {
		t.Errorf("subjects=%d marked=%v unmarked=%v", subjects, sawMarked, sawUnmarked)
	}
}

func TestSchedule(t *testing.T) {
	var mu sync.Mutex
	var method, path, body string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		b := make([]byte, 512)
		n, _ := r.Body.Read(b)
		mu.Lock()
		method, path, body = r.Method, r.URL.Path, string(b[:n])
		mu.Unlock()
		if strings.Contains(r.URL.Path, "/calculate/") {
			_, _ = w.Write(fixture(t, "schedule_week14.json"))
			return
		}
		_, _ = w.Write(fixture(t, "schedule_initial.json"))
	})

	s, err := c.Schedule(context.Background(), 1001, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if method != "POST" || path != "/rest/schedule/userSchedule/student/initial/1001/ru" || strings.TrimSpace(body) != "{}" {
		t.Errorf("initial call: %s %s %q", method, path, body)
	}
	if s.StudyYear != 2026 || s.Term != 1 || s.Week != 13 || s.ActiveWeek != 13 || s.SemesterStart != "2026-09-01" || s.SemesterEnd != "2026-12-11" {
		t.Errorf("meta = %+v", s)
	}
	if len(s.Hours) != 13 || s.Hours[0].Start != "08:00" || s.Hours[0].Finish != "08:50" || s.Hours[0].Index != 1 || s.Hours[0].Number != 702 {
		t.Errorf("hours = %+v", s.Hours[:1])
	}
	if len(s.Lessons) != 3 {
		t.Fatalf("lessons = %+v", s.Lessons)
	}
	l0, l1, l2 := s.Lessons[0], s.Lessons[1], s.Lessons[2]
	if l0.Weekday != 1 || l0.HourNumber != 703 || l0.HourIndex != 2 || l0.Start != "09:00" || l0.Subject != "Test subject A" ||
		l0.Teacher != "Test Teacher One" || l0.Auditory != "101" || l0.Building != "Main building" || l0.Type != "Лекция" || l0.TypeShort != "Lec" || l0.Online {
		t.Errorf("l0 = %+v", l0)
	}
	if l1.Weekday != 3 || l1.SubNumber != 1 || !l1.Online || l1.WebinarLink != "https://example.com/meet" || l1.Type != "Лабораторная" {
		t.Errorf("l1 = %+v", l1)
	}
	if l2.Weekday != 3 || l2.SubNumber != 2 || l2.Subject != "Test subject C" {
		t.Errorf("l2 = %+v", l2)
	}

	s2, err := c.Schedule(context.Background(), 1001, 2026, 1, 14)
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if path != "/rest/schedule/userSchedule/student/calculate/1001/ru" || method != "POST" ||
		!strings.Contains(body, `"studyYear":2026`) || !strings.Contains(body, `"term":1`) || !strings.Contains(body, `"week":14`) {
		t.Errorf("calculate call: %s %s %q", method, path, body)
	}
	if s2.Week != 14 || len(s2.Lessons) != 1 || s2.Lessons[0].Weekday != 5 || s2.Lessons[0].HourIndex != 1 {
		t.Errorf("week14 = %+v", s2.Lessons)
	}
}

func TestScheduleToleratesEmptyAndUnknown(t *testing.T) {
	c := newTestClient(t, serveJSON([]byte(`{"timetable":{"days":{"x":{},"2":{"lessons":{"zz":{"lessons":[{}]},"710":{"lessons":[{"subjectName":"S","weird":[1]}]}}}}},"newField":1}`)))
	s, err := c.Schedule(context.Background(), 1, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Lessons) != 1 || s.Lessons[0].Subject != "S" || s.Lessons[0].Start != "" || s.Lessons[0].Teacher != "" {
		t.Errorf("lessons = %+v", s.Lessons)
	}
}

func TestExamSchedule(t *testing.T) {
	var path string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_, _ = w.Write(fixture(t, "exam_initial.json"))
	})
	es, err := c.ExamSchedule(context.Background(), 1001)
	if err != nil {
		t.Fatal(err)
	}
	if path != "/rest/schedule/userSchedule/student/exam/initial/1001/ru" {
		t.Errorf("path = %s", path)
	}
	if es.Year != 2026 || es.Term != 1 || len(es.Exams) != 2 || len(es.Terms) != 4 {
		t.Fatalf("es = %+v", es)
	}
	a, b := es.Exams[0], es.Exams[1]
	if a.Subject != "Test subject A" || a.Examiner != "Test Teacher Two" || a.Room != "101" || a.Building != "Main building" ||
		a.Type != "Экзамен" || a.DurationMin != 120 || a.StartsAt.Format("2006-01-02 15:04 -0700") != "2026-12-20 09:00 +0500" {
		t.Errorf("a = %+v", a)
	}
	if b.Examiner != "" || !b.Online || !b.Additional || b.StartsAt.Format("2006-01-02 15:04") != "2026-12-21 14:30" {
		t.Errorf("b = %+v", b)
	}
	// empty sample (no exams) must not fail
	c2 := newTestClient(t, serveJSON([]byte(`{"examSchedules":[],"selectedYear":2026}`)))
	if es, err := c2.ExamSchedule(context.Background(), 1); err != nil || len(es.Exams) != 0 {
		t.Errorf("empty: %v %+v", err, es)
	}
}

func TestExamScheduleFor(t *testing.T) {
	var path string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_, _ = w.Write([]byte(`{"examSchedules":[{"subjectName":"X","examDateTime":1797746400000}]}`))
	})
	c.Lang = "en"
	es, err := c.ExamScheduleFor(context.Background(), 1001, 2026, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if path != "/rest/schedule/userSchedule/student/exam/calculate/1001/2026/1/0/en" {
		t.Errorf("path = %s", path)
	}
	if es.Year != 2026 || len(es.Exams) != 1 || es.Exams[0].StartsAt.IsZero() {
		t.Errorf("es = %+v", es)
	}
}

func TestProgrammes(t *testing.T) {
	var method, body string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		b := make([]byte, 64)
		n, _ := r.Body.Read(b)
		method, body = r.Method, string(b[:n])
		_, _ = w.Write(fixture(t, "programmes.json"))
	})
	ps, err := c.Programmes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if method != "POST" || strings.TrimSpace(body) != "{}" {
		t.Errorf("call: %s %q", method, body)
	}
	want := []Programme{{11, "B044", "Менеджмент и управление"}, {12, "B057", "Информационные технологии"}, {13, "", "Без кода"}}
	if len(ps) != 3 || ps[0] != want[0] || ps[1] != want[1] || ps[2] != want[2] {
		t.Errorf("ps = %+v", ps)
	}
}
