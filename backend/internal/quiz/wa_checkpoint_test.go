package quiz

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestWACheckpointStoresReviewedKeysAndResumesWithoutProvider(t *testing.T) {
	qs := waVerificationFixtures()
	for i := range qs {
		qs[i].ID = 0
	}
	var generated, reviewed atomic.Int32
	newFakeAI(t, func(body string) (int, string) {
		if strings.Contains(body, "Independently solve") {
			reviewed.Add(1)
			var req struct{ Messages []struct{ Content string } }
			_ = json.Unmarshal([]byte(body), &req)
			var batch waReviewBatch
			_ = json.Unmarshal([]byte(req.Messages[1].Content), &batch)
			answers := []map[string]any{}
			for i, q := range batch.Questions {
				key := -1
				for j, opt := range q.Options {
					if opt == qs[i].Options[i] {
						key = j
					}
				}
				answers = append(answers, map[string]any{"id": q.ID, "choice": key, "verdict": "valid", "confidence": "high", "explanation": "Independent solution."})
			}
			raw, _ := json.Marshal(map[string]any{"answers": answers})
			return 200, string(raw)
		}
		generated.Add(1)
		raw, _ := json.Marshal(map[string]any{"title": "Physics", "questions": qs})
		return 200, string(raw)
	})
	t.Setenv("WA_QUIZ_VERIFY_KEYS", "true")
	saved := map[int]json.RawMessage{}
	_, got, err := generateWASourceCheckpoint(context.Background(), "Mechanics and electricity", GenOptions{Count: 4, Lang: "en"}, false, nil, func(i int, b json.RawMessage) error { saved[i] = append(json.RawMessage(nil), b...); return nil })
	if err != nil || len(got) != 4 || generated.Load() != 1 || reviewed.Load() != 1 {
		t.Fatalf("reviewed batch failed: %v, generation=%d review=%d", err, generated.Load(), reviewed.Load())
	}
	for i, q := range got {
		if q.CorrectIndex == nil || *q.CorrectIndex != i {
			t.Fatalf("unreviewed key %d", i)
		}
	}
	_, again, err := generateWASourceCheckpoint(context.Background(), "Mechanics and electricity", GenOptions{Count: 4, Lang: "en"}, false, saved, nil)
	if err != nil || len(again) != 4 || generated.Load() != 1 || reviewed.Load() != 1 {
		t.Fatal("valid checkpoint repeated inference", err)
	}
	t.Setenv("WA_QUIZ_VERIFY_KEYS", "false")
	_, _, err = generateWASourceCheckpoint(context.Background(), "Mechanics and electricity", GenOptions{Count: 4, Lang: "en"}, false, saved, nil)
	if err != nil || generated.Load() != 2 {
		t.Fatal("changed verification policy reused checkpoint", err)
	}
}

func TestWACheckpointRejectsUncertainBatchBeforeSaving(t *testing.T) {
	qs := waVerificationFixtures()[:1]
	qs[0].ID = 0
	newFakeAI(t, func(body string) (int, string) {
		if strings.Contains(body, "Independently solve") {
			return 200, `{"answers":[{"id":1,"choice":0,"verdict":"valid","confidence":"low","explanation":"Uncertain."}]}`
		}
		raw, _ := json.Marshal(map[string]any{"title": "Physics", "questions": qs})
		return 200, string(raw)
	})
	t.Setenv("WA_QUIZ_VERIFY_KEYS", "true")
	_, out, err := generateWASourceCheckpoint(context.Background(), "Mechanics", GenOptions{Count: 1, Lang: "en"}, false, nil, func(int, json.RawMessage) error { t.Error("uncertain batch was checkpointed"); return nil })
	if err == nil || out != nil {
		t.Fatal("uncertain quiz published")
	}
}

func TestWACheckpointDuplicateLaterBatchCanRecover(t *testing.T) {
	var calls, tailCalls atomic.Int32
	newFakeAI(t, func(body string) (int, string) {
		calls.Add(1)
		tail := strings.Contains(body, "Original topic 21")
		n, start := 20, 1
		if tail {
			n, start = 1, 1
			if tailCalls.Add(1) > 1 {
				start = 21
			}
		}
		qs := []map[string]any{}
		for i := 0; i < n; i++ {
			qs = append(qs, map[string]any{"type": "mcq", "prompt": fmt.Sprintf("Unique question %d?", start+i), "options": []string{"A", "B", "C", "D"}, "correctIndex": 0})
		}
		raw, _ := json.Marshal(map[string]any{"title": "All topics", "questions": qs})
		return 200, string(raw)
	})
	var source strings.Builder
	for i := 1; i <= 21; i++ {
		fmt.Fprintf(&source, "%d. Original topic %d\n", i, i)
	}
	saved := map[int]json.RawMessage{}
	var mu sync.Mutex
	checkpoint := func(i int, b json.RawMessage) error {
		mu.Lock()
		defer mu.Unlock()
		saved[i] = append(json.RawMessage(nil), b...)
		return nil
	}
	_, out, err := generateWASourceCheckpoint(context.Background(), source.String(), GenOptions{Count: 21, Lang: "en"}, true, nil, checkpoint)
	if err == nil || out != nil || string(saved[1]) != "null" || len(saved[0]) < 5 {
		t.Fatalf("conflicting batch retained: %v", err)
	}
	resume := map[int]json.RawMessage{}
	for i, b := range saved {
		resume[i] = append(json.RawMessage(nil), b...)
	}
	_, out, err = generateWASourceCheckpoint(context.Background(), source.String(), GenOptions{Count: 21, Lang: "en"}, true, resume, checkpoint)
	if err != nil || len(out) != 21 || calls.Load() != 3 {
		t.Fatalf("checkpoint could not recover: %v questions=%d calls=%d", err, len(out), calls.Load())
	}
}

func TestWACheckpointPanicIsContained(t *testing.T) {
	qs := waVerificationFixtures()[:1]
	qs[0].ID = 0
	newFakeAI(t, func(string) (int, string) {
		raw, _ := json.Marshal(map[string]any{"title": "Physics", "questions": qs})
		return 200, string(raw)
	})
	_, out, err := generateWASourceCheckpoint(context.Background(), "Mechanics", GenOptions{Count: 1, Lang: "en"}, false, nil, func(int, json.RawMessage) error { panic("checkpoint storage unavailable") })
	if err == nil || out != nil {
		t.Fatal("panicked batch accepted")
	}
}

func TestWAOwnedPartitionOutputKeepsKeysAndCacheSeparate(t *testing.T) {
	uid := newUser(t)
	source := "1. First question?\nA) Alpha\nB) Beta\nAnswer: B\n2. Second question?\nA) Gamma\nB) Delta\nAnswer: A"
	req := WARequest{OwnerKey: strings.Repeat("p", 24), Source: source, Lang: "en"}
	preview := WAQuiz(context.Background(), waUser(uid), req)
	if preview.Error != "" || !strings.Contains(preview.URL, "import=") {
		t.Fatal("owned preview missing", preview)
	}
	req.Playable = true
	play := WAQuiz(context.Background(), waUser(uid), req)
	if play.Error != "" || play.Count != 2 || !strings.HasPrefix(play.URL, "/quiz/guest/") {
		t.Fatal("partition output collided with private draft", play)
	}
	value, ok := getGuest(strings.TrimPrefix(play.URL, "/quiz/guest/"))
	if !ok || *value.questions[0].CorrectIndex != 1 || *value.questions[1].CorrectIndex != 0 {
		t.Fatal("imported keys changed")
	}
	req.Source = "1. Unknown?\nA) First\nB) Second"
	if result := WAQuiz(context.Background(), waUser(uid), req); result.Error == "" || result.URL != "" {
		t.Fatal("missing key became playable", result)
	}
	if result := WAQuiz(context.Background(), &auth.User{ID: uid}, req); result.Error == "" {
		t.Fatal("playable bypassed linked user's consent")
	}
}

// Opt-in actual-provider exercise: synthetic educational content only, no chat transport.
func TestWASourceProviderExactForty(t *testing.T) {
	if os.Getenv("SIVA_TEST_LIVE_WA_QUIZ") != "1" {
		t.Skip("actual provider verification is opt-in")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 160*time.Second)
	defer cancel()
	_, qs, err := generateWASource(ctx, "Introductory physics: mechanics, energy, electricity, optics and thermal physics.", GenOptions{Count: 40, Lang: "en", Difficulty: "medium", Types: []string{TMCQ}}, false)
	if err != nil || len(qs) != 40 {
		t.Fatalf("requested40 returned%d: %v", len(qs), err)
	}
	seen := map[string]bool{}
	for _, q := range qs {
		key := normText(q.Prompt)
		if seen[key] || q.CorrectIndex == nil || q.Explanation == "" {
			t.Fatal("duplicate or unreviewed question")
		}
		seen[key] = true
	}
	t.Log("PASS: real provider returned exactly 40 distinct questions with independently reviewed keys across two batches")
}
