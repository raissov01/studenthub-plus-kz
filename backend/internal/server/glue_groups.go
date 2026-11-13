package server

import (
	"context"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/bot"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/groups"
)

// Groups × bot: /today reads the group timetable (parity and one-day changes applied) and
// /start group_<code> joins a group from a t.me deep link.
func init() {
	bot.GroupToday = groups.Today
	bot.GroupJoin = func(ctx context.Context, userID int64, code string) (string, error) {
		if !features.Enabled("groups") {
			return "", groups.ErrBadCode
		}
		g, err := groups.Join(ctx, userID, code)
		return g.Name, err
	}
}
