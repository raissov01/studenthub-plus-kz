package live

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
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
	"github.com/raissov01/studenthub-plus-kz/backend/internal/notify"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/client"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/legacy"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

func TestMain(m *testing.M) {
	os.Setenv("SESSION_SECRET", strings.Repeat("p", 48))
	os.Setenv("RATE_WRITE_PER_MIN", "10000")
	os.Setenv("FEATURE_PLATONUS_LOGIN", "true")
	os.Setenv("FEATURE_PLATONUS_IMPORT", "true")
	os.Setenv("PLATONUS_SESSION_KEY", strings.Repeat("ab", 32))
	os.Setenv("CRON_SECRET", "cron-test-secret")
	Pause, UserPause, CertPoll, CertWait = 0, 0, 10*time.Millisecond, 300*time.Millisecond
	RunInBackground = func(fn func()) { fn() }
	os.Exit(testdb.Main(m, "platonuslive"))
}

func ctx() context.Context { return context.Background() }

/* ---------- mini-Platonus ---------- */

type mini struct {
	t                               *testing.T
	srv                             *httptest.Server
	expired                         atomic.Bool // every call answers 401
	tokenExpired                    atomic.Bool // like the real one after the token expires: personID still 200, the rest 401
	jspLogin                        atomic.Bool // JSP pages show the login form (REST still works)
	gradebook                       atomic.Value
	creates, submits, regionsCalls  atomic.Int32
	statusAfterSubmit               atomic.Int32
	createReply, submitReply        atomic.Value
	listFailOnce, draftLoadFail     atomic.Bool
	listEmpty                       atomic.Bool
	independentStatus               atomic.Int32
	dropCreateReply, createdVisible atomic.Bool
	createdService, createdAtSubmit atomic.Int32
	providerStudentID               atomic.Int64
	pdfDetailStatus                 atomic.Int32
	createDelay                     atomic.Int64 // ms
	onCreate                        atomic.Value // func(): called when a create request reaches the provider, before its delay
	lastSubmit                      atomic.Value // the last submitted application object (map)
	submitFail, personDown          atomic.Bool
	appGets                         atomic.Int32
	cardZeroIDs, appsNoCert         atomic.Bool  // KATU: the card answers 0; the list has no certificate application
	wrapperNoIDs                    atomic.Bool  // the application wrapper's student block has no ids
	professionID                    atomic.Int64 // overrides student.professionID in the wrapper (0 = fixture's)
	withDraft, draftAfterCreate     atomic.Bool  // the list shows the saved draft 900002 (service 73): always / after a create
	openStatus                      atomic.Int32 // >0: the list has an unfinished service-73 application 900009 in this status
	mu                              sync.Mutex
	paths                           []string
	gate                            atomic.Pointer[providerGate]
}

type providerGate struct {
	path    string
	started chan struct{}
	release chan struct{}
	held    atomic.Bool
}

func fixture(t *testing.T, rel string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", rel))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func newMini(t *testing.T) *mini {
	m := &mini{t: t}
	m.gradebook.Store(fixture(t, "legacy/testdata/current_progress_gradebook_student.html"))
	m.createReply.Store("")
	m.submitReply.Store(`{"message":{"message":"Заявка подана","messageType":4}}`)
	const p = "/rest/student_service_centre/ssc_application_card/"
	draft := func(status int) []byte {
		var top map[string]any
		_ = json.Unmarshal(fixture(t, "ssc/testdata/application_issued.json"), &top)
		app := top["application"].(map[string]any)
		app["applicationID"], app["currentStatus"] = 900777, status
		app["cryptApplicationID"] = "FAKEcryptNew=="
		app["selectedLanguagesIssuedDocument"] = []any{}
		b, _ := json.Marshal(top)
		return b
	}
	m.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		m.paths = append(m.paths, r.Method+" "+r.URL.Path)
		m.mu.Unlock()
		if g := m.gate.Load(); g != nil && r.URL.Path == g.path && g.held.CompareAndSwap(false, true) {
			close(g.started)
			select {
			case <-g.release:
			case <-r.Context().Done():
				return
			}
		}
		if m.expired.Load() {
			w.WriteHeader(401)
			return
		}
		if m.tokenExpired.Load() && r.URL.Path != "/rest/api/person/personID" && (strings.HasPrefix(r.URL.Path, "/rest/") || r.URL.Path == "/AutoCompleteServlet") {
			w.WriteHeader(401)
			return
		}
		jsp := func(b []byte) {
			if m.jspLogin.Load() {
				w.Write([]byte(`<html><body><form><input type="password" name="password"></form></body></html>`))
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(b)
		}
		switch {
		case (r.URL.Path == "/rest/api/person/personID" || r.URL.Path == "/rest/integralGpa/selfStudentCard/ru") && m.personDown.Load():
			w.WriteHeader(503)
		case r.URL.Path == "/rest/api/person/personID":
			w.Write(fixture(t, "client/testdata/person.json"))
		case r.URL.Path == "/rest/integralGpa/selfStudentCard/ru":
			if m.cardZeroIDs.Load() || m.providerStudentID.Load() != 0 {
				var c map[string]any
				_ = json.Unmarshal(fixture(t, "client/testdata/gpa_card.json"), &c)
				if m.cardZeroIDs.Load() {
					c["facultyID"], c["cafedraID"], c["professionID"], c["courseNumber"] = 0, 0, 0, 0
				}
				if id := m.providerStudentID.Load(); id != 0 {
					c["studentID"] = id
				}
				b, _ := json.Marshal(c)
				w.Write(b)
				return
			}
			w.Write(fixture(t, "client/testdata/gpa_card.json"))
		case r.URL.Path == "/rest/api/studentTranscript/kz" || r.URL.Path == "/rest/api/studentTranscript/en":
			// the same transcript with the names in that language (names and codes prefixed, the numeric code tail unchanged); en lacks one name
			l := strings.ToUpper(r.URL.Path[len(r.URL.Path)-2:])
			var top map[string]any
			_ = json.Unmarshal(fixture(t, "client/testdata/transcript.json"), &top)
			first := true
			for _, c := range top["studentTranscript"].(map[string]any)["courses"].([]any) {
				for _, tm := range c.(map[string]any)["terms"].([]any) {
					for _, sj := range tm.(map[string]any)["subjects"].([]any) {
						m := sj.(map[string]any)
						if l == "EN" && first {
							m["subjectName"], first = "", false
							if c, _ := m["subjectCode"].(string); c != "" {
								m["subjectCode"] = l + "X " + c
							}
							continue
						}
						m["subjectName"] = l + " " + m["subjectName"].(string)
						if c, _ := m["subjectCode"].(string); c != "" {
							m["subjectCode"] = l + "X " + c // Platonus localises the code too; the numeric tail stays
						}
					}
				}
			}
			b, _ := json.Marshal(top)
			w.Write(b)
		case r.URL.Path == "/rest/api/studentTranscript/ru":
			w.Write(fixture(t, "client/testdata/transcript.json"))
		case strings.HasPrefix(r.URL.Path, "/rest/schedule/userSchedule/student/exam/initial/"):
			w.Write(fixture(t, "client/testdata/exam_initial.json"))
		case strings.HasPrefix(r.URL.Path, "/rest/schedule/"):
			t.Errorf("the class timetable must not be fetched: %s", r.URL.Path)
			w.WriteHeader(500)
		case r.URL.Path == "/current_progress_gradebook_student" && r.URL.Query().Get("year") != "":
			m.mu.Lock()
			m.paths = append(m.paths, "GB "+r.URL.Query().Get("year")+":"+r.URL.Query().Get("term"))
			m.mu.Unlock()
			jsp(m.gradebook.Load().([]byte))
		case r.URL.Path == "/current_progress_gradebook_student":
			jsp(m.gradebook.Load().([]byte))
		case r.URL.Path == "/indcur":
			jsp(fixture(t, "legacy/testdata/indcur.html"))
		case r.URL.Path == "/calendarview":
			jsp(fixture(t, "legacy/testdata/calendarview.html"))
		case r.URL.Path == p+"ru/applications":
			if m.listEmpty.Load() {
				w.Write([]byte(`{"applications":[]}`))
				return
			}
			if m.listFailOnce.Swap(false) {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			var top map[string]any
			_ = json.Unmarshal(fixture(t, "ssc/testdata/applications.json"), &top)
			if !m.withDraft.Load() && !(m.draftAfterCreate.Load() && m.creates.Load() > 0) {
				var keep []any
				for _, a := range top["applications"].([]any) {
					if a.(map[string]any)["status_id"].(float64) != 1 {
						keep = append(keep, a)
					}
				}
				top["applications"] = keep
			}
			if st := m.openStatus.Load(); st > 0 {
				top["applications"] = append([]any{map[string]any{"id": 900009, "cryptID": "FAKEopen==", "service_id": 73, "service_name": "СПРАВКА",
					"created": "20-11-2026 09:00", "status_id": st, "status": "В работе", "selectedLanguagesIssuedDocument": []int{1}}}, top["applications"].([]any)...)
			}
			if m.appsNoCert.Load() {
				var keep []any
				for _, a := range top["applications"].([]any) {
					if a.(map[string]any)["service_id"].(float64) == 27 {
						keep = append(keep, a)
					}
				}
				top["applications"] = keep
			}
			st, appID, serviceID := int(m.statusAfterSubmit.Load()), 900777, int(m.createdService.Load())
			if last, ok := m.lastSubmit.Load().(map[string]any); ok {
				appID, serviceID = int(last["applicationID"].(float64)), int(last["serviceID"].(float64))
			}
			if serviceID == 0 {
				serviceID = 73
			}
			if m.submits.Load() > 0 || (m.createdVisible.Load() && m.creates.Load() > 0) {
				apps := top["applications"].([]any)
				if m.submits.Load() == 0 {
					st = 1
					if independent := m.independentStatus.Load(); independent > 0 {
						st = int(independent)
					}
				}
				created := time.Now().In(time.FixedZone("UTC+5", 5*60*60)).Format("02-01-2006 15:04")
				status := "Выполнена"
				if st == 1 {
					status = "Сохранена"
				}
				studentID := m.providerStudentID.Load()
				if studentID == 0 {
					studentID = 1001
				}
				row := map[string]any{"id": appID, "cryptID": "FAKEcryptNew==", "service_id": serviceID, "service_name": "СПРАВКА", "created": created,
					"student_id": studentID, "status_id": st, "status": status, "allowGetReadyDocOnline": true, "selectedLanguagesIssuedDocument": []int{2}}
				keep := []any{row}
				for _, a := range apps {
					if int(a.(map[string]any)["id"].(float64)) != appID {
						keep = append(keep, a)
					}
				}
				top["applications"] = keep
			}
			b, _ := json.Marshal(top)
			w.Write(b)
		case r.Method == "POST" && r.URL.Path == p+"application/ru/create":
			m.creates.Add(1)
			var form struct {
				ServiceID int32 `json:"serviceID"`
			}
			_ = json.NewDecoder(r.Body).Decode(&form)
			m.createdService.Store(form.ServiceID)
			if f, _ := m.onCreate.Load().(func()); f != nil {
				f()
			}
			if m.dropCreateReply.Load() {
				conn, _, err := w.(http.Hijacker).Hijack()
				if err != nil {
					t.Error(err)
					return
				}
				conn.Close()
				return
			}
			time.Sleep(time.Duration(m.createDelay.Load()) * time.Millisecond)
			if s := m.createReply.Load().(string); s != "" {
				w.Write([]byte(s))
				return
			}
			w.Write([]byte(`{"application_id":900777,"message":{"message":"ok","messageType":4}}`))
		case r.Method == "GET" && r.URL.Path == p+"application/ru":
			m.appGets.Add(1)
			id := r.URL.Query().Get("application_id")
			var b []byte
			switch id {
			case "900001":
				b = fixture(t, "ssc/testdata/application_issued.json")
			case "900777":
				if m.draftLoadFail.Swap(false) {
					w.WriteHeader(http.StatusBadGateway)
					return
				}
				st := 1
				if m.submits.Load() > 0 && m.createdAtSubmit.Load() == m.creates.Load() {
					st = int(m.statusAfterSubmit.Load())
				}
				b = draft(st)
				if service := m.createdService.Load(); service != 0 && service != 73 {
					var top map[string]any
					_ = json.Unmarshal(b, &top)
					top["application"].(map[string]any)["serviceID"] = service
					b, _ = json.Marshal(top)
				}
			case "900002": // the saved draft
				b = draft(1)
				b = bytes.Replace(b, []byte("900777"), []byte("900002"), -1)
			case "900003", "900004", "900005":
				b = bytes.Replace(fixture(t, "ssc/testdata/application_issued.json"), []byte("900001"), []byte(id), -1)
			case "900888": // someone else's issued certificate: served if asked, but not in the caller's list
				b = bytes.Replace(fixture(t, "ssc/testdata/application_issued.json"), []byte("900001"), []byte("900888"), -1)
			default:
				w.WriteHeader(404)
				return
			}
			if m.wrapperNoIDs.Load() || m.professionID.Load() != 0 || m.pdfDetailStatus.Load() != 0 {
				var top map[string]any
				_ = json.Unmarshal(b, &top)
				if status := m.pdfDetailStatus.Load(); status != 0 {
					top["application"].(map[string]any)["currentStatus"] = status
				}
				st := top["student"].(map[string]any)
				if m.wrapperNoIDs.Load() {
					st["facultyID"], st["cafedraID"], st["professionID"] = 0, 0, 0
				}
				if p := m.professionID.Load(); p != 0 {
					st["professionID"] = p
				}
				b, _ = json.Marshal(top)
			}
			w.Write(b)
		case r.Method == "POST" && r.URL.Path == p+"application/ru/submit":
			m.submits.Add(1)
			var obj map[string]any
			_ = json.NewDecoder(r.Body).Decode(&obj)
			m.lastSubmit.Store(obj)
			m.createdAtSubmit.Store(m.creates.Load())
			if m.submitFail.Load() {
				w.WriteHeader(502)
				return
			}
			if obj["agreement"] != true { // KATU Platonus since 2026-11-27
				w.Write([]byte(`{"message":{"messageHeader":"Подтвердите, что ознакомлены с текстом заявления и полностью согласны с ним","messageType":1}}`))
				return
			}
			w.Write([]byte(m.submitReply.Load().(string)))
		case strings.HasPrefix(r.URL.Path, p+"downloadReadyDoc/"):
			w.Header().Set("Content-Type", "application/pdf")
			w.Write([]byte("%PDF-1.4 test certificate"))
		case r.URL.Path == "/AutoCompleteServlet":
			m.regionsCalls.Add(1)
			w.Write([]byte(`[{"label":"710000000 г.Астана","value":"1889"},{"label":"750000000 г.Алматы","value":1890}]`))
		default:
			w.WriteHeader(403)
			w.Write([]byte("<html><center>404 nginx</center></html>"))
		}
	}))
	t.Cleanup(m.srv.Close)
	cl := m.srv.Client()
	cl.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	Open = func(_ context.Context, userID int64) (Session, error) {
		var st string
		err := db.Tx(ctx(), func(tx pgx.Tx) error {
			return tx.QueryRow(ctx(), `select status from platonus_links where user_id = $1`, userID).Scan(&st)
		})
		if err == pgx.ErrNoRows {
			return nil, auth.ErrPlatonusNotConnected
		}
		if err != nil {
			return nil, err
		}
		if st != "active" {
			return nil, auth.ErrSessionExpired
		}
		return fakeSession{base: m.srv.URL, cl: cl}, nil
	}
	openCertificateSession = Open
	openSyncSession = func(ctx context.Context, link syncLink) (Session, error) {
		return Open(ctx, link.userID)
	}
	return m
}

func (m *mini) count(prefix string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, p := range m.paths {
		if strings.HasPrefix(p, prefix) {
			n++
		}
	}
	return n
}

// fakeSession behaves like auth.PlatonusConn: a 401/403 runs the health check (the student card); only when that is
// refused too is the session expired, otherwise the original answer is handed back.
type fakeSession struct {
	base string
	cl   *http.Client
}

func (f fakeSession) Base() string { return f.base }
func (f fakeSession) Do(r *http.Request) (*http.Response, error) {
	resp, err := f.cl.Do(r)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 401 && resp.StatusCode != 403 {
		return resp, nil
	}
	hc, _ := http.NewRequestWithContext(r.Context(), "GET", f.base+auth.PlatonusHealthPath, nil)
	h, herr := f.cl.Do(hc)
	if herr != nil {
		return resp, nil
	}
	h.Body.Close()
	if h.StatusCode == 401 || h.StatusCode == 403 {
		resp.Body.Close()
		return nil, auth.ErrSessionExpired
	}
	return resp, nil
}

/* ---------- fixtures ---------- */

var seq atomic.Int64

type sent struct {
	user      int64
	text, key string
}

var (
	notesMu sync.Mutex
	notes   []sent
)

var (
	statusMu    sync.Mutex
	statusNotes []sent
)

func init() {
	NotifyStatus = func(_ context.Context, link syncLink, text, key string) error {
		statusMu.Lock()
		statusNotes = append(statusNotes, sent{link.userID, text, key})
		statusMu.Unlock()
		return nil
	}
	Notify = func(_ context.Context, link syncLink, text, key string) error {
		notesMu.Lock()
		notes = append(notes, sent{link.userID, text, key})
		notesMu.Unlock()
		return nil
	}
}

func notesFor(uid int64) []sent {
	notesMu.Lock()
	defer notesMu.Unlock()
	var out []sent
	for _, n := range notes {
		if n.user == uid {
			out = append(out, n)
		}
	}
	return out
}

func exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if err := db.Tx(ctx(), func(tx pgx.Tx) error { _, err := tx.Exec(ctx(), sql, args...); return err }); err != nil {
		t.Fatal(err)
	}
}

func scalar[T any](t *testing.T, sql string, args ...any) T {
	t.Helper()
	var v T
	if err := db.Tx(ctx(), func(tx pgx.Tx) error { return tx.QueryRow(ctx(), sql, args...).Scan(&v) }); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return v
}

// student: a consented KATU student; linked adds an active Platonus link.
func student(t *testing.T, linked bool, faculty string) int64 {
	t.Helper()
	testdb.Need(t)
	var fac any
	if faculty != "" {
		fac = faculty
	}
	id := scalar[int64](t, `insert into users (telegram_id, name, consent_at, role, university, faculty, lang) values ($1, 'Айжан', now(), 'student', 'Сейфуллин университеті', $2, 'kk') returning id`,
		770000+seq.Add(1), fac)
	if linked {
		exec(t, `insert into platonus_links (user_id, host, login_mask, session_ciphertext) values ($1, 'platonus.kazatu.kz', 'b.***li', 'v1:x:y')`, id)
	}
	return id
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

func call(t *testing.T, method, path string, uid int64, body any, hdr ...string) resp {
	t.Helper()
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	r := httptest.NewRequest(method, path, bytes.NewReader(b))
	r.Header.Set("Origin", "https://studenthub-plus-kz.vercel.app")
	r.Header.Set("Content-Type", "application/json")
	for i := 0; i+1 < len(hdr); i += 2 {
		if hdr[i+1] == "" {
			r.Header.Del(hdr[i])
		} else {
			r.Header.Set(hdr[i], hdr[i+1])
		}
	}
	if uid != 0 {
		tok, err := auth.Sign(auth.Claims{UserID: uid, Version: 1, Exp: time.Now().Add(time.Hour).Unix()})
		if err != nil {
			t.Fatal(err)
		}
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: tok})
	}
	mux := http.NewServeMux()
	Routes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return resp{w}
}

func kinds(t *testing.T, uid int64) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	err := db.Tx(ctx(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx(), `select kind from platonus_snapshots where user_id = $1`, uid)
		if err != nil {
			return err
		}
		ks, err := pgx.CollectRows(rows, pgx.RowTo[string])
		for _, k := range ks {
			out[k] = true
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

/* ---------- sync ---------- */

func TestInitialSyncStoresEverythingButTheTimetable(t *testing.T) {
	m := newMini(t)
	uid := student(t, true, "")
	res, err := Sync(ctx(), uid, ModeInitial)
	if err != nil {
		t.Fatalf("sync: %v %+v", err, res)
	}
	if res.Status != "ok" {
		t.Fatalf("status %+v", res)
	}
	got := kinds(t, uid)
	for _, k := range Kinds {
		if !got[k] {
			t.Errorf("missing snapshot %s", k)
		}
	}
	if m.count("POST /rest/schedule/userSchedule/student/initial") != 0 {
		t.Fatal("timetable fetched")
	}
	if len(notesFor(uid)) != 0 {
		t.Fatal("the first sync must not announce marks")
	}
	// profile: course from the transcript (the card says 0/2, the transcript's current course wins), institute
	// from the student's earlier certificate application (service 73)
	course := scalar[int16](t, `select course from users where id = $1`, uid)
	fac := scalar[string](t, `select faculty from users where id = $1`, uid)
	if fac != "business" || course < 1 {
		t.Fatalf("profile fill: course %d faculty %q", course, fac)
	}
	// the stored card never has the student's name
	if strings.Contains(scalar[string](t, `select data::text from platonus_snapshots where user_id = $1 and kind = 'card'`, uid), "Тестов") {
		t.Fatal("card kept the name")
	}
	st, _ := loadState(ctx(), uid)
	if st.DailyAt == nil || st.SemesterAt == nil || st.SemesterKey == nil || *st.SemesterKey != "2026-1" || st.Running {
		t.Fatalf("state %+v", st)
	}
}

func TestDailySyncAnnouncesOnlyEnteredMarksAndSkipsSemesterKinds(t *testing.T) {
	m := newMini(t)
	uid := student(t, true, "")
	if _, err := Sync(ctx(), uid, ModeInitial); err != nil {
		t.Fatal(err)
	}
	// the first sync after linking is the baseline: every mark already there is not «new»
	if n := notesFor(uid); len(n) != 0 {
		t.Fatalf("initial sync announced %+v", n)
	}
	// pretend the last sync had not seen one weekly mark and one computed rating yet
	var g Gradebook
	if _, err := loadOne(ctx(), uid, KindGradebook, &g); err != nil {
		t.Fatal(err)
	}
	subj, week, mark := "", "", ""
	for si := range g.Subjects {
		for gi := range g.Subjects[si].Groups {
			for w, v := range g.Subjects[si].Groups[gi].Weeks {
				if markOf(v).Kind == "number" && subj == "" {
					subj, week, mark = g.Subjects[si].Name, w, v
					g.Subjects[si].Groups[gi].Weeks[w] = ""
				}
			}
		}
		if g.Subjects[si].R1 != "" {
			g.Subjects[si].R1 = "" // derived: must not be announced
		}
	}
	if subj == "" {
		t.Fatal("fixture has no weekly number mark")
	}
	if err := saveSnapshot(ctx(), uid, KindGradebook, g, ""); err != nil {
		t.Fatal(err)
	}
	iupBefore := m.count("GET /indcur")
	res, err := Sync(ctx(), uid, ModeDaily)
	if err != nil {
		t.Fatalf("daily: %v", err)
	}
	if res.NewMarks != 1 {
		t.Fatalf("new marks %d (week %s)", res.NewMarks, week)
	}
	n := notesFor(uid)
	if len(n) != 1 || !strings.HasPrefix(n[0].text, "Жаңа баға: <b>") || !strings.Contains(n[0].text, html.EscapeString(strings.TrimSpace(subj)+" — "+mark)) {
		t.Fatalf("notification %+v", n)
	}
	if m.count("GET /indcur") != iupBefore {
		t.Fatal("IUP fetched again in the same semester")
	}
	// the same gradebook again: nothing new
	if res, _ := Sync(ctx(), uid, ModeDaily); res.NewMarks != 0 || len(notesFor(uid)) != 1 {
		t.Fatal("repeated announcement")
	}
	// a semester older than SemesterMaxAge is fetched again
	exec(t, `update platonus_snapshots set fetched_at = now() - interval '200 days' where user_id = $1 and kind = 'iup'`, uid)
	if _, err := Sync(ctx(), uid, ModeDaily); err != nil {
		t.Fatal(err)
	}
	if m.count("GET /indcur") != iupBefore+1 {
		t.Fatal("old IUP not refreshed")
	}
}

func TestExpiredSessionStopsAndMarksTheLink(t *testing.T) {
	m := newMini(t)
	uid := student(t, true, "")
	m.expired.Store(true)
	res, err := Sync(ctx(), uid, ModeDaily)
	if err != ErrExpired || res.Status != "expired" {
		t.Fatalf("got %v %+v", err, res)
	}
	if scalar[string](t, `select status from platonus_links where user_id = $1`, uid) != "expired" {
		t.Fatal("link not expired")
	}
	if calls := m.count("GET /"); calls > 3 {
		t.Fatalf("kept calling Platonus after the rejection: %d calls", calls)
	}
	w := call(t, "POST", "/api/me/platonus/sync", uid, nil)
	if w.Code != 409 || w.code() != "platonus_expired" {
		t.Fatalf("sync on expired: %d %s", w.Code, w.Body)
	}
	// cached data is still served, marked expired
	d := call(t, "GET", "/api/me/platonus/data", uid, nil)
	if d.Code != 200 || d.json(t)["status"] != "expired" {
		t.Fatalf("data: %d %s", d.Code, d.Body)
	}
}

func TestJSPLoginPageIsNotAnExpiredLinkWhileRESTWorks(t *testing.T) {
	m := newMini(t)
	uid := student(t, true, "")
	m.jspLogin.Store(true)
	res, err := Sync(ctx(), uid, ModeInitial)
	if err != nil || res.Status != "partial" {
		t.Fatalf("got %v %+v", err, res)
	}
	if scalar[string](t, `select status from platonus_links where user_id = $1`, uid) != "active" {
		t.Fatal("link expired by a JSP login page")
	}
	if !strings.Contains(strings.Join(res.Errors, ","), "gradebook_login") {
		t.Fatalf("errors %v", res.Errors)
	}
}

func TestProfileFillNeverOverwritesTheStudentsEdit(t *testing.T) {
	newMini(t)
	uid := student(t, true, "")
	if _, err := Sync(ctx(), uid, ModeInitial); err != nil {
		t.Fatal(err)
	}
	exec(t, `update users set course = 4, faculty = 'agro' where id = $1`, uid) // the student's own edit
	if _, err := Sync(ctx(), uid, ModeManual); err != nil {
		t.Fatal(err)
	}
	if c, f := scalar[int16](t, `select course from users where id = $1`, uid), scalar[string](t, `select faculty from users where id = $1`, uid); c != 4 || f != "agro" {
		t.Fatalf("overwritten: %d %s", c, f)
	}
	// a field set by hand before any sync is not taken over either
	uid2 := student(t, true, "vet")
	if _, err := Sync(ctx(), uid2, ModeInitial); err != nil {
		t.Fatal(err)
	}
	if scalar[string](t, `select faculty from users where id = $1`, uid2) != "vet" {
		t.Fatal("manual institute replaced")
	}
}

func TestCronSyncsDueStudentsOnly(t *testing.T) {
	newMini(t)
	a, b, c := student(t, true, ""), student(t, true, ""), student(t, true, "")
	exec(t, `update platonus_links set status = 'expired' where user_id = $1`, c)
	if _, err := Sync(ctx(), b, ModeInitial); err != nil { // b ran today
		t.Fatal(err)
	}
	if w := call(t, "GET", "/api/cron/platonus", 0, nil); w.Code != 401 {
		t.Fatalf("cron without secret: %d", w.Code)
	}
	exec(t, `update platonus_sync set daily_at = now() where user_id <> $1`, b) // other tests' students are not due
	exec(t, `delete from platonus_sync where user_id = $1`, a)
	w := call(t, "GET", "/api/cron/platonus", 0, nil, "Authorization", "Bearer cron-test-secret")
	if w.Code != 200 {
		t.Fatalf("cron: %d %s", w.Code, w.Body)
	}
	body := w.json(t)
	if body["synced"].(float64) != 1 || body["due"].(float64) != 1 {
		t.Fatalf("cron result %v", body)
	}
	if !kinds(t, a)[KindTranscript] || len(kinds(t, c)) != 0 {
		t.Fatal("wrong students synced")
	}
}

/* ---------- endpoints ---------- */

func TestEndpointsNeedSignInSameOriginAndTheSwitch(t *testing.T) {
	newMini(t)
	uid := student(t, true, "")
	for _, rt := range []string{"GET /api/me/platonus/data", "POST /api/me/platonus/sync", "GET /api/me/platonus/certificates",
		"POST /api/me/platonus/certificates", "GET /api/me/platonus/certificates/1/pdf", "GET /api/me/platonus/regions?q=Ast"} {
		method, path, _ := strings.Cut(rt, " ")
		if w := call(t, method, path, 0, map[string]any{}); w.Code != 401 {
			t.Errorf("%s anonymous: %d", rt, w.Code)
		}
	}
	for _, rt := range []string{"POST /api/me/platonus/sync", "POST /api/me/platonus/certificates"} {
		method, path, _ := strings.Cut(rt, " ")
		if w := call(t, method, path, uid, map[string]any{"confirm": true, "agree": true}, "Origin", "https://evil.example"); w.Code != 403 || w.code() != "bad_origin" {
			t.Errorf("%s cross-site: %d %s", rt, w.Code, w.Body)
		}
	}
	t.Setenv("FEATURE_PLATONUS_IMPORT", "false")
	if w := call(t, "GET", "/api/me/platonus/data", uid, nil); w.Code != 404 {
		t.Fatalf("switch off: %d", w.Code)
	}
	t.Setenv("FEATURE_PLATONUS_IMPORT", "true")
	t.Setenv("PLATONUS_SESSION_KEY", "")
	if w := call(t, "GET", "/api/me/platonus/data", uid, nil); w.Code != 503 {
		t.Fatalf("no key: %d", w.Code)
	}
}

func TestDataAndManualSync(t *testing.T) {
	newMini(t)
	uid := student(t, true, "")
	none := student(t, false, "")
	if w := call(t, "GET", "/api/me/platonus/data", none, nil); w.Code != 200 || w.json(t)["status"] != "none" {
		t.Fatalf("not connected: %d %s", w.Code, w.Body)
	}
	if w := call(t, "POST", "/api/me/platonus/sync", none, nil); w.Code != 409 || w.code() != "platonus_not_connected" {
		t.Fatalf("sync not connected: %d %s", w.Code, w.Body)
	}
	if w := call(t, "POST", "/api/me/platonus/sync", uid, nil); w.Code != 202 {
		t.Fatalf("sync: %d %s", w.Code, w.Body)
	}
	if w := call(t, "POST", "/api/me/platonus/sync", uid, nil); w.Code != 429 {
		t.Fatalf("second sync within 10 min: %d", w.Code)
	}
	w := call(t, "GET", "/api/me/platonus/data", uid, nil)
	data := w.json(t)["data"].(map[string]any)
	tr, ok := data["transcript"].(map[string]any)
	if w.Code != 200 || !ok || tr["fetchedAt"] == nil || tr["data"].(map[string]any)["courses"] == nil {
		t.Fatalf("data: %d %s", w.Code, w.Body)
	}
	if _, ok := data["schedule"]; ok {
		t.Fatal("timetable in data")
	}
}

/* ---------- certificates ---------- */

func certBodyOK() map[string]any {
	return map[string]any{"languages": []string{"kz"}, "regionCatoID": 1889, "regionName": "710000000 г.Астана", "orgName": "ТОО Тест", "confirm": true, "agree": true}
}

func TestCertificateFlow(t *testing.T) {
	m := newMini(t)
	m.statusAfterSubmit.Store(5)
	uid := student(t, true, "business")
	if _, err := Sync(ctx(), uid, ModeInitial); err != nil {
		t.Fatal(err)
	}
	// no confirm: nothing reaches Platonus
	b := certBodyOK()
	delete(b, "confirm")
	if w := call(t, "POST", "/api/me/platonus/certificates", uid, b); w.Code != 400 || w.code() != "confirm_required" {
		t.Fatalf("no confirm: %d %s", w.Code, w.Body)
	}
	b["confirm"] = false
	if w := call(t, "POST", "/api/me/platonus/certificates", uid, b); w.Code != 400 {
		t.Fatalf("confirm false: %d", w.Code)
	}
	// no «ознакомлен с текстом заявления» tick: nothing reaches Platonus either
	b = certBodyOK()
	delete(b, "agree")
	if w := call(t, "POST", "/api/me/platonus/certificates", uid, b); w.Code != 400 || w.code() != "agreement_required" {
		t.Fatalf("no agree: %d %s", w.Code, w.Body)
	}
	if m.submits.Load() != 0 {
		t.Fatal("submitted without agreement")
	}
	for _, bad := range []map[string]any{
		{"languages": []string{"de"}, "regionCatoID": 1889, "orgName": "x", "confirm": true, "agree": true},
		{"languages": []string{"kz"}, "regionCatoID": 0, "orgName": "x", "confirm": true, "agree": true},
		{"languages": []string{"kz"}, "regionCatoID": 1889, "orgName": " ", "confirm": true, "agree": true},
		{"languages": []string{"kz"}, "regionCatoID": 1889, "orgName": "x", "orgType": 1, "confirm": true, "agree": true},
	} {
		if w := call(t, "POST", "/api/me/platonus/certificates", uid, bad); w.Code != 400 {
			t.Errorf("bad %v: %d", bad, w.Code)
		}
	}
	if m.creates.Load() != 0 {
		t.Fatal("Platonus called for an unconfirmed or invalid request")
	}
	w := call(t, "POST", "/api/me/platonus/certificates", uid, certBodyOK())
	if w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	if m.creates.Load() != 1 || m.submits.Load() != 1 {
		t.Fatalf("creates %d submits %d", m.creates.Load(), m.submits.Load())
	}
	if st := w.json(t)["state"]; st != "ready" {
		t.Fatalf("state %v", st)
	}
	// audited, without the organisation name
	meta := scalar[string](t, `select meta::text from audit_log where actor_id = $1 and action = 'platonus_certificate'`, uid)
	if strings.Contains(meta, "ТОО") || !strings.Contains(meta, `"service": 73`) {
		t.Fatalf("audit meta %s", meta)
	}
	// daily cap: 3 in 24 hours, the 4th never reaches Platonus
	for i := 0; i < 2; i++ {
		if w := call(t, "POST", "/api/me/platonus/certificates", uid, certBodyOK()); w.Code != 201 {
			t.Fatalf("create %d: %d", i+2, w.Code)
		}
	}
	if w := call(t, "POST", "/api/me/platonus/certificates", uid, certBodyOK()); w.Code != 429 || w.code() != "cert_daily_limit" {
		t.Fatalf("4th: %d %s", w.Code, w.Body)
	}
	if m.creates.Load() != 3 {
		t.Fatalf("creates %d", m.creates.Load())
	}
	// list
	l := call(t, "GET", "/api/me/platonus/certificates", uid, nil)
	if l.Code != 200 || l.json(t)["usedToday"].(float64) != 3 {
		t.Fatalf("list: %d %s", l.Code, l.Body)
	}
	// PDF of an issued one, streamed
	p := call(t, "GET", "/api/me/platonus/certificates/900001/pdf?lang=en", uid, nil)
	if p.Code != 200 || p.Header().Get("Content-Type") != "application/pdf" || !bytes.HasPrefix(p.Body.Bytes(), []byte("%PDF")) {
		t.Fatalf("pdf: %d %s", p.Code, p.Header())
	}
	if w := call(t, "GET", "/api/me/platonus/certificates/900001/pdf?lang=kz", uid, nil); w.Code != 400 {
		t.Fatalf("pdf in a language not ordered: %d", w.Code)
	}
	if w := call(t, "GET", "/api/me/platonus/certificates/12345/pdf", uid, nil); w.Code != 404 {
		t.Fatalf("pdf unknown: %d", w.Code)
	}
}

func TestCertificateNeedsInstituteAndCard(t *testing.T) {
	m := newMini(t)
	uid := student(t, true, "")
	if w := call(t, "POST", "/api/me/platonus/certificates", uid, certBodyOK()); w.Code != 409 || w.code() != "institute_required" {
		t.Fatalf("no institute: %d %s", w.Code, w.Body)
	}
	if m.creates.Load() != 0 {
		t.Fatal("created without an institute")
	}
	// no card snapshot and a card with 0 ids: the ids come from the created application's student block
	m.cardZeroIDs.Store(true)
	m.statusAfterSubmit.Store(5)
	exec(t, `update users set faculty = 'vet' where id = $1`, uid)
	if w := call(t, "POST", "/api/me/platonus/certificates", uid, certBodyOK()); w.Code != 201 {
		t.Fatalf("create without card ids: %d %s", w.Code, w.Body)
	}
	if m.creates.Load() != 1 || m.submits.Load() != 1 {
		t.Fatalf("creates %d submits %d", m.creates.Load(), m.submits.Load())
	}
}

func TestCertificateWithoutIDsInTheWrapperIsNotSubmitted(t *testing.T) {
	m := newMini(t)
	m.cardZeroIDs.Store(true)
	uid := readyStudent(t, m, "business")
	m.wrapperNoIDs.Store(true)
	w := call(t, "POST", "/api/me/platonus/certificates", uid, certBodyOK())
	if w.Code != 409 || w.code() != "platonus_student_ids_missing" || m.creates.Load() != 1 || m.submits.Load() != 0 {
		t.Fatalf("%d %s creates %d submits %d", w.Code, w.Body, m.creates.Load(), m.submits.Load())
	}
}

func TestSyncTakesIDsGroupAndProgrammeFromTheApplication(t *testing.T) {
	m := newMini(t)
	m.cardZeroIDs.Store(true)
	m.professionID.Store(465) // B057 Ақпараттық технологиялар (business)
	uid := readyStudent(t, m, "")
	var c Card
	if _, err := loadOne(ctx(), uid, KindCard, &c); err != nil {
		t.Fatal(err)
	}
	if c.FacultyID != 3 || c.CafedraID != 12 || c.ProfessionID != 465 || c.GroupName != "00-000-00-00" || c.SpecializationID != 13 ||
		c.Programme == nil || c.Programme.Code != "B057" || c.Institute != "business" || c.InstituteSource != "certificate" {
		t.Fatalf("card %+v %+v", c, c.Programme)
	}
	if g, sp := scalar[string](t, `select study_group from users where id = $1`, uid), scalar[string](t, `select speciality from users where id = $1`, uid); g != "00-000-00-00" || sp != "B057" {
		t.Fatalf("profile group %q speciality %q", g, sp)
	}
	// the data endpoint shows them in the card section
	d := call(t, "GET", "/api/me/platonus/data", uid, nil).json(t)
	card := d["data"].(map[string]any)["card"].(map[string]any)["data"].(map[string]any)
	if card["groupName"] != "00-000-00-00" || card["programme"].(map[string]any)["code"] != "B057" {
		t.Fatalf("data card %v", card)
	}
	// the student's facultyID 3 + certificate service 73 taught the map: another student with facultyID 3, no
	// certificate and an unknown programme gets the institute from it
	m.appsNoCert.Store(true)
	m.professionID.Store(11)
	other := readyStudent(t, m, "")
	if _, err := loadOne(ctx(), other, KindCard, &c); err != nil {
		t.Fatal(err)
	}
	if c.Institute != "business" || c.InstituteSource != "faculty" || c.Programme != nil {
		t.Fatalf("learned: %+v", c)
	}
	if f := scalar[string](t, `select faculty from users where id = $1`, other); f != "business" {
		t.Fatalf("institute from the learned map: %q", f)
	}
	// once a day: one wrapper read per sync
	before := m.appGets.Load()
	if _, err := Sync(ctx(), other, ModeDaily); err != nil {
		t.Fatal(err)
	}
	if m.appGets.Load() != before+1 {
		t.Fatalf("wrapper reads %d", m.appGets.Load()-before)
	}
}

func TestProgrammesMatchKATUData(t *testing.T) {
	b, err := os.ReadFile("../../../../frontend/src/lib/data/katu-structure.json")
	if err != nil {
		t.Skip("frontend data not present:", err)
	}
	var v struct {
		Programmes []struct {
			ID        int    `json:"platonusID"`
			Code      string `json:"code"`
			Institute string `json:"institute"`
			Level     string `json:"level"`
		} `json:"programmes"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Programmes) != len(Programmes) {
		t.Fatalf("%d programmes in the JSON, %d here: regenerate katu_programmes.go", len(v.Programmes), len(Programmes))
	}
	for _, p := range v.Programmes {
		if g := Programmes[p.ID]; g.Code != p.Code || g.Institute != p.Institute || g.Level != p.Level {
			t.Errorf("%d: %+v vs %+v", p.ID, g, p)
		}
	}
}

func TestCertificatePlatonusRejectionIsNotRetried(t *testing.T) {
	m := newMini(t)
	m.createReply.Store(`{"application_id":0,"message":{"message":"У вас уже есть заявка","messageType":1}}`)
	uid := student(t, true, "business")
	if _, err := Sync(ctx(), uid, ModeInitial); err != nil {
		t.Fatal(err)
	}
	w := call(t, "POST", "/api/me/platonus/certificates", uid, certBodyOK())
	if w.Code != 422 || w.code() != "platonus_rejected" || m.creates.Load() != 1 || m.submits.Load() != 0 {
		t.Fatalf("rejected: %d %s creates %d", w.Code, w.Body, m.creates.Load())
	}
}

func TestRegions(t *testing.T) {
	m := newMini(t)
	uid := student(t, true, "")
	if w := call(t, "GET", "/api/me/platonus/regions?q=A", uid, nil); w.Code != 400 || m.regionsCalls.Load() != 0 {
		t.Fatalf("short query: %d", w.Code)
	}
	w := call(t, "GET", "/api/me/platonus/regions?q=%D0%90%D1%81%D1%82", uid, nil)
	items, _ := w.json(t)["items"].([]any)
	if w.Code != 200 || len(items) != 2 {
		t.Fatalf("regions: %d %s", w.Code, w.Body)
	}
}

/* ---------- AI draft ---------- */

func TestDraftFromToolNeverSubmits(t *testing.T) {
	m := newMini(t)
	uid := student(t, true, "business")
	u := &auth.User{ID: uid, Faculty: ptr("business")}
	d, err := DraftFromTool(u, json.RawMessage(`{"languages":["kz","ru","kz","de"],"orgName":"  Halyk  Bank ","region":"Астана"}`))
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(d.Languages) != "[2 1]" || d.OrgName != "Halyk Bank" || d.RegionQuery != "Астана" || d.OrgType != OrgTypeOther || d.Institute != "business" {
		t.Fatalf("draft %+v", d)
	}
	if m.creates.Load() != 0 || m.count("") != 0 {
		t.Fatal("the draft talked to Platonus")
	}
	active, linked := ToolState(ctx(), u)
	if !active || !linked {
		t.Fatal("tool state")
	}
	exec(t, `update platonus_links set status = 'expired' where user_id = $1`, uid)
	if active, linked := ToolState(ctx(), u); active || !linked {
		t.Fatal("expired tool state")
	}
}

func ptr[T any](v T) *T { return &v }

/* ---------- pure ---------- */

// A daily sync that finds no stored gradebook (the first one ever, or after a relink: the snapshots cascade with the
// link) only records the baseline: a gradebook full of marks must not arrive as a flood of «Жаңа баға».
func TestFirstDailySyncWithoutSnapshotIsBaseline(t *testing.T) {
	newMini(t)
	uid := student(t, true, "")
	res, err := Sync(ctx(), uid, ModeDaily)
	if err != nil {
		t.Fatal(err)
	}
	if res.NewMarks != 0 || len(notesFor(uid)) != 0 {
		t.Fatalf("baseline announced %d marks: %+v", res.NewMarks, notesFor(uid))
	}
	if scalar[int](t, `select count(*) from platonus_snapshots where user_id = $1 and kind = 'gradebook'`, uid) != 1 {
		t.Fatal("baseline gradebook not stored")
	}
}

func TestGradesTextGroupsAndPlurals(t *testing.T) {
	ch := func(n int) []legacy.Change {
		var out []legacy.Change
		for i := 0; i < n; i++ {
			out = append(out, legacy.Change{Subject: fmt.Sprintf("Пән%d", i), New: "90"})
		}
		return out
	}
	if got := gradesText("kk", ch(2)); got != "Жаңа бағалар: <b>Пән0 — 90, Пән1 — 90</b>" {
		t.Fatal(got)
	}
	if got := gradesText("ru", ch(1)); got != "Новая оценка: <b>Пән0 — 90</b>" {
		t.Fatal(got)
	}
	if got := gradesText("ru", ch(6)); !strings.HasPrefix(got, "Новые оценки: <b>") || !strings.HasSuffix(got, "ещё 2</b>") {
		t.Fatal(got)
	}
	// a boundary control is named, a week number is not; subject names are escaped for Telegram HTML
	got := gradesText("en", []legacy.Change{{Subject: "R&D <1>", Column: "РК1", New: "85"}, {Subject: "Math", Column: "7", New: "90"}})
	if got != "New marks: <b>R&amp;D &lt;1&gt; (РК1) — 85, Math — 90</b>" {
		t.Fatal(got)
	}
	// the browser push: the bold part is the title
	title, _ := notify.PushText(notify.CatGrades, "kk", gradesText("kk", ch(1)))
	if title != "Жаңа баға: Пән0 — 90" {
		t.Fatal(title)
	}
}

func TestSemesterKey(t *testing.T) {
	d := func(s string) time.Time { v, _ := time.Parse("2006-01-02", s); return v.Add(12 * time.Hour) }
	for in, want := range map[string]string{"2026-11-23": "2026-1", "2027-01-10": "2026-1", "2027-03-01": "2026-2", "2026-08-31": "2025-2"} {
		if got := semesterKey(nil, nil, d(in)); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}

func TestInstituteServicesMatchKATUData(t *testing.T) {
	b, err := os.ReadFile("../../../../frontend/src/lib/data/katu-structure.json")
	if err != nil {
		t.Skip("frontend data not present:", err)
	}
	var v struct {
		Institutes map[string]struct {
			SSC int `json:"sscServiceID"`
		} `json:"institutes"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Institutes) != len(InstituteService) {
		t.Fatalf("%d institutes in the JSON, %d here", len(v.Institutes), len(InstituteService))
	}
	for k, x := range v.Institutes {
		if InstituteService[k] != x.SSC {
			t.Errorf("%s: %d vs %d", k, InstituteService[k], x.SSC)
		}
	}
}

func TestOwnRowsReadableAsAppUserOnly(t *testing.T) {
	newMini(t)
	a, b := student(t, true, ""), student(t, true, "")
	for _, id := range []int64{a, b} {
		if _, err := Sync(ctx(), id, ModeInitial); err != nil {
			t.Fatal(err)
		}
	}
	for _, tbl := range []string{"platonus_snapshots", "platonus_sync", "platonus_profile_fill"} {
		var own, all int
		err := db.WithUser(ctx(), a, func(tx pgx.Tx) error {
			if err := tx.QueryRow(ctx(), "select count(*) from "+tbl+" where user_id = app_user_id()").Scan(&own); err != nil {
				return err
			}
			return tx.QueryRow(ctx(), "select count(*) from "+tbl).Scan(&all)
		})
		if err != nil || own == 0 || own != all {
			t.Fatalf("%s: own %d all %d %v", tbl, own, all, err)
		}
		err = db.WithUser(ctx(), a, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx(), "delete from "+tbl+" where user_id = app_user_id()")
			return err
		})
		if err == nil {
			t.Fatalf("%s: app_user may write", tbl)
		}
	}
	// disconnecting Platonus removes the cached data with the session
	exec(t, `delete from platonus_links where user_id = $1`, a)
	if len(kinds(t, a)) != 0 || len(kinds(t, b)) == 0 {
		t.Fatal("cascade from platonus_links")
	}
}

/* ---------- review fixes ---------- */

func readyStudent(t *testing.T, m *mini, faculty string) int64 {
	t.Helper()
	uid := student(t, true, faculty)
	if _, err := Sync(ctx(), uid, ModeInitial); err != nil {
		t.Fatal(err)
	}
	return uid
}

func TestConcurrentCertificatePostsCreateOnce(t *testing.T) {
	m := newMini(t)
	m.statusAfterSubmit.Store(5)
	uid := readyStudent(t, m, "business")
	m.createDelay.Store(300)
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codes[i] = call(t, "POST", "/api/me/platonus/certificates", uid, certBodyOK(), IdempotencyHeader, "concurrent-retry").Code
		}(i)
	}
	wg.Wait()
	if m.creates.Load() != 1 {
		t.Fatalf("creates %d, codes %v", m.creates.Load(), codes)
	}
	if !((codes[0] == 201 && codes[1] == 409) || (codes[0] == 409 && codes[1] == 201)) {
		t.Fatalf("codes %v", codes)
	}
	if n := scalar[int](t, `select count(*) from platonus_cert_requests where user_id = $1`, uid); n != 1 {
		t.Fatalf("reservations %d", n)
	}
}

func TestIdempotencyKeyReplays(t *testing.T) {
	m := newMini(t)
	m.statusAfterSubmit.Store(5)
	uid := readyStudent(t, m, "business")
	a := call(t, "POST", "/api/me/platonus/certificates", uid, certBodyOK(), "Idempotency-Key", "tab-1-abcdef")
	b := call(t, "POST", "/api/me/platonus/certificates", uid, certBodyOK(), "Idempotency-Key", "tab-1-abcdef")
	if a.Code != 201 || b.Code != 201 || b.Header().Get("Idempotent-Replay") != "true" || fmt.Sprint(a.json(t)) != fmt.Sprint(b.json(t)) {
		t.Fatalf("replay: %d %d %s / %s", a.Code, b.Code, a.Body, b.Body)
	}
	if m.creates.Load() != 1 {
		t.Fatalf("creates %d", m.creates.Load())
	}
	if w := call(t, "POST", "/api/me/platonus/certificates", uid, certBodyOK(), "Idempotency-Key", "bad key!"); w.Code != 400 {
		t.Fatalf("bad key: %d", w.Code)
	}
	// a reservation still waiting for Platonus blocks another request
	exec(t, `insert into platonus_cert_requests (user_id, service_id, languages) values ($1, 73, '{2}')`, uid)
	if w := call(t, "POST", "/api/me/platonus/certificates", uid, certBodyOK()); w.Code != 409 || w.code() != "cert_in_progress" {
		t.Fatalf("pending reservation: %d %s", w.Code, w.Body)
	}
}

func TestSubmitFailureAfterCreateIsUnknownNot502(t *testing.T) {
	m := newMini(t)
	uid := readyStudent(t, m, "business")
	m.submitFail.Store(true)
	w := call(t, "POST", "/api/me/platonus/certificates", uid, certBodyOK())
	if w.Code != 202 || w.json(t)["state"] != "unknown" || w.json(t)["applicationId"].(float64) != 900777 {
		t.Fatalf("unknown: %d %s", w.Code, w.Body)
	}
	if m.creates.Load() != 1 || m.submits.Load() != 1 {
		t.Fatal("retried")
	}
	if st := scalar[string](t, `select state from platonus_cert_requests where user_id = $1`, uid); st != "submitting" {
		t.Fatal(st)
	}
}

func TestCreateSurvivesClientDisconnect(t *testing.T) {
	m := newMini(t)
	m.statusAfterSubmit.Store(5)
	uid := readyStudent(t, m, "business")
	// The client leaves while the provider is busy creating the draft. The disconnect is tied to that event, not to
	// a clock: a fixed delay raced the handler's own auth/session steps on a slow runner (the request was cancelled
	// before the create started, so nothing was created and the test saw 0 creates).
	m.createDelay.Store(150)
	b, _ := json.Marshal(certBodyOK())
	rctx, cancel := context.WithCancel(ctx())
	defer cancel()
	var once sync.Once
	m.onCreate.Store(func() { once.Do(cancel) })
	r := httptest.NewRequest("POST", "/api/me/platonus/certificates", bytes.NewReader(b)).WithContext(rctx)
	r.Header.Set("Origin", "https://studenthub-plus-kz.vercel.app")
	tok, _ := auth.Sign(auth.Claims{UserID: uid, Version: 1, Exp: time.Now().Add(time.Hour).Unix()})
	r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: tok})
	mux := http.NewServeMux()
	Routes(mux)
	mux.ServeHTTP(httptest.NewRecorder(), r)
	if rctx.Err() == nil {
		t.Fatal("the create never reached the provider, so the disconnect was not exercised")
	}
	if m.creates.Load() != 1 || m.submits.Load() != 1 {
		t.Fatalf("half-made draft: creates %d submits %d", m.creates.Load(), m.submits.Load())
	}
}

func TestPDFOnlyForTheCallersOwnApplication(t *testing.T) {
	m := newMini(t)
	uid := readyStudent(t, m, "business")
	before := m.appGets.Load()
	if w := call(t, "GET", "/api/me/platonus/certificates/900888/pdf?lang=en", uid, nil); w.Code != 404 {
		t.Fatalf("foreign id: %d %s", w.Code, w.Body)
	}
	if m.appGets.Load() != before {
		t.Fatal("a foreign application was fetched")
	}
	// a non-certificate service of the student's own list is refused too (900004 is service 27)
	if w := call(t, "GET", "/api/me/platonus/certificates/900004/pdf", uid, nil); w.Code != 404 {
		t.Fatalf("other service: %d", w.Code)
	}
}

func TestCertificateListIsRateLimited(t *testing.T) {
	m := newMini(t)
	uid := readyStudent(t, m, "business")
	lists := func() int { return m.count("GET /rest/student_service_centre/ssc_application_card/ru/applications") }
	n0 := lists()
	a := call(t, "GET", "/api/me/platonus/certificates", uid, nil)
	b := call(t, "GET", "/api/me/platonus/certificates", uid, nil)
	if a.json(t)["cached"] != false || b.json(t)["cached"] != true || lists() != n0+1 {
		t.Fatalf("live list calls %d, cached %v %v", lists()-n0, a.json(t)["cached"], b.json(t)["cached"])
	}
}

func TestServiceComesFromPlatonusNotTheProfile(t *testing.T) {
	m := newMini(t)
	m.statusAfterSubmit.Store(5)
	uid := readyStudent(t, m, "")
	exec(t, `update users set faculty = 'vet' where id = $1`, uid) // the profile says vet, Platonus shows business (73)
	w := call(t, "POST", "/api/me/platonus/certificates", uid, certBodyOK())
	in, _ := w.json(t)["institute"].(map[string]any)
	if w.Code != 201 || in["institute"] != "business" || in["instituteSource"] != "platonus" || in["profileInstitute"] != "vet" {
		t.Fatalf("institute: %d %s", w.Code, w.Body)
	}
	if svc := scalar[int](t, `select service_id from platonus_cert_requests where user_id = $1`, uid); svc != 73 {
		t.Fatalf("service %d", svc)
	}
}

func TestCronLockAndBreaker(t *testing.T) {
	m := newMini(t)
	exec(t, `update platonus_links set status = 'expired'`) // only this test's students are due
	ids := []int64{student(t, true, ""), student(t, true, ""), student(t, true, ""), student(t, true, "")}
	locked, release, err := sessionLock(ctx(), "platonus-cron")
	if err != nil || !locked {
		t.Fatal("lock", err)
	}
	w := call(t, "GET", "/api/cron/platonus", 0, nil, "Authorization", "Bearer cron-test-secret")
	release()
	if w.Code != 200 || w.json(t)["busy"] != true {
		t.Fatalf("concurrent run: %d %s", w.Code, w.Body)
	}
	m.personDown.Store(true)
	res, err := RunCron(ctx())
	if err != nil || !res.Stopped || res.Left != 1 || res.Synced != 0 {
		t.Fatalf("breaker: %+v %v", res, err)
	}
	if n := m.count("GET /rest/integralGpa/selfStudentCard/ru"); n != 3 {
		t.Fatalf("Platonus called %d times while down", n)
	}
	_ = ids
}

func TestKATUFacultyMigrationIsScopedAndRewritesSurveyAudiences(t *testing.T) {
	testdb.Need(t)
	sqlText, err := os.ReadFile("../../../migrations/20261123000300_katu_faculty_keys.sql")
	if err != nil {
		t.Fatal(err)
	}
	katu := student(t, false, "Экономика")
	other := student(t, false, "Экономика")
	exec(t, `update users set university = 'Л.Н. Гумилев атындағы ЕҰУ' where id = $1`, other)
	exec(t, `insert into mentors (user_id, university, faculty, areas) values ($1, 'Сейфуллин университеті', 'Агрономия', '{study}'), ($2, 'Л.Н. Гумилев атындағы ЕҰУ', 'Агрономия', '{study}')`, katu, other)
	sid := scalar[int64](t, `insert into surveys (university, title, questions, audience, marker_salt) values
		('Сейфуллин университеті', 'Сауалнама', '[]', '{"faculties":["Экономика","business","Ветеринария","Құрылыс және инженерия"],"courses":[1]}', decode(repeat('ab', 32), 'hex')) returning id`)
	oid := scalar[int64](t, `insert into surveys (university, title, questions, audience, marker_salt) values
		('Л.Н. Гумилев атындағы ЕҰУ', 'Сауалнама', '[]', '{"faculties":["Экономика"]}', decode(repeat('ab', 32), 'hex')) returning id`)
	for i := 0; i < 2; i++ { // idempotent
		exec(t, string(sqlText))
	}
	if f := scalar[string](t, `select faculty from users where id = $1`, katu); f != "business" {
		t.Fatalf("KATU user: %s", f)
	}
	if f := scalar[string](t, `select faculty from users where id = $1`, other); f != "Экономика" {
		t.Fatalf("other university's user changed: %s", f)
	}
	if f := scalar[string](t, `select faculty from mentors where user_id = $1`, other); f != "Агрономия" {
		t.Fatalf("other mentor changed: %s", f)
	}
	if a := scalar[string](t, `select (audience->'faculties')::text from surveys where id = $1`, sid); a != `["business", "vet", "Құрылыс және инженерия"]` {
		t.Fatalf("KATU survey audience: %s", a)
	}
	if c := scalar[string](t, `select (audience->'courses')::text from surveys where id = $1`, sid); c != "[1]" {
		t.Fatalf("other audience keys touched: %s", c)
	}
	if a := scalar[string](t, `select (audience->'faculties')::text from surveys where id = $1`, oid); a != `["Экономика"]` {
		t.Fatalf("other university's survey changed: %s", a)
	}
}

/* ---------- open applications ---------- */

func TestSavedDraftIsReusedWithoutCreate(t *testing.T) {
	m := newMini(t)
	m.statusAfterSubmit.Store(5)
	uid := readyStudent(t, m, "business")
	m.withDraft.Store(true)
	w := call(t, "POST", "/api/me/platonus/certificates", uid, certBodyOK())
	if w.Code != 201 || m.creates.Load() != 0 || m.submits.Load() != 1 {
		t.Fatalf("reuse: %d %s creates %d submits %d", w.Code, w.Body, m.creates.Load(), m.submits.Load())
	}
	if id := scalar[int](t, `select application_id from platonus_cert_requests where user_id = $1`, uid); id != 900002 && id != 900777 {
		t.Fatalf("application id %d", id)
	}
}

func TestCreateRefusalFallsBackToTheDraftOnce(t *testing.T) {
	m := newMini(t)
	m.statusAfterSubmit.Store(5)
	uid := readyStudent(t, m, "business")
	m.createReply.Store(`{"application_id":0,"message":{"message":"У вас имеется невыполненная заявка","messageType":1}}`)
	m.draftAfterCreate.Store(true)
	w := call(t, "POST", "/api/me/platonus/certificates", uid, certBodyOK())
	if w.Code != 201 || m.creates.Load() != 1 || m.submits.Load() != 1 {
		t.Fatalf("fallback: %d %s creates %d submits %d", w.Code, w.Body, m.creates.Load(), m.submits.Load())
	}
	// refused and no draft to use: rejected, Platonus's text shown, nothing counted, no loop
	m.draftAfterCreate.Store(false)
	uid2 := readyStudent(t, m, "business")
	c0 := m.creates.Load()
	w = call(t, "POST", "/api/me/platonus/certificates", uid2, certBodyOK())
	if w.Code != 422 || w.code() != "platonus_rejected" || m.creates.Load() != c0+1 {
		t.Fatalf("refused: %d %s", w.Code, w.Body)
	}
	if !strings.Contains(w.Body.String(), "невыполненная") {
		t.Fatal("Platonus text not returned")
	}
}

func TestDailyLimitIgnoresRefusalsWithoutAnApplication(t *testing.T) {
	m := newMini(t)
	m.statusAfterSubmit.Store(5)
	uid := readyStudent(t, m, "business")
	// three refusals that never made an application (the prod case)
	exec(t, `insert into platonus_cert_requests (user_id, service_id, languages, state, resolved_at) values
		($1, 73, '{2}', 'rejected', now()), ($1, 73, '{2}', 'rejected', now()), ($1, 73, '{2}', 'failed', now())`, uid)
	if w := call(t, "POST", "/api/me/platonus/certificates", uid, certBodyOK()); w.Code != 201 {
		t.Fatalf("blocked by refusals: %d %s", w.Code, w.Body)
	}
	if used := call(t, "GET", "/api/me/platonus/certificates", uid, nil).json(t)["usedToday"].(float64); used != 1 {
		t.Fatalf("usedToday %v", used)
	}
}

func TestOpenNonEditableApplicationIsReported(t *testing.T) {
	m := newMini(t)
	uid := readyStudent(t, m, "business")
	m.openStatus.Store(4)
	w := call(t, "POST", "/api/me/platonus/certificates", uid, certBodyOK())
	body := w.json(t)["error"].(map[string]any)
	if w.Code != 409 || body["code"] != "platonus_open_application" || body["applicationId"].(float64) != 900009 || body["status"] != "В работе" ||
		!strings.Contains(body["message"].(string), "В работе") {
		t.Fatalf("open: %d %s", w.Code, w.Body)
	}
	if m.creates.Load() != 0 || m.submits.Load() != 0 {
		t.Fatal("Platonus was asked to create/submit")
	}
	if n, _ := certsToday(ctx(), uid); n != 0 {
		t.Fatalf("counted %d", n)
	}
}

/* ---------- personID is public ---------- */

func TestExpiredTokenIsDetectedAlthoughPersonIDAnswers(t *testing.T) {
	m := newMini(t)
	uid := readyStudent(t, m, "business")
	m.tokenExpired.Store(true)
	res, err := Sync(ctx(), uid, ModeDaily)
	if err != ErrExpired || res.Status != "expired" {
		t.Fatalf("sync: %v %+v", err, res)
	}
	if scalar[string](t, `select status from platonus_links where user_id = $1`, uid) != "expired" {
		t.Fatal("link not expired")
	}
	// the certificate endpoints answer 409 platonus_expired, not «Platonus is down»
	exec(t, `update platonus_links set status = 'active' where user_id = $1`, uid)
	if w := call(t, "POST", "/api/me/platonus/certificates", uid, certBodyOK()); w.Code != 409 || w.code() != "platonus_expired" {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	exec(t, `update platonus_links set status = 'active' where user_id = $1`, uid)
	if w := call(t, "GET", "/api/me/platonus/regions?q=Астана", uid, nil); w.Code != 409 || w.code() != "platonus_expired" {
		t.Fatalf("regions: %d %s", w.Code, w.Body)
	}
	exec(t, `update platonus_links set status = 'active' where user_id = $1`, uid)
	l := call(t, "GET", "/api/me/platonus/certificates", uid, nil, "X-Real-Ip", "203.0.113.9")
	if l.Code != 200 || l.json(t)["expired"] != true {
		t.Fatalf("list: %d %s", l.Code, l.Body)
	}
	exec(t, `update platonus_links set status = 'active' where user_id = $1`, uid)
	if w := call(t, "GET", "/api/me/platonus/certificates/900001/pdf?lang=en", uid, nil); w.Code != 409 || w.code() != "platonus_expired" {
		t.Fatalf("pdf: %d %s", w.Code, w.Body)
	}
}

func TestPasswordChangedReasonReachesTheAPI(t *testing.T) {
	m := newMini(t)
	uid := readyStudent(t, m, "business")
	exec(t, `update platonus_links set status = 'expired', expired_reason = 'password_changed', password_ciphertext = null where user_id = $1`, uid)
	w := call(t, "POST", "/api/me/platonus/sync", uid, nil)
	e, _ := w.json(t)["error"].(map[string]any)
	if w.Code != 409 || e["code"] != "platonus_expired" || e["reason"] != "password_changed" || !strings.Contains(e["message"].(string), "паролі өзгерген") {
		t.Fatalf("sync: %d %s", w.Code, w.Body)
	}
	if d := call(t, "GET", "/api/me/platonus/data", uid, nil).json(t); d["reason"] != "password_changed" {
		t.Fatalf("data: %v", d["reason"])
	}
	// an expired link with a kept password is still tried (the session layer signs in again)
	exec(t, `update platonus_links set expired_reason = 'session', password_ciphertext = 'pw1:x:y' where user_id = $1`, uid)
	exec(t, `update platonus_links set status = 'active' where user_id = $1`, uid) // the fake Open has no re-login
	if w := call(t, "POST", "/api/me/platonus/sync", uid, nil); w.Code != 202 {
		t.Fatalf("sync with password: %d %s", w.Code, w.Body)
	}
}

/* ---------- gradebook of another term ---------- */

func TestGradebookOfAnotherTerm(t *testing.T) {
	m := newMini(t)
	uid := readyStudent(t, m, "business")
	// the data endpoint exposes the page's pickers
	d := call(t, "GET", "/api/me/platonus/data", uid, nil).json(t)
	gb := d["data"].(map[string]any)["gradebook"].(map[string]any)["data"].(map[string]any)
	years, _ := gb["years"].([]any)
	terms, _ := gb["terms"].([]any)
	if len(years) < 2 || len(terms) != 4 {
		t.Fatalf("options: %v %v", gb["years"], gb["terms"])
	}
	for _, bad := range []string{"?year=2025", "?year=1999&term=1", "?year=2025&term=3", "?year=x&term=1"} {
		if w := call(t, "GET", "/api/me/platonus/gradebook"+bad, uid, nil); w.Code != 400 {
			t.Errorf("%s: %d", bad, w.Code)
		}
	}
	w := call(t, "GET", "/api/me/platonus/gradebook?year=2025&term=-2", uid, nil)
	if w.Code != 200 || w.json(t)["cached"] != false || m.count("GB 2025:-2") != 1 {
		t.Fatalf("live: %d %s", w.Code, w.Body)
	}
	if n := scalar[int](t, `select count(*) from platonus_snapshots where user_id = $1 and kind = 'gradebook:2025:-2'`, uid); n != 1 {
		t.Fatal("not cached")
	}
	// within 20 s: the stored copy, no second Platonus call
	if w := call(t, "GET", "/api/me/platonus/gradebook?year=2025&term=-2", uid, nil); w.Code != 200 || w.json(t)["cached"] != true || m.count("GB 2025:-2") != 1 {
		t.Fatalf("cached: %d %s", w.Code, w.Body)
	}
	// another term within 20 s and nothing stored: 429
	if w := call(t, "GET", "/api/me/platonus/gradebook?year=2024&term=1", uid, nil); w.Code != 429 {
		t.Fatalf("limited: %d", w.Code)
	}
	// the other terms do not leak into the data endpoint
	if _, ok := call(t, "GET", "/api/me/platonus/data", uid, nil).json(t)["data"].(map[string]any)["gradebook:2025:-2"]; ok {
		t.Fatal("term snapshot in data")
	}
	if len(notesFor(uid)) != 0 {
		t.Fatal("a past term announced marks")
	}
}

func TestGradebookOfAnotherTermExpired(t *testing.T) {
	m := newMini(t)
	uid := readyStudent(t, m, "business")
	m.tokenExpired.Store(true)
	m.jspLogin.Store(true)
	w := call(t, "GET", "/api/me/platonus/gradebook?year=2025&term=1", uid, nil)
	if w.Code != 409 || w.code() != "platonus_expired" {
		t.Fatalf("expired: %d %s", w.Code, w.Body)
	}
}

/* ---------- subject names in three languages ---------- */

func TestNamesMapInThreeLanguages(t *testing.T) {
	m := newMini(t)
	uid := readyStudent(t, m, "")
	var n Names
	if ok, err := loadOne(ctx(), uid, KindNames, &n); !ok || err != nil {
		t.Fatalf("names: %v %v", ok, err)
	}
	var tr Transcript
	_, _ = loadOne(ctx(), uid, KindTranscript, &tr)
	var s TranscriptSubject
	for _, c := range tr.Courses {
		for _, tm := range c.Terms {
			if len(tm.Subjects) > 0 && s.Code == "" {
				s = tm.Subjects[0]
			}
		}
	}
	v := n.ByCode[s.Code]
	if v.RU != strings.Join(strings.Fields(s.Name), " ") || v.KK != "KZ "+v.RU || v.EN != "" || v.CodeRU != s.Code || v.CodeKK != "KZX "+s.Code || v.CodeEN != "ENX "+s.Code {
		t.Fatalf("by code %s: %+v", s.Code, v)
	}
	if n.ByName[NameKey(s.Name)] != s.Code || n.ByName[NameKey("  "+strings.ToUpper(s.Name)+" ")] != s.Code {
		t.Fatalf("by name: %v", n.ByName[NameKey(s.Name)])
	}
	if len(n.ByCode) < 3 {
		t.Fatalf("few codes: %d", len(n.ByCode))
	}
	// the data endpoint carries it; three extra cheap calls at most per sync
	if _, ok := call(t, "GET", "/api/me/platonus/data", uid, nil).json(t)["data"].(map[string]any)["names"]; !ok {
		t.Fatal("names not in data")
	}
	if m.count("GET /rest/api/studentTranscript/") != 3 {
		t.Fatalf("transcript calls %d", m.count("GET /rest/api/studentTranscript/"))
	}
}

func TestBuildNamesPairsAndCodelessRows(t *testing.T) {
	n := buildNames(nil, nil, nil, [][2]string{{"INF2201", "Базы  данных"}, {"", "Без кода"}, {"INF2201", "Другое имя"}})
	if n.ByCode["INF2201"].RU != "Базы данных" || n.ByName[NameKey("базы данных")] != "INF2201" || n.ByName[NameKey("Другое имя")] != "INF2201" {
		t.Fatalf("%+v", n)
	}
	if _, ok := n.ByName[NameKey("Без кода")]; ok {
		t.Fatal("a codeless pair mapped")
	}
}

func tsub(code, name string, mark float64) client.TranscriptSubject {
	m := mark
	return client.TranscriptSubject{Code: code, Name: name, Percentage: &m}
}

func tr1(term ...client.TranscriptSubject) *client.Transcript {
	return &client.Transcript{Courses: []client.TranscriptCourse{{Number: 1, Terms: []client.TranscriptTerm{{Subjects: term}}}}}
}

func TestBuildNamesAlignsLocalisedCodesByStructure(t *testing.T) {
	ru := tr1(tsub("ASDP 1201", "Алгоритмы, структуры данных и программирование", 88), tsub("VSKN 2203", "Вероятность и статистика в компьютерных науках", 71))
	kz := tr1(tsub("ADKB 1201", "Алгоритм, деректер құрылымы және бағдарламалау", 88), tsub("EKSB 2203", "Компьютерлік ғылымдардағы ықтималдық және статистика", 71))
	en := tr1(tsub("ADSAP 1201", "Algorithms, Data Structures and Programming", 88), tsub("PSCS 2203", "Probability and Statistics in CS", 71))
	n := buildNames(ru, kz, en, nil)
	v := n.ByCode["ASDP 1201"]
	if v.KK != "Алгоритм, деректер құрылымы және бағдарламалау" || v.EN != "Algorithms, Data Structures and Programming" ||
		v.CodeKK != "ADKB 1201" || v.CodeEN != "ADSAP 1201" || v.CodeRU != "ASDP 1201" {
		t.Fatalf("%+v", v)
	}
	if len(n.ByCode) != 2 || n.ByCode["VSKN 2203"].EN != "Probability and Statistics in CS" || n.ByName[NameKey("Алгоритмы, структуры данных и программирование")] != "ASDP 1201" {
		t.Fatalf("%+v", n)
	}
	// differing counts in a term: matched by code tail + mark, the unmatched one stays ru-only
	kz2 := tr1(tsub("EKSB 2203", "Ықтималдық", 71), tsub("XXX 9999", "Артық", 50))
	n = buildNames(ru, kz2, nil, nil)
	if n.ByCode["VSKN 2203"].KK != "Ықтималдық" || n.ByCode["ASDP 1201"].KK != "" || n.ByCode["ASDP 1201"].RU == "" {
		t.Fatalf("%+v", n.ByCode)
	}
	// same tail, different marks: not a match; never across terms
	ru3 := &client.Transcript{Courses: []client.TranscriptCourse{{Number: 1, Terms: []client.TranscriptTerm{{Subjects: []client.TranscriptSubject{tsub("A 1", "Один", 90)}}, {Subjects: []client.TranscriptSubject{tsub("B 2", "Два", 80)}}}}}}
	kz3 := &client.Transcript{Courses: []client.TranscriptCourse{{Number: 1, Terms: []client.TranscriptTerm{{Subjects: []client.TranscriptSubject{tsub("Б 2", "Екі", 80)}}, {Subjects: []client.TranscriptSubject{tsub("А 1", "Бір", 91)}}}}}}
	n = buildNames(ru3, kz3, nil, nil)
	if n.ByCode["A 1"].KK != "" || n.ByCode["B 2"].KK != "" {
		t.Fatalf("matched across terms or marks: %+v", n.ByCode)
	}
}

/* ---------- all ЦОО services ---------- */

func TestServicesCatalogAndTiers(t *testing.T) {
	newMini(t)
	uid := readyStudent(t, newMiniOnce(t), "business")
	w := call(t, "GET", "/api/me/platonus/services", uid, nil)
	body := w.json(t)
	svcs, _ := body["services"].([]any)
	if w.Code != 200 || len(svcs) != len(Services) || body["platonusUrl"] != PlatonusWeb {
		t.Fatalf("services: %d %d", w.Code, len(svcs))
	}
	for _, x := range svcs {
		id := int(x.(map[string]any)["id"].(float64))
		if _, bad := Denied[id]; bad {
			t.Fatalf("denied service %d listed", id)
		}
	}
	if d, _ := body["denied"].([]any); len(d) != len(Denied) {
		t.Fatalf("denied list %v", body["denied"])
	}
	// names in three languages, every service
	for _, s := range Services {
		if s.Name.KK == "" || s.Name.RU == "" || s.Name.EN == "" || s.Purpose.KK == "" || s.Purpose.RU == "" || s.Purpose.EN == "" || (s.Tier != 1 && s.Tier != 2) {
			t.Errorf("service %d incomplete: %+v", s.ID, s)
		}
		if s.Online && s.NeedsDocs {
			t.Errorf("service %d online although it needs documents", s.ID)
		}
	}
}

// newMiniOnce returns the mini the test already made (newMini replaces Open each time).
func newMiniOnce(t *testing.T) *mini { return newMini(t) }

func TestServiceGateBeforePlatonus(t *testing.T) {
	m := newMini(t)
	uid := readyStudent(t, m, "business")
	body := func(id int, important bool) map[string]any {
		b := certBodyOK()
		b["serviceId"] = id
		if important {
			b["confirmImportant"] = true
		}
		return b
	}
	for _, c := range []struct {
		id        int
		important bool
		code      int
		err       string
	}{
		{45, true, 403, "service_denied"}, // withdrawal: never, whatever the client says
		{15, false, 403, "service_denied"},
		{27, false, 403, "service_denied"},
		{999, false, 404, "not_found"},
		{29, false, 400, "confirm_important_required"}, // tier 2 needs the second confirmation
		{9, false, 409, "service_needs_documents"},     // scans required: «құжатпен ЦОО-ға»
		{53, false, 409, "service_needs_documents"},
		{-1, false, 409, "service_closed"}, // out of its Platonus period
		{-3, true, 409, "service_closed"},
	} {
		w := call(t, "POST", "/api/me/platonus/certificates", uid, body(c.id, c.important))
		if w.Code != c.code || w.code() != c.err {
			t.Errorf("service %d: %d %s", c.id, w.Code, w.Body)
		}
	}
	if m.creates.Load() != 0 {
		t.Fatal("Platonus was asked to create")
	}
	if n := scalar[int](t, `select count(*) from platonus_cert_requests where user_id = $1`, uid); n != 0 {
		t.Fatal("a refused service was reserved")
	}
	// the region certificate still works with its own id
	m.statusAfterSubmit.Store(5)
	if w := call(t, "POST", "/api/me/platonus/certificates", uid, body(73, false)); w.Code != 201 {
		t.Fatalf("region: %d %s", w.Code, w.Body)
	}
}

func TestListShowsOnlyAllowlistedServices(t *testing.T) {
	m := newMini(t)
	uid := readyStudent(t, m, "business")
	w := call(t, "GET", "/api/me/platonus/certificates", uid, nil)
	for _, x := range w.json(t)["items"].([]any) {
		a := x.(map[string]any)
		if !Allowed(int(a["serviceId"].(float64))) {
			t.Fatalf("listed %v", a)
		}
		if a["delivery"] == nil || a["tier"] == nil {
			t.Fatalf("fields %v", a)
		}
	}
}

func TestStaffProcessedStatusChangeIsAnnounced(t *testing.T) {
	old := Applications{Items: []Application{{ID: 1, ServiceID: 1, Service: "Транскрипт", StatusID: 2, Status: "Подана"}, {ID: 2, ServiceID: 73, StatusID: 1, Status: "Сохранена"}}}
	next := Applications{Items: []Application{{ID: 1, ServiceID: 1, Service: "Транскрипт", StatusID: 4, Status: "В работе"}, {ID: 2, ServiceID: 73, StatusID: 5, Status: "Выполнена"}, {ID: 3, ServiceID: 9, StatusID: 2, Status: "Подана"}}}
	uid := student(t, true, "")
	link := syncLink{userID: uid}
	if n, err := announceStatuses(ctx(), link, old, next); err != nil || n != 1 {
		t.Fatalf("announced %d (72-78 and new rows are not announced)", n)
	}
	statusMu.Lock()
	defer statusMu.Unlock()
	last := statusNotes[len(statusNotes)-1]
	if last.user != uid || !strings.Contains(last.text, "Транскрипт") || !strings.Contains(last.text, "В работе") {
		t.Fatalf("text %q", last.text)
	}
	if n, err := announceStatuses(ctx(), link, next, next); err != nil || n != 0 {
		t.Fatal("no change, still announced")
	}
}

func TestChatNeverDraftsImportantOrDenied(t *testing.T) {
	u := &auth.User{ID: 1}
	for _, id := range []int{29, 2, 45, 15, 9, -1} { // tier 2, denied, needs documents, closed
		if _, err := DraftFromTool(u, json.RawMessage(fmt.Sprintf(`{"languages":["kz"],"orgName":"X","serviceId":%d}`, id))); err == nil {
			t.Errorf("service %d drafted", id)
		}
	}
	if d, err := DraftFromTool(u, json.RawMessage(`{"languages":["kz"],"orgName":"X","serviceId":73}`)); err != nil || d.ServiceID != 0 {
		t.Fatalf("region: %+v %v", d, err)
	}
	if d, err := DraftFromTool(u, json.RawMessage(`{"languages":["kz"],"orgName":"X","serviceId":1}`)); err != nil || d.ServiceID != 1 {
		t.Fatalf("transcript (online tier 1): %+v %v", d, err)
	}
}

func TestGenericServicesBySchema(t *testing.T) {
	m := newMini(t)
	m.statusAfterSubmit.Store(5)
	uid := readyStudent(t, m, "business")
	// a contract copy: languages only (no region block), PDF delivery; «бета» until the first real success
	svcs := func() map[int]map[string]any {
		out := map[int]map[string]any{}
		for _, x := range call(t, "GET", "/api/me/platonus/services", uid, nil).json(t)["services"].([]any) {
			o := x.(map[string]any)
			out[int(o["id"].(float64))] = o
		}
		return out
	}
	if v := svcs()[36]; v["online"] != true || v["verified"] != false || v["delivery"] != "pdf" {
		t.Fatalf("36 before: %v", v)
	}
	w := call(t, "POST", "/api/me/platonus/certificates", uid, map[string]any{"serviceId": 36, "languages": []string{"ru"}, "confirm": true, "agree": true})
	if w.Code != 201 || m.creates.Load() != 1 || m.submits.Load() != 1 {
		t.Fatalf("contract copy: %d %s", w.Code, w.Body)
	}
	sub := m.lastSubmit.Load().(map[string]any)
	if fmt.Sprint(sub["selectedLanguagesIssuedDocument"]) != "[1]" || sub["mobilePhone"] == nil {
		t.Fatalf("submitted %v %v", sub["selectedLanguagesIssuedDocument"], sub["mobilePhone"])
	}
	if v := svcs()[36]; v["verified"] != true {
		t.Fatal("the first success did not flip «бета»")
	}
	if n := scalar[int](t, `select service_id from platonus_cert_requests where user_id = $1 order by id desc limit 1`, uid); n != 36 {
		t.Fatalf("reserved service %d", n)
	}
	// copies from the personal file: region block + the reason text
	uid2 := readyStudent(t, m, "business")
	b := certBodyOK()
	b["serviceId"], b["reason"] = 14, "Для  посольства"
	if w := call(t, "POST", "/api/me/platonus/certificates", uid2, b); w.Code != 201 {
		t.Fatalf("copies: %d %s", w.Code, w.Body)
	}
	sub = m.lastSubmit.Load().(map[string]any)
	if sub["applicationSubmitReason"] != "Для посольства" || fmt.Sprint(sub["documentForRegionCatoId"]) != "1889" {
		t.Fatalf("reason/region: %v %v", sub["applicationSubmitReason"], sub["documentForRegionCatoId"])
	}
	delete(b, "regionCatoID")
	if w := call(t, "POST", "/api/me/platonus/certificates", uid2, b); w.Code != 400 {
		t.Fatalf("region required for 14: %d", w.Code)
	}
	// tier 2: only with the second confirmation
	uid3 := readyStudent(t, m, "business")
	tb := map[string]any{"serviceId": 29, "languages": []string{"kz"}, "confirm": true, "agree": true}
	if w := call(t, "POST", "/api/me/platonus/certificates", uid3, tb); w.Code != 400 || w.code() != "confirm_important_required" {
		t.Fatalf("tier 2 without: %d", w.Code)
	}
	tb["confirmImportant"] = true
	if w := call(t, "POST", "/api/me/platonus/certificates", uid3, tb); w.Code != 201 {
		t.Fatalf("tier 2: %d %s", w.Code, w.Body)
	}
}

func TestRegistryFollowsRecon(t *testing.T) {
	for id, want := range map[int]struct {
		online, docs bool
		closed       bool
		region       bool
	}{
		9: {docs: true, region: true}, 53: {docs: true, region: true}, 10: {docs: true, region: true}, 51: {docs: true}, -6: {docs: true},
		1: {online: true, region: true}, 14: {online: true, region: true}, 36: {online: true}, 29: {online: true}, 2: {online: true}, -5: {online: true},
		-10: {closed: true}, -1: {closed: true}, -3: {closed: true}, -4: {closed: true},
	} {
		s, ok := ServiceInfo(id)
		if !ok || s.Online != want.online || s.NeedsDocs != want.docs || (s.Closed != "") != want.closed || hasField(s, FieldRegion) != want.region {
			t.Errorf("%d: %+v", id, s)
		}
		if s.Verified {
			t.Errorf("%d verified without a real submit", id)
		}
	}
	for id := 72; id <= 78; id++ {
		if s, _ := ServiceInfo(id); !s.Online || !s.Verified {
			t.Errorf("%d", id)
		}
	}
}
