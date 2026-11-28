package groups

import (
	"fmt"
	"html"
	"sort"
	"strings"
	"time"
	_ "time/tzdata" // Asia/Almaty must resolve in minimal images
)

// Almaty is the clock every date in this package is read in (the site, the bot and notify agree).
var Almaty = func() *time.Location {
	if l, err := time.LoadLocation("Asia/Almaty"); err == nil {
		return l
	}
	return time.FixedZone("Asia/Almaty", 5*3600)
}()

// Entry is one weekly class of a group. Weekday: Monday = 0 … Sunday = 6.
type Entry struct {
	ID      int64  `json:"id"`
	GroupID int64  `json:"group_id"`
	Weekday int    `json:"wd"`
	Starts  string `json:"t"`
	Ends    string `json:"end"`
	Subject string `json:"subject"`
	Room    string `json:"room"`
	Teacher string `json:"teacher"`
	Kind    string `json:"kind"`   // lecture | practice | lab
	Parity  string `json:"parity"` // every | num | den
	// Subgroup: the official class is for one subgroup of the group (A, B, C, 1…4; internal/subgroup). In Mine it is
	// set only on a class that still shows without the student's choice (the screens tag it «А»); a class the student's
	// choice kept carries "". Manual (starosta) classes never have one.
	Subgroup string `json:"subgroup,omitempty"`
}

// Title is the subject with the subgroup tag when the class is for one subgroup only: «Python тілінде программалау (А)».
func (e Entry) Title() string {
	if e.Subgroup == "" {
		return e.Subject
	}
	return e.Subject + " (" + SubgroupLabel(e.Subgroup) + ")"
}

// Override changes one class on one date: cancelled, or another room / time.
type Override struct {
	EntryID   int64   `json:"entry_id"`
	GroupID   int64   `json:"group_id"`
	Date      string  `json:"date"` // YYYY-MM-DD
	Cancelled bool    `json:"cancelled"`
	Room      *string `json:"room"`
	Starts    *string `json:"t"`
	Ends      *string `json:"end"`
	Note      *string `json:"note"`
}

// Occurrence is a class as it happens on one date, the override applied.
type Occurrence struct {
	Entry
	Date      string `json:"date"`
	Cancelled bool   `json:"cancelled"`
	Changed   bool   `json:"changed"`
	Note      string `json:"note"`
}

// dayNum is the number of days since 1970-01-01 of d's calendar date (no clock, no DST).
func dayNum(d time.Time) int {
	y, m, dd := d.Date()
	return int(time.Date(y, m, dd, 0, 0, 0, 0, time.UTC).Unix() / 86400)
}

// weekdayOf: Monday = 0 … Sunday = 6. 1970-01-01 was a Thursday (3).
func weekdayOfNum(n int) int { return ((n+3)%7 + 7) % 7 }

// WeekParity is "num" (числитель / алым) for the week containing semesterStart and every second week
// from it, "den" (знаменатель / бөлім) for the others, in both directions. Weeks run Monday–Sunday.
func WeekParity(semesterStart, d time.Time) string {
	a := dayNum(semesterStart)
	b := dayNum(d)
	weeks := ((b - weekdayOfNum(b)) - (a - weekdayOfNum(a))) / 7 // exact: both are Mondays
	if weeks%2 == 0 {
		return "num"
	}
	return "den"
}

// ParseDate reads YYYY-MM-DD as a calendar date (UTC midnight; only the date is used).
func ParseDate(s string) (time.Time, bool) {
	t, err := time.Parse("2006-01-02", s)
	return t, err == nil && t.Year() >= 2000 && t.Year() <= 2100
}

// Occurs reports whether e happens on d. Without a semester start the parity is unknown and
// numerator / denominator classes are listed every week (the UI labels them).
func Occurs(e Entry, d time.Time, semesterStart *time.Time) bool {
	if weekdayOfNum(dayNum(d)) != e.Weekday {
		return false
	}
	if e.Parity == "every" || e.Parity == "" || semesterStart == nil {
		return true
	}
	return WeekParity(*semesterStart, d) == e.Parity
}

// Day lists the classes of one date: entries that occur that day with their override for that
// date applied (an override replaces the room / time it sets; cancelled stays in the list,
// marked). Sorted by start time.
func Day(entries []Entry, overrides []Override, d time.Time, semesterStart map[int64]*time.Time) []Occurrence {
	date := d.Format("2006-01-02")
	ov := map[int64]Override{}
	for _, o := range overrides {
		if o.Date == date {
			ov[o.EntryID] = o
		}
	}
	var out []Occurrence
	for _, e := range entries {
		if !Occurs(e, d, semesterStart[e.GroupID]) {
			continue
		}
		oc := Occurrence{Entry: e, Date: date}
		if o, ok := ov[e.ID]; ok {
			oc.Changed = true
			oc.Cancelled = o.Cancelled
			if o.Room != nil {
				oc.Room = *o.Room
			}
			if o.Starts != nil && o.Ends != nil {
				oc.Starts, oc.Ends = *o.Starts, *o.Ends
			}
			if o.Note != nil {
				oc.Note = *o.Note
			}
		}
		out = append(out, oc)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Starts != out[j].Starts {
			return out[i].Starts < out[j].Starts
		}
		return out[i].Subject < out[j].Subject
	})
	return out
}

// ---------- texts (kk / ru; the API and the bot speak only these two) ----------

var (
	weekdaysKK = []string{"дүйсенбі", "сейсенбі", "сәрсенбі", "бейсенбі", "жұма", "сенбі", "жексенбі"}
	weekdaysRU = []string{"понедельник", "вторник", "среда", "четверг", "пятница", "суббота", "воскресенье"}
	kindKK     = map[string]string{"lecture": "дәріс", "practice": "практика", "lab": "зертханалық"}
	kindRU     = map[string]string{"lecture": "лекция", "practice": "практика", "lab": "лабораторная"}
)

func tr(lang, kk, ru string) string {
	if lang == "ru" {
		return ru
	}
	return kk
}

func weekdayName(lang string, wd int) string {
	if wd < 0 || wd > 6 {
		return ""
	}
	return tr(lang, weekdaysKK[wd], weekdaysRU[wd])
}

func kindName(lang, k string) string {
	if lang == "ru" {
		return kindRU[k]
	}
	return kindKK[k]
}

func parityName(lang, p string) string {
	switch p {
	case "num":
		return tr(lang, "алым апта", "числитель")
	case "den":
		return tr(lang, "бөлім апта", "знаменатель")
	}
	return ""
}

// dayLabel: «бүгін» / «ертең» / «17.11, сейсенбі».
func dayLabel(lang string, d, today time.Time) string {
	switch dayNum(d) - dayNum(today) {
	case 0:
		return tr(lang, "бүгін", "сегодня")
	case 1:
		return tr(lang, "ертең", "завтра")
	}
	return fmt.Sprintf("%s, %s", d.Format("02.01"), weekdayName(lang, weekdayOfNum(dayNum(d))))
}

// TodayText is the bot's /today message for the classes of one date (HTML, escaped).
func TodayText(lang string, now time.Time, days []Occurrence, groupNames []string, parity string) string {
	local := now.In(Almaty)
	var b strings.Builder
	head := tr(lang, "Бүгін", "Сегодня") + ", " + weekdayName(lang, weekdayOfNum(dayNum(local)))
	if parity != "" {
		head += " · " + parityName(lang, parity)
	}
	b.WriteString("<b>" + html.EscapeString(head) + "</b>")
	if len(groupNames) > 0 {
		b.WriteString("\n" + html.EscapeString(strings.Join(groupNames, ", ")))
	}
	if len(days) == 0 {
		b.WriteString("\n\n" + tr(lang, "Бүгін сабақ жоқ.", "Сегодня пар нет."))
		return b.String()
	}
	b.WriteString("\n")
	shown := 0
	for _, o := range days {
		if shown == 10 {
			b.WriteString("\n" + fmt.Sprintf(tr(lang, "+%d тағы", "ещё %d"), len(days)-shown))
			break
		}
		line := o.Starts + " " + o.Title()
		if k := kindName(lang, o.Kind); k != "" {
			line += " (" + k + ")"
		}
		if o.Room != "" {
			line += " — " + tr(lang, "ауд. ", "ауд. ") + o.Room
		}
		line = html.EscapeString(line)
		if o.Cancelled {
			line = "<s>" + line + "</s> " + tr(lang, "— болмайды", "— отменена")
		} else if o.Changed {
			line += " " + tr(lang, "(өзгерді)", "(изменено)")
		}
		b.WriteString("\n" + line)
		shown++
	}
	return b.String()
}

// EntryLine is entryLine for other packages (the official timetable's change alerts).
func EntryLine(lang string, e Entry) string { return entryLine(lang, e) }
