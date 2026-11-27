package subjectreviews

// The tip filter: a tip is about the subject, never about a person. Refused (with the reason shown to the student):
//   - teacher names: every name word of the teachers the server knows for the student and the subject (gradebook
//     groups, exam examiners, study-group timetables), in Cyrillic or Latin («Иванов», «Ivanov»), whole or with a
//     Kazakh / Russian case ending («Ивановтың», «Ивановой», «Кимге», «Сидороваға»), never as a bare prefix, so
//     «Тестов» does not hit «тестовые» nor «Білімов» «білім»;
//   - person-like phrases even without a known name: «Имя Отчество» («Иван Петрович»), «Ахметұлы», a capitalised name
//     with «апай / ағай / apai / agai», «Mr Smith», «Dr. Smith»;
//   - personal data: phones, e-mails, links, @handles (community.HasContact), ID-like numbers of 6+ digits (an IIN is
//     12) (community.HasLongNumber);
//   - obscenity (community.HasProfanity).

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/community"
)

// latin folds a word to one Latin spelling: Kazakh and Russian Cyrillic transliterated, Latin kept, so «Иванов»,
// «Ivanov» and «Ивaнов» (a Latin «a» inside) are the same word. Close sounds merge (х/kh/h, й/y/i, ы/y, ғ/g, қ/k).
func latin(w string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(w) {
		if t, ok := translit[r]; ok {
			b.WriteString(t)
		} else if r < 128 {
			b.WriteRune(r)
		}
	}
	s := b.String()
	s = strings.NewReplacer("kh", "h", "w", "v", "yi", "i", "ii", "i", "j", "zh", "zhzh", "zh").Replace(s)
	return strings.ReplaceAll(s, "y", "i")
}

var translit = map[rune]string{
	'а': "a", 'ә': "a", 'б': "b", 'в': "v", 'г': "g", 'ғ': "g", 'д': "d", 'е': "e", 'ё': "e", 'ж': "zh", 'з': "z",
	'и': "i", 'й': "i", 'і': "i", 'к': "k", 'қ': "k", 'л': "l", 'м': "m", 'н': "n", 'ң': "n", 'о': "o", 'ө': "o",
	'п': "p", 'р': "r", 'с': "s", 'т': "t", 'у': "u", 'ұ': "u", 'ү': "u", 'ф': "f", 'х': "h", 'һ': "h", 'ц': "ts",
	'ч': "ch", 'ш': "sh", 'щ': "sh", 'ъ': "", 'ы': "i", 'ь': "", 'э': "e", 'ю': "iu", 'я': "ia",
}

// Kazakh and Russian case / possessive / plural endings a name may carry, in latin() spelling (y folded to i).
var endings = func() []string {
	list := []string{"",
		"a", "u", "e", "om", "em", "im", "oi", "ei", "oiu",
		"ga", "ge", "ka", "ke", "na", "ne", "a", "e",
		"nin", "din", "tin", "di", "ti", "ni", "n", "in",
		"da", "de", "ta", "te", "nda", "nde",
		"dan", "den", "tan", "ten", "nan", "nen",
		"men", "ben", "pen", "imen",
		"lar", "ler", "tar", "ter", "dar", "der",
		"si", "sin", "ina", "ine",
	}
	seen := map[string]bool{}
	out := []string{}
	for _, e := range list {
		if !seen[e] {
			seen[e] = true
			out = append(out, e)
		}
	}
	return out
}()

// nameForm is one teacher word a tip may not contain: the folded word, and whether it is a surname (the first word,
// as Platonus writes it). A first name or patronymic counts only when the tip capitalises it («Бақыт» the name, not
// «бақыт» happiness); so does a surname of up to 5 Latin letters (Ли, Ким, Бақыт — not «кім», «кімге», «бақыт»),
// where a collision with an ordinary word is likely; a longer surname counts in lower case too («иванов»).
type nameForm struct {
	word    string
	surname bool
}

var letterRun = regexp.MustCompile(`\p{L}+`)

// words that appear in teacher cells but are not names
var stopName = map[string]bool{"vakansiia": true, "prepodavatel": true, "okitushi": true, "net": true, "zhok": true, "vacancy": true}

func nameForms(teachers []string) []nameForm {
	seen := map[string]bool{}
	var out []nameForm
	for _, t := range teachers {
		for i, w := range letterRun.FindAllString(t, -1) {
			f := latin(w)
			n := utf8.RuneCountInString(w)
			// initials («И.») are one letter; a two-letter word is kept only as a surname (Ли, Ан, Ко)
			if n < 2 || (n == 2 && i > 0) || f == "" || stopName[f] {
				continue
			}
			k := f + "|" + map[bool]string{true: "s", false: "n"}[i == 0]
			if seen[k] {
				continue
			}
			seen[k] = true
			out = append(out, nameForm{word: f, surname: i == 0})
		}
	}
	return out
}

// isForm: tip word w (folded) is name f with nothing or a known ending after it; a female surname also declines from
// its stem without the final «a» («Сидорова» -> «Сидоровой»).
func isForm(w, f string) bool {
	for _, base := range []string{f, strings.TrimSuffix(f, "a")} {
		if base == "" || !strings.HasPrefix(w, base) {
			continue
		}
		rest := w[len(base):]
		if base != f && rest == "" {
			continue
		}
		for _, e := range endings {
			if rest == e {
				return true
			}
		}
	}
	return false
}

// RE2's \b is ASCII-only, so word ends are spelled out (a non-letter or the end). No (?i): names are capitalised,
// which is what tells «Иван Петрович» from «логична», «Mr Smith» from «ms excel».
var (
	patronymic = regexp.MustCompile(`\p{Lu}\p{Ll}+\s+\p{Lu}\p{Ll}+(?:ович|евич|овна|евна|ична|инична|ьич|ьична)(?:[^\p{L}]|$)`)
	kzName     = regexp.MustCompile(`(?:^|[^\p{L}])\p{Lu}\p{Ll}{2,}(?:ұлы|улы|қызы|кызы|uly|kyzy|qyzy)(?:[^\p{L}]|$)`)
	honorific  = regexp.MustCompile(`\p{Lu}\p{Ll}{2,}\s+(?:(?:апай|ағай|агай|мырза|ханым|apai|agai|apay|agay|apaj|agaj|myrza|hanym)\p{L}{0,6}|апа|аға|ага|apa|aga)(?:[^\p{L}]|$)`)
	mister     = regexp.MustCompile(`(?:^|[^\p{L}])(?:(?:Mr|Mrs)\.?|(?:Dr|Prof)\.)\s*\p{Lu}\p{Ll}+`)
)

// teacherWords returns the words of the tip that name a teacher or look like a person's name.
func teacherWords(tip string, forms []nameForm) []string {
	seen := map[string]bool{}
	var out []string
	add := func(w string) {
		if k := strings.ToLower(w); !seen[k] {
			seen[k] = true
			out = append(out, w)
		}
	}
	for _, orig := range letterRun.FindAllString(tip, -1) {
		w := latin(orig)
		capital := unicode.IsUpper([]rune(orig)[0])
		for _, f := range forms {
			short := len(f.word) <= 5
			if (!f.surname || short) && !capital {
				continue
			}
			if isForm(w, f.word) {
				add(orig)
				break
			}
		}
	}
	for _, re := range []*regexp.Regexp{patronymic, kzName, honorific, mister} {
		for _, m := range re.FindAllString(tip, 3) {
			add(strings.TrimFunc(m, func(r rune) bool { return !unicode.IsLetter(r) }))
		}
	}
	return out
}

// tipProblem checks a cleaned tip: "" when fine, otherwise the error code and, for teacher_name, the words.
func tipProblem(tip string, teachers []string) (string, []string) {
	if tip == "" {
		return "", nil
	}
	if community.HasProfanity(tip) {
		return "profanity", nil
	}
	if community.HasContact(tip) || community.HasLongNumber(tip) {
		return "personal_data", nil
	}
	if w := teacherWords(tip, nameForms(teachers)); len(w) > 0 {
		return "teacher_name", w
	}
	return "", nil
}

// cleanTip trims, collapses spaces inside lines and keeps at most 4 lines. It returns "" plus the error code:
// bad_text for control characters, tip_long over tipMax runes.
func cleanTip(s string) (string, string) {
	for _, r := range s {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return "", "bad_text"
		}
	}
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	kept := []string{}
	for _, l := range lines {
		l = strings.Join(strings.Fields(l), " ")
		if l != "" {
			kept = append(kept, l)
		}
	}
	if len(kept) > 4 {
		kept = append(kept[:3], strings.Join(kept[3:], " "))
	}
	out := strings.Join(kept, "\n")
	if utf8.RuneCountInString(out) > tipMax {
		return "", "tip_long"
	}
	return out, ""
}
