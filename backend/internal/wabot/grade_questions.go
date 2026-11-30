package wabot

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
)

var gradeIntent = regexp.MustCompile(`(?i)бағ[ағ]|бага|оцен|балл|қанша.*алдым|неше.*алдым|сколько.*получ|мои.*результат|my.*marks?`)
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
	if ParseCommand(q) == CmdGrades || gradeIntent.MatchString(q) {
		return true
	}
	return len(requestedGradeKinds(q)) > 0 && (strings.Contains(q, "қанша") || strings.Contains(q, "сколько") || strings.Contains(q, "неше"))
}
func gradeFollowup(q string, previous *Session) bool {
	if previous == nil || previous.Flow != "grades" {
		return false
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
	if Grades == nil {
		return text(tr(lang, "Бағалар қазір қолжетімсіз.", "Оценки сейчас недоступны.", "Grades are unavailable right now.")), nil
	}
	data, err := Grades(ctx, u.ID)
	if err != nil {
		return text(tr(lang, "Бағаларды ашу мүмкін болмады. Кейінірек қайталаңыз.", "Не удалось открыть оценки. Повторите позже.", "Could not load grades. Try again later.")), previous
	}
	if !data.Linked {
		return text(tr(lang, "Алдымен SIVA сайтында Platonus-ты байланыстырыңыз. Құпиясөзді WhatsApp-қа жібермеңіз.", "Сначала подключите Platonus на сайте SIVA. Не отправляйте пароль в WhatsApp.", "First connect Platonus on the SIVA site. Never send passwords over WhatsApp.")), nil
	}
	if !data.Synced || len(data.Subjects) == 0 {
		return text(tr(lang, "Журнал әлі жүктелмеген. SIVA → Бағалар бөлімінде жаңартыңыз.", "Журнал ещё не загружен. Обновите SIVA → Оценки.", "The journal is not loaded. Refresh SIVA → Grades.")), nil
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
		var b strings.Builder
		b.WriteString(tr(lang, "Қай пән бойынша? Нөмірін немесе атауын жазыңыз:", "По какому предмету? Напишите номер или название:", "Which subject? Send its number or name:"))
		for i, s := range choices {
			if i == 12 {
				break
			}
			next.GradeChoices = append(next.GradeChoices, s.Name)
			fmt.Fprintf(&b, "\n%d. %s", i+1, clipRunes(s.Name, 70))
		}
		return text(clipRunes(b.String(), MaxReply)), next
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
	fmt.Fprintf(&b, "*%s*", clipRunes(subject.Name, 100))
	count := 0
	legend := false
	for _, lesson := range subject.Groups {
		if len(kinds) > 0 && !kinds[lesson.Kind] {
			continue
		}
		count++
		label := gradeKindLabel(lesson.Kind, lang)
		if len(lesson.Weeks) == 0 {
			fmt.Fprintf(&b, "\n%s: %s", label, tr(lang, "журналда апта дерегі жоқ", "нет данных по неделям", "no weekly data"))
			continue
		}
		if week != "" {
			value, present := lesson.Weeks[week]
			if !present {
				fmt.Fprintf(&b, "\n%s · %s: %s", label, week, tr(lang, "бұл апта дерегі жоқ", "нет данных за эту неделю", "no data for this week"))
			} else {
				fmt.Fprintf(&b, "\n%s · %s: %s", label, week, gradeCell(value, lang))
			}
			continue
		}
		weeks := make([]int, 0, len(lesson.Weeks))
		for w := range lesson.Weeks {
			if n, err := strconv.Atoi(w); err == nil {
				weeks = append(weeks, n)
			}
		}
		sort.Ints(weeks)
		var parts []string
		for _, w := range weeks {
			value := strings.TrimSpace(lesson.Weeks[strconv.Itoa(w)])
			if value == "" {
				value = "—"
				legend = true
			}
			if isGradeNotProvided(value) {
				value = "н.п."
				legend = true
			}
			parts = append(parts, fmt.Sprintf("%d: %s", w, value))
		}
		fmt.Fprintf(&b, "\n%s: %s", label, strings.Join(parts, " · "))
		if lesson.TK1 != "" {
			fmt.Fprintf(&b, "\n  ТК1: %s", lesson.TK1)
		}
		if lesson.TK2 != "" {
			fmt.Fprintf(&b, " · ТК2: %s", lesson.TK2)
		}
	}
	if count == 0 && len(kinds) > 0 {
		b.WriteString("\n" + tr(lang, "Бұл сабақ түрінің жолы журналда табылмады. Баға қойылмаған деп болжай алмаймын.", "Строка такого вида занятий в журнале не найдена. Это не означает, что оценка не выставлена.", "That lesson type is not present in the journal. That does not mean its grade is unassigned."))
	}
	if len(kinds) == 0 {
		if subject.R1 != "" {
			fmt.Fprintf(&b, "\nР1: %s", subject.R1)
		}
		if subject.R2 != "" {
			fmt.Fprintf(&b, " · Р2: %s", subject.R2)
		}
		if subject.Final != "" {
			fmt.Fprintf(&b, "\n%s: %s %s", tr(lang, "Қорытынды", "Итог", "Final"), subject.Final, subject.Letter)
		}
	}
	if legend {
		b.WriteString("\n" + tr(lang, "—: әлі баға қойылмаған. н.п.: осы аптада бағалау қарастырылмаған. 0: нақты қойылған нөл.", "—: оценка не выставлена. н.п.: оценивание на этой неделе не предусмотрено. 0: выставленный ноль.", "—: grade not assigned. н.п.: no assessment scheduled for that week. 0: an assigned zero."))
	}
	if !data.FetchedAt.IsZero() {
		b.WriteString("\n" + tr(lang, "Жаңартылғаны: ", "Обновлено: ", "Updated: ") + data.FetchedAt.In(almaty).Format("02.01 15:04"))
	}
	if data.Stale {
		b.WriteString("\n" + tr(lang, "Жаңарту қазір орындалмады: соңғы сақталған көшірме көрсетілді. SIVA сайтында Platonus байланысын тексеріңіз.", "Обновить сейчас не удалось: показана последняя сохранённая копия. Проверьте подключение Platonus в SIVA.", "Refresh failed: this is the last saved copy. Check your Platonus connection in SIVA."))
	}
	return text(clipRunes(b.String(), MaxReply))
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
func isGradeNotProvided(value string) bool {
	return strings.EqualFold(strings.ReplaceAll(strings.TrimSpace(value), " ", ""), "н.п.")
}
func gradeCell(value, lang string) string {
	if strings.TrimSpace(value) == "" {
		return tr(lang, "әлі баға қойылмаған", "оценка ещё не выставлена", "grade not assigned yet")
	}
	if isGradeNotProvided(value) {
		return tr(lang, "осы аптада бағалау қарастырылмаған (н.п.)", "на этой неделе оценивание не предусмотрено (н.п.)", "no assessment scheduled for this week (н.п.)")
	}
	return value
}
