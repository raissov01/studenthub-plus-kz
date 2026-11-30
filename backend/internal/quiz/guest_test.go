package quiz

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestGuestQuizNoAccountNoPersistenceNoKeyLeak(t *testing.T) {
	key := 1
	res, err := rememberGuest(strings.Repeat("a", 24), "Anonymous quiz", "ai_topic", []Question{{Type: TMCQ, Prompt: "Question?", Options: []string{"A", "B", "C"}, CorrectIndex: &key}})
	if err != nil {
		t.Fatal(err)
	}
	token := strings.TrimPrefix(res.URL, "/quiz/guest/")
	w := do(t, "GET", "/api/quiz/guest/"+token, 0, nil)
	if w.Code != 200 || strings.Contains(w.Body.String(), "correctIndex") {
		t.Fatal("guest key leaked", w.Code, w.Body)
	}
	w = do(t, "POST", "/api/quiz/guest/"+token+"/feedback", 0, map[string]any{"questionId": 1, "answer": 1})
	v := decode[struct {
		Answer AnswerOut `json:"answer"`
	}](t, w)
	if !v.Answer.IsCorrect {
		t.Fatal("guest answer not checked", w.Body)
	}
	w = do(t, "POST", "/api/quiz/guest/"+token+"/attempts", 0, map[string]any{"answers": []map[string]any{{"questionId": 1, "answer": 0, "isCorrect": true}}, "questionIds": []int{1}})
	result := decode[Result](t, w)
	if result.Percentage != 0 || result.AttemptID != nil {
		t.Fatal("forged score or persisted guest", w.Body)
	}
	if w := do(t, "POST", "/api/quiz/guest/"+token+"/attempts", 0, map[string]any{"questionIds": []int{999}}); w.Code != 400 {
		t.Fatal("unknown question accepted")
	}
	guestQuizzes.Lock()
	value := guestQuizzes.items[token]
	value.created = time.Now().Add(-2 * time.Hour)
	guestQuizzes.items[token] = value
	guestQuizzes.Unlock()
	if w := do(t, "GET", "/api/quiz/guest/"+token, 0, nil); w.Code != 404 {
		t.Fatal("expired guest quiz retained")
	}
}
func TestGuestTopicAndPhotoUseRealContentFlowWithoutAccount(t *testing.T) {
	uid := newUser(t)
	_ = uid // requires a running throwaway test database for rate limits
	calls := 0
	newFakeAI(t, func(body string) (int, string) {
		calls++
		if strings.Contains(body, "image_url") {
			return 200, "1. Language functions.\n2. Language and speech.\n3. Text structure."
		}
		if !strings.Contains(body, "THESE supplied questions") {
			t.Error("photo topics not passed as supplied questions")
		}
		qs := []map[string]any{}
		for i := 0; i < 3; i++ {
			qs = append(qs, map[string]any{"type": "mcq", "prompt": "Question " + strings.Repeat("x", i+1), "options": []string{"A", "B", "C", "D"}, "correctIndex": 1})
		}
		raw, _ := json.Marshal(map[string]any{"title": "Exam questions", "questions": qs})
		return 200, string(raw)
	})
	result := WAQuiz(ctxb(), nil, WARequest{OwnerKey: strings.Repeat("b", 24), Data: testJPEG(t, 300, 200, ""), FileName: "photo.jpg", Lang: "kk", Count: 3})
	if result.Error != "" || !strings.HasPrefix(result.URL, "/quiz/guest/") || calls != 2 {
		t.Fatal("photo guest generation", result, calls)
	}
}
