package server

import (
	"context"
	"encoding/json"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/live"
)

// AI chat × Platonus: the prepare_certificate tool is offered to a signed-in student with an active Platonus link;
// it returns a draft only (live.DraftFromTool), the student confirms it on a card.
func init() {
	chat.CertTool = func(ctx context.Context, u *auth.User) (bool, bool, bool) {
		if !live.On() || auth.PlatonusSessionKey() == nil {
			return false, false, false
		}
		active, linked := live.ToolState(ctx, u)
		return true, active, linked
	}
	chat.CertDraft = func(u *auth.User, args json.RawMessage) (any, error) { return live.DraftFromTool(u, args) }
}
