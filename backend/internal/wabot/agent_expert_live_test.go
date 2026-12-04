package wabot

import (
	"context"
	"encoding/json"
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

// TestWAAgentExpertToolRoundTripLive checks that the expert model survives a tool round trip: the cheap model's choice
// does not matter here, the expert router IS the agent (no hand-over), a mandatory dry stub tool is offered, and the
// follow-up request after the tool result must succeed and end in text. Billable, opt-in like the test above:
//
//	SIVA_TEST_LIVE_WA_EXPERT=1 LLM_EXPERT=anthropic:claude-sonnet-5-5 LLM_FALLBACK=off ANTHROPIC_API_KEY=... \\
//	  go test ./internal/wabot -run TestWAAgentExpertToolRoundTripLive -v
func TestWAAgentExpertToolRoundTripLive(t *testing.T) {
	if os.Getenv("SIVA_TEST_LIVE_WA_EXPERT") != "1" {
		t.Skip("set SIVA_TEST_LIVE_WA_EXPERT=1 (with LLM_EXPERT and the provider key) to run the expert tool round trip")
	}
	if !chat.ExpertReady() {
		t.Fatal("LLM_EXPERT needs a configured provider key")
	}
	old := chat.AgentModel
	chat.AgentModel = chat.AgentExpertModel
	t.Cleanup(func() { chat.AgentModel = old })
	const q = "Solve step by step and show every step: a student scored 62 on the midterm and needs an overall grade of at least 70 for the course. Use the formula given by the grade_formula tool (call it first, it is mandatory: I do not remember the weights) to find the minimum exam score required, then check by plugging the number back in and explain each step in detail."
	lookups := 0
	stub := chat.AgentTool{
		Tool: tool("grade_formula", "Returns the course's grading formula and weights. MANDATORY for any question about the overall course grade or the exam score needed.", map[string]any{}),
		Run: func(context.Context, json.RawMessage) (chat.AgentToolResult, error) {
			lookups++
			return chat.AgentToolResult{Output: "overall = 0.4*midterm + 0.6*exam (all on a 0-100 scale)"}, nil
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	res, err := chat.RunAgentLoop(ctx, chat.AgentLoopRequest{
		System:       chat.WAAgentSystem("en", chat.WAUnlinked),
		Context:      chat.WAAgentContext(chat.WAAgentContextInput{Now: time.Now(), Question: q}),
		User:         q,
		Tools:        []chat.AgentTool{stub},
		MaxTokens:    4000,
		ModelTimeout: 75 * time.Second,
		ModelBudget:  150 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("model=%s rounds=%d tokens=%d/%d stub_runs=%d latency=%s text=%q", res.Model, res.Rounds, res.Usage.PromptTokens, res.Usage.CompletionTokens, lookups, res.Latency.Round(time.Millisecond), clipRunes(res.Text, 200))
	if lookups == 0 {
		t.Error("the stub tool was not executed")
	}
	if res.Rounds < 2 {
		t.Errorf("rounds=%d: no follow-up call after the tool result", res.Rounds)
	}
	if res.Text == "" {
		t.Error("no answer text")
	}
}
