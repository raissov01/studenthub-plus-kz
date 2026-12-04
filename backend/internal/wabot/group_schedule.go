package wabot

// The group_schedule tool's replies: the official class timetable of one group for today, tomorrow, a named weekday or
// the whole week, in the signs of the exam schedule (exam_db.go): 🎓 the group, 🗓 the week, 📅 a day, then per class
// 🕐 time, 📚 subject · kind, 🏫 room · 👤 teacher. The data is GroupDay, the same as the group's daily post, one day at
// a time (holidays, one-day changes and week parity are applied there). The official sheets mark no numerator /
// denominator weeks (katutt.Lesson.Parity is always "every"), so the week is one week, not «1-апта / 2-апта».
// A long week is never cut: it continues in the next message, split between days (packExamBlocks); in a group chat
// it is capped at groupWeekMaxMsgs messages.

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
)

// groupScheduleDays are the values of the tool's day argument.
var groupScheduleDays = []string{"today", "tomorrow", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday", "week"}

// groupWeekMaxMsgs: a whole week sent to a group chat takes at most this many messages.
const groupWeekMaxMsgs = 3

// groupScheduleDate is the date the day argument names, counted from today (Almaty): a weekday is its next occurrence,
// today included; anything else is today.
func groupScheduleDate(day string, today time.Time) time.Time {
	if day == "tomorrow" {
		return today.AddDate(0, 0, 1)
	}
	for i, name := range groupScheduleDays[2:9] {
		if name == day {
			wd := (i + 1) % 7 // monday = 1 … sunday = 0
			return today.AddDate(0, 0, (wd-int(today.Weekday())+7)%7)
		}
	}
	return today
}

// groupScheduleReplies builds the reply messages for one resolved group; day is the tool's argument. err = the
// timetable could not be read (the reply is then the usual error text).
func (e *v2Turn) groupScheduleReplies(ctx context.Context, g TTGroup, day string) ([]Reply, error) {
	now := Now().In(almaty)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, almaty)
	head := fmt.Sprintf("🎓 *%s · %s*", g.Code, tr(e.lang, "сабақ кестесі", "расписание занятий", "class timetable"))
	var msgs []string
	if day != "week" {
		d := groupScheduleDate(day, today)
		classes, off, err := GroupDay(ctx, g.ID, d)
		if err != nil {
			return []Reply{{Text: gtError(e.lang), Quote: e.group}}, err
		}
		label := ""
		switch {
		case d.Equal(today):
			label = tr(e.lang, "Бүгін", "Сегодня", "Today") + ", "
		case d.Equal(today.AddDate(0, 0, 1)):
			label = tr(e.lang, "Ертең", "Завтра", "Tomorrow") + ", "
		}
		blocks := []examBlock{{text: head}}
		blocks = append(blocks, ttDayBlocks(e.lang, "\n", label, d, classes, off)...)
		if !off && len(classes) > 0 {
			blocks = append(blocks, examBlock{"\n\n", tr(e.lang, "Толық кесте: ", "Полное расписание: ", "Full timetable: ") + config.SiteURL() + "/timetable"})
		}
		msgs = packExamBlocks(blocks)
	} else {
		var err error
		if msgs, err = e.groupWeek(ctx, g, head, today); err != nil {
			return []Reply{{Text: gtError(e.lang), Quote: e.group}}, err
		}
	}
	out := make([]Reply, len(msgs))
	for i, m := range msgs {
		out[i] = Reply{Text: m, Quote: e.group}
	}
	return out, nil
}

// groupWeek: Monday to Sunday of this week (of the next one on a Sunday), days without classes left out.
func (e *v2Turn) groupWeek(ctx context.Context, g TTGroup, head string, today time.Time) ([]string, error) {
	monday := examWeekStart(today)
	next := today.Weekday() == time.Sunday
	if next {
		monday = monday.AddDate(0, 0, 7)
	}
	type dayBlocks struct {
		date   time.Time
		blocks []examBlock
	}
	var days []dayBlocks
	for i := 0; i < 7; i++ {
		d := monday.AddDate(0, 0, i)
		classes, off, err := GroupDay(ctx, g.ID, d)
		if err != nil {
			return nil, err
		}
		if len(classes) == 0 && (!off || d.Weekday() == time.Sunday) {
			continue
		}
		days = append(days, dayBlocks{d, ttDayBlocks(e.lang, "\n\n", "", d, classes, off)})
	}
	name := tr(e.lang, "Осы апта", "Эта неделя", "This week")
	if next {
		name = tr(e.lang, "Келесі апта", "Следующая неделя", "Next week")
	}
	from, to := monday, monday.AddDate(0, 0, 6)
	if len(days) > 0 {
		from, to = days[0].date, days[len(days)-1].date
	}
	head += "\n" + fmt.Sprintf("🗓 *%s* (%s – %s)", name, from.Format("02.01"), to.Format("02.01"))
	if len(days) == 0 {
		return []string{head + "\n" + tr(e.lang, "Бұл аптада сабақ жоқ.", "На этой неделе пар нет.", "No classes this week.")}, nil
	}
	pack := func(ds []dayBlocks, hint string) []string {
		blocks := []examBlock{{text: head}}
		for _, d := range ds {
			blocks = append(blocks, d.blocks...)
		}
		if hint != "" {
			blocks = append(blocks, examBlock{"\n\n", hint})
		}
		return packExamBlocks(blocks)
	}
	msgs := pack(days, "")
	if !e.group || len(msgs) <= groupWeekMaxMsgs {
		return msgs, nil
	}
	// a group chat: the days from today on, as many whole days as fit, and how to ask for another day
	for len(days) > 1 && days[0].date.Before(today) {
		days = days[1:]
	}
	hint := func(d time.Time) string {
		wd := strings.ToLower(weekdays[li(e.lang)][d.Weekday()])
		return tr(e.lang, "Басқа күнді жеке сұраңыз, мысалы: «Сива, "+g.Code+" "+wd+" кестесі»",
			"Другой день спросите отдельно, например: «Сива, расписание "+g.Code+", "+wd+"»",
			"Ask for another day separately, e.g. «Siva, "+g.Code+" timetable for "+wd+"»")
	}
	for n := len(days); n >= 1; n-- {
		// the hint names the first day left out, or the first one of the week when all fit
		other := monday
		if n < len(days) {
			other = days[n].date
		}
		if msgs = pack(days[:n], hint(other)); len(msgs) <= groupWeekMaxMsgs {
			return msgs, nil
		}
	}
	return msgs, nil
}

// ttDayBlocks: the day's heading with its classes. A day is one block, so a message break falls between days; a day
// longer than one message (never seen in the official data) is split between its classes instead. sep goes before
// the first block (after the head or the previous day).
func ttDayBlocks(lang, sep, label string, d time.Time, classes []Class, off bool) []examBlock {
	dh := fmt.Sprintf("📅 *%s%s, %s*", label, d.Format("02.01"), weekdays[li(lang)][d.Weekday()])
	switch {
	case off:
		return []examBlock{{sep, dh + "\n" + tr(lang, "Демалыс күні.", "Выходной.", "A day off.")}}
	case len(classes) == 0:
		return []examBlock{{sep, dh + "\n" + tr(lang, "Сабақ жоқ.", "Пар нет.", "No classes.")}}
	}
	lines := make([]string, len(classes))
	for i, c := range classes {
		lines[i] = ttLesson(lang, c)
	}
	whole := dh + "\n\n" + strings.Join(lines, "\n\n")
	if utf8.RuneCountInString(whole) <= MaxReply {
		return []examBlock{{sep, whole}}
	}
	out := []examBlock{{sep, dh + "\n\n" + lines[0]}}
	for _, l := range lines[1:] {
		out = append(out, examBlock{"\n\n", l})
	}
	return out
}

// ttLesson: one class, empty parts left out:
//
//	🕐 16:00–16:50
//	📚 Имитациялық моделдеу · дәріс
//	🏫 ауд. 1421 · 👤 Айдынов З.П.
func ttLesson(lang string, c Class) string {
	var lines []string
	if c.Starts != "" {
		t := c.Starts
		if c.Ends != "" {
			t += "–" + c.Ends
		}
		lines = append(lines, "🕐 "+t)
	}
	subj := c.Subject
	if k := ttKind(lang, c.Kind); k != "" {
		subj += " · " + k
	}
	switch {
	case c.Cancelled:
		subj = "~" + subj + "~ " + tr(lang, "(болмайды)", "(отменена)", "(cancelled)")
	case c.Changed:
		subj += " " + tr(lang, "(өзгерді)", "(изменена)", "(changed)")
	}
	lines = append(lines, "📚 "+subj)
	var place []string
	if c.Room != "" {
		room := c.Room
		if r, _ := utf8.DecodeRuneInString(room); unicode.IsDigit(r) {
			room = tr(lang, "ауд. ", "ауд. ", "room ") + room // a bare number; «онлайн», «IT центр» stay as they are
		}
		place = append(place, "🏫 "+room)
	}
	if c.Teacher != "" {
		place = append(place, "👤 "+c.Teacher)
	}
	if len(place) > 0 {
		lines = append(lines, strings.Join(place, " · "))
	}
	return strings.Join(lines, "\n")
}

func ttKind(lang, k string) string {
	switch k {
	case "lecture":
		return tr(lang, "дәріс", "лекция", "lecture")
	case "practice":
		return tr(lang, "практика", "практика", "practice")
	case "lab":
		return tr(lang, "зертханалық", "лабораторная", "lab")
	}
	return ""
}
