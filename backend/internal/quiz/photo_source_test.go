package quiz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/materiallang"
)

const photoMetaFixture = `The visible questions and answer markings in the image are:

There are no visible questions or answer markings in the image provided. The image shows a table of contents in Kazakh language with chapter titles and page numbers.`

func TestWAStudyPhotoTranscribesEveryContentsTopic(t *testing.T) {
	var raw, want strings.Builder
	raw.WriteString("The image shows a table of contents in Kazakh.\nМАЗМҰНЫ\nI бөлім. МЕХАНИКА\n")
	for i := 1; i <= 23; i++ {
		fmt.Fprintf(&raw, "§ %d. Кинематика тақырыбы %d……%d\n", i, i, 90+i)
		fmt.Fprintf(&want, "%d. Кинематика тақырыбы %d\n", i, i)
	}
	provider := newFakeAI(t, func(body string) (int, string) {
		if strings.Contains(body, "Transcribe the visible study material") && strings.Contains(body, "copy every visible topic title in order") {
			return 200, raw.String()
		}
		return 200, photoMetaFixture
	})
	got, err := ReadWhatsAppImage(ctxb(), testJPEG(t, 300, 200, ""))
	if err != nil || got != want.String() {
		t.Fatalf("contents source lost topic rows: err=%v rows=%d", err, len(parseReadyLines(readySourceText(got))))
	}
	if !strings.Contains(provider.all(), "checked, circled or highlighted green") {
		t.Fatal("study photo transcription lost the explicit answer-mark instruction")
	}
}

func TestWAStudyPhotoRejectsProviderMeta(t *testing.T) {
	for _, tc := range []struct{ name, response string }{
		{"logged-provider-response", photoMetaFixture},
		{"document-description", "The image appears to be a table of contents in Kazakh."},
		{"unreadable-apology", "I’m sorry, but I can’t read the text in the image. Please provide a clearer photo."},
		{"unreadable-kazakh", "Мәтін анық көрінбейді. Анығырақ сурет жіберіңіз."},
		{"unreadable-russian", "Не удалось прочитать текст на фото. Пришлите более чёткое фото."},
		{"unreadable-sentinel", "[unreadable]"},
		{"markers-only", "[cropped]\n[unreadable]\n[unreadable]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			newFakeAI(t, func(string) (int, string) { return 200, tc.response })
			if got, err := ReadWhatsAppImage(ctxb(), testJPEG(t, 300, 200, "")); err == nil || got != "" {
				t.Fatalf("meta-only provider response reached the source: %q, err=%v", got, err)
			}
		})
	}
}

func TestWAStudyPhotoPreservesNotesAndVisibleAnswerMarks(t *testing.T) {
	const notes = "No visible questions establish a complete answer key.\nДИНАМИКА\nКүш дененің жылдамдығын өзгертеді.\nF = ma"
	const ready = "1. Күштің өлшем бірлігі қандай?\nA) Джоуль\nB) Ньютон ✅"
	newFakeAI(t, func(body string) (int, string) {
		if strings.Contains(body, "Transcribe the visible questions, choices and explicit answer markings") {
			return 200, ready
		}
		return 200, notes
	})
	image := testJPEG(t, 300, 200, "")
	if got, err := ReadWhatsAppImage(ctxb(), image); err != nil || got != notes {
		t.Fatalf("ordinary study notes changed: %q, err=%v", got, err)
	}
	if got, err := photoQuestions(ctxb(), image); err != nil || got != ready {
		t.Fatalf("ready quiz choices or answer mark changed: %q, err=%v", got, err)
	}
}

func TestWAStudyPhotoRejectsOversizeWithoutClipping(t *testing.T) {
	newFakeAI(t, func(string) (int, string) { return 200, strings.Repeat("ә", 8001) })
	got, err := ReadWhatsAppImage(ctxb(), testJPEG(t, 300, 200, ""))
	if !errors.Is(err, ErrPhotoSourceTooLong) || got != "" {
		t.Fatalf("oversize transcription was not rejected: runes=%d err=%v", runes(got), err)
	}
}

func TestWAStudyPhotoRequiresCompleteProviderOutput(t *testing.T) {
	const source = "1. Кинематика негіздері\n2. Магнит өрісі\n3. Геометриялық оптика"
	for _, reason := range []string{"length", "content_filter", "stop"} {
		t.Run(reason, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"finish_reason": reason, "message": map[string]string{"content": source}}}})
			}))
			t.Cleanup(server.Close)
			t.Setenv("OPENAI_BASE_URL", server.URL)
			t.Setenv("OPENAI_API_KEY", "test-key")
			got, err := ReadWhatsAppImage(ctxb(), testJPEG(t, 300, 200, ""))
			if reason == "stop" {
				if got != source || err != nil {
					t.Fatalf("completed output was rejected: got=%q err=%v", got, err)
				}
				return
			}
			if got != "" || err == nil || reason == "length" && !errors.Is(err, ErrPhotoSourceTooLong) {
				t.Fatalf("unfinished output reached the source: got=%q err=%v", got, err)
			}
		})
	}
}

func TestPhotoContentsPreservesMixedRowsAndTitleNumbers(t *testing.T) {
	const raw = "МАЗМҰНЫ\n1. **§ 1. Ньютон заңы 2**\n§ 2. Динамика … 7\n3. Электр өрісі … 9\n§ 4. Оптика … 12"
	const want = "1. Ньютон заңы 2\n2. Динамика\n3. Электр өрісі\n4. Оптика\n"
	if got := photoTopicSource(raw); got != want {
		t.Fatalf("outline normalizer changed title text or dropped a row: %q", got)
	}
}

func TestPhotoSectionsWithNumberedLessonTextStayIntact(t *testing.T) {
	var source strings.Builder
	for i := 1; i <= 6; i++ {
		fmt.Fprintf(&source, "## § %d. Закон движения\n1. Сравним скорость с координатой.\n2. Измерим длительность опыта.\n", i)
	}
	if got := photoTopicSource(source.String()); got != source.String() {
		t.Fatal("numbered lesson text was mistaken for contents")
	}
}

func TestWAStudyPhotoLinkedKeepsAllTopicQuotas(t *testing.T) {
	uid := newUser(t)
	var source strings.Builder
	for i := 1; i <= 23; i++ {
		fmt.Fprintf(&source, "%d. Кинематика тақырыбы %d\n", i, i)
	}
	var mu sync.Mutex
	quotas := map[int]int{}
	newFakeAI(t, func(body string) (int, string) {
		var request struct{ Messages []struct{ Content string } }
		if err := json.Unmarshal([]byte(body), &request); err != nil || len(request.Messages) != 2 {
			t.Error("invalid quiz provider request")
			return 400, ""
		}
		var topic, title, count int
		if _, err := fmt.Sscanf(request.Messages[1].Content, "<topic>Source topic %d of 23: Кинематика тақырыбы %d. Create %d distinct questions", &topic, &title, &count); err != nil || topic != title {
			t.Error("linked quiz did not allocate an individual topic batch")
			return 400, ""
		}
		mu.Lock()
		quotas[topic] += count
		mu.Unlock()
		questions := make([]Question, count)
		for i := range questions {
			correct := 1
			questions[i] = Question{Type: TMCQ, Prompt: fmt.Sprintf("Тақырып %d, сұрақ %d?", topic, i+1), Options: []string{"Ауа", "Су", "Шыны", "Вакуум"}, CorrectIndex: &correct, Explanation: "Тестке арналған түсіндіру."}
		}
		raw, _ := json.Marshal(map[string]any{"title": "Кинематика", "questions": questions})
		return 200, string(raw)
	})
	result := WAQuiz(ctxb(), waUser(uid), WARequest{OwnerKey: strings.Repeat("p", 24), Source: source.String(), Count: 50, Lang: "kk"})
	if result.Error != "" || result.Count != 50 || result.URL == "" || len(quotas) != 23 {
		t.Fatalf("linked quiz lost its source extent: count=%d topics=%d err=%q", result.Count, len(quotas), result.Error)
	}
	for i := 1; i <= 23; i++ {
		want := 2
		if i <= 4 {
			want = 3
		}
		if quotas[i] != want {
			t.Fatalf("topic %d quota=%d, want %d", i, quotas[i], want)
		}
	}
}

// One opt-in provider call with the public educational contents photo. This
// reads the image directly through the quiz adapter without WhatsApp transport.
func TestWAStudyPhotoProviderKeepsTwentyThreeTopics(t *testing.T) {
	path := os.Getenv("SIVA_TEST_LIVE_WA_PHOTO")
	if path == "" {
		t.Skip("actual provider verification needs the opt-in contents fixture path")
	}
	photo, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	source, err := ReadWhatsAppImage(ctx, photo)
	if err != nil {
		t.Fatalf("provider did not return usable source: %v", err)
	}
	items := parseReadyLines(readySourceText(source))
	if len(items) != 23 || materiallang.Detect(source, "en") != "kk" {
		t.Fatalf("provider returned %d topic rows or lost Kazakh source language", len(items))
	}
	seen := map[string]bool{}
	for i, item := range items {
		title := normText(item.Question.Prompt)
		if item.Number != i+1 || title == "" || seen[title] {
			t.Fatalf("provider returned a malformed or duplicate topic row at %d", i+1)
		}
		seen[title] = true
	}
	if !strings.HasSuffix(normText(items[2].Question.Prompt), "қозғалысының динамикасы") ||
		!strings.Contains(normText(items[13].Question.Prompt), "индукция құбылысы") ||
		!strings.HasSuffix(normText(items[22].Question.Prompt), "элементтері") {
		t.Fatal("recognized outline lost a wrapped title or changed the topic order")
	}
	t.Log("PASS: one provider call recovered 23 distinct numbered topic titles in Kazakh")
}
