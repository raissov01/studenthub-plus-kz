package groups

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

// OfficialDay is one official group's classes of a date for everyone in it (the WhatsApp group timetable,
// internal/wabot): every subgroup's classes, each tagged by Entry.Subgroup («Python (А)»), week parity and the
// one-day changes applied. Public university data; read as the owner (no student context).
func OfficialDay(ctx context.Context, groupID int64, d time.Time) ([]Occurrence, error) {
	var entries []Entry
	var overrides []Override
	starts := map[int64]*time.Time{}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var s *string
		var inPeriod bool
		// outside the official period (katu_tt_groups.valid_from / valid_to) the group has no classes, as on the site
		if err := tx.QueryRow(ctx, `select to_char(g.semester_start, 'YYYY-MM-DD'),
				coalesce((k.valid_from is null or k.valid_from <= $2::date) and (k.valid_to is null or k.valid_to >= $2::date), true)
			from study_groups g left join katu_tt_groups k on k.group_id = g.id where g.id = $1`, groupID, d.Format("2006-01-02")).Scan(&s, &inPeriod); err != nil {
			return err
		}
		if !inPeriod {
			return errOutside
		}
		if s != nil {
			if t, ok := ParseDate(*s); ok {
				starts[groupID] = &t
			}
		}
		rows, err := tx.Query(ctx, `select `+entryCols+` from group_timetable_entries where group_id = $1 order by weekday, starts, id`, groupID)
		if err != nil {
			return err
		}
		if entries, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Entry, error) { return scanEntry(r) }); err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `select `+overrideCols+` from group_timetable_overrides where group_id = $1 and on_date = $2::date limit 200`, groupID, d.Format("2006-01-02"))
		if err != nil {
			return err
		}
		overrides, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Override, error) { return scanOverride(r) })
		return err
	})
	if err == errOutside {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return Day(entries, overrides, d, starts), nil
}

var errOutside = errors.New("groups: outside the official period")
