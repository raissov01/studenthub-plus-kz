package wabot

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// TTS has its own boundary: a constructive-question exception must never permit
// verbatim profanity to reach a speech provider. Original allowed text stays unchanged.
// Substring stems that never occur inside an ordinary word. Short Kazakh roots (ам-, көт-, сиг-, бок) are NOT here:
// a bare substring made «аламын», «барамын», «адамың» refuse as profanity. They live in speech_lexicon.go with word
// boundaries.
var reSpeechAbuse = regexp.MustCompile(reAbuse.String() + `|(?i)suka|blyad|bljad|pizd|khuy|qotaq|kotak`)
var speechWords = regexp.MustCompile(`[\p{L}\p{N}]+`)
var speechLookalikes = strings.NewReplacer("ә", "а", "ғ", "г", "қ", "к", "ң", "н", "ө", "о", "ұ", "у", "ү", "у", "і", "и", "a", "а", "c", "с", "e", "е", "k", "к", "o", "о", "p", "р", "x", "х", "y", "у", "u", "у", "b", "б", "0", "о", "3", "е")

// speechAbusive: the text must not be read aloud (the whole lexicon, mild and ambiguous words included).
func speechAbusive(text string) bool { return speechProfane(text, true) }

// speechAbusiveText: the same check for a text reply. Only obscenity that is never part of a normal answer; words that
// are ambiguous (хрен, бок, даун) are left to the spoken check.
func speechAbusiveText(text string) bool { return speechProfane(text, false) }

// Profane reports an obscenity of the core lexicon (Kazakh, Russian, English; disguises folded). Other modules use
// it to hold student text for moderation (internal/social).
func Profane(text string) bool { return speechAbusiveText(text) }

func speechProfane(text string, spoken bool) bool {
	if speechLexicon(text, spoken) {
		return true
	}
	// reAbuse is the INPUT filter (plain substrings: «колебаться», «хлебал», «қорлауға болмайды» all match it). Only
	// audio, which cannot be taken back, also uses it; a text reply gets the word-boundary lexicon alone.
	if !spoken {
		return false
	}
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

// Tier A: an insult in any sentence; tier B: an animal or object used as a name-calling label, refused only when the text
// is aimed at someone (a name, a mention, «сен/ты/you») or is a short label («Айдос маймыл»). Stems are written in the
// folded alphabet of speechLookalikes (Kazakh letters folded to Russian ones, Latin look-alikes to Cyrillic), so
// «ақымақ», «аkымак», «а к ы м а к» and «a.k.y.m.a.k» are one word. Exact words are matched whole.
var (
	insultStemsA  = []string{"акымак", "акылсыз", "анкау", "дурак", "дурач", "дурень", "дурочк", "тупиц", "тупой", "тупая", "урод", "мраз", "твар", "скотин", "козел", "козл", "кретин", "олух", "падл", "ничтожест", "дебил", "идиот", "каншык", "ебан", "пидор", "пидар", "гандон", "долбо"}
	insultWholeA  = []string{"лох", "чмо", "скот", "гад", "дура", "moron", "loser", "jerk", "dumb", "dumbass", "scum", "retard", "idiot", "stupid", "asshole"}
	insultStemsB  = []string{"маймыл", "обезьян", "мартышк", "есек", "ешки", "ишак", "собак", "осел"}
	insultWholeB  = []string{"ит", "пес", "баран", "свинья", "свинья", "свиньи", "monkey", "ape", "pig", "dog", "donkey", "goat", "cow", "rat"}
	reSecondPers  = regexp.MustCompile(`(?i)(^|[^\p{L}])(сен|сені|сенің|сенiң|саған|сізді|сіз|ты|тебя|тебе|твой|твоя|you|your)($|[^\p{L}])`)
	reCapitalWord = regexp.MustCompile(`\p{Lu}\p{L}{2,}`)
)

// speechFold folds look-alikes for the insult lexicon (speechLookalikes plus the Latin m, t, h).
var speechFold = strings.NewReplacer("ё", "е", "ә", "а", "ғ", "г", "қ", "к", "ң", "н", "ө", "о", "ұ", "у", "ү", "у", "і", "и", "a", "а", "c", "с", "e", "е", "k", "к", "o", "о", "p", "р", "x", "х", "y", "у", "u", "у", "b", "б", "0", "о", "3", "е", "m", "м", "t", "т", "h", "н")

// speechVariants: the lowered text, the text with separators removed and the text with spaced single letters joined.
func speechVariants(text string) []string {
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
	return []string{text, joined, spaced.String()}
}

func speechTokens(text string) []string {
	var out []string
	for _, c := range speechVariants(text) {
		out = append(out, speechWords.FindAllString(speechFold.Replace(c), -1)...)
		out = append(out, speechWords.FindAllString(c, -1)...)
	}
	return out
}

func tokenHits(tokens, stems, whole []string) bool {
	for _, t := range tokens {
		for _, s := range stems {
			if strings.HasPrefix(t, s) {
				return true
			}
		}
		for _, w := range whole {
			if t == w {
				return true
			}
		}
	}
	return false
}

// speechInsulting: the text must not be read aloud: an insult, or name-calling aimed at a person. A neutral sentence about
// animals passes.
func speechInsulting(text string) bool {
	tokens := speechTokens(text)
	if tokenHits(tokens, insultStemsA, insultWholeA) {
		return true
	}
	if !tokenHits(tokens, insultStemsB, insultWholeB) {
		return false
	}
	words := speechWords.FindAllString(Normalize(text), -1)
	for _, v := range speechVariants(text) {
		if n := len(speechWords.FindAllString(v, -1)); n < len(words) {
			words = speechWords.FindAllString(v, -1) // «м а й м ы л» is one word
		}
	}
	if len(words) <= 3 || strings.Contains(text, "@") || reSecondPers.MatchString(text) || OthersData(Normalize(text)) {
		return true
	}
	// a capitalised word that is not the first word is a name
	for i, w := range words {
		if i > 0 && reCapitalWord.MatchString(w) {
			return true
		}
	}
	return false
}
