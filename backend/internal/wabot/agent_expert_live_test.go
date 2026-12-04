package wabot

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
)

// TestWAAgentExpertHandOverLive runs the real agent loop with the expert hand-over against the real providers: an easy
// message must stay on the cheap model, a hard step-by-step problem must be handed over. Tools are dry-run stubs.
// Billable, so it is opt-in (needs LLM_PLANNER, LLM_EXPERT and the provider keys):
//
//	SIVA_TEST_LIVE_WA_EXPERT=1 LLM_PLANNER=anthropic:claude-haiku-5-5 LLM_EXPERT=anthropic:claude-sonnet-5-5 LLM_FALLBACK=off \
//	  go test ./internal/wabot -run TestWAAgentExpertHandOverLive -v
func TestWAAgentExpertHandOverLive(t *testing.T) {
	if os.Getenv("SIVA_TEST_LIVE_WA_EXPERT") != "1" {
		t.Skip("set SIVA_TEST_LIVE_WA_EXPERT=1 (with LLM_PLANNER, LLM_EXPERT and provider keys) to run the hand-over check")
	}
	if !chat.AgentReady() || !chat.ExpertReady() {
		t.Fatal("LLM_PLANNER and LLM_EXPERT need a configured provider key")
	}
	cases := []struct {
		name, q  string
		escalate bool
	}{
		{"easy greeting", "сәлем! қалайсың?", false},
		{"hard maths", "Solve step by step and show every step: a ball is thrown up at 20 m/s from a 15 m high cliff, g = 9.8 m/s^2. Find the time it hits the ground at the bottom and its speed on impact. Then verify the answer by energy conservation.", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := &v2Turn{s: Load(), in: Incoming{ID: "live", Chat: "live-chat", Sender: "live-sender"}, q: c.q, lang: DetectLang(c.q, "en"), dry: true, thread: &agentThread{}, senderKey: "live"}
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
			defer cancel()
			res, err := chat.RunAgentLoop(ctx, chat.AgentLoopRequest{
				System:       chat.WAAgentSystem(e.lang, chat.WAUnlinked),
				Context:      chat.WAAgentContext(chat.WAAgentContextInput{Now: time.Now(), Question: c.q}),
				User:         c.q,
				Tools:        e.toolSet(ctx),
				ModelTimeout: 35 * time.Second,
				ModelBudget:  90 * time.Second,
				Expert: &chat.AgentExpert{
					Tool:   tool(expertToolName, expertToolDesc, map[string]any{"reason": pStr("A few words, for the server log only.")}),
					Allow:  func() bool { return true },
					Effort: chat.ExpertEffort(),
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("model=%s provider=%s rounds=%d asked=%v escalated=%v tokens_total=%d/%d expert_tokens=%d/%d latency=%s text=%q",
				res.Model, res.Provider, res.Rounds, res.ExpertAsked, res.Escalated, res.Usage.PromptTokens, res.Usage.CompletionTokens,
				res.ExpertUsage.PromptTokens, res.ExpertUsage.CompletionTokens, res.Latency.Round(time.Millisecond), clipRunes(res.Text, 200))
			if res.Escalated != c.escalate {
				t.Errorf("escalated=%v, want %v", res.Escalated, c.escalate)
			}
			if res.Text == "" {
				t.Error("no answer text")
			}
		})
	}
}
