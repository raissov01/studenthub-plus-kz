package wabot

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

// lesson numbers -> the clock span from the first lesson's start to the last one's end (the university's bells)
func TestExamSlotTime(t *testing.T) {
	for slot, want := range map[string]string{
		"1,2":     "08:00–09:50",
		"3,4":     "10:00–11:50",
		"7,8":     "14:00–15:50",
		"9,10":    "16:00–17:50",
		"12,13":   "19:00–20:50",
		"7,8,9":   "14:00–16:50",
		"1,2,3,4": "08:00–11:50",
		"3":       "10:00–10:50",
		" 5, 6 ":  "12:00–13:50",
	} {
		if got, ok := examSlotTime(slot); !ok || got != want {
			t.Fatalf("%q: %q %v, want %q", slot, got, ok, want)
		}
	}
	// not contiguous, out of the table, or not lesson numbers: no time
	for _, slot := range []string{"", "1,2 / 5,6", "1,3", "2,1", "1,1", "13,14", "0,1", "14", "1,2-сабақ", "бірінші", "1,,2", "1,2,"} {
		if got, ok := examSlotTime(slot); ok {
			t.Fatalf("%q: got a time %q", slot, got)
		}
	}
}

func TestExamSlotTextShowsTheTime(t *testing.T) {
	for _, lang := range []string{"kk", "ru", "en"} {
		if got := examSlotText(lang, "7,8"); got != "14:00–15:50" {
			t.Fatalf("%s: %q", lang, got)
		}
		if got := examSlotText(lang, "7,8,9"); got != "14:00–16:50" {
			t.Fatalf("%s: %q", lang, got)
		}
	}
	// the fallback keeps the lesson wording
	for lang, want := range map[string]string{"kk": "1,2 / 5,6-сабақ", "ru": "1,2 / 5,6-занятие", "en": "lessons 1,2 / 5,6"} {
		if got := examSlotText(lang, "1,2 / 5,6"); got != want {
			t.Fatalf("%s: %q", lang, got)
		}
	}
	if got := examSlotText("kk", "14,15"); got != "14,15-сабақ" {
		t.Fatalf("outside the table: %q", got)
	}
	// the line: time only, never the lesson numbers next to it
	e := examEntry{Date: examDate("2026-12-21"), Subject: "Python", Slot: "7,8", Room: "2408", Year: 2026, Term: 1}
	if got := examLine("ru", e); got != "📅 *21.12, понедельник*\n📚 Python\n🕐 14:00–15:50 · 🏫 ауд. 2408" {
		t.Fatalf("%q", got)
	}
	// a whole cell stays as it is
	e = examEntry{Date: examDate("2026-12-17"), Subject: "Химия", Slot: "1,2", Raw: "Химия Емтихан 1,2-сабақ 2408, 5,6-сабақ 2409", ShowRaw: true}
	if got := examLine("kk", e); strings.Contains(got, "08:00") || !strings.HasSuffix(got, "\nХимия Емтихан 1,2-сабақ 2408, 5,6-сабақ 2409") {
		t.Fatalf("%q", got)
	}
}

// the past list stays «date — subject», without times
func TestExamPastListHasNoTimes(t *testing.T) {
	got := strings.Join(formatGroupExams("kk", "06-057-25-11", withCode(winterExams, "06-057-25-11"), examDate("2026-12-16")), "\n\n")
	if !strings.HasSuffix(got, "✅ Өтіп кеткен:\n14.12 — C / C ++ бағдарламалау") {
		t.Fatalf("%s", got)
	}
}

func withCode(es []examEntry, code string) []examEntry {
	out := make([]examEntry, len(es))
	for i, e := range es {
		e.Code = code
		out[i] = e
	}
	return out
}

// the text kept for follow-ups names every upcoming exam with its time, also for a long session (beyond the usual 300
// characters of a tool turn), and the past ones by date and subject
func TestExamHistoryKeepsTheTimes(t *testing.T) {
	var es []examEntry
	for i, d := range []string{"2026-12-14", "2026-12-15", "2026-12-16", "2026-12-17", "2026-12-18", "2026-12-21", "2026-12-22", "2026-12-23", "2026-12-24", "2026-12-25"} {
		es = append(es, examEntry{Code: "06-057-25-11", Date: examDate(d), Subject: fmt.Sprintf("Ақпараттық-коммуникациялық технологиялар %d", i+1),
			Slot: "7,8", Room: "2408, 2501", Teacher: "Сапарова А.Б., Әлиев Н.Т., Кенжеева Г.Н.", Format: "Platonus жүйесінде тест", Year: 2026, Term: 1})
	}
	es[9].Slot = "1,2 / 5,6"
	msgs, hist := formatGroupExamsHistory("kk", "06-057-25-11", es, examDate("2026-12-15"))
	if len(msgs) != 1 || len(hist) != 1 {
		t.Fatalf("%d messages, %d history texts", len(msgs), len(hist))
	}
	h := hist[0]
	for _, want := range []string{"06-057-25-11", "15.12 Ақпараттық-коммуникациялық технологиялар 2 — 14:00–15:50, ауд. 2408, 2501",
		"24.12 Ақпараттық-коммуникациялық технологиялар 9 — 14:00–15:50", "25.12 Ақпараттық-коммуникациялық технологиялар 10 — 1,2 / 5,6-сабақ",
		"14.12 — Ақпараттық-коммуникациялық технологиялар 1"} {
		if !strings.Contains(h, want) {
			t.Fatalf("history lacks %q:\n%s", want, h)
		}
	}
	if strings.Contains(h, "Сапарова") || strings.Contains(h, "📅") {
		t.Fatalf("history is not compact:\n%s", h)
	}
	turn := &v2Turn{}
	r := []Reply{{Text: msgs[0], historyText: h}}
	if got := turn.historyAnswerOf("kk", r); got != h || utf8.RuneCountInString(got) <= 300 {
		t.Fatalf("the turn's history is not the schedule's history text:\n%s", got)
	}
	// another text of the same turn keeps its own 300 (a sticker note after the schedule is not a long text)
	long := strings.Repeat("сөз ", 200)
	got := turn.historyAnswerOf("kk", []Reply{{Text: msgs[0], historyText: h}, {Text: long}})
	if !strings.HasPrefix(got, h+"\n") || utf8.RuneCountInString(got) > utf8.RuneCountInString(h)+1+300 {
		t.Fatalf("the other text was not kept to 300: %d", utf8.RuneCountInString(got))
	}
	// in a group the schedule's history text is not used: the old 300 of the sent text (a code is never reused there)
	group := &v2Turn{group: true}
	if got := group.historyAnswerOf("kk", r); utf8.RuneCountInString(got) > 300 || strings.Contains(got, h) {
		t.Fatalf("group history: %d runes\n%s", utf8.RuneCountInString(got), got)
	}
	// a plain long text reply is still shortened
	if got := turn.historyAnswerOf("kk", []Reply{{Text: strings.Repeat("сөз ", 200)}}); utf8.RuneCountInString(got) > 300 {
		t.Fatalf("%d", utf8.RuneCountInString(got))
	}
	// a voice reply keeps its note (its historyText is not a text reply's)
	if got := turn.historyAnswerOf("kk", []Reply{{Audio: &Audio{}, historyText: "мәтін"}}); got != "(дауыстық жауап жіберілді)" {
		t.Fatalf("voice: %q", got)
	}
}

// private chat: a question about the time with the known code goes through exam_schedule and answers with the times;
// the thread keeps them for the next follow-up
func TestV2PrivateExamTimeFollowUp(t *testing.T) {
	s := v2env(t, true)
	useLiveMemory(t)
	ask := useExamAsk(t)
	fixClock(t, "2026-12-16")
	seedExams(t, "06-057-25-11", "kk", winterExams...)
	who := nextChat(false)
	useModel(t, callStep("exam_schedule", `{"request":"сессия кестесі","code":"06-057-25-11"}`))
	Handle(context.Background(), s, Incoming{ID: "extime-1", Chat: who, Text: "06-057-25-11 сессия кестесі"})
	m := useModel(t, callStep("exam_schedule", `{"request":"философия нешеде?"}`))
	out := Handle(context.Background(), s, Incoming{ID: "extime-2", Chat: who, Text: "философия нешеде?"})
	if len(out) != 1 || !strings.Contains(out[0].Text, "📚 Философия\n🕐 08:00–09:50 · 🏫 ауд. 2501") || len(ask.got()) != 0 {
		t.Fatalf("replies %+v lookups %v", out, ask.got())
	}
	if !strings.Contains(m.allText(0), "17.12 Философия — 08:00–09:50") {
		t.Fatalf("the model's history lacks the shown times:\n%s", m.allText(0))
	}
	th, err := loadAgentThread(context.Background(), s, s.HashHex("chat", who))
	if err != nil || len(th.History) == 0 {
		t.Fatalf("%v", err)
	}
	last, _ := th.History[len(th.History)-1].Content.(string)
	if !strings.Contains(last, "17.12 Философия — 08:00–09:50, ауд. 2501") || !strings.Contains(last, "21.12 Python тілінде программалау — 14:00–15:50") {
		t.Fatalf("thread history: %q", last)
	}
}

// a group: the time question with a code in the message answers with the times
func TestV2GroupExamTimeWithCode(t *testing.T) {
	s := v2env(t, true)
	noCooldown(t)
	mem := useLiveMemory(t)
	useExamAsk(t)
	fixClock(t, "2026-12-16")
	var es []examEntry
	for i, d := range []string{"2026-12-14", "2026-12-17", "2026-12-18", "2026-12-21", "2026-12-22", "2026-12-23", "2026-12-24", "2026-12-25"} {
		es = append(es, examEntry{Date: examDate(d), Subject: fmt.Sprintf("Ақпараттық-коммуникациялық технологиялар %d", i+1), Slot: "7,8", Room: "2408", Year: 2026, Term: 1})
	}
	seedExams(t, "06-057-25-11", "kk", es...)
	useModel(t, callStep("exam_schedule", `{"request":"во сколько экзамен","code":"06-057-25-11"}`))
	out := Handle(context.Background(), s, groupIn(nextChat(true), nextChat(false), "Сива, во сколько экзамен у 06-057-25-11?"))
	if len(out) != 1 || !strings.Contains(out[0].Text, "🕐 14:00–15:50") {
		t.Fatalf("replies %+v", out)
	}
	// what the group remembers stays short: another sender's later question cannot be answered from it
	if len(mem.remember) != 1 {
		t.Fatalf("remembered %v", mem.remember)
	}
	_, answer, _ := strings.Cut(mem.remember[0], "|")
	if n := utf8.RuneCountInString(answer); n > 300 || strings.Contains(answer, "25.12 Ақпараттық") {
		t.Fatalf("a group exam turn remembered %d runes:\n%s", n, answer)
	}
}

func TestExamToolDescriptionMentionsTheTime(t *testing.T) {
	s := v2env(t, true)
	for _, group := range []bool{false, true} {
		e := &v2Turn{s: s, lang: "kk", group: group, dry: true, thread: &agentThread{}}
		found := false
		for _, tl := range e.toolSet(context.Background()) {
			if tl.Tool.Name == "exam_schedule" {
				found = true
				if !strings.Contains(tl.Tool.Description, "what time") {
					t.Fatalf("group=%v: %s", group, tl.Tool.Description)
				}
			}
		}
		if !found {
			t.Fatalf("group=%v: no exam_schedule tool", group)
		}
	}
}
