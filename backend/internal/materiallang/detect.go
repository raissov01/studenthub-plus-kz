package materiallang

import (
	"strings"
	"unicode"
)

// Detect uses prose across the material so a heading, name or formula does
// not decide the language of a document. Explicit choices are handled by callers.
func Detect(text, fallback string) string {
	if heading, body, ok := strings.Cut(strings.TrimSpace(text), "\n"); ok && len(body) >= 40 {
		heading = strings.ToLower(heading)
		if !strings.ContainsAny(heading, "!?;") && (strings.Contains(heading, "университеті") || strings.Contains(heading, "академиясы")) {
			text = body
		}
	}
	var cyrillic, kazakh, russian, latin int
	for word := range strings.FieldsFuncSeq(text, func(r rune) bool { return !unicode.IsLetter(r) }) {
		var cyr, lat int
		for _, r := range word {
			switch {
			case unicode.Is(unicode.Cyrillic, r):
				cyr++
			case unicode.Is(unicode.Latin, r):
				lat++
			}
		}
		word = strings.ToLower(word)
		switch {
		case cyr >= 2 && lat == 0:
			cyrillic++
			if strings.ContainsAny(word, "әғқңөұүһі") {
				kazakh++
			}
			switch word {
			case "это", "для", "который", "которые", "которых", "что", "если", "при", "между", "является", "можно", "через", "поскольку", "поэтому":
				russian++
			}
		case lat >= 3 && cyr == 0:
			switch word {
			case "sin", "cos", "tan", "cot", "log", "exp", "lim", "min", "max", "sqrt", "frac", "mathrm", "left", "right", "alpha", "beta", "gamma", "theta", "delta":
			default:
				latin++
			}
		}
	}
	if cyrillic > 0 && cyrillic >= latin {
		if kazakh > 0 && kazakh*4 >= cyrillic && kazakh >= russian {
			return "kk"
		}
		return "ru"
	}
	if latin > 0 {
		return "en"
	}
	return fallback
}
