package wabot

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
)

var gradeIntent = regexp.MustCompile(`(?i)бағ[ағ]|бага|оцен|балл|қанша.*алдым|неше.*алдым|сколько.*получ|мои.*результат|my.*marks?`)
var gradeConcept = regexp.MustCompile(`(?i)ба[ғг]а|ба[л]?л|оцен|grade|рейтинг|допуск|жібер|ж[іи]бер|рұқсат|руксат|gpa|жпа|тк|рк|р1|р2`)
var gradeExplanation = regexp.MustCompile(`(?i)қалай.*есеп|калай.*есеп|как.*(?:счита|рассчит|вычисл)|how.*calculat|формула|formula|деген\s+не|что\s+такое|what\s+is`)
var gradeRecordLookup = regexp.MustCompile(`(?i)көрсет|корсет|тексер|тексер|қарап\s+бер|қарашы|покаж|проверь|посмотр|show|check|алдым|получил|қойылған|жаңа.*ба[ғг]а|нов.*оцен`)

// Asking how a grading rule works does not request access to a personal journal.
func generalGradeExplanation(q string) bool {
	return gradeConcept.MatchString(q) && gradeExplanation.MatchString(q) && !gradeRecordLookup.MatchString(q) && !MentionsPassword(q) && !AsksContact(q) && !OthersData(q)
}

var gradeWeek = regexp.MustCompile(`(?i)(\d{1,2})\s*[- ]?\s*(?:апта|недел|week)|(?:апта|недел\S*|week)\s*(\d{1,2})`)
var gradeKinds = map[string][]string{
	"lecture":  {"лекци", "дәріс", "дарис", "lecture"},
	"practice": {"практик", "семинар", "семинaр", "practice"},
	"lab":      {"зертхан", "лаборатор", "lab"},
	"srsp":     {"осөж", "осож", "срсп", "srsp", "srs"},
}

func GradeLessonKind(code string) string {
	parts := strings.FieldsFunc(strings.ToLower(code), func(r rune) bool { return r == '-' || unicode.IsSpace(r) })
	if len(parts) == 0 {
		return "other"
	}
	switch parts[len(parts)-1] {
	case "l", "lec", "lect":
		return "lecture"
	case "p", "pr", "prac", "s", "sem":
		return "practice"
	case "lab", "lb":
		return "lab"
	case "srsp", "срсп", "srs":
		return "srsp"
	}
	return "other"
}
func requestedGradeKinds(q string) map[string]bool {
	q = strings.ToLower(Normalize(q))
	out := map[string]bool{}
	for kind, words := range gradeKinds {
		for _, word := range words {
			if strings.Contains(q, word) {
				out[kind] = true
			}
		}
	}
	return out
}
func isGradeQuestion(q string) bool {
	if generalGradeExplanation(q) {
		return false
	}
	if ParseCommand(q) == CmdGrades || gradeIntent.MatchString(q) {
		return true
	}
	return len(requestedGradeKinds(q)) > 0 && (strings.Contains(q, "қанша") || strings.Contains(q, "сколько") || strings.Contains(q, "неше"))
}
func gradeFollowup(q string, previous *Session) bool {
	if previous == nil || previous.Flow != "grades" {
		return false
	}
	if isGradeDayFollowup(q) || (previous.Step == "daily" && isGradeNext(q)) {
		return true
	}
	if len(requestedGradeKinds(q)) > 0 || gradeWeek.MatchString(q) {
		return true
	}
	if len(previous.GradeChoices) > 0 {
		if Choice(q, len(previous.GradeChoices)) > 0 {
			return true
		}
		var subjects []GradeLine
		for _, name := range previous.GradeChoices {
			subjects = append(subjects, GradeLine{Name: name})
		}
		return len(matchingGradeSubjects(q, subjects)) > 0
	}
	return false
}

func gradeSubjectTokens(s string) []string {
	s = commandLetters.Replace(strings.ToLower(Normalize(s)))
	s = strings.NewReplacer("физическая культура", "physicaleducation", "дене шыныктыру", "physicaleducation").Replace(s)
	words := strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	var out []string
	for _, w := range words {
		switch {
		case strings.HasPrefix(w, "математ") || w == "матан" || w == "math":
			w = "math"
		case strings.HasPrefix(w, "дискрет"):
			w = "discrete"
		case strings.HasPrefix(w, "жогар") || strings.HasPrefix(w, "высш"):
			w = "higher"
		case strings.HasPrefix(w, "физик"):
			w = "physics"
		case strings.HasPrefix(w, "хими"):
			w = "chemistry"
		case strings.HasPrefix(w, "тарих") || strings.HasPrefix(w, "истори"):
			w = "history"
		case strings.HasPrefix(w, "англ") || strings.HasPrefix(w, "агылш"):
			w = "english"
		case strings.HasPrefix(w, "пайтон") || strings.HasPrefix(w, "питон") || strings.HasPrefix(w, "python"):
			w = "python"
		}
		if len([]rune(w)) >= 3 {
			out = append(out, w)
		}
	}
	return out
}
func matchingGradeSubjects(q string, subjects []GradeLine) []GradeLine {
	tokens := gradeSubjectTokens(q)
	best := 0
	var matches []GradeLine
	for _, subject := range subjects {
		score := 0
		for _, word := range gradeSubjectTokens(subject.Name) {
			for _, candidate := range tokens {
				if word == candidate || (len([]rune(word)) >= 5 && strings.HasPrefix(candidate, word)) || (len([]rune(word)) >= 6 && commandDistance(candidate, word) <= 1) {
					score++
					break
				}
			}
		}
		if score > best {
			best = score
			matches = []GradeLine{subject}
		} else if score > 0 && score == best {
			matches = append(matches, subject)
		}
	}
	return matches
}

// gradeReply reads only this linked student's journal. It never passes marks to a language model or TTS.
func gradeReply(ctx context.Context, u *auth.User, lang, q string, previous *Session) ([]Reply, *Session) {
	if addressed, ok := Trigger(q); ok {
		q = addressed
	}
	if Grades == nil {
		return text(tr(lang, "Бағалар қазір қолжетімсіз.", "Оценки сейчас недоступны.", "Grades are unavailable right now.")), nil
	}
	data, err := Grades(ctx, u.ID)
	if errors.Is(err, ErrPlatonusOff) {
		return platonusOffText(lang), nil
	}
	if err != nil {
		return text(tr(lang, "Бағаларды ашу мүмкін болмады. Кейінірек қайталаңыз.", "Не удалось открыть оценки. Повторите позже.", "Could not load grades. Try again later.")), previous
	}
	if !data.Linked {
		return text(tr(lang, "Алдымен SIVA сайтында Platonus-ты байланыстырыңыз. Құпиясөзді WhatsApp-қа жібермеңіз.", "Сначала подключите Platonus на сайте SIVA. Не отправляйте пароль в WhatsApp.", "First connect Platonus on the SIVA site. Never send passwords over WhatsApp.")), nil
	}
	if !data.Synced || len(data.Subjects) == 0 {
		return text(tr(lang, "Журнал әлі жүктелмеген. SIVA → Бағалар бөлімінде жаңартыңыз.", "Журнал ещё не загружен. Обновите SIVA → Оценки.", "The journal is not loaded. Refresh SIVA → Grades.")), nil
	}
	if day, daily := requestedGradeDay(q); daily {
		return gradeDayReply(ctx, u, data, lang, q, day, 0)
	}
	if previous != nil && previous.Flow == "grades" && previous.Step == "daily" && isGradeNext(q) {
		day, err := time.ParseInLocation("2006-01-02", previous.GradeDay, almaty)
		if err == nil {
			return gradeDayReply(ctx, u, data, lang, q, day, previous.GradeOffset+5)
		}
	}
	kinds := requestedGradeKinds(q)
	week := requestedGradeWeek(q)
	if previous != nil && previous.Flow == "grades" && len(previous.GradeChoices) > 0 {
		if len(kinds) == 0 {
			for _, kind := range previous.GradeKinds {
				kinds[kind] = true
			}
		}
		if week == "" {
			week = previous.GradeWeek
		}
		if n := Choice(q, len(previous.GradeChoices)); n > 0 {
			q = previous.GradeChoices[n-1]
		}
	}
	matches := matchingGradeSubjects(q, data.Subjects)
	if len(matches) == 0 && previous != nil && previous.GradeSubject != "" && (len(requestedGradeKinds(q)) > 0 || gradeWeek.MatchString(q)) {
		for _, s := range data.Subjects {
			if s.Name == previous.GradeSubject {
				matches = []GradeLine{s}
				break
			}
		}
	}
	if len(matches) != 1 {
		choices := matches
		if len(choices) == 0 {
			choices = data.Subjects
		}
		next := &Session{Flow: "grades", Step: "subject"}
		for kind := range kinds {
			next.GradeKinds = append(next.GradeKinds, kind)
		}
		next.GradeWeek = week
		for _, subject := range choices {
			next.GradeChoices = append(next.GradeChoices, subject.Name)
		}
		return gradeSubjectMenu(choices, data, lang), next
	}
	subject := matches[0]
	next := &Session{Flow: "grades", Step: "shown", GradeSubject: subject.Name}
	return renderGradeSubject(subject, data, kinds, week, lang), next
}

func requestedGradeWeek(q string) string {
	week := ""
	if found := gradeWeek.FindStringSubmatch(q); found != nil {
		week = found[1]
		if week == "" {
			week = found[2]
		}
		if n, err := strconv.Atoi(week); err == nil {
			week = strconv.Itoa(n)
		}
	}
	return week
}

func renderGradeSubject(subject GradeLine, data GradesSummary, kinds map[string]bool, week, lang string) []Reply {
	var b strings.Builder
	fmt.Fprintf(&b, "📚 *%s*", clipRunes(subject.Name, 100))
	found := false
	hiddenNP := false
	for _, lesson := range subject.Groups {
		if len(kinds) > 0 && !kinds[lesson.Kind] {
			continue
		}
		found = true
		fmt.Fprintf(&b, "\n\n%s *%s*", gradeKindEmoji(lesson.Kind), gradeKindLabel(lesson.Kind, lang))
		if len(lesson.Weeks) == 0 {
			b.WriteString("\n" + tr(lang, "Апта дерегі жоқ", "Нет данных по неделям", "No weekly data"))
			continue
		}
		if week != "" {
			v, ok := lesson.Weeks[week]
			if !ok {
				b.WriteString("\n" + tr(lang, "Бұл апта дерегі жоқ", "Нет данных за эту неделю", "No data for this week"))
			} else {
				fmt.Fprintf(&b, "\n%s — %s", gradeWeekLabel(week, lang), gradeCell(v, lang))
			}
			continue
		}
		var weeks []int
		for w := range lesson.Weeks {
			if n, e := strconv.Atoi(w); e == nil {
				weeks = append(weeks, n)
			}
		}
		sort.Ints(weeks)
		var pending []int
		marks := 0
		for _, w := range weeks {
			value := strings.TrimSpace(lesson.Weeks[strconv.Itoa(w)])
			if value == "" {
				pending = append(pending, w)
				continue
			}
			if isGradeNotProvided(value) {
				hiddenNP = true
				continue
			}
			fmt.Fprintf(&b, "\n%s — *%s*", gradeWeekLabel(strconv.Itoa(w), lang), gradeCell(value, lang))
			marks++
		}
		if marks == 0 && len(pending) == 0 {
			b.WriteString("\n" + tr(lang, "Бұл апталарда бағалау қарастырылмаған", "В эти недели оценивание не предусмотрено", "No assessment scheduled for these weeks"))
		}
		if len(pending) > 0 {
			fmt.Fprintf(&b, "\n⏳ %s: %s", tr(lang, "Баға күтіледі, апта", "Оценки ещё нет, недели", "Grade not assigned, weeks"), gradeWeekRanges(pending))
		}
	}
	if !found {
		b.WriteString("\n\n" + tr(lang, "Бұл сабақ түрінің жолы журналда табылмады. Баға қойылмаған деп болжай алмаймын.", "Строка такого вида занятий в журнале не найдена.", "That lesson type is not present in the journal."))
	}
	if len(kinds) == 0 {
		if subject.R1 != "" {
			fmt.Fprintf(&b, "\n\n📊 %s: *%s*", tr(lang, "1-рейтинг", "Рейтинг 1", "Rating 1"), subject.R1)
		}
		if subject.R2 != "" {
			fmt.Fprintf(&b, "\n📊 %s: *%s*", tr(lang, "2-рейтинг", "Рейтинг 2", "Rating 2"), subject.R2)
		}
	}
	if hiddenNP {
		b.WriteString("\n\nℹ️ " + tr(lang, "Бағалау қарастырылмаған апталар көрсетілмеді (н.п.).", "Недели без оценивания (н.п.) скрыты.", "Weeks without scheduled assessment (н.п.) are hidden."))
	}
	b.WriteString(gradeFreshness(data, lang))
	return gradeTextReplies(b.String())
}
func gradeKindEmoji(kind string) string {
	switch kind {
	case "lecture":
		return "🎓"
	case "practice":
		return "📝"
	case "lab":
		return "🔬"
	case "srsp":
		return "📖"
	}
	return "📋"
}
func gradeKindLabel(kind, lang string) string {
	switch kind {
	case "lecture":
		return tr(lang, "Дәріс", "Лекция", "Lecture")
	case "practice":
		return tr(lang, "Практика", "Практика", "Practice")
	case "lab":
		return tr(lang, "Зертхана", "Лабораторная", "Lab")
	case "srsp":
		return tr(lang, "ОСӨЖ", "СРСП", "Tutorial")
	}
	return tr(lang, "Сабақ", "Занятие", "Lesson")
}
func gradeWeekLabel(week, lang string) string {
	return tr(lang, week+"-апта", week+" неделя", "Week "+week)
}
func gradeWeekRanges(weeks []int) string {
	var out []string
	for i := 0; i < len(weeks); {
		start, end := weeks[i], weeks[i]
		i++
		for i < len(weeks) && weeks[i] == end+1 {
			end = weeks[i]
			i++
		}
		v := strconv.Itoa(start)
		if end != start {
			v += "–" + strconv.Itoa(end)
		}
		out = append(out, v)
	}
	return strings.Join(out, ", ")
}
func gradeFreshness(data GradesSummary, lang string) string {
	out := ""
	if !data.FetchedAt.IsZero() {
		out = "\n\n🔄 " + tr(lang, "Platonus-та тексерілгені: ", "Проверено в Platonus: ", "Checked in Platonus: ") + data.FetchedAt.In(almaty).Format("02.01 15:04")
	}
	if data.Stale {
		out += "\n⚠️ " + tr(lang, "Қазір жаңарту орындалмады. Соңғы сақталған көшірме көрсетілді.", "Обновить сейчас не удалось. Показана сохранённая копия.", "Refresh failed. Showing the last saved copy.")
	}
	return out
}
func gradeTextReplies(message string) []Reply {
	var out []Reply
	var current string
	for _, line := range strings.Split(message, "\n") {
		if len([]rune(current))+len([]rune(line))+1 > MaxReply && current != "" {
			out = append(out, Reply{Text: strings.TrimSpace(current)})
			current = ""
		}
		if current != "" {
			current += "\n"
		}
		current += line
	}
	if strings.TrimSpace(current) != "" {
		out = append(out, Reply{Text: strings.TrimSpace(current)})
	}
	return out
}
func gradeSubjectMenu(subjects []GradeLine, data GradesSummary, lang string) []Reply {
	var b strings.Builder
	b.WriteString(tr(lang, "📚 *Бағалар · пәнді таңдаңыз*", "📚 *Оценки · выберите предмет*", "📚 *Grades · choose a subject*"))
	if data.HasGPA {
		fmt.Fprintf(&b, "\n🎯 GPA: *%.2f*", data.GPA)
	}
	emoji := []string{"1️⃣", "2️⃣", "3️⃣", "4️⃣", "5️⃣", "6️⃣", "7️⃣", "8️⃣", "9️⃣", "🔟"}
	for i, s := range subjects {
		number := strconv.Itoa(i+1) + ")"
		if i < len(emoji) {
			number = emoji[i]
		}
		fmt.Fprintf(&b, "\n\n%s *%s*", number, clipRunes(s.Name, 100))
		if s.R1 != "" {
			fmt.Fprintf(&b, "\n   📊 %s: *%s*", tr(lang, "1-рейтинг", "Рейтинг 1", "Rating 1"), s.R1)
		}
		if s.R2 != "" {
			fmt.Fprintf(&b, " · %s: *%s*", tr(lang, "2-рейтинг", "Рейтинг 2", "Rating 2"), s.R2)
		}
	}
	b.WriteString("\n\n" + tr(lang, "Пәннің нөмірін жазыңыз.\n🗓 Жаңа бағалар: «Бүгін жаңа баға бар ма?»", "Напишите номер предмета.\n🗓 Новые оценки: «Есть новые оценки сегодня?»", "Send the subject number.\n🗓 New marks: «Any new grades today?»"))
	b.WriteString(gradeFreshness(data, lang))
	return gradeTextReplies(b.String())
}
func isGradeNotProvided(value string) bool {
	return strings.EqualFold(strings.ReplaceAll(strings.TrimSpace(value), " ", ""), "н.п.")
}
func gradeCell(value, lang string) string {
	if strings.EqualFold(strings.TrimSpace(value), "н") {
		return tr(lang, "қатыспаған (н)", "отсутствие (н)", "absent (н)")
	}
	if strings.TrimSpace(value) == "" {
		return tr(lang, "әлі баға қойылмаған", "оценка ещё не выставлена", "grade not assigned yet")
	}
	if isGradeNotProvided(value) {
		return tr(lang, "осы аптада бағалау қарастырылмаған (н.п.)", "на этой неделе оценивание не предусмотрено (н.п.)", "no assessment scheduled for this week (н.п.)")
	}
	return value
}
