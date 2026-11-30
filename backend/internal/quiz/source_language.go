package quiz

import (
	"strings"
	"unicode"
)

func sourceLanguage(text, fallback string) string {
	if strings.ContainsAny(text, "әғқңөұүһіӘҒҚҢӨҰҮҺІ") {
		return "kk"
	}
	cyr, lat := 0, 0
	for _, r := range text {
		if unicode.Is(unicode.Cyrillic, r) {
			cyr++
		} else if r < 128 && unicode.IsLetter(r) {
			lat++
		}
	}
	if cyr >= 20 && cyr >= lat {
		return "ru"
	}
	if lat >= 20 && lat > cyr {
		return "en"
	}
	return fallback
}
