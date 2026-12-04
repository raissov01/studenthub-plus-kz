package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

var quietLog = slog.New(slog.NewTextHandler(io.Discard, nil))

// uxTransport records presence calls and sends; it implements Presencer.
type uxTransport struct {
	Transport
	mu       sync.Mutex
	calls    []string
	sent     []Outgoing
	failOn   string
	targets  []string // message id + emoji of each React call
	failSend bool     // every Send fails (after being recorded)
}

func (u *uxTransport) rec(s string) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.calls = append(u.calls, s)
	if u.failOn == s {
		return fmt.Errorf("boom")
	}
	return nil
}
func (u *uxTransport) Typing(_ context.Context, _ Incoming, on bool) error {
	if on {
		return u.rec("typing:on")
	}
	return u.rec("typing:off")
}
func (u *uxTransport) MarkRead(context.Context, Incoming) error { return u.rec("read") }
func (u *uxTransport) React(_ context.Context, in Incoming, e string) error {
	u.mu.Lock()
	u.targets = append(u.targets, in.ID+":"+e)
	u.mu.Unlock()
	return u.rec("react:" + e)
}
func (u *uxTransport) Send(_ context.Context, _ string, m Outgoing) error {
	u.mu.Lock()
	u.sent = append(u.sent, m)
	u.calls = append(u.calls, "send")
	fail := u.failSend
	u.mu.Unlock()
	if fail {
		return fmt.Errorf("send boom")
	}
	return nil
}
func (u *uxTransport) snapshot() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]string(nil), u.calls...)
}
func count(c []string, s string) int {
	n := 0
	for _, x := range c {
		if x == s {
			n++
		}
	}
	return n
}

func withOpts(t *testing.T, o transportOpts) {
	t.Helper()
	old := topts
	topts = o
	t.Cleanup(func() { topts = old })
}

func fastOpts() transportOpts {
	return transportOpts{Typing: true, Read: true, AckMode: ackRemove, AckAfter: 40 * time.Millisecond, TypingEvery: 25 * time.Millisecond, TypingMax: time.Minute}
}

func apiReplying(t *testing.T, delay time.Duration, body string) *API {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(delay)
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return NewAPI(srv.URL, testSecret)
}

func TestPresenceReadTypingAndCleanup(t *testing.T) {
	withOpts(t, fastOpts())
	tr := &uxTransport{}
	api := apiReplying(t, 120*time.Millisecond, `{"replies":[{"text":"ok"}]}`)
	handle(context.Background(), quietLog, api, tr, Incoming{ID: "A1", Chat: "1@s.whatsapp.net", Text: "сәлем"})
	c := tr.snapshot()
	if c[0] != "read" || c[1] != "typing:on" {
		t.Fatalf("order: %v", c)
	}
	if count(c, "typing:on") < 3 {
		t.Fatalf("typing was not refreshed during a slow request: %v", c)
	}
	if count(c, "react:👀") != 1 || count(c, "react:") != 1 {
		t.Fatalf("ack reaction not set and removed once: %v", c)
	}
	if c[len(c)-1] != "react:" && c[len(c)-2] != "typing:off" {
		t.Fatalf("cleanup: %v", c)
	}
	if count(c, "typing:off") != 1 {
		t.Fatalf("typing not stopped once: %v", c)
	}
}

func TestPresenceFastReplyHasNoAckReaction(t *testing.T) {
	o := fastOpts()
	o.AckAfter = time.Minute
	withOpts(t, o)
	tr := &uxTransport{}
	api := apiReplying(t, 0, `{"replies":[{"text":"ok"}]}`)
	handle(context.Background(), quietLog, api, tr, Incoming{ID: "A1", Chat: "1@s.whatsapp.net", Text: "x"})
	for _, c := range tr.snapshot() {
		if strings.HasPrefix(c, "react") {
			t.Fatalf("reaction on a fast reply: %v", tr.snapshot())
		}
	}
}

func TestPresenceAckDoneModeAndProgressTrigger(t *testing.T) {
	o := fastOpts()
	o.AckMode = ackDone
	o.AckAfter = time.Minute
	withOpts(t, o)
	tr := &uxTransport{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-ndjson")
		fmt.Fprintln(w, `{"progress":{"text":"квиз жасалып жатыр"}}`)
		w.(http.Flusher).Flush()
		time.Sleep(80 * time.Millisecond)
		fmt.Fprintln(w, `{"replies":[{"text":"дайын"}]}`)
	}))
	defer srv.Close()
	handle(context.Background(), quietLog, NewAPI(srv.URL, testSecret), tr, Incoming{ID: "A1", Chat: "1@s.whatsapp.net", Text: "квиз"})
	c := tr.snapshot()
	if count(c, "react:👀") != 1 || count(c, "react:✅") != 1 || count(c, "react:") != 0 {
		t.Fatalf("done mode: %v", c)
	}
}

func TestPresenceOnlyForProcessedMessages(t *testing.T) {
	withOpts(t, fastOpts())
	cases := map[string]Incoming{
		"group, not addressed": {ID: "1", Chat: "g@g.us", Group: true, Text: "бәріне сәлем"},
		"group, forwarded":     {ID: "1", Chat: "g@g.us", Group: true, Text: "сива бұл не", Forwarded: true},
		"own message":          {ID: "1", Chat: "1@s.whatsapp.net", Text: "x", FromMe: true},
		"no id":                {Chat: "1@s.whatsapp.net", Text: "x"},
		"joined":               {ID: "1", Chat: "g@g.us", Group: true, Joined: true},
	}
	for name, in := range cases {
		tr := &uxTransport{}
		w := startWork(context.Background(), quietLog, tr, in)
		time.Sleep(60 * time.Millisecond)
		w.Finish()
		if c := tr.snapshot(); len(c) != 0 {
			t.Errorf("%s: presence sent: %v", name, c)
		}
	}
	for name, in := range map[string]Incoming{
		"group mention": {ID: "1", Chat: "g@g.us", Group: true, Text: "x", Mentioned: true},
		"group reply":   {ID: "1", Chat: "g@g.us", Group: true, Text: "x", ReplyToBot: true},
		"group name":    {ID: "1", Chat: "g@g.us", Group: true, Text: "Сива, ертең сабақ бар ма?"},
		"private":       {ID: "1", Chat: "1@s.whatsapp.net", Text: "x"},
	} {
		tr := &uxTransport{}
		w := startWork(context.Background(), quietLog, tr, in)
		time.Sleep(30 * time.Millisecond)
		w.Finish()
		if c := tr.snapshot(); count(c, "read") != 1 || count(c, "typing:off") != 1 {
			t.Errorf("%s: %v", name, c)
		}
	}
}

func TestPresenceFlagsAndFailures(t *testing.T) {
	o := fastOpts()
	o.Typing, o.AckMode = false, ackOff
	withOpts(t, o)
	tr := &uxTransport{}
	w := startWork(context.Background(), quietLog, tr, Incoming{ID: "1", Chat: "1@s.whatsapp.net", Text: "x"})
	time.Sleep(30 * time.Millisecond)
	w.Finish()
	if c := tr.snapshot(); len(c) != 1 || c[0] != "read" {
		t.Fatalf("only read expected: %v", c)
	}
	// a failing typing call is never followed by a «paused» that was not preceded by a shown indicator
	o = fastOpts()
	withOpts(t, o)
	tr = &uxTransport{failOn: "typing:on"}
	w = startWork(context.Background(), quietLog, tr, Incoming{ID: "1", Chat: "1@s.whatsapp.net", Text: "x"})
	time.Sleep(30 * time.Millisecond)
	w.Finish()
	if count(tr.snapshot(), "typing:off") != 0 {
		t.Fatalf("paused sent without composing: %v", tr.snapshot())
	}
	// transports without Presencer and the zero options do nothing and never panic
	withOpts(t, transportOpts{})
	startWork(context.Background(), quietLog, progressTransport{}, Incoming{ID: "1", Chat: "c"}).Finish()
	noWork.Finish()
	noWork.Pulse(context.Background())
	noWork.Slow()
}

func TestSplitBubbles(t *testing.T) {
	para := func(s string, n int) string { return strings.Repeat(s+" ", n) }
	a, b, c, d := para("а", 150), para("б", 150), para("в", 150), para("г", 150)
	long := strings.Join([]string{a, b, c, d}, "\n\n")
	parts := splitBubbles(long)
	if len(parts) != 3 {
		t.Fatalf("want 3 bubbles, got %d", len(parts))
	}
	if strings.Join(parts, "\n\n") != long {
		t.Fatal("order or content changed")
	}
	if got := splitBubbles("қысқа жауап\n\nекінші абзац"); len(got) != 1 {
		t.Fatal("short reply split")
	}
	if got := splitBubbles(para("x", 400)); len(got) != 1 {
		t.Fatal("single paragraph split")
	}
	// a list stays glued to its intro, a code block is never cut
	list := "Міне тізім:\n\n1. бірінші\n2. екінші\n\n3. үшінші"
	code := "Код:\n\n```go\nfunc a() {}\n\nfunc b() {}\n```"
	text := a + "\n\n" + list + "\n\n" + b + "\n\n" + code + "\n\n" + c
	parts = splitBubbles(text)
	if len(parts) > 3 || strings.Join(parts, "\n\n") != text {
		t.Fatalf("bad split: %d", len(parts))
	}
	for _, p := range parts {
		if strings.Count(p, "```")%2 != 0 {
			t.Fatal("code block cut")
		}
		if strings.Contains(p, "1. бірінші") && !strings.Contains(p, "Міне тізім:") {
			t.Fatal("list separated from its intro")
		}
		if strings.Contains(p, "3. үшінші") && !strings.Contains(p, "1. бірінші") {
			t.Fatal("list cut")
		}
	}
}

func TestHandleSplitsPrivateRepliesOnly(t *testing.T) {
	o := transportOpts{Split: true}
	withOpts(t, o)
	old := bubbleGap
	bubbleGap = func() time.Duration { return time.Millisecond }
	defer func() { bubbleGap = old }()
	long := strings.Repeat("сөз ", 160) + "\n\n" + strings.Repeat("тағы ", 160) + "\n\n" + strings.Repeat("соңы ", 160)
	body := fmt.Sprintf(`{"replies":[{"text":%q,"quote":true}]}`, long)
	api := apiReplying(t, 0, body)
	tr := &uxTransport{}
	handle(context.Background(), quietLog, api, tr, Incoming{ID: "A1", Chat: "1@s.whatsapp.net", Sender: "1@s.whatsapp.net", Text: "ұзақ түсіндір"})
	if len(tr.sent) != 3 || tr.sent[0].QuoteID != "A1" || tr.sent[1].QuoteID != "" || tr.sent[2].QuoteID != "" {
		t.Fatalf("private split wrong: %d bubbles", len(tr.sent))
	}
	tr = &uxTransport{}
	handle(context.Background(), quietLog, api, tr, Incoming{ID: "A1", Chat: "g@g.us", Group: true, Mentioned: true, Text: "x"})
	if len(tr.sent) != 1 {
		t.Fatal("group reply was split")
	}
}

// ---- voice ----

func audioEvent(group, mention bool, seconds uint32) (*waE2E.Message, *waE2E.ContextInfo) {
	ci := &waE2E.ContextInfo{}
	if mention {
		ci.MentionedJID = []string{botPN.String()}
	}
	return &waE2E.Message{AudioMessage: &waE2E.AudioMessage{PTT: proto.Bool(true), Seconds: proto.Uint32(seconds), FileLength: proto.Uint64(5000), Mimetype: proto.String("audio/ogg; codecs=opus"), ContextInfo: ci}}, ci
}

func TestParseVoiceGating(t *testing.T) {
	withOpts(t, transportOpts{VoiceIn: true})
	priv := func(msg *waE2E.Message) (Incoming, bool) {
		e := group(msg)
		e.Info.IsGroup = false
		e.Info.Chat = types.NewJID("77009998877", types.DefaultUserServer)
		e.Info.Sender = e.Info.Chat
		return parseMessage(e, self, nil)
	}
	m, _ := audioEvent(false, false, 5)
	if in, ok := priv(m); !ok || in.audioMessage == nil || in.Text != "" {
		t.Fatal("private voice note not accepted")
	}
	// group: unaddressed is ignored, mention is accepted
	m, _ = audioEvent(true, false, 5)
	if _, ok := parseMessage(group(m), self, nil); ok {
		t.Fatal("unaddressed group voice accepted")
	}
	m, _ = audioEvent(true, true, 5)
	if in, ok := parseMessage(group(m), self, nil); !ok || in.audioMessage == nil || !in.Mentioned {
		t.Fatal("mentioned group voice rejected")
	}
	m, ci := audioEvent(true, false, 5)
	ci.Participant = proto.String(botPN.String())
	if in, ok := parseMessage(group(m), self, nil); !ok || !in.ReplyToBot || in.audioMessage == nil {
		t.Fatal("reply-to-bot group voice rejected")
	}
	m, ci = audioEvent(true, true, 5)
	ci.IsForwarded = proto.Bool(true)
	if _, ok := parseMessage(group(m), self, nil); ok {
		t.Fatal("forwarded group voice accepted")
	}
	// flag off: dropped as before
	withOpts(t, transportOpts{})
	m, _ = audioEvent(false, false, 5)
	if _, ok := priv(m); ok {
		t.Fatal("voice accepted with the flag off")
	}
}

type sttFake struct {
	srv  *httptest.Server
	hits int
	mu   sync.Mutex
	resp string
	code int
	form map[string]string
}

func newSTTFake(t *testing.T, code int, resp string) *sttFake {
	f := &sttFake{resp: resp, code: code, form: map[string]string{}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.hits++
		if r.URL.Path != "/audio/transcriptions" || r.Header.Get("Authorization") != "Bearer test-key" {
			http.Error(w, "no", 404)
			return
		}
		r.ParseMultipartForm(8 << 20)
		for k, v := range r.MultipartForm.Value {
			f.form[k] = v[0]
		}
		if fh := r.MultipartForm.File["file"]; len(fh) == 1 {
			f.form["file"] = fh[0].Filename
		}
		w.WriteHeader(f.code)
		w.Write([]byte(f.resp))
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func voiceWA(f *sttFake, limit int) *WA {
	w := &WA{log: quietLog}
	w.SetVoice(NewSTT(f.srv.URL, "test-key", "gpt-4o-mini-transcribe"), newVoiceQuota(limit, 100))
	w.dl = func(context.Context, whatsmeow.DownloadableMessage) ([]byte, error) { return []byte("OggSfake"), nil }
	return w
}

func voiceIncoming(sec uint32) Incoming {
	return Incoming{ID: "V1", Chat: "1@s.whatsapp.net", Sender: "1@s.whatsapp.net", audioMessage: &waE2E.AudioMessage{Seconds: proto.Uint32(sec), FileLength: proto.Uint64(4000), Mimetype: proto.String("audio/ogg; codecs=opus")}}
}

func TestEnrichVoiceTranscribes(t *testing.T) {
	withOpts(t, transportOpts{VoiceIn: true, VoiceMaxSeconds: 120})
	f := newSTTFake(t, 200, `{"text":"  Ертең сабақ\nқайда?  "}`)
	in := voiceWA(f, 5).enrichVoice(voiceIncoming(7))
	if in.Text != "🎤 Ертең сабақ қайда?" || in.voiceErr != "" || in.audioMessage != nil {
		t.Fatalf("%+v", in)
	}
	if f.form["model"] != "gpt-4o-mini-transcribe" || f.form["language"] != "" || f.form["file"] != "voice.ogg" {
		t.Fatalf("request: %v", f.form)
	}
}

func TestEnrichVoiceFailures(t *testing.T) {
	withOpts(t, transportOpts{VoiceIn: true, VoiceMaxSeconds: 120})
	f := newSTTFake(t, 200, `{"text":"ok"}`)
	if in := voiceWA(f, 5).enrichVoice(voiceIncoming(121)); in.voiceErr != voiceErrTooLong || f.hits != 0 {
		t.Fatal("too long not rejected before any network call")
	}
	w := voiceWA(f, 2)
	for i := 0; i < 2; i++ {
		if in := w.enrichVoice(voiceIncoming(3)); in.voiceErr != "" {
			t.Fatal("quota hit early")
		}
	}
	if in := w.enrichVoice(voiceIncoming(3)); in.voiceErr != voiceErrLimit || f.hits != 2 {
		t.Fatal("daily limit not enforced")
	}
	other := voiceIncoming(3)
	other.Sender = "2@s.whatsapp.net"
	if in := w.enrichVoice(other); in.voiceErr != "" {
		t.Fatal("limit is per user")
	}
	bad := newSTTFake(t, 500, `{"error":"x"}`)
	if in := voiceWA(bad, 5).enrichVoice(voiceIncoming(3)); in.voiceErr != voiceErrFailed || in.Text != "" {
		t.Fatal("API error not reported")
	}
	empty := newSTTFake(t, 200, `{"text":"  ... "}`)
	if in := voiceWA(empty, 5).enrichVoice(voiceIncoming(3)); in.voiceErr != voiceErrFailed {
		t.Fatal("empty transcript not reported")
	}
	halluc := newSTTFake(t, 200, `{"text":"Продолжение следует..."}`)
	if in := voiceWA(halluc, 5).enrichVoice(voiceIncoming(3)); in.voiceErr != voiceErrFailed {
		t.Fatal("hallucination accepted")
	}
}

func TestVoiceQuotaResetsNextDay(t *testing.T) {
	q := newVoiceQuota(1, 10)
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, almaty)
	q.now = func() time.Time { return now }
	if !q.Allow("a") || q.Allow("a") {
		t.Fatal("per-user cap")
	}
	now = now.Add(24 * time.Hour)
	if !q.Allow("a") {
		t.Fatal("no reset on a new day")
	}
}

func TestHandleVoiceTextReachesAgentAndErrorsAreAnswered(t *testing.T) {
	var got Incoming
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = decodeInto(r, &got)
		w.Write([]byte(`{"replies":[{"text":"жауап"}]}`))
	}))
	defer srv.Close()
	tr := &uxTransport{}
	handle(context.Background(), quietLog, NewAPI(srv.URL, testSecret), tr, Incoming{ID: "1", Chat: "1@s.whatsapp.net", Text: "🎤 ертең сабақ бар ма"})
	if got.Text != "🎤 ертең сабақ бар ма" || len(tr.sent) != 1 {
		t.Fatalf("%+v", got)
	}
	got = Incoming{}
	tr = &uxTransport{}
	handle(context.Background(), quietLog, NewAPI(srv.URL, testSecret), tr, Incoming{ID: "1", Chat: "1@s.whatsapp.net", voiceErr: voiceErrLimit})
	if got.ID != "" || len(tr.sent) != 1 || tr.sent[0].Text != voiceErrorText(voiceErrLimit) {
		t.Fatal("voice error was not answered locally")
	}
}

func decodeInto(r *http.Request, v any) error { return json.NewDecoder(r.Body).Decode(v) }

func (u *uxTransport) Enrich(in Incoming) Incoming { return in }
