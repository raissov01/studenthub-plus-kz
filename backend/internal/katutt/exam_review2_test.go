package katutt

import (
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

// day cells typed as Excel dates are read as dates; a sheet with codes and exam cells but no day column is broken
func TestExamTypedDateCells(t *testing.T) {
	for _, name := range []string{"exam_dates.xlsx", "exam_dates.xls"} {
		t.Run(name, func(t *testing.T) {
			res := loadExamFixture(t, name)
			if len(res.Groups) != 2 {
				t.Fatalf("%+v", res.Files)
			}
			var days []string
			for _, e := range res.Groups[0].Exams {
				days = append(days, e.Date.Format("02.01.2006")+" "+e.Subject)
			}
			if strings.Join(days, "|") != "14.12.2026 Ботаника|16.12.2026 Химия|18.12.2026 Тарих" {
				t.Fatalf("%q", days)
			}
			if len(res.Partial) != 1 || !strings.Contains(res.Partial[0], "күнсіз") || !strings.Contains(res.Partial[0], reasonCodesNoDates) {
				t.Fatalf("partial %q", res.Partial)
			}
		})
	}
}

// only a workbook that could not be read makes an archive partial, whatever the other entries are called
func TestExamArchiveSkippedEntriesAreNoPartial(t *testing.T) {
	xls, err := os.ReadFile("testdata/exams.xls")
	if err != nil {
		t.Fatal(err)
	}
	res, err := ParseExamArchive(zipMany(t, File{Name: "2 курс.xls", Data: xls}, File{Name: "README (1).pdf", Data: []byte("%PDF")},
		File{Name: "~$2 курс.xls", Data: []byte("lock")}), fixNow)
	if err != nil || len(res.Partial) != 0 || len(res.Skipped) != 2 || len(res.Groups) != 6 {
		t.Fatalf("%v partial %q skipped %q", err, res.Partial, res.Skipped)
	}
}

// last year's sheet left in an archive is stale (skipped, noted), not a broken part
func TestExamLastYearSheetIsNotBroken(t *testing.T) {
	_, rep := ParseExamSheet(examGrid([]string{"ҚазАТУ", "Бекітемін", "x"}, []string{"Күн", "06-057-25-01 қазақ тобы", "06-057-25-02 қазақ тобы"},
		[]string{"Дүйсенбі 15.12.2025", "Философия Емтихан 1,2-сабақ 2408", ""},
		[]string{"Сейсенбі 16.12.2025", "Тарих Емтихан 1,2-сабақ 2408", ""}), ParseOptions{File: "f.xls", AcadStart: 2026})
	if !strings.Contains(rep.Skipped, "outside the academic year") || brokenSheet(rep.Skipped) {
		t.Fatalf("%+v", rep)
	}
	if !brokenSheet(reasonBadDates+" (2 day rows…)") || !brokenSheet(reasonNoExams) || !brokenSheet(reasonCodesNoDates) {
		t.Fatal("broken reasons")
	}
}

// after a partial archive the stored hash is cleared: the archive that was ok before is read again when it returns
func TestExamPartialArchiveClearsTheHash(t *testing.T) {
	testdb.Need(t)
	resetExams(t)
	t.Cleanup(func() {
		_ = db.Tx(ctx, func(tx pgx.Tx) error { _, err := tx.Exec(ctx, `delete from katu_tt_sources`); return err })
	})
	xls, err := os.ReadFile("testdata/exams.xls")
	if err != nil {
		t.Fatal(err)
	}
	other, err := os.ReadFile("testdata/exam_dates.xls")
	if err != nil {
		t.Fatal(err)
	}
	s := newSite(t)
	s.set([]byte("not a zip"), "11.11.2026")
	good := zipOne(t, "2 курс.xls", xls)
	setExams := func(b []byte) {
		s.mu.Lock()
		s.exams = b
		s.mu.Unlock()
	}
	setExams(good)
	im := s.importer()
	if _, err := im.Run(ctx, "cli", nil, true); err != nil || examCount(t) != 14 {
		t.Fatalf("%v %d", err, examCount(t))
	}
	setExams(zipMany(t, File{Name: "b.xls", Data: other}, File{Name: "c.xlsx", Data: []byte("PK broken")}))
	if _, err := im.Run(ctx, "cli", nil, true); err != nil || len(examRows(t, "07-111-25-01")) != 3 {
		t.Fatalf("partial run %v %q", err, examRows(t, "07-111-25-01"))
	}
	var sha *string
	if err := db.QueryRow(ctx, `select sha256 from katu_tt_sources where kind = 'exams'`).Scan(&sha); err != nil || sha != nil {
		t.Fatalf("hash kept after a partial import: %v %v", sha, err)
	}
	setExams(good) // the site returns to the first archive
	st, err := im.Run(ctx, "cli", nil, false)
	if err != nil || st.ExamEntries != 14 || len(examRows(t, "07-111-25-01")) != 0 || examCount(t) != 14 {
		t.Fatalf("%+v %v rows %d %q", st, err, examCount(t), examRows(t, "07-111-25-01"))
	}
}

// a code spanning two columns under two headings: the leftmost column decides, every time
func TestExamGroupColumnsReadInOrder(t *testing.T) {
	for i := 0; i < 30; i++ {
		gs, _ := ParseExamSheet(examGrid([]string{"ҚазАТУ", "Бекітемін", "x", "y"},
			[]string{"", "\"Программа А\"", "\"Программа Б\"", "\"Программа В\""},
			[]string{"Күн", "07-111-25-01 тобы", "07-111-25-01 тобы", "07-111-25-02 тобы"},
			[]string{"Дүйсенбі 14.12.2026", "Химия Емтихан 1,2-сабақ 2408", "Химия Емтихан 1,2-сабақ 2408", "Физика Емтихан 1,2-сабақ"},
			[]string{"Сәрсенбі 16.12.2026", "Тарих Емтихан 1,2-сабақ 2409", "Тарих Емтихан 1,2-сабақ 2409", "Физика Емтихан 3,4-сабақ"}),
			ParseOptions{File: "f.xls", AcadStart: 2026})
		if len(gs) != 2 || gs[0].Programme != "\"Программа А\"" {
			t.Fatalf("run %d: %+v", i, gs)
		}
	}
}
