package wabot

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/llm"
)

func reactEnv(t *testing.T) Settings {
	t.Helper()
	s := v2env(t, true)
	t.Setenv("WA_REACTIONS", "true")
	return s
}

func TestReactToolOfferedOnlyWithFlag(t *testing.T) {
	s := v2env(t, true)
	ask := func(group bool) []string {
		m := useModel(t, sayStep("Жауап."))
		if group {
			Handle(context.Background(), s, groupIn(nextChat(true), nextChat(false), "Сива, сәлем, қалайсың?"))
		} else {
			who := nextChat(false)
			Handle(context.Background(), s, Incoming{ID: "react-flag-" + who, Chat: who, Sender: who, Text: "сәлем, қалайсың?"})
		}
		return m.toolNames(0)
	}
	for _, group := range []bool{true, false} {
		t.Setenv("WA_REACTIONS", "")
		if contains(ask(group), "react") {
			t.Fatalf("group=%v: offered with the flag unset", group)
		}
		t.Setenv("WA_REACTIONS", "false")
		if contains(ask(group), "react") {
			t.Fatalf("group=%v: offered with the flag off", group)
		}
		t.Setenv("WA_REACTIONS", "true")
		if !contains(ask(group), "react") {
			t.Fatalf("group=%v: not offered with the flag on", group)
		}
	}
}

func TestReactToolDescriptionAndAllowList(t *testing.T) {
	s := reactEnv(t)
	e := &v2Turn{s: s, in: groupIn(nextChat(true), nextChat(false), "x"), lang: "kk", group: true, called: true, senderKey: "k"}
	var desc string
	var enum []string
	for _, tl := range e.toolSet(context.Background()) {
		if tl.Tool.Name == "react" {
			desc = tl.Tool.Description
			props := tl.Tool.Parameters["properties"].(map[string]any)
			enum = props["emoji"].(map[string]any)["enum"].([]string)
		}
	}
	for _, want := range []string{"thanks", "praise", "greeting", "good news", "joke", "🙏", "every ordinary question", "one reaction"} {
		if !strings.Contains(desc, want) {
			t.Errorf("description lacks %q", want)
		}
	}
	if strings.Join(enum, " ") != "👍 ❤️ 🙏 😂 🔥 🎉 👌 😢" {
		t.Fatalf("enum: %v", enum)
	}
	for _, bad := range []string{`{"emoji":"🤡"}`, `{"emoji":"👍👍"}`, `{"emoji":"ok"}`, `{"emoji":""}`, `{}`, `not json`} {
		res, err := e.runReact(context.Background(), json.RawMessage(bad))
		if err != nil || res.Final || res.Silent || e.reaction != "" || !strings.Contains(res.Output, "not sent") {
			t.Fatalf("%s: %+v %q", bad, res, e.reaction)
		}
	}
	// a heart without the variation selector is the same heart
	if res, _ := e.runReact(context.Background(), json.RawMessage(`{"emoji":" ❤ "}`)); e.reaction != "❤️" || res.Final || res.Silent {
		t.Fatalf("heart: %+v %q", res, e.reaction)
	}
	// at most one reaction per message
	if res, _ := e.runReact(context.Background(), json.RawMessage(`{"emoji":"🔥"}`)); e.reaction != "❤️" || !strings.Contains(res.Output, "already") {
		t.Fatalf("second reaction: %+v %q", res, e.reaction)
	}
}

func TestReactGroupNoReplyGivesOneReactionOnlyReply(t *testing.T) {
	s := reactEnv(t)
	mem := &fakeMemory{}
	old := agentContextProvider
	agentContextProvider = mem
	t.Cleanup(func() { agentContextProvider = old })
	useModel(t, callStep("react", `{"emoji":"❤️"}`), callStep("no_reply", `{"reason":"thanks"}`))
	out := Handle(context.Background(), s, groupIn(nextChat(true), nextChat(false), "Сива, рахмет саған!"))
	if len(out) != 1 || out[0].Reaction != "❤️" || out[0].Text != "" || out[0].Audio != nil || out[0].Document != nil || out[0].Video != nil || out[0].Quote {
		t.Fatalf("reaction only: %+v", out)
	}
	if len(mem.remember) != 1 || !strings.HasSuffix(mem.remember[0], "|[реакция: ❤️]") {
		t.Fatalf("memory: %v", mem.remember)
	}
	// both in one step: the reaction stays, no text
	useModel(t, func(llm.Request, []llm.Tool) (llm.Response, error) {
		return llm.Response{ToolCalls: []llm.ToolCall{{ID: "c1", Name: "react", Args: `{"emoji":"😂"}`}, {ID: "c2", Name: "no_reply", Args: `{}`}}, FinishReason: "tool_calls"}, nil
	})
	out = Handle(context.Background(), s, groupIn(nextChat(true), nextChat(false), "Сива, анекдот: студент ұйықтап қалыпты 😂"))
	if len(out) != 1 || out[0].Reaction != "😂" || out[0].Text != "" {
		t.Fatalf("same step: %+v", out)
	}
	// a plain no_reply keeps the old silence
	useModel(t, callStep("no_reply", `{}`))
	if out = Handle(context.Background(), s, groupIn(nextChat(true), nextChat(false), "Сива, ок")); len(out) != 0 {
		t.Fatalf("plain silence: %+v", out)
	}
}

func TestReactWithAnswerSendsBoth(t *testing.T) {
	s := reactEnv(t)
	useModel(t, callStep("react", `{"emoji":"🎉"}`), sayStep("Құттықтаймын, жарайсың!"))
	out := Handle(context.Background(), s, groupIn(nextChat(true), nextChat(false), "Сива, мен емтиханды 95-ке тапсырдым!"))
	if len(out) != 1 || out[0].Reaction != "🎉" || !strings.Contains(out[0].Text, "Құттықтаймын") || !out[0].Quote {
		t.Fatalf("group: %+v", out)
	}
	useModel(t, callStep("react", `{"emoji":"👍"}`), sayStep("Сәлем! Немен көмектесейін?"))
	who := nextChat(false)
	out = Handle(context.Background(), s, Incoming{ID: "react-both-1", Chat: who, Sender: who, Text: "сәлем Сива"})
	if len(out) != 1 || out[0].Reaction != "👍" || !strings.Contains(out[0].Text, "Сәлем") {
		t.Fatalf("private: %+v", out)
	}
	th, err := loadAgentThread(context.Background(), s, s.HashHex("chat", who))
	if err != nil {
		t.Fatal(err)
	}
	if n := len(th.History); n < 2 || !strings.Contains(th.History[n-1].Content.(string), "Сәлем") {
		t.Fatalf("history: %+v", th.History)
	}
}

func TestReactPrivateReactionOnlyIsNotReplayedAsText(t *testing.T) {
	s := reactEnv(t)
	// a private chat has no no_reply tool: the model writes the marker after reacting
	useModel(t, callStep("react", `{"emoji":"🙏"}`), sayStep("no_reply"))
	who := nextChat(false)
	in := Incoming{ID: "react-priv-1", Chat: who, Sender: who, Text: "рахмет көп"}
	out := Handle(context.Background(), s, in)
	if len(out) != 1 || out[0].Reaction != "🙏" || out[0].Text != "" {
		t.Fatalf("reaction only: %+v", out)
	}
	th, err := loadAgentThread(context.Background(), s, s.HashHex("chat", who))
	if err != nil {
		t.Fatal(err)
	}
	n := len(th.History)
	if n < 2 || th.History[n-1].Content != "[реакция: 🙏]" {
		t.Fatalf("history: %+v", th.History)
	}
	for _, m := range th.History {
		if c, _ := m.Content.(string); strings.Contains(strings.ToLower(c), "no_reply") {
			t.Fatalf("the silence marker was stored: %+v", th.History)
		}
	}
	// the same WhatsApp event again: nothing is sent, certainly no text
	m := useModel(t, sayStep("должно не вызываться"))
	for _, r := range Handle(context.Background(), s, in) {
		if r.Text != "" || r.Reaction != "" {
			t.Fatalf("replayed: %+v", r)
		}
	}
	if m.calls() != 0 {
		t.Fatal("the replayed event reached the model")
	}
	// without a reaction the private silence works as before (an acknowledgement stays unanswered)
	useModel(t, sayStep("no_reply"))
	who2 := nextChat(false)
	if out := Handle(context.Background(), s, Incoming{ID: "react-priv-2", Chat: who2, Sender: who2, Text: "рахмет"}); len(out) != 0 {
		t.Fatalf("plain silence: %+v", out)
	}
}

func TestReactNoteWrittenAsTextIsNeverSent(t *testing.T) {
	s := reactEnv(t)
	for _, note := range []string{"[реакция: 👍]", "[reaction: ❤️]"} {
		useModel(t, sayStep(note))
		out := Handle(context.Background(), s, groupIn(nextChat(true), nextChat(false), "Сива, жарайсың"))
		for _, r := range out {
			if strings.Contains(r.Text, "реакция") || strings.Contains(r.Text, "reaction") {
				t.Fatalf("note sent as text: %+v", out)
			}
		}
	}
}

func TestReactNotOfferedForKeywordMatchesAndDryRuns(t *testing.T) {
	s := reactEnv(t)
	t.Setenv("WA_GROUP_KEYWORDS", "true")
	m := useModel(t, callStep("react", `{"emoji":"👍"}`), callStep("no_reply", `{}`))
	g, snd := nextChat(true), nextChat(false)
	out := groupAgentV2(context.Background(), s, groupIn(g, nextChat(false), "ертең емтихан қашан?"), "ертең емтихан қашан?", false, true, "kk", s.HashHex("chat", g), snd)
	if m.calls() == 0 || contains(m.toolNames(0), "react") {
		t.Fatal("offered for a keyword-only match")
	}
	for _, r := range out {
		if r.Reaction != "" {
			t.Fatalf("reacted to a keyword-only match: %+v", out)
		}
	}
	// dry run (shadow): not offered, and the executor itself never sets a reaction
	e := &v2Turn{s: s, in: groupIn(g, snd, "x"), lang: "kk", group: true, called: true, dry: true, senderKey: "k"}
	for _, tl := range e.toolSet(context.Background()) {
		if tl.Tool.Name == "react" {
			t.Fatal("offered in a dry run")
		}
	}
	if res, _ := e.runReact(context.Background(), json.RawMessage(`{"emoji":"👍"}`)); e.reaction != "" || res.Final {
		t.Fatalf("dry run reacted: %+v", res)
	}
	// a group turn that was not a call is not offered it either
	e = &v2Turn{s: s, in: groupIn(g, snd, "x"), lang: "kk", group: true, senderKey: "k"}
	for _, tl := range e.toolSet(context.Background()) {
		if tl.Tool.Name == "react" {
			t.Fatal("offered without a call")
		}
	}
}

func TestReactLimiter(t *testing.T) {
	s := reactEnv(t)
	g := nextChat(true)
	got := 0
	for i := 0; i < reactPerHour+2; i++ {
		e := &v2Turn{s: s, in: groupIn(g, nextChat(false), "x"), lang: "kk", group: true, called: true, senderKey: "k"}
		res, err := e.runReact(context.Background(), json.RawMessage(`{"emoji":"👍"}`))
		if err != nil || res.Final || res.Silent {
			t.Fatalf("run: %+v %v", res, err)
		}
		if e.reaction != "" {
			got++
		} else if !strings.Contains(res.Output, "not now") {
			t.Fatalf("over the cap: %q", res.Output)
		}
	}
	if got != reactPerHour {
		t.Fatalf("reactions within the hour: %d, want %d", got, reactPerHour)
	}
	// another chat has its own cap
	e := &v2Turn{s: s, in: groupIn(nextChat(true), nextChat(false), "x"), lang: "kk", group: true, called: true, senderKey: "k"}
	if _, _ = e.runReact(context.Background(), json.RawMessage(`{"emoji":"👍"}`)); e.reaction != "👍" {
		t.Fatal("another chat was limited")
	}
	// over the cap a group reaction-only turn stays silent
	useModel(t, callStep("react", `{"emoji":"👍"}`), callStep("no_reply", `{}`))
	if out := Handle(context.Background(), s, groupIn(g, nextChat(false), "Сива, рахмет")); len(out) != 0 {
		t.Fatalf("over the cap: %+v", out)
	}
}

func TestReactionJSONCompatibility(t *testing.T) {
	raw, _ := json.Marshal(Reply{Reaction: "👍"})
	if string(raw) != `{"reaction":"👍"}` {
		t.Fatalf("reaction-only JSON: %s", raw)
	}
	var back Reply
	if err := json.Unmarshal(raw, &back); err != nil || back.Reaction != "👍" {
		t.Fatalf("round trip: %+v %v", back, err)
	}
	// an old transport sees an empty reply (and skips it)
	var old struct {
		Text     string          `json:"text"`
		Document json.RawMessage `json:"document"`
		Audio    json.RawMessage `json:"audio"`
		Video    json.RawMessage `json:"video"`
		Quote    bool            `json:"quote"`
	}
	if err := json.Unmarshal(raw, &old); err != nil || old.Text != "" || old.Document != nil || old.Audio != nil || old.Video != nil {
		t.Fatalf("old transport view: %+v", old)
	}
	if raw, _ = json.Marshal(Reply{Text: "x"}); strings.Contains(string(raw), "reaction") {
		t.Fatalf("empty reaction serialized: %s", raw)
	}
}
