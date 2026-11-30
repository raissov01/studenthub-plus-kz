package wabot

import (
	"context"
	"strings"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
)

func TestWAQuizLinkedFlowAndUnlinkedGate(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	ai := useAI(t)
	old := CreateQuiz
	t.Cleanup(func() { CreateQuiz = old })
	calls := []QuizRequest{}
	CreateQuiz = func(_ context.Context, u *auth.User, q QuizRequest) QuizResult {
		if u == nil {
			return QuizResult{URL: "/quiz/guest/guest-code", Count: q.Count}
		}
		calls = append(calls, q)
		return QuizResult{URL: "/quiz/42/edit", Count: q.Count}
	}
	who := nextChat(false)
	out := joined(Handle(context.Background(), s, Incoming{Chat: who, Sender: who, Text: "Сива, философиядан 5 сұрақтық квиз жаса"}))
	if !strings.Contains(out, "/quiz/guest/guest-code") || len(calls) != 0 {
		t.Fatal("unlinked quiz unexpectedly required an account", out)
	}
	linkChat(t, s, newUser(t, "kk"), who)
	out = joined(Handle(context.Background(), s, Incoming{ID: "quiz-request-1", Chat: who, Sender: who, Text: "Квиз жаса"}))
	if !strings.Contains(out, "Қай тақырып") {
		t.Fatal("missing topic not asked", out)
	}
	out = joined(Handle(context.Background(), s, Incoming{ID: "quiz-request-2", Chat: who, Sender: who, Text: "Философиядан 5 сұрақ"}))
	if len(calls) != 1 || calls[0].Count != 5 || !strings.Contains(calls[0].Topic, "Философиядан") || !strings.Contains(out, "/quiz/42/edit") {
		t.Fatal("topic flow", calls, out)
	}
	Handle(context.Background(), s, Incoming{ID: "quiz-request-2", Chat: who, Sender: who, Text: "Философиядан 5 сұрақтық квиз жаса"})
	if len(calls) != 1 || ai.calls != 0 {
		t.Fatal("quiz repeated or sent to general chat model", calls, ai.calls)
	}
	out = joined(Handle(context.Background(), s, Incoming{ID: "too-many", Chat: who, Sender: who, Text: "Философиядан 50 сұрақтық квиз жаса"}))
	if !strings.Contains(out, "1–20") || len(calls) != 1 {
		t.Fatal("oversized topic request", out)
	}
	out = joined(Handle(context.Background(), s, Incoming{ID: "correct-count", Chat: who, Sender: who, Text: "10"}))
	if len(calls) != 2 || calls[1].Count != 10 || !strings.Contains(calls[1].Topic, "Философиядан") {
		t.Fatal("corrected count lost topic", calls, out)
	}

}
func TestWAQuizFileNeedsExplicitRequestAndNeverDropsMissingKeys(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	who := nextChat(false)
	linkChat(t, s, newUser(t, "kk"), who)
	old := CreateQuiz
	t.Cleanup(func() { CreateQuiz = old })
	calls := 0
	CreateQuiz = func(_ context.Context, _ *auth.User, q QuizRequest) QuizResult {
		calls++
		if len(q.Data) == 0 || q.Notes {
			t.Fatal("ready file sent to generation")
		}
		return QuizResult{URL: "/quiz/new?import=previewcode", Count: 475}
	}
	doc := &Document{FileName: "test.pdf", Mime: "application/pdf", Data: []byte("%PDF-file")}
	out := joined(Handle(context.Background(), s, Incoming{ID: "file1", Chat: who, Sender: who, Document: doc}))
	if calls != 0 || !strings.Contains(out, "квиз жаса") {
		t.Fatal("unrequested file parsed", out)
	}
	Handle(context.Background(), s, Incoming{ID: "start-file", Chat: who, Sender: who, Text: "Дайын файлдан квиз жаса"})
	out = joined(Handle(context.Background(), s, Incoming{ID: "file2", Chat: who, Sender: who, Document: doc}))
	if calls != 1 || !strings.Contains(out, "475") || !strings.Contains(out, "/quiz/new?import=previewcode") {
		t.Fatal("file review flow", out)
	}
}

func TestQuizTopicKeepsSubjectWordsAndStripsOnlyCommands(t *testing.T) {
	for in, want := range map[string]string{"Сива, жасанды интеллекттен 10 сұрақтық квиз жаса": "жасанды интеллекттен", "Создай квиз по тестостерону, 5 вопросов": "тестостерону", "Can you create a quiz?": ""} {
		if got := quizTopic(in); got != want {
			t.Fatalf("%q => %q, want %q", in, got, want)
		}
	}
}

func TestReadyQuestionsRequestNeverGeneratesInventedTopic(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	who := nextChat(false)
	linkChat(t, s, newUser(t, "kk"), who)
	old := CreateQuiz
	t.Cleanup(func() { CreateQuiz = old })
	CreateQuiz = func(_ context.Context, _ *auth.User, q QuizRequest) QuizResult {
		if len(q.Data) == 0 || q.Notes {
			t.Fatal("ready questions were sent to AI generation")
		}
		return QuizResult{URL: "/quiz/new?import=ready", Count: 10}
	}
	for _, msg := range []string{"Сива, дайын сұрақтардан квиз жаса", "осылардан", "Создай квиз из готовых вопросов"} {
		out := joined(Handle(context.Background(), s, Incoming{ID: msg, Chat: who, Sender: who, Text: msg}))
		if !strings.Contains(out, "Word") || strings.Contains(out, "/quiz/42") {
			t.Fatal("ready file not requested", out)
		}
	}
	out := joined(Handle(context.Background(), s, Incoming{ID: "ready-document", Chat: who, Sender: who, Document: &Document{FileName: "test.pdf", Data: []byte("pdf")}}))
	if !strings.Contains(out, "/quiz/new?import=ready") {
		t.Fatal("file preview missing", out)
	}
}

func TestQuizNeededAsksTopicRatherThanGeneratingAboutNeeded(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	who := nextChat(false)
	old := CreateQuiz
	t.Cleanup(func() { CreateQuiz = old })
	CreateQuiz = func(context.Context, *auth.User, QuizRequest) QuizResult {
		t.Fatal("no topic supplied")
		return QuizResult{}
	}
	out := joined(Handle(context.Background(), s, Incoming{ID: "needed", Chat: who, Sender: who, Text: "квиз жасау керек"}))
	if !strings.Contains(out, "Қай тақырып") {
		t.Fatal("quiz needed was not understood", out)
	}
}

func TestQuizDoesNotInventTenQuestionsForUnspecifiedTopic(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	who := nextChat(false)
	old := CreateQuiz
	t.Cleanup(func() { CreateQuiz = old })
	CreateQuiz = func(context.Context, *auth.User, QuizRequest) QuizResult {
		t.Fatal("unspecified count sent to generation")
		return QuizResult{}
	}
	out := joined(Handle(context.Background(), s, Incoming{ID: "no-count", Chat: who, Sender: who, Text: "Философиядан квиз жаса"}))
	if !strings.Contains(out, "Неше сұрақ") {
		t.Fatal("count not clarified", out)
	}
}

func TestSameMessageExamListKeepsAllTopicsWithoutInventingCount(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	who := nextChat(false)
	old := CreateQuiz
	t.Cleanup(func() { CreateQuiz = old })
	CreateQuiz = func(_ context.Context, _ *auth.User, q QuizRequest) QuizResult {
		if q.Count != 0 || len(numberedSource.FindAllStringIndex(q.Source, -1)) != 3 || strings.Contains(q.Source, "куизис") {
			t.Fatal("source extent lost", q)
		}
		return QuizResult{URL: "/quiz/guest/full-source", Count: 3}
	}
	msg := "Экзаменационные вопросы.\nЯзык и его основные функции.\nОсновные отличия языка и речи.\nТекст как основная единица коммуникации.\nОсы сұрақтардаң куизис стеші"
	out := joined(Handle(context.Background(), s, Incoming{ID: "full-list", Chat: who, Sender: who, Text: msg}))
	if !strings.Contains(out, "full-source") {
		t.Fatal("same-message source not used", out)
	}
}
