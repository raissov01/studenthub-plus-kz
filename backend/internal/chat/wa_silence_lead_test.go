package chat

import (
	"context"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/llm"
)

func TestSilenceMarkerArgumentsAndEdges(t *testing.T) {
	for _, s := range []string{`no_reply(reason="thanks")`, `no_reply("thanks")`, " no_reply​", "— no_reply –", "no_reply() "} {
		if !IsSilenceMarker(s) {
			t.Errorf("not recognised as the silence marker: %q", s)
		}
	}
	for _, s := range []string{"no_reply {\"a\":1}\n\nСәлем! Міне жауап {x}", `no_reply({"reason":"x"}) және {y})`, `no_reply({"a":{"b":1}}) ал жауап мынау`} {
		if IsSilenceMarker(s) {
			t.Errorf("a real answer was swallowed as the marker: %q", s)
		}
	}
}

func TestAgentLoopStripsALeadingMarkerLine(t *testing.T) {
	for in, want := range map[string]string{
		"no_reply\nСәлем!":                 "Сәлем!",
		"`no_reply`\n\nМіне жауап.":        "Міне жауап.",
		"> no_reply\nМіне жауап.":          "Міне жауап.",
		"**no_reply** 🙂\nРахмет саған да!": "Рахмет саған да!",
		"no_reply {\"a\":1}\n\nСәлем! {x}": "Сәлем! {x}",
	} {
		m := &loopModel{steps: []llm.Response{{Text: in, FinishReason: "stop"}}}
		useLoopModel(t, m)
		res, err := RunAgentLoop(context.Background(), AgentLoopRequest{System: "s", User: "Сива, сәлем"})
		if err != nil || res.Silent || res.Text != want {
			t.Errorf("%q: res=%+v err=%v", in, res, err)
		}
	}
	for _, in := range []string{"no_reply 🙂", "> no_reply", "no_reply!!\n\n", "no_reply\n`no_reply`"} {
		m := &loopModel{steps: []llm.Response{{Text: in, FinishReason: "stop"}}}
		useLoopModel(t, m)
		res, err := RunAgentLoop(context.Background(), AgentLoopRequest{System: "s", User: "Сива, рахмет"})
		if err != nil || !res.Silent || res.Text != "" {
			t.Errorf("%q: res=%+v err=%v", in, res, err)
		}
	}
	// a sentence that starts with the word is an answer
	m := &loopModel{steps: []llm.Response{{Text: "no_reply деген — үндемеу құралы.\nТолығырақ: ...", FinishReason: "stop"}}}
	useLoopModel(t, m)
	if res, _ := RunAgentLoop(context.Background(), AgentLoopRequest{System: "s", User: "no_reply деген не?"}); res.Silent || res.Text != "no_reply деген — үндемеу құралы.\nТолығырақ: ..." {
		t.Fatalf("res=%+v", res)
	}
}
