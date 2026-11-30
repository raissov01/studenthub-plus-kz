package wabot

import (
	"context"
	"strings"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
)

func TestPrivateConversationKeepsContextAndQuizUsesExistingQuestions(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	who, other := nextChat(false), nextChat(false)
	linkChat(t, s, newUser(t, "kk"), who)
	oldAsk := Ask
	oldCreate := CreateQuiz
	t.Cleanup(func() { Ask = oldAsk; CreateQuiz = oldCreate })
	calls := 0
	Ask = func(ctx context.Context, _ string, _ string, q string, _ chat.Tone, _ func(string) bool) (string, error) {
		if q == "Осыны жалғастыр" && chat.LastWhatsAppAnswer(ctx) != "Сұрақтарыңызды алдым." {
			t.Error("private model lost conversation")
		}
		return "Сұрақтарыңызды алдым.", nil
	}
	source := "Экзаменационные вопросы.\n1. Язык и его основные функции.\n2. Основные отличия языка и речи.\n3. Текст как основная единица словесной коммуникации."
	Handle(context.Background(), s, Incoming{Chat: who, Sender: who, Text: source})
	Handle(context.Background(), s, Incoming{Chat: who, Sender: who, Text: "Осыны жалғастыр"})
	CreateQuiz = func(_ context.Context, _ *auth.User, q QuizRequest) QuizResult {
		calls++
		if q.Source != quizExamSource(source) {
			t.Fatal("supplied questions lost", q.Source)
		}
		return QuizResult{URL: "/quiz/44/edit", Count: 10}
	}
	out := joined(Handle(context.Background(), s, Incoming{ID: "typo-quiz", Chat: who, Sender: who, Text: "Куизис"}))
	if calls != 1 || !strings.Contains(out, "/quiz/44/edit") {
		t.Fatal("quiz typo not acted on", out, calls)
	}
	if recentQuizSource(s, other) != "" {
		t.Fatal("private source crossed chats")
	}
	Handle(context.Background(), s, Incoming{Chat: who, Sender: who, Text: "тоқтат"})
	if len(privateConversations.load(s.HashHex("chat", who))) != 0 {
		t.Fatal("unlink retained private history")
	}
}

func TestForwardedExamListWithoutNumberingRemainsQuizSource(t *testing.T) {
	if !quizSourceText("Экзаменационные вопросы.\nЯзык и его основные функции.\nОсновные отличия языка и речи.\nТекст как основная единица словесной коммуникации.") {
		t.Fatal("forwarded exam list lost its source")
	}
	if quizSourceText("Сәлем, қалайсың?\nБүгін сабақ бар ма?\nМаған көмектесші.\nРақмет саған.") {
		t.Fatal("ordinary conversation treated as an exam source")
	}
}
