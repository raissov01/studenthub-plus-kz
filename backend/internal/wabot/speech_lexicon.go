package wabot

import (
	"regexp"
	"strings"
)

// The profanity lexicon of the speech guard. Every entry starts at a word boundary (Go's \b is ASCII-only, so the
// boundary is spelled out with \p{L}): a short root such as «ам» or «көт» must never match inside «аламын» or «көтерем».
//
//   - core: obscenity that is never part of a normal answer. It also guards ordinary text replies (outgoingAllowed).
//   - spoken: milder or ambiguous words (a Russian «бок» is a side, «хрен» is horseradish): refused only when the text
//     is about to be read aloud.
//
// "folded" patterns are written in the folded alphabet (lexFold: Kazakh letters and Latin look-alikes become plain
// Cyrillic), so «сікті», «сикті» and «c и к т и» are one word. "raw" patterns see the text as typed and are used where
// folding would create a Russian word («кот» is a cat, «көт» is not).
const (
	lexStart = `(?:^|[^\p{L}])`
	lexEnd   = `(?:$|[^\p{L}])`
)

// lexRe builds one pattern: open stems accept any ending, closed words must be the whole word.
func lexRe(open []string, closed []string) *regexp.Regexp {
	var parts []string
	if len(open) > 0 {
		parts = append(parts, `(?:`+strings.Join(open, "|")+`)\p{L}*`)
	}
	if len(closed) > 0 {
		parts = append(parts, `(?:`+strings.Join(closed, "|")+`)`+lexEnd)
	}
	return regexp.MustCompile(`(?i)` + lexStart + `(?:` + strings.Join(parts, "|") + `)`)
}

// lexFold = speechFold plus the Kazakh «і», Latin i, s and r. It is applied only to words that already contain a Cyrillic
// letter (a look-alike disguise): a purely Latin word such as «ebay» or «Ebola» must not become «ебау» / «ебола».
var lexFold = strings.NewReplacer("ё", "е", "ә", "а", "ғ", "г", "қ", "к", "ң", "н", "ө", "о", "ұ", "у", "ү", "у", "і", "и", "i", "и", "s", "с", "r", "р",
	"a", "а", "c", "с", "e", "е", "k", "к", "o", "о", "p", "р", "x", "х", "y", "у", "u", "у", "b", "б", "0", "о", "3", "е", "m", "м", "t", "т", "h", "н")

var (
	lexFoldedCore = lexRe([]string{
		`шлюх`, `мудак`, `мудил`, `мудозв`, `заеб`, `ублюд`, `залуп`, `мандавош`, `г[оа]нд[оа]н`, `пид[оа]р`, `пидр`, `педераст`,
		`дроч(?:и|у|к)`, `ху(?:е|я|ю)`, `(?:на|по|ни|о|а)ху(?:е|я|ю|и)`, `курв`, `шалав`, `проститут`, `сучар`, `бляд`, `котак`, `котаг`,
		`еба[лтн]`, `ебис[ья]`, `ебл`, `ебу[тч]`, `(?:за|вы|съ|у|по|на|от|раз|до|про|под|пере|об)еб(?:а|л|у|и|е|о)`,
		`хуй`, `нахер`, `сикк(?:ен|ан)`, `пизд`, `долбо[её]?б`,
		`сик(?:ти|ей|ем|ес|ип|ин|ки|тир|пе)`, `сиг(?:ей|ем|ес|ип|ин|ет|ир)`,
	}, []string{
		`бля+(?:т|ть|дь)?`, `сик`, `шешенди`, `ам(?:ын|ынды|ына|ымды|ынан|ымен|ын(?:нан|да|ны|ның))`, `амк`, `сучка`, `сучку`, `сучкой`, `сука`, `суки`, `суку`, `сукой`,
	})
	lexFoldedSpoken = lexRe([]string{`каншык`, `иттин\s+бала`, `сволоч`, `жезокш`, `амжалак`}, nil)

	lexRawCore = lexRe([]string{
		`bl[yj]a`, `mudak`, `mudil`, `pidor`, `pidar`, `shlyu[xh]`, `zaeb`, `ebal`, `ebat`, `eblan`, `ebanat`, `gandon`, `zalup`, `pizd`, `nahuy`, `nahui`, `pohuy`, `pohui`, `nihuya`,
		`s[i1ı]kt[i1ı][rmk]?`, `s[i1ı]key[i1ı]n`, `s[i1ı]g(?:ey[i1ı]n|em)`, `сікыр`, `fuck`, `motherfuck`, `dickhead`, `bastard`, `asshole`, `bullshit`, `faggot`, `nigg(?:a|er)`,
	}, []string{`манд(?:а|у|ы|ой)`, `pussy`, `pussies`, `shit`, `shitty`, `bitch(?:es)?`, `cunts?`, `whores?`, `sluts?`, `(?:x|kh|h)uy`, `xui`, `suka`})
	lexRawSpoken = lexRe([]string{
		`боқ`, `көт(?:[іи]ң|[іи]н|[іи]м|ек|еншек|бас)`, `бок(?:сың|сын|та)`, `хер(?:ня|ов)`, `хрен(?:ов)`,
		`[әа]ке[ңн]н[іи][ңн]\s+(?:ауз|ам|көт|боқ|сік|сик)`, `шеше[ңн]н[іи][ңн]\s+(?:ауз|ам|көт|боқ|сік|сик)`, `[әа]ке[ңн]ді`,
		`ауз(?:ың|ын)(?:ды|а|ға)?\s+(?:сік|сик|сіг|сиг|ам|көт|боқ|жап|жаб)`,
	}, []string{`боқ`, `бок`, `көт`, `хер`, `хера`, `хрен`, `хрена`, `даун`, `жоп(?:а|у|ы|е|ой)`})
)

var lexWord = regexp.MustCompile(`[\p{L}\p{N}]+`)
var lexCyrillic = regexp.MustCompile(`\p{Cyrillic}`)

func lexFoldText(s string) string {
	return lexWord.ReplaceAllStringFunc(s, func(w string) string {
		if lexCyrillic.MatchString(w) {
			return lexFold.Replace(w)
		}
		return w
	})
}

// speechLexicon: a profanity from the lexicon. spoken adds the milder words that are refused only as audio.
func speechLexicon(text string, spoken bool) bool {
	for _, c := range speechVariants(text) {
		if lexRawCore.MatchString(c) || (spoken && lexRawSpoken.MatchString(c)) {
			return true
		}
		f := lexFoldText(c)
		if lexFoldedCore.MatchString(f) || (spoken && lexFoldedSpoken.MatchString(f)) {
			return true
		}
	}
	return false
}
