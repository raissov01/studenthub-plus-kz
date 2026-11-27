package subjectreviews

// What the student's Platonus snapshots say: which subjects they took (Russian codes from the transcript; gradebook
// subjects mapped to codes through the names map, the way the short-names cache and the UI do) and the teachers of
// their gradebook groups. Read as the connection owner, only for the signed-in student (plus, for the teacher
// filter, the teacher cells of other students' gradebooks for the same subject: never shown, only matched).

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/live"
)

// taken is the student's Platonus picture for this feature.
type taken struct {
	Active   bool            // an active Platonus link
	Codes    map[string]bool // subjects in the transcript or a gradebook (Russian codes)
	Names    live.Names
	Teachers []string // teacher cells of the student's own gradebooks
}

var (
	parenRe   = regexp.MustCompile(`\s*\(([^()]*)\)`)
	wordyRe   = regexp.MustCompile(`(?i)[а-яәғқңөұүһі]{4,}`)
	codeOnlyR = regexp.MustCompile(`^[A-Z0-9][A-Z0-9 ._/-]*$`)
)

// cleanSubjectName mirrors frontend platonus-view.ts cleanSubjectName: the stream / group / code parts in
// parentheses go («Философия (PHIL-201-L)» -> «Философия»), words in parentheses stay.
func cleanSubjectName(raw string) string {
	out := parenRe.ReplaceAllStringFunc(raw, func(all string) string {
		m := parenRe.FindStringSubmatch(all)
		t := strings.TrimSpace(m[1])
		if t != "" && strings.ContainsAny(t, "0123456789") && !wordyRe.MatchString(t) {
			return ""
		}
		if t != "" && codeOnlyR.MatchString(t) {
			return ""
		}
		return all
	})
	out = strings.Join(strings.Fields(out), " ")
	if out == "" {
		return strings.TrimSpace(raw)
	}
	return out
}

// codeOf maps a subject name (any language, raw or cleaned) to its Russian code through the names map.
func codeOf(n live.Names, name string) string {
	for _, k := range []string{live.NameKey(name), live.NameKey(cleanSubjectName(name))} {
		if c := n.ByName[k]; c != "" {
			return c
		}
	}
	key := live.NameKey(cleanSubjectName(name))
	if key == "" {
		return ""
	}
	for code, v := range n.ByCode {
		for _, s := range []string{v.KK, v.RU, v.EN, v.ShortKK, v.ShortRU, v.ShortEN} {
			if s != "" && live.NameKey(cleanSubjectName(s)) == key {
				return code
			}
		}
	}
	return ""
}

// loadTaken reads the student's link status and snapshots.
func loadTaken(ctx context.Context, tx pgx.Tx, uid int64) (taken, error) {
	t := taken{Codes: map[string]bool{}, Names: live.Names{ByCode: map[string]live.SubjectName{}, ByName: map[string]string{}}}
	err := tx.QueryRow(ctx, `select exists (select 1 from platonus_links where user_id = $1 and status = 'active')`, uid).Scan(&t.Active)
	if err != nil {
		return t, err
	}
	rows, err := tx.Query(ctx, `select kind, data from platonus_snapshots where user_id = $1
		and (kind in ('transcript', 'names', 'gradebook') or kind like 'gradebook:%')`, uid)
	if err != nil {
		return t, err
	}
	defer rows.Close()
	var books []live.Gradebook
	for rows.Next() {
		var kind string
		var raw []byte
		if err := rows.Scan(&kind, &raw); err != nil {
			return t, err
		}
		switch {
		case kind == live.KindTranscript:
			var tr live.Transcript
			if json.Unmarshal(raw, &tr) == nil {
				for _, c := range tr.Courses {
					for _, tm := range c.Terms {
						for _, s := range tm.Subjects {
							if code := strings.TrimSpace(s.Code); code != "" {
								t.Codes[code] = true
							}
						}
					}
				}
			}
		case kind == live.KindNames:
			var n live.Names
			if json.Unmarshal(raw, &n) == nil {
				if n.ByCode != nil {
					t.Names.ByCode = n.ByCode
				}
				if n.ByName != nil {
					t.Names.ByName = n.ByName
				}
			}
		default:
			var g live.Gradebook
			if json.Unmarshal(raw, &g) == nil {
				books = append(books, g)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return t, err
	}
	for _, g := range books {
		for _, s := range g.Subjects {
			if c := codeOf(t.Names, s.Name); c != "" {
				t.Codes[c] = true
			}
			for _, gr := range s.Groups {
				if strings.TrimSpace(gr.Teacher) != "" {
					t.Teachers = append(t.Teachers, gr.Teacher)
				}
			}
		}
	}
	return t, nil
}

// subjectTeachers: the teacher cells of every stored gradebook (any student) for the subject whose Russian name is
// ruName (gradebook names are Russian, sometimes with a group code in parentheses).
func subjectTeachers(ctx context.Context, tx pgx.Tx, ruName string) ([]string, error) {
	ruName = strings.ToLower(strings.Join(strings.Fields(ruName), " "))
	if ruName == "" {
		return nil, nil
	}
	rows, err := tx.Query(ctx, `select distinct g->>'teacher' from platonus_snapshots s
		cross join lateral jsonb_array_elements(case when jsonb_typeof(s.data->'subjects') = 'array' then s.data->'subjects' else '[]'::jsonb end) sub
		cross join lateral jsonb_array_elements(case when jsonb_typeof(sub->'groups') = 'array' then sub->'groups' else '[]'::jsonb end) g
		where (s.kind = 'gradebook' or s.kind like 'gradebook:%')
		  and left(lower(regexp_replace(coalesce(sub->>'name', ''), '\s+', ' ', 'g')), length($1)) = $1
		  and coalesce(g->>'teacher', '') <> ''
		limit 500`, ruName)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// ruNameOf: the subject's Russian name from the student's names map, else from the shared short-names cache.
func ruNameOf(ctx context.Context, tx pgx.Tx, n live.Names, code string) (string, error) {
	if v, ok := n.ByCode[code]; ok && v.RU != "" {
		return v.RU, nil
	}
	var name string
	err := tx.QueryRow(ctx, `select coalesce((select full_name from platonus_short_names where ru_code = $1 and lang = 'ru'), '')`, code).Scan(&name)
	return name, err
}
