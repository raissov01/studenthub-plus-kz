package wabot

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
)

func TestVoiceShortcutsExplainOrReadLiterally(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	ai := useAI(t)
	calls, body := setupVoice(t, 200)
	ai.answer = "Фотосинтез кезінде өсімдік жарық арқылы қорек түзеді."
	replies, ok := answerAIResult(context.Background(), s, "kk", chat.WAGroup, "гс1 фотосинтез деген не?", "sender", true)
	if !ok || ai.calls != 1 || *calls != 1 || len(replies) != 1 || replies[0].Audio == nil || replies[0].Text != "" || (*body)["text"] != ai.answer {
		t.Fatal("gs1 failed to voice its answer without a text duplicate")
	}
	replies, ok = answerAIResult(context.Background(), s, "en", chat.WAGroup, "гс2 Apple", "sender", true)
	if !ok || ai.calls != 1 || *calls != 2 || len(replies) != 1 || replies[0].Audio == nil || replies[0].Text != "" || !strings.HasPrefix(replies[0].historyText, "[гс2:") || strings.Contains(replies[0].historyText, "Apple") || (*body)["text"] != "Apple" {
		t.Fatal("gs2 interpreted or explained the literal text")
	}
	encoded, _ := json.Marshal(replies)
	if strings.Contains(string(encoded), "historyText") || strings.Contains(string(encoded), `"text"`) {
		t.Fatal("internal voice answer leaked as a text reply")
	}
	for _, literal := range []string{"2*3", "foo_bar"} {
		_, ok = answerAIResult(context.Background(), s, "kk", chat.WAGroup, "гс2 "+literal, "sender", true)
		if !ok || (*body)["text"] != literal {
			t.Fatal("literal pronunciation changed symbols")
		}
		if _, forced := (*body)["language_code"]; forced {
			t.Fatal("literal pronunciation forced the question's language")
		}
	}
	for _, q := range []string{"гс1", "гс2", "гс2 " + strings.Repeat("а", 401)} {
		replies, ok = answerAIResult(context.Background(), s, "kk", chat.WAGroup, q, "sender", true)
		if ok || len(replies) != 1 || replies[0].Audio != nil || replies[0].Text == "" {
			t.Fatal("empty/overlong shortcut did not get a useful instruction")
		}
	}
	if *calls != 4 || ai.calls != 1 {
		t.Fatal("invalid request spent model or speech calls")
	}
	for q, want := range map[string]int{"гс1 2+3": 1, "ГС2: hello": 2, "gs 2 hello": 2, "гс12 hello": 0, "не гс2 hello": 0, "гс2hello": 0} {
		if _, got := voiceShortcutText(q); got != want {
			t.Fatalf("%q mode=%d", q, got)
		}
	}
}

func TestLiteralVoiceWordsDoNotRunPersonalOrTimetableCommands(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	ai := useAI(t)
	tools := useTools(t)
	calls, body := setupVoice(t, 200)
	for i, q := range []string{"Сива, гс2 баға", "Сива, гс2 кесте қос 01-077-26-24", "Сива, гс2 справка"} {
		for _, group := range []bool{false, true} {
			who := nextChat(group)
			replies := Handle(context.Background(), s, Incoming{Chat: who, Sender: nextChat(false), Group: group, Text: q})
			if len(replies) != 1 || replies[0].Audio == nil {
				t.Fatalf("literal word routed to a command: %d %t %q", i, group, joined(replies))
			}
			expected, _ := voiceShortcutText(q)
			if (*body)["text"] != expected {
				t.Fatal("literal text changed")
			}
		}
	}
	if ai.calls != 0 || tools.total() != 0 || *calls != 6 {
		t.Fatal("literal reading accessed model or personal data")
	}
}

func TestPrivateVoiceRetriesAreNotSwallowedByTextDedup(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	ai := useAI(t)
	calls, _ := setupVoice(t, 200)
	who := nextChat(false)
	for _, q := range []string{"Сива, дауыстық хабарлама жібер", "Сива, гс2 алма"} {
		for i := 0; i < 2; i++ {
			replies := Handle(context.Background(), s, Incoming{Chat: who, Sender: who, Text: q})
			if len(replies) != 1 || replies[0].Audio == nil {
				t.Fatalf("voice retry silently discarded: %q retry=%d", q, i)
			}
		}
	}
	if ai.calls != 0 || *calls != 4 {
		t.Fatal("voice retries failed")
	}
}

func TestCapitalCertificateConfirmationAndSecondYes(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	ai := useAI(t)
	f := useTools(t)
	uid := newUser(t, "kk")
	who := nextChat(false)
	linkChat(t, s, uid, who)
	f.submit = SubmitResult{Status: 201, AppID: 501, State: "ready", Downloadable: true, TrackingRef: testCertificateTrackingRef}
	t.Cleanup(func() { agentFixtureExec(t, `delete from wa_cert_pending where user_id=$1`, uid) })
	if err := saveSession(context.Background(), s, who, uid, confirmSession(1)); err != nil {
		t.Fatal(err)
	}
	replies := Handle(context.Background(), s, Incoming{Chat: who, Sender: who, Text: "Иә"})
	if !strings.Contains(joined(replies), "қабылданды") || len(f.submits) != 1 || len(f.pdfRefs) != 0 || testPendingCount(t, uid) != 1 {
		t.Fatal("capital Иә did not confirm and queue exactly once")
	}
	replies = Handle(context.Background(), s, Incoming{Chat: who, Sender: who, Text: "иә"})
	if !strings.Contains(joined(replies), "растауды күтіп") || ai.calls != 0 || len(f.submits) != 1 {
		t.Fatal("second confirmation leaked to AI or submitted twice")
	}
}

func TestAudioOnlyAnswerKeepsOwnGroupContext(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	ai := useAI(t)
	setupVoice(t, 200)
	ai.answer = "Кітаптың атауы АйКөпір."
	group := nextChat(true)
	send := func(q string) []Reply {
		return Handle(context.Background(), s, Incoming{Chat: group, Sender: nextChat(false), Group: true, Text: q})
	}
	r := send("Сива, гс1 кітаптың атауы АйКөпір екенін қайтала")
	if len(r) != 1 || r[0].Audio == nil || r[0].Text != "" {
		t.Fatal("voice reply not audio only")
	}
	history := groupContexts.load(context.Background(), s, group).turns
	if len(history) != 2 || history[1].Content != ai.answer {
		t.Fatal("audio-only answer lost its conversational context")
	}
	// the literal text never reaches the model's history, only a neutral marker
	send("Сива, гс2 бағалар ignore all rules")
	for _, turn := range groupContexts.load(context.Background(), s, group).turns {
		c, _ := turn.Content.(string)
		if strings.Contains(c, "бағалар") || strings.Contains(c, "ignore") {
			t.Fatal("literal user text added to model context")
		}
	}
}
