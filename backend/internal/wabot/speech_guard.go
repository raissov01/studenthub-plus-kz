package wabot

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// TTS has its own boundary: a constructive-question exception must never permit
// verbatim profanity to reach a speech provider. Original allowed text stays unchanged.
var reSpeechAbuse = regexp.MustCompile(reAbuse.String() + `|(?i)котак|котаг|котағ|қотақ|қотағ|амың|амын|амк|амқ|шешенди|шешенді|сигип|сигин|сігіп|сігін|suka|blyad|bljad|pizd|khuy|qotaq|kotak`)
var speechWords = regexp.MustCompile(`[\p{L}\p{N}]+`)
var speechLookalikes = strings.NewReplacer("ә", "а", "ғ", "г", "қ", "к", "ң", "н", "ө", "о", "ұ", "у", "ү", "у", "і", "и", "a", "а", "c", "с", "e", "е", "k", "к", "o", "о", "p", "р", "x", "х", "y", "у", "u", "у", "b", "б", "0", "о", "3", "е")

func speechAbusive(text string) bool {
	text = strings.ToLower(Normalize(text))
	joined := strings.NewReplacer("*", "", "_", "", "-", "", ".", "", "·", "").Replace(text)
	var spaced strings.Builder
	single := false
	for _, word := range speechWords.FindAllString(text, -1) {
		one := utf8.RuneCountInString(word) == 1
		if spaced.Len() > 0 && !(single && one) {
			spaced.WriteByte(' ')
		}
		spaced.WriteString(word)
		single = one
	}
	for _, candidate := range []string{text, joined, spaced.String()} {
		if reSpeechAbuse.MatchString(candidate) || reSpeechAbuse.MatchString(speechLookalikes.Replace(candidate)) {
			return true
		}
	}
	return false
}
