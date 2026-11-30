package chat

import "context"

type whatsAppHistoryKey struct{}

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
