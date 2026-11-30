package server

import (
	"context"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/quiz"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/wabot"
)

func init() {
	wabot.CreateQuiz = func(ctx context.Context, u *auth.User, in wabot.QuizRequest) wabot.QuizResult {
		out := quiz.WAQuiz(ctx, u, quiz.WARequest{Topic: in.Topic, FileName: in.FileName, Lang: in.Lang, Data: in.Data, Count: in.Count, Notes: in.Notes})
		return wabot.QuizResult{URL: out.URL, Count: out.Count, Error: out.Error}
	}
}
