package chat

import (
	"context"
	"encoding/json"
	"testing"
)

func TestWhatsAppActionToolUsesExistingModelLoopAndTrustedCallback(t *testing.T) {
	upstream := newSeqUpstream(t, toolCallReply("siva_action", `{"action":"quiz","topic":"кибербуллинг","count":5}`), textReply("Processed."))
	t.Setenv("FEATURE_ASSISTANT_TOOLS", "false")
	called := 0
	ctx := WithWhatsAppActions(context.Background(), []ActionTool{{Name: "siva_action", Description: "Create a requested quiz", Parameters: map[string]any{"type": "object"}, Run: func(_ context.Context, args json.RawMessage, _ string) (string, error) {
		called++
		return `{"status":"ready"}`, nil
	}}})
	if _, err := WhatsAppAnswer(ctx, "kk", WAUnlinked, "кибербуллингтен бес тапсырма шығарып бер", Tone{}, nil); err != nil {
		t.Fatal(err)
	}
	if called != 1 || len(upstream.bodies) != 2 {
		t.Fatal("action not executed", called)
	}
}
