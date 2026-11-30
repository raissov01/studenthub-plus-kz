package chat

import (
	"context"
	"encoding/json"
)

// ActionTool is server-supplied; no public request can define or replace its implementation.
type ActionTool struct {
	Name, Description string
	Parameters        map[string]any
	Run               func(context.Context, json.RawMessage, string) (string, error)
}
type waActionsKey struct{}

func WithWhatsAppActions(ctx context.Context, actions []ActionTool) context.Context {
	return context.WithValue(ctx, waActionsKey{}, actions)
}
