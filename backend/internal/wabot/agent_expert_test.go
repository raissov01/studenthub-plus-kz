package wabot

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func fakeClock(t time.Time) (func() time.Time, func(time.Duration)) {
	var mu sync.Mutex
	return func() time.Time { mu.Lock(); defer mu.Unlock(); return t },
		func(d time.Duration) { mu.Lock(); t = t.Add(d); mu.Unlock() }
}

func TestExpertGuardCaps(t *testing.T) {
	t.Setenv("LLM_EXPERT_DAILY", "3")
	t.Setenv("LLM_EXPERT_DAILY_CHAT", "2")
	now, _ := fakeClock(time.Date(2026, 12, 4, 10, 0, 0, 0, almaty))
	g := newExpertGuard(now)
	if !g.Take("a") || !g.Take("a") {
		t.Fatal("two grants for one chat")
	}
	if g.Room("a") || g.Take("a") {
		t.Fatal("per-chat cap")
	}
	if !g.Room("b") || !g.Take("b") {
		t.Fatal("another chat still has room")
	}
	if g.Room("c") || g.Take("c") {
		t.Fatal("global cap")
	}
}

func TestExpertGuardRoomDoesNotCount(t *testing.T) {
	t.Setenv("LLM_EXPERT_DAILY", "1")
	now, _ := fakeClock(time.Date(2026, 12, 4, 10, 0, 0, 0, almaty))
	g := newExpertGuard(now)
	for i := 0; i < 5; i++ {
		if !g.Room("a") {
			t.Fatal("Room must not consume")
		}
	}
	if !g.Take("a") || g.Take("a") {
		t.Fatal("exactly one grant")
	}
}

func TestExpertGuardZeroSwitchesOff(t *testing.T) {
	now, _ := fakeClock(time.Now())
	for _, env := range []string{"LLM_EXPERT_DAILY", "LLM_EXPERT_DAILY_CHAT"} {
		t.Run(env, func(t *testing.T) {
			t.Setenv(env, "0")
			g := newExpertGuard(now)
			if g.Room("a") || g.Take("a") {
				t.Fatal("0 = off")
			}
		})
	}
}

func TestExpertGuardDefaults(t *testing.T) {
	if g, c := expertDailyCaps(); g != 15 || c != 5 {
		t.Fatalf("%d %d", g, c)
	}
}

func TestExpertGuardAlmatyDayRollover(t *testing.T) {
	t.Setenv("LLM_EXPERT_DAILY", "1")
	t.Setenv("LLM_EXPERT_DAILY_CHAT", "1")
	// 18:30 UTC is 23:30 in Almaty (UTC+5); 19:00 UTC is already the next Almaty day
	now, adv := fakeClock(time.Date(2026, 12, 4, 18, 30, 0, 0, time.UTC))
	g := newExpertGuard(now)
	if !g.Take("a") {
		t.Fatal("first")
	}
	adv(20 * time.Minute)
	if g.Take("a") {
		t.Fatal("23:50 Almaty is still the same day")
	}
	adv(20 * time.Minute)
	if !g.Take("a") {
		t.Fatal("a new Almaty day must reset the counters")
	}
	if len(g.chats) != 1 {
		t.Fatalf("old entries must be dropped: %d", len(g.chats))
	}
}

func TestExpertGuardConcurrent(t *testing.T) {
	t.Setenv("LLM_EXPERT_DAILY", "50")
	t.Setenv("LLM_EXPERT_DAILY_CHAT", "7")
	g := newExpertGuard(time.Now)
	var wg sync.WaitGroup
	var mu sync.Mutex
	granted := 0
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				if g.Take(fmt.Sprint("chat", i%4)) {
					mu.Lock()
					granted++
					mu.Unlock()
				}
				g.Room("x")
			}
		}(i)
	}
	wg.Wait()
	if granted != 28 { // 4 chats x 7
		t.Fatalf("granted %d, want 28", granted)
	}
}

func TestExpertOfferOnlyWhenReadyLiveAndWithinCaps(t *testing.T) {
	old := expertBudget
	t.Cleanup(func() { expertBudget = old })
	now, _ := fakeClock(time.Date(2026, 12, 4, 10, 0, 0, 0, almaty))
	expertBudget = newExpertGuard(now)
	t.Setenv("LLM_EXPERT", "")
	t.Setenv("ANTHROPIC_API_KEY", "k")
	t.Setenv("LLM_EXPERT_DAILY_CHAT", "1")
	e := &v2Turn{in: Incoming{Chat: "chat-1"}}
	if e.expertOffer() != nil {
		t.Fatal("no LLM_EXPERT: nothing is offered")
	}
	t.Setenv("LLM_EXPERT", "anthropic:claude-sonnet-5-5")
	x := e.expertOffer()
	if x == nil || x.Tool.Name != "think_harder" || x.Effort != "medium" || x.Allow == nil {
		t.Fatalf("%+v", x)
	}
	if x.MaxTokens != 4000 || x.ModelTimeout != 75*time.Second || x.ModelBudget != 150*time.Second {
		t.Fatalf("expert bounds: %d %s %s", x.MaxTokens, x.ModelTimeout, x.ModelBudget)
	}
	for _, bad := range []string{"anthropic", "claude", "sonnet", "haiku", "openai", "gpt"} {
		if strings.Contains(strings.ToLower(x.Tool.Description), bad) {
			t.Fatalf("the tool description names the stack: %q", bad)
		}
	}
	if req, _ := x.Tool.Parameters["required"]; req != nil {
		t.Fatal("no required args")
	}
	dry := &v2Turn{in: Incoming{Chat: "chat-1"}, dry: true}
	if dry.expertOffer() != nil {
		t.Fatal("a dry/shadow turn must never get the expert")
	}
	if !x.Allow() {
		t.Fatal("first grant")
	}
	if e.expertOffer() != nil {
		t.Fatal("per-chat cap reached: the tool must not be offered")
	}
	if other := (&v2Turn{in: Incoming{Chat: "chat-2"}}).expertOffer(); other == nil {
		t.Fatal("another chat is unaffected")
	}
	t.Setenv("LLM_EXPERT_EFFORT", "high")
	if o := (&v2Turn{in: Incoming{Chat: "chat-3"}}).expertOffer(); o == nil || o.Effort != "high" {
		t.Fatalf("effort: %+v", o)
	}
}
