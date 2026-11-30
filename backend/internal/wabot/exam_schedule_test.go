package wabot

import (
	"context"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"strings"
	"testing"
)

func TestPublicExamScheduleAsksGroupWithoutLinking(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	ai := useAI(t)
	ai.answer = "Қазіргі емтихан күнін ресми деректен растау қажет."
	who := nextChat(false)
	got := Handle(context.Background(), s, Incoming{ID: "exam-initial", Chat: who, Text: "Сессия расписаниясы"})
	if len(got) != 1 || !strings.Contains(got[0].Text, "Қай топтың") || strings.Contains(got[0].Text, "7 таңбалы") {
		t.Fatalf("exam request misrouted: %+v", got)
	}
	old := Ask
	t.Cleanup(func() { Ask = old })
	calls := 0
	Ask = func(ctx context.Context, lang, mode, q string, _ chat.Tone, _ func(string) bool) (string, error) {
		calls++
		if !strings.Contains(q, "06-057-25-02") || !strings.Contains(q, "емтихан") || mode != chat.WAPublic {
			t.Fatal("exam group context lost")
		}
		return ai.answer, nil
	}
	got = Handle(context.Background(), s, Incoming{ID: "exam-code", Chat: who, Text: "06-057-25-02"})
	if calls != 1 || len(got) != 1 || strings.Contains(got[0].Text, "байланыстыр") {
		t.Fatal("group-code follow-up lost")
	}
	for _, q := range []string{"Сессия расписаниясы", "Расписание экзаменов", "Емтихан кестесін жібер 06-057-25-02"} {
		if ParseCommand(q) != CmdNone || GroupPersonal(q) || examCalcQuestion(q) {
			t.Errorf("public exams treated as own class schedule: %q", q)
		}
		if cmd, _ := ParseGroupCmd(q); cmd != gtNone {
			t.Errorf("exam request enables daily lessons: %q", q)
		}
	}
	if ParseCommand("Бүгінгі кестем") != CmdToday {
		t.Fatal("own timetable broken")
	}
	if !strings.Contains(chat.WhatsAppPrompt("kk", chat.WAPublic), "old spring/summer") {
		t.Fatal("exam freshness rule missing")
	}
}
