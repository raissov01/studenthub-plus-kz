package wabot

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// a group with two subgroups and long cells (shaped like 04-050-24-08): every exam of every subgroup is in the replies,
// one reply per subgroup at least, none above the limit, none cut with «…»
func subgroupExams() []examEntry {
	long := "ауызша билет (тыңдау, сөйлеу, оқу, жазу), Platonus жүйесінде тест, кейс-тапсырмалар және жоба қорғау"
	var es []examEntry
	add := func(code, day, subject, slot, room, teacher string) {
		es = append(es, examEntry{Code: code, Lang: "ru", Date: examDate(day), Subject: subject, Slot: slot, Room: room,
			Teacher: teacher, Format: long, Year: 2026, Term: 1})
	}
	for i, d := range []string{"2026-12-01", "2026-12-03", "2026-12-08", "2026-12-14", "2026-12-17", "2026-12-21", "2026-12-23", "2026-12-24"} {
		add("04-050-24-08 а", d, fmt.Sprintf("Математическая биология и биоинформатика %d", i+1), "3,4", "8204, 8301", "Сапарова А.Б., Әлиев Н.Т., Кенжеева Г.Н.")
	}
	for i, d := range []string{"2026-12-02", "2026-12-04", "2026-12-09", "2026-12-15", "2026-12-17", "2026-12-22", "2026-12-23", "2026-12-25"} {
		add("04-050-24-08 б", d, fmt.Sprintf("Общая зоология беспозвоночных и позвоночных %d", i+1), "1,2", "8146, 8120", "Жұматов Е.М., Тасова Е.Б., Бекова А.Б.")
	}
	raw := "Шет тілі Емтихан 6-7 сабақ,2-3 сабақ оқытушы Әріпова А.Ә., Қайырова Ж.М. 8124,8139 ауд жазбаша билет ( тыңдау ,сөйлеу, оқу, жазу) " + strings.Repeat("қосымша мәлімет ", 18)
	es = append(es, examEntry{Code: "04-050-24-08 б", Lang: "ru", Date: examDate("2026-12-18"), Subject: "Шет тілі", Raw: raw, ShowRaw: true, Year: 2026, Term: 1})
	// a split cell: two exams of one subject on one day
	es = append(es, examEntry{Code: "04-050-24-08 а", Lang: "ru", Date: examDate("2026-12-01"), Subject: "Математическая биология и биоинформатика 1", Slot: "5,6", Room: "2608", Year: 2026, Term: 1})
	return es
}

func TestExamRepliesNeverDropAnExam(t *testing.T) {
	es := subgroupExams()
	for _, lang := range []string{"kk", "ru", "en"} {
		for _, today := range []string{"2026-12-10", "2026-12-28", "2026-11-20"} {
			msgs := formatGroupExams(lang, "04-050-24-08", es, examDate(today))
			all := strings.Join(msgs, "\n\n")
			for _, m := range msgs {
				if n := utf8.RuneCountInString(m); n > examMaxReply {
					t.Fatalf("%s %s: a reply of %d characters", lang, today, n)
				}
				if strings.HasSuffix(strings.TrimSpace(m), "…") {
					t.Fatalf("%s %s: a reply cut: %q", lang, today, m[len(m)-80:])
				}
			}
			// one reply (or more) per subgroup, each starting with its code
			var codesSeen []string
			for _, m := range msgs {
				if strings.HasPrefix(m, "🎓 *04-050-24-08 ") {
					codesSeen = append(codesSeen, strings.SplitN(strings.TrimPrefix(m, "🎓 *"), " · ", 2)[0])
				}
			}
			if strings.Join(codesSeen, "|") != "04-050-24-08 а|04-050-24-08 б" {
				t.Fatalf("%s %s: subgroup replies %q", lang, today, codesSeen)
			}
			for _, e := range es {
				d := e.Date.Format("02.01")
				if !strings.Contains(all, d) || !strings.Contains(all, e.Subject) {
					t.Fatalf("%s %s: %s %s missing", lang, today, d, e.Subject)
				}
			}
			if today != "2026-12-28" && !strings.Contains(all, strings.TrimSpace(es[16].Raw)) {
				t.Fatalf("%s: the whole cell is not shown", lang)
			}
			// upcoming before past within a subgroup
			if today == "2026-12-10" {
				first := msgs[0]
				if !strings.Contains(first, "*14.12") {
					t.Fatalf("%s: the first reply does not start with the upcoming exams: %s", lang, first)
				}
			}
		}
	}
}

// a split exam (two lessons of one subject on one day) is one line in the past list
func TestExamPastListCollapsesASplitExam(t *testing.T) {
	es := []examEntry{
		{Code: "01-051-26-11", Date: examDate("2026-12-17"), Subject: "Шетел тілі", Slot: "1,2", Year: 2026, Term: 1},
		{Code: "01-051-26-11", Date: examDate("2026-12-17"), Subject: "Шетел тілі", Slot: "3,4", Year: 2026, Term: 1},
		{Code: "01-051-26-11", Date: examDate("2026-12-21"), Subject: "Тарих", Slot: "1,2", Year: 2026, Term: 1},
	}
	got := strings.Join(formatGroupExams("kk", "01-051-26-11", es, examDate("2026-12-28")), "\n\n")
	if strings.Count(got, "17.12 — Шетел тілі") != 1 {
		t.Fatalf("%s", got)
	}
	// still both when they are upcoming (different lessons)
	got = strings.Join(formatGroupExams("kk", "01-051-26-11", es, examDate("2026-12-10")), "\n\n")
	if !strings.Contains(got, "🕐 08:00–09:50") || !strings.Contains(got, "🕐 10:00–11:50") {
		t.Fatalf("%s", got)
	}
}

// from the database: one Reply per subgroup, all of them sent
func TestExamFromDBRepliesPerSubgroup(t *testing.T) {
	es := subgroupExams()
	var a, b []examEntry
	for _, e := range es {
		if strings.HasSuffix(e.Code, "а") {
			a = append(a, e)
		} else {
			b = append(b, e)
		}
	}
	seedExams(t, "04-050-24-08 а", "ru", a...)
	seedExams(t, "04-050-24-08 б", "ru", b...)
	fixClock(t, "2026-12-10")
	r, answer, ok := examFromDB(context.Background(), "04-050-24-08", "kk")
	if !ok || len(r) < 2 {
		t.Fatalf("%d replies", len(r))
	}
	for _, x := range r {
		if utf8.RuneCountInString(x.Text) > examMaxReply || strings.HasSuffix(x.Text, "…") {
			t.Fatalf("%q", x.Text)
		}
	}
	if !strings.Contains(answer, "25.12") || !strings.Contains(answer, "24.12") {
		t.Fatalf("answer %s", answer)
	}
	_ = time.Now
}

// a usual session (two weeks, ten exams with every detail) is one message
func TestExamScheduleOfTwoWeeksIsOneMessage(t *testing.T) {
	var es []examEntry
	for i, d := range []string{"2026-12-14", "2026-12-15", "2026-12-16", "2026-12-17", "2026-12-18", "2026-12-21", "2026-12-22", "2026-12-23", "2026-12-24", "2026-12-25"} {
		es = append(es, examEntry{Code: "06-057-25-11", Date: examDate(d), Subject: fmt.Sprintf("Ақпараттық-коммуникациялық технологиялар және бағдарламалау негіздері %d", i+1),
			Slot: "1,2", Room: "2408, 2501", Teacher: "Сапарова А.Б., Әлиев Н.Т., Кенжеева Г.Н.", Format: "Platonus жүйесінде тест, ауызша билет", Year: 2026, Term: 1})
	}
	msgs := formatGroupExams("kk", "06-057-25-11", es, examDate("2026-12-04"))
	if len(msgs) != 1 || !strings.Contains(msgs[0], "🗓 *1-апта*") || !strings.Contains(msgs[0], "🗓 *2-апта*") {
		t.Fatalf("%d messages (%d characters in the first)", len(msgs), utf8.RuneCountInString(msgs[0]))
	}
}
