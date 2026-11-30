package wabot

import (
	"strconv"
	"strings"
)

// Bare digits are ambiguous for a multilingual voice (e.g. a standalone "4"). Spell Kazakh integers and add
// a short answer phrase for generated answers. Literal reading keeps just the number, without an explanation.
func voiceInteger(s, lang string) (string, bool) {
	if lang != "kk" {
		return "", false
	}
	value, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil || value < -999999999999 || value > 999999999999 {
		return "", false
	}
	if value == 0 {
		return "нөл", true
	}
	prefix := ""
	if value < 0 {
		prefix = "минус "
		value = -value
	}
	units := []string{"", "бір", "екі", "үш", "төрт", "бес", "алты", "жеті", "сегіз", "тоғыз"}
	tens := []string{"", "он", "жиырма", "отыз", "қырық", "елу", "алпыс", "жетпіс", "сексен", "тоқсан"}
	small := func(n int64) string {
		var words []string
		if n >= 100 {
			if n/100 > 1 {
				words = append(words, units[n/100])
			}
			words = append(words, "жүз")
			n %= 100
		}
		if n >= 10 {
			words = append(words, tens[n/10])
			n %= 10
		}
		if n > 0 {
			words = append(words, units[n])
		}
		return strings.Join(words, " ")
	}
	var words []string
	for _, group := range []struct {
		n    int64
		name string
	}{{1000000000, "миллиард"}, {1000000, "миллион"}, {1000, "мың"}} {
		if part := value / group.n; part > 0 {
			if group.n != 1000 || part != 1 {
				words = append(words, small(part))
			}
			words = append(words, group.name)
			value %= group.n
		}
	}
	if value > 0 {
		words = append(words, small(value))
	}
	return prefix + strings.Join(words, " "), true
}

func voiceAnswerText(text, lang string, literal bool) string {
	if number, ok := voiceInteger(text, lang); ok {
		if literal {
			return number
		}
		return "Жауабы — " + number + "."
	}
	if literal {
		return text
	}
	// Give other numeric-only answers enough language context; keep the exact digits and fraction unchanged.
	candidate := strings.TrimSpace(text)
	numeric := candidate != ""
	for _, r := range candidate {
		if !strings.ContainsRune("0123456789-+.,/", r) {
			numeric = false
			break
		}
	}
	if numeric {
		return tr(lang, "Жауабы: ", "Ответ: ", "The answer is: ") + candidate + "."
	}
	return spokenText(text)
}
