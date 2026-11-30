package wabot

import (
	"context"
	"strings"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

func TestAgentPhotoReplacesLegacyMetaAndKeepsRequestedCount(t *testing.T) {
	testdb.Need(t)
	ctx := context.Background()
	s := agentEnv(t)
	who := nextChat(false)
	const oldSource = "The visible questions and answer markings in the image are:\n\nThere are no visible questions or answer markings in the image provided. The image shows a table of contents in Kazakh language with chapter titles and page numbers."
	state := agentThread{
		Source: oldSource, Waiting: "total", LastAsked: "total",
		Task: chat.WAAction{Kind: "quiz", Source: "previous", Lang: "en", Parts: 5, Split: true},
	}
	if err := saveAgentThread(ctx, s, s.HashHex("chat", who), &state); err != nil {
		t.Fatal(err)
	}
	oldCreate := CreateQuiz
	t.Cleanup(func() { CreateQuiz = oldCreate })
	CreateQuiz = func(context.Context, *auth.User, QuizRequest) QuizResult {
		t.Fatal("legacy provider commentary reached quiz generation")
		return QuizResult{}
	}
	PlanAgent = func(context.Context, chat.WAAgentInput) (chat.WAAgentPlan, error) {
		t.Fatal("a deterministic count reply went to the planner")
		return chat.WAAgentPlan{}, nil
	}
	reply := dialogMessage(t, s, who, "reply-to-legacy-photo", "35")
	got := dialogThread(t, s, who)
	if !strings.Contains(reply, "Материалды қайта жіберіңіз") || got.Source != "" || got.Waiting != "source" || got.LastAsked != "source" || got.Task.Total != 35 || got.Task.Parts != 5 || got.Task.Lang != "kk" {
		t.Fatalf("unusable source or count survived incorrectly: wait=%q count=%d parts=%d lang=%q reply=%q", got.Waiting, got.Task.Total, got.Task.Parts, got.Task.Lang, reply)
	}
}
