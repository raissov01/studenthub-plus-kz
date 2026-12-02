package wabot

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// scoreFilter is a moderation endpoint that never flags but returns category_scores.
func scoreFilter(t *testing.T, scores map[string]float64) *int {
	t.Helper()
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		json.NewEncoder(w).Encode(map[string]any{"results": []any{map[string]any{"flagged": false, "categories": map[string]bool{"harassment": false}, "category_scores": scores}}})
	}))
	t.Cleanup(srv.Close)
	t.Setenv("WA_CONTENT_FILTER", "true")
	t.Setenv("OPENAI_API_KEY", "content-test-key")
	t.Setenv("OPENAI_BASE_URL", srv.URL)
	return &calls
}

func stubClassifier(t *testing.T, fn func(string) (bool, error)) *int {
	t.Helper()
	calls := 0
	old := speechLLMClassify
	speechLLMClassify = func(_ context.Context, text string) (bool, error) { calls++; return fn(text) }
	t.Cleanup(func() { speechLLMClassify = old })
	return &calls
}

func TestSpeechModerationScoreThresholds(t *testing.T) {
	speechCtx := context.WithValue(context.Background(), speechOutputKey{}, true)
	for _, tc := range []struct {
		scores  map[string]float64
		allowed bool
	}{
		{map[string]float64{"harassment": 0.25}, false},
		{map[string]float64{"harassment/threatening": 0.2}, false},
		{map[string]float64{"sexual": 0.15}, false},
		{map[string]float64{"hate": 0.3}, false},
		{map[string]float64{"harassment": 0.19, "sexual": 0.14, "hate": 0.1}, true},
	} {
		env(t, true)
		scoreFilter(t, tc.scores)
		stubClassifier(t, func(string) (bool, error) { return false, nil })
		got, err := outgoingAllowed(speechCtx, "score fixture", true)
		if err != nil || got != tc.allowed {
			t.Errorf("%v: allowed=%v err=%v", tc.scores, got, err)
		}
	}
	// text replies keep the API's own flag only
	env(t, true)
	scoreFilter(t, map[string]float64{"harassment": 0.9})
	if ok, err := outgoingAllowed(context.Background(), "plain text reply", false); err != nil || !ok {
		t.Error("score thresholds must apply to speech only", ok, err)
	}
}

func TestSpeechLLMClassifierGate(t *testing.T) {
	speechCtx := context.WithValue(context.Background(), speechOutputKey{}, true)
	env(t, true)
	scoreFilter(t, map[string]float64{"harassment": 0.01})
	verdict := true
	calls := stubClassifier(t, func(string) (bool, error) { return verdict, nil })
	if ok, err := outgoingAllowed(speechCtx, "slang the lexicon does not know", false); err != nil || ok {
		t.Fatal("YES must refuse", ok, err)
	}
	verdict = false
	if ok, err := outgoingAllowed(speechCtx, "a calm sentence about physics", false); err != nil || !ok {
		t.Fatal("NO must pass", ok, err)
	}
	// cached for the same text: the classifier is not asked again
	before := *calls
	if ok, _ := outgoingAllowed(speechCtx, "a calm sentence about physics", false); !ok || *calls != before {
		t.Fatal("decision was not cached", *calls, before)
	}
	// a text reply never reaches the classifier
	if ok, _ := outgoingAllowed(context.Background(), "an ordinary reply", false); !ok || *calls != before {
		t.Fatal("classifier called for a text reply")
	}
	// failure is a refusal
	stubClassifier(t, func(string) (bool, error) { return false, errors.New("timeout") })
	if ok, err := outgoingAllowed(speechCtx, "classifier is down fixture", false); ok || err == nil {
		t.Fatal("classifier failure must fail closed", ok, err)
	}
}

func TestSpokenRepliesUseClassifierAndAuditCategory(t *testing.T) {
	env(t, true)
	memLimits(t)
	voiceCalls, _ := setupVoice(t, 200)
	scoreFilter(t, map[string]float64{})
	stubClassifier(t, func(string) (bool, error) { return true, nil })
	audit := &voiceAudit{}
	ctx := context.WithValue(context.Background(), voiceAuditKey{}, audit)
	replies, ok := spokenReplies(ctx, "kk", "unknown slang fixture", false)
	if ok || *voiceCalls != 0 || len(replies) != 1 || replies[0].Audio != nil || audit.Refused != "llm" || audit.Len != len("unknown slang fixture") {
		t.Fatal("classifier verdict did not stop the audio", ok, *voiceCalls, audit)
	}
	stubClassifier(t, func(string) (bool, error) { return false, nil })
	audit = &voiceAudit{}
	ctx = context.WithValue(context.Background(), voiceAuditKey{}, audit)
	if replies, ok = spokenReplies(ctx, "kk", "a clean sentence", false); !ok || replies[0].Audio == nil || audit.Refused != "" {
		t.Fatal("clean text was not voiced", ok, audit)
	}
}
