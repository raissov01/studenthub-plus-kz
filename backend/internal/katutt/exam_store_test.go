package katutt

import (
	"archive/zip"
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

func resetExams(t *testing.T) {
	t.Helper()
	if err := db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `delete from katu_exam_sources`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func examRows(t *testing.T, code string) []string {
	t.Helper()
	var out []string
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select to_char(exam_date, 'YYYY-MM-DD') || ' ' || subject || ' ' || slot || ' ' || s.kind || ':' || s.ref
			from katu_exam_entries e join katu_exam_sources s on s.id = e.source_id where code = $1 order by exam_date, lesson_from`, code)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func examCount(t *testing.T) int {
	t.Helper()
	var n int
	if err := db.QueryRow(ctx, `select count(*) from katu_exam_entries`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func zipOne(t *testing.T, name string, data []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	w, _ := zw.Create(name)
	_, _ = w.Write(data)
	_ = zw.Close()
	return b.Bytes()
}

// importing the same source twice changes nothing; a later source for the same group and period replaces that
// group's rows only
func TestApplyExamsIdempotentAndLatestWins(t *testing.T) {
	testdb.Need(t)
	resetExams(t)
	res := loadExamFixture(t, "exams.xls")
	st, err := ApplyExams(ctx, ExamSourceFile, "exams.xls", "", "sha1", res)
	if err != nil || st.Groups != 6 || st.Entries != 14 || st.Replaced != 0 {
		t.Fatalf("%+v %v", st, err)
	}
	first := examRows(t, "06-057-25-01")
	if len(first) != 3 || first[0] != "2026-12-14 C / C ++ машиналық - бағытталған бағдарламалау 1,2 file:exams.xls" {
		t.Fatalf("%q", first)
	}
	st2, err := ApplyExams(ctx, ExamSourceFile, "exams.xls", "", "sha1", res)
	if err != nil || st2.SourceID != st.SourceID || st2.Entries != 14 || examCount(t) != 14 {
		t.Fatalf("re-import %+v %v (rows %d)", st2, err, examCount(t))
	}

	// the site publishes a newer schedule of 06-057-25-01 only
	newer := ExamParseResult{Groups: []ExamGroup{{Code: "06-057-25-01", Lang: "kk", Exams: []Exam{
		{Date: examDay("2026-12-15"), Subject: "Философия", LessonFrom: 3, LessonTo: 4, Slot: "3,4"},
	}}}}
	st3, err := ApplyExams(ctx, ExamSourceSite, "https://kazatu.edu.kz/x.zip", "Институт", "sha2", newer)
	if err != nil || st3.Replaced != 3 || st3.Entries != 1 {
		t.Fatalf("%+v %v", st3, err)
	}
	if got := examRows(t, "06-057-25-01"); len(got) != 1 || got[0] != "2026-12-15 Философия 3,4 site:https://kazatu.edu.kz/x.zip" {
		t.Fatalf("latest import must win: %q", got)
	}
	if got := examRows(t, "06-057-25-02"); len(got) != 3 {
		t.Fatalf("other groups untouched: %q", got)
	}
	// an empty parse never wipes anything
	if _, err := ApplyExams(ctx, ExamSourceFile, "exams.xls", "", "sha3", ExamParseResult{}); err == nil || examCount(t) != 12 {
		t.Fatalf("empty source: %v, rows %d", err, examCount(t))
	}
	// app_user reads the entries (public data) but not the sources
	u := newUser(t, "student", "")
	var n int
	if err := db.WithUser(ctx, u, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select count(*) from katu_exam_entries`).Scan(&n)
	}); err != nil || n != 12 {
		t.Fatalf("app_user read: %d %v", n, err)
	}
	if err := db.WithUser(ctx, u, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `select 1 from katu_exam_sources`)
		return err
	}); err == nil {
		t.Fatal("app_user read the sources")
	}
	if err := db.WithUser(ctx, u, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `delete from katu_exam_entries`)
		return err
	}); err == nil {
		t.Fatal("app_user deleted exam entries")
	}
}

// the daily run imports the page's exam archive, records it in katu_tt_sources and skips it next time
func TestDailyRunImportsExamArchive(t *testing.T) {
	testdb.Need(t)
	resetExams(t)
	// the lesson tests count the page's links: leave no source rows behind
	t.Cleanup(func() {
		_ = db.Tx(ctx, func(tx pgx.Tx) error { _, err := tx.Exec(ctx, `delete from katu_tt_sources`); return err })
	})
	s := newSite(t)
	// no lesson archive (it fails to unpack): this test must not create the official groups the lesson tests count
	s.set([]byte("not a zip"), "11.11.2026")
	xls, err := os.ReadFile("testdata/exams.xls")
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.exams = zipOne(t, "2 курс ЭКЗ.xls", xls)
	s.mu.Unlock()
	im := s.importer()
	st, err := im.Run(ctx, "cli", nil, true)
	if err != nil || st.ExamArchives != 1 || st.ExamDownloaded != 1 || st.ExamFailed != 0 || st.ExamGroups != 6 || st.ExamEntries != 14 {
		t.Fatalf("%+v %v", st, err)
	}
	var status string
	var groups int
	if err := db.QueryRow(ctx, `select status, (stats->>'groups')::int from katu_tt_sources where kind = 'exams'`).Scan(&status, &groups); err != nil || status != "ok" || groups != 6 {
		t.Fatalf("source %s %d %v", status, groups, err)
	}
	if got := examRows(t, "06-057-25-04"); len(got) != 2 || got[0] != "2026-12-14 Электротехника и электроника 1,2 site:"+s.srv.URL+"/files/exam.zip" {
		t.Fatalf("%q", got)
	}
	// same link, same date: not downloaded again, rows kept
	st, err = im.Run(ctx, "cli", nil, false)
	if err != nil || st.ExamDownloaded != 0 || s.count("/files/exam.zip") != 1 || examCount(t) != 14 {
		t.Fatalf("second run %+v %v gets %d", st, err, s.count("/files/exam.zip"))
	}
	// a broken archive: the source fails, the rows stay
	s.mu.Lock()
	s.exams = []byte("PK not a zip")
	s.mu.Unlock()
	st, err = im.Run(ctx, "cli", nil, true)
	if err != nil || st.ExamFailed != 1 || examCount(t) != 14 {
		t.Fatalf("broken %+v %v", st, err)
	}
	if err := db.QueryRow(ctx, `select status from katu_tt_sources where kind = 'exams'`).Scan(&status); err != nil || status != "failed" {
		t.Fatalf("status %s %v", status, err)
	}
}

func zipMany(t *testing.T, files ...File) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for _, f := range files {
		w, _ := zw.Create(f.Name)
		_, _ = w.Write(f.Data)
	}
	_ = zw.Close()
	return b.Bytes()
}

func examSourceStats(t *testing.T, kind, ref string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := db.QueryRow(ctx, `select stats from katu_exam_sources where kind = $1 and ref = $2`, kind, ref).Scan(&m); err != nil {
		t.Fatal(err)
	}
	return m
}

// a source of which a workbook could not be read replaces the groups it did read and keeps the others' rows
func TestApplyExamsPartialSourceKeepsUnreadGroups(t *testing.T) {
	testdb.Need(t)
	resetExams(t)
	xls, err := os.ReadFile("testdata/exams.xls")
	if err != nil {
		t.Fatal(err)
	}
	// the first import: two workbooks, the second one with a group of its own
	full := ParseExamFiles([]File{{Name: "a.xls", Data: xls}}, fixNow)
	full.Groups = append(full.Groups, ExamGroup{Code: "07-111-25-01", Lang: "kk", File: "b.xls", Exams: []Exam{
		{Date: examDay("2026-12-16"), Subject: "Ботаника", LessonFrom: 1, LessonTo: 2, Slot: "1,2"}}})
	const url = "https://kazatu.edu.kz/exams.zip"
	if _, err := ApplyExams(ctx, ExamSourceSite, url, "", "sha1", full); err != nil || examCount(t) != 15 {
		t.Fatalf("%v %d", err, examCount(t))
	}
	// the second: the first workbook again, the second one broken
	part := ParseExamFiles([]File{{Name: "a.xls", Data: xls}, {Name: "b.xls", Data: []byte("not a workbook")}}, fixNow)
	if len(part.Partial) != 1 || !strings.Contains(part.Partial[0], "b.xls") {
		t.Fatalf("partial %q", part.Partial)
	}
	st, err := ApplyExams(ctx, ExamSourceSite, url, "", "sha2", part)
	if err != nil || st.Entries != 14 || st.Kept != 1 {
		t.Fatalf("%+v %v", st, err)
	}
	if got := examRows(t, "07-111-25-01"); len(got) != 1 {
		t.Fatalf("the unread workbook's group lost its rows: %q", got)
	}
	if examCount(t) != 15 {
		t.Fatalf("rows %d", examCount(t))
	}
	if p, _ := examSourceStats(t, ExamSourceSite, url)["partial"].([]any); len(p) != 1 {
		t.Fatalf("stats %v", examSourceStats(t, ExamSourceSite, url))
	}
	// a complete source again: the group that is gone from it goes
	if _, err := ApplyExams(ctx, ExamSourceSite, url, "", "sha3", ParseExamFiles([]File{{Name: "a.xls", Data: xls}}, fixNow)); err != nil || examCount(t) != 14 {
		t.Fatalf("%v %d", err, examCount(t))
	}
	// the daily run: an archive with an unreadable workbook is recorded as not ok, and says why
	t.Cleanup(func() {
		_ = db.Tx(ctx, func(tx pgx.Tx) error { _, err := tx.Exec(ctx, `delete from katu_tt_sources`); return err })
	})
	resetExams(t)
	s := newSite(t)
	s.set([]byte("not a zip"), "11.11.2026")
	s.mu.Lock()
	s.exams = zipMany(t, File{Name: "a.xls", Data: xls}, File{Name: "b.xlsx", Data: []byte("PK broken")})
	s.mu.Unlock()
	rst, err := s.importer().Run(ctx, "cli", nil, true)
	if err != nil || rst.ExamFailed != 1 || rst.ExamEntries != 14 {
		t.Fatalf("%+v %v", rst, err)
	}
	var status, why string
	if err := db.QueryRow(ctx, `select status, coalesce(error, '') from katu_tt_sources where kind = 'exams'`).Scan(&status, &why); err != nil ||
		status == "ok" || !strings.Contains(why, "b.xlsx") {
		t.Fatalf("source %s %q %v", status, why, err)
	}
}

// re-reading an unchanged source (the same bytes) does not take groups back from a source imported after it; a changed
// one does
func TestApplyExamsUnchangedSourceKeepsNewerSources(t *testing.T) {
	testdb.Need(t)
	resetExams(t)
	res := loadExamFixture(t, "exams.xls")
	const url = "https://kazatu.edu.kz/exams.zip"
	if _, err := ApplyExams(ctx, ExamSourceSite, url, "", "sha1", res); err != nil {
		t.Fatal(err)
	}
	manual := ExamParseResult{Groups: []ExamGroup{{Code: "06-057-25-01", Lang: "kk", Exams: []Exam{
		{Date: examDay("2026-12-15"), Subject: "Философия", LessonFrom: 3, LessonTo: 4, Slot: "3,4"}}}}}
	if _, err := ApplyExams(ctx, ExamSourceFile, "manual.xlsx", "", "m1", manual); err != nil || examCount(t) != 12 {
		t.Fatalf("%v %d", err, examCount(t))
	}
	st, err := ApplyExams(ctx, ExamSourceSite, url, "", "sha1", res) // a forced re-read, same bytes
	if err != nil || st.Replaced != 0 || st.Entries != 11 {
		t.Fatalf("%+v %v", st, err)
	}
	if got := examRows(t, "06-057-25-01"); len(got) != 1 || !strings.HasSuffix(got[0], "file:manual.xlsx") {
		t.Fatalf("the newer manual import lost: %q", got)
	}
	if examCount(t) != 12 {
		t.Fatalf("rows %d", examCount(t))
	}
	// the site's file changed: it is the newer schedule now
	if st, err := ApplyExams(ctx, ExamSourceSite, url, "", "sha2", res); err != nil || st.Replaced != 1 || examCount(t) != 14 {
		t.Fatalf("%+v %v %d", st, err, examCount(t))
	}
	if got := examRows(t, "06-057-25-01"); len(got) != 3 {
		t.Fatalf("%q", got)
	}
}
