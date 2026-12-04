package katutt

import (
	"os"
	"strings"
	"testing"
	"time"
)

func examDay(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

func loadExamFixture(t *testing.T, name string) ExamParseResult {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return ParseExamFiles([]File{{Name: name, Data: data}}, fixNow)
}

func findExamGroup(t *testing.T, res ExamParseResult, code string) ExamGroup {
	t.Helper()
	for _, g := range res.Groups {
		if g.Code == code {
			return g
		}
	}
	t.Fatalf("group %s not parsed; have %d groups", code, len(res.Groups))
	return ExamGroup{}
}

// both workbook formats of the same sheets give the same exams
func TestExamWorkbookFixtures(t *testing.T) {
	for _, name := range []string{"exams.xlsx", "exams.xls"} {
		t.Run(name, func(t *testing.T) {
			res := loadExamFixture(t, name)
			if len(res.Files) != 1 {
				t.Fatalf("files %+v", res.Files)
			}
			f := res.Files[0]
			if f.Error != "" || f.Sheets != 5 || f.SheetsSkipped != 2 || f.Groups != 6 || f.Entries != 14 {
				t.Fatalf("report %+v", f)
			}
			skipped := map[string]string{}
			notes := map[string][]string{}
			for _, s := range f.SheetReports {
				skipped[s.Sheet] = s.Skipped
				notes[s.Sheet] = s.Notes
			}
			if !strings.Contains(skipped["жоқ"], "no group codes") || skipped["Лист1"] != "empty sheet" || skipped["2 ИС ПИ қаз 1,2,3"] != "" {
				t.Fatalf("skipped %q", skipped)
			}
			if len(notes["ТЕХ 26-01"]) != 1 || !strings.Contains(notes["ТЕХ 26-01"][0], "year was corrected") {
				t.Fatalf("notes %q", notes["ТЕХ 26-01"])
			}

			g1 := findExamGroup(t, res, "06-057-25-01")
			if g1.Lang != "kk" || g1.Course != 2 || !strings.Contains(g1.Programme, "Бағдарламалық инженерия") ||
				g1.From == nil || !g1.From.Equal(examDay("2026-12-14")) || !g1.To.Equal(examDay("2026-12-25")) {
				t.Fatalf("group meta %+v", g1)
			}
			want := []Exam{
				{Date: examDay("2026-12-14"), Subject: "C / C ++ машиналық - бағытталған бағдарламалау", LessonFrom: 1, LessonTo: 2, Slot: "1,2", Room: "2408", Teacher: "Алтынов Ж.", Format: "Тест"},
				{Date: examDay("2026-12-17"), Subject: "Философия", LessonFrom: 1, LessonTo: 2, Slot: "1,2", Room: "2501", Teacher: "Сапарова С.К.", Format: "Тест"},
				{Date: examDay("2026-12-21"), Subject: "Python тілінде программалау", LessonFrom: 7, LessonTo: 8, Slot: "7,8", Room: "2408", Teacher: "Темірова Р.", Format: "Тест"},
			}
			if len(g1.Exams) != len(want) {
				t.Fatalf("06-057-25-01 exams %+v", g1.Exams)
			}
			for i, w := range want {
				got := g1.Exams[i]
				got.Raw = ""
				if got != w {
					t.Fatalf("exam %d:\n got %+v\nwant %+v", i, got, w)
				}
			}
			// the merged cell (columns 3-4) belongs to both groups; the second line of 21.12 belongs to group 02
			g2, g3 := findExamGroup(t, res, "06-057-25-02"), findExamGroup(t, res, "06-057-25-03")
			if len(g2.Exams) != 3 || g2.Exams[1].Slot != "9,10" || g2.Exams[1].Room != "2520" || g2.Exams[2].Slot != "1,2" || !g2.Exams[2].Date.Equal(examDay("2026-12-21")) {
				t.Fatalf("06-057-25-02 %+v", g2.Exams)
			}
			if len(g3.Exams) != 2 || g3.Exams[1].Subject != "Философия" || g3.Exams[1].Slot != "9,10" {
				t.Fatalf("merged cell for 06-057-25-03: %+v", g3.Exams)
			}
			if e := g3.Exams[0]; e.Subject != "Дискретті математика" || e.Room != "3213а" || e.Teacher != "Беркінов А.Б." || e.Format != "Platonus" {
				t.Fatalf("multi-line cell %+v", e)
			}
			// the Russian sheet
			g4 := findExamGroup(t, res, "06-057-25-04")
			if g4.Lang != "ru" || len(g4.Exams) != 2 {
				t.Fatalf("russian %+v", g4)
			}
			if e := g4.Exams[1]; e.Subject != "Иностранный язык" || e.Slot != "3,4" || e.Room != "7408, 2605" ||
				e.Teacher != "Лесова К.Н., Морозова Г.К." || e.Format != "устный билет (аудирование, говорение, чтение)" {
				t.Fatalf("russian cell %+v", e)
			}
			// last year's dates: corrected by the weekday; «23.12.23» -> the academic year's
			t1 := findExamGroup(t, res, "02-183-26-01")
			if len(t1.Exams) != 2 || !t1.Exams[0].Date.Equal(examDay("2026-12-14")) || !t1.Exams[1].Date.Equal(examDay("2026-12-23")) {
				t.Fatalf("corrected dates %+v", t1.Exams)
			}
			if e := t1.Exams[1]; e.Teacher != "Ұсенов М.М., Қайрат А." || e.Room != "4402" || e.Format != "портфолио" {
				t.Fatalf("two teachers %+v", e)
			}
			t2 := findExamGroup(t, res, "02-183-26-02")
			if e := t2.Exams[1]; e.Subject != "Жоғары математика 1" || e.Teacher != "Тасов М.Ш." || e.Format != "" || e.Room != "4301" {
				t.Fatalf("degree abbreviation %+v", e)
			}
		})
	}
}

// a text cell with a date number format is read as its text (grate formats an error message instead)
func TestReadExamWorkbookDateFormattedText(t *testing.T) {
	for _, name := range []string{"exams.xlsx", "exams.xls"} {
		data, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		sheets, err := ReadExamWorkbook(name, data)
		if err != nil {
			t.Fatal(err)
		}
		if got := cell(sheets[0].Rows, 14, 0); got != "Сәрсенбі 16.12.2026" {
			t.Fatalf("%s: %q", name, got)
		}
		// the merged exam cell is repeated into the next group's column, the merged date cell into the next row
		if cell(sheets[0].Rows, 15, 3) != cell(sheets[0].Rows, 15, 2) || cell(sheets[0].Rows, 17, 0) != cell(sheets[0].Rows, 16, 0) {
			t.Fatalf("%s: merged cells not filled: %q", name, sheets[0].Rows[15])
		}
	}
}

func TestExamDayCell(t *testing.T) {
	cases := []struct {
		in            string
		wd, d, m, y   int
		ok            bool
		resolved      string
		corrected, rk bool
	}{
		{"Дүйсенбі   14.12.2026", 0, 14, 12, 2026, true, "2026-12-14", false, true},
		{"  Жұма                                                          18.12.26", 4, 18, 12, 2026, true, "2026-12-18", false, true},
		{"Сейсенбі  15.12.2", 1, 15, 12, 0, true, "2026-12-15", false, true},
		{"Понедельник  21.12.2026", 0, 21, 12, 2026, true, "2026-12-21", false, true},
		{"Дүйсенбі   14.12.2025", 0, 14, 12, 2025, true, "2026-12-14", true, true},
		{"Сәрсенбі  23.12.23", 2, 23, 12, 2023, true, "2026-12-23", true, true},
		{"Жұма 17.12.2026", 4, 17, 12, 2026, true, "", false, false}, // 17.12.2026 is a Thursday, no year fixes it
		{"14.12", -1, 0, 0, 0, false, "", false, false},
		{"Емтихан кестесі 14.12.2026 - 25.12.2026 жж. Бизнес және цифрлық технологиялар институты", -1, 0, 0, 0, false, "", false, false},
		{"Күн", -1, 0, 0, 0, false, "", false, false},
	}
	for _, c := range cases {
		wd, d, m, y, ok := examDayCell(c.in)
		if ok != c.ok || (ok && (wd != c.wd || d != c.d || m != c.m || y != c.y)) {
			t.Fatalf("%q: %d %d %d %d %v", c.in, wd, d, m, y, ok)
		}
		if !ok {
			continue
		}
		got, corr, rok := resolveExamDate(wd, d, m, y, 2026)
		if rok != c.rk || (rok && (got.Format("2006-01-02") != c.resolved || corr != c.corrected)) {
			t.Fatalf("%q resolved %v %v %v", c.in, got, corr, rok)
		}
	}
}

func TestParseExamCell(t *testing.T) {
	cases := []struct {
		in   string
		want Exam
		ok   bool
	}{
		{"Биоорганикалық химия\nЕмтихан 1-2 сабақ оқытушы Жанова  2314 ауд  жазбаша билет",
			Exam{Subject: "Биоорганикалық химия", LessonFrom: 1, LessonTo: 2, Slot: "1,2", Room: "2314", Teacher: "Жанова", Format: "жазбаша билет"}, true},
		{"Мал шаруашылығы \nЕмтихан 7-8 сабақ оқытушы Сұлтанов, 2604тест Platonus",
			Exam{Subject: "Мал шаруашылығы", LessonFrom: 7, LessonTo: 8, Slot: "7,8", Room: "2604", Teacher: "Сұлтанов", Format: "тест Platonus"}, true},
		{"Қазахстан тарихы \nМемлекеттік Емтихан 4-5-6 сабақ оқытушы Әбенов М.О. 2606 ауд жазбаша билет",
			Exam{Subject: "Қазахстан тарихы", LessonFrom: 4, LessonTo: 6, Slot: "4,5,6", Room: "2606", Teacher: "Әбенов М.О.", Format: "жазбаша билет"}, true},
		{"Inorganic and Organic Chemistry  Ekzamen 5,6- zanyatiye  senior lecturer  Бекова А.Б. 2302а(pis'menno)",
			Exam{Subject: "Inorganic and Organic Chemistry", LessonFrom: 5, LessonTo: 6, Slot: "5,6", Room: "2302а", Teacher: "Бекова А.Б.", Format: "pis'menno"}, true},
		// the teacher before the marker
		{"Сурет II доцент,аға оқытушы Байжанов.М.С., Әсенов А.М. Емтихан 1 сабақ (проектно - творческий экзамен)",
			Exam{Subject: "Сурет II", LessonFrom: 1, LessonTo: 1, Slot: "1", Teacher: "Байжанов М.С., Әсенов А.М.", Format: "проектно - творческий экзамен"}, true},
		// typos in the lesson word and separators
		{"Агрохимия Экзамен 3,4--занятие ст.преподаватель Байжанова Э.М. 5116(письменно)",
			Exam{Subject: "Агрохимия", LessonFrom: 3, LessonTo: 4, Slot: "3,4", Room: "5116", Teacher: "Байжанова Э.М.", Format: "письменно"}, true},
		{"Адам экологиясы Емтихан 2-саабақ аға оқытушы Бөрібекова Г.Т. 7410 (Кейс-метод)",
			Exam{Subject: "Адам экологиясы", LessonFrom: 2, LessonTo: 2, Slot: "2", Room: "7410", Teacher: "Бөрібекова Г.Т.", Format: "Кейс-метод"}, true},
		{"Экономика, құқық және инновациялық кәсіпкерлік Емтихан 6-7 сабақ 8318 Platonus",
			Exam{Subject: "Экономика, құқық және инновациялық кәсіпкерлік", LessonFrom: 6, LessonTo: 7, Slot: "6,7", Room: "8318", Format: "Platonus"}, true},
		{"Емтихан кестесі 14.12.2026 - 25.12.2026", Exam{}, false},
		{"АСД Тіркеуші кеңсесінің аға менеджері _______________ И.Т. Тестова", Exam{}, false},
		{"- Емтихан 1,2-сабақ", Exam{}, false},
	}
	for _, c := range cases {
		got, ok, _ := parseExamCell(c.in)
		got.Raw = ""
		if ok != c.ok || (ok && got != c.want) {
			t.Fatalf("%q:\n got %+v %v\nwant %+v", c.in, got, ok, c.want)
		}
	}
}

func examGrid(rows ...[]string) Sheet { return Sheet{Name: "s", Rows: rows} }

func TestExamSheetSkipReasons(t *testing.T) {
	o := ParseOptions{File: "f.xls", AcadStart: 2026}
	head := [][]string{{"С.Сейфуллин атындағы Қазақ агротехникалық зерттеу университеті"}, {"Емтихан кестесі 14.12.2026 - 25.12.2026"},
		{"x", "y"}, {"Күн", "06-057-25-01 қазақ тобы", "06-057-25-02 қазақ тобы"}}
	// every date contradicts its weekday
	bad := append(append([][]string{}, head...),
		[]string{"Жұма 14.12.2026", "Философия - Емтихан 1,2-сабақ", ""},
		[]string{"Дүйсенбі 17.12.2026", "Тарих Емтихан 3,4-сабақ", ""})
	if gs, rep := ParseExamSheet(examGrid(bad...), o); len(gs) != 0 || !strings.Contains(rep.Skipped, "dates could not be recognised") {
		t.Fatalf("bad dates: %+v %+v", gs, rep)
	}
	// dates and codes but no exam in any cell
	none := append(append([][]string{}, head...),
		[]string{"Дүйсенбі 14.12.2026", "кеңес беру", ""},
		[]string{"Бейсенбі 17.12.2026", "", ""})
	if gs, rep := ParseExamSheet(examGrid(none...), o); len(gs) != 0 || !strings.Contains(rep.Skipped, "no exams found") || !strings.Contains(rep.Skipped, "кеңес беру") {
		t.Fatalf("no exams: %+v %+v", gs, rep)
	}
	// no date column at all (a lesson timetable or a notes sheet)
	nodates := append(append([][]string{}, head...), []string{"Дүйсенбі", "8:00-8:50", "Философия"}, []string{"", "9:00-9:50", "Тарих"},
		[]string{"a", "b", "c"}, []string{"d", "e", "f"})
	if gs, rep := ParseExamSheet(examGrid(nodates...), o); len(gs) != 0 || !strings.Contains(rep.Skipped, "no exam dates") {
		t.Fatalf("no dates: %+v %+v", gs, rep)
	}
	// one bad date among good ones: that row is skipped and reported, the rest is read
	mixed := append(append([][]string{}, head...),
		[]string{"Дүйсенбі 14.12.2026", "Философия - Емтихан 1,2-сабақ", "Философия - Емтихан 3,4-сабақ"},
		[]string{"Жұма 17.12.2026", "Тарих Емтихан 3,4-сабақ", ""})
	gs, rep := ParseExamSheet(examGrid(mixed...), o)
	if len(gs) != 2 || rep.Entries != 2 || len(rep.Notes) != 1 || !strings.Contains(rep.Notes[0], "does not fall on its weekday") {
		t.Fatalf("mixed: %+v %+v", gs, rep)
	}
}

// a code typed with the wrong admission year in another course's sheet loses to the sheet of its own cohort
func TestMergeExamGroupsOddCode(t *testing.T) {
	d := examDay("2026-12-14")
	own := ExamGroup{Code: "02-068-25-32", Sheet: "2 ТПП", Exams: []Exam{{Date: d, Subject: "Химия", Slot: "1,2"}}}
	typo := ExamGroup{Code: "02-068-25-32", Sheet: "1 ТПП", Odd: true, Exams: []Exam{{Date: d, Subject: "Математика", Slot: "7,8"}}}
	for _, order := range [][]ExamGroup{{own, typo}, {typo, own}} {
		gs, notes := mergeExamGroups(order)
		if len(gs) != 1 || len(gs[0].Exams) != 1 || gs[0].Exams[0].Subject != "Химия" || len(notes) != 1 || !strings.Contains(notes[0], "dropped") {
			t.Fatalf("%+v %q", gs, notes)
		}
	}
	// two ordinary sheets with the same code: the union, the clash reported
	a := ExamGroup{Code: "06-057-25-01", Sheet: "a", Exams: []Exam{{Date: d, Subject: "Химия", Slot: "1,2"}}}
	b := ExamGroup{Code: "06-057-25-01", Sheet: "b", Exams: []Exam{{Date: d, Subject: "Химия", Slot: "1,2"}, {Date: d, Subject: "Химия", Slot: "3,4"}}}
	gs, notes := mergeExamGroups([]ExamGroup{a, b})
	if len(gs) != 1 || len(gs[0].Exams) != 2 || len(notes) != 2 {
		t.Fatalf("%+v %q", gs, notes)
	}
	// oddCodes: one of four codes in a row has another admission year
	cols := map[int][]codeHit{1: {{code: "02-068-26-31"}}, 2: {{code: "02-068-25-32"}}, 3: {{code: "02-068-26-33"}}}
	if odd := oddCodes(cols); !odd["02-068-25-32"] || len(odd) != 1 {
		t.Fatalf("%v", odd)
	}
}

func TestExamPeriod(t *testing.T) {
	for in, want := range map[string][2]int{"2026-12-14": {2026, 1}, "2027-01-20": {2026, 1}, "2027-05-25": {2026, 2}, "2027-08-20": {2027, 1}} {
		y, tm := ExamPeriod(examDay(in))
		if y != want[0] || tm != want[1] {
			t.Fatalf("%s: %d %d", in, y, tm)
		}
	}
}
