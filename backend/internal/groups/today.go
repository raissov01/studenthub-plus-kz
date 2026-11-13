package groups

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
)

// Today is the bot's /today: the student's classes of the Almaty day from all their groups, the
// week parity and one-day changes applied. ok is false when the student is in no group (or the
// switch is off), so the bot can point them to the site instead.
func Today(ctx context.Context, userID int64, lang string, now time.Time) (text string, ok bool, err error) {
	if !features.Enabled("groups") {
		return "", false, nil
	}
	l := now.In(Almaty)
	day := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.UTC)
	var m *Mine
	err = db.WithUser(ctx, userID, func(tx pgx.Tx) error { var e error; m, e = LoadMine(ctx, tx); return e })
	if err != nil || len(m.Groups) == 0 {
		return "", false, err
	}
	starts := map[int64]*time.Time{}
	var names []string
	parity := ""
	for _, g := range m.Groups {
		names = append(names, g.Name)
		if g.SemesterStart != nil {
			if t, ok := ParseDate(*g.SemesterStart); ok {
				starts[g.ID] = &t
				if parity == "" {
					parity = WeekParity(t, day)
				}
			}
		}
	}
	return TodayText(lang, now, Day(m.Entries, m.Overrides, day, starts), names, parity), true, nil
}
