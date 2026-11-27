package subjectreviews

// The tip filter: a tip is about the subject, never about a person. Refused (with the reason shown to the student):
//   - teacher names: every name word of the teachers in the gradebook groups (the writer's own gradebooks and the
//     gradebooks of every student who has this subject), matched by stem so «Ивановтың», «Ивановой» are caught;
//   - person-like phrases even without a known name: a Russian patronymic («Петрович», «Сергеевна»), a Kazakh
//     «-ұлы / -қызы» name, a name with «апай / ағай», «Mr X»;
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

// Latin letters that look like Cyrillic ones («Ivanov» is not mapped, but «Ивaнов» with a Latin «a» is).
var lookalike = strings.NewReplacer("a", "а", "e", "е", "o", "о", "p", "р", "c", "с", "x", "х", "y", "у", "k", "к", "m", "м", "t", "т", "h", "н", "b", "в", "ё", "е")

func fold(s string) string { return lookalike.Replace(strings.ToLower(s)) }

var letterRun = regexp.MustCompile(`\p{L}+`)

// nameStems turns teacher strings («Иванов И.И.», «Сидорова Сауле Маратовна») into what a tip may not contain
// (stem -> true when a word starting with it counts, false when only the whole word does). Initials and words under 3
// letters are skipped. The surname (the first word, as Platonus writes it) loses its ending — 1 letter from 5, 2 from
// 7 — so «Ивановтың», «Ивановой», «Сидороваға» are caught; a first name only counts whole or with an ending added
// («Сәуленің»), so «Сауле» does not hit «саулық». Words of 3–4 letters count only whole.
func nameStems(teachers []string) map[string]bool {
	out := map[string]bool{}
	for _, t := range teachers {
		for i, w := range letterRun.FindAllString(fold(t), -1) {
			n := utf8.RuneCountInString(w)
			if n < 3 || stopName[w] {
				continue
			}
			if n <= 4 {
				if _, ok := out[w]; !ok {
					out[w] = false
				}
				continue
			}
			r := []rune(w)
			if i == 0 {
				if n >= 7 {
					r = r[:n-2]
				} else {
					r = r[:n-1]
				}
			}
			out[string(r)] = true
		}
	}
	return out
}

// words that appear in teacher cells but are not names
var stopName = map[string]bool{"вакансия": true, "преподаватель": true, "оқытушы": true, "нет": true, "жоқ": true}

// RE2's \b is ASCII-only, so the word ends are spelled out (a non-letter or the end)
var (
	patronymic = regexp.MustCompile(`(?i)\p{L}{2,}(ович|евич|овна|евна|ична|инична)(?:[^\p{L}]|$)`)
	kzName     = regexp.MustCompile(`(?i)\p{L}{3,}(ұлы|улы|қызы|кызы)(?:[^\p{L}]|$)`)
	honorific  = regexp.MustCompile(`\p{Lu}\p{Ll}{2,}\s+(?:(?:апай|ағай|агай|мырза|ханым)\p{L}{0,6}|апа|аға|ага)(?:[^\p{L}]|$)`)
	mister     = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(mr|mrs|ms|dr|prof)\.?\s+\p{Lu}\p{L}*`)
)

// teacherWords returns the words of the tip that name a teacher (from the stems) or look like a person's name.
func teacherWords(tip string, stems map[string]bool) []string {
	seen := map[string]bool{}
	var out []string
	add := func(w string) {
		if !seen[strings.ToLower(w)] {
			seen[strings.ToLower(w)] = true
			out = append(out, w)
		}
	}
	for _, loc := range letterRun.FindAllStringIndex(tip, -1) {
		orig := tip[loc[0]:loc[1]]
		w := fold(orig)
		for st, prefix := range stems {
			if w == st || (prefix && strings.HasPrefix(w, st)) {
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
	if w := teacherWords(tip, nameStems(teachers)); len(w) > 0 {
		return "teacher_name", w
	}
	return "", nil
}

// cleanTip trims, collapses spaces inside lines, keeps at most 3 line breaks in a row of text and refuses control
// characters; ok is false when it is longer than tipMax runes.
func cleanTip(s string) (string, bool) {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	kept := []string{}
	for _, l := range lines {
		l = strings.Join(strings.Fields(l), " ")
		if l == "" {
			continue
		}
		kept = append(kept, l)
	}
	if len(kept) > 4 {
		kept = append(kept[:3], strings.Join(kept[3:], " "))
	}
	out := strings.Join(kept, "\n")
	for _, r := range out {
		if unicode.IsControl(r) && r != '\n' {
			return "", false
		}
	}
	return out, utf8.RuneCountInString(out) <= tipMax
}
