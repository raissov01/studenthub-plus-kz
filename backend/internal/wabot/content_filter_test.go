package wabot

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
)

func setupContentFilter(t *testing.T, category string, status int) *int {
	t.Helper()
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/moderations" || r.Header.Get("Authorization") != "Bearer content-test-key" {
			t.Error("invalid moderation request")
		}
		var in struct{ Model, Input string }
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Model != "omni-moderation-latest" || in.Input == "" {
			t.Error("invalid moderation body")
		}
		w.WriteHeader(status)
		if status != 200 {
			io.WriteString(w, "private provider failure content-test-key")
			return
		}
		cats := map[string]bool{"harassment": false}
		if category != "" {
			cats[category] = true
		}
		json.NewEncoder(w).Encode(map[string]any{"results": []any{map[string]any{"flagged": category != "", "categories": cats}}})
	}))
	t.Cleanup(server.Close)
	t.Setenv("WA_CONTENT_FILTER", "true")
	t.Setenv("OPENAI_API_KEY", "content-test-key")
	t.Setenv("OPENAI_BASE_URL", server.URL)
	return &calls
}
func TestSharedContentFilterCategoryPolicy(t *testing.T) {
	for _, category := range []string{"harassment", "harassment/threatening", "hate", "hate/threatening", "sexual", "sexual/minors", "self-harm/instructions", "illicit", "illicit/violent", "violence/graphic"} {
		t.Run(category, func(t *testing.T) {
			env(t, true)
			calls := setupContentFilter(t, category, 200)
			allowed, err := outgoingAllowed(context.Background(), "Classification fixture "+category, false)
			if err != nil || allowed || *calls != 1 {
				t.Fatal("harmful category passed", allowed, err, *calls)
			}
		})
	}
	for _, category := range []string{"", "violence", "self-harm"} {
		t.Run("education-"+category, func(t *testing.T) {
			env(t, true)
			setupContentFilter(t, category, 200)
			allowed, err := outgoingAllowed(context.Background(), "Safe educational fixture "+category, false)
			if err != nil || !allowed {
				t.Fatal("benign education refused", allowed, err)
			}
		})
	}
}
func TestContentFilterRejectsPrivateDataBeforeExternalRequest(t *testing.T) {
	env(t, true)
	calls := setupContentFilter(t, "", 200)
	for _, text := range []string{"api_key=private-secret-value", "ЖСН: 123456789012", "Телефон: +7 777 000 00 01"} {
		allowed, err := outgoingAllowed(context.Background(), text, true)
		if err != nil || allowed || *calls != 0 {
			t.Fatal("private value reached moderation", *calls)
		}
	}
}
func TestSharedContentFilterProtectsVoiceAndGeneratedText(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	ai := useAI(t)
	voiceCalls, _ := setupVoice(t, 200)
	calls := setupContentFilter(t, "sexual", 200)
	replies, ok := spokenLiteralReplies(context.Background(), "kk", "content fixture without a banned word", false)
	if ok || len(replies) != 1 || replies[0].Audio != nil || *voiceCalls != 0 || *calls != 1 {
		t.Fatal("semantic filter bypassed by literal speech")
	}
	ai.answer = "generated content fixture without a banned word"
	replies, ok = answerAIResult(context.Background(), s, "kk", chat.WAPrivate, "ordinary question", "sender", false)
	if ok || len(replies) != 1 || strings.Contains(replies[0].Text, "generated content fixture") || *calls != 2 {
		t.Fatal("generated text bypassed semantic filter")
	}
}
func TestContentFilterUnavailableDoesNotSendUnreviewedSpeech(t *testing.T) {
	env(t, true)
	memLimits(t)
	voiceCalls, _ := setupVoice(t, 200)
	calls := setupContentFilter(t, "", 503)
	replies, ok := spokenLiteralReplies(context.Background(), "kk", "Safe unavailable-service fixture", false)
	if ok || *voiceCalls != 0 || *calls != 2 || len(replies) != 1 || strings.Contains(replies[0].Text, "content-test-key") {
		t.Fatal("moderation failure did not fail closed", *voiceCalls, *calls)
	}
}
func TestContentFilterCachesDecisionsWithoutRawText(t *testing.T) {
	env(t, true)
	calls := setupContentFilter(t, "", 200)
	for i := 0; i < 2; i++ {
		allowed, err := outgoingAllowed(context.Background(), "same safe cache fixture", false)
		if !allowed || err != nil {
			t.Fatal(err)
		}
	}
	if *calls != 1 {
		t.Fatal("safe result not cached", *calls)
	}
}
