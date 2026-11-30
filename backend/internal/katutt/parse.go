package katutt

// The sheet parser. KATU publishes one Excel workbook per course and institute; every sheet holds one or more
// groups' weekly timetables. Layouts differ between institutes and even between sheets of one file (column
// order, an extra «Идентификаторлық код» column, two «Аудитория» columns, Kazakh or Russian labels, typos such as
// «Апта кундері», «Дуйсенбі», «Жүма»), so nothing here relies on fixed positions:
//
//  1. a block is found from the data itself: a column of time ranges («8:00 - 8:50») with a column of weekday
//     names right before it; several blocks side by side are several groups;
//  2. the block's columns are named from its header row (subject, kind, teacher, room; the «Идентификаторлық
//     код» column carries Zoom logins and passwords and the «Лауазымы» column is a job title: both are never
//     read), with the usual order as the fallback;
//  3. the group code(s) («06-057-26-01 қазақ тобы») are searched above the header within the block's columns;
//  4. one row is one academic hour; consecutive hours of the same class are merged into one entry.
//
// The parser is pure (a grid of strings in, groups and problems out) so the tests feed it anonymised grids.

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/subgroup"
)

// Sheet is one worksheet as text: Rows[r][c], merged cells already resolved (see xl.go).
type Sheet struct {
	Name string     `json:"name"`
	Rows [][]string `json:"rows"`

	programmeHeadings []programmeHeading
}

type programmeHeading struct {
	row, firstCol, lastCol int
	number, label          string
}

// Lesson is one weekly class of a group. Weekday: Monday = 0 … Sunday = 6; times HH:MM.
type Lesson struct {
	Weekday int    `json:"wd"`
	Starts  string `json:"t"`
	Ends    string `json:"end"`
	Subject string `json:"subject"`
	Kind    string `json:"kind"` // lecture | practice | lab (the group timetable's kinds)
	Teacher string `json:"teacher"`
	Room    string `json:"room"`
	Parity  string `json:"parity"` // every (no sheet marks numerator / denominator weeks so far)
	// Subgroup: the marker at the end of the subject («Python … (А)»), normalised A / B / C / 1…4; "" = every subgroup
	// attends. Subject is then the name without the marker, Raw the cell text it was read from (internal/subgroup).
	Subgroup string `json:"subgroup,omitempty"`
	Raw      string `json:"raw,omitempty"`
}

// GroupTT is one group's timetable as one sheet block gives it.
type GroupTT struct {
	Code      string     `json:"code"`      // «06-057-26-01», a subgroup letter appended («01-077-23-01 а»)
	Programme string     `json:"programme"` // «В057 "Бағдарламалық инженерия"»
	Lang      string     `json:"lang"`      // kk | ru | en | ""
	Course    int        `json:"course"`    // 1…6, 0 unknown
	From      *time.Time `json:"from,omitempty"`
	To        *time.Time `json:"to,omitempty"`
	Lessons   []Lesson   `json:"lessons"`
	File      string     `json:"file"`
	Sheet     string     `json:"sheet"`
}

// Problem is something the admin report shows: a sheet, a block or a file that could not be read.
type Problem struct {
	Institute string `json:"institute,omitempty"`
	File      string `json:"file,omitempty"`
	Sheet     string `json:"sheet,omitempty"`
	Reason    string `json:"reason"`
}

// Limits of one entry (the group timetable's columns).
const (
	maxSubject   = 120
	maxRoom      = 40
	maxRaw       = 300
	maxTeacher   = 80
	maxProgramme = 160
)

// fold lowercases and maps the Kazakh letters to their nearest Russian ones, so «Апта кундері» and «Апта
// күндері», «Дуйсенбі» and «Дүйсенбі» compare equal. Whitespace runs collapse to one space.
func fold(s string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(s) {
		switch r {
		case 'ә':
			r = 'а'
		case 'ғ':
			r = 'г'
		case 'қ':
			r = 'к'
		case 'ң':
			r = 'н'
		case 'ө':
			r = 'о'
		case 'ұ', 'ү':
			r = 'у'
		case 'һ':
			r = 'х'
		case 'і':
			r = 'и'
		case 'ё':
			r = 'е'
		}
		if unicode.IsSpace(r) {
			space = true
			continue
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
		}
		space = false
		b.WriteRune(r)
	}
	return b.String()
}

var dayPrefixes = [7][]string{
	{"дуйсенб", "понедел"},
	{"сейсенб", "вторн"},
	{"сарсенб", "сред"},
	{"бейсенб", "четв"},
	{"жума", "пятн"},
	{"сенби", "сенбы", "суббот"},
	{"жексенб", "воскр"},
}

// weekday reads a weekday cell («Дүйсенбі», «Понедельник», «Жүма»); -1 when it is not one.
func weekday(s string) int {
	f := strings.Trim(fold(s), " .,:;")
	if f == "" || utf8.RuneCountInString(f) > 14 {
		return -1
	}
	for d, ps := range dayPrefixes {
		for _, p := range ps {
			if strings.HasPrefix(f, p) {
				return d
			}
		}
	}
	return -1
}

var reRange = regexp.MustCompile(`^(\d{1,2})\s*[:.]\s*(\d{2})\s*[-–—]?\s*(\d{1,2})\s*[:.]\s*(\d{2})$`)

// timeRange reads «8:00 - 8:50», «08.00-08.50», «9:00 9:50».
func timeRange(s string) (string, string, bool) {
	m := reRange.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return "", "", false
	}
	h1, _ := strconv.Atoi(m[1])
	m1, _ := strconv.Atoi(m[2])
	h2, _ := strconv.Atoi(m[3])
	m2, _ := strconv.Atoi(m[4])
	if h1 > 23 || h2 > 23 || m1 > 59 || m2 > 59 || h2*60+m2 <= h1*60+m1 {
		return "", "", false
	}
	return fmt.Sprintf("%02d:%02d", h1, m1), fmt.Sprintf("%02d:%02d", h2, m2), true
}

func minutes(hm string) int {
	h, _ := strconv.Atoi(hm[:2])
	m, _ := strconv.Atoi(hm[3:])
	return h*60 + m
}

// column roles from a header label
const (
	colNone = iota
	colDay
	colTime
	colSubject
	colKind
	colTeacher
	colSecret // «Идентификаторлық код» (Zoom login / password): never read
	colTitle  // «Лауазымы» / «Должность»: never read
	colRoom
)

func headerRole(label string) int {
	f := fold(label)
	switch {
	case f == "":
		return colNone
	case strings.Contains(f, "апта кун") || strings.Contains(f, "дни недел") || strings.Contains(f, "день недел"):
		return colDay
	case strings.Contains(f, "уакыт") || strings.Contains(f, "время"):
		return colTime
	case strings.Contains(f, "идентиф") || strings.Contains(f, "zoom") || strings.Contains(f, "логин") || strings.Contains(f, "пароль"):
		return colSecret
	case strings.Contains(f, "пан атау") || strings.Contains(f, "наименов") || strings.Contains(f, "дисципл") || f == "пан":
		return colSubject
	case strings.Contains(f, "тур") || strings.Contains(f, "тип") || strings.Contains(f, "вид зан"):
		return colKind
	case strings.Contains(f, "окытушы") || strings.Contains(f, "преподав") || strings.Contains(f, "ф.и.о") || strings.Contains(f, "фио"):
		return colTeacher
	case strings.Contains(f, "лауазым") || strings.Contains(f, "должн"):
		return colTitle
	case strings.Contains(f, "аудит"):
		return colRoom
	}
	return colNone
}

// isHeaderRow: the block's cells name at least a subject column (the day / time columns alone are not enough:
// some sheets repeat «Апта күндері» above every group).
func isHeaderRow(row []string, from, to int) bool {
	subj, other := false, 0
	for c := from; c < to && c < len(row); c++ {
		switch headerRole(row[c]) {
		case colSubject:
			subj = true
		case colNone:
		default:
			other++
		}
	}
	return subj && other >= 1
}

// kind maps the sheet's class type to the group timetable's kinds: «-L», «Л», «Лекция» -> lecture; «-Lab», «ЛЗ»,
// «Лаб» -> lab; «-P», «СПЗ», «СЗ», «-S», «PS», «Студ.» (studio), «СРСП» -> practice. Unknown -> "" (the caller
// counts it and uses lecture).
func kind(s string) string {
	f := strings.Trim(fold(s), " .-–—_:")
	f = strings.ReplaceAll(f, " ", "")
	switch {
	case f == "":
		return ""
	case strings.HasPrefix(f, "lab") || strings.HasPrefix(f, "лаб") || f == "лз" || f == "лр" || strings.HasPrefix(f, "зертх"):
		return "lab"
	case f == "l" || f == "л" || f == "лк" || strings.HasPrefix(f, "лек") || strings.HasPrefix(f, "дарис") || strings.HasPrefix(f, "lec"):
		return "lecture"
	case f == "p" || f == "р" || f == "п" || f == "s" || f == "ps" || f == "пз" || f == "спз" || f == "сз" || f == "сп" ||
		strings.HasPrefix(f, "прак") || strings.HasPrefix(f, "семин") || strings.HasPrefix(f, "студ") || strings.HasPrefix(f, "pr") ||
		strings.HasPrefix(f, "срс") || strings.HasPrefix(f, "сро") || strings.HasPrefix(f, "сож") || strings.HasPrefix(f, "осож"):
		return "practice"
	}
	return ""
}

var (
	reCode     = regexp.MustCompile(`(?:^|[^\d-])(\d{2})\s*-+\s*(\d{3})\s*-+\s*(\d{2})\s*-+\s*(\d{2})(?:$|[^\d])`)
	reSub      = regexp.MustCompile(`^\s*([абвabАБВAB])(?:\s|$|[).,])`)
	reSubParen = regexp.MustCompile(`\(\s*([абвabАБВAB])\s*\)`)
	reTitle    = regexp.MustCompile(`(\d{1,2})\.(\d{1,2})\.(\d{4})\D{0,12}?[-–—]\s*(\d{1,2})\.(\d{1,2})\.(\d{4})`)
	rePeriod   = regexp.MustCompile(`(\d{1,2})\.(\d{1,2})(?:\.(\d{2,4}))?\s*(?:по|до|-|–|—)\s*(\d{1,2})\.(\d{1,2})(?:\.(\d{2,4}))?`)
	reCourseF  = regexp.MustCompile(`(\d)\s*-?\s*(?:курс|kurs)`)
	reCourseS  = regexp.MustCompile(`^\s*(\d)\s*\D`)
	reProgCode = regexp.MustCompile(`[ВBвb]\s?\d{3}`)
	reProgHead = regexp.MustCompile(`^\s*[ВBвb]\s?(\d{3})\s+\S`)
	reSpaces3  = regexp.MustCompile(`\s{3,}|\s*\n\s*`)
	reDecimal0 = regexp.MustCompile(`^(\d+)\.0+$`)
	// a Zoom login / password that slipped out of its column («7373619639 пароль R562Bj»): never stored
	reSecret = regexp.MustCompile(`(?i)парол|логин|password|login|zoom|конференц|\d{3}[\s-]?\d{3}[\s-]?\d{3,4}`)
	// a job title in the room column (the row is shifted against its header)
	reJobTitle = regexp.MustCompile(`(?i)оқытушы|окытушы|преподават|профессор|доцент|ассистент|магистр|phd|меңгеруші`)
)

type codeHit struct {
	code string
	lang string
	text string
	col  int
}

// codesIn finds group codes in one cell: «06-057-26-01 қазақ тобы», «03-073 -26- 17 каз», «01-077-23-01 а орыс топ».
func codesIn(cell string, col int) []codeHit {
	var out []codeHit
	for _, m := range reCode.FindAllStringSubmatchIndex(cell, -1) {
		code := cell[m[2]:m[3]] + "-" + cell[m[4]:m[5]] + "-" + cell[m[6]:m[7]] + "-" + cell[m[8]:m[9]]
		rest := cell[m[9]:]
		if s := reSub.FindStringSubmatch(rest); s != nil {
			code += " " + subLetter(s[1])
		} else if s := reSubParen.FindStringSubmatch(rest); s != nil {
			code += " " + subLetter(s[1]) // «05-059-23-17 қазақ тобы (А)»
		}
		out = append(out, codeHit{code: code, lang: langOf(cell), text: cell, col: col})
	}
	return out
}

// subLetter: the subgroup letter in Cyrillic lowercase (А / A -> а, Б / B -> б).
func subLetter(s string) string {
	switch strings.ToLower(s) {
	case "a", "а":
		return "а"
	case "b", "б":
		return "б"
	}
	return "в"
}

func langOf(s string) string {
	f := fold(s)
	switch {
	case strings.Contains(f, "анг") || strings.Contains(f, "агылш") || strings.Contains(f, "english"):
		return "en"
	case strings.Contains(f, "орыс") || strings.Contains(f, "рус"):
		return "ru"
	case strings.Contains(f, "каз"):
		return "kk"
	}
	return ""
}

// period reads «28.09 по 09.10», «23.11по 11.12», «с 01.09.2026-12.12.2026». The year of a date without one is
// the academic year's: September… -> the start year, January… -> the next.
func period(s string, acadStart int) (*time.Time, *time.Time) {
	m := rePeriod.FindStringSubmatch(s)
	if m == nil {
		return nil, nil
	}
	mk := func(d, mo, y string) *time.Time {
		dd, _ := strconv.Atoi(d)
		mm, _ := strconv.Atoi(mo)
		if dd < 1 || dd > 31 || mm < 1 || mm > 12 {
			return nil
		}
		yy := acadStart
		if mm < 8 {
			yy++
		}
		if y != "" {
			yy, _ = strconv.Atoi(y)
			if yy < 100 {
				yy += 2000
			}
		}
		t := time.Date(yy, time.Month(mm), dd, 0, 0, 0, 0, time.UTC)
		return &t
	}
	a, b := mk(m[1], m[2], m[3]), mk(m[4], m[5], m[6])
	if a == nil || b == nil || b.Before(*a) {
		return nil, nil
	}
	return a, b
}

// titlePeriod reads the period in a sheet's title row («САБАҚ КЕСТЕСІ 19.10.2026 - 23.10.2026 ж.»). Titles are
// often copied from older sheets (a 2025 or 2023 year, an end before the start), so a period counts only when both
// dates fall in the academic year that starts in acadStart.
func titlePeriod(s string, acadStart int) (*time.Time, *time.Time) {
	f := fold(s)
	if !strings.Contains(f, "кесте") && !strings.Contains(f, "расписан") {
		return nil, nil
	}
	m := reTitle.FindStringSubmatch(s)
	if m == nil {
		return nil, nil
	}
	n := func(i int) int { v, _ := strconv.Atoi(m[i]); return v }
	lo := time.Date(acadStart, time.August, 1, 0, 0, 0, 0, time.UTC)
	hi := time.Date(acadStart+1, time.July, 31, 0, 0, 0, 0, time.UTC)
	if n(2) < 1 || n(2) > 12 || n(5) < 1 || n(5) > 12 || n(1) < 1 || n(1) > 31 || n(4) < 1 || n(4) > 31 {
		return nil, nil
	}
	a := time.Date(n(3), time.Month(n(2)), n(1), 0, 0, 0, 0, time.UTC)
	b := time.Date(n(6), time.Month(n(5)), n(4), 0, 0, 0, 0, time.UTC)
	if a.Before(lo) || b.After(hi) || b.Before(a) {
		return nil, nil
	}
	return &a, &b
}

// AcadStart is the first calendar year of the academic year that contains t (September… belongs to it).
func AcadStart(t time.Time) int {
	if t.Month() >= time.August {
		return t.Year()
	}
	return t.Year() - 1
}

// clip shortens to n characters (runes).
func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

// clean: trims, «Рахымбекова Р.К      Байтуова К» -> «Рахымбекова Р.К / Байтуова К», collapses spaces, «2419.0» -> «2419».
func clean(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	parts := reSpaces3.Split(s, -1)
	var keep []string
	for _, p := range parts {
		p = strings.Join(strings.Fields(p), " ")
		p = strings.Trim(p, " ,;")
		if p == "" || p == "-" || p == "—" {
			continue
		}
		if m := reDecimal0.FindStringSubmatch(p); m != nil {
			p = m[1]
		}
		keep = append(keep, p)
	}
	return strings.Join(keep, " / ")
}

// noise: a cell that is not a subject («-», «*», digits only).
func noise(s string) bool {
	letters := 0
	for _, r := range s {
		if unicode.IsLetter(r) {
			letters++
		}
	}
	return letters < 2
}

type block struct {
	dayCol, timeCol, end int
	segments             []segment
}

// findBlocks: every column of time ranges (at least 6) with a weekday name somewhere in the column before it.
func findBlocks(rows [][]string, ncols int) []block {
	var out []block
	for c := 1; c < ncols; c++ {
		times, days := 0, 0
		for _, r := range rows {
			if c < len(r) {
				if _, _, ok := timeRange(r[c]); ok {
					times++
				}
				if weekday(r[c-1]) >= 0 {
					days++
				}
			}
		}
		if times >= 6 && days >= 1 {
			out = append(out, block{dayCol: c - 1, timeCol: c})
		}
	}
	for i := range out {
		if i+1 < len(out) {
			out[i].end = out[i+1].dayCol
		} else {
			out[i].end = ncols
		}
	}
	return out
}

type segment struct {
	header         int // the header row, -1 when none was found
	first, last    int // data rows
	bandFrom       int // rows [bandFrom, header) are searched for codes
	cols           map[int]int
	defaultColumns bool
}

// columns names the block's columns from its header row; without one, the usual order: day, time, subject, kind,
// teacher, id, title, room.
func columns(rows [][]string, h int, b block) (map[int]int, bool) {
	cols := map[int]int{}
	if h >= 0 {
		for c := b.dayCol; c < b.end && c < len(rows[h]); c++ {
			if r := headerRole(rows[h][c]); r != colNone {
				cols[c] = r
			}
		}
		// a two-line header («Сабақ \nуақыты» in one row, the rest in the next) — take the next row's labels too
		if h+1 < len(rows) && !hasTime(rows[h+1], b) {
			for c := b.dayCol; c < b.end && c < len(rows[h+1]); c++ {
				if _, ok := cols[c]; !ok {
					if r := headerRole(rows[h+1][c]); r != colNone {
						cols[c] = r
					}
				}
			}
		}
	}
	has := func(role int) bool {
		for _, r := range cols {
			if r == role {
				return true
			}
		}
		return false
	}
	if has(colSubject) {
		return cols, false
	}
	t := b.timeCol
	cols = map[int]int{t + 1: colSubject, t + 2: colKind, t + 3: colTeacher, t + 4: colSecret, t + 5: colTitle, t + 6: colRoom}
	for c := range cols {
		if c >= b.end {
			delete(cols, c)
		}
	}
	return cols, true
}

func hasTime(row []string, b block) bool {
	if b.timeCol < len(row) {
		_, _, ok := timeRange(row[b.timeCol])
		return ok
	}
	return false
}

// segments splits a block's rows into tables: consecutive rows with a time; a new header row or a long gap ends one.
func segments(rows [][]string, b block) []segment {
	var out []segment
	cur := segment{header: -1, first: -1}
	lastData, prevEnd := -1, 0
	flush := func() {
		if cur.first >= 0 {
			out = append(out, cur)
			prevEnd = cur.last + 1
		}
		cur = segment{header: -1, first: -1}
	}
	for r, row := range rows {
		if isHeaderRow(row, b.dayCol, b.end) {
			flush()
			cur.header = r
			continue
		}
		if hasTime(row, b) {
			if cur.first < 0 {
				cur.first = r
				cur.bandFrom = prevEnd
				if cur.header < 0 {
					// a header a few rows above that the loop already passed belongs to this table
					for k := r - 1; k >= prevEnd && k >= r-4; k-- {
						if isHeaderRow(rows[k], b.dayCol, b.end) {
							cur.header = k
							break
						}
					}
				}
			}
			cur.last = r
			lastData = r
			continue
		}
		if cur.first >= 0 && r-lastData > 6 {
			flush()
		}
	}
	flush()
	for i := range out {
		out[i].cols, out[i].defaultColumns = columns(rows, out[i].header, b)
	}
	return out
}

func cell(rows [][]string, r, c int) string {
	if r < 0 || r >= len(rows) || c < 0 || c >= len(rows[r]) {
		return ""
	}
	return rows[r][c]
}

// ParseOptions carries what the sheet itself does not say.
type ParseOptions struct {
	File      string
	AcadStart int // AcadStart(now)
}

// ParseSheet reads every group block of one sheet.
func ParseSheet(sh Sheet, o ParseOptions) ([]GroupTT, []Problem, Stats) {
	var st Stats
	rows := sh.Rows
	ncols := 0
	nonEmpty := 0
	for _, r := range rows {
		ncols = max(ncols, len(r))
		for _, v := range r {
			if strings.TrimSpace(v) != "" {
				nonEmpty++
			}
		}
	}
	if nonEmpty == 0 {
		return nil, nil, st
	}
	prob := func(reason string) Problem {
		return Problem{File: o.File, Sheet: strings.TrimSpace(sh.Name), Reason: reason}
	}
	blocks := findBlocks(rows, ncols)
	if len(blocks) == 0 {
		if nonEmpty < 15 {
			return nil, nil, st // a notes sheet
		}
		return nil, []Problem{prob("no timetable table (no column of class times next to weekdays)")}, st
	}
	course := 0
	if m := reCourseF.FindStringSubmatch(o.File); m != nil {
		course, _ = strconv.Atoi(m[1])
	} else if m := reCourseS.FindStringSubmatch(sh.Name); m != nil {
		course, _ = strconv.Atoi(m[1])
	}
	sheetFrom, sheetTo := period(sh.Name, o.AcadStart)
	if sheetFrom == nil {
		// the title above the first table
		top := len(rows)
		for _, b := range blocks {
			for r := range rows {
				if hasTime(rows[r], b) {
					top = min(top, r)
					break
				}
			}
		}
		for r := 0; r < top && sheetFrom == nil; r++ {
			for _, v := range rows[r] {
				if f, t := titlePeriod(v, o.AcadStart); f != nil {
					sheetFrom, sheetTo = f, t
					break
				}
			}
		}
	}
	var out []GroupTT
	var problems []Problem
	for i := range blocks {
		blocks[i].segments = segments(rows, blocks[i])
	}
	for i, b := range blocks {
		var left *block
		if i > 0 {
			left = &blocks[i-1]
		}
		for _, sg := range b.segments {
			st.Blocks++
			// group codes and the programme above the header, within the block's columns
			top := sg.first
			if sg.header >= 0 {
				top = sg.header
			}
			var hits []codeHit
			programme, blockSub := "", ""
			foundLabel := false
			for r := sg.bandFrom; r < top; r++ {
				for c := b.dayCol; c < b.end; c++ {
					v := cell(rows, r, c)
					if v == "" {
						continue
					}
					if h := codesIn(v, c); len(h) > 0 {
						hits = append(hits, h...)
						continue
					}
					if m := reSubParen.FindStringSubmatch(v); m != nil && blockSub == "" {
						blockSub = subLetter(m[1]) // «“Радиотехника және электроника” (Б)» above the code
					}
					if !foundLabel && (reProgCode.MatchString(v) || strings.ContainsAny(v, "\"“”«»")) && utf8.RuneCountInString(v) <= maxProgramme {
						foundLabel = true
						// A sign-off ends the permissive search. Recovery below needs a
						// numbered heading that was explicitly merged over the table.
						if !isApprovalLabel(v) {
							programme = clip(strings.Join(strings.Fields(v), " "), 120)
						}
					}
				}
			}
			if len(hits) == 0 {
				// the code sits left of the block's first column (a merged title cell): the nearest code in the band
				// that lies closer to this block than to any other
				for r := sg.bandFrom; r < top; r++ {
					for c := 0; c < ncols; c++ {
						for _, h := range codesIn(cell(rows, r, c), c) {
							if nearestBlock(blocks, c) == b.dayCol {
								hits = append(hits, h)
							}
						}
					}
				}
			}
			if len(hits) == 0 {
				problems = append(problems, prob(fmt.Sprintf("block at column %d: no group code above the table", b.dayCol+1)))
				continue
			}
			lessons, unknown := readLessons(rows, b, sg)
			st.UnknownKinds += unknown
			if len(lessons) == 0 {
				problems = append(problems, prob(fmt.Sprintf("group %s: the table has no classes", hits[0].code)))
				continue
			}
			seen := map[string]bool{}
			for _, h := range hits {
				if blockSub != "" && !strings.Contains(h.code, " ") {
					h.code += " " + blockSub
				}
				if seen[h.code] {
					continue
				}
				seen[h.code] = true
				from, to := sheetFrom, sheetTo
				if f, t := period(h.text, o.AcadStart); f != nil {
					from, to = f, t
				}
				label := programme
				if label == "" {
					label = mergedProgramme(sh.programmeHeadings, b, sg, left, h.code[3:6])
				}
				g := GroupTT{Code: h.code, Programme: label, Lang: h.lang, Course: course, From: from, To: to,
					Lessons: lessons, File: o.File, Sheet: strings.TrimSpace(sh.Name)}
				if g.Course == 0 {
					g.Course = courseFromCode(h.code, o.AcadStart)
				}
				out = append(out, g)
			}
		}
	}
	return out, problems, st
}

func isApprovalLabel(v string) bool {
	// The approval and blank signature date can both be quoted in a table header.
	heading := strings.Trim(fold(v), "\"“”«» ")
	return heading == "бекитемин" || heading == "утверждаю" || strings.HasPrefix(heading, "___")
}

func (sg segment) hasTableHeader(b block) bool {
	return sg.header >= 0 && sg.cols[b.dayCol] == colDay && sg.cols[b.timeCol] == colTime
}

// A merged heading may belong to this table or start at the aligned table on
// its left. The merge must cover this table's full set of labelled columns.
func mergedProgramme(headings []programmeHeading, b block, sg segment, left *block, programmeNumber string) string {
	if len(headings) == 0 || !sg.hasTableHeader(b) {
		return ""
	}
	leftCol, leftBandFrom := -1, 0
	if left != nil {
		for _, lg := range left.segments {
			if lg.header == sg.header && lg.hasTableHeader(*left) {
				leftCol, leftBandFrom = left.dayCol, lg.bandFrom
				break
			}
		}
	}
	lastCol := b.timeCol
	for c := range sg.cols {
		lastCol = max(lastCol, c)
	}
	var label string
	for _, heading := range headings {
		if heading.number != programmeNumber || heading.row < sg.bandFrom || heading.row >= sg.header || heading.lastCol < lastCol {
			continue
		}
		if heading.firstCol != b.dayCol && (heading.firstCol != leftCol || heading.row < leftBandFrom) {
			continue
		}
		if label != "" && label != heading.label {
			return ""
		}
		label = heading.label
	}
	if utf8.RuneCountInString(label) > maxProgramme {
		return ""
	}
	return clip(label, 120)
}

func nearestBlock(blocks []block, col int) int {
	best, dist := -1, 1<<30
	for _, b := range blocks {
		d := col - b.dayCol
		if d < 0 {
			d = -d * 2 // a code right of a block's start belongs to it more than to the next one
		}
		if d < dist {
			best, dist = b.dayCol, d
		}
	}
	return best
}

// courseFromCode: «06-057-26-01» was admitted in 2026 -> course 1 in 2026–2027.
func courseFromCode(code string, acadStart int) int {
	yy, err := strconv.Atoi(code[7:9])
	if err != nil {
		return 0
	}
	c := acadStart%100 - yy + 1
	if c < 1 || c > 6 {
		return 0
	}
	return c
}

// readLessons reads a segment's rows into merged classes. unknown counts class types that kind() did not know.
func readLessons(rows [][]string, b block, sg segment) ([]Lesson, int) {
	pick := func(row []string, role int) string {
		var cs []int
		for c, r := range sg.cols {
			if r == role {
				cs = append(cs, c)
			}
		}
		sort.Ints(cs)
		for _, c := range cs {
			if c < len(row) {
				if v := clean(row[c]); v != "" {
					return v
				}
			}
		}
		return ""
	}
	var out []Lesson
	unknown := 0
	day, prevStart := -1, -1
	for r := sg.first; r <= sg.last; r++ {
		row := rows[r]
		st, en, ok := timeRange(cell(rows, r, b.timeCol))
		if !ok {
			continue
		}
		if d := weekday(cell(rows, r, b.dayCol)); d >= 0 {
			day = d
		} else if day >= 0 && prevStart >= 0 && minutes(st) < prevStart {
			day++ // a merged weekday cell: the times start again from the morning
		}
		prevStart = minutes(st)
		if day < 0 || day > 6 {
			continue
		}
		subj := pick(row, colSubject)
		if subj == "" || noise(subj) || reSecret.MatchString(subj) {
			continue
		}
		teacher, room := pick(row, colTeacher), pick(row, colRoom)
		if reSecret.MatchString(teacher) {
			teacher = ""
		}
		if reSecret.MatchString(room) || reJobTitle.MatchString(room) {
			room = ""
		}
		rawKind := pick(row, colKind)
		k := kind(rawKind)
		if k == "" {
			if rawKind != "" {
				unknown++
			}
			k = "lecture"
		}
		parts := subgroup.Split(subj)
		teachers, rooms := splitPer(teacher, len(parts), false), splitPer(room, len(parts), true)
		for i, p := range parts {
			l := Lesson{Weekday: day, Starts: st, Ends: en, Subject: clip(p.Name, maxSubject), Kind: k,
				Teacher: clip(teachers[i], maxTeacher), Room: clip(rooms[i], maxRoom), Parity: "every", Subgroup: p.Sub}
			if p.Raw != p.Name {
				l.Raw = clip(p.Raw, maxRaw)
			}
			out = mergeLesson(out, l)
		}
	}
	return out, unknown
}

// mergeLesson appends l, or extends the earlier class of the same subgroup that it continues (consecutive hours of
// one class are one entry). A cell with two subgroups' classes yields two lessons per hour, so the look-back skips
// the other subgroup's lesson of the same day.
func mergeLesson(out []Lesson, l Lesson) []Lesson {
	for j := len(out) - 1; j >= 0 && j >= len(out)-4; j-- {
		p := &out[j]
		if p.Weekday != l.Weekday {
			break
		}
		if p.Subgroup != l.Subgroup {
			continue
		}
		gap := minutes(l.Starts) - minutes(p.Ends)
		if p.Subject == l.Subject && p.Kind == l.Kind && p.Teacher == l.Teacher && p.Room == l.Room && gap >= 0 && gap <= 20 {
			p.Ends = l.Ends
			return out
		}
		break
	}
	return append(out, l)
}

// reTeacherCut: a teacher list without a separator («Құрметқан.Т. Абдулхай.Н.Х,») breaks where a name ends in an
// initial or a dot and the next word starts with a capital followed by a lower-case letter.
var reTeacherCut = regexp.MustCompile(`([.,]|\s[А-ЯӘІҢҒҮҰҚӨҺA-Z]|\.[А-ЯӘІҢҒҮҰҚӨҺA-Z])\s+([А-ЯӘІҢҒҮҰҚӨҺA-Z][а-яәіңғүұқөһa-z])`)

// splitPer splits a teacher / room cell into n pieces for the n subjects of one cell (their order is the subjects'
// order): by « / », by commas, by spaces for rooms; when it does not give exactly n pieces, every subject gets the
// whole cell (nothing is guessed).
func splitPer(cell string, n int, spaces bool) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = cell
	}
	if n < 2 || cell == "" {
		return out
	}
	try := func(ps []string, digits bool) bool {
		var keep []string
		for _, p := range ps {
			if p = strings.Trim(strings.TrimSpace(p), ",; "); p != "" {
				keep = append(keep, p)
			}
		}
		if len(keep) != n {
			return false
		}
		if digits { // rooms split by spaces only when every part is a room number («3106 б» is one room)
			for _, p := range keep {
				if !strings.ContainsAny(p, "0123456789") {
					return false
				}
			}
		}
		copy(out, keep)
		return true
	}
	if try(strings.Split(cell, " / "), false) || try(strings.Split(cell, ","), false) || (spaces && try(strings.Fields(cell), true)) {
		return out
	}
	if spaces {
		return out
	}
	// «Фамилия.И.О Фамилия И.»: cut at the name boundaries
	var ps []string
	last := 0
	for _, m := range reTeacherCut.FindAllStringSubmatchIndex(cell, -1) {
		ps = append(ps, cell[last:m[3]])
		last = m[4]
	}
	ps = append(ps, cell[last:])
	try(ps, false)
	return out
}

// Stats counts what a parse saw.
type Stats struct {
	Blocks       int `json:"blocks"`
	UnknownKinds int `json:"unknown_kinds"`
}
