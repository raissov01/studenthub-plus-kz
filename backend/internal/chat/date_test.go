package chat

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestCurrentDateUsesAlmatyMidnight(t *testing.T) {
	now := time.Date(2026, 11, 29, 19, 1, 0, 0, time.UTC)
	if got := currentDateContext(now); !strings.Contains(got, "Бүгін: 2026-11-30 (Asia/Almaty)") {
		t.Fatal(got)
	}
}

func TestWhatsAppDateIsOutsideStaticPrefix(t *testing.T) {
	u := newSeqUpstream(t, textReply("Жауап"))
	t.Setenv("FEATURE_ASSISTANT_TOOLS", "false")
	if _, err := WhatsAppAnswer(context.Background(), "kk", WAGroup, "Жаңа жылға қанша күн қалды?", Tone{}, nil); err != nil {
		t.Fatal(err)
	}
	msgs := u.bodies[0]["messages"].([]any)
	first := msgs[0].(map[string]any)["content"].(string)
	if strings.Contains(first, "Бүгін:") || first != WhatsAppPrompt("kk", WAGroup) {
		t.Fatal("date changed static prefix")
	}
	date := currentDateContext(time.Now())
	if !strings.Contains(msgs[1].(map[string]any)["content"].(string), date) {
		t.Fatal("missing date in variable context")
	}
}
