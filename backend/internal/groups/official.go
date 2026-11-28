package groups

// The official KATU timetable in the student's timetable (FEATURE_KATU_TIMETABLE; importer: internal/katutt,
// docs/KATU_TIMETABLE.md). An official group is a study_groups row with source 'katu_official' that nobody is a
// member of; the student follows one through katu_tt_follow (picker) or, without a choice, through their Platonus
// study_group when it names exactly one official group. LoadMine then lists it in Groups with role "official" and
// its classes in Entries, so home («Бүгін»), the calendar, the bot's /today and the timetable screen show it with
// no code of their own.
//
// Precedence: a class of the student's own (starosta's, manual) group wins over an official class that overlaps it
// on the same weekday: the starosta's timetable is what the group agreed on. A timetable whose period ended (or has
// not started) shows no classes, only its card.

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
)

// FeatureOfficial is the switch of the official timetable (katutt.Feature).
const FeatureOfficial = "katu_timetable"

// RoleOfficial is the role of the followed official group in Mine.Groups.
const RoleOfficial = "official"

// Official is the followed official group as the client shows it.
type Official struct {
	GroupID   int64   `json:"group_id"`
	Code      string  `json:"code"`
	BaseCode  string  `json:"base_code"`
	Institute string  `json:"institute"`
	Course    *int    `json:"course"`
	Programme string  `json:"programme"`
	Lang      string  `json:"lang"`
	ValidFrom *string `json:"valid_from"`
	ValidTo   *string `json:"valid_to"`
	UpdatedAt string  `json:"updated_at"` // the classes last changed (YYYY-MM-DD, Almaty)
	CheckedAt string  `json:"checked_at"` // the last import that read the group
	SourceURL string  `json:"source_url"`
	Stale     bool    `json:"stale"`  // not in the institute's latest archive
	Active    bool    `json:"active"` // today within the period (or no period)
	Auto      bool    `json:"auto"`   // from the Platonus group, not chosen
	Notify    bool    `json:"notify"` // change alerts on
	// Subgroup: set when the group has subgroup classes (A / B …): the subjects, the student's choice (subgroup.go)
	Subgroup *SubgroupInfo `json:"subgroup,omitempty"`
}

var rePlatonusCode = regexp.MustCompile(`^\d{2}-\d{3}-\d{2}-\d{2}$`)

// PlatonusCode normalises a Platonus groupName («06-057-26-01», « 06 - 057 - 26 - 01 ») to the official base code;
// "" when it is not one.
func PlatonusCode(s string) string {
	s = strings.Join(strings.Fields(s), "")
	if rePlatonusCode.MatchString(s) {
		return s
	}
	return ""
}

// loadOfficial adds the followed official group to out (as the student, under RLS: official rows are public).
func loadOfficial(ctx context.Context, tx pgx.Tx, out *Mine, today time.Time) error {
	if !features.Enabled(FeatureOfficial) {
		return nil
	}
	var gid *int64
	var hidden, notify bool
	err := tx.QueryRow(ctx, `select group_id, hidden, notify from katu_tt_follow where user_id = app_user_id()`).Scan(&gid, &hidden, &notify)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if hidden {
		return nil
	}
	auto := false
	if gid == nil {
		var sg *string
		if err := tx.QueryRow(ctx, `select study_group from users where id = app_user_id()`).Scan(&sg); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		code := ""
		if sg != nil {
			code = PlatonusCode(*sg)
		}
		if code == "" {
			return nil
		}
		rows, err := tx.Query(ctx, `select group_id, code from katu_tt_groups where base_code = $1 order by code`, code)
		if err != nil {
			return err
		}
		type hit struct {
			id   int64
			code string
		}
		hits, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (hit, error) {
			var h hit
			err := r.Scan(&h.id, &h.code)
			return h, err
		})
		if err != nil {
			return err
		}
		switch {
		case len(hits) == 1 && hits[0].code == code:
			gid, auto = &hits[0].id, true
		case len(hits) > 0:
			out.OfficialMatch = code // subgroups or language variants: the student picks
			return nil
		default:
			return nil
		}
	}
	o := Official{GroupID: *gid, Auto: auto, Notify: notify}
	day := today.Format("2006-01-02")
	err = tx.QueryRow(ctx, `select k.code, k.base_code, k.institute, k.course, k.programme, k.lang,
			to_char(k.valid_from, 'YYYY-MM-DD'), to_char(k.valid_to, 'YYYY-MM-DD'),
			to_char(k.changed_at at time zone 'Asia/Almaty', 'YYYY-MM-DD'), to_char(k.checked_at at time zone 'Asia/Almaty', 'YYYY-MM-DD'),
			k.source_url, k.stale,
			(k.valid_from is null or k.valid_from <= $2::date) and (k.valid_to is null or k.valid_to >= $2::date)
		from katu_tt_groups k join study_groups g on g.id = k.group_id and g.source = 'katu_official' where k.group_id = $1`, *gid, day).
		Scan(&o.Code, &o.BaseCode, &o.Institute, &o.Course, &o.Programme, &o.Lang, &o.ValidFrom, &o.ValidTo, &o.UpdatedAt, &o.CheckedAt,
			&o.SourceURL, &o.Stale, &o.Active)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // the chosen group was removed
	}
	if err != nil {
		return err
	}
	out.Official = &o
	// the official group is never a membership: no join code, no members, no starosta
	out.Groups = append(out.Groups, Group{ID: o.GroupID, University: o.Institute, Name: o.Code, Role: RoleOfficial})
	return nil
}

// officialPrecedence drops the official classes that the student's own groups already cover (an overlapping class
// on the same weekday), and every official class when its period is not today's.
func officialPrecedence(entries []Entry, o *Official) []Entry {
	if o == nil {
		return entries
	}
	var manual []Entry
	for _, e := range entries {
		if e.GroupID != o.GroupID {
			manual = append(manual, e)
		}
	}
	out := entries[:0]
	for _, e := range entries {
		if e.GroupID == o.GroupID {
			if !o.Active || overlapsAny(e, manual) {
				continue
			}
		}
		out = append(out, e)
	}
	return out
}

func overlapsAny(e Entry, list []Entry) bool {
	for _, m := range list {
		if m.Weekday == e.Weekday && m.Starts < e.Ends && e.Starts < m.Ends {
			return true
		}
	}
	return false
}
