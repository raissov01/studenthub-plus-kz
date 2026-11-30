package quiz

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
)

func waUser(id int64) *auth.User {
	now := time.Now()
	return &auth.User{ID: id, ConsentAt: &now, Lang: "kk"}
}
func TestWAReadyPreviewKeepsUnknownKeysAndIsOwnerOnly(t *testing.T) {
	a, b := newUser(t), newUser(t)
	input := WARequest{Data: mustDocx(t, "1. Original question?\nA) First\nB) Second"), FileName: "Original.docx", Lang: "kk"}
	result := WAQuiz(context.Background(), waUser(a), input)
	if result.Error != "" || result.Count != 1 || !strings.HasPrefix(result.URL, "/quiz/new?import=") {
		t.Fatal(result)
	}
	code := strings.Split(result.URL, "=")[1]
	if w := do(t, "GET", "/api/quiz/import/draft/"+code, b, nil); w.Code != 404 {
		t.Fatal("another account read preview", w.Code)
	}
	w := do(t, "GET", "/api/quiz/import/draft/"+code, a, nil)
	preview := decode[readyResult](t, w)
	if w.Code != 200 || preview.Items[0].Question.CorrectIndex != nil || len(preview.Items[0].Issues) == 0 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("unknown key fabricated", w.Code, w.Body)
	}
	if count(t, "select count(*) from quizzes where user_id=$1", a) != 0 {
		t.Fatal("file preview created a quiz")
	}
	readyDrafts.Lock()
	v := readyDrafts.items[code]
	v.at = time.Now().Add(-16 * time.Minute)
	readyDrafts.items[code] = v
	readyDrafts.Unlock()
	if w := do(t, "GET", "/api/quiz/import/draft/"+code, a, nil); w.Code != 404 {
		t.Fatal("expired preview still readable")
	}
	if result := WAQuiz(context.Background(), &auth.User{ID: a}, input); result.Error == "" {
		t.Fatal("file preview without consent")
	}
}
func TestWATopicCreatesPrivateOwnedDraft(t *testing.T) {
	uid := newUser(t)
	newFakeAI(t, func(body string) (int, string) {
		var request struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.Unmarshal([]byte(body), &request)
		if len(request.Messages) != 2 || !strings.Contains(request.Messages[1].Content, "<topic>") {
			t.Error("topic not delimited")
		}
		qs := []map[string]any{}
		for i := 0; i < 3; i++ {
			qs = append(qs, map[string]any{"type": "mcq", "prompt": fmt.Sprintf("Original question %d?", i), "options": []string{"First", "Second", "Third", "Fourth"}, "correctIndex": 1})
		}
		raw, _ := json.Marshal(map[string]any{"title": "Topic draft", "questions": qs})
		return 200, string(raw)
	})
	result := WAQuiz(context.Background(), waUser(uid), WARequest{Topic: "Basic algebra", Count: 3, Lang: "en"})
	if result.Error != "" || result.Count != 3 {
		t.Fatal(result)
	}
	var id int64
	fmt.Sscanf(result.URL, "/quiz/%d/edit", &id)
	if count(t, "select count(*) from quizzes where id=$1 and user_id=$2 and is_draft and visibility='private' and source='ai_topic'", id, uid) != 1 {
		t.Fatal("topic draft not private/owned")
	}
	if w := do(t, "GET", fmt.Sprintf("/api/quiz/quizzes/%d", id), newUser(t), nil); w.Code != 404 {
		t.Fatal("foreign draft exposed")
	}
}
func TestReadyDraftCacheKeepsOnlyTwoPreviewsPerOwner(t *testing.T) {
	result := readyResult{Kind: "docx", Items: parseReadyLines(readyText("1. Original?\nA) First\nB) Second\nAnswer: B"))}
	a, _ := storeReadyDraft(987654, "first.docx", result)
	b, _ := storeReadyDraft(987654, "second.docx", result)
	c, _ := storeReadyDraft(987654, "third.docx", result)
	readyDrafts.Lock()
	defer readyDrafts.Unlock()
	if _, exists := readyDrafts.items[a]; exists {
		t.Fatal("oldest owner preview not evicted")
	}
	if _, exists := readyDrafts.items[b]; !exists {
		t.Fatal("second preview evicted")
	}
	if _, exists := readyDrafts.items[c]; !exists {
		t.Fatal("new preview evicted")
	}
}
