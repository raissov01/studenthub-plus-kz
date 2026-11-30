package materiallang

import (
	"strings"
	"unicode"
)

var requestedLanguages = map[string]string{
	"на русском": "ru", "на русский": "ru", "на рус": "ru", "по русски": "ru", "in russian": "ru", "орысша": "ru", "орыс тілінде": "ru",
	"на казахском": "kk", "на казахский": "kk", "на каз": "kk", "по казахски": "kk", "in kazakh": "kk", "қазақша": "kk", "казакша": "kk", "қазақ тілінде": "kk",
	"на английском": "en", "на английский": "en", "на англ": "en", "по английски": "en", "in english": "en", "ағылшынша": "en", "агылшынша": "en",
}

// Explicit returns the last affirmative output-language choice in the student's
// request. Kazakh places its negation after the language, Russian and English before it.
func Explicit(text string) string {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) })
	selected := ""
	for i := 0; i < len(words); i++ {
		start := i
		lang := requestedLanguages[words[i]]
		if i+1 < len(words) {
			if pair := requestedLanguages[words[i]+" "+words[i+1]]; pair != "" {
				lang = pair
				i++
			}
		}
		if lang == "" {
			continue
		}
		if start > 0 && (words[start-1] == "не" || words[start-1] == "not") {
			continue
		}
		if start > 1 && words[start-2] == "не" && (words[start-1] == "надо" || words[start-1] == "нужно" || words[start-1] == "хочу") {
			continue
		}
		if i+1 < len(words) && words[i+1] == "емес" {
			continue
		}
		selected = lang
	}
	return selected
}
