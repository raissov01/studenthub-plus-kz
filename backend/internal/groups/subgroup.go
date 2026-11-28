package groups

// The student's subgroup in the official KATU timetable (docs/KATU_TIMETABLE.md, internal/subgroup).
//
// Lab subjects are split in two on the university's sheets («Python (А)» on Tuesday, «Python (Б)» on Thursday): a
// student attends one. katu_tt_subgroup holds the student's choice for the followed official group, a default for every
// subject (subject_key '') and optional overrides per subject; no row = «білмеймін».
//
// THE one place that applies it is FilterSubgroup, and LoadMine calls it: everything that reads the student's
// timetable through LoadMine (the timetable screen, «Бүгін», the calendar, the bot's /today, a reminder job) already gets
// the filtered classes. A server-side consumer that builds its own list of official classes must call
// LoadSubgroupChoice + FilterSubgroup the same way instead of reading group_timetable_entries raw.

import (
	"context"
	"sort"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/subgroup"
)

// SubgroupLabel is how a subgroup is written to a student: A -> «А», B -> «Б», C -> «В» (Cyrillic, as on the sheets),
// digits as they are.
func SubgroupLabel(sub string) string {
	switch subgroup.Norm(sub) {
	case "A":
		return "А"
	case "B":
		return "Б"
	case "C":
		return "В"
	}
	return sub
}

// SubgroupSubject is a subject of the official group that has subgroup classes.
type SubgroupSubject struct {
	Key  string   `json:"key"`  // subgroup.SubjectKey: what PUT /api/katu-timetable/subgroup takes
	Name string   `json:"name"` // as shown
	Subs []string `json:"subs"` // the subgroups it has classes for
}

// SubgroupChoice is the student's pick.
type SubgroupChoice struct {
	All      string            `json:"all"`      // for every subject, "" = «білмеймін»
	Subjects map[string]string `json:"subjects"` // subject key -> subgroup (overrides)
}

// SubgroupInfo tells the screens that the followed group has subgroup classes, which, and what the student picked.
type SubgroupInfo struct {
	Options  []string          `json:"options"` // the subgroups of the group, one per ordinal (A, B …)
	Subjects []SubgroupSubject `json:"subjects"`
	Choice   SubgroupChoice    `json:"choice"`
}

// LoadSubgroupChoice reads the student's choice for one official group (as the student, own rows under RLS).
func LoadSubgroupChoice(ctx context.Context, tx pgx.Tx, groupID int64) (subgroup.Choice, error) {
	c := subgroup.Choice{Subjects: map[string]string{}}
	rows, err := tx.Query(ctx, `select subject_key, subgroup from katu_tt_subgroup where user_id = app_user_id() and group_id = $1`, groupID)
	if err != nil {
		return c, err
	}
	defer rows.Close()
	for rows.Next() {
		var key, sub string
		if err := rows.Scan(&key, &sub); err != nil {
			return c, err
		}
		if key == "" {
			c.All = sub
		} else {
			c.Subjects[key] = sub
		}
	}
	return c, rows.Err()
}

// FilterSubgroup drops the official group's classes meant for the other subgroup. A class that stays because the
// student has not chosen keeps its Subgroup (the screens tag it); a class the choice kept has it cleared. Classes of
// other groups, and classes without a subgroup, are untouched. The input is not modified.
func FilterSubgroup(entries []Entry, officialID int64, c subgroup.Choice) []Entry {
	out := make([]Entry, 0, len(entries))
	for _, e := range entries {
		if e.GroupID == officialID && e.Subgroup != "" {
			show, decided := c.Show(e.Subject, e.Subgroup)
			if !show {
				continue
			}
			if decided {
				e.Subgroup = ""
			}
		}
		out = append(out, e)
	}
	return out
}

// OfficialSubgroupInfo describes the subgroup classes among the official group's entries (before the filter); nil
// when it has none, so the chooser never shows for a group that has no subgroups.
func OfficialSubgroupInfo(entries []Entry, officialID int64, c subgroup.Choice) *SubgroupInfo {
	bySubject := map[string]*SubgroupSubject{}
	seenOrd := map[int]bool{}
	var options []string
	for _, e := range entries {
		if e.GroupID != officialID || e.Subgroup == "" {
			continue
		}
		key := subgroup.SubjectKey(e.Subject)
		s := bySubject[key]
		if s == nil {
			s = &SubgroupSubject{Key: key, Name: e.Subject, Subs: []string{}}
			bySubject[key] = s
		}
		has := false
		for _, x := range s.Subs {
			has = has || subgroup.Same(x, e.Subgroup)
		}
		if !has {
			s.Subs = append(s.Subs, e.Subgroup)
		}
		if o := subgroup.Ord(e.Subgroup); !seenOrd[o] {
			seenOrd[o] = true
			options = append(options, e.Subgroup)
		}
	}
	if len(bySubject) == 0 {
		return nil
	}
	sort.Slice(options, func(i, j int) bool { return subgroup.Ord(options[i]) < subgroup.Ord(options[j]) })
	info := &SubgroupInfo{Options: options, Subjects: []SubgroupSubject{}, Choice: SubgroupChoice{All: c.All, Subjects: map[string]string{}}}
	for k, v := range c.Subjects {
		info.Choice.Subjects[k] = v
	}
	for _, s := range bySubject {
		sort.Slice(s.Subs, func(i, j int) bool { return subgroup.Ord(s.Subs[i]) < subgroup.Ord(s.Subs[j]) })
		info.Subjects = append(info.Subjects, *s)
	}
	sort.Slice(info.Subjects, func(i, j int) bool { return info.Subjects[i].Name < info.Subjects[j].Name })
	return info
}
