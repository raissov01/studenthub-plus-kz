package katutt

import (
	"strings"
	"testing"
	"time"
)

// One cell may hold two exams (two subgroups at two times, or two subjects on one day): each gets its own lesson
// numbers, rooms and teachers. The names are invented; the cell layouts are the real ones.
func TestParseExamCellsSplitsSeveralExams(t *testing.T) {
	type ex struct{ subject, slot, room, teacher, format string }
	cases := []struct {
		name string
		in   string
		want []ex
		raw  bool // one entry that is shown as the whole cell
	}{
		{"two subgroups, Russian, shared format at the end",
			"Иностранный язык   Экзамен   3,4-занятие  преподаватель   Ахметова А.Г., 2610   Экзамен  1,2-занятие  преподаватель  Борисова С.М.  2608  устный  билет (аудирование, говорение, чтение)",
			[]ex{{"Иностранный язык", "3,4", "2610", "Ахметова А.Г.", "устный билет (аудирование, говорение, чтение)"},
				{"Иностранный язык", "1,2", "2608", "Борисова С.М.", "устный билет (аудирование, говорение, чтение)"}}, false},
		{"two subgroups, two teachers in the first",
			"Шетел тілі Емтихан 7,8-сабақ  оқытушы Бекова А.Б.,7401    аға оқытушы    Тасова Е.Б,  2610           Емтихан  5,6-сабақ  аға оқытушы  Нұрова А.Е.2608    ауызша   билет (тыңдау, сөйлеу, оқу, жазу)",
			[]ex{{"Шетел тілі", "7,8", "7401, 2610", "Бекова А.Б., Тасова Е.Б.", "ауызша билет (тыңдау, сөйлеу, оқу, жазу)"},
				{"Шетел тілі", "5,6", "2608", "Нұрова А.Е.", "ауызша билет (тыңдау, сөйлеу, оқу, жазу)"}}, false},
		{"format and teacher per subgroup, padded lines",
			"Шетел тілі                                    Емтихан 5,6 сабақ ауызша билет ( тыңдау, сөйлеу, оқу, жазу)                  Қасенова З.Б.  ауд.2605                       Емтихан 3,4 сабақ ауызша билет ( тыңдау, сөйлеу, оқу, жазу)              Сәкенова А.Р. ауд.2610      ",
			[]ex{{"Шетел тілі", "5,6", "2605", "Қасенова З.Б.", "ауызша билет (тыңдау, сөйлеу, оқу, жазу)"},
				{"Шетел тілі", "3,4", "2610", "Сәкенова А.Р.", "ауызша билет (тыңдау, сөйлеу, оқу, жазу)"}}, false},
		{"two subjects on two lines",
			"Мал азықтандыру\nЕмтихан 2 сабақ оқытушы Ахметов А.Н. 8204 ауд Құрылымдалған ауызша билет\nПатологиялық физиология\nЕмтихан 6-7 сабақ оқытушы Серікова Г.К. 8301ауд практикалық жазбаша билет",
			[]ex{{"Мал азықтандыру", "2", "8204", "Ахметов А.Н.", "Құрылымдалған ауызша билет"},
				{"Патологиялық физиология", "6,7", "8301", "Серікова Г.К.", "практикалық жазбаша билет"}}, false},
		{"two subjects, the second on the marker's line",
			"Философия Емтихан 1,2-сабақ 2408\nТарих Емтихан 5,6-сабақ 2409",
			[]ex{{"Философия", "1,2", "2408", "", ""}, {"Тарих", "5,6", "2409", "", ""}}, false},
		{"two subjects, padded",
			"Жүктану                                Емтихан 3,4 сабақ (Есеп шығару)                    т.ғ.к.  Қарабаев Н.К.  ауд.4305                          Шетел тілі                          Емтихан 1,2 сабақ ауызша билет",
			[]ex{{"Жүктану", "3,4", "4305", "Қарабаев Н.К.", "Есеп шығару"}, {"Шетел тілі", "1,2", "", "", "ауызша билет"}}, false},
		{"the same lesson twice: one exam with every room and teacher",
			"Шетел тілі Емтихан 3,4-сабақ оқытушы Тұрсынов Н.Т. 5113  оқытушы   Әлиева А.,2610   Емтихан  3,4-сабақ  оқытушы  Кенжеева Г.Н, 2608  ауызша  билет",
			[]ex{{"Шетел тілі", "3,4", "5113, 2610, 2608", "Тұрсынов Н.Т., Әлиева А., Кенжеева Г.Н.", "ауызша билет"}}, false},
		{"two marker words, one lesson",
			"Қазақстан тарихы  Емтихан   Экзамен 4,5,6 занятие   аға оқытушы Ғабитова А.Ж. 2617 (жазбаша)",
			[]ex{{"Қазақстан тарихы", "4,5,6", "2617", "Ғабитова А.Ж.", "жазбаша"}}, false},
		{"a second lesson without its own marker, its room right after it",
			"Химия Емтихан 1,2-сабақ 2408, 5,6-сабақ 2409",
			[]ex{{"Химия", "1,2", "2408", "", ""}, {"Химия", "5,6", "2409", "", ""}}, false},
		{"lessons each with a teacher, one marker",
			"Шет тілі Емтихан 2-3 сабақ оқытушы Сапаров А.Б., 4-5сабақ Жұматов Е.М. 8146,8120 ауд жазбаша билет ( тыңдау ,сөйлеу, оқу, жазу)",
			[]ex{{"Шет тілі", "2,3", "", "Сапаров А.Б.", "жазбаша билет (тыңдау ,сөйлеу, оқу, жазу)"},
				{"Шет тілі", "4,5", "8146, 8120", "Жұматов Е.М.", "жазбаша билет (тыңдау ,сөйлеу, оқу, жазу)"}}, false},
		{"the format before the lessons",
			"Шетел тілі - Емтихан ауызша билет ( тыңдау, сөйлеу, оқу, жазу) 5,6 сабақ, оқытушы Сапарова Г.М. 2711а 7,8 сабақ, оқытушы Оразова Г.О. 2612",
			[]ex{{"Шетел тілі", "5,6", "2711а", "Сапарова Г.М.", "ауызша билет (тыңдау, сөйлеу, оқу, жазу)"},
				{"Шетел тілі", "7,8", "2612", "Оразова Г.О.", "ауызша билет (тыңдау, сөйлеу, оқу, жазу)"}}, false},
		{"two lessons, the teachers listed together: kept whole",
			"Шет тілі Емтихан 6-7 сабақ,2-3 сабақ оқытушы Әріпова А.Ә., Қайырова Ж.М. 8124,8139 ауд жазбаша билет",
			[]ex{{"Шет тілі", "", "", "", ""}}, true},
	}
	for _, c := range cases {
		got, ok, why := parseExamCells(c.in)
		if !ok {
			t.Errorf("%s: not read (%s)", c.name, why)
			continue
		}
		if len(got) != len(c.want) {
			t.Errorf("%s: %d exams, want %d: %+v", c.name, len(got), len(c.want), got)
			continue
		}
		for i, w := range c.want {
			g := got[i]
			if g.Raw != strings.Join(strings.Fields(c.in), " ") {
				t.Errorf("%s #%d: raw %q", c.name, i, g.Raw)
			}
			if g.ShowRaw != c.raw {
				t.Errorf("%s #%d: show raw %v", c.name, i, g.ShowRaw)
			}
			if c.raw {
				if g.Subject != w.subject || g.Slot != "" || g.Room != "" || g.Teacher != "" {
					t.Errorf("%s: a whole-cell entry has details: %+v", c.name, g)
				}
				continue
			}
			if g.Subject != w.subject || g.Slot != w.slot || g.Room != w.room || g.Teacher != w.teacher || g.Format != w.format {
				t.Errorf("%s #%d:\n got  %q %q %q %q %q\n want %q %q %q %q %q", c.name, i, g.Subject, g.Slot, g.Room, g.Teacher, g.Format,
					w.subject, w.slot, w.room, w.teacher, w.format)
			}
		}
	}
}

// the sheet keeps both exams of a two-exam cell for every group under it
func TestParseExamSheetTwoExamsInACell(t *testing.T) {
	gs, rep := ParseExamSheet(examGrid(
		[]string{"ҚазАТУ", "Бекітемін", "x"},
		[]string{"Күні", "01-051-26-11 орыс тобы", "01-051-26-12 орыс тобы"},
		[]string{"Понедельник 14.12.2026",
			"Иностранный язык   Экзамен   3,4-занятие  преподаватель   Ахметова А.Г., 2610   Экзамен  1,2-занятие  преподаватель  Борисова С.М.  2608  устный  билет",
			"Философия Экзамен 1,2-занятие 2409"},
		[]string{"Среда 16.12.2026", "История Экзамен 1,2-занятие 2408", "История Экзамен 1,2-занятие 2408"},
	), ParseOptions{File: "f.xls", AcadStart: 2026})
	if rep.Skipped != "" || len(gs) != 2 {
		t.Fatalf("%+v %+v", rep, gs)
	}
	var got []string
	for _, e := range gs[0].Exams {
		got = append(got, e.Date.Format("02.01")+" "+e.Subject+" "+e.Slot+" "+e.Room+" "+e.Teacher)
	}
	want := []string{"14.12 Иностранный язык 1,2 2608 Борисова С.М.", "14.12 Иностранный язык 3,4 2610 Ахметова А.Г.", "16.12 История 1,2 2408 "}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("%q", got)
	}
}

// a group code written inside an exam cell («тобымен бірге») is not a new table header
func TestExamCodeInsideACell(t *testing.T) {
	hdr := []string{"Күн", "06-057-25-01 қазақ тобы", "06-057-25-02 қазақ тобы", "06-057-25-03 қазақ тобы"}
	gs, rep := ParseExamSheet(examGrid(
		[]string{"ҚазАТУ", "Бекітемін", "x", "y"}, hdr,
		[]string{"Дүйсенбі 14.12.2026", "Философия Емтихан 1,2-сабақ 2408", "Тарих Емтихан 1,2-сабақ 2409", "Химия Емтихан 1 сабақ 2410"},
		[]string{"Сәрсенбі 16.12.2026", "Физика Емтихан 3,4-сабақ 2408 (06-057-25-03 тобымен бірге)", "Алгебра Емтихан 1,2-сабақ 2409", "Биология Емтихан 1 сабақ"},
		[]string{"Жұма 18.12.2026", "Математика Емтихан 1,2-сабақ 2408", "Экология Емтихан 1,2-сабақ 2409", "Геометрия Емтихан 1 сабақ"},
	), ParseOptions{File: "f.xls", AcadStart: 2026})
	if rep.Skipped != "" || len(gs) != 3 {
		t.Fatalf("%+v %+v", rep, gs)
	}
	for _, g := range gs {
		if len(g.Exams) != 3 {
			t.Fatalf("%s: %+v", g.Code, g.Exams)
		}
	}
	if gs[0].Exams[1].Subject != "Физика" || gs[0].Exams[2].Subject != "Математика" {
		t.Fatalf("%+v", gs[0].Exams)
	}
}

// a written year outside the import's academic year is not moved into it: the row is skipped and said so
func TestExamDateOutsideTheAcademicYear(t *testing.T) {
	if _, _, ok := resolveExamDate(-1, 14, 12, 2025, 2026); ok {
		t.Fatal("14.12.2025 without a weekday taken in 2026-2027")
	}
	if _, _, ok := resolveExamDate(-1, 14, 12, 2030, 2026); ok {
		t.Fatal("14.12.2030 taken")
	}
	if d, corr, ok := resolveExamDate(-1, 14, 12, 2026, 2026); !ok || corr || d.Year() != 2026 {
		t.Fatal("14.12.2026 refused")
	}
	// a copied sheet's weekday points to this year: still corrected
	if d, corr, ok := resolveExamDate(0, 14, 12, 2025, 2026); !ok || !corr || !d.Equal(time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("%v %v %v", d, corr, ok)
	}
	head := [][]string{{"ҚазАТУ", "Бекітемін", "x"}, {"Күн", "06-057-25-01 қазақ тобы", "06-057-25-02 қазақ тобы"}}
	gs, rep := ParseExamSheet(examGrid(append(head,
		[]string{"14.12.2025", "Философия Емтихан 1,2-сабақ 2408", ""},
		[]string{"15.12.2025", "Тарих Емтихан 1,2-сабақ 2408", ""})...), ParseOptions{File: "f.xls", AcadStart: 2026})
	if len(gs) != 0 || !strings.Contains(rep.Skipped, "academic year") {
		t.Fatalf("%+v %+v", gs, rep)
	}
	gs, rep = ParseExamSheet(examGrid(append(head,
		[]string{"Дүйсенбі 14.12.2026", "Философия Емтихан 1,2-сабақ 2408", ""},
		[]string{"18.12.2031", "Тарих Емтихан 1,2-сабақ 2408", ""})...), ParseOptions{File: "f.xls", AcadStart: 2026})
	if len(gs) != 1 || len(gs[0].Exams) != 1 || !strings.Contains(strings.Join(rep.Notes, " "), "academic year") {
		t.Fatalf("%+v %+v", gs, rep)
	}
}
