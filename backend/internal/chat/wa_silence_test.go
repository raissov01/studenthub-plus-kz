package chat

import (
	"context"
	"errors"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/llm"
)

func TestIsSilenceMarker(t *testing.T) {
	for _, s := range []string{
		"no_reply", "NO_REPLY", "  no_reply\n", "`no_reply`", "```no_reply```", "\"no_reply\"", "«no_reply»", "'no reply'",
		"no reply", "noreply", "No-Reply", "no_reply.", "(no_reply)", "[no_reply]", "*no_reply*", "no_reply()",
		"no_reply ( )", `no_reply({"reason":"thanks"})`, `no_reply({"reason": "a bare call"})`, `no_reply {"reason":"ok"}`,
		`[called tool no_reply with {"reason":"thanks"}]`, `[called tool no_reply with {}]`, "[called tool no_reply]",
		"`[called tool no_reply with {\"reason\":\"x\"}]`", "…no_reply…",
	} {
		if !IsSilenceMarker(s) {
			t.Errorf("not recognised as the silence marker: %q", s)
		}
	}
	for _, s := range []string{
		"", "   ", "Рахмет!", "no", "reply", "no_reply деген не?", "Мен no reply деп жазбаймын.",
		"Бұл хатқа no reply керек емес, жауап бер.", "Это письмо пришло с адреса noreply@example.com, что делать?",
		"Не отвечай no_reply, а объясни тему.", "no reply needed", "no_reply: рахмет", "no_reply\nСәлем!",
		"Сәлем! no_reply", "[called tool weather with {}]", `called tool no_reply with {} and then answer`,
		"noreplyбот", "no_reply_tool", "no_replies", "not_reply", "no__reply",
	} {
		if IsSilenceMarker(s) {
			t.Errorf("a normal text was taken for the silence marker: %q", s)
		}
	}
}

func TestAgentLoopMarkerTextIsSilenceInEveryMode(t *testing.T) {
	cases := []struct {
		name  string
		tools bool
		max   int
	}{{"with no_reply offered", true, 0}, {"no tools (private / last round)", false, 0}, {"single text-only round (retry)", false, 1}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := &loopModel{steps: []llm.Response{{Text: "no_reply", FinishReason: "stop"}}}
			useLoopModel(t, m)
			req := AgentLoopRequest{System: "s", User: "Сива, рахмет", MaxRounds: c.max}
			if c.tools {
				runs := 0
				req.Tools = []AgentTool{echoTool("no_reply", AgentToolResult{Output: "ok", Silent: true}, &runs)}
			}
			res, err := RunAgentLoop(context.Background(), req)
			if err != nil || !res.Silent || res.Text != "" || res.Final || res.Rounds != 1 {
				t.Fatalf("res=%+v err=%v", res, err)
			}
		})
	}
}

func TestAgentLoopMarkerInTheLastToolLessRoundIsSilence(t *testing.T) {
	m := &loopModel{steps: []llm.Response{
		toolCalls(llm.ToolCall{ID: "1", Name: "weather", Args: `{}`}),
		{Text: "[called tool no_reply with {\"reason\":\"thanks\"}]"},
	}}
	useLoopModel(t, m)
	runs := 0
	res, err := RunAgentLoop(context.Background(), AgentLoopRequest{User: "q", MaxRounds: 2, Tools: []AgentTool{echoTool("weather", AgentToolResult{Output: "-5"}, &runs)}})
	if err != nil || !res.Silent || res.Text != "" || res.Rounds != 2 {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

func TestAgentLoopNormalTextMentioningTheMarkerIsAnAnswer(t *testing.T) {
	m := &loopModel{steps: []llm.Response{{Text: "no_reply — бұл құралдың аты, ол жауап бермеу үшін."}}}
	useLoopModel(t, m)
	res, err := RunAgentLoop(context.Background(), AgentLoopRequest{User: "no_reply деген не?"})
	if err != nil || res.Silent || res.Text == "" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

func TestAgentLoopBlankUserNeverReachesTheModel(t *testing.T) {
	for _, user := range []string{"", "   ", "\n\t"} {
		m := &loopModel{steps: []llm.Response{{Text: "must not be asked"}}}
		useLoopModel(t, m)
		res, err := RunAgentLoop(context.Background(), AgentLoopRequest{System: "s", User: user, History: []Msg{{Role: "user", Content: "сәлем"}, {Role: "assistant", Content: "Сәлем!"}}})
		if !errors.Is(err, ErrBlankTurn) || len(m.reqs) != 0 || res.Rounds != 0 || res.Text != "" {
			t.Fatalf("user=%q res=%+v err=%v model calls=%d", user, res, err, len(m.reqs))
		}
	}
}

func TestAgentLoopTwoUserTurnsInARowAreSent(t *testing.T) {
	// a history whose assistant turn was dropped (a poisoned «no_reply») leaves two user turns in a row: both reach the
	// model in order and the conversation still ends with the user
	m := &loopModel{steps: []llm.Response{{Text: "Жауап."}}}
	useLoopModel(t, m)
	_, err := RunAgentLoop(context.Background(), AgentLoopRequest{System: "s", User: "екінші", History: []Msg{{Role: "user", Content: "бірінші"}}})
	if err != nil {
		t.Fatal(err)
	}
	msgs := m.reqs[0].Messages
	if n := len(msgs); n != 3 || msgs[1].Role != "user" || msgs[1].Text != "бірінші" || msgs[2].Role != "user" || msgs[2].Text != "екінші" {
		t.Fatalf("messages: %+v", msgs)
	}
}
