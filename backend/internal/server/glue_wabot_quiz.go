package server

import (
	"context"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/quiz"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/wabot"
)

func init() {
	quiz.SaveGuestArtifact = wabot.SaveQuizArtifact
	quiz.SaveGuestArtifactTx = wabot.SaveQuizArtifactTx
	quiz.LoadGuestArtifact = wabot.LoadQuizArtifact
	wabot.ReadImage = quiz.ReadWhatsAppImage
	wabot.CreateQuiz = func(ctx context.Context, u *auth.User, in wabot.QuizRequest) wabot.QuizResult {
		out := quiz.WAQuiz(ctx, u, quiz.WARequest{Topic: in.Topic, Source: in.Source, OwnerKey: in.OwnerKey, Force: in.Force, FirstAnswerConfirmed: in.FirstAnswerConfirmed, LanguageExplicit: in.LanguageExplicit, AskCount: in.AskCount, Progress: in.Progress, Checkpoint: in.Checkpoint, Resume: in.Resume, BudgetReserved: in.BudgetReserved, Playable: in.Playable, FileName: in.FileName, Lang: in.Lang, ReplyLang: in.ReplyLang, Data: in.Data, Count: in.Count, Parts: in.Parts, PerPart: in.PerPart, Notes: in.Notes, ReadyOnly: in.ReadyOnly})
		return wabot.QuizResult{URL: out.URL, Count: out.Count, Error: out.Error, ConfirmFirst: out.ConfirmFirst, NeedCount: out.NeedCount, Source: out.Source, Notes: out.Notes, Ready: out.Ready}
	}
}
