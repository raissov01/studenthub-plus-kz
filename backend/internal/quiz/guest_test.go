package quiz

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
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
	value.created = time.Now().Add(-guestTTL - time.Second)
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

func TestGuestSourceExtentDoesNotDefaultToTen(t *testing.T) {
	newUser(t)
	var calls atomic.Int32
	newFakeAI(t, func(body string) (int, string) {
		calls.Add(1)
		var request struct {
			Messages []struct {
				Role    string
				Content string
			}
		}
		if json.Unmarshal([]byte(body), &request) != nil {
			t.Fatal("invalid provider body")
		}
		source := request.Messages[1].Content
		first, n := 1, 20
		if strings.Contains(source, "Original topic21") || strings.Contains(source, "Original topic 21") {
			first, n = 21, 11
		}
		if first == 21 && strings.Contains(source, "Original topic 1\n") {
			t.Error("source batches overlap")
		}
		if first == 1 && strings.Contains(source, "Original topic 31") {
			t.Error("source tail leaked into first batch")
		}
		qs := []map[string]any{}
		for i := 0; i < n; i++ {
			qs = append(qs, map[string]any{"type": "mcq", "prompt": fmt.Sprintf("Question%d?", first+i), "options": []string{"A", "B", "C", "D"}, "correctIndex": 1})
		}
		raw, _ := json.Marshal(map[string]any{"title": "Full source", "questions": qs})
		return 200, string(raw)
	})
	var source strings.Builder
	for i := 1; i <= 31; i++ {
		fmt.Fprintf(&source, "%d. Original topic %d\n", i, i)
	}
	result := WAQuiz(ctxb(), nil, WARequest{OwnerKey: strings.Repeat("e", 24), Source: source.String(), Lang: "ru"})
	if result.Error != "" || result.Count != 31 || calls.Load() != 2 {
		t.Fatal("source extent not preserved", result, calls.Load())
	}
}

func TestPhotoContentsKeepsEverySectionAndOmitsPages(t *testing.T) {
	source := "МАЗМҰНЫ\nI бөлім. МЕХАНИКА\n§ 1. Механиканың физикалық негіздері...........6\n§ 2. Кинематика негіздері............7\nДИНАМИКА\n§3. Материалдық нүктенің және қатты дененің ілгерілемелі\nқозғалысының динамикасы.............12\nӘдебиеттер........163"
	got := photoTopicSource(source)
	items := parseReadyLines(readySourceText(got))
	if len(items) != 3 || strings.Contains(got, "Әдебиеттер") || strings.Contains(got, "ДИНАМИКА") || strings.Contains(got, "163") || !strings.Contains(got, "қозғалысының динамикасы") {
		t.Fatal("contents lost or added topics", got)
	}
}

func TestPhotoContentsWithoutHeaderPreservesAllSections(t *testing.T) {
	for _, variant := range []string{"pages", "markdown", "section list"} {
		t.Run(variant, func(t *testing.T) {
			var raw, want strings.Builder
			for i := 1; i <= 23; i++ {
				title := fmt.Sprintf("Кинематика бөлімі %d", i)
				fmt.Fprintf(&want, "%d. %s\n", i, title)
				switch variant {
				case "pages":
					fmt.Fprintf(&raw, "§ %d. %s……%d\n", i, title, 90+i)
				case "markdown":
					if i == 12 {
						raw.WriteString("## ДИНАМИКА\n")
					}
					fmt.Fprintf(&raw, "- **§ %d. %s**\n", i, title)
				case "section list":
					fmt.Fprintf(&raw, "§ %d. %s\n", i, title)
				}
			}
			got := photoTopicSource(raw.String())
			if got != want.String() || len(parseReadyLines(readySourceText(got))) != 23 {
				t.Fatalf("lost source topics, spacing or title numbers:\n%s", got)
			}
		})
	}
}

func TestPhotoSectionBodyKeepsEquations(t *testing.T) {
	var photo strings.Builder
	for i := 1; i <= 6; i++ {
		fmt.Fprintf(&photo, "## § %d. Закон движения\nv = x + %d\nСравним это значение со скоростью тела.\n", i, i+2)
	}
	if got := photoTopicSource(photo.String()); got != photo.String() {
		t.Fatalf("ordinary lesson text was turned into contents: %q", got)
	}
}

func TestPhotoWithoutCountAsksBeforeGenerating(t *testing.T) {
	newUser(t)
	calls := 0
	newFakeAI(t, func(body string) (int, string) {
		calls++
		return 200, "1. Language functions.\n2. Text structure.\n3. Language and speech."
	})
	result := WAQuiz(ctxb(), nil, WARequest{OwnerKey: strings.Repeat("t", 24), Data: testJPEG(t, 300, 200, ""), FileName: "topics.jpg", Lang: "ru"})
	if !result.NeedCount || result.Count != 3 || result.Source == "" || result.URL != "" || calls != 1 {
		t.Fatal("photo generated an invented count", result, calls)
	}
}
