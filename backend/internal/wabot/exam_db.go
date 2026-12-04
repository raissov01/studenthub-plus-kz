package wabot

// The exam schedule from the database (katu_exam_entries, imported by internal/katutt from the university page and
// from files sent by institutes). When the group has entries the answer is built here, without a model call: the
// group's current session (academic year + term; pickExamPeriod), upcoming exams first, then the ones already past; when every exam
// is past, the reply says the session is over. A group without entries falls back to the web search (examLookup).

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

// examToday is the day the reply counts from (Asia/Almaty, the package clock).
func examToday() time.Time {
	n := Now().In(almaty)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

// examEntry is one exam row of a group.
type examEntry struct {
	Code, Lang                           string
	Date                                 time.Time
	Subject, Slot, Room, Teacher, Format string
	Year, Term                           int
	Raw                                  string // the cell
	ShowRaw                              bool   // the cell could not be split into its exams: shown whole
}

// examPeriodOf is the academic period of a day (katutt.ExamPeriod): the academic year's first calendar year, and term
// 2 for March…July.
func examPeriodOf(d time.Time) (year, term int) {
	year = d.Year()
	if d.Month() < time.August {
		year--
	}
	if d.Month() >= time.March && d.Month() <= time.July {
		return year, 2
	}
	return year, 1
}

// pickExamPeriod: today's period when the group has rows in it, else the latest one before today, else the earliest
// one after it. A stray row with a wrong year (a later period) never hides the session.
func pickExamPeriod(es []examEntry, today time.Time) (year, term int) {
	cy, ct := examPeriodOf(today)
	cur := cy*10 + ct
	best, bestFuture := -1, -1
	for _, e := range es {
		p := e.Year*10 + e.Term
		switch {
		case p == cur:
			return e.Year, e.Term
		case p < cur && p > best:
			best = p
		case p > cur && (bestFuture < 0 || p < bestFuture):
			bestFuture = p
		}
	}
	if best < 0 {
		best = bestFuture
	}
	return best / 10, best % 10
}

// examSuffixLang: the language a typed suffix asks for («06-057-25-02 ру»).
func examSuffixLang(s string) string {
	switch strings.ToLower(s) {
	case "ру", "рус", "р", "ru", "r", "орыс":
		return "ru"
	case "қаз", "каз", "қа", "ка", "қ", "к", "kz", "kk", "қазақ":
		return "kk"
	case "ағ", "аг", "анг", "en", "eng", "ағыл":
		return "en"
	}
	return ""
}

// loadGroupExams reads the exams of a group code («06-057-25-02», optionally with a subgroup letter or a language
// suffix) of one academic period (pickExamPeriod).
func loadGroupExams(ctx context.Context, code string) ([]examEntry, error) {
	base, suffix, _ := strings.Cut(strings.TrimSpace(code), " ")
	var all []examEntry
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select code, lang, exam_date, subject, slot, room, teacher, format, acad_year, term, raw, show_raw
			from katu_exam_entries where base_code = $1
			order by acad_year desc, term desc, exam_date, lesson_from nulls last, code limit 1000`, base)
		if err != nil {
			return err
		}
		all, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (examEntry, error) {
			var e examEntry
			return e, r.Scan(&e.Code, &e.Lang, &e.Date, &e.Subject, &e.Slot, &e.Room, &e.Teacher, &e.Format, &e.Year, &e.Term, &e.Raw, &e.ShowRaw)
		})
		return err
	})
	if err != nil || len(all) == 0 {
		return nil, err
	}
	// one period only
	py, pt := pickExamPeriod(all, examToday())
	var out []examEntry
	for _, e := range all {
		if e.Year == py && e.Term == pt {
			out = append(out, e)
		}
	}
	if suffix != "" {
		pick := func(keep func(examEntry) bool) bool {
			var k []examEntry
			for _, e := range out {
				if keep(e) {
					k = append(k, e)
				}
			}
			if len(k) > 0 {
				out = k
				return true
			}
			return false
		}
		if !pick(func(e examEntry) bool { return strings.EqualFold(e.Code, base+" "+suffix) }) {
			if l := examSuffixLang(suffix); l != "" {
				pick(func(e examEntry) bool { return e.Lang == l })
			}
		}
	}
	return out, nil
}

// examFromDB is the database answer for a resolved group code; ok = false when the group has no entries (or the
// database cannot be read), so the caller falls back to the web search.
func examFromDB(ctx context.Context, code, lang string) ([]Reply, string, bool) {
	es, err := loadGroupExams(ctx, code)
	if err != nil {
		log.Printf("wabot: exam schedule from the database: %v", err)
		return nil, "", false
	}
	if len(es) == 0 {
		return nil, "", false
	}
	msg := formatGroupExams(lang, code, es, examToday())
	return text(msg), msg, true
}

func examSessionName(lang string, year, term int) string {
	period := fmt.Sprintf("%d–%d", year, year+1)
	if term == 2 {
		return tr(lang, "жазғы сессия ", "летняя сессия ", "summer session ") + period
	}
	return tr(lang, "қысқы сессия ", "зимняя сессия ", "winter session ") + period
}

func examSlotText(lang, slot string) string {
	if slot == "" {
		return ""
	}
	return tr(lang, slot+"-сабақ", slot+"-занятие", "lessons "+slot)
}

// examLine: «*14.12, дүйсенбі* — Философия» and the details line (lesson · room · teacher · format).
func examLine(lang string, e examEntry, withCode bool) string {
	head := fmt.Sprintf("*%s, %s* — %s", e.Date.Format("02.01"), weekdays[li(lang)][e.Date.Weekday()], e.Subject)
	if withCode {
		head += " (" + e.Code + ")"
	}
	if e.ShowRaw && e.Raw != "" {
		return head + "\n" + clipRunes(e.Raw, 400)
	}
	var parts []string
	if s := examSlotText(lang, e.Slot); s != "" {
		parts = append(parts, s)
	}
	if e.Room != "" {
		parts = append(parts, tr(lang, "ауд. ", "ауд. ", "room ")+e.Room)
	}
	if e.Teacher != "" {
		parts = append(parts, e.Teacher)
	}
	if e.Format != "" {
		parts = append(parts, e.Format)
	}
	if len(parts) == 0 {
		return head
	}
	return head + "\n" + strings.Join(parts, " · ")
}

// formatGroupExams builds the WhatsApp reply: upcoming exams first (by date), then the past ones; a session whose last
// exam is before today is said to be over.
func formatGroupExams(lang, code string, es []examEntry, today time.Time) string {
	codes := map[string]bool{}
	for _, e := range es {
		codes[e.Code] = true
	}
	withCode := len(codes) > 1
	var upcoming, past []examEntry
	for _, e := range es {
		if e.Date.Before(today) {
			past = append(past, e)
		} else {
			upcoming = append(upcoming, e)
		}
	}
	var b strings.Builder
	title := strings.TrimSpace(strings.SplitN(code, " ", 2)[0])
	if len(codes) == 1 {
		title = es[0].Code
	}
	fmt.Fprintf(&b, "*%s · %s* (%s)", title, tr(lang, "емтихан кестесі", "расписание экзаменов", "exam schedule"), examSessionName(lang, es[0].Year, es[0].Term))
	if len(upcoming) == 0 {
		last := past[len(past)-1].Date
		b.WriteString("\n" + fmt.Sprintf(tr(lang, "Сессия аяқталды: соңғы емтихан %s болды.", "Сессия завершилась: последний экзамен был %s.", "The session is over: the last exam was on %s."), last.Format("02.01.2006")))
	}
	for _, e := range upcoming {
		b.WriteString("\n\n" + examLine(lang, e, withCode))
	}
	if len(past) > 0 {
		if len(upcoming) > 0 {
			b.WriteString("\n\n" + tr(lang, "Өтіп кеткен:", "Уже прошли:", "Already past:"))
		} else {
			b.WriteString("\n")
		}
		for _, e := range past {
			line := fmt.Sprintf("%s — %s", e.Date.Format("02.01"), e.Subject)
			if withCode {
				line += " (" + e.Code + ")"
			}
			b.WriteString("\n" + line)
		}
	}
	return clipRunes(b.String(), MaxReply)
}
