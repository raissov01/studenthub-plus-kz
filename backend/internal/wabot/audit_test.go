package wabot

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
)

func TestAuditRussianLanguageAndCountFollowups(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	who := nextChat(false)
	old := CreateQuiz
	t.Cleanup(func() { CreateQuiz = old })
	var calls []QuizRequest
	CreateQuiz = func(_ context.Context, _ *auth.User, q QuizRequest) QuizResult {
		calls = append(calls, q)
		return QuizResult{URL: "/quiz/guest/audit", Count: q.Count}
	}
	send := func(q string) { Handle(context.Background(), s, Incoming{ID: q, Chat: who, Sender: who, Text: q}) }
	send("Экзаменационные вопросы.\nЯзык и его основные функции.\nОсновные отличия языка и речи.\nТекст как основная единица коммуникации.\nСделай из этих вопросов квиз на 20 вопросов")
	send("На русском сделай")
	send("Көбірек 25 сұрақ хотя бы")
	if len(calls) != 3 {
		t.Fatal("follow-up lost", len(calls))
	}
	for i, q := range calls {
		want := 20
		if i == 2 {
			want = 25
		}
		if q.Count != want || q.Lang != "ru" || q.Source == "" {
			t.Fatalf("turn%d lost slots: %+v", i, q)
		}
	}
	if quizFollowup(s.HashHex("chat", nextChat(false)), "На русском сделай") {
		t.Fatal("quiz context crossed chats")
	}
	if quizFollowup(s.HashHex("chat", who), "Бағаларымды қазақша көрсет") {
		t.Fatal("quiz stole a grades request")
	}
}

func TestAuditLanguageKeepsExplicitRequestAndNumberOnlyFallback(t *testing.T) {
	for q, want := range map[string]string{"Сделай из этих вопросов квиз": "ru", "На русском сделай": "ru", "орысша жасап берші": "ru", "Қазақша жаса": "kk", "Квиз жаса": "kk", "ал лекциядан 2 аптада ше?": "kk", "Р1=80, Р2=85": "kk"} {
		if got := DetectLang(q, "kk"); got != want {
			t.Errorf("%q language=%s want=%s", q, got, want)
		}
	}
}

func TestAuditInternalBoundariesRejectMalformedInputsWithoutLeaks(t *testing.T) {
	env(t, true)
	memLimits(t)
	useAI(t)
	mux := http.NewServeMux()
	Routes(mux)
	for _, path := range []string{"/api/internal/wa/message", "/api/internal/wa/outbox", "/api/internal/wa/gone", "/api/internal/wa/outbox/ack"} {
		for _, body := range []string{"", `{"a":`, `[]`, `{"chat":42}`, `{"ids":"wrong"}`} {
			r := httptest.NewRequest("POST", path, strings.NewReader(body))
			r.Header.Set(SecretHeader, testSecret)
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			if w.Code >= 500 {
				t.Fatalf("%s malformed body returned%d: %s", path, w.Code, w.Body)
			}
			value := strings.ToLower(w.Body.String())
			for _, bad := range []string{"sqlstate", "goroutine", "panic:", "wa_bot_secret", "/home/"} {
				if strings.Contains(value, bad) {
					t.Fatalf("%s leaked internal detail", path)
				}
			}
		}
	}
}

func TestParagraphPhotoClarifiesCountThenReusesReadSource(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	who := nextChat(false)
	old := CreateQuiz
	t.Cleanup(func() { CreateQuiz = old })
	calls := 0
	CreateQuiz = func(_ context.Context, _ *auth.User, q QuizRequest) QuizResult {
		calls++
		if calls == 1 {
			if q.Count != 0 || len(q.Data) == 0 {
				t.Fatal("photo count invented")
			}
			return QuizResult{NeedCount: true, Count: 23, Source: "1. Механика негіздері\n2. Электр өрісі\n3. Геометриялық оптика"}
		}
		if q.Count != 50 || q.Source == "" || len(q.Data) != 0 {
			t.Fatal("count/source follow-up lost", q)
		}
		return QuizResult{URL: "/quiz/guest/paragraphs", Count: 50}
	}
	r := Handle(context.Background(), s, Incoming{ID: "outline", Chat: who, Sender: who, Text: "Осы тақырыптардан квиз жаса", Document: &Document{FileName: "topics.jpg", Data: []byte("photo")}})
	if !strings.Contains(joined(r), "23 тақырып") || !strings.Contains(joined(r), "қанша") {
		t.Fatal("did not ask for total extent", joined(r))
	}
	r = Handle(context.Background(), s, Incoming{ID: "wanted-count", Chat: who, Sender: who, Text: "50"})
	if calls != 2 || !strings.Contains(joined(r), "paragraphs") {
		t.Fatal("numeric reply not acted on", joined(r))
	}
}

func TestDecreaseWithoutQuantityDoesNotInventFive(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	who := nextChat(false)
	old := CreateQuiz
	t.Cleanup(func() { CreateQuiz = old })
	calls := 0
	CreateQuiz = func(_ context.Context, _ *auth.User, q QuizRequest) QuizResult {
		calls++
		return QuizResult{URL: "/quiz/guest/resize", Count: q.Count}
	}
	send := func(q string) string {
		return joined(Handle(context.Background(), s, Incoming{ID: q, Chat: who, Sender: who, Text: q}))
	}
	send("Сделай квиз по русскому языку на 20 вопросов")
	out := send("Тогда уменьши")
	if calls != 1 || !strings.Contains(out, "Сколько примерно") {
		t.Fatal("vague resize invented a count", out, calls)
	}
	send("15")
	if calls != 2 {
		t.Fatal("specified resize not processed", calls)
	}
}
