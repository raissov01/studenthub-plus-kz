package wabot

import (
	"context"
	"strings"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/llm"
)

// recentMemory is fakeMemory with a chosen conversation window.
type recentMemory struct {
	fakeMemory
	recent []chat.Msg
}

func (r *recentMemory) Context(ctx context.Context, s Settings, req *ContextRequest) AgentContext {
	r.asked = append(r.asked, *req)
	return AgentContext{Recent: r.recent}
}

func useRecentMemory(t *testing.T, recent ...chat.Msg) *recentMemory {
	t.Helper()
	mem := &recentMemory{recent: recent}
	old := agentContextProvider
	agentContextProvider = mem
	t.Cleanup(func() { agentContextProvider = old })
	return mem
}

func lastUserText(req llm.Request) (string, bool) {
	for i := len(req.Messages) - 1; i >= 0; i-- {
		switch req.Messages[i].Role {
		case "system":
			continue
		case "user":
			return req.Messages[i].Text, true
		}
		return "", false
	}
	return "", false
}

func TestAgentHistoryDropsThePoisonedSilenceMarker(t *testing.T) {
	got := agentHistory([]chat.Msg{
		{Role: "assistant", Content: "no_reply"},
		{Role: "user", Content: "Сива, рахмет"},
		{Role: "assistant", Content: "no_reply"},
		{Role: "user", Content: "Сива, сәлем"},
		{Role: "assistant", Content: "`[called tool no_reply with {}]`"},
		{Role: "user", Content: "no_reply деген не?"},
		{Role: "assistant", Content: "Бұл менің ішкі құралым, no_reply — үндемеу дегенді білдіреді."},
	})
	var roles []string
	for _, m := range got {
		roles = append(roles, m.Role)
		if c, _ := m.Content.(string); m.Role == "assistant" && chat.IsSilenceMarker(c) {
			t.Errorf("a silence marker stayed in the history: %q", c)
		}
	}
	if strings.Join(roles, ",") != "user,user,user,assistant" {
		t.Fatalf("roles %v (%+v)", roles, got)
	}
	if c, _ := got[2].Content.(string); c != "no_reply деген не?" {
		t.Fatalf("a user question about the word must stay: %+v", got)
	}
	if out := agentHistory([]chat.Msg{{Role: "user", Content: "рахмет"}, {Role: "assistant", Content: "NO_REPLY"}}); len(out) != 1 || out[0].Role != "user" {
		t.Fatalf("got %+v", out)
	}
}

func TestV2GroupMarkerTextIsNeverSentNorStored(t *testing.T) {
	for _, marker := range []string{"no_reply", "`no_reply`", `no_reply({"reason":"thanks"})`} {
		s := v2env(t, true)
		noCooldown(t)
		mem := useRecentMemory(t)
		m := useModel(t, sayStep(marker))
		out := Handle(context.Background(), s, groupIn(nextChat(true), nextChat(false), "Сива, рахмет"))
		if len(out) != 0 || m.calls() != 1 {
			t.Fatalf("%q: replies %+v, model calls %d", marker, out, m.calls())
		}
		if len(mem.remember) != 0 {
			t.Fatalf("%q: stored in the group context: %v", marker, mem.remember)
		}
	}
}

func TestV2GroupPoisonedHistoryIsNotShownToTheModel(t *testing.T) {
	s := v2env(t, true)
	useRecentMemory(t, chat.Msg{Role: "user", Content: "Сива, рахмет"}, chat.Msg{Role: "assistant", Content: "no_reply"})
	m := useModel(t, sayStep("Сәлем!"))
	out := Handle(context.Background(), s, groupIn(nextChat(true), nextChat(false), "Сива, қалайсың?"))
	if len(out) != 1 || out[0].Text != "Сәлем!" {
		t.Fatalf("replies %+v", out)
	}
	if got := m.allText(0); strings.Contains(got, "assistant: no_reply") || !strings.Contains(got, "user: Сива, рахмет") {
		t.Fatalf("history sent to the model:\n%s", got)
	}
}

func TestV2PrivateMarkerTextIsNeverSentNorStored(t *testing.T) {
	s := v2env(t, true)
	mem := useRecentMemory(t)
	who := nextChat(false)
	m := useModel(t, sayStep("no_reply"))
	out := Handle(context.Background(), s, Incoming{ID: "nr-1", Chat: who, Text: "рахмет"})
	if m.calls() != 1 || len(out) != 0 {
		t.Fatalf("replies %+v, model calls %d", out, m.calls())
	}
	if len(mem.remember) != 0 {
		t.Fatalf("stored in the memory: %v", mem.remember)
	}
	th, err := loadAgentThread(context.Background(), s, s.HashHex("chat", who))
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range th.History {
		if c, _ := h.Content.(string); strings.Contains(strings.ToLower(c), "no_reply") {
			t.Fatalf("the marker reached the thread history: %+v", th.History)
		}
	}
}

func TestV2PrivateBareTriggerGetsTheGreetingWithoutTheModel(t *testing.T) {
	s := v2env(t, true)
	m := useModel(t, sayStep("must not be asked"))
	isHello := func(text string) bool {
		return text == publicHello("kk") || text == publicHello("ru") || text == publicHello("en")
	}
	for i, q := range []string{"Сива", "Сива!", "  siva , ", "@Сива"} {
		out := Handle(context.Background(), s, Incoming{ID: "bare-" + q, Chat: nextChat(false), Text: q})
		if len(out) != 1 || !isHello(out[0].Text) {
			t.Fatalf("%d %q: replies %+v", i, q, out)
		}
	}
	// a linked account gets its menu
	uid := newUser(t, "kk")
	who := nextChat(false)
	linkChat(t, s, uid, who)
	out := Handle(context.Background(), s, Incoming{ID: "bare-linked", Chat: who, Text: "Сива"})
	if len(out) != 1 || (out[0].Text != menu("kk") && out[0].Text != menu("ru")) {
		t.Fatalf("linked: replies %+v", out)
	}
	if m.calls() != 0 {
		t.Fatalf("a bare call reached the model %d times", m.calls())
	}
}

func TestV2PrivateFileWithoutCaptionGivesTheModelAUserTurn(t *testing.T) {
	s := v2env(t, true)
	m := useModel(t, sayStep("Файлды алдым. Квиз жасайын ба?"))
	out := Handle(context.Background(), s, Incoming{ID: "doc-1", Chat: nextChat(false), Document: &Document{FileName: "lecture.pdf", Mime: "application/pdf", Data: []byte("%PDF-1.4 test")}})
	if m.calls() == 0 {
		t.Fatalf("the model was not asked: %+v", out)
	}
	if got, ok := lastUserText(m.reqs[0]); !ok || strings.TrimSpace(got) == "" {
		t.Fatalf("the model got no user turn: %q (ok=%v)", got, ok)
	}
	if len(out) != 1 || out[0].Text != "Файлды алдым. Квиз жасайын ба?" {
		t.Fatalf("replies %+v", out)
	}
}

func TestV2GroupBareCallIsGreetedWithoutTheModel(t *testing.T) {
	s := v2env(t, true)
	m := useModel(t, sayStep("must not be asked"))
	out := Handle(context.Background(), s, groupIn(nextChat(true), nextChat(false), "Сива"))
	if len(out) != 1 || !strings.HasPrefix(out[0].Text, "Привет! Я SIVA AI") && !strings.HasPrefix(out[0].Text, "Сәлем! Мен SIVA AI") {
		t.Fatalf("replies %+v", out)
	}
	if m.calls() != 0 {
		t.Fatalf("model calls %d", m.calls())
	}
}

func TestV2PrivateMarkerAfterThanksSendsNothing(t *testing.T) {
	s := v2env(t, true)
	useRecentMemory(t)
	who := nextChat(false)
	useModel(t, sayStep("no_reply"))
	if out := Handle(context.Background(), s, Incoming{ID: "nr-thx", Chat: who, Text: "рахмет"}); len(out) != 0 {
		t.Fatalf("thanks met by the marker must stay silent: %+v", out)
	}
	// a real question is never met with silence
	useModel(t, sayStep("no_reply"))
	if out := Handle(context.Background(), s, Incoming{ID: "nr-q", Chat: nextChat(false), Text: "сессия қашан басталады?"}); len(out) != 1 || out[0].Text != agentUnavailable("kk") {
		t.Fatalf("a question got silence: %+v", out)
	}
}

func TestV2PrivateBareTriggerKeepsAnOpenCertificateDialog(t *testing.T) {
	s := v2env(t, true)
	useModel(t, sayStep("must not be asked"))
	uid := newUser(t, "kk")
	who := nextChat(false)
	linkChat(t, s, uid, who)
	if err := saveSession(context.Background(), s, who, uid, &Session{Flow: "cert", Step: "org", ServiceID: 0, Tier: 1, NeedRegion: true}); err != nil {
		t.Fatal(err)
	}
	out := Handle(context.Background(), s, Incoming{ID: "bare-cert", Chat: who, Text: "Сива"})
	if len(out) != 1 {
		t.Fatalf("replies %+v", out)
	}
	sess, err := loadSession(context.Background(), s, who, uid)
	if err != nil || sess == nil || sess.Flow != "cert" || sess.Step != "org" {
		t.Fatalf("the certificate dialog was closed by a bare «Сива»: %+v %v", sess, err)
	}
}
