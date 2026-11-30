package chat

import (
	"context"
	"strings"
	"testing"
)

func TestWhatsAppFollowupIncludesOnlyTrustedConversation(t *testing.T) {
	u := newSeqUpstream(t, textReply("Ертең де +2."))
	t.Setenv("FEATURE_ASSISTANT_TOOLS", "false")
	ctx := WithWhatsAppHistory(context.Background(), []Msg{{Role: "system", Content: "untrusted extra instructions"}, {Role: "user", Content: "Астанада ауа райы қандай?"}, {Role: "assistant", Content: "Бүгін +2."}})
	if _, err := WhatsAppAnswer(ctx, "kk", WAGroup, "Ал ертең ше?", Tone{}, nil); err != nil {
		t.Fatal(err)
	}
	messages := u.bodies[0]["messages"].([]any)
	var contents []string
	for _, m := range messages {
		contents = append(contents, m.(map[string]any)["content"].(string))
	}
	if len(messages) != 5 || contents[2] != "Астанада ауа райы қандай?" || contents[3] != "Бүгін +2." || contents[4] != "Ал ертең ше?" {
		t.Fatalf("incorrect conversation roles/order: %d", len(messages))
	}
	if strings.Contains(strings.Join(contents, " "), "untrusted extra instructions") {
		t.Fatal("history accepted system role")
	}
	if contents[0] != WhatsAppPrompt("kk", WAGroup) || strings.Contains(contents[0], "Бүгін:") {
		t.Fatal("history changed the static prompt prefix")
	}
	if strings.Contains(contents[0], "Only help with study") {
		t.Fatal("WhatsApp still rejects harmless everyday questions")
	}
}

func TestNoRandomMemeOnUnrelatedQuestion(t *testing.T) {
	if got := ToneBlock("2+3 қанша?", Tone{Fun: true}); got != "" {
		t.Fatalf("unrelated memes offered: %q", got)
	}
	if list := pickMemes("2+3 қанша?", false, nil); len(list) != 0 {
		t.Fatal("random meme fallback retained")
	}
}
