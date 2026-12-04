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

func TestReactAndStickerNotForUnaddressedGroupMessages(t *testing.T) {
	for _, kw := range []string{"true", "false"} {
		s := reactEnv(t)
		allStickers(t)
		t.Setenv("WA_GROUP_KEYWORDS", kw)
		m := useModel(t, callStep("react", `{"emoji":"👍"}`), callStep("sticker", `{"key":"luck"}`), callStep("no_reply", `{}`))
		ai := useAI(t)
		ai.answer = "Ескі жол."
		for _, text := range []string{"грантқа қалай өтінемін?", "ертең емтихан қашан?", "рахмет бәріне"} {
			out := Handle(context.Background(), s, groupIn(nextChat(true), nextChat(false), text))
			for _, r := range out {
				if r.Reaction != "" || r.Sticker != nil {
					t.Fatalf("keywords=%s %q: %+v", kw, text, out)
				}
			}
		}
		for i := 0; i < m.calls(); i++ {
			if contains(m.toolNames(i), "react") || contains(m.toolNames(i), "sticker") {
				t.Fatalf("keywords=%s: offered for an unaddressed message", kw)
			}
		}
	}
}

func TestReactAndStickerNotInDryRunsOrSoftGuard(t *testing.T) {
	s := reactEnv(t)
	allStickers(t)
	g := nextChat(true)
	check := func(name string, ctx context.Context, e *v2Turn) {
		for _, tl := range e.toolSet(ctx) {
			if tl.Tool.Name == "react" || tl.Tool.Name == "sticker" {
				t.Fatalf("%s: %s offered", name, tl.Tool.Name)
			}
		}
		_, _ = e.runReact(ctx, json.RawMessage(`{"emoji":"👍"}`))
		_, _ = e.runSticker(ctx, json.RawMessage(`{"key":"luck"}`))
		if e.reaction != "" || e.sticker != nil {
			t.Fatalf("%s: executor set %q %+v", name, e.reaction, e.sticker)
		}
	}
	dry := &v2Turn{s: s, in: groupIn(g, nextChat(false), "x"), lang: "kk", group: true, called: true, dry: true, senderKey: "k"}
	check("dry run", context.Background(), dry)
	check("not called", context.Background(), &v2Turn{s: s, in: groupIn(g, nextChat(false), "x"), lang: "kk", group: true, senderKey: "k"})
	soft := withSoftGuard(context.Background())
	check("soft guard group", soft, &v2Turn{s: s, in: groupIn(g, nextChat(false), "x"), lang: "kk", group: true, called: true, senderKey: "k"})
	who := nextChat(false)
	check("soft guard private", soft, &v2Turn{s: s, in: Incoming{Chat: who, Sender: who}, lang: "kk", senderKey: "k"})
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
		if e.reaction == "" && !strings.Contains(res.Output, "not now") {
			t.Fatalf("over the cap: %q", res.Output)
		}
		if out := e.finishReplies(context.Background(), nil); len(out) == 1 && out[0].Reaction == "👍" {
			got++
		}
	}
	if got != reactPerHour {
		t.Fatalf("reactions within the hour: %d, want %d", got, reactPerHour)
	}
	// a reaction that is chosen but never returned costs nothing
	g2 := nextChat(true)
	for i := 0; i < reactPerHour+2; i++ {
		e := &v2Turn{s: s, in: groupIn(g2, nextChat(false), "x"), lang: "kk", group: true, called: true, senderKey: "k"}
		if _, _ = e.runReact(context.Background(), json.RawMessage(`{"emoji":"👍"}`)); e.reaction != "👍" {
			t.Fatalf("turn %d: limited although nothing was sent", i)
		}
	}
	// over the cap a group reaction-only turn stays silent
	useModel(t, callStep("react", `{"emoji":"👍"}`), callStep("no_reply", `{}`))
	if out := Handle(context.Background(), s, groupIn(g, nextChat(false), "Сива, рахмет")); len(out) != 0 {
		t.Fatalf("over the cap: %+v", out)
	}
}

func TestToolTurnWithoutRepliesDropsReactionAndSticker(t *testing.T) {
	s := reactEnv(t)
	allStickers(t)
	who := nextChat(false)
	e := &v2Turn{s: s, in: Incoming{Chat: who, Sender: who}, lang: "kk", senderKey: "k"}
	_, _ = e.runReact(context.Background(), json.RawMessage(`{"emoji":"👍"}`))
	_, _ = e.runSticker(context.Background(), json.RawMessage(`{"key":"done"}`))
	if e.reaction == "" || e.sticker == nil {
		t.Fatal("setup")
	}
	if out := e.toolReplies(context.Background()); out != nil || e.expressive() {
		t.Fatalf("a Final turn without replies: %+v", out)
	}
	if e.historyAnswer("kk") != "" {
		t.Fatalf("history of nothing: %q", e.historyAnswer("kk"))
	}
	if used(context.Background(), e.reactKey(), 0) != 0 || used(context.Background(), stickerMark(s, who, "done"), 0) != 0 {
		t.Fatal("a dropped reaction/sticker took a limiter mark")
	}
}

func TestPrivateQuestionNeverGetsOnlyReactionOrSticker(t *testing.T) {
	s := reactEnv(t)
	allStickers(t)
	for _, step := range []string{`react|{"emoji":"👍"}`, `sticker|{"key":"wake"}`} {
		name, args, _ := strings.Cut(step, "|")
		useModel(t, callStep(name, args), sayStep("no_reply"))
		who := nextChat(false)
		out := Handle(context.Background(), s, Incoming{ID: "react-q-" + who, Chat: who, Sender: who, Text: "ертең сабақ бар ма"})
		if len(out) != 1 || out[0].Text != agentUnavailable("kk") || out[0].Reaction != "" || out[0].Sticker != nil {
			t.Fatalf("%s: %+v", name, out)
		}
		if used(context.Background(), "wa:react:"+s.HashHex("chat", who), 0) != 0 || used(context.Background(), stickerMark(s, who, "wake"), 0) != 0 {
			t.Fatalf("%s: limiter taken", name)
		}
	}
	// a greeting or praise may get one alone
	for _, text := range []string{"сәлем", "Привет!", "жарайсың 🔥"} {
		useModel(t, callStep("react", `{"emoji":"👍"}`), sayStep("no_reply"))
		who := nextChat(false)
		out := Handle(context.Background(), s, Incoming{ID: "react-g-" + who, Chat: who, Sender: who, Text: text})
		if len(out) != 1 || out[0].Reaction != "👍" || out[0].Text != "" {
			t.Fatalf("%q: %+v", text, out)
		}
	}
	for _, q := range []string{"сәлем, кесте қайда?", "привет скинь расписание", "сәлем?"} {
		if privateExpressiveOK(q) {
			t.Fatalf("%q counted as a greeting", q)
		}
	}
	// the private tool description keeps questions from getting a bare reaction
	desc, _ := (&v2Turn{}).reactTool()
	if !strings.Contains(desc, "question or a request ALWAYS gets a text answer") {
		t.Fatalf("private description: %s", desc)
	}
}

func TestGroupSilentGuardsWinOverReaction(t *testing.T) {
	s := reactEnv(t)
	for _, text := range []string{"Сива, менің бағаларым қандай?", "Сива, квиз жасап берші"} {
		useModel(t, callStep("react", `{"emoji":"👍"}`), callStep("no_reply", `{}`))
		g := nextChat(true)
		out := Handle(context.Background(), s, groupIn(g, nextChat(false), text))
		if len(out) != 1 || out[0].Text == "" || out[0].Reaction != "" {
			t.Fatalf("%q: %+v", text, out)
		}
		if used(context.Background(), "wa:react:"+s.HashHex("chat", g), 0) != 0 {
			t.Fatalf("%q: limiter taken", text)
		}
	}
	// a timetable command is answered by its executor, not with a bare reaction
	useModel(t, callStep("react", `{"emoji":"👍"}`), callStep("no_reply", `{}`))
	out := Handle(context.Background(), s, groupIn(nextChat(true), nextChat(false), "Сива, кестені тоқтат"))
	for _, r := range out {
		if r.Reaction != "" {
			t.Fatalf("timetable command: %+v", out)
		}
	}
	if len(out) != 1 || out[0].Text == "" {
		t.Fatalf("timetable command not answered: %+v", out)
	}
}

func TestGroupReactionOnlyRepeatIsSilent(t *testing.T) {
	s := reactEnv(t)
	noCooldown(t) // past the sender cooldown, inside the 10-minute duplicate window
	g, who := nextChat(true), nextChat(false)
	useModel(t, callStep("react", `{"emoji":"❤️"}`), callStep("no_reply", `{}`))
	if out := Handle(context.Background(), s, groupIn(g, who, "Сива, рахмет!")); len(out) != 1 || out[0].Reaction != "❤️" {
		t.Fatalf("first: %+v", out)
	}
	m := useModel(t, sayStep("should not be called"))
	if out := Handle(context.Background(), s, groupIn(g, who, "Сива, рахмет!")); len(out) != 0 {
		t.Fatalf("repeat: %+v", out)
	}
	if m.calls() != 0 {
		t.Fatal("the repeat reached the model")
	}
}

func TestBotNoteFilter(t *testing.T) {
	for in, want := range map[string]string{
		"[реакция: ❤️]":                       "",
		"[Реакция: 👍]":                        "",
		"[reaction: 🙏]\nОк":                   "Ок",
		"[реакция: ❤️] Рахмет!":               "Рахмет!",
		"[стикер: Сәлем!] Сәлем, қалайсың?":   "Сәлем, қалайсың?",
		"Жауап\n[sticker: Good luck!]":        "Жауап",
		"[Реакция: 2H₂ + O₂ → 2H₂O]":          "[Реакция: 2H₂ + O₂ → 2H₂O]",
		"Теңдеу:\n[Реакция: 2H₂ + O₂ → 2H₂O]": "Теңдеу:\n[Реакция: 2H₂ + O₂ → 2H₂O]",
		"[стикер: бір нәрсе]":                 "[стикер: бір нәрсе]",
		"[реакция: 🤡]":                        "[реакция: 🤡]",
	} {
		if got := stripBotNotes(in); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
	s := reactEnv(t)
	useModel(t, sayStep("[реакция: ❤️] Рахмет саған да!"))
	out := Handle(context.Background(), s, groupIn(nextChat(true), nextChat(false), "Сива, рахмет"))
	if len(out) != 1 || out[0].Text != "Рахмет саған да!" {
		t.Fatalf("leading note: %+v", out)
	}
	useModel(t, sayStep("Теңдеу:\n[Реакция: 2H₂ + O₂ → 2H₂O]"))
	out = Handle(context.Background(), s, groupIn(nextChat(true), nextChat(false), "Сива, сутегі жану теңдеуі"))
	if len(out) != 1 || !strings.Contains(out[0].Text, "2H₂O") {
		t.Fatalf("chemistry: %+v", out)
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
