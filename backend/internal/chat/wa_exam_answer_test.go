package chat

import (
	"context"
	"testing"
)

func TestWhatsAppExamAnswerHasALargerCapAndTheAgentEffort(t *testing.T) {
	t.Setenv("LLM_PLANNER_EFFORT", "")
	if n, effort := whatsAppAnswerLimits(context.Background(), 900); n != 700 || effort != "" {
		t.Fatalf("a chat answer changed: %d %q", n, effort)
	}
	if n, _ := whatsAppAnswerLimits(context.Background(), 300); n != 300 {
		t.Fatalf("a lower configured cap must stay: %d", n)
	}
	ctx := WithWhatsAppExamAnswer(context.Background())
	if n, effort := whatsAppAnswerLimits(ctx, 900); n != 1200 || effort != "low" {
		t.Fatalf("exam answer: %d %q", n, effort)
	}
	// the cap reaches the request body
	u := newSeqUpstream(t, textReply("Емтихандар: ..."))
	t.Setenv("FEATURE_ASSISTANT_TOOLS", "false")
	if _, err := WhatsAppAnswer(ctx, "kk", WAPublic, "06-057-25-02 сессия", Tone{}, nil); err != nil {
		t.Fatal(err)
	}
	got := u.bodies[0]["max_tokens"]
	if got == nil {
		got = u.bodies[0]["max_completion_tokens"]
	}
	if got != float64(1200) {
		t.Fatalf("max tokens in the request: %v", got)
	}
}
