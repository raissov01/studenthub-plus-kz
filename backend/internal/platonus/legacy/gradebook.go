package legacy

import (
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// MarkKind classifies a gradebook cell.
type MarkKind string

const (
	MarkEmpty   MarkKind = ""         // nothing entered
	MarkNotHeld MarkKind = "not_held" // «н.п.» (grey cell): «не предусмотрено», no mark is provided for that week / group (the name is historical)
	MarkNumber  MarkKind = "number"
	MarkText    MarkKind = "text" // anything else («недоп.», letters, ...)
)

// Mark is one gradebook cell.
type Mark struct {
	Raw   string
	Kind  MarkKind
	Value float64 // valid when Kind == MarkNumber
}

// Set reports whether the cell holds a real value (number or text), i.e. neither empty nor «н.п.».
func (m Mark) Set() bool { return m.Kind == MarkNumber || m.Kind == MarkText }

func parseMark(raw string) Mark {
	raw = collapse(raw)
	m := Mark{Raw: raw}
	switch {
	case raw == "":
		m.Kind = MarkEmpty
	case strings.EqualFold(strings.ReplaceAll(raw, " ", ""), "н.п."):
		m.Kind = MarkNotHeld
	default:
		if v, err := strconv.ParseFloat(strings.ReplaceAll(raw, ",", "."), 64); err == nil {
			m.Kind, m.Value = MarkNumber, v
		} else {
			m.Kind = MarkText
		}
	}
	return m
}

// Option is a <select> option.
type Option struct {
	Value    string
	Label    string
	Selected bool
}

// StudyGroup is one row of a subject: a study group (lecture/lab/SRSP stream) with its teacher and
// the per-group columns (weekly marks and the current-control averages).
type StudyGroup struct {
	Code    string // «Учебный поток», e.g. "VSKN 112152-17-L"
	Teacher string
	Weeks   map[int]Mark // week number (1..15) -> mark
	TK1     Mark         // «ТК1»: current control, 1st half
	TK2     Mark         // «ТК2»
}

// Subject is one discipline with its subject-level columns (shared by all groups, rowspan in HTML).
type Subject struct {
	Name   string
	Groups []StudyGroup

	TK1Total        Mark // «ТК1 ОБЩ.»
	RK1             Mark // «РК1» boundary control 1
	R1              Mark // «Р1» rating 1
	TK2Total        Mark // «ТК2 ОБЩ.»
	RK2             Mark // «РК2»
	R2              Mark // «Р2»
	Coursework      Mark // «Оценка за курсовую работу»
	Practice        Mark // «Практика»
	Research        Mark // «Исследоват. работа»
	AdmissionRating Mark // «Рейтинг допуска»
	FinalControl    Mark // «Итоговый контроль»
	FinalPercent    Mark // «Итоговая оценка / %»
	FinalLetter     Mark // «Итоговая оценка / Буквенная»

	// Columns holds every subject-level column by its header label (works for non-Russian headers too).
	Columns map[string]Mark
}

// Gradebook is the parsed current_progress_gradebook_student page.
type Gradebook struct {
	StudentID string   // hidden input studentID
	Year      int      // selected year (start year of the academic year)
	Term      int      // selected term (1, 2, -1, -2)
	Years     []Option // available academic years
	Terms     []Option
	Headers   []string // column labels as parsed
	Subjects  []Subject
}

// GradebookForm documents the form a fetcher has to submit (GET, no method attribute):
//
//	action = current_progress_gradebook_student
//	studentID (hidden), year (select: start year), term (select: 1, 2, -1, -2 = additional periods)
const GradebookForm = "GET current_progress_gradebook_student?studentID=<id>&year=<start year>&term=<1|2|-1|-2>"

var weekHeaderRe = regexp.MustCompile(`^\d{1,2}$`)

type colKind int

const (
	colUnknown colKind = iota
	colName
	colGroup
	colTeacher
	colWeek
	colTK1
	colTK2
	colTK1Total
	colTK2Total
	colRK1
	colRK2
	colR1
	colR2
	colCoursework
	colPractice
	colResearch
	colAdmission
	colFinalControl
	colFinalPercent
	colFinalLetter
)

func classifyHeader(h string) (colKind, int) {
	l := strings.ToLower(collapse(h))
	switch {
	case weekHeaderRe.MatchString(l):
		n, _ := strconv.Atoi(l)
		return colWeek, n
	case l == "дисциплина":
		return colName, 0
	case l == "учебный поток":
		return colGroup, 0
	case l == "преподаватель":
		return colTeacher, 0
	case l == "тк1":
		return colTK1, 0
	case l == "тк2":
		return colTK2, 0
	case strings.HasPrefix(l, "тк1 общ"):
		return colTK1Total, 0
	case strings.HasPrefix(l, "тк2 общ"):
		return colTK2Total, 0
	case l == "рк1":
		return colRK1, 0
	case l == "рк2":
		return colRK2, 0
	case l == "р1":
		return colR1, 0
	case l == "р2":
		return colR2, 0
	case strings.Contains(l, "курсов"):
		return colCoursework, 0
	case strings.HasPrefix(l, "практика"):
		return colPractice, 0
	case strings.Contains(l, "исследоват"):
		return colResearch, 0
	case strings.Contains(l, "рейтинг допуска"):
		return colAdmission, 0
	case strings.HasPrefix(l, "итоговый контроль"):
		return colFinalControl, 0
	case strings.HasPrefix(l, "итоговая оценка") && strings.HasSuffix(l, "%"):
		return colFinalPercent, 0
	case strings.HasPrefix(l, "итоговая оценка") && strings.Contains(l, "букв"):
		return colFinalLetter, 0
	}
	return colUnknown, 0
}

// ParseGradebook parses the current_progress_gradebook_student page.
//
// The table is laid out with rowspans: the first row of a subject carries the subject name and all
// subject-level columns (rowspan = number of study groups); the following rows (class
// subject_study_groups) only contain the per-group columns. The parser expands the grid, so a subject
// with a single group works the same way.
func ParseGradebook(src string) (*Gradebook, error) {
	doc, err := parseHTML(src)
	if err != nil {
		return nil, err
	}
	form := findFirst(doc, func(n *html.Node) bool {
		return isEl(n, "form") && attr(n, "action") == "current_progress_gradebook_student"
	})
	var table *html.Node
	for _, t := range findAll(doc, func(n *html.Node) bool { return isEl(n, "table") }) {
		if findFirst(t, func(n *html.Node) bool { return n.Type == html.ElementNode && hasClass(n, "tableHeaderClass") }) != nil {
			table = t
			break
		}
	}
	if form == nil && table == nil {
		return nil, notRecognized(doc, "gradebook form/table not found")
	}
	gb := &Gradebook{}
	if form != nil {
		if in := findFirst(form, func(n *html.Node) bool { return isEl(n, "input") && attr(n, "name") == "studentID" }); in != nil {
			gb.StudentID = attr(in, "value")
		}
		for _, sel := range findAll(form, func(n *html.Node) bool { return isEl(n, "select") }) {
			var opts []Option
			selVal := ""
			for _, o := range findAll(sel, func(n *html.Node) bool { return isEl(n, "option") }) {
				op := Option{Value: strings.TrimSpace(attr(o, "value")), Label: text(o)}
				for _, a := range o.Attr {
					if strings.EqualFold(a.Key, "selected") {
						op.Selected = true
					}
				}
				if op.Selected && selVal == "" {
					selVal = op.Value
				}
				opts = append(opts, op)
			}
			switch attr(sel, "name") {
			case "year":
				gb.Years = opts
				gb.Year, _ = strconv.Atoi(selVal)
			case "term":
				gb.Terms = opts
				gb.Term, _ = strconv.Atoi(selVal)
			}
		}
	}
	if table == nil {
		return gb, nil
	}

	var headTRs, bodyTRs []*html.Node
	var bodyClass []string
	for _, r := range tableRows(table) {
		if r.InHead {
			headTRs = append(headTRs, r.Node)
		} else {
			bodyTRs = append(bodyTRs, r.Node)
			bodyClass = append(bodyClass, attr(r.Node, "class"))
		}
	}
	if len(headTRs) == 0 {
		// no thead: header rows are the leading rows made of header cells
		for len(bodyTRs) > 0 {
			cs := rowCells(bodyTRs[0])
			if len(cs) == 0 || !hasClass(cs[0], "tableHeaderClass") && cs[0].Data != "th" {
				break
			}
			headTRs = append(headTRs, bodyTRs[0])
			bodyTRs, bodyClass = bodyTRs[1:], bodyClass[1:]
		}
	}
	hgrid := expandGrid(headTRs)
	if len(hgrid) == 0 {
		return nil, notRecognized(doc, "gradebook header not found")
	}
	width := len(hgrid[0])
	labels := make([]string, width)
	for c := 0; c < width; c++ {
		var parts []string
		for r := range hgrid {
			t := hgrid[r][c].Text
			if t != "" && (len(parts) == 0 || parts[len(parts)-1] != t) {
				parts = append(parts, t)
			}
		}
		labels[c] = strings.Join(parts, " / ")
	}
	gb.Headers = labels
	kinds := make([]colKind, width)
	weekNo := make([]int, width)
	for c, l := range labels {
		kinds[c], weekNo[c] = classifyHeader(l)
	}

	grid := expandGrid(bodyTRs)
	var cur *Subject
	for i, row := range grid {
		cls := bodyClass[i]
		if len(row) == 0 {
			continue
		}
		isSubjectRow := false
		nameCol := -1
		for c, k := range kinds {
			if k == colName {
				nameCol = c
			}
		}
		if nameCol >= 0 && nameCol < len(row) && !row[nameCol].Spanned && row[nameCol].Text != "" {
			isSubjectRow = true
		}
		if !isSubjectRow && !strings.Contains(cls, "subject_study_groups") && cur == nil {
			continue
		}
		if isSubjectRow {
			gb.Subjects = append(gb.Subjects, Subject{Name: row[nameCol].Text, Columns: map[string]Mark{}})
			cur = &gb.Subjects[len(gb.Subjects)-1]
			for c, k := range kinds {
				if c >= len(row) {
					break
				}
				setSubjectField(cur, k, labels[c], row[c].Text)
			}
		}
		if cur == nil {
			continue
		}
		g := StudyGroup{Weeks: map[int]Mark{}}
		hasData := false
		for c, k := range kinds {
			if c >= len(row) {
				break
			}
			t := row[c].Text
			switch k {
			case colGroup:
				g.Code, hasData = t, hasData || t != ""
			case colTeacher:
				g.Teacher = t
			case colWeek:
				g.Weeks[weekNo[c]] = parseMark(t)
			case colTK1:
				g.TK1 = parseMark(t)
			case colTK2:
				g.TK2 = parseMark(t)
			}
		}
		if hasData {
			cur.Groups = append(cur.Groups, g)
		}
	}
	return gb, nil
}

func setSubjectField(s *Subject, k colKind, label, raw string) {
	m := parseMark(raw)
	switch k {
	case colTK1Total:
		s.TK1Total = m
	case colTK2Total:
		s.TK2Total = m
	case colRK1:
		s.RK1 = m
	case colRK2:
		s.RK2 = m
	case colR1:
		s.R1 = m
	case colR2:
		s.R2 = m
	case colCoursework:
		s.Coursework = m
	case colPractice:
		s.Practice = m
	case colResearch:
		s.Research = m
	case colAdmission:
		s.AdmissionRating = m
	case colFinalControl:
		s.FinalControl = m
	case colFinalPercent:
		s.FinalPercent = m
	case colFinalLetter:
		s.FinalLetter = m
	case colName, colGroup, colTeacher, colWeek, colTK1, colTK2:
		return
	}
	s.Columns[label] = m
}

// ChangeKind says how a mark changed between two gradebooks.
type ChangeKind string

const (
	ChangeNew     ChangeKind = "new"     // had no value, now has
	ChangeChanged ChangeKind = "changed" // value differs
)

// Change is one new or changed mark.
type Change struct {
	Subject string
	Group   string // study group code; empty for subject-level columns
	Column  string // header label ("5" for week 5, "РК1", ...)
	Old     string
	New     string
	Kind    ChangeKind
	// Derived is true for computed aggregates (ТК averages, ratings, final grade). Notify on
	// !Derived changes to avoid noise: every new weekly mark also moves the averages.
	Derived bool
}

// DiffGradebook returns marks that are new or changed in next compared with prev. Subjects/groups
// that exist only in next report all their set marks as new; disappearing marks are not reported.
// Subjects are matched by name, groups by code.
func DiffGradebook(prev, next *Gradebook) []Change {
	if next == nil {
		return nil
	}
	oldSubj := map[string]*Subject{}
	if prev != nil {
		for i := range prev.Subjects {
			oldSubj[prev.Subjects[i].Name] = &prev.Subjects[i]
		}
	}
	var out []Change
	add := func(subj, group, col string, o, n Mark, derived bool) {
		if !n.Set() || o.Raw == n.Raw && o.Kind == n.Kind {
			return
		}
		k := ChangeChanged
		if !o.Set() {
			k = ChangeNew
		}
		out = append(out, Change{Subject: subj, Group: group, Column: col, Old: o.Raw, New: n.Raw, Kind: k, Derived: derived})
	}
	for i := range next.Subjects {
		ns := &next.Subjects[i]
		os := oldSubj[ns.Name]
		if os == nil {
			os = &Subject{}
		}
		oldGroups := map[string]*StudyGroup{}
		for j := range os.Groups {
			oldGroups[os.Groups[j].Code] = &os.Groups[j]
		}
		for _, g := range ns.Groups {
			og := oldGroups[g.Code]
			if og == nil {
				og = &StudyGroup{}
			}
			for w := 1; w <= 60; w++ {
				if m, ok := g.Weeks[w]; ok {
					add(ns.Name, g.Code, strconv.Itoa(w), og.Weeks[w], m, false)
				}
			}
			add(ns.Name, g.Code, "ТК1", og.TK1, g.TK1, true)
			add(ns.Name, g.Code, "ТК2", og.TK2, g.TK2, true)
		}
		type sub struct {
			col     string
			o, n    Mark
			derived bool
		}
		for _, s := range []sub{
			{"РК1", os.RK1, ns.RK1, false}, {"РК2", os.RK2, ns.RK2, false},
			{"Оценка за курсовую работу", os.Coursework, ns.Coursework, false},
			{"Практика", os.Practice, ns.Practice, false},
			{"Исследоват. работа", os.Research, ns.Research, false},
			{"Итоговый контроль", os.FinalControl, ns.FinalControl, false},
			{"ТК1 ОБЩ.", os.TK1Total, ns.TK1Total, true}, {"ТК2 ОБЩ.", os.TK2Total, ns.TK2Total, true},
			{"Р1", os.R1, ns.R1, true}, {"Р2", os.R2, ns.R2, true},
			{"Рейтинг допуска", os.AdmissionRating, ns.AdmissionRating, true},
			{"Итоговая оценка %", os.FinalPercent, ns.FinalPercent, true},
			{"Итоговая оценка (буква)", os.FinalLetter, ns.FinalLetter, true},
		} {
			add(ns.Name, "", s.col, s.o, s.n, s.derived)
		}
	}
	return out
}
