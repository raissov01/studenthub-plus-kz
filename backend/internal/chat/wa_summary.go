package chat

import (
	"context"
	"strings"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/llm"
)

const summaryPrompt = `You fold an old part of a WhatsApp conversation between a student and the SIVA assistant into a short memory note. The first message may be the previous note: merge it, do not repeat it. Write at most 8 short lines in the language the student used. Keep: what the student said about themselves (study track, group, subjects, exams, preferences), their open tasks and decisions. Drop greetings, small talk, answers you can look up again. Never include passwords, keys, phone numbers, card numbers, e-mails or anything about other people. Output only the note.`

// SummarizeConversation is the memory package's Summarizer: a short note for the folded messages. It uses the cheap
// summary model (LLM_SUMMARY, default the primary model) and never a tool.
func SummarizeConversation(ctx context.Context, msgs []Msg) (string, error) {
	r := router(llm.RoleSummary)
	if !r.Configured() {
		return "", ErrOff
	}
	var b strings.Builder
	for _, m := range msgs {
		c, _ := m.Content.(string)
		if strings.TrimSpace(c) == "" {
			continue
		}
		role := m.Role
		if role == "system" {
			role = "previous note"
		}
		b.WriteString(role + ": " + sanitize(c, 1200) + "\n")
	}
	resp, err := r.Complete(ctx, llm.Request{Messages: []llm.Message{{Role: "system", Text: summaryPrompt}, {Role: "user", Text: b.String()}}, MaxTokens: 500})
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(resp.Text) == "" {
		return "", ErrUpstream
	}
	return strings.TrimSpace(resp.Text), nil
}
