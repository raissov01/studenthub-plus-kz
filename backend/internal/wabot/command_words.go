package wabot

import (
	"strings"
	"unicode"
)

var commandLetters = strings.NewReplacer("қ", "к", "ғ", "г", "ң", "н", "ө", "о", "ұ", "у", "ү", "у", "ә", "а", "і", "и", "ё", "е")

func commandWords(q string) []string {
	words := strings.FieldsFunc(strings.ToLower(Normalize(q)), func(r rune) bool { return !unicode.IsLetter(r) })
	if len(words) > 40 {
		return nil
	}
	for i, w := range words {
		words[i] = commandLetters.Replace(w)
	}
	return words
}
func commandDistance(a, b string) int {
	x, y := []rune(a), []rune(b)
	if len(x) > 24 || len(y) > 24 {
		return 99
	}
	prev := make([]int, len(y)+1)
	for j := range prev {
		prev[j] = j
	}
	for i, c := range x {
		next := make([]int, len(y)+1)
		next[0] = i + 1
		for j, d := range y {
			cost := 0
			if c != d {
				cost = 1
			}
			next[j+1] = min(next[j]+1, prev[j+1]+1, prev[j]+cost)
		}
		prev = next
	}
	return prev[len(y)]
}
func commandScore(words, variants []string) int {
	best := 99
	for _, w := range words {
		for _, v := range variants {
			v = commandLetters.Replace(v)
			limit := 1
			if len([]rune(v)) >= 7 {
				limit = 2
			}
			if len([]rune(v)) <= 3 {
				limit = 0
			} // short words stay exact; common Kazakh keyboard spellings already fold above
			if score := commandDistance(w, v); score <= limit && score < best {
				best = score
			}
		}
	}
	return best
}

var scheduleWords = []string{"кесте", "кестені", "расписание", "расписаниені", "timetable", "schedule"}
var addScheduleWords = []string{"қос", "қосу", "қосуды", "қосуға", "қосам", "қосамыз", "қосып", "қосшы", "қосыпбер", "қосыңдар", "жаз", "жазып", "жібер", "жіберіп", "подключи", "подключить", "добавь", "добавить", "включи", "пиши", "присылай", "напоминай", "enable", "send", "post", "add"}
var stopScheduleWords = []string{"тоқтат", "тоқтату", "өшір", "жазба", "жіберме", "останови", "выключи", "отключи", "stop", "disable"}

func scheduleHelpQuestion(q string) bool {
	words := commandWords(q)
	if commandScore(words, scheduleWords) == 99 || (commandScore(words, addScheduleWords) == 99 && commandScore(words, stopScheduleWords) == 99) {
		return false
	}
	for _, w := range words {
		if w == "калай" || w == "как" || w == "how" || w == "нускаулык" || w == "инструкция" {
			return true
		}
	}
	return false
}

// Only explicit action words can cause a state change. Fuzzy matching never changes the numeric group code.
func fuzzyScheduleCommand(q string) int {
	words := commandWords(q)
	if commandScore(words, scheduleWords) == 99 {
		return gtNone
	}
	add, stop := commandScore(words, addScheduleWords), commandScore(words, stopScheduleWords)
	if add == 99 && stop == 99 {
		return gtNone
	}
	if add == stop {
		return gtHelp
	} // ambiguous: explain the command rather than executing the wrong action
	if stop < add {
		return gtDisable
	}
	// A negated add command is not permission to enable anything.
	for _, w := range words {
		if w == "не" || w == "емес" {
			return gtHelp
		}
	}
	return gtEnable
}
