package katutt

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/groups"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/notify"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

var (
	ctx = context.Background()
	seq atomic.Int64
	mux = func() *http.ServeMux { m := http.NewServeMux(); Routes(m); return m }()
)

type sent struct {
	uid  int64
	text string
	key  string
}

var (
	sentMu  sync.Mutex
	sentLog []sent
)

func TestMain(m *testing.M) {
	os.Setenv("SESSION_SECRET", strings.Repeat("k", 48))
	os.Setenv("RATE_WRITE_PER_MIN", "100000")
	os.Setenv("DB_MAX_CONNS", "8")
	os.Setenv("BOT_TOKEN", "")
	os.Setenv("FEATURE_KATU_TIMETABLE", "true")
	os.Setenv("CRON_SECRET", "cron-test-secret")
	testHosts = true
	Background = func(fn func()) { fn() }
	Send = func(_ context.Context, uid int64, text string, o notify.Opts) error {
		sentMu.Lock()
		sentLog = append(sentLog, sent{uid, text, o.Key})
		sentMu.Unlock()
		return nil
	}
	groups.Now = func() time.Time { return fixNow }
	os.Exit(testdb.Main(m, "katutt"))
}

func takeSent() []sent {
	sentMu.Lock()
	defer sentMu.Unlock()
	out := sentLog
	sentLog = nil
	return out
}

// ---------- a fake university site ----------

type site struct {
	srv   *httptest.Server
	mu    sync.Mutex
	zip   []byte
	exams []byte // /files/exam.zip; nil = 404
	date  string
	gets  map[string]int
	extra string
}

func newSite(t *testing.T) *site {
	s := &site{gets: map[string]int{}, date: "11.11.2026"}
	s.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.gets[r.URL.Path]++
		switch r.URL.Path {
		case "/page":
			fmt.Fprintf(w, `<html><body>
<div class="reports_head">Расписание занятий (бакалавриат)</div>
<div class="reports_body"><h3>Институт бизнеса и цифровых технологий<br>(обновлено %s)</h3>
<h3><a href="/files/ibdt.zip">Скачать</a></h3>%s</div>
<div class="reports_head">Расписание экзаменов 2026-2027 учебного года</div>
<div class="reports_body"><h3>Институт энергетики<br>(обновлено 30.04.2026)</h3><h3><a href="/files/exam.zip">Скачать</a></h3></div>
<div class="reports_head">Документы</div><a href="/files/other.zip">x</a>
</body></html>`, s.date, s.extra)
		case "/files/ibdt.zip":
			_, _ = w.Write(s.zip)
		case "/files/exam.zip":
			if s.exams == nil {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write(s.exams)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *site) importer() *Importer {
	return &Importer{Client: s.srv.Client(), PageURL: s.srv.URL + "/page", Now: func() time.Time { return fixNow }}
}

func (s *site) set(zip []byte, date string) {
	s.mu.Lock()
	s.zip, s.date = zip, date
	s.mu.Unlock()
}

func (s *site) count(p string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gets[p]
}

// archive packs the xlsx fixture, with replacements applied to its sheet XML.
func archive(t *testing.T, repl ...string) []byte {
	t.Helper()
	src, err := os.ReadFile("testdata/ibdt.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	zr, _ := zip.NewReader(bytes.NewReader(src), int64(len(src)))
	var xb bytes.Buffer
	zw := zip.NewWriter(&xb)
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		if f.Name == "xl/worksheets/sheet1.xml" {
			s := string(b)
			for i := 0; i+1 < len(repl); i += 2 {
				if !strings.Contains(s, repl[i]) {
					t.Fatalf("fixture has no %q", repl[i])
				}
				s = strings.ReplaceAll(s, repl[i], repl[i+1])
			}
			b = []byte(s)
		}
		w, _ := zw.Create(f.Name)
		_, _ = w.Write(b)
	}
	_ = zw.Close()
	var out bytes.Buffer
	ow := zip.NewWriter(&out)
	w, _ := ow.Create("1 курс КСиПО 2026.xlsx")
	_, _ = w.Write(xb.Bytes())
	_ = ow.Close()
	return out.Bytes()
}

// ---------- helpers ----------

func newUser(t *testing.T, role, studyGroup string) int64 {
	t.Helper()
	testdb.Need(t)
	var id int64
	var sg any
	if studyGroup != "" {
		sg = studyGroup
	}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `insert into users (telegram_id, name, role, university, consent_at, lang, study_group)
			values ($1, $2, $3::user_role, 'Сейфуллин университеті', now(), 'kk', $4) returning id`, 70000+seq.Add(1), fmt.Sprintf("Student %d", seq.Load()), role, sg).Scan(&id)
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func do(t *testing.T, method, path string, uid int64, body any) *httptest.ResponseRecorder {
	t.Helper()
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	r := httptest.NewRequest(method, path, bytes.NewReader(b))
	r.Header.Set("Origin", "https://studenthub-plus-kz.vercel.app")
	r.Header.Set("X-Real-IP", fmt.Sprintf("10.8.%d.%d", uid/250, uid%250))
	if uid != 0 {
		tok, _ := auth.Sign(auth.Claims{UserID: uid, Version: 1, Exp: time.Now().Add(time.Hour).Unix()})
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: tok})
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func groupID(t *testing.T, code string) int64 {
	t.Helper()
	var id int64
	if err := db.QueryRow(ctx, `select group_id from katu_tt_groups where code = $1`, code).Scan(&id); err != nil {
		t.Fatalf("group %s: %v", code, err)
	}
	return id
}

func version(t *testing.T, code string) int {
	t.Helper()
	var v int
	if err := db.QueryRow(ctx, `select version from katu_tt_groups where code = $1`, code).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func entryIDs(t *testing.T, gid int64) map[string]int64 {
	t.Helper()
	out := map[string]int64{}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select source_key, id from group_timetable_entries where group_id = $1`, gid)
		if err != nil {
			return err
		}
		for rows.Next() {
			var k string
			var id int64
			if err := rows.Scan(&k, &id); err != nil {
				return err
			}
			out[k] = id
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func followAs(t *testing.T, uid int64, gid any, notify bool) {
	t.Helper()
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `insert into katu_tt_follow (user_id, group_id, notify) values ($1, $2, $3)`, uid, gid, notify)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func mine(t *testing.T, uid int64) *groups.Mine {
	t.Helper()
	var m *groups.Mine
	if err := db.WithUser(ctx, uid, func(tx pgx.Tx) error { var e error; m, e = groups.LoadMine(ctx, tx); return e }); err != nil {
		t.Fatal(err)
	}
	return m
}

func hasEntry(m *groups.Mine, gid int64, wd int, start string) bool {
	for _, e := range m.Entries {
		if e.GroupID == gid && e.Weekday == wd && e.Starts == start {
			return true
		}
	}
	return false
}

// ---------- the import: first run, idempotency, change detection, alerts ----------

func TestImportIdempotentAndChanges(t *testing.T) {
	testdb.Need(t)
	s := newSite(t)
	im := s.importer()
	v1 := archive(t)
	s.set(v1, "11.11.2026")
	takeSent()

	st, err := im.Run(ctx, "cli", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if st.Institutes != 1 || st.Downloaded != 1 || st.Groups != 4 || st.NewGroups != 4 || st.Changed != 0 || st.Entries == 0 {
		t.Fatalf("first run %+v", st)
	}
	// the exam archive is fetched too; its 404 stays in its source row and is not a problem of the lesson import
	if s.count("/files/exam.zip") != 1 || st.ExamArchives != 1 || st.ExamFailed != 1 || st.Problems != 0 {
		t.Fatalf("exam archive: gets %d, %+v", s.count("/files/exam.zip"), st)
	}
	var kinds map[string]string
	_ = db.QueryRow(ctx, `select jsonb_object_agg(url, kind) from katu_tt_sources`).Scan(&kinds)
	if len(kinds) != 2 {
		t.Fatalf("sources %v (the «Документы» zip must be ignored)", kinds)
	}
	g01, g02, g04 := groupID(t, "06-057-26-01"), groupID(t, "06-057-26-02"), groupID(t, "06-057-26-04")
	before01, before04 := entryIDs(t, g01), entryIDs(t, g04)
	if len(takeSent()) != 0 {
		t.Fatal("a new group alerted someone")
	}

	// the followers
	uAuto := newUser(t, "student", "06-057-26-01") // «my Platonus group», alerts on
	followAs(t, uAuto, nil, true)
	uQuiet := newUser(t, "student", "") // follows 01, alerts off
	followAs(t, uQuiet, g01, false)
	u04 := newUser(t, "student", "") // follows 04, alerts on
	followAs(t, u04, g04, true)
	uNever := newUser(t, "student", "06-057-26-01") // Platonus group, never opted in
	u02 := newUser(t, "student", "")                // follows the unchanged 02, alerts on
	followAs(t, u02, g02, true)

	// a one-day change of an official class (written as the owner: no API can) survives re-imports
	var keep int64
	for k, id := range before01 {
		if k == "1|10:00" || keep == 0 {
			keep = id
		}
	}
	if err := db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `insert into group_timetable_overrides (entry_id, group_id, on_date, cancelled) values ($1, $2, '2026-12-01', true)`, keep, g01)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	// same link, same date: not even downloaded
	st, _ = im.Run(ctx, "timer", nil, false)
	if st.Skipped != 1 || st.Downloaded != 0 || s.count("/files/ibdt.zip") != 1 {
		t.Fatalf("second run %+v, downloads %d", st, s.count("/files/ibdt.zip"))
	}
	// forced: downloaded and parsed again, nothing changes
	st, _ = im.Run(ctx, "admin", nil, true)
	if st.Downloaded != 1 || st.Changed != 0 || st.NewGroups != 0 || version(t, "06-057-26-01") != 1 || len(takeSent()) != 0 {
		t.Fatalf("forced same file %+v", st)
	}
	// a new date with the same bytes: downloaded, «unchanged»
	s.set(v1, "12.11.2026")
	st, _ = im.Run(ctx, "timer", nil, false)
	if st.Unchanged != 1 || st.Changed != 0 {
		t.Fatalf("same bytes new date %+v", st)
	}

	// the university edits the file: group 01's Monday 11:00 room, group 04's Monday 15:00 class goes
	v2 := archive(t, `<c r="H20" t="n"><v>1227</v>`, `<c r="H20" t="n"><v>1228</v>`,
		`<c r="AE24" t="inlineStr"><is><t>Мәдениеттану және психология</t>`, `<c r="AE24" t="inlineStr"><is><t>-</t>`,
		`<c r="AE25" t="inlineStr"><is><t>Мәдениеттану және психология</t>`, `<c r="AE25" t="inlineStr"><is><t>-</t>`)
	s.set(v2, "20.11.2026")
	st, err = im.Run(ctx, "timer", nil, false)
	if err != nil || st.Changed != 2 || st.Groups != 4 {
		t.Fatalf("changed run %+v %v", st, err)
	}
	if version(t, "06-057-26-01") != 2 || version(t, "06-057-26-02") != 1 || version(t, "06-057-26-04") != 2 {
		t.Fatal("versions")
	}
	after01, after04 := entryIDs(t, g01), entryIDs(t, g04)
	for k, id := range before01 {
		if after01[k] != id {
			t.Fatalf("group 01 class %s got a new row (%d -> %d): edits must update in place", k, id, after01[k])
		}
	}
	if len(after04) != len(before04)-1 {
		t.Fatalf("group 04: %d -> %d classes", len(before04), len(after04))
	}
	var ov int
	_ = db.QueryRow(ctx, `select count(*) from group_timetable_overrides where entry_id = $1`, keep).Scan(&ov)
	if ov != 1 {
		t.Fatal("the one-day change was lost")
	}
	var room string
	_ = db.QueryRow(ctx, `select room from group_timetable_entries where group_id = $1 and source_key = '0|11:00'`, g01).Scan(&room)
	if room != "1228" {
		t.Fatalf("room %q", room)
	}
	got := takeSent()
	to := map[int64]sent{}
	for _, x := range got {
		to[x.uid] = x
	}
	if len(got) != 2 || to[uAuto].text == "" || to[u04].text == "" || st.Notified != 2 {
		t.Fatalf("alerts %+v (notified %d)", got, st.Notified)
	}
	if _, ok := to[uQuiet]; ok {
		t.Fatal("alerts off, alerted")
	}
	if _, ok := to[uNever]; ok {
		t.Fatal("never opted in, alerted")
	}
	if _, ok := to[u02]; ok {
		t.Fatal("unchanged group alerted")
	}
	if !strings.Contains(to[uAuto].text, "06-057-26-01") || !strings.Contains(to[uAuto].text, "1228") || to[uAuto].key != fmt.Sprintf("katu:%d:v2", g01) {
		t.Fatalf("alert text %q key %q", to[uAuto].text, to[uAuto].key)
	}
	if !strings.Contains(to[u04].text, "−") {
		t.Fatalf("removal line: %q", to[u04].text)
	}

	// the report
	admin := newUser(t, "admin", "")
	w := do(t, "GET", "/api/admin/katu-timetable", admin, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"groups":4`) || !strings.Contains(w.Body.String(), "exams") {
		t.Fatalf("report %d %s", w.Code, w.Body.String()[:min(400, w.Body.Len())])
	}
	if w := do(t, "GET", "/api/admin/katu-timetable", uAuto, nil); w.Code != 403 {
		t.Fatalf("a student read the report: %d", w.Code)
	}
}

// a period sheet's day: the archive is parsed again although its link, date and bytes are the same
func TestRecheckForcesParse(t *testing.T) {
	testdb.Need(t)
	s := newSite(t)
	s.set(archive(t), "03.11.2026")
	im := s.importer()
	if _, err := im.Run(ctx, "cli", nil, true); err != nil {
		t.Fatal(err)
	}
	url := s.srv.URL + "/files/ibdt.zip"
	st, _ := im.Run(ctx, "timer", nil, false)
	if st.Skipped != 1 {
		t.Fatalf("unchanged: %+v", st)
	}
	if err := db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update katu_tt_sources set recheck_on = $2 where url = $1`, url, fixNow.Format("2006-01-02"))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	st, _ = im.Run(ctx, "timer", nil, false)
	if st.Downloaded != 1 || st.Skipped != 0 || st.Groups != 4 || st.Changed != 0 {
		t.Fatalf("recheck day: %+v", st)
	}
	var recheck *time.Time
	_ = db.QueryRow(ctx, `select recheck_on from katu_tt_sources where url = $1`, url).Scan(&recheck)
	if recheck != nil {
		t.Fatalf("no period sheets ahead, recheck %v", recheck)
	}
}

// a broken archive, a missing file: the run reports problems and the earlier data stays
func TestImportFailuresAreReported(t *testing.T) {
	testdb.Need(t)
	s := newSite(t)
	s.extra = `<h3>Институт гуманитарных и педагогических наук<br>(обновлено 28.01.2026)</h3><h3><a href="/files/missing.zip">Скачать</a></h3>`
	s.set([]byte("PK not really a zip"), "01.11.2026")
	st, err := s.importer().Run(ctx, "cli", nil, false)
	if err != nil || st.Institutes != 2 || st.Failed != 2 {
		t.Fatalf("%+v %v", st, err)
	}
	var status string
	var problems []Problem
	_ = db.QueryRow(ctx, `select status, problems from katu_tt_runs where id = $1`, st.RunID).Scan(&status, &problems)
	if status != "failed" || len(problems) != 2 || !strings.Contains(problems[0].Reason+problems[1].Reason, "HTTP 404") {
		t.Fatalf("%s %+v", status, problems)
	}
	// the page itself down
	bad := &Importer{Client: s.srv.Client(), PageURL: s.srv.URL + "/nope", Now: time.Now}
	if st, err := bad.Run(ctx, "cli", nil, false); err != nil || st.Problems != 1 {
		t.Fatalf("page down %+v %v", st, err)
	}
}

// ---------- the student's side: Platonus match, picker, precedence, RLS ----------

func TestStudentSideAndPrecedence(t *testing.T) {
	testdb.Need(t)
	s := newSite(t)
	s.set(archive(t), "02.11.2026")
	if _, err := s.importer().Run(ctx, "cli", nil, true); err != nil {
		t.Fatal(err)
	}
	g02 := groupID(t, "06-057-26-02")

	// Platonus-linked: the group from users.study_group, no choice needed
	u := newUser(t, "student", " 06-057-26-02 ")
	m := mine(t, u)
	if m.Official == nil || m.Official.GroupID != g02 || !m.Official.Auto || m.Official.Notify || !m.Official.Active {
		t.Fatalf("auto %+v", m.Official)
	}
	if !hasEntry(m, g02, 0, "08:00") {
		t.Fatal("official classes missing")
	}
	var role string
	for _, g := range m.Groups {
		if g.ID == g02 {
			role = g.Role
			if g.JoinCode != "" {
				t.Fatal("an official join code leaked")
			}
		}
	}
	if role != "official" {
		t.Fatalf("role %q", role)
	}

	// the picker: catalog, then follow another group with alerts on; then hide
	w := do(t, "GET", "/api/katu-timetable/catalog", u, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "06-057-26-04") {
		t.Fatalf("catalog %d", w.Code)
	}
	g04 := groupID(t, "06-057-26-04")
	if w := do(t, "PUT", "/api/katu-timetable/follow", u, map[string]any{"mode": "group", "group_id": g04, "notify": true}); w.Code != 200 {
		t.Fatalf("follow %d %s", w.Code, w.Body)
	}
	if m := mine(t, u); m.Official == nil || m.Official.GroupID != g04 || m.Official.Auto || !m.Official.Notify {
		t.Fatalf("followed %+v", m.Official)
	}
	// notify keeps its value when not sent
	if w := do(t, "PUT", "/api/katu-timetable/follow", u, map[string]any{"mode": "auto"}); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if m := mine(t, u); m.Official == nil || m.Official.GroupID != g02 || !m.Official.Notify {
		t.Fatalf("back to auto %+v", m.Official)
	}
	if w := do(t, "PUT", "/api/katu-timetable/follow", u, map[string]any{"mode": "hidden"}); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if m := mine(t, u); m.Official != nil || hasEntry(m, g02, 0, "08:00") {
		t.Fatal("hidden still shown")
	}
	for _, bad := range []map[string]any{{"mode": "group"}, {"mode": "group", "group_id": 999999999}, {"mode": "x"}} {
		if w := do(t, "PUT", "/api/katu-timetable/follow", u, bad); w.Code != 400 && w.Code != 404 {
			t.Fatalf("%v -> %d", bad, w.Code)
		}
	}
	// a manual (non-official) group id is not an official one
	if w := do(t, "PUT", "/api/katu-timetable/follow", u, map[string]any{"mode": "group", "group_id": manualGroup(t, u)}); w.Code != 404 {
		t.Fatalf("manual group followed: %d", w.Code)
	}

	// precedence: the student's own (starosta) group class at Monday 08:30 hides the overlapping official class
	v := newUser(t, "student", "06-057-26-02")
	mg := manualGroup(t, v)
	if err := db.WithUser(ctx, v, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `insert into group_timetable_entries (group_id, weekday, starts, ends, subject) values ($1, 0, '08:30', '09:20', 'Starosta class')`, mg)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	m = mine(t, v)
	if hasEntry(m, g02, 0, "08:00") || !hasEntry(m, mg, 0, "08:30") {
		t.Fatal("the starosta's class must win over the overlapping official one")
	}
	if !hasEntry(m, g02, 0, "11:00") && !hasEntry(m, g02, 1, "08:00") && len(m.Entries) < 3 {
		t.Fatal("non-overlapping official classes must stay")
	}

	// RLS: a student cannot write official rows, read the report tables or another student's choice
	var eid int64
	_ = db.QueryRow(ctx, `select id from group_timetable_entries where group_id = $1 limit 1`, g02).Scan(&eid)
	err := db.WithUser(ctx, v, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `update group_timetable_entries set room = 'x' where id = $1`, eid)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 0 {
			return fmt.Errorf("official class updated")
		}
		tag, err = tx.Exec(ctx, `delete from group_timetable_entries where id = $1`, eid)
		if err != nil || tag.RowsAffected() != 0 {
			return fmt.Errorf("official class deleted: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`insert into group_timetable_entries (group_id, weekday, starts, ends, subject, source, source_key) values (` + fmt.Sprint(mg) + `, 1, '08:00', '09:00', 'x', 'katu_official', 'k')`,
		`insert into group_timetable_overrides (entry_id, group_id, on_date, cancelled) values (` + fmt.Sprint(eid) + `, ` + fmt.Sprint(g02) + `, '2026-12-02', true)`,
		`select count(*) from katu_tt_runs`,
		`select count(*) from katu_tt_sources`,
		`insert into katu_tt_follow (user_id, notify) values (` + fmt.Sprint(u) + `, true)`,
		`update study_groups set name = 'x' where id = ` + fmt.Sprint(g02),
	} {
		err := db.WithUser(ctx, v, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, q)
			if err == nil && strings.HasPrefix(q, "update") && tag.RowsAffected() == 0 {
				return fmt.Errorf("denied")
			}
			return err
		})
		if err == nil {
			t.Fatalf("allowed: %s", q)
		}
	}
	// nobody can join an official group
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `insert into study_group_members (group_id, user_id) values ($1, $2)`, g02, v)
		return err
	})
	if err == nil {
		t.Fatal("membership of an official group")
	}
	// the export carries the choice; account deletion removes it
	var n int
	_ = db.QueryRow(ctx, `select count(*) from katu_tt_follow where user_id = $1`, u).Scan(&n)
	if n != 1 {
		t.Fatal("follow row")
	}
	if err := db.Tx(ctx, func(tx pgx.Tx) error { _, err := tx.Exec(ctx, `delete from users where id = $1`, u); return err }); err != nil {
		t.Fatal(err)
	}
	_ = db.QueryRow(ctx, `select count(*) from katu_tt_follow where user_id = $1`, u).Scan(&n)
	if n != 0 {
		t.Fatal("follow row outlived the account")
	}
}

// subgroups: a Platonus code that names two official groups is not guessed
func TestSubgroupsNeedThePicker(t *testing.T) {
	testdb.Need(t)
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		for _, c := range []string{"09-999-26-01 а", "09-999-26-01 б"} {
			if _, _, err := applyGroup(ctx, tx, Link{URL: "https://kazatu.edu.kz/x.zip", Institute: "Тест институты"},
				GroupTT{Code: c, Lessons: []Lesson{{Weekday: 1, Starts: "08:00", Ends: "08:50", Subject: "Пән " + c, Kind: "lecture", Parity: "every"}}},
				[]Lesson{{Weekday: 1, Starts: "08:00", Ends: "08:50", Subject: "Пән " + c, Kind: "lecture", Parity: "every"}}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	u := newUser(t, "student", "09-999-26-01")
	m := mine(t, u)
	if m.Official != nil || m.OfficialMatch != "09-999-26-01" {
		t.Fatalf("%+v %q", m.Official, m.OfficialMatch)
	}
}

func TestCronNeedsSecret(t *testing.T) {
	testdb.Need(t)
	if w := do(t, "GET", "/api/cron/katu-timetable", 0, nil); w.Code != 401 {
		t.Fatalf("no secret: %d", w.Code)
	}
}

func manualGroup(t *testing.T, starosta int64) int64 {
	t.Helper()
	var id int64
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `insert into study_groups (university, name, join_code) values ('Сейфуллин университеті', 'ПИ-1', $1) returning id`,
			officialJoinCode()).Scan(&id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `insert into study_group_members (group_id, user_id, role) values ($1, $2, 'starosta')`, id, starosta)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestDiscoverRealPage(t *testing.T) {
	b, err := os.ReadFile("testdata/page.html")
	if err != nil {
		t.Fatal(err)
	}
	old := testHosts
	testHosts = false
	defer func() { testHosts = old }()
	links := Discover(b, PageURL)
	kinds := map[string]int{}
	for _, l := range links {
		kinds[l.Kind]++
		if l.Kind == "lessons" && (l.Institute == "" || l.Date == nil) {
			t.Fatalf("lesson link without institute / date: %+v", l)
		}
	}
	if kinds["lessons"] != 7 || kinds["exams"] != 7 || kinds["distance_lessons"] != 1 || kinds["distance_exams"] != 1 {
		t.Fatalf("kinds %v", kinds)
	}
	for _, l := range links {
		if strings.Contains(l.URL, "IHPS_bak") && (l.Institute != "Институт гуманитарных и педагогических наук" || l.Date.Format("2006-01-02") != "2026-01-28") {
			t.Fatalf("humanities %+v", l)
		}
	}
}
