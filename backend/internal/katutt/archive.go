package katutt

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// ArchiveResult is one institute's archive, parsed.
type ArchiveResult struct {
	Files    int       `json:"files"`
	Sheets   int       `json:"sheets"`
	Groups   []GroupTT `json:"groups"` // one per code, the variant for the import date chosen
	Problems []Problem `json:"problems"`
	Stats    Stats     `json:"stats"`
	Skipped  []string  `json:"skipped,omitempty"`
	// the next day on which Choose would pick another period sheet for some group (nil: none ahead)
	Recheck *time.Time `json:"recheck,omitempty"`
}

// ParseArchive unpacks and parses every workbook of an archive. A file or a sheet that cannot be read becomes a
// problem; it never stops the others.
func ParseArchive(institute string, data []byte, now time.Time) (ArchiveResult, error) {
	var res ArchiveResult
	files, skipped, err := Unzip(data)
	res.Skipped = skipped
	if err != nil && len(files) == 0 {
		return res, err
	}
	if err != nil {
		res.Problems = append(res.Problems, Problem{Institute: institute, Reason: err.Error()})
	}
	var all []GroupTT
	for _, f := range files {
		gs, ps, st, n := ParseWorkbook(f, now)
		res.Files++
		res.Sheets += n
		res.Stats.Blocks += st.Blocks
		res.Stats.UnknownKinds += st.UnknownKinds
		all = append(all, gs...)
		for _, p := range ps {
			p.Institute = institute
			res.Problems = append(res.Problems, p)
		}
	}
	var dup []Problem
	res.Recheck = NextSwitch(all, now)
	res.Groups, dup = Choose(all, now)
	for _, p := range dup {
		p.Institute = institute
		res.Problems = append(res.Problems, p)
	}
	return res, nil
}

// ParseWorkbook parses one workbook; n is its number of sheets.
func ParseWorkbook(f File, now time.Time) (groups []GroupTT, problems []Problem, st Stats, n int) {
	sheets, err := ReadWorkbook(f.Name, f.Data)
	if err != nil {
		return nil, []Problem{{File: f.Name, Reason: "unreadable workbook: " + err.Error()}}, st, 0
	}
	o := ParseOptions{File: f.Name, AcadStart: AcadStart(now.In(Almaty))}
	for _, sh := range sheets {
		gs, ps, s := ParseSheet(sh, o)
		groups = append(groups, gs...)
		problems = append(problems, ps...)
		st.Blocks += s.Blocks
		st.UnknownKinds += s.UnknownKinds
	}
	return groups, problems, st, len(sheets)
}

// Choose keeps one timetable per group code. Several sheets for one group are periods («28.09 по 09.10», «12.10 по
// 11.12»): the one that covers today, else the next one to start, else the last one that ended; a sheet without a
// period counts as covering the semester. Two variants for the same period are a problem; the one with more
// classes is kept.
func Choose(all []GroupTT, now time.Time) ([]GroupTT, []Problem) {
	l := now.In(Almaty)
	day := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.UTC)
	all = splitLanguages(all)
	by := map[string][]GroupTT{}
	var order []string
	for _, g := range all {
		if _, ok := by[g.Code]; !ok {
			order = append(order, g.Code)
		}
		by[g.Code] = append(by[g.Code], g)
	}
	sort.Strings(order)
	var out []GroupTT
	var problems []Problem
	rank := func(g GroupTT) (int, int64) {
		switch {
		case g.From == nil:
			return 1, 0 // the whole semester
		case !day.Before(*g.From) && !day.After(*g.To):
			return 0, 0 // current
		case day.Before(*g.From):
			return 2, g.From.Unix() // upcoming: the nearest first
		default:
			return 3, -g.To.Unix() // past: the latest first
		}
	}
	for _, code := range order {
		vs := by[code]
		sort.SliceStable(vs, func(i, j int) bool {
			ri, ki := rank(vs[i])
			rj, kj := rank(vs[j])
			if ri != rj {
				return ri < rj
			}
			if ki != kj {
				return ki < kj
			}
			return len(vs[i].Lessons) > len(vs[j].Lessons)
		})
		if len(vs) > 1 {
			r0, k0 := rank(vs[0])
			r1, k1 := rank(vs[1])
			if r0 == r1 && k0 == k1 && !sameLessons(vs[0].Lessons, vs[1].Lessons) {
				problems = append(problems, Problem{File: vs[1].File, Sheet: vs[1].Sheet,
					Reason: fmt.Sprintf("group %s also in sheet «%s» (%s) with other classes; kept the one with more classes", code, vs[0].Sheet, vs[0].File)})
			}
		}
		out = append(out, vs[0])
	}
	return out, problems
}

// NextSwitch is the first day after today on which a group with several period sheets may get another one: a
// period's start, or the day after its end. Single-sheet groups need no re-import (their period is checked when
// the timetable is read).
func NextSwitch(all []GroupTT, now time.Time) *time.Time {
	l := now.In(Almaty)
	day := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.UTC)
	n := map[string]int{}
	all = splitLanguages(all)
	for _, g := range all {
		n[g.Code]++
	}
	var best *time.Time
	consider := func(t time.Time) {
		if t.After(day) && (best == nil || t.Before(*best)) {
			x := t
			best = &x
		}
	}
	for _, g := range all {
		if n[g.Code] < 2 || g.From == nil {
			continue
		}
		consider(*g.From)
		consider(g.To.AddDate(0, 0, 1))
	}
	return best
}

// splitLanguages: one code used by a Kazakh and a Russian group in the same period («02-076-24-29 СОПР Казахская
// группа» next to «… Русская группа») is two groups: the code gets the language («02-076-24-29 kk»).
func splitLanguages(all []GroupTT) []GroupTT {
	type key struct {
		code     string
		from, to int64
	}
	pk := func(g GroupTT) key {
		k := key{code: g.Code}
		if g.From != nil {
			k.from, k.to = g.From.Unix(), g.To.Unix()
		}
		return k
	}
	langs := map[key]map[string]bool{}
	for _, g := range all {
		k := pk(g)
		if langs[k] == nil {
			langs[k] = map[string]bool{}
		}
		langs[k][g.Lang] = true
	}
	split := map[string]bool{}
	for k, ls := range langs {
		n := 0
		for l := range ls {
			if l != "" {
				n++
			}
		}
		if n >= 2 {
			split[k.code] = true
		}
	}
	out := make([]GroupTT, len(all))
	for i, g := range all {
		if split[g.Code] && g.Lang != "" {
			g.Code += " " + g.Lang
		}
		out[i] = g
	}
	return out
}

func sameLessons(a, b []Lesson) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// BaseCode drops a subgroup letter: «01-077-23-01 а» -> «01-077-23-01».
func BaseCode(code string) string {
	if i := strings.IndexByte(code, ' '); i > 0 {
		return code[:i]
	}
	return code
}
