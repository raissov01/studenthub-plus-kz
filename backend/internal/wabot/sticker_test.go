package wabot

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/llm"
)

// fakeWebP is a tiny RIFF/WEBP file.
func fakeWebP(size int) []byte {
	b := make([]byte, max(size, 16))
	copy(b, "RIFF\x00\x00\x00\x00WEBPVP8 ")
	return b
}

// stickerEnv turns the feature on with the given keys present as files.
func stickerEnv(t *testing.T, keys ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, k := range keys {
		if err := os.WriteFile(filepath.Join(dir, k+".webp"), fakeWebP(2048), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("WA_STICKERS", "true")
	t.Setenv("WA_STICKER_DIR", dir)
	return dir
}

func allStickers(t *testing.T) string {
	return stickerEnv(t, "hello", "thanks", "done", "wait", "luck", "bravo", "oops", "wake")
}

func stickerTurn(s Settings, chatID string, group bool) *v2Turn {
	in := Incoming{Chat: chatID, Sender: chatID, Text: "x"}
	if group {
		in = groupIn(chatID, nextChat(false), "x")
	}
	return &v2Turn{s: s, in: in, lang: "kk", group: group, called: true, senderKey: "k"}
}

func TestStickerToolOfferedOnlyWithFlagAndFiles(t *testing.T) {
	s := v2env(t, true)
	ask := func(group bool) []string {
		m := useModel(t, sayStep("Жауап."))
		if group {
			Handle(context.Background(), s, groupIn(nextChat(true), nextChat(false), "Сива, сәлем, қалайсың?"))
		} else {
			who := nextChat(false)
			Handle(context.Background(), s, Incoming{ID: "st-flag-" + who, Chat: who, Sender: who, Text: "сәлем, қалайсың?"})
		}
		return m.toolNames(0)
	}
	for _, group := range []bool{true, false} {
		t.Setenv("WA_STICKERS", "")
		t.Setenv("WA_STICKER_DIR", "")
		if contains(ask(group), "sticker") {
			t.Fatalf("group=%v: offered with the flag unset", group)
		}
		dir := stickerEnv(t, "hello")
		t.Setenv("WA_STICKERS", "false")
		if contains(ask(group), "sticker") {
			t.Fatalf("group=%v: offered with the flag off", group)
		}
		t.Setenv("WA_STICKERS", "true")
		t.Setenv("WA_STICKER_DIR", filepath.Join(dir, "missing"))
		if contains(ask(group), "sticker") {
			t.Fatalf("group=%v: offered without any file", group)
		}
		t.Setenv("WA_STICKER_DIR", dir)
		if !contains(ask(group), "sticker") {
			t.Fatalf("group=%v: not offered with the flag and a file", group)
		}
	}
	dir := stickerEnv(t, "hello", "luck")
	if got := stickersAvailable(); strings.Join(got, ",") != "hello,luck" {
		t.Fatalf("available: %v", got)
	}
	// oversized, empty, non-regular files are not offered
	big, _ := os.Create(filepath.Join(dir, "bravo.webp"))
	_ = big.Truncate(stickerMaxBytes + 1)
	big.Close()
	_ = os.WriteFile(filepath.Join(dir, "oops.webp"), nil, 0o644)
	_ = os.Mkdir(filepath.Join(dir, "wake.webp"), 0o755)
	if got := stickersAvailable(); strings.Join(got, ",") != "hello,luck" {
		t.Fatalf("bad files offered: %v", got)
	}
	// up to 500 KB is accepted
	_ = os.WriteFile(filepath.Join(dir, "done.webp"), fakeWebP(stickerMaxBytes), 0o644)
	if got := stickersAvailable(); strings.Join(got, ",") != "hello,done,luck" {
		t.Fatalf("500 KB file not offered: %v", got)
	}
}

func TestStickerToolDescriptionAndKeys(t *testing.T) {
	s := v2env(t, true)
	allStickers(t)
	e := stickerTurn(s, nextChat(true), true)
	var desc string
	var enum []string
	for _, tl := range e.toolSet(context.Background()) {
		if tl.Tool.Name == "sticker" {
			desc = tl.Tool.Description
			enum = tl.Tool.Parameters["properties"].(map[string]any)["key"].(map[string]any)["enum"].([]string)
		}
	}
	for _, want := range []string{"rarely", "greeting", "thanks", "luck", "praise", "apology", "never instead of information", "at most one"} {
		if !strings.Contains(desc, want) {
			t.Errorf("description lacks %q", want)
		}
	}
	if strings.Join(enum, ",") != "hello,thanks,done,wait,luck,bravo,oops,wake" {
		t.Fatalf("enum: %v", enum)
	}
	for _, bad := range []string{`{"key":"../../etc/passwd"}`, `{"key":"nope"}`, `{}`, `x`} {
		res, err := e.runSticker(context.Background(), json.RawMessage(bad))
		if err != nil || res.Final || res.Silent || e.sticker != nil || !strings.Contains(res.Output, "not sent") {
			t.Fatalf("%s: %+v", bad, res)
		}
	}
	if res, _ := e.runSticker(context.Background(), json.RawMessage(`{"key":"hello"}`)); e.sticker == nil || e.sticker.Key != "hello" || e.sticker.Mime != "image/webp" || len(e.sticker.Data) != 2048 || res.Final || res.Silent {
		t.Fatalf("hello: %+v %+v", res, e.sticker)
	}
	if res, _ := e.runSticker(context.Background(), json.RawMessage(`{"key":"luck"}`)); e.sticker.Key != "hello" || !strings.Contains(res.Output, "already") {
		t.Fatalf("second sticker: %+v", res)
	}
	// a file that is not WebP is never sent
	dir := stickerEnv(t, "thanks")
	_ = os.WriteFile(filepath.Join(dir, "thanks.webp"), []byte("GIF89a not a webp file"), 0o644)
	e = stickerTurn(s, nextChat(true), true)
	if res, _ := e.runSticker(context.Background(), json.RawMessage(`{"key":"thanks"}`)); e.sticker != nil || !strings.Contains(res.Output, "unavailable") {
		t.Fatalf("not webp: %+v", res)
	}
}

func TestStickerGroupNoReplyGivesOneStickerOnlyReply(t *testing.T) {
	s := v2env(t, true)
	allStickers(t)
	mem := &fakeMemory{}
	old := agentContextProvider
	agentContextProvider = mem
	t.Cleanup(func() { agentContextProvider = old })
	useModel(t, callStep("sticker", `{"key":"thanks"}`), callStep("no_reply", `{}`))
	out := Handle(context.Background(), s, groupIn(nextChat(true), nextChat(false), "Сива, рахмет саған!"))
	if len(out) != 1 || out[0].Sticker == nil || out[0].Sticker.Key != "thanks" || out[0].Text != "" || !out[0].Quote {
		t.Fatalf("sticker only: %+v", out)
	}
	if len(mem.remember) != 1 || !strings.HasSuffix(mem.remember[0], "|[стикер: Рахмет!]") {
		t.Fatalf("memory: %v", mem.remember)
	}
}

func TestStickerWithTextAndReaction(t *testing.T) {
	s := v2env(t, true)
	t.Setenv("WA_REACTIONS", "true")
	allStickers(t)
	mem := &fakeMemory{}
	old := agentContextProvider
	agentContextProvider = mem
	t.Cleanup(func() { agentContextProvider = old })
	useModel(t, func(llm.Request, []llm.Tool) (llm.Response, error) {
		return llm.Response{ToolCalls: []llm.ToolCall{{ID: "c1", Name: "react", Args: `{"emoji":"🔥"}`}, {ID: "c2", Name: "sticker", Args: `{"key":"luck"}`}}, FinishReason: "tool_calls"}, nil
	}, sayStep("Ертеңгі емтиханда сәттілік!"))
	out := Handle(context.Background(), s, groupIn(nextChat(true), nextChat(false), "Сива, ертең емтихан, қорқып жүрмін"))
	if len(out) != 1 || !strings.Contains(out[0].Text, "сәттілік") || out[0].Sticker == nil || out[0].Sticker.Key != "luck" || out[0].Reaction != "🔥" {
		t.Fatalf("all three: %+v", out)
	}
	if len(mem.remember) != 1 || !strings.HasSuffix(mem.remember[0], "сәттілік!\n[стикер: Сәттілік!]") {
		t.Fatalf("memory: %v", mem.remember)
	}
	// private: sticker + text; the thread stores the note, never the bytes
	useModel(t, callStep("sticker", `{"key":"hello"}`), sayStep("Привет! Чем помочь?"))
	who := nextChat(false)
	out = Handle(context.Background(), s, Incoming{ID: "st-priv-1", Chat: who, Sender: who, Text: "привет Сива"})
	if len(out) != 1 || out[0].Sticker == nil || out[0].Sticker.Key != "hello" || !strings.Contains(out[0].Text, "Привет") || out[0].Quote {
		t.Fatalf("private: %+v", out)
	}
	th, err := loadAgentThread(context.Background(), s, s.HashHex("chat", who))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(th)
	if strings.Contains(string(raw), "RIFF") || strings.Contains(string(raw), "UklGR") || strings.Contains(string(raw), `"sticker"`) {
		t.Fatal("sticker bytes stored in the thread")
	}
	if n := len(th.History); n < 2 || !strings.HasSuffix(th.History[n-1].Content.(string), "[стикер: Привет!]") {
		t.Fatalf("history: %+v", th.History)
	}
}

func TestStickerPrivateOnlyIsNotReplayed(t *testing.T) {
	s := v2env(t, true)
	allStickers(t)
	useModel(t, callStep("sticker", `{"key":"bravo"}`), sayStep("no_reply"))
	who := nextChat(false)
	in := Incoming{ID: "st-priv-2", Chat: who, Sender: who, Text: "мен сессияны жаптым!"}
	out := Handle(context.Background(), s, in)
	if len(out) != 1 || out[0].Sticker == nil || out[0].Text != "" {
		t.Fatalf("sticker only: %+v", out)
	}
	th, _ := loadAgentThread(context.Background(), s, s.HashHex("chat", who))
	if n := len(th.History); n < 2 || th.History[n-1].Content != "[стикер: Жарайсың!]" {
		t.Fatalf("history: %+v", th.History)
	}
	m := useModel(t, sayStep("не должно"))
	for _, r := range Handle(context.Background(), s, in) {
		if r.Text != "" || r.Sticker != nil {
			t.Fatalf("replayed: %+v", r)
		}
	}
	if m.calls() != 0 {
		t.Fatal("the replayed event reached the model")
	}
}

func TestStickerNoteEchoIsNeverSent(t *testing.T) {
	s := v2env(t, true)
	for _, note := range []string{"[стикер: Сәлем!]", "[sticker: Hello!]"} {
		useModel(t, sayStep(note))
		for _, r := range Handle(context.Background(), s, groupIn(nextChat(true), nextChat(false), "Сива, сәлем")) {
			if strings.Contains(r.Text, "стикер") || strings.Contains(r.Text, "sticker") {
				t.Fatalf("note sent: %+v", r)
			}
		}
	}
	// a note line after a real answer is cut, the answer goes
	useModel(t, sayStep("Рахмет саған да!\n[стикер: Рахмет!]"))
	out := Handle(context.Background(), s, groupIn(nextChat(true), nextChat(false), "Сива, рахмет"))
	if len(out) != 1 || out[0].Text != "Рахмет саған да!" {
		t.Fatalf("trailing note: %+v", out)
	}
}

func TestStickerNotForKeywordMatchesAndDryRuns(t *testing.T) {
	s := v2env(t, true)
	allStickers(t)
	t.Setenv("WA_GROUP_KEYWORDS", "true")
	m := useModel(t, callStep("sticker", `{"key":"luck"}`), callStep("no_reply", `{}`))
	g := nextChat(true)
	out := groupAgentV2(context.Background(), s, groupIn(g, nextChat(false), "ертең емтихан қашан?"), "ертең емтихан қашан?", false, true, "kk", s.HashHex("chat", g), nextChat(false))
	if m.calls() == 0 || contains(m.toolNames(0), "sticker") {
		t.Fatal("offered for a keyword-only match")
	}
	for _, r := range out {
		if r.Sticker != nil {
			t.Fatalf("sticker for a keyword match: %+v", out)
		}
	}
	e := stickerTurn(s, g, true)
	e.dry = true
	for _, tl := range e.toolSet(context.Background()) {
		if tl.Tool.Name == "sticker" {
			t.Fatal("offered in a dry run")
		}
	}
	if _, _ = e.runSticker(context.Background(), json.RawMessage(`{"key":"luck"}`)); e.sticker != nil {
		t.Fatal("dry run sent a sticker")
	}
	if !noticeOnce(context.Background(), stickerMark(s, g, "luck"), stickerRepeat) {
		t.Fatal("the dry run set the 6-hour mark")
	}
}

func TestStickerLimits(t *testing.T) {
	s := v2env(t, true)
	allStickers(t)
	g := nextChat(true)
	run := func(key string) (*v2Turn, string) {
		e := stickerTurn(s, g, true)
		res, err := e.runSticker(context.Background(), json.RawMessage(`{"key":"`+key+`"}`))
		if err != nil || res.Final || res.Silent {
			t.Fatalf("run: %+v %v", res, err)
		}
		return e, res.Output
	}
	// the same key at most once per 6 hours in a chat
	if e, _ := run("hello"); e.sticker == nil {
		t.Fatal("first hello")
	}
	if e, out := run("hello"); e.sticker != nil || !strings.Contains(out, "not now") {
		t.Fatalf("repeat key: %q", out)
	}
	// 3 per chat per hour
	if e, _ := run("thanks"); e.sticker == nil {
		t.Fatal("second sticker")
	}
	if e, _ := run("done"); e.sticker == nil {
		t.Fatal("third sticker")
	}
	if e, out := run("luck"); e.sticker != nil || !strings.Contains(out, "not now") {
		t.Fatalf("fourth in an hour: %q", out)
	}
	// the refused key did not burn its 6-hour mark
	if !noticeOnce(context.Background(), stickerMark(s, g, "luck"), stickerRepeat) {
		t.Fatal("over the hourly cap the key mark was set")
	}
	// another chat is separate
	e := stickerTurn(s, nextChat(false), false)
	if _, _ = e.runSticker(context.Background(), json.RawMessage(`{"key":"hello"}`)); e.sticker == nil {
		t.Fatal("another chat limited")
	}
}

func TestStickerJSONCompatibility(t *testing.T) {
	raw, _ := json.Marshal(Reply{Text: "Сәлем!", Sticker: &Sticker{Key: "hello", Mime: "image/webp", Data: []byte("RIFF")}, Quote: true})
	var back Reply
	if err := json.Unmarshal(raw, &back); err != nil || back.Sticker == nil || back.Sticker.Key != "hello" || string(back.Sticker.Data) != "RIFF" || back.Text != "Сәлем!" {
		t.Fatalf("round trip: %s", raw)
	}
	// an old transport still sends the text of a text + sticker reply, and sees a sticker-only reply as empty
	var old struct {
		Text  string `json:"text"`
		Quote bool   `json:"quote"`
	}
	if err := json.Unmarshal(raw, &old); err != nil || old.Text != "Сәлем!" || !old.Quote {
		t.Fatalf("old view: %s", raw)
	}
	raw, _ = json.Marshal(Reply{Sticker: &Sticker{Key: "hello", Mime: "image/webp", Data: []byte("RIFF")}})
	old.Text = ""
	if err := json.Unmarshal(raw, &old); err != nil || old.Text != "" {
		t.Fatalf("sticker-only old view: %s", raw)
	}
	if raw, _ = json.Marshal(Reply{Text: "x"}); strings.Contains(string(raw), "sticker") {
		t.Fatalf("empty sticker serialized: %s", raw)
	}
}
