package wabot

import (
	"context"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestOfficialCityPhonesAreNotPersonalButMobilesAre(t *testing.T) {
	for _, ok := range []string{"деканат: 8 (7172) 31-90-10", "приёмная +7 (7172) 709-500", "Алматы 8 727 123 45 67", "Қарағанды 8 (7212) 56-00-00", "сайт kazatu.kz, тел 8-7172-31-90-10"} {
		if outgoingPhone.MatchString(Normalize(ok)) {
			t.Errorf("an official city number must pass the filter: %q", ok)
		}
	}
	for _, bad := range []string{"мой номер 8 701 123 45 67", "+7 (777) 123-45-67", "87051234567", "8 (747) 111-22-33", "+7 707 000 00 00", "8-775-111-2233"} {
		if !outgoingPhone.MatchString(Normalize(bad)) {
			t.Errorf("a mobile number must be caught: %q", bad)
		}
	}
}

func TestAnswerRefusalDoesNotBlameTheUser(t *testing.T) {
	for _, lang := range []string{"kk", "ru", "en"} {
		r := answerRefusal(lang)
		if strings.Contains(r, "Басқаша жазыңыз") || strings.Contains(strings.ToLower(r), "оскорбительный") || strings.Contains(strings.ToLower(r), "abusive") || strings.Contains(r, "Қорлайтын") {
			t.Errorf("%s: the refusal of the bot's own answer accuses the user: %q", lang, r)
		}
	}
	// a model answer that carries a mobile number is withheld with the neutral text; a city number goes through
	t.Setenv("WA_CONTENT_FILTER", "false")
	if _, fail := vetAnswer(context.Background(), "ru", "private", chat.Tone{}, "Деканат: 8 (7172) 31-90-10", false); fail != nil {
		t.Fatalf("an official number was refused: %+v", fail)
	}
	_, fail := vetAnswer(context.Background(), "ru", "private", chat.Tone{}, "Звони мне: 8 701 123 45 67", false)
	if len(fail) != 1 || fail[0].Text != answerRefusal("ru") {
		t.Fatalf("a mobile number must be withheld with the neutral text: %+v", fail)
	}
}

func TestDetectLangKazakhWithoutSpecialLetters(t *testing.T) {
	for _, q := range []string{"реферат жасай аласын ба", "gpa неше боп тур", "эссе жаз казак тилинде", "расписание берши ертенге", "мен сессияга калай дайындалам", "кесте бер", "жасап берш", "салем калайсын"} {
		want := "kk"
		if got := DetectLang(q, "ru"); got != want {
			t.Errorf("%q detected %s with a ru chat, want kk", q, got)
		}
	}
	for _, q := range []string{"привет, как дела", "сделай квиз по физике", "какое расписание на завтра", "покажи мои оценки", "в баре сегодня народ", "объясни мне тему"} {
		if got := DetectLang(q, "kk"); got == "kk" && !strings.Contains(q, "расписание") {
			t.Errorf("%q must not be taken for Kazakh", q)
		}
		if got := DetectLang(q, "ru"); got != "ru" {
			t.Errorf("%q detected %s", q, got)
		}
	}
}

func TestChatTurnsAreServedInArrivalOrder(t *testing.T) {
	q := &turnQueues{slots: map[string]*turnSlot{}}
	var mu sync.Mutex
	var order []int
	first := q.lock(context.Background(), "c")
	var wg sync.WaitGroup
	for i := 1; i <= 5; i++ {
		wg.Add(1)
		ready := make(chan struct{})
		go func(i int) {
			defer wg.Done()
			close(ready)
			release := q.lock(context.Background(), "c")
			mu.Lock()
			order = append(order, i)
			mu.Unlock()
			time.Sleep(5 * time.Millisecond)
			release()
		}(i)
		<-ready
		time.Sleep(15 * time.Millisecond) // arrival order
	}
	first()
	wg.Wait()
	for i, v := range order {
		if v != i+1 {
			t.Fatalf("turns overtook each other: %v", order)
		}
	}
	if len(q.slots) != 0 {
		t.Fatal("the queue leaked a slot")
	}
	// another chat is never blocked
	a := q.lock(context.Background(), "x")
	done := make(chan struct{})
	go func() { q.lock(context.Background(), "y")(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("a turn of another chat was blocked")
	}
	a()
}

func TestStalePendingEventIsClearedAndAnnouncedOnce(t *testing.T) {
	s := env(t, true)
	t.Setenv("WA_AGENT_ENABLED", "true")
	memLimits(t)
	oldPlan := PlanAgent
	PlanAgent = func(context.Context, chat.WAAgentInput) (chat.WAAgentPlan, error) {
		return chat.WAAgentPlan{Lang: "kk", Reply: "Сәлем!"}, nil
	}
	t.Cleanup(func() { PlanAgent = oldPlan })
	who := nextChat(false)
	key := s.HashHex("chat", who)
	th := agentThread{}
	th.reserve("lost-1")
	th.Events[0].At = time.Now().Add(-10 * time.Minute)
	th.reserve("fresh-2") // still running: not stale
	if err := saveAgentThread(context.Background(), s, key, &th); err != nil {
		t.Fatal(err)
	}
	out := Handle(context.Background(), s, Incoming{ID: "now-1", Chat: who, Text: "сәлем"})
	if len(out) != 2 || !strings.Contains(out[0].Text, "жауап бере алмай қалдым") || out[1].Text != "Сәлем!" {
		t.Fatalf("the lost message must be announced, then answered: %+v", out)
	}
	got, _ := loadAgentThread(context.Background(), s, key)
	for _, e := range got.Events {
		if e.ID == "lost-1" && e.Pending {
			t.Fatal("the stale mark was kept")
		}
		if e.ID == "fresh-2" && !e.Pending {
			t.Fatal("a fresh pending event must not be cleared")
		}
	}
	out = Handle(context.Background(), s, Incoming{ID: "now-2", Chat: who, Text: "екінші"})
	if len(out) != 1 {
		t.Fatalf("the announcement must come once: %+v", out)
	}
}

func TestPlainAnswerDoesNotLeaveAPendingEvent(t *testing.T) {
	s := env(t, true)
	t.Setenv("WA_AGENT_ENABLED", "true")
	memLimits(t)
	oldPlan := PlanAgent
	PlanAgent = func(ctx context.Context, in chat.WAAgentInput) (chat.WAAgentPlan, error) {
		// at this moment the model call is "running": nothing may be reserved yet
		th, _ := loadAgentThread(ctx, s, s.HashHex("chat", currentChat), 0)
		for _, e := range th.Events {
			if e.Pending {
				t.Error("an event was reserved during a plain model call")
			}
		}
		return chat.WAAgentPlan{Lang: "kk", Actions: []chat.WAAction{{Kind: "chat", Request: in.Text}}}, nil
	}
	t.Cleanup(func() { PlanAgent = oldPlan })
	ai := useAI(t)
	ai.answer = "Жауап."
	currentChat = nextChat(false)
	Handle(context.Background(), s, Incoming{ID: "plain-1", Chat: currentChat, Text: "грант деген не"})
}

var currentChat string
