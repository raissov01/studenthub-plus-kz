package wabot

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
)

func voicePage(packet []byte, granule uint64) []byte {
	page := make([]byte, 28)
	copy(page, "OggS")
	binary.LittleEndian.PutUint64(page[6:14], granule)
	page[26] = 1
	page[27] = byte(len(packet))
	return append(page, packet...)
}
func voiceFixture() []byte {
	head := make([]byte, 19)
	copy(head, "OpusHead")
	head[8] = 1
	head[9] = 1
	binary.LittleEndian.PutUint16(head[10:12], 312)
	return append(voicePage(head, 0), voicePage([]byte{1, 2, 3}, 96312)...)
}
func setupVoice(t *testing.T, status int) (*int, *map[string]any) {
	t.Helper()
	calls := 0
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("xi-api-key") != "test-voice-secret" {
			t.Error("missing provider authentication")
		}
		if r.URL.Path != "/test-voice" || r.URL.Query().Get("output_format") != "opus_48000_64" {
			t.Error("wrong speech endpoint/format")
		}
		body = nil
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "audio/opus")
		w.WriteHeader(status)
		if status == 200 {
			w.Write(voiceFixture())
		} else {
			io.WriteString(w, "private provider error test-voice-secret")
		}
	}))
	t.Cleanup(srv.Close)
	old := voiceBase
	voiceBase = srv.URL + "/"
	t.Cleanup(func() { voiceBase = old })
	t.Setenv("WA_VOICE_ENABLED", "true")
	t.Setenv("ELEVENLABS_API_KEY", "test-voice-secret")
	t.Setenv("ELEVENLABS_VOICE_ID", "test-voice")
	t.Setenv("ELEVENLABS_MODEL_ID", "eleven_v3")
	return &calls, &body
}

func TestVoiceOnlyOnExplicitRequest(t *testing.T) {
	s := env(t, false)
	memLimits(t)
	ai := useAI(t)
	ai.answer = "Екіге үшті қоссақ, бес болады."
	calls, body := setupVoice(t, 200)
	replies, ok := answerAIResult(context.Background(), s, "kk", chat.WAGroup, "2+3 қанша?", "sender", true)
	if !ok || len(replies) != 1 || *calls != 0 || replies[0].Audio != nil {
		t.Fatal("ordinary text triggered speech generation")
	}
	replies, ok = answerAIResult(context.Background(), s, "kk", chat.WAGroup, "дауыспен жауап бер: 2+3 қанша?", "sender", true)
	if !ok || len(replies) != 1 || *calls != 1 || replies[0].Audio == nil || replies[0].Text != "" || replies[0].historyText != ai.answer {
		t.Fatal("voice request did not return audio only")
	}
	a := replies[0].Audio
	if a.Seconds != 2 || a.Mime != "audio/ogg; codecs=opus" || !bytes.Equal(a.Data, voiceFixture()) {
		t.Fatal("voice metadata mismatch")
	}
	if (*body)["text"] != ai.answer || (*body)["language_code"] != "kk" {
		t.Fatal("wrong spoken content/language")
	}
	if len(*body) != 4 {
		t.Fatal("unexpected data sent to voice provider")
	}
}

func TestVoiceFailureHasRetryNoticeAndNoDuplicateAnswer(t *testing.T) {
	s := env(t, false)
	memLimits(t)
	ai := useAI(t)
	ai.answer = "Жауап."
	calls, _ := setupVoice(t, 503)
	replies, ok := answerAIResult(context.Background(), s, "kk", chat.WAGroup, "дауыспен жауап бер: грант деген не?", "sender", true)
	if ok || len(replies) != 1 || strings.Contains(replies[0].Text, ai.answer) || *calls != 1 {
		t.Fatal("voice failure needs a retry notice without duplicate answer")
	}
	if strings.Contains(replies[0].Text, "test-voice-secret") || reLiteralTechnicalOutput.MatchString(replies[0].Text) {
		t.Fatal("provider details leaked")
	}
	t.Setenv("WA_VOICE_ENABLED", "false")
	_, _ = answerAIResult(context.Background(), s, "kk", chat.WAGroup, "дауыспен жауап бер: грант деген не?", "sender", true)
	if *calls != 1 {
		t.Fatal("disabled feature still generated speech")
	}
}

func TestVoiceCanReadLastAnswerFromOwnGroupContext(t *testing.T) {
	s := env(t, false)
	memLimits(t)
	ai := useAI(t)
	calls, _ := setupVoice(t, 200)
	ctx := chat.WithWhatsAppHistory(context.Background(), []chat.Msg{{Role: "assistant", Content: "Сабақ сегізде басталады."}})
	replies, ok := answerAIResult(ctx, s, "kk", chat.WAGroup, "дауыспен жауап бер", "sender", true)
	if !ok || len(replies) != 1 || *calls != 1 || ai.calls != 0 {
		t.Fatal("reading previous answer failed")
	}
	replies, ok = answerAIResult(context.Background(), s, "kk", chat.WAGroup, "дауыспен жауап бер", "sender", true)
	if !ok || len(replies) != 1 || replies[0].Audio == nil || *calls != 2 || ai.calls != 0 {
		t.Fatal("voice request without text/history should send a spoken greeting")
	}
}

func TestVoiceCommandLengthAndContainerValidation(t *testing.T) {
	for _, q := range []string{"дауыспен жауап бер: 2+3", "ответь голосом: 2+3", "reply with voice: 2+3", "дауыстық хабарлама жіберші: 2+3", "пришли голосовое: 2+3", "send me a voice message: 2+3"} {
		text, ok := voiceQuestion(q)
		if !ok || text != "2+3" {
			t.Errorf("command parsing: %q => %q", q, text)
		}
	}
	if _, ok := voiceQuestion("дауыс деген не?"); ok {
		t.Fatal("ordinary question treated as voice request")
	}
	if got := spokenText("*Жауап* https://kazatu.kz\n```secret code``` " + strings.Repeat("қысқа ", 100)); len([]rune(got)) > 400 || strings.Contains(got, "http") || strings.Contains(got, "secret") {
		t.Fatal("spoken answer was not shortened/cleaned")
	}
	if seconds, err := opusSeconds(voiceFixture()); err != nil || seconds != 2 {
		t.Fatal("valid Opus duration rejected")
	}
	for _, data := range [][]byte{nil, []byte("not audio"), voiceFixture()[:20], voicePage([]byte("OpusHead"), 0)} {
		if _, err := opusSeconds(data); err == nil {
			t.Fatal("malformed voice accepted")
		}
	}
}

func TestPrivateFeaturesDoNotForceGeneralUsersToLink(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	ai := useAI(t)
	ai.answer = "Бес."
	who := nextChat(false)
	replies := Handle(context.Background(), s, Incoming{Chat: who, Sender: who, Text: "2+3 қанша?"})
	if ai.calls != 1 || len(replies) != 1 || ai.modes[0] != chat.WAUnlinked {
		t.Fatal("general private question forced account linking")
	}
	who = nextChat(false)
	replies = Handle(context.Background(), s, Incoming{Chat: who, Sender: who, Text: "справка"})
	if len(replies) != 1 || !strings.Contains(replies[0].Text, "код") || ai.calls != 1 {
		t.Fatal("personal certificate did not require account linking")
	}
}

func TestUnlinkedPrivateGroupCommandExplainsWithoutLinking(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	ai := useAI(t)
	who := nextChat(false)
	r := joined(Handle(context.Background(), s, Incoming{Chat: who, Sender: who, Text: "Сива, расписание кос 07-455-25-02"}))
	if !strings.Contains(r, "топта") || strings.Contains(r, "7 таңбалы") || ai.calls != 0 {
		t.Fatalf("group command forced account linking: %q", r)
	}
}

func TestNaturalVoiceRequestFromWhatsApp(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	ai := useAI(t)
	calls, _ := setupVoice(t, 200)
	for _, q := range []string{"Сива, дауыстық хабарлама жіберші", "Сива, голосовой жиберші", "Сива, отправь голосовое"} {
		who := nextChat(false)
		replies := Handle(context.Background(), s, Incoming{Chat: who, Sender: who, Text: q})
		if len(replies) != 1 || replies[0].Audio == nil || replies[0].Text != "" {
			t.Fatalf("natural voice command missed: %q", q)
		}
	}
	if ai.calls != 0 || *calls != 3 {
		t.Fatal("voice greeting routed to language model")
	}
	for _, q := range []string{"дауыстық хабарлама деген не?", "не отправляй голосовое", "дауыстық хабарлама жіберме"} {
		if _, ok := voiceQuestion(q); ok {
			t.Fatalf("discussion/negative request triggered voice: %s", q)
		}
	}
}
