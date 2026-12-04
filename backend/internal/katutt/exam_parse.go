package katutt

// The exam schedule parser (docs/KATU_TIMETABLE.md, «Exam schedules»). The university publishes one workbook per
// course and institute in the «Расписание экзаменов» section; every sheet is one table:
//
//	header block (university, «Бекітемін», «Емтихан кестесі 14.12.2026 - 25.12.2026», institute, programme)
//	Күн | 06-057-25-01 қазақ тобы | 06-057-25-02 қазақ тобы | …        <- the group code row
//	Дүйсенбі 14.12.2026 | C/C++ … - Емтихан 1,2-сабақ Аға оқытушы Багисов Ж. 2408 (Тест) | …
//	Сейсенбі 15.12.2026 |
//
// One day row may continue in the rows below it (the date cell empty or merged), and one exam cell may be merged
// across several groups (ReadExamWorkbook repeats it into every column). Nothing relies on fixed positions: the date
// column is the one with the most «weekday + date» cells, the group code row is the nearest row above the dates
// with group codes in it.
//
// Dates are checked against the weekday written next to them: copied sheets keep last year's dates
// («Дүйсенбі 14.12.2025» is a Sunday) or cut the year («15.12.2»); the year whose weekday matches is taken, and a
// date that matches no year is not imported. A sheet whose groups or dates cannot be recognised is skipped with a
// reason, never guessed.

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Exam is one exam of one group.
type Exam struct {
	Date       time.Time `json:"date"` // UTC midnight
	Subject    string    `json:"subject"`
	LessonFrom int       `json:"lesson_from,omitempty"` // «1,2-сабақ» -> 1 … 2; 0 = not written
	LessonTo   int       `json:"lesson_to,omitempty"`
	Slot       string    `json:"slot,omitempty"` // the lesson numbers as written, normalised: «1,2», «4,5,6»
	Room       string    `json:"room,omitempty"`
	Teacher    string    `json:"teacher,omitempty"`
	Format     string    `json:"format,omitempty"` // «Тест», «Platonus тест», «ауызша билет», «портфолио»
	Raw        string    `json:"raw"`              // the cell, whitespace collapsed
	// ShowRaw: the cell holds more than one lesson time that could not be told apart («1,2-сабақ 2408, 5,6-сабақ
	// 2409»): the entry keeps the subject only, and the whole cell (Raw) is what a reader is shown
	ShowRaw bool `json:"show_raw,omitempty"`
}

// ExamGroup is one group's exams from one sheet.
type ExamGroup struct {
	Code      string     `json:"code"` // normalised like the lesson timetable's codes (codesIn)
	Lang      string     `json:"lang"`
	Programme string     `json:"programme,omitempty"`
	Course    int        `json:"course,omitempty"`
	From      *time.Time `json:"from,omitempty"` // the first and last day row of the table
	To        *time.Time `json:"to,omitempty"`
	Exams     []Exam     `json:"exams"`
	File      string     `json:"file"`
	Sheet     string     `json:"sheet"`
	// Odd: the code's admission year differs from every other code of its row («02-068-25-32» among 26-31, 26-33,
	// 26-34): most likely a typo in the sheet. Such a sheet loses to another sheet of the same source with this code.
	Odd bool `json:"odd,omitempty"`
}

// ExamSheetReport is what one sheet gave: groups and entries, or the reason it was skipped. Notes are things the
// admin should know about a sheet that was read (a corrected year, cells that were not exams).
type ExamSheetReport struct {
	File    string   `json:"file"`
	Sheet   string   `json:"sheet"`
	Groups  int      `json:"groups"`
	Entries int      `json:"entries"`
	Skipped string   `json:"skipped,omitempty"`
	Notes   []string `json:"notes,omitempty"`
}

const (
	maxExamRaw     = 600
	maxExamFormat  = 160
	maxExamTeacher = 160
	maxExamRoom    = 60
)

var (
	reDayDate = regexp.MustCompile(`(\d{1,2})\s*\.\s*(\d{1,2})(?:\s*\.\s*(\d{1,4}))?`)
	// «Емтихан», «Экзамен», «Мемлекеттік Емтихан»; «Емтихан кестесі» / «экзаменов» are titles (checked in examMarker)
	reExamWord = regexp.MustCompile(`(?i)(?:мемлекеттік\s+|государственный\s+)?(?:емтихан|экзамен|ekzamen|examination|exam)[\p{L}]*`)
	// «1,2-сабақ», «1-2 сабақ», «4-5-6 сабақ», «1 сабақ», «9,10-занятия», «1,2 пара»
	// (the character before the numbers is matched too, so that «2408, 5,6-сабақ» is lessons 5,6, not «08, 5,6»;
	// slotMatches gives the positions without it)
	reSlot          = regexp.MustCompile(`(?i)(^|[^\d])(\d{1,2}(?:\s*[,.\-–]+\s*\d{1,2}|\s+\d{1,2})*)\s*[,\-–]*\s*(?:са+ба+[қк]|занят[\p{L}]*|зант[\p{L}]*|zanyat[\p{L}]*|пара|пары|lessons?|class(?:es)?)`)
	reExamWordPlain = regexp.MustCompile(`(?i)(?:^|\s)(?:емтихан|экзамен|ekzamen)(?:\s|$)`)
	reLonePunct     = regexp.MustCompile(`(?:^|\s)[,./;:]+(?:\s|$)`)
	reNum           = regexp.MustCompile(`\d{1,2}`)
	reAud           = regexp.MustCompile(`(?i)(?:^|[^\p{L}])ауд(?:\.|[^\p{L}]|$)`)
	reEmpP          = regexp.MustCompile(`\(\s*\)`)
	reComs          = regexp.MustCompile(`\s*,(\s*,)+`)
	// a room: three or four digits («2408», «302»), a «Щ-2» room, an optional letter glued to it («3213а»), «ауд.» before or after
	reRoom = regexp.MustCompile(`(?i)(?:ауд(?:итория)?\s*\.?\s*)?(\d{3,4}|Щ\s*-+\s*\d{1,2})(\s?[а-яәa-z])?(?:\s*ауд(?:итория)?\.?)?`)
	// «Багисов Ж.», «Ракимжанова С.К.», «Гаппасова.А.Г», «Дюсембаева Л. К.», «Сматаев Т Х», «Роев СЛ.»
	reTeacherName = regexp.MustCompile(`([А-ЯЁӘІҢҒҮҰҚӨҺ][а-яёәіңғүұқөһ]{2,}(?:-[А-ЯЁӘІҢҒҮҰҚӨҺ][а-яёәіңғүұқөһ]+)?)[\s.]*([А-ЯЁӘІҢҒҮҰҚӨҺ])(\s*\.)?(?:\s*([А-ЯЁӘІҢҒҮҰҚӨҺ])(\s*\.)?)?`)
	// a surname alone right after a title: «оқытушы Жокижанова», «оқытушыОразбеков»
	reTitledName = regexp.MustCompile(`(?i)(?:оқытушы|окытушы|доцент|профессор|преподаватель|ассистент|магистр|lecturer|professor)\s*,?\s*([А-ЯЁӘІҢҒҮҰҚӨҺ][а-яёәіңғүұқөһ]{2,})`)
	reTitles     = regexp.MustCompile(`(?i)senior\s+lecturer|associate\s+professor|lecturer|қаум\.?\s*профессор[\p{L}]*|ассоциированный\s+профессор|ассоциированный|ph\.?\s*d\.?\s*доктор[\p{L}]*|доктор[\p{L}]*|аға\s+оқытушы|оқытушы|окытушы|қауымдастырылған\s+профессор[\p{L}]*|профессор[\p{L}]*|доцент|ст\.?\s*пр[\p{L}]*\.?|асс\.|старший\s+преподав[\p{L}]*|преподав[\p{L}]*|ассистент|магистр|phd|м\.\s*а\.?|и\.\s*о\.?`)
	// a degree abbreviation («ф.-м.ғ.к.», «т.ғ.к.», «к.т.н.»): one to four letters and a dot, repeated
	reAbbrev = regexp.MustCompile(`(?:^|[\s,(])(?:[\p{L}\-]{1,4}\.){2,}[\p{L}]{0,4}`)
)

// examMarker is where the «Емтихан» / «Экзамен» word of an exam cell starts and ends; ok = false for a title.
func examMarker(s string) (int, int, bool) {
	if ms := examMarkers(s); len(ms) > 0 {
		return ms[0][0], ms[0][1], true
	}
	return 0, 0, false
}

// examMarkers are all the «Емтихан» / «Экзамен» words of a cell, titles left out.
func examMarkers(s string) [][2]int {
	var out [][2]int
	for _, m := range reExamWord.FindAllStringIndex(s, -1) {
		w := fold(s[m[0]:m[1]])
		if strings.HasSuffix(w, "экзаменов") || strings.HasPrefix(fold(strings.TrimSpace(s[m[1]:min(len(s), m[1]+12)])), "schedule") {
			continue // «Расписание экзаменов»
		}
		next := fold(s[m[1]:min(len(s), m[1]+30)])
		if strings.HasPrefix(strings.TrimSpace(next), "кесте") {
			continue // «Емтихан кестесі»
		}
		out = append(out, [2]int{m[0], m[1]})
	}
	return out
}

// examDayCell reads a day cell: «Дүйсенбі 14.12.2026», «Пятница 18.12.2026», «Сейсенбі 15.12.2», «14.12.26». wd is
// -1 when no weekday is written; y is 0 when no full or two-digit year is written.
func examDayCell(s string) (wd, d, m, y int, ok bool) {
	s = strings.TrimSpace(s)
	if s == "" || utf8.RuneCountInString(s) > 90 {
		return -1, 0, 0, 0, false
	}
	loc := reDayDate.FindStringSubmatchIndex(s)
	if loc == nil {
		return -1, 0, 0, 0, false
	}
	d, _ = strconv.Atoi(s[loc[2]:loc[3]])
	m, _ = strconv.Atoi(s[loc[4]:loc[5]])
	if d < 1 || d > 31 || m < 1 || m > 12 {
		return -1, 0, 0, 0, false
	}
	if loc[6] >= 0 {
		ys := s[loc[6]:loc[7]]
		switch len(ys) {
		case 4:
			y, _ = strconv.Atoi(ys)
		case 2:
			y, _ = strconv.Atoi(ys)
			y += 2000
		}
	}
	wd = -1
	rest := strings.TrimSpace(s[:loc[0]] + " " + s[loc[1]:])
	for _, w := range strings.Fields(rest) {
		if x := weekday(w); x >= 0 {
			wd = x
			break
		}
	}
	// a bare «14.12» (no weekday, no year) is not a day cell: too easy to find in a note
	if wd < 0 && loc[6] < 0 {
		return -1, 0, 0, 0, false
	}
	// the rest must be the weekday (and «ж.» / «г.»), not a sentence that happens to hold a date
	letters := 0
	for _, r := range rest {
		if unicode.IsLetter(r) {
			letters++
		}
	}
	if letters > 16 {
		return -1, 0, 0, 0, false
	}
	return wd, d, m, y, true
}

// mondayFirst: Go's Sunday = 0 to the parser's Monday = 0.
func mondayFirst(t time.Time) int { return (int(t.Weekday()) + 6) % 7 }

// resolveExamDate picks the year of a day cell. A written year is tried first, then the next and the previous one;
// without a year, the academic year's (September… -> acadStart, January… -> the next). With a weekday, only a year
// whose date falls on it counts, and a replaced year must put the date in the academic year that starts in acadStart.
// corrected: the written year was replaced.
func resolveExamDate(wd, d, m, y, acadStart int) (t time.Time, corrected bool, ok bool) {
	guess := acadStart
	if m < 8 {
		guess++
	}
	cands := []int{guess}
	switch {
	case y > 0 && wd >= 0:
		// a typo («25.12.23») or last year's copy: the written year, its neighbours, then the academic year's; the
		// weekday decides
		cands = []int{y, y + 1, y - 1, guess}
	case y > 0:
		cands = []int{y} // no weekday to correct the year by
	}
	for i, yy := range cands {
		c := time.Date(yy, time.Month(m), d, 0, 0, 0, 0, time.UTC)
		if !inAcadYear(c, acadStart) {
			continue // every date lands in the academic year of the import, never elsewhere
		}
		if c.Day() != d { // 31.11
			continue
		}
		if wd >= 0 && mondayFirst(c) != wd {
			continue
		}
		return c, i > 0, true
	}
	return time.Time{}, false, false
}

// Skip reasons of a sheet that had a schedule in it (brokenSheet: the source is partial).
const (
	reasonBadDates     = "dates could not be recognised"
	reasonNoExams      = "no exams found under the group codes"
	reasonCodesNoDates = "no exam dates recognised in a sheet with group codes and exam cells"
)

// codesWithExams: the sheet has group codes and at least two exam cells (a schedule whose day column was not read).
func codesWithExams(rows [][]string) bool {
	codes, exams := false, 0
	for _, row := range rows {
		for c, v := range row {
			if _, _, ok := examMarker(v); ok && findSlot(v, 0, false) != nil {
				exams++
			} else if !codes && len(codesIn(v, c)) > 0 {
				codes = true
			}
		}
	}
	return codes && exams >= 2
}

// inAcadYear: d is in the academic year that starts in August of acadStart.
func inAcadYear(d time.Time, acadStart int) bool {
	return !d.Before(time.Date(acadStart, time.August, 1, 0, 0, 0, 0, time.UTC)) && !d.After(time.Date(acadStart+1, time.July, 31, 0, 0, 0, 0, time.UTC))
}

// outsideAcadYear: the date as written is a real date of another academic year (its weekday matches, or none is
// written): a stale sheet, not a typo.
func outsideAcadYear(wd, d, m, y, acadStart int) bool {
	if y <= 0 {
		return false
	}
	c := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	if c.Day() != d || inAcadYear(c, acadStart) {
		return false
	}
	return wd < 0 || mondayFirst(c) == wd
}

// codeRow is a row of group codes: the codes per column.
type codeRow struct {
	row  int
	cols map[int][]codeHit
}

// order is the row's code columns, left to right.
func (cr codeRow) order() []int {
	cs := make([]int, 0, len(cr.cols))
	for c := range cr.cols {
		cs = append(cs, c)
	}
	sort.Ints(cs)
	return cs
}

// ParseExamSheet reads one exam schedule sheet. o.AcadStart is the academic year of the import (dates without a
// year).
func ParseExamSheet(sh Sheet, o ParseOptions) ([]ExamGroup, ExamSheetReport) {
	rep := ExamSheetReport{File: o.File, Sheet: strings.TrimSpace(sh.Name)}
	rows := sh.Rows
	nonEmpty := 0
	for _, r := range rows {
		for _, v := range r {
			if strings.TrimSpace(v) != "" {
				nonEmpty++
			}
		}
	}
	if nonEmpty < 8 {
		rep.Skipped = "empty sheet"
		return nil, rep
	}
	// the date column: the one of the first four with the most day cells
	hits := map[int]int{}
	for _, r := range rows {
		for c := 0; c < len(r) && c < 4; c++ {
			if _, _, _, _, ok := examDayCell(r[c]); ok {
				hits[c]++
			}
		}
	}
	dateCol, best := -1, 0
	for c := 0; c < 4; c++ {
		if hits[c] > best {
			dateCol, best = c, hits[c]
		}
	}
	if best < 2 {
		rep.Skipped = "no exam dates (no column of «weekday date» cells)"
		if codesWithExams(rows) {
			rep.Skipped = reasonCodesNoDates + " (no column of «weekday date» cells)"
		}
		return nil, rep
	}
	// group code rows: codes right of the date column, in a row without a day (a code inside an exam cell, «Физика
	// Емтихан 3,4-сабақ (06-057-25-03 тобымен бірге)», is not a header); a cell counts when the codes are what it is
	// about: no exam word or lesson number in it
	var codeRows []codeRow
	for r, row := range rows {
		if _, _, _, _, ok := examDayCell(cell(rows, r, dateCol)); ok {
			continue
		}
		cr := codeRow{row: r, cols: map[int][]codeHit{}}
		for c := dateCol + 1; c < len(row); c++ {
			hs := codesIn(row[c], c)
			if len(hs) == 0 {
				continue
			}
			if _, _, exam := examMarker(row[c]); exam || findSlot(row[c], 0, false) != nil {
				continue
			}
			cr.cols[c] = hs
		}
		if len(cr.cols) > 0 {
			codeRows = append(codeRows, cr)
		}
	}
	if len(codeRows) == 0 {
		rep.Skipped = "no group codes (like 06-057-25-01) in the sheet"
		return nil, rep
	}
	acad := o.AcadStart
	course := 0
	if m := reCourseF.FindStringSubmatch(o.File); m != nil {
		course, _ = strconv.Atoi(m[1])
	} else if m := reCourseS.FindStringSubmatch(sh.Name); m != nil {
		course, _ = strconv.Atoi(m[1])
	}

	type groupAcc struct {
		g    ExamGroup
		seen map[string]bool
		ru   int // «Экзамен» cells
		kk   int // «Емтихан» cells
	}
	groups := map[string]*groupAcc{}
	var order []string
	badDates, outYear, corrected, notExam, noSubject, dayRows := 0, 0, 0, 0, 0, 0
	var notExamSample string
	for ti, cr := range codeRows {
		end := len(rows)
		if ti+1 < len(codeRows) {
			end = codeRows[ti+1].row
		}
		// programme: the nearest non-empty cell above the code row in the group's column (merged headings repeat)
		programmeOf := func(c int) string {
			for r := cr.row - 1; r >= 0 && r >= cr.row-3; r-- {
				v := strings.Join(strings.Fields(cell(rows, r, c)), " ")
				if v != "" && len(codesIn(v, c)) == 0 && (reProgCode.MatchString(v) || strings.ContainsAny(v, "\"“”«»")) && utf8.RuneCountInString(v) <= maxProgramme {
					return clip(strings.Trim(v, " "), 120)
				}
			}
			return ""
		}
		odd := oddCodes(cr.cols)
		var day *time.Time
		var from, to *time.Time
		tableHasDays := false
		for r := cr.row + 1; r < end; r++ {
			row := rows[r]
			dc := cell(rows, r, dateCol)
			if wd, d, m, y, ok := examDayCell(dc); ok {
				dayRows++
				tableHasDays = true
				t, corr, ok := resolveExamDate(wd, d, m, y, acad)
				if !ok {
					if outsideAcadYear(wd, d, m, y, acad) {
						outYear++
					} else {
						badDates++
					}
					day = nil
					continue
				}
				if corr {
					corrected++
				}
				day = &t
				if from == nil || t.Before(*from) {
					from = &t
				}
				if to == nil || t.After(*to) {
					to = &t
				}
			} else {
				blank := true
				for _, v := range row {
					if strings.TrimSpace(v) != "" {
						blank = false
						break
					}
				}
				// a blank row or a row with something else in the date column ends the day
				if blank || strings.TrimSpace(dc) != "" {
					day = nil
					continue
				}
			}
			if day == nil {
				continue
			}
			for _, c := range cr.order() { // left to right: the first column of a group decides its programme
				hs := cr.cols[c]
				v := cell(rows, r, c)
				if strings.TrimSpace(v) == "" {
					continue
				}
				es, ok, why := parseExamCells(v)
				if !ok {
					if why == "no subject" {
						noSubject++
					} else if letterCount(v) >= 3 {
						notExam++
						if notExamSample == "" {
							notExamSample = clip(strings.Join(strings.Fields(v), " "), 60)
						}
					}
					continue
				}
				ru := strings.Contains(fold(v), "экзамен")
				for _, e := range es {
					e.Date = *day
					for _, h := range hs {
						acc := groups[h.code]
						if acc == nil {
							acc = &groupAcc{g: ExamGroup{Code: h.code, Lang: h.lang, Programme: programmeOf(c), Course: course,
								File: o.File, Sheet: rep.Sheet, Odd: odd[h.code]}, seen: map[string]bool{}}
							if odd[h.code] {
								rep.Notes = append(rep.Notes, fmt.Sprintf("group %s: its admission year differs from the other groups of the sheet (a typo?)", h.code))
							}
							if acc.g.Course == 0 {
								acc.g.Course = courseFromCode(h.code, acad)
							}
							groups[h.code] = acc
							order = append(order, h.code)
						}
						k := examKey(e)
						if acc.seen[k] {
							continue // a vertically merged cell, or a code spanning two columns
						}
						acc.seen[k] = true
						acc.g.Exams = append(acc.g.Exams, e)
						if ru {
							acc.ru++
						} else {
							acc.kk++
						}
					}
				}
			}
		}
		if tableHasDays {
			for _, hs := range cr.cols {
				for _, h := range hs {
					if acc := groups[h.code]; acc != nil && acc.g.From == nil {
						acc.g.From, acc.g.To = from, to
					}
				}
			}
		}
	}
	acadName := fmt.Sprintf("%d-%d", acad, acad+1)
	if dayRows > 0 && outYear == dayRows {
		rep.Skipped = fmt.Sprintf("dates are outside the academic year %s (%d day rows)", acadName, dayRows)
		return nil, rep
	}
	if dayRows > 0 && badDates+outYear == dayRows {
		rep.Skipped = fmt.Sprintf(reasonBadDates+" (%d day rows, none matches its weekday)", dayRows)
		return nil, rep
	}
	if len(groups) == 0 {
		reason := reasonNoExams
		if notExam > 0 {
			reason += fmt.Sprintf(" (%d cells without «Емтихан/Экзамен» or a lesson number, e.g. «%s»)", notExam, notExamSample)
		}
		rep.Skipped = reason
		return nil, rep
	}
	if badDates > 0 {
		rep.Notes = append(rep.Notes, fmt.Sprintf("%d day rows skipped: the date does not fall on its weekday", badDates))
	}
	if outYear > 0 {
		rep.Notes = append(rep.Notes, fmt.Sprintf("%d day rows skipped: the date is outside the academic year %s", outYear, acadName))
	}
	if corrected > 0 {
		rep.Notes = append(rep.Notes, fmt.Sprintf("%d day rows: the year was corrected to match the weekday", corrected))
	}
	if notExam > 0 {
		rep.Notes = append(rep.Notes, fmt.Sprintf("%d cells not read as exams, e.g. «%s»", notExam, notExamSample))
	}
	if noSubject > 0 {
		rep.Notes = append(rep.Notes, fmt.Sprintf("%d exam cells without a subject", noSubject))
	}
	sort.Strings(order)
	out := make([]ExamGroup, 0, len(order))
	for _, code := range order {
		acc := groups[code]
		if acc.g.Lang == "" {
			switch {
			case acc.ru > acc.kk:
				acc.g.Lang = "ru"
			case acc.kk > 0:
				acc.g.Lang = "kk"
			}
		}
		sortExams(acc.g.Exams)
		rep.Groups++
		rep.Entries += len(acc.g.Exams)
		out = append(out, acc.g)
	}
	return out, rep
}

// oddCodes: in a row of at least three codes where all but one share the admission year, the odd one.
func oddCodes(cols map[int][]codeHit) map[string]bool {
	years := map[string][]string{}
	n := 0
	for _, hs := range cols {
		for _, h := range hs {
			y := h.code[7:9]
			years[y] = append(years[y], h.code)
			n++
		}
	}
	out := map[string]bool{}
	if n < 3 || len(years) != 2 {
		return out
	}
	for _, codes := range years {
		if len(codes) == 1 && n-1 >= 2 {
			out[codes[0]] = true
		}
	}
	return out
}

func letterCount(s string) int {
	n := 0
	for _, r := range s {
		if unicode.IsLetter(r) {
			n++
		}
	}
	return n
}

func examKey(e Exam) string {
	return e.Date.Format("2006-01-02") + "|" + strings.ToLower(e.Subject) + "|" + e.Slot
}

func sortExams(es []Exam) {
	sort.SliceStable(es, func(i, j int) bool {
		if !es[i].Date.Equal(es[j].Date) {
			return es[i].Date.Before(es[j].Date)
		}
		return es[i].LessonFrom < es[j].LessonFrom
	})
}

// parseExamCell reads one exam cell as one exam (the first one of a cell with several).
func parseExamCell(v string) (Exam, bool, string) {
	es, ok, why := parseExamCells(v)
	if len(es) == 0 {
		return Exam{}, ok, why
	}
	return es[0], ok, why
}

// parseExamCells reads one exam cell. ok = false with why: "not an exam" (no «Емтихан/Экзамен» word and no lesson
// number), "no subject".
//
// A cell may hold several exams: two subgroups at two times («Иностранный язык Экзамен 3,4-занятие … 2610 Экзамен
// 1,2-занятие … 2608 устный билет»), or two subjects on one day, each on its own line. Every further marker word
// that follows a lesson number and brings its own lesson number (or its own subject line) starts another exam; a
// second exam without a subject line has the first one's subject. Parts with the same subject and lesson are one exam
// (the rooms and teachers of its subgroups together); a format written once at the end is every part's. A cell with
// more lesson numbers than it can be split into is one entry with ShowRaw set.
func parseExamCells(v string) ([]Exam, bool, string) {
	text, breaks := collapseCell(v)
	raw := clip(text, maxExamRaw)
	whole := func() ([]Exam, bool, string) {
		e, ok, why := parseExamText(text)
		e.Raw = raw
		if ok && slotsAfter(text, firstMarker(text)) > 1 {
			if es := splitBySlots(text, e.Subject); es != nil {
				for i := range es {
					es[i].Raw = raw
				}
				return mergeCellExams(es), true, ""
			}
			e = Exam{Subject: e.Subject, Raw: raw, ShowRaw: true}
		}
		return []Exam{e}, ok, why
	}
	marks := examMarkers(text)
	if len(marks) < 2 {
		return whole()
	}
	type part struct {
		start, marker int
		own           bool // its own subject line
	}
	parts := []part{{start: 0, marker: marks[0][0], own: true}}
	for i := 1; i < len(marks); i++ {
		p := marks[i][0]
		cur := parts[len(parts)-1]
		sl := findSlot(text[:p], cur.marker, true)
		if sl == nil {
			continue // «Емтихан Экзамен 4,5,6 занятие»: the lesson is still to come
		}
		next := len(text)
		if i+1 < len(marks) {
			next = marks[i+1][0]
		}
		subj := subjectLineBefore(text, breaks, sl[1], p)
		if subj < 0 && findSlot(text[:next], p, true) == nil {
			continue // «… (проектно - творческий экзамен)»: no exam of its own
		}
		if subj >= 0 {
			parts = append(parts, part{start: subj, marker: p, own: true})
		} else {
			parts = append(parts, part{start: p, marker: p})
		}
	}
	if len(parts) == 1 {
		return whole()
	}
	var out []Exam
	for i, pt := range parts {
		end := len(text)
		if i+1 < len(parts) {
			end = parts[i+1].start
		}
		seg := strings.TrimSpace(text[pt.start:end])
		if !pt.own {
			seg = out[0].Subject + " " + seg
		}
		if slotsAfter(seg, firstMarker(seg)) > 1 {
			return whole()
		}
		e, ok, _ := parseExamText(seg)
		if !ok {
			return whole()
		}
		e.Raw = raw
		out = append(out, e)
	}
	return mergeCellExams(out), true, ""
}

// splitBySlots splits a cell with one marker word and several lesson numbers, each followed by its own teacher or
// room («Шет тілі Емтихан 2-3 сабақ оқытушы Сапаров А.Б., 4-5сабақ Жұматов Е.М. 8146 ауд жазбаша билет»). nil when a
// part has neither (the teachers listed together after the lessons: «6-7 сабақ,2-3 сабақ оқытушы А., Б.»).
func splitBySlots(text, subject string) []Exam {
	ms, me, ok := examMarker(text)
	if !ok {
		return nil
	}
	var slots [][]int
	for _, m := range slotMatches(text) {
		if m[0] >= ms {
			slots = append(slots, m)
		}
	}
	if len(slots) < 2 {
		return nil
	}
	_, _, shared := splitDetails(text[me:slots[0][0]]) // «Емтихан ауызша билет (…) 5,6 сабақ …»: every part's format
	var out []Exam
	for i, m := range slots {
		end := len(text)
		if i+1 < len(slots) {
			end = slots[i+1][0]
		}
		e, ok, _ := parseExamText(subject + " Емтихан " + strings.Trim(text[m[0]:end], " ,;"))
		if !ok || e.Slot == "" || e.Room == "" && e.Teacher == "" {
			return nil
		}
		if e.Format == "" {
			e.Format = shared
		}
		out = append(out, e)
	}
	return out
}

// mergeCellExams: a format written once (at the end) is the format of every part of the subject without one; the same
// subject and lesson twice is one exam with all its rooms and teachers.
func mergeCellExams(out []Exam) []Exam {
	for i := range out {
		if out[i].Format != "" {
			continue
		}
		for j := len(out) - 1; j >= 0; j-- {
			if out[j].Format != "" && strings.EqualFold(out[j].Subject, out[i].Subject) {
				out[i].Format = out[j].Format
				break
			}
		}
	}
	var merged []Exam
	for _, e := range out {
		dup := -1
		for k, m := range merged {
			if strings.EqualFold(m.Subject, e.Subject) && m.Slot == e.Slot {
				dup = k
				break
			}
		}
		if dup < 0 {
			merged = append(merged, e)
			continue
		}
		m := &merged[dup]
		m.Room = clip(joinUnique(m.Room, e.Room), maxExamRoom)
		m.Teacher = clip(joinUnique(m.Teacher, e.Teacher), maxExamTeacher)
		if m.Format == "" {
			m.Format = e.Format
		}
	}
	return merged
}

// joinUnique joins two «a, b» lists, each item once.
func joinUnique(a, b string) string {
	var out []string
	seen := map[string]bool{}
	for _, s := range []string{a, b} {
		for _, x := range strings.Split(s, ", ") {
			if x = strings.TrimSpace(x); x != "" && !seen[x] {
				seen[x] = true
				out = append(out, x)
			}
		}
	}
	return strings.Join(out, ", ")
}

// collapseCell collapses the whitespace of a cell; breaks are the offsets (in the result) of the spaces that stand
// for a line break or a run of three or more spaces (wrapped text padded with spaces in the sheets).
func collapseCell(v string) (string, map[int]bool) {
	var b strings.Builder
	breaks := map[int]bool{}
	run, nl := 0, false
	for _, r := range v {
		if unicode.IsSpace(r) {
			run++
			nl = nl || r == '\n' || r == '\r' || r == '\t'
			continue
		}
		if run > 0 && b.Len() > 0 {
			if nl || run >= 3 {
				breaks[b.Len()] = true
			}
			b.WriteByte(' ')
		}
		run, nl = 0, false
		b.WriteRune(r)
	}
	return b.String(), breaks
}

func firstMarker(s string) int {
	if ms, _, ok := examMarker(s); ok {
		return ms
	}
	return 0
}

// slotsAfter counts the lesson numbers («1,2-сабақ») at or after offset from.
func slotsAfter(text string, from int) int {
	n := 0
	for _, m := range slotMatches(text) {
		if m[0] >= from {
			n++
		}
	}
	return n
}

// slotMatches are the lesson numbers of a text: [start, end, numbers start, numbers end] each, without one whose
// word is the start of a longer one.
func slotMatches(text string) [][]int {
	var out [][]int
	for _, m := range reSlot.FindAllStringSubmatchIndex(text, -1) {
		if next, _ := utf8.DecodeRuneInString(text[m[1]:]); unicode.IsLetter(next) {
			continue
		}
		out = append(out, []int{m[4], m[1], m[4], m[5]})
	}
	return out
}

// reFormatWord: words of an exam's format, never of a subject line
var reFormatWord = regexp.MustCompile(`(?i)билет|тест|жазбаша|ауызша|устн|письмен|портфолио|platonus|практикалық|есеп\s+шығ|кейс|эссе|защит|қорға|online|онлайн|оффлайн|офлайн`)

// subjectLineBefore: the start of the line just before the marker at p (after offset from) when that line is a
// subject («Патологиялық физиология»): letters, no lesson number, room, name, title or format word. -1 otherwise.
func subjectLineBefore(text string, breaks map[int]bool, from, p int) int {
	end := p
	for b := p - 1; b > from; b-- {
		if !breaks[b] {
			continue
		}
		line := strings.TrimSpace(text[b+1 : end])
		if line == "" {
			end = b
			continue
		}
		if isSubjectLine(line) {
			return b + 1
		}
		return -1
	}
	return -1
}

func isSubjectLine(s string) bool {
	if utf8.RuneCountInString(s) > maxSubject || letterCount(s) < 3 || strings.HasPrefix(s, "(") {
		return false
	}
	if _, _, ok := examMarker(s); ok {
		return false
	}
	if reSlot.MatchString(s) || reRoom.MatchString(s) || reTitles.MatchString(s) || reFormatWord.MatchString(s) || reAbbrev.MatchString(s) {
		return false
	}
	names := 0
	replaceNames(s, func(string) { names++ })
	return names == 0
}

// parseExamText reads the collapsed text of one exam.
func parseExamText(text string) (Exam, bool, string) {
	var e Exam
	e.Raw = clip(text, maxExamRaw)
	ms, me, hasMarker := examMarker(text)
	sl := findSlot(text, ms, hasMarker)
	if !hasMarker && sl == nil {
		return e, false, "not an exam"
	}
	cut, restFrom := 0, 0
	switch {
	case hasMarker:
		cut, restFrom = ms, me
	default:
		cut, restFrom = sl[0], sl[1]
	}
	subject, before := text[:cut], ""
	// «Сурет II доцент, аға оқытушы Байтенов М.С. Емтихан 1 сабақ»: the teacher before the marker
	if t := reTitles.FindStringIndex(subject); t != nil && t[0] > 0 {
		subject, before = subject[:t[0]], subject[t[0]:]
	}
	e.Subject = clip(strings.Trim(subject, " -–—,.:;"), maxSubject)
	if letterCount(e.Subject) < 2 {
		return e, false, "no subject"
	}
	rest := before + " " + text[restFrom:]
	if sl != nil {
		var nums []int
		for _, f := range reNum.FindAllString(text[sl[2]:sl[3]], -1) {
			n, _ := strconv.Atoi(f)
			if n >= 1 && n <= 16 {
				nums = append(nums, n)
			}
		}
		if len(nums) > 0 {
			strs := make([]string, len(nums))
			lo, hi := nums[0], nums[0]
			for i, n := range nums {
				strs[i] = strconv.Itoa(n)
				lo, hi = min(lo, n), max(hi, n)
			}
			e.LessonFrom, e.LessonTo, e.Slot = lo, hi, strings.Join(strs, ",")
		}
		end := sl[1]
		if hasMarker {
			rest = before + " " + text[me:sl[0]] + " " + text[end:]
		} else {
			rest = before + " " + text[end:]
		}
	}
	e.Room, e.Teacher, e.Format = splitDetails(rest)
	return e, true, ""
}

// findSlot is the lesson number of a cell («1,2-сабақ»): the first one after the marker (a number before it belongs
// to the subject, «Математика 1»), whose word is not the start of a longer one. nil when there is none.
func findSlot(text string, marker int, hasMarker bool) []int {
	for _, m := range slotMatches(text) {
		if hasMarker && m[0] < marker {
			continue
		}
		return m
	}
	return nil
}

// splitDetails takes the rooms and the teachers' names out of the text after the lesson number; what stays (minus
// titles and degrees) is the format: «(Тест)», «Platonus тест», «ауызша билет (тыңдау, сөйлеу, оқу, жазу)».
func splitDetails(rest string) (room, teacher, format string) {
	var rooms []string
	seenRoom := map[string]bool{}
	var lb strings.Builder
	last := 0
	for _, m := range reRoom.FindAllStringSubmatchIndex(rest, -1) {
		r := strings.Join(strings.Fields(rest[m[2]:m[3]]), "") // «Щ - 2» -> «Щ-2»
		for strings.Contains(r, "--") {
			r = strings.ReplaceAll(r, "--", "-")
		}
		lb.WriteString(rest[last:m[0]])
		lb.WriteString(" ")
		last = m[1]
		if m[4] >= 0 {
			// a glued letter only when no other letter follows it («3213а Platonus», not «2604тест»)
			if after, _ := utf8.DecodeRuneInString(rest[m[5]:]); !unicode.IsLetter(after) {
				r += strings.ToLower(strings.TrimSpace(rest[m[4]:m[5]]))
			} else {
				last = m[4] // the letter starts the next word: it stays
			}
		}
		if !seenRoom[r] {
			seenRoom[r] = true
			rooms = append(rooms, r)
		}
	}
	lb.WriteString(rest[last:])
	left := lb.String()
	var names []string
	seenName := map[string]bool{}
	addName := func(n string) {
		if !seenName[n] {
			seenName[n] = true
			names = append(names, n)
		}
	}
	left = replaceNames(left, addName)
	if len(names) == 0 {
		for _, m := range reTitledName.FindAllStringSubmatch(left, -1) {
			addName(m[1])
		}
		left = reTitledName.ReplaceAllString(left, " ")
	}
	left = reTitles.ReplaceAllString(left, " ")
	// a second «Емтихан 5,6-сабақ» in one cell (two teachers, two times): the raw cell keeps it
	left = reSlot.ReplaceAllString(left, "${1} ")
	left = reExamWordPlain.ReplaceAllString(left, " ")
	left = reAbbrev.ReplaceAllString(left, " ")
	left = reAud.ReplaceAllString(left, " ")
	// tidy: brackets around the whole rest, dangling punctuation
	left = strings.Join(strings.Fields(left), " ")
	left = strings.ReplaceAll(left, "( ", "(")
	left = strings.ReplaceAll(left, " )", ")")
	left = reEmpP.ReplaceAllString(left, "")
	left = reComs.ReplaceAllString(left, ",")
	left = reLonePunct.ReplaceAllString(left, " ")
	left = strings.Join(strings.Fields(left), " ")
	left = strings.Trim(left, " ,.;:-–—/")
	if strings.HasPrefix(left, "(") && strings.HasSuffix(left, ")") && strings.Count(left, "(") == 1 {
		left = strings.TrimSpace(left[1 : len(left)-1])
	}
	if strings.Count(left, "(") > strings.Count(left, ")") {
		left += ")"
	}
	if letterCount(left) < 3 {
		left = ""
	}
	return clip(strings.Join(rooms, ", "), maxExamRoom), clip(strings.Join(names, ", "), maxExamTeacher), clip(left, maxExamFormat)
}

// replaceNames cuts «Surname I.I.» names out of s, reporting each one normalised («Гаппасова.А.Г» -> «Гаппасова А.Г.»).
// An «initial» followed by a lower-case letter starts a word («Экономика Құқық»): no name there.
func replaceNames(s string, add func(string)) string {
	var b strings.Builder
	last, from := 0, 0
	for from < len(s) {
		loc := reTeacherName.FindStringSubmatchIndex(s[from:])
		if loc == nil {
			break
		}
		m := make([]int, len(loc))
		for i, v := range loc {
			if v >= 0 {
				v += from
			}
			m[i] = v
		}
		if next, _ := utf8.DecodeRuneInString(s[m[5]:]); unicode.IsLower(next) {
			// not a name; a name may still start inside this match («Преподаватель Серимбетов М.А.»)
			_, w := utf8.DecodeRuneInString(s[m[0]:])
			from = m[0] + w
			continue
		}
		end := m[5]
		if m[6] >= 0 {
			end = m[7]
		}
		second := ""
		if m[8] >= 0 {
			if next, _ := utf8.DecodeRuneInString(s[m[9]:]); !unicode.IsLower(next) {
				second = s[m[8]:m[9]]
				end = m[9]
				if m[10] >= 0 {
					end = m[11]
				}
			}
		}
		name := s[m[2]:m[3]] + " " + s[m[4]:m[5]] + "."
		if second != "" {
			name += second + "."
		}
		add(name)
		b.WriteString(s[last:m[0]])
		b.WriteString(" ")
		last, from = end, end
	}
	b.WriteString(s[last:])
	return b.String()
}
