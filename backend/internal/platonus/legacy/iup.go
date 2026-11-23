package legacy

import (
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// Lesson is one row of a subject's workload (lecture, lab, SRSP, ...).
type Lesson struct {
	Kind  string // «Вид занятия»
	Hours int
}

// IUPSubject is one discipline of the individual curriculum.
type IUPSubject struct {
	Number   int
	Category string  // «ОК/ВК/КВ/ДВО/УПП» as shown
	Elective bool    // INFERRED: КВ (компонент по выбору) and ДВО are elective, ОК/ВК/УПП are not
	Code     string  // «Код дисциплины»
	Name     string  // «Название»
	Credits  float64 // «Количество кредитов»
	Lessons  []Lesson
	Control  string // «Форма контроля» (Экзамен, Дифференцированный зачет, ...)
	Mark     string // «Оценка» (letter), empty if not graded yet
}

// IUPPeriod is one academic period block of the IUP.
type IUPPeriod struct {
	Course       int    // «N Курс обучения»
	StudyYear    string // "2025-2026"
	Period       int    // «N Академический период» as numbered on the page (cumulative: 1..8)
	Term         int    // 1 or 2 inside the course (derived from Period); 0 if unknown
	Additional   bool   // «Дополнительный академический период»
	Subjects     []IUPSubject
	TotalCredits float64 // «Общее количество кредитов» row of the period, 0 if absent
}

// IUPTotal is a summary row outside of per-period totals («... за курс», «Итоговая оценка по практике», ...).
type IUPTotal struct {
	Course int
	Label  string
	Value  string
}

// IUP is the parsed indcur page.
type IUP struct {
	StudentID string
	Warnings  []string // «Предупреждения» text items (credit limits etc.)
	Periods   []IUPPeriod
	Totals    []IUPTotal
}

// IUPForm documents the filter form (GET, action="indcur"): studentID (hidden), courseNumber (0 = all),
// studyYear (0 = all), termNumber (0 = all, 1, 2, -1, -2), print_form, showTutor... (hidden flags).
const IUPForm = "GET indcur?studentID=<id>&courseNumber=<0..N>&studyYear=0&termNumber=<0|1|2|-1|-2>"

var (
	courseHeadRe = regexp.MustCompile(`^(\d+)\s+Курс обучения\s+(\d{4})\s*-\s*(\d{4})`)
	periodHeadRe = regexp.MustCompile(`^(\d+)\s+Академический период`)
	addPeriodRe  = regexp.MustCompile(`(?i)дополнительный академический период\s*(-?\d*)`)
	splitWarnRe  = regexp.MustCompile(`,\s+([А-ЯЁA-Z])`)
)

type iupCols struct{ num, cat, code, name, credits, kind, hours, control, mark int }

func iupHeaderCols(labels []string) iupCols {
	c := iupCols{-1, -1, -1, -1, -1, -1, -1, -1, -1}
	for i, l := range labels {
		l = strings.ToLower(collapse(l))
		switch {
		case l == "№":
			c.num = i
		case strings.HasPrefix(l, "ок/вк"):
			c.cat = i
		case strings.Contains(l, "код дисциплины"):
			c.code = i
		case l == "название":
			c.name = i
		case strings.Contains(l, "количество кредитов"):
			c.credits = i
		case strings.Contains(l, "вид занятия"):
			c.kind = i
		case l == "часы":
			c.hours = i
		case strings.Contains(l, "форма контроля"):
			c.control = i
		case l == "оценка":
			c.mark = i
		}
	}
	return c
}

func at(row []cell, i int) (cell, bool) {
	if i < 0 || i >= len(row) {
		return cell{}, false
	}
	return row[i], true
}

func atext(row []cell, i int) string {
	c, _ := at(row, i)
	return c.Text
}

func parseNum(s string) float64 {
	v, _ := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(s), ",", "."), 64)
	return v
}

// ParseIUP parses the indcur page (individual curriculum).
//
// Per-subject rows use rowspan: the first row holds №, category, code, name, credits, the first lesson
// kind/hours, control form and mark; following rows only add lesson kinds/hours. Course and period
// headings are single-cell rows ("1 Курс обучения 2025-2026 учебный год", "1 Академический период").
func ParseIUP(src string) (*IUP, error) {
	doc, err := parseHTML(src)
	if err != nil {
		return nil, err
	}
	var table *html.Node
	for _, t := range findAll(doc, func(n *html.Node) bool { return isEl(n, "table") }) {
		h := findFirst(t, func(n *html.Node) bool {
			return isEl(n, "th") && strings.Contains(collapse(text(n)), "Код дисциплины")
		})
		if h != nil {
			table = t
			break
		}
	}
	form := findFirst(doc, func(n *html.Node) bool { return isEl(n, "form") && attr(n, "action") == "indcur" })
	if table == nil {
		if form != nil {
			return &IUP{StudentID: hiddenValue(form, "studentID")}, nil
		}
		return nil, notRecognized(doc, "indcur table not found")
	}
	iup := &IUP{}
	if form != nil {
		iup.StudentID = hiddenValue(form, "studentID")
	}
	// warnings
	if w := findFirst(doc, func(n *html.Node) bool {
		return isEl(n, "div") && hasClass(n, "table-responsive") && strings.Contains(text(n), "Предупреждения:")
	}); w != nil {
		t := text(w)
		t = t[strings.Index(t, "Предупреждения:")+len("Предупреждения:"):]
		t = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(t), "]"))
		t = strings.TrimPrefix(t, ",")
		t = splitWarnRe.ReplaceAllString(t, "\x00$1")
		for _, p := range strings.Split(t, "\x00") {
			if p = collapse(p); p != "" {
				iup.Warnings = append(iup.Warnings, p)
			}
		}
	}

	var headTRs, bodyTRs []*html.Node
	for _, r := range tableRows(table) {
		if r.InHead {
			headTRs = append(headTRs, r.Node)
		} else {
			bodyTRs = append(bodyTRs, r.Node)
		}
	}
	hg := expandGrid(headTRs)
	if len(hg) == 0 {
		return nil, notRecognized(doc, "indcur header not found")
	}
	labels := make([]string, len(hg[0]))
	for i := range labels {
		labels[i] = hg[0][i].Text
	}
	col := iupHeaderCols(labels)
	grid := expandGrid(bodyTRs)

	var curCourse int
	var curYear string
	var period *IUPPeriod
	var subj *IUPSubject
	flushSubj := func() {
		if subj != nil && period != nil {
			period.Subjects = append(period.Subjects, *subj)
		}
		subj = nil
	}
	for _, row := range grid {
		if len(row) == 0 {
			continue
		}
		first := collapse(row[0].Text)
		// single-cell heading rows
		if m := courseHeadRe.FindStringSubmatch(first); m != nil && row[0].Node != nil && spanAttr(row[0].Node, "colspan") > 1 {
			flushSubj()
			curCourse, _ = strconv.Atoi(m[1])
			curYear = m[2] + "-" + m[3]
			period = nil
			continue
		}
		if row[0].Node != nil && spanAttr(row[0].Node, "colspan") > 1 {
			if m := periodHeadRe.FindStringSubmatch(first); m != nil {
				flushSubj()
				n, _ := strconv.Atoi(m[1])
				iup.Periods = append(iup.Periods, IUPPeriod{Course: curCourse, StudyYear: curYear, Period: n, Term: (n-1)%2 + 1})
				period = &iup.Periods[len(iup.Periods)-1]
				continue
			}
			if m := addPeriodRe.FindStringSubmatch(first); m != nil {
				flushSubj()
				n, _ := strconv.Atoi(m[1])
				iup.Periods = append(iup.Periods, IUPPeriod{Course: curCourse, StudyYear: curYear, Period: n, Additional: true})
				period = &iup.Periods[len(iup.Periods)-1]
				continue
			}
		}
		// totals: a cell starting with one of the summary labels
		// (a subject row also may contain such a label in its «Форма контроля» column, e.g. practice,
		// so only rows without a subject number count as summaries)
		if nc, _ := at(row, col.num); nc.Spanned || collapse(nc.Text) == "" {
			if label, val, ok := totalRow(row); ok {
				flushSubj()
				if strings.EqualFold(label, "Общее количество кредитов") && period != nil {
					period.TotalCredits = parseNum(val)
				} else {
					iup.Totals = append(iup.Totals, IUPTotal{Course: curCourse, Label: label, Value: val})
				}
				continue
			}
		}
		// subject rows
		numCell, ok := at(row, col.num)
		if !ok || col.name < 0 {
			continue
		}
		if !numCell.Spanned && collapse(numCell.Text) != "" && atext(row, col.name) != "" {
			flushSubj()
			if period == nil {
				// subjects before any period heading: keep them in an anonymous period
				iup.Periods = append(iup.Periods, IUPPeriod{Course: curCourse, StudyYear: curYear})
				period = &iup.Periods[len(iup.Periods)-1]
			}
			n, _ := strconv.Atoi(collapse(numCell.Text))
			cat := atext(row, col.cat)
			subj = &IUPSubject{
				Number: n, Category: cat, Elective: isElective(cat), Code: atext(row, col.code), Name: atext(row, col.name),
				Credits: parseNum(atext(row, col.credits)), Control: atext(row, col.control), Mark: atext(row, col.mark),
			}
		}
		if subj != nil {
			if k := atext(row, col.kind); k != "" {
				if kc, _ := at(row, col.kind); !kc.Spanned {
					h, _ := strconv.Atoi(strings.TrimSpace(atext(row, col.hours)))
					subj.Lessons = append(subj.Lessons, Lesson{Kind: k, Hours: h})
				}
			}
		}
	}
	flushSubj()
	return iup, nil
}

func hiddenValue(form *html.Node, name string) string {
	if in := findFirst(form, func(n *html.Node) bool { return isEl(n, "input") && attr(n, "name") == name }); in != nil {
		return attr(in, "value")
	}
	return ""
}

func isElective(cat string) bool {
	switch strings.ToUpper(strings.TrimSpace(cat)) {
	case "КВ", "ДВО":
		return true
	}
	return false
}

var totalLabels = []string{"Общее количество кредитов", "Итоговая оценка по практике"}

// totalRow detects summary rows and returns (label, value).
func totalRow(row []cell) (string, string, bool) {
	for i, c := range row {
		if c.Spanned {
			continue
		}
		for _, l := range totalLabels {
			if strings.HasPrefix(c.Text, l) {
				val := ""
				for j := i + 1; j < len(row); j++ {
					if !row[j].Spanned && row[j].Text != "" {
						val = row[j].Text
						break
					}
				}
				return c.Text, val, true
			}
		}
	}
	return "", "", false
}
