package lessonremind

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/groups"
)

// The pure part: which classes of a day are due for a reminder at a moment, the day's holidays and the texts.
// No database, no clock: everything is an argument (schedule_test.go).

// Choices are the minutes a student can pick; DefaultMinutes applies without a settings row.
var Choices = []int{10, 15, 30}

const DefaultMinutes = 15

// ValidMinutes reports whether m is one of Choices.
func ValidMinutes(m int) bool {
	for _, c := range Choices {
		if c == m {
			return true
		}
	}
	return false
}

// OwnEntry is one class of the timetable the student keeps on the device (frontend TimetableEntry).
type OwnEntry struct {
	Wd   int    `json:"wd"`   // Monday = 0 … Sunday = 6
	T    string `json:"t"`    // HH:MM
	End  string `json:"end"`  // HH:MM
	Name string `json:"name"` // the subject
	Room string `json:"room"`
}

// MaxOwn bounds the device timetable copy (the same as a group's MaxEntries).
const MaxOwn = 120

var reHHMM = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

// CleanOwn validates the device timetable: weekday, HH:MM start before its end, a subject of 1–120 characters, a
// room of at most 40. ok is false (nothing is stored) on any bad row, so the client sees the problem.
func CleanOwn(in []OwnEntry) ([]OwnEntry, bool) {
	if len(in) > MaxOwn {
		return nil, false
	}
	out := make([]OwnEntry, 0, len(in))
	for _, e := range in {
		e.Name = strings.Join(strings.Fields(e.Name), " ")
		e.Room = strings.Join(strings.Fields(e.Room), " ")
		if e.Wd < 0 || e.Wd > 6 || !reHHMM.MatchString(e.T) || !reHHMM.MatchString(e.End) || e.End <= e.T ||
			e.Name == "" || utf8.RuneCountInString(e.Name) > 120 || utf8.RuneCountInString(e.Room) > 40 {
			return nil, false
		}
		out = append(out, e)
	}
	return out, true
}

// Merge is the student's whole weekly timetable as the reminders read it: the classes of their groups (the
// official one already filtered by groups.LoadMine: period, a starosta's class wins) plus the device timetable.
// The same precedence as the client (lib/timetable classesForDate): an own device class hides an official class
// that overlaps it on that weekday, and an own class equal to a group class (same day, start and subject) is one
// class, not two.
func Merge(entries []groups.Entry, officialGroup int64, own []OwnEntry) []groups.Entry {
	mine := make([]groups.Entry, 0, len(own))
	for i, o := range own {
		mine = append(mine, groups.Entry{ID: -int64(i + 1), Weekday: o.Wd, Starts: o.T, Ends: o.End, Subject: o.Name, Room: o.Room, Parity: "every"})
	}
	out := make([]groups.Entry, 0, len(entries)+len(mine))
	for _, e := range entries {
		if officialGroup != 0 && e.GroupID == officialGroup && overlaps(e, mine) {
			continue
		}
		out = append(out, e)
	}
	for _, m := range mine {
		dup := false
		for _, e := range out {
			if e.ID > 0 && e.Weekday == m.Weekday && e.Starts == m.Starts && strings.EqualFold(strings.TrimSpace(e.Subject), m.Subject) {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, m)
		}
	}
	return out
}

func overlaps(e groups.Entry, list []groups.Entry) bool {
	for _, m := range list {
		if m.Weekday == e.Weekday && m.Starts < e.Ends && e.Starts < m.Ends {
			return true
		}
	}
	return false
}

// Period is a span of calendar dates (inclusive), e.g. «Каникулы» of the student's Platonus academic calendar.
type Period struct{ From, To time.Time }

// fixedHolidays are Kazakhstan's public days off that fall on the same date every year (Labour Code art. 84 and
// the law on holidays). Movable ones (Kurban ait) and the government's yearly day-off transfers are not here: on
// those days a reminder may still go out.
var fixedHolidays = map[[2]int]bool{
	{1, 1}: true, {1, 2}: true, {1, 7}: true, {3, 8}: true, {3, 21}: true, {3, 22}: true, {3, 23}: true,
	{5, 1}: true, {5, 7}: true, {5, 9}: true, {7, 6}: true, {8, 30}: true, {10, 25}: true, {12, 16}: true,
}

// Holiday reports whether the calendar date d (its year, month and day; the clock is ignored) is a public day off
// or inside one of the university's holiday periods.
func Holiday(d time.Time, periods []Period) bool {
	if fixedHolidays[[2]int{int(d.Month()), d.Day()}] {
		return true
	}
	day := date(d)
	for _, p := range periods {
		if !day.Before(date(p.From)) && !day.After(date(p.To)) {
			return true
		}
	}
	return false
}

func date(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// Reminder is one class to remind about now.
type Reminder struct {
	Date    string    // YYYY-MM-DD (Almaty)
	Starts  string    // HH:MM, after a one-day change
	Subject string    //
	Room    string    //
	At      time.Time // the class starts
	Left    int       // whole minutes until it starts (1 … the chosen minutes)
}

// Due lists the classes of one day (groups.Day: weekday, week parity and one-day changes applied) whose reminder
// is due at now: from start − minutes until the class starts. A run that was late still reminds while the class
// has not begun («Сабаққа 4 минут қалды»); after the start nothing is sent. Cancelled classes never are. Two classes
// at the same start are one reminder (the first, in groups.Day's order). Times are Asia/Almaty, which has no DST.
func Due(day []groups.Occurrence, now time.Time, minutes int) []Reminder {
	if !ValidMinutes(minutes) {
		minutes = DefaultMinutes
	}
	seen := map[string]bool{}
	var out []Reminder
	for _, o := range day {
		if o.Cancelled || seen[o.Starts] {
			continue
		}
		d, err := time.ParseInLocation("2006-01-02 15:04", o.Date+" "+o.Starts, groups.Almaty)
		if err != nil {
			continue
		}
		fire := d.Add(-time.Duration(minutes) * time.Minute)
		if now.Before(fire) || !now.Before(d) {
			continue
		}
		seen[o.Starts] = true
		left := int(math.Ceil(d.Sub(now).Minutes()))
		left = max(1, min(left, minutes))
		out = append(out, Reminder{Date: o.Date, Starts: o.Starts, Subject: strings.TrimSpace(o.Subject), Room: strings.TrimSpace(o.Room), At: d, Left: left})
	}
	return out
}

// Text is the push: title «Сабаққа 15 минут қалды», body «Математика, 1-305» (kk, ru, en; anything else is kk).
func Text(lang string, r Reminder) (title, body string) {
	switch lang {
	case "ru":
		title = fmt.Sprintf("До пары %d %s", r.Left, ruMinutes(r.Left))
	case "en":
		title = fmt.Sprintf("Class in %d minute%s", r.Left, map[bool]string{true: "", false: "s"}[r.Left == 1])
	default:
		title = fmt.Sprintf("Сабаққа %d минут қалды", r.Left)
	}
	body = r.Subject
	if r.Room != "" {
		body += ", " + r.Room
	}
	return title, body
}

// Line is the whole reminder on one line: «Сабаққа 15 минут қалды: Математика, 1-305».
func Line(lang string, r Reminder) string {
	t, b := Text(lang, r)
	return t + ": " + b
}

func ruMinutes(n int) string {
	switch {
	case n%10 == 1 && n%100 != 11:
		return "минута"
	case n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14):
		return "минуты"
	}
	return "минут"
}
