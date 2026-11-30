package wabot

import (
	"slices"
	"strings"
	"unicode"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
)

func quizCorrectionWords(q string) []string {
	q = commandLetters.Replace(strings.ToLower(Normalize(q)))
	return strings.FieldsFunc(q, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// An unspecified partition normally inherits the previous setting. A direct
// request for one quiz explicitly clears it; the planner must agree it is unsplit.
func singleQuizRequested(q string) bool {
	if strings.ContainsAny(q, "«»“”\"\n") {
		return false
	}
	text := " " + strings.Join(quizCorrectionWords(q), " ") + " "
	for _, phrase := range []string{
		"не дели", "не разбивай", "не разделяй", "без деления", "без разбивки", "без разделения", "одним квизом", "одним тестом", "в один квиз",
		"бир квиз", "1 квиз", "бир тест", "болмей", "болмейак",
		"one quiz", "single quiz", "don t split", "do not split", "without splitting",
	} {
		before, after, found := strings.Cut(text, " "+phrase+" ")
		if found && !strings.HasSuffix(before, " не") && !strings.HasSuffix(before, " not") && !strings.HasPrefix(after, "емес ") {
			return true
		}
	}
	return false
}

// A direct, exact ratio grounds a new whole-quiz count in the stored one.
// A recognized ratio returns zero when it has no supported whole-number result.
func relativeQuizTotal(q string, prev chat.WAAction) (int, bool) {
	if prev.Total <= 0 || prev.Parts > 1 || prev.Split && prev.Parts != 1 || prev.Parts == 0 && prev.PerPart > 0 {
		return 0, false
	}
	words := quizCorrectionWords(q)
	fillers := []string{"многовато", "маловато", "давай", "сделай", "тогда", "лучше", "пж", "пожалуйста", "вопросов", "вопроса", "онда", "енди", "сурак", "суракты", "болсын", "жасаш", "please", "questions"}
	for len(words) > 0 && slices.Contains(fillers, words[0]) {
		words = words[1:]
	}
	for len(words) > 0 && slices.Contains(fillers, words[len(words)-1]) {
		words = words[:len(words)-1]
	}
	var total int
	switch strings.Join(words, " ") {
	case "вдвое меньше", "в два раза меньше", "в 2 раза меньше", "жартысы", "жартысын", "еки есе аз", "2 есе аз", "half as many", "half the number":
		if prev.Total%2 == 0 {
			total = prev.Total / 2
		}
	case "вдвое больше", "в два раза больше", "в 2 раза больше", "еки есе коп", "2 есе коп", "twice as many", "double it":
		total = prev.Total * 2
	default:
		return 0, false
	}
	if total > 300 {
		return 0, true
	}
	return total, true
}
