package materiallang

import (
	"regexp"
	"strings"
	"unicode"
)

// Russian and English name the language with a fixed phrase.
var requestedLanguages = map[string]string{
	"на русском": "ru", "на русский": "ru", "на рус": "ru", "по русски": "ru", "in russian": "ru",
	"на казахском": "kk", "на казахский": "kk", "на каз": "kk", "по казахски": "kk", "in kazakh": "kk",
	"на английском": "en", "на английский": "en", "на англ": "en", "по английски": "en", "in english": "en",
}

// Kazakh attaches case endings to the adverb (қазақша, қазақшаға, қазақшада), so
// the stem is matched as a prefix.
var kazakhStems = map[string]string{
	"орысша": "ru", "қазақша": "kk", "казакша": "kk", "ағылшынша": "en", "агылшынша": "en",
}

// "орыс тілінде" / "орыс тіліне" and the like.
var kazakhNouns = map[string]string{"орыс": "ru", "қазақ": "kk", "казак": "kk", "ағылшын": "en", "агылшын": "en"}

var clauseBreak = regexp.MustCompile(`[,;.!?:()«»"“”\n\r]+`)

var negations = map[string]bool{"не": true, "not": true, "dont": true, "no": true, "never": true, "без": true, "ни": true}

// Words that may stand between a negation and the language it rejects:
// "не надо переводить на русском", "без перевода на английский", "don't use in English".
var negationFillers = map[string]bool{
	"надо": true, "нужно": true, "нужен": true, "нужна": true, "хочу": true, "стоит": true, "можно": true,
	"переводи": true, "переводить": true, "переведи": true, "перевод": true, "перевода": true, "переводом": true,
	"пиши": true, "писать": true, "пишите": true, "делай": true, "делать": true, "отвечай": true, "отвечать": true,
	"ответ": true, "использовать": true, "используй": true, "язык": true, "языке": true, "и": true, "все": true, "всё": true,
	"use": true, "using": true, "translate": true, "translation": true, "write": true, "answer": true, "reply": true,
	"respond": true, "it": true, "the": true, "to": true, "need": true, "want": true, "please": true, "пж": true, "пожалуйста": true,
}

// Words after the language that reject it: "на русском не надо", "қазақша емес".
var trailingRefusals = map[string]bool{"надо": true, "нужно": true, "нужен": true, "нужна": true, "хочу": true, "стоит": true}

func words(clause string) []string {
	return strings.FieldsFunc(clause, func(r rune) bool { return !unicode.IsLetter(r) })
}

// languageAt reports the language named by words[i:] and how many words it spans.
func languageAt(w []string, i int) (string, int) {
	if i+1 < len(w) {
		if lang := requestedLanguages[w[i]+" "+w[i+1]]; lang != "" {
			return lang, 2
		}
		if lang := kazakhNouns[w[i]]; lang != "" && (strings.HasPrefix(w[i+1], "тілі") || strings.HasPrefix(w[i+1], "тили")) {
			return lang, 2
		}
	}
	for stem, lang := range kazakhStems {
		if strings.HasPrefix(w[i], stem) {
			return lang, 1
		}
	}
	return "", 0
}

func rejected(w []string, start, end int) bool {
	for j := start - 1; j >= 0; j-- {
		if negations[w[j]] {
			return true
		}
		if !negationFillers[w[j]] {
			break
		}
	}
	if end < len(w) {
		if w[end] == "емес" {
			return true
		}
		if negations[w[end]] && (end+1 == len(w) || trailingRefusals[w[end+1]]) {
			return true
		}
	}
	return false
}

// Explicit returns the last affirmative output-language choice in the student's
// request. A negation applies within its own clause: before the language
// ("не переводи на русский", "without translation into English"), or after it
// ("на русском не надо", "қазақша емес").
func Explicit(text string) string {
	selected := ""
	for _, clause := range clauseBreak.Split(strings.ToLower(strings.NewReplacer("'", "", "’", "").Replace(text)), -1) {
		w := words(clause)
		for i := 0; i < len(w); {
			lang, n := languageAt(w, i)
			if lang == "" {
				i++
				continue
			}
			if !rejected(w, i, i+n) {
				selected = lang
			}
			i += n
		}
	}
	return selected
}
