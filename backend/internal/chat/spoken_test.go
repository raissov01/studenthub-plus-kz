package chat

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestExplainedSpokenAnswerIncludesVerifiedArithmetic(t *testing.T) {
	upstream := newUpstream(t)
	t.Setenv("FEATURE_ASSISTANT_TOOLS", "false")
	_, err := WhatsAppAnswer(WithExplainedSpokenReply(context.Background()), "kk", WAGroup, "8272*8236 қанша?", Tone{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	messages := upstream.last(t)["messages"]
	raw, _ := json.Marshal(messages)
	if !strings.Contains(string(raw), "68128192") || !strings.Contains(string(raw), "Explain the answer briefly") {
		t.Fatal("explanation missing exact result or instruction")
	}
}
