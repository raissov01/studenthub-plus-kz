package legacy

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
)

// EventKind classifies a calendar entry.
type EventKind string

const (
	EventSemester     EventKind = "semester"      // «Начало/Конец семестра» (+ «Всего недель»)
	EventBoundary     EventKind = "boundary"      // «Рубежный контроль N»
	EventExamSession  EventKind = "exam_session"  // «Сессия»
	EventPractice     EventKind = "practice"      // under the «Практика» heading
	EventFinalGrading EventKind = "final_grading" // «Начало/Конец периода выставления итоговой оценки»
	EventHoliday      EventKind = "holiday"       // «Каникулы» / «Праздники» (UNVERIFIED: not present in the sample)
	EventOther        EventKind = "other"
)

// Event is one dated entry of the academic calendar.
type Event struct {
	Semester string // h4 heading, e.g. "Осенний-зимний семестр"
	Section  string // h5 heading, e.g. "Рубежные контроли"
	Name     string // row label
	Kind     EventKind
	Number   int    // N of «Рубежный контроль N», 0 otherwise
	Raw      string // the date text as shown (semester-like pairs: "start - end")
	RawStart string // «Начало X» text of a start/end pair
	RawEnd   string
	Start    time.Time // zero if the date text was not understood
	End      time.Time // equals Start for a single day
	Weeks    int       // semester events only
}

// HasDates reports whether the date text was parsed.
func (e Event) HasDates() bool { return !e.Start.IsZero() }

// Calendar is the parsed calendarview page.
type Calendar struct {
	Title    string // the programme/cohort line of the header
	YearFrom int    // academic year start (2026 for 2026-2027)
	YearTo   int
	Events   []Event
}

var (
	yearsRe = regexp.MustCompile(`(\d{4})\s*-\s*(\d{4})\s+учебный`)
	rkRe    = regexp.MustCompile(`(?i)рубежный контроль\s*(\d+)`)
	// "12-16 октября", "14 декабря - 25 декабря", "1 сентября", "30 декабря - 5 января"
	rangeRe  = regexp.MustCompile(`^(\d{1,2})(?:\s+([^\d\s\-–—]+))?\s*[-–—]\s*(\d{1,2})\s+([^\d\s\-–—]+)$`)
	singleRe = regexp.MustCompile(`^(\d{1,2})\s+([^\d\s\-–—]+)$`)
)

var ruMonths = map[string]time.Month{
	"января": 1, "февраля": 2, "марта": 3, "апреля": 4, "мая": 5, "июня": 6, "июля": 7, "августа": 8,
	"сентября": 9, "октября": 10, "ноября": 11, "декабря": 12,
	// Kazakh genitive-less forms (UNVERIFIED)
	"қаңтар": 1, "ақпан": 2, "наурыз": 3, "сәуір": 4, "мамыр": 5, "маусым": 6, "шілде": 7, "тамыз": 8,
	"қыркүйек": 9, "қазан": 10, "қараша": 11, "желтоқсан": 12,
}

// academic year runs September..August: months >= 9 belong to YearFrom, others to YearTo.
func yearFor(m time.Month, from, to int) int {
	if m >= time.September {
		return from
	}
	return to
}

func parseDateText(raw string, from, to int) (time.Time, time.Time, bool) {
	s := strings.ToLower(collapse(raw))
	mk := func(d int, mon time.Month) time.Time {
		y := yearFor(mon, from, to)
		return time.Date(y, mon, d, 0, 0, 0, 0, time.UTC)
	}
	if from == 0 {
		return time.Time{}, time.Time{}, false
	}
	if m := rangeRe.FindStringSubmatch(s); m != nil {
		d1, _ := strconv.Atoi(m[1])
		d2, _ := strconv.Atoi(m[3])
		m2, ok2 := ruMonths[m[4]]
		m1, ok1 := ruMonths[m[2]]
		if m[2] == "" {
			m1, ok1 = m2, ok2
		}
		if !ok1 || !ok2 {
			return time.Time{}, time.Time{}, false
		}
		return mk(d1, m1), mk(d2, m2), true
	}
	if m := singleRe.FindStringSubmatch(s); m != nil {
		d, _ := strconv.Atoi(m[1])
		if mon, ok := ruMonths[m[2]]; ok {
			t := mk(d, mon)
			return t, t, true
		}
	}
	return time.Time{}, time.Time{}, false
}

// ParseCalendar parses the calendarview page. Dates carry no year on the page; they are resolved
// against the "на YYYY - YYYY учебный год" header (September..December -> first year).
func ParseCalendar(src string) (*Calendar, error) {
	doc, err := parseHTML(src)
	if err != nil {
		return nil, err
	}
	header := findFirst(doc, func(n *html.Node) bool { return n.Type == html.ElementNode && hasClass(n, "plainHeader") })
	hasRows := findFirst(doc, func(n *html.Node) bool { return n.Type == html.ElementNode && hasClass(n, "tdPeriodName") }) != nil
	if header == nil && !hasRows {
		return nil, notRecognized(doc, "calendar header not found")
	}
	cal := &Calendar{}
	if header != nil {
		// header lines are separated by <br>
		var lines []string
		var cur strings.Builder
		walk(header, func(n *html.Node) bool {
			switch {
			case n.Type == html.TextNode:
				cur.WriteString(n.Data)
			case isEl(n, "br"):
				lines = append(lines, collapse(cur.String()))
				cur.Reset()
			}
			return true
		})
		lines = append(lines, collapse(cur.String()))
		for _, l := range lines {
			if m := yearsRe.FindStringSubmatch(l); m != nil {
				cal.YearFrom, _ = strconv.Atoi(m[1])
				cal.YearTo, _ = strconv.Atoi(m[2])
			}
		}
		if len(lines) > 0 {
			cal.Title = lines[len(lines)-1]
		}
	}

	var semester, section string
	started := header == nil
	var rows []Event
	walk(doc, func(n *html.Node) bool {
		if n.Type != html.ElementNode {
			return true
		}
		if n == header {
			started = true
			return false
		}
		if !started {
			return true
		}
		switch {
		case n.Data == "h4":
			semester, section = text(n), ""
			return false
		case n.Data == "h5":
			section = text(n)
			return false
		case n.Data == "td" && hasClass(n, "tdPeriodName"):
			val := ""
			for s := n.NextSibling; s != nil; s = s.NextSibling {
				if isEl(s, "td") && hasClass(s, "tdPeriod") {
					val = text(s)
					break
				}
			}
			rows = append(rows, Event{Semester: semester, Section: section, Name: text(n), Raw: val})
			return false
		}
		return true
	})

	paired := map[string]int{} // semester|base -> index in cal.Events
	for _, e := range rows {
		e.Kind = classifyEvent(e)
		if m := rkRe.FindStringSubmatch(e.Name); m != nil {
			e.Number, _ = strconv.Atoi(m[1])
		}
		lname := strings.ToLower(e.Name)
		switch {
		case strings.Contains(lname, "всего недель"):
			w, err := strconv.Atoi(strings.TrimSpace(e.Raw))
			if err != nil {
				continue
			}
			if i, ok := paired[e.Semester+"|семестра"]; ok {
				cal.Events[i].Weeks = w
			} else {
				cal.Events = append(cal.Events, Event{Semester: e.Semester, Name: "Семестр", Kind: EventSemester, Weeks: w})
				paired[e.Semester+"|семестра"] = len(cal.Events) - 1
			}
			continue
		case strings.HasPrefix(lname, "начало "), strings.HasPrefix(lname, "конец "):
			isStart := strings.HasPrefix(lname, "начало ")
			base := strings.TrimSpace(lname[strings.Index(lname, " ")+1:])
			key := e.Semester + "|" + base
			i, ok := paired[key]
			if !ok {
				ev := Event{Semester: e.Semester, Section: e.Section, Kind: e.Kind}
				switch e.Kind {
				case EventSemester:
					ev.Name = "Семестр"
				case EventFinalGrading:
					ev.Name = "Выставление итоговой оценки"
				default:
					ev.Name = base
					if r := []rune(base); len(r) > 0 {
						ev.Name = strings.ToUpper(string(r[:1])) + string(r[1:])
					}
				}
				cal.Events = append(cal.Events, ev)
				i = len(cal.Events) - 1
				paired[key] = i
			}
			ev := &cal.Events[i]
			t, _, ok := parseDateText(e.Raw, cal.YearFrom, cal.YearTo)
			if isStart {
				ev.RawStart = e.Raw
				if ok {
					ev.Start = t
				}
			} else {
				ev.RawEnd = e.Raw
				if ok {
					ev.End = t
				}
			}
			ev.Raw = strings.TrimSpace(ev.RawStart + " - " + ev.RawEnd)
			ev.Raw = strings.Trim(ev.Raw, " -")
			continue
		}
		if s, en, ok := parseDateText(e.Raw, cal.YearFrom, cal.YearTo); ok {
			e.Start, e.End = s, en
		}
		cal.Events = append(cal.Events, e)
	}
	return cal, nil
}

func classifyEvent(e Event) EventKind {
	n := strings.ToLower(e.Name)
	sec := strings.ToLower(e.Section)
	switch {
	case strings.Contains(n, "семестр") && (strings.HasPrefix(n, "начало") || strings.HasPrefix(n, "конец")):
		return EventSemester
	case strings.Contains(n, "итогов") && strings.Contains(n, "оценк"):
		return EventFinalGrading
	case rkRe.MatchString(n):
		return EventBoundary
	case strings.Contains(n, "сессия"):
		return EventExamSession
	case strings.Contains(n, "каникул") || strings.Contains(n, "праздник") || strings.Contains(sec, "каникул") || strings.Contains(sec, "праздник"):
		return EventHoliday
	case strings.Contains(sec, "практик") || strings.Contains(n, "практик"):
		return EventPractice
	}
	return EventOther
}
