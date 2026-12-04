package chat

import "context"

type whatsAppHistoryKey struct{}
type whatsAppImageKey struct{}

func WithWhatsAppImageText(ctx context.Context, text string) context.Context {
	return context.WithValue(ctx, whatsAppImageKey{}, text)
}

func WhatsAppImageText(ctx context.Context) string {
	text, _ := ctx.Value(whatsAppImageKey{}).(string)
	return text
}

// WithWhatsAppHistory carries trusted server-selected conversation turns, never a client-provided system role.
func WithWhatsAppHistory(ctx context.Context, history []Msg) context.Context {
	clean := make([]Msg, 0, len(history))
	for _, m := range history {
		if s, ok := m.Content.(string); ok && (m.Role == "user" || m.Role == "assistant") {
			clean = append(clean, Msg{Role: m.Role, Content: s})
		}
	}
	return context.WithValue(ctx, whatsAppHistoryKey{}, clean)
}

type spokenReplyKey struct{}
type explainedSpokenReplyKey struct{}

func WithExplainedSpokenReply(ctx context.Context) context.Context {
	return context.WithValue(WithSpokenReply(ctx), explainedSpokenReplyKey{}, true)
}

type examAnswerKey struct{}

// WithWhatsAppExamAnswer marks the exam/session schedule lookup: its answer (dates of several exams found by web search)
// gets a larger token cap and the agent's low thinking effort, so it is not cut off mid-list.
func WithWhatsAppExamAnswer(ctx context.Context) context.Context {
	return context.WithValue(ctx, examAnswerKey{}, true)
}

func WithSpokenReply(ctx context.Context) context.Context {
	return context.WithValue(ctx, spokenReplyKey{}, true)
}
func LastWhatsAppAnswer(ctx context.Context) string {
	history, _ := ctx.Value(whatsAppHistoryKey{}).([]Msg)
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role == "assistant" {
			if s, ok := history[i].Content.(string); ok {
				return s
			}
		}
	}
	return ""
}
