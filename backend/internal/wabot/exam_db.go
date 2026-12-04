package wabot

// The exam schedule from the database (katu_exam_entries, imported by internal/katutt from the university page and
// from files sent by institutes). When the group has entries the answer is built here, without a model call: the
// group's current session (academic year + term; pickExamPeriod), upcoming exams first, then the ones already past; when every exam
// is past, the reply says the session is over. A group without entries falls back to the web search (examLookup).

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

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
	msgs, hist := formatGroupExamsHistory(lang, code, es, examToday())
	replies := make([]Reply, len(msgs))
	for i, m := range msgs {
		replies[i] = Reply{Text: m, historyText: hist[i]} // the compact text with every time is what the next turns see
	}
	return replies, strings.Join(msgs, "\n\n"), true
}

func examSessionName(lang string, year, term int) string {
	period := fmt.Sprintf("%d–%d", year, year+1)
	if term == 2 {
		return tr(lang, "жазғы сессия ", "летняя сессия ", "summer session ") + period
	}
	return tr(lang, "қысқы сессия ", "зимняя сессия ", "winter session ") + period
}

// katuBells are the university's lesson times: lesson n is katuBells[n-1]. Taken from the official class timetables
// (group_timetable_entries of the katu_tt groups in production, 2026-12-04: 797 groups, 11 356 classes): every class
// starts on the hour from 08:00 to 20:00 and ends at :50 of the same or a later hour, ten-minute breaks only, no longer
// break and no second grid (782 groups entirely on it; the other 15 only have one cell «09:00 - 17:00», which starts on
// it too). The exam sheets number lessons 1…13, 13 being the last hour (20:00–20:50).
var katuBells = [13][2]string{
	{"08:00", "08:50"}, {"09:00", "09:50"}, {"10:00", "10:50"}, {"11:00", "11:50"}, {"12:00", "12:50"},
	{"13:00", "13:50"}, {"14:00", "14:50"}, {"15:00", "15:50"}, {"16:00", "16:50"}, {"17:00", "17:50"},
	{"18:00", "18:50"}, {"19:00", "19:50"}, {"20:00", "20:50"},
}

// examSlotTime: the clock span of a slot («7,8» -> «14:00–15:50», from the first lesson's start to the last one's end);
// ok = false unless the slot is consecutive lesson numbers within katuBells.
func examSlotTime(slot string) (string, bool) {
	slot = strings.TrimSpace(slot)
	if slot == "" {
		return "", false
	}
	first, prev := 0, 0
	for _, p := range strings.Split(slot, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil || n < 1 || n > len(katuBells) || prev != 0 && n != prev+1 {
			return "", false
		}
		if first == 0 {
			first = n
		}
		prev = n
	}
	return katuBells[first-1][0] + "–" + katuBells[prev-1][1], true
}

// examSlotText: the slot's clock time (the same in every language), else the lesson numbers as written.
func examSlotText(lang, slot string) string {
	if slot == "" {
		return ""
	}
	if t, ok := examSlotTime(slot); ok {
		return t
	}
	return tr(lang, slot+"-сабақ", slot+"-занятие", "lessons "+slot)
}

// examLine: the date line, the subject and the details, each with its own sign:
//
//	📅 *14.12, дүйсенбі*
//	📚 Философия
//	🕐 08:00–09:50 · 🏫 ауд. 2501
//	👤 Ракимжанова С.К. · 📝 Тест
func examLine(lang string, e examEntry) string {
	head := fmt.Sprintf("📅 *%s, %s*\n📚 %s", e.Date.Format("02.01"), weekdays[li(lang)][e.Date.Weekday()], e.Subject)
	if e.ShowRaw && e.Raw != "" {
		return head + "\n" + e.Raw // at most 600 characters (katu_exam_entries.raw): never cut
	}
	join := func(parts ...string) string {
		var out []string
		for _, p := range parts {
			if p != "" {
				out = append(out, p)
			}
		}
		return strings.Join(out, " · ")
	}
	slot, room, teacher, format := "", "", "", ""
	if s := examSlotText(lang, e.Slot); s != "" {
		slot = "🕐 " + s
	}
	if e.Room != "" {
		room = "🏫 " + tr(lang, "ауд. ", "ауд. ", "room ") + e.Room
	}
	if e.Teacher != "" {
		teacher = "👤 " + e.Teacher
	}
	if e.Format != "" {
		format = "📝 " + e.Format
	}
	for _, l := range []string{join(slot, room), join(teacher, format)} {
		if l != "" {
			head += "\n" + l
		}
	}
	return head
}

// examWeekStart is the Monday of the date's week.
func examWeekStart(d time.Time) time.Time {
	return d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7))
}

// examWeekHead: «🗓 *1-апта* (14.12 – 18.12)», the n-th week of the session with its first and last exam day.
func examWeekHead(lang string, n int, from, to time.Time) string {
	name := fmt.Sprintf(tr(lang, "%d-апта", "%d-я неделя", "Week %d"), n)
	span := from.Format("02.01")
	if !to.Equal(from) {
		span += " – " + to.Format("02.01")
	}
	return fmt.Sprintf("🗓 *%s* (%s)", name, span)
}

// formatGroupExams builds the WhatsApp replies: one schedule per group code (a base code with subgroups «а», «б» gets
// one per subgroup), upcoming exams first (by date), then the past ones (a split exam, two lessons of one subject on
// one day, once); a session whose last exam is before today is said to be over. Nothing is ever cut: a schedule longer
// than one message (examMaxReply) continues in the next one, split between entries.
func formatGroupExams(lang, code string, es []examEntry, today time.Time) []string {
	msgs, _ := formatGroupExamsHistory(lang, code, es, today)
	return msgs
}

// formatGroupExamsHistory is formatGroupExams with each message's history text: the same exams in one compact line each
// («17.12 Философия — 08:00–09:50, ауд. 2501»; the past ones as listed), without teachers, formats or signs, so that a
// follow-up («философия нешеде?», «во сколько экзамен?») can be answered from the conversation.
func formatGroupExamsHistory(lang, code string, es []examEntry, today time.Time) ([]string, []string) {
	by := map[string][]examEntry{}
	var codes []string
	for _, e := range es {
		if by[e.Code] == nil {
			codes = append(codes, e.Code)
		}
		by[e.Code] = append(by[e.Code], e)
	}
	sort.Strings(codes)
	var out, hist []string
	for _, c := range codes {
		m, h := packBlocksHistory(examBlocks(lang, c, by[c], today), examMaxReply)
		out, hist = append(out, m...), append(hist, h...)
	}
	return out, hist
}

// examBlock is a piece of a schedule that is never split; sep goes before it when it follows another block in the
// same message, cont before it when it starts a message (a continued heading, «📅 … (жалғасы)»). hist is its line in
// the message's history text ("" = none: a week heading).
type examBlock struct{ sep, text, cont, hist string }

// examHistLine: an upcoming exam in the history text, «17.12 Философия — 08:00–09:50, ауд. 2501».
func examHistLine(lang string, e examEntry) string {
	line := e.Date.Format("02.01") + " " + e.Subject
	if e.ShowRaw && e.Raw != "" {
		return line + " — " + clipRunes(e.Raw, 200)
	}
	var d []string
	if s := examSlotText(lang, e.Slot); s != "" {
		d = append(d, s)
	}
	if e.Room != "" {
		d = append(d, tr(lang, "ауд. ", "ауд. ", "room ")+e.Room)
	}
	if len(d) > 0 {
		line += " — " + strings.Join(d, ", ")
	}
	return line
}

func examBlocks(lang, code string, es []examEntry, today time.Time) []examBlock {
	var upcoming, past []examEntry
	for _, e := range es {
		if e.Date.Before(today) {
			past = append(past, e)
		} else {
			upcoming = append(upcoming, e)
		}
	}
	head := fmt.Sprintf("🎓 *%s · %s*\n(%s)", code, tr(lang, "емтихан кестесі", "расписание экзаменов", "exam schedule"), examSessionName(lang, es[0].Year, es[0].Term))
	if len(upcoming) == 0 {
		last := past[len(past)-1].Date
		head += "\n" + fmt.Sprintf(tr(lang, "Сессия аяқталды: соңғы емтихан %s болды.", "Сессия завершилась: последний экзамен был %s.", "The session is over: the last exam was on %s."), last.Format("02.01.2006"))
	}
	hist := fmt.Sprintf("%s · %s (%s)", code, tr(lang, "емтихан кестесі", "расписание экзаменов", "exam schedule"), examSessionName(lang, es[0].Year, es[0].Term))
	if len(upcoming) == 0 {
		hist += "\n" + head[strings.LastIndex(head, "\n")+1:]
	}
	blocks := []examBlock{{text: head, hist: hist}}
	// the weeks of the session are counted from its first exam, whether that one is already past or not
	first := es[0].Date
	last := map[time.Time]time.Time{}
	for _, e := range es {
		if e.Date.Before(first) {
			first = e.Date
		}
		if w := examWeekStart(e.Date); e.Date.After(last[w]) {
			last[w] = e.Date
		}
	}
	firstIn := map[time.Time]time.Time{}
	for _, e := range es {
		if w := examWeekStart(e.Date); firstIn[w].IsZero() || e.Date.Before(firstIn[w]) {
			firstIn[w] = e.Date
		}
	}
	week := time.Time{}
	for _, e := range upcoming {
		text := examLine(lang, e)
		hist := examHistLine(lang, e)
		if w := examWeekStart(e.Date); !w.Equal(week) {
			week = w
			n := int(w.Sub(examWeekStart(first)).Hours()/(24*7)+0.5) + 1
			text = examWeekHead(lang, n, firstIn[w], last[w]) + "\n\n" + text // the week's name never parts from its first exam
		}
		blocks = append(blocks, examBlock{sep: "\n\n", text: text, hist: hist})
	}
	seen := map[string]bool{}
	for _, e := range past {
		line := fmt.Sprintf("%s — %s", e.Date.Format("02.01"), e.Subject)
		if seen[line] {
			continue
		}
		seen[line] = true
		switch {
		case len(seen) > 1:
			blocks = append(blocks, examBlock{sep: "\n", text: line, hist: line})
		case len(upcoming) > 0:
			t := "✅ " + tr(lang, "Өтіп кеткен:", "Уже прошли:", "Already past:") + "\n" + line
			blocks = append(blocks, examBlock{sep: "\n\n", text: t, hist: t})
		default:
			blocks = append(blocks, examBlock{sep: "\n\n", text: line, hist: line})
		}
	}
	return blocks
}

// examMaxReply caps one exam schedule message: a group's whole session (both weeks) goes out as one message; only a
// far longer schedule continues in a second one.
const examMaxReply = 4000

// packBlocks fills messages of at most limit characters with whole blocks, in order.
func packBlocks(blocks []examBlock, limit int) []string {
	out, _ := packBlocksHistory(blocks, limit)
	return out
}

// packBlocksHistory is packBlocks with each message's history text: its blocks' hist lines, one per line.
func packBlocksHistory(blocks []examBlock, limit int) ([]string, []string) {
	var out, hist []string
	cur := ""
	var h []string
	flush := func() {
		out, hist = append(out, cur), append(hist, strings.Join(h, "\n"))
		cur, h = "", nil
	}
	for _, b := range blocks {
		if cur != "" && utf8.RuneCountInString(cur)+utf8.RuneCountInString(b.sep+b.text) > limit {
			flush()
		}
		if b.hist != "" {
			h = append(h, b.hist)
		}
		if cur == "" {
			cur = b.cont + b.text // one entry is far shorter than a message (a whole cell is at most 600 characters)
			continue
		}
		cur += b.sep + b.text
	}
	if cur != "" {
		flush()
	}
	return out, hist
}
