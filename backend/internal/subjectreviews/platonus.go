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
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/live"
)

// taken is the student's Platonus picture for this feature.
type taken struct {
	Active   bool            // an active Platonus link
	Codes    map[string]bool // subjects in the transcript or a gradebook (Russian codes)
	Names    live.Names
	Teachers []string // teacher cells of the student's own gradebooks and the examiners of their exam schedule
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
		and (kind in ('transcript', 'names', 'gradebook', 'exams') or kind like 'gradebook:%')`, uid)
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
		case kind == live.KindExams:
			var ex live.Exams
			if json.Unmarshal(raw, &ex) == nil {
				for _, e := range ex.Exams {
					if strings.TrimSpace(e.Examiner) != "" {
						t.Teachers = append(t.Teachers, e.Examiner)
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

// Teacher lists that are not the student's own: per subject (every student's gradebook groups whose subject name
// starts with the Russian name, and every exam schedule's examiner of the code) and per university (the teachers of
// its study-group timetables). Both scan many rows, so each is cached in memory for teacherTTL: a PUT reads them
// from memory, the scan runs at most once per subject (university) and TTL per instance.
const teacherTTL = 30 * time.Minute

type teacherEntry struct {
	at   time.Time
	list []string
}

var (
	teacherMu    sync.Mutex
	teacherCache = map[string]teacherEntry{}
)

func cachedTeachers(ctx context.Context, key string, load func() ([]string, error)) ([]string, error) {
	teacherMu.Lock()
	e, ok := teacherCache[key]
	teacherMu.Unlock()
	if ok && time.Since(e.at) < teacherTTL {
		return e.list, nil
	}
	list, err := load()
	if err != nil {
		return nil, err
	}
	teacherMu.Lock()
	if len(teacherCache) > 5000 {
		teacherCache = map[string]teacherEntry{}
	}
	teacherCache[key] = teacherEntry{at: time.Now(), list: list}
	teacherMu.Unlock()
	return list, nil
}

// forgetTeachers empties the cache (tests).
func forgetTeachers() { teacherMu.Lock(); teacherCache = map[string]teacherEntry{}; teacherMu.Unlock() }

// subjectTeachers: the teacher cells of every stored gradebook for the subject whose Russian name is ruName (gradebook
// names are Russian, sometimes with a group code in parentheses) and the examiners of its code in exam schedules.
func subjectTeachers(ctx context.Context, tx pgx.Tx, code, ruName string) ([]string, error) {
	ruName = strings.ToLower(strings.Join(strings.Fields(ruName), " "))
	return cachedTeachers(ctx, "s|"+code+"|"+ruName, func() ([]string, error) {
		rows, err := tx.Query(ctx, `select distinct t from (
			select g->>'teacher' t from platonus_snapshots s
			cross join lateral jsonb_array_elements(case when jsonb_typeof(s.data->'subjects') = 'array' then s.data->'subjects' else '[]'::jsonb end) sub
			cross join lateral jsonb_array_elements(case when jsonb_typeof(sub->'groups') = 'array' then sub->'groups' else '[]'::jsonb end) g
			where $1 <> '' and (s.kind = 'gradebook' or s.kind like 'gradebook:%')
			  and left(lower(regexp_replace(coalesce(sub->>'name', ''), '\s+', ' ', 'g')), length($1)) = $1
			union all
			select e->>'examiner' from platonus_snapshots s
			cross join lateral jsonb_array_elements(case when jsonb_typeof(s.data->'exams') = 'array' then s.data->'exams' else '[]'::jsonb end) e
			where s.kind = 'exams' and btrim(coalesce(e->>'code', '')) = $2
		) x where coalesce(t, '') <> '' limit 1000`, ruName, code)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowTo[string])
	})
}

// universityTeachers: the teachers of the study-group timetables of the student's university.
func universityTeachers(ctx context.Context, tx pgx.Tx, uid int64) ([]string, error) {
	var uni string
	if err := tx.QueryRow(ctx, `select coalesce(nullif(btrim(university), ''), '') from users where id = $1`, uid).Scan(&uni); err != nil || uni == "" {
		return nil, err
	}
	return cachedTeachers(ctx, "u|"+uni, func() ([]string, error) {
		rows, err := tx.Query(ctx, `select distinct e.teacher from group_timetable_entries e join study_groups g on g.id = e.group_id
			where g.university = $1 and e.teacher <> '' limit 3000`, uni)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowTo[string])
	})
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
