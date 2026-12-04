package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func lastReact(c []string) string {
	for i := len(c) - 1; i >= 0; i-- {
		if strings.HasPrefix(c[i], "react:") {
			return c[i]
		}
	}
	return ""
}

func TestReactionOnlyReplySendsOnlyTheReaction(t *testing.T) {
	o := fastOpts()
	o.AckAfter = time.Minute
	withOpts(t, o)
	for _, in := range []Incoming{
		{ID: "R1", Chat: "1@s.whatsapp.net", Sender: "1@s.whatsapp.net", Text: "рахмет"},
		{ID: "R2", Chat: "g@g.us", Sender: "1@s.whatsapp.net", Group: true, Mentioned: true, Text: "Сива, рахмет"},
	} {
		tr := &uxTransport{}
		handle(context.Background(), quietLog, apiReplying(t, 0, `{"replies":[{"reaction":"❤️"}]}`), tr, in)
		c := tr.snapshot()
		if count(c, "send") != 0 || count(c, "react:❤️") != 1 || lastReact(c) != "react:❤️" {
			t.Fatalf("%s: %v", in.ID, c)
		}
	}
}

func TestReactionWithTextSendsBoth(t *testing.T) {
	o := fastOpts()
	o.AckAfter = time.Minute
	withOpts(t, o)
	tr := &uxTransport{}
	handle(context.Background(), quietLog, apiReplying(t, 0, `{"replies":[{"text":"Құттықтаймын!","reaction":"🎉","quote":true}]}`), tr,
		Incoming{ID: "R3", Chat: "g@g.us", Sender: "1@s.whatsapp.net", Group: true, Mentioned: true, Text: "Сива, тапсырдым!"})
	c := tr.snapshot()
	if count(c, "send") != 1 || tr.sent[0].Text != "Құттықтаймын!" || tr.sent[0].QuoteID != "R3" || count(c, "react:🎉") != 1 || lastReact(c) != "react:🎉" {
		t.Fatalf("both: %v %+v", c, tr.sent)
	}
}

func TestReactionSurvivesFinishAfterAck(t *testing.T) {
	for _, mode := range []string{ackRemove, ackDone} {
		o := fastOpts()
		o.AckMode = mode
		withOpts(t, o)
		tr := &uxTransport{}
		// slow work: the 👀 ack goes up first, then the reply's reaction replaces it and nothing clears it afterwards
		handle(context.Background(), quietLog, apiReplying(t, 120*time.Millisecond, `{"replies":[{"text":"ok","reaction":"👍"}]}`), tr,
			Incoming{ID: "R4", Chat: "1@s.whatsapp.net", Sender: "1@s.whatsapp.net", Text: "рахмет, көмектестің"})
		c := tr.snapshot()
		if count(c, "react:👀") != 1 || lastReact(c) != "react:👍" || count(c, "react:") != 0 || count(c, "react:✅") != 0 || count(c, "send") != 1 {
			t.Fatalf("mode %q: %v", mode, c)
		}
		if count(c, "typing:off") != 1 {
			t.Fatalf("mode %q: typing not stopped: %v", mode, c)
		}
	}
}

func TestReactionWithoutPresenceWorkGoesDirectly(t *testing.T) {
	withOpts(t, transportOpts{}) // every presence feature off: no work runs, the reaction still goes
	tr := &uxTransport{}
	handle(context.Background(), quietLog, apiReplying(t, 0, `{"replies":[{"text":"ok","reaction":"🙏"}]}`), tr,
		Incoming{ID: "R5", Chat: "1@s.whatsapp.net", Sender: "1@s.whatsapp.net", Text: "кешір"})
	if c := tr.snapshot(); count(c, "send") != 1 || count(c, "react:🙏") != 1 {
		t.Fatalf("direct: %v", c)
	}
}

func TestReactionErrorKeepsTextAndLogsKindOnly(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	o := fastOpts()
	withOpts(t, o)
	tr := &uxTransport{failOn: "react:🎉"}
	handle(context.Background(), log, apiReplying(t, 120*time.Millisecond, `{"replies":[{"text":"Жарайсың, құпия мәтін","reaction":"🎉"}]}`), tr,
		Incoming{ID: "R6", Chat: "1@s.whatsapp.net", Sender: "1@s.whatsapp.net", Text: "мен жеңдім"})
	c := tr.snapshot()
	if count(c, "send") != 1 || tr.sent[0].Text != "Жарайсың, құпия мәтін" {
		t.Fatalf("text lost: %v", c)
	}
	// the failed final reaction does not leave the 👀 behind
	if count(c, "react:👀") != 1 || lastReact(c) != "react:" {
		t.Fatalf("ack cleanup: %v", c)
	}
	out := buf.String()
	if !strings.Contains(out, "reaction failed") || !strings.Contains(out, "kind=send") {
		t.Fatalf("log: %s", out)
	}
	for _, leak := range []string{"құпия", "жеңдім", "boom", "1@s.whatsapp.net"} {
		if strings.Contains(out, leak) {
			t.Fatalf("log leaks %q: %s", leak, out)
		}
	}
	// without presence work the failure is logged the same way and the text is still sent
	buf.Reset()
	withOpts(t, transportOpts{})
	tr = &uxTransport{failOn: "react:🎉"}
	handle(context.Background(), log, apiReplying(t, 0, `{"replies":[{"text":"ok","reaction":"🎉"}]}`), tr, Incoming{ID: "R7", Chat: "1@s.whatsapp.net", Text: "x"})
	if count(tr.snapshot(), "send") != 1 || !strings.Contains(buf.String(), "kind=send") {
		t.Fatalf("direct failure: %v %s", tr.snapshot(), buf.String())
	}
}

func TestReactionOutsideAllowListIsNotSent(t *testing.T) {
	o := fastOpts()
	o.AckAfter = time.Minute
	withOpts(t, o)
	tr := &uxTransport{}
	handle(context.Background(), quietLog, apiReplying(t, 0, `{"replies":[{"text":"ok","reaction":"🤡"},{"reaction":"long text here"}]}`), tr,
		Incoming{ID: "R8", Chat: "1@s.whatsapp.net", Text: "x"})
	if c := tr.snapshot(); lastReact(c) != "" || count(c, "send") != 1 {
		t.Fatalf("not allow-listed: %v", c)
	}
}

func TestReactionReplyWithoutPresencerIsHarmless(t *testing.T) {
	tr := progressTransport{sent: make(chan Outgoing, 3)}
	handle(context.Background(), quietLog, apiReplying(t, 0, `{"replies":[{"reaction":"👍"}]}`), tr, Incoming{ID: "R9", Chat: "1@s.whatsapp.net", Text: "x"})
	if len(tr.sent) != 0 {
		t.Fatal("a reaction-only reply sent a message")
	}
}

func TestReplyReactionJSON(t *testing.T) {
	var r Reply
	if err := json.Unmarshal([]byte(`{"text":"x","reaction":"👍"}`), &r); err != nil || r.Reaction != "👍" || r.Text != "x" {
		t.Fatalf("decode: %+v %v", r, err)
	}
	// an old API reply has no reaction
	r = Reply{}
	if err := json.Unmarshal([]byte(`{"text":"x"}`), &r); err != nil || r.Reaction != "" {
		t.Fatalf("old API: %+v", r)
	}
	raw, _ := json.Marshal(Reply{Reaction: "🔥"})
	if string(raw) != `{"reaction":"🔥"}` {
		t.Fatalf("encode: %s", raw)
	}
}

func TestTextSendFailureSkipsStickerAndReaction(t *testing.T) {
	for _, o := range []transportOpts{{}, fastOpts()} {
		withOpts(t, o)
		tr := &stickerTransport{upload: okUpload}
		tr.failSend = true
		handle(context.Background(), quietLog, apiReplying(t, 0, stickerBody(t, "Сәттілік!", "🔥")), tr,
			Incoming{ID: "F1", Chat: "1@s.whatsapp.net", Sender: "1@s.whatsapp.net", Text: "ертең емтихан"})
		for _, m := range tr.sent {
			if m.Sticker != nil {
				t.Fatalf("sticker after a failed text: %+v", tr.sent)
			}
		}
		if count(tr.snapshot(), "react:🔥") != 0 {
			t.Fatalf("reaction after a failed text: %v", tr.snapshot())
		}
	}
	// a cancelled context during the bubbles: no reaction either
	o := fastOpts()
	o.Split, o.AckAfter = true, time.Minute
	withOpts(t, o)
	old := bubbleGap
	bubbleGap = func() time.Duration { return time.Hour }
	t.Cleanup(func() { bubbleGap = old })
	long := strings.Repeat("Бірінші абзац мәтіні. ", 40) + "\n\n" + strings.Repeat("Екінші абзац мәтіні. ", 40)
	body, _ := json.Marshal(map[string]any{"replies": []any{map[string]any{"text": long, "reaction": "👍"}}})
	ctx, cancel := context.WithCancel(context.Background())
	tr := &uxTransport{}
	api := apiReplying(t, 0, string(body))
	go func() {
		for count(tr.snapshot(), "send") == 0 {
			time.Sleep(5 * time.Millisecond)
		}
		cancel()
	}()
	handle(ctx, quietLog, api, tr, Incoming{ID: "F2", Chat: "1@s.whatsapp.net", Sender: "1@s.whatsapp.net", Text: "x"})
	if c := tr.snapshot(); count(c, "react:👍") != 0 || count(c, "send") != 1 {
		t.Fatalf("cancelled: %v", c)
	}
}

func TestReactionTargetsTheLastMergedMessage(t *testing.T) {
	o := fastOpts()
	withOpts(t, o)
	tr := &uxTransport{}
	first := Incoming{ID: "M1", Chat: "1@s.whatsapp.net", Sender: "1@s.whatsapp.net", Text: "сәлем"}
	wk := startWork(context.Background(), quietLog, tr, first) // the window's presence starts on its first message
	merged := mergeIncoming([]Incoming{first, {ID: "M2", Chat: "1@s.whatsapp.net", Sender: "1@s.whatsapp.net", Text: "рахмет"}})
	if merged.ID != "M2" {
		t.Fatalf("merged identity: %s", merged.ID)
	}
	handleQueued(context.Background(), quietLog, apiReplying(t, 120*time.Millisecond, `{"replies":[{"text":"ok","reaction":"👍"}]}`), tr, merged, wk)
	tr.mu.Lock()
	got := strings.Join(tr.targets, " ")
	tr.mu.Unlock()
	// the ack went up on the first message and is cleared there; the reply's reaction goes on the last one (the one quoted)
	if got != "M1:👀 M2:👍 M1:" {
		t.Fatalf("reaction targets: %s", got)
	}
}
