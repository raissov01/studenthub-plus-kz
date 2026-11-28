// Package subgroup reads the subgroup marker the university puts at the end of a lab / practice subject
// («Python тілінде программалау (А)» on Tuesday, «… (Б)» on Thursday: a student attends one of them) and decides
// which classes a student with a chosen subgroup keeps. It has no database and no HTTP: the importer
// (internal/katutt) splits subjects with Split, internal/groups filters a student's timetable with Show, so the site,
// the bot and any server-side reader (reminders) use the same rule.
//
// A subgroup is stored normalised: letters «A», «B», «C» (Cyrillic А / Б / В and Latin A / B / C, any case) or digits
// «1» … «4» («1-топ», «1 п/гр», «(1)», «(I)» / «(II)»). Letters and digits of the same ordinal are the same subgroup
// (А = 1, Б = 2), so a student who picked «А» keeps the classes a sheet marks «1 топ».
package subgroup

import (
	"regexp"
	"strings"
)

// Part is one subject of a timetable cell with its subgroup («» = every subgroup attends).
type Part struct {
	Name string // the subject without the marker
	Sub  string // normalised marker, «» when none (or when several different markers meant «all»)
	Raw  string // the text this part was read from, marker included
}

// A marker is a bracketed letter, a bracketed digit / roman numeral, «N-топ» / «N п/гр» / «N подгруппа», or
// «А тобы» / «А подгруппа». A bare trailing letter is never a marker («Plan B», «Адалбек А»): too many false hits.
var (
	reBracket = `[(\[]\s*(?:([АБВСABCабвсabc])|([1-4])|(IV|III|II|I|ІІІ|ІІ|І|iv|iii|ii|i))\s*[)\]]`
	reNumWord = `(?:^|[\s,;/(])([1-4])\s*[-–]?\s*(?:топша|топ|тобы|п/гр|подгруппа|подгр|к/т)`
	reLetWord = `(?:^|[\s,;/(])([АБВABCабвabc])\s+(?:тобы|топ|подгруппа|п/гр)`
	reMarker  = regexp.MustCompile(reBracket + `|` + reNumWord + `|` + reLetWord)
	reSeps    = regexp.MustCompile(`^[\s,;/\-–.:]+|[\s,;/\-–.:]+$`)
)

// letter maps a marker letter to A / B / C. Cyrillic С and В are the third subgroup (В follows А, Б).
func letter(r rune) string {
	switch r {
	case 'А', 'а', 'A', 'a':
		return "A"
	case 'Б', 'б', 'B', 'b':
		return "B"
	case 'В', 'в', 'С', 'с', 'C', 'c':
		return "C"
	}
	return ""
}

func roman(s string) string {
	switch strings.ToUpper(strings.NewReplacer("І", "I", "і", "i").Replace(s)) {
	case "I":
		return "1"
	case "II":
		return "2"
	case "III":
		return "3"
	case "IV":
		return "4"
	}
	return ""
}

// Norm turns one stored / typed subgroup into its normal form; "" when it is none.
func Norm(s string) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) == 1 {
		if l := letter(r[0]); l != "" {
			return l
		}
		if r[0] >= '1' && r[0] <= '4' {
			return s
		}
	}
	return roman(s)
}

// Ord is the subgroup's ordinal (A = 1 = «1», B = 2 …), 0 for none.
func Ord(sub string) int {
	switch Norm(sub) {
	case "A", "1":
		return 1
	case "B", "2":
		return 2
	case "C", "3":
		return 3
	case "4":
		return 4
	}
	return 0
}

// Same reports whether two subgroups are the same one (A and 1 are).
func Same(a, b string) bool { o := Ord(a); return o != 0 && o == Ord(b) }

// Valid reports whether s is a normal-form subgroup as stored (A, B, C, 1 … 4).
func Valid(s string) bool { return s != "" && Norm(s) == s }

func markerSub(m []int, s string) string {
	// groups: 1 letter, 2 digit, 3 roman (bracketed); 4 digit (word form); 5 letter (word form)
	g := func(i int) string {
		if m[2*i] < 0 {
			return ""
		}
		return s[m[2*i]:m[2*i+1]]
	}
	switch {
	case g(1) != "":
		return letter([]rune(g(1))[0])
	case g(2) != "":
		return g(2)
	case g(3) != "":
		return roman(g(3))
	case g(4) != "":
		return g(4)
	case g(5) != "":
		return letter([]rune(g(5))[0])
	}
	return ""
}

// Split reads a subject cell. A cell may hold several subjects, each followed by its own marker («Python (А)
// Программалау технологиясы (Б)»: subgroup А has the first, subgroup Б the second at that hour): one Part each. A
// subject followed by several different markers («… (б) ,(а)») is for all of them: Sub "". A cell without a marker,
// or one where text follows the last marker, is returned as it is (one Part, Sub "").
func Split(cell string) []Part {
	s := strings.Join(strings.Fields(cell), " ")
	whole := []Part{{Name: s, Raw: s}}
	locs := reMarker.FindAllStringSubmatchIndex(s, -1)
	if len(locs) == 0 {
		return whole
	}
	var parts []Part
	var subs [][]string // markers of each part
	prev := 0
	for _, m := range locs {
		start, end := m[0], m[1]
		sub := markerSub(m, s)
		if sub == "" {
			return whole
		}
		// the word forms swallow the separator before the marker: the subject ends where the digit / letter starts
		word := false
		if g := m[2*4]; g >= 0 {
			start, word = g, true
		} else if g := m[2*5]; g >= 0 {
			start, word = g, true
		}
		name := reSeps.ReplaceAllString(s[prev:start], "")
		if word {
			name = strings.TrimSpace(strings.TrimRight(name, "("))
		}
		if name == "" {
			if len(parts) == 0 {
				return whole // a marker with no subject before it
			}
			subs[len(subs)-1] = append(subs[len(subs)-1], sub)
			parts[len(parts)-1].Raw += " " + strings.TrimSpace(s[prev:end])
			prev = end
			continue
		}
		parts = append(parts, Part{Name: name, Raw: reSeps.ReplaceAllString(s[prev:end], "")})
		subs = append(subs, []string{sub})
		prev = end
	}
	if reSeps.ReplaceAllString(strings.TrimLeft(s[prev:], ")]"), "") != "" {
		return whole // text after the last marker: not a marker at the end
	}
	for i := range parts {
		first := subs[i][0]
		for _, o := range subs[i][1:] {
			if o != first {
				first = ""
			}
		}
		parts[i].Sub = first
	}
	return parts
}

// Choice is a student's pick: a default for every subject and an override per subject (key = SubjectKey).
type Choice struct {
	All      string            // «» = not chosen
	Subjects map[string]string // subject key -> subgroup
}

// SubjectKey is the key of a subject name for per-subject overrides: lower case, ё = е, spaces collapsed.
func SubjectKey(name string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(strings.ToLower(name), "ё", "е")), " ")
}

// For is the subgroup that applies to a subject: its override, else the default; "" while undecided.
func (c Choice) For(subject string) string {
	if v := c.Subjects[SubjectKey(subject)]; v != "" {
		return v
	}
	return c.All
}

// Show decides whether a class marked entrySub of subject stays in a student's timetable. decided is false while
// the student has not chosen (the class stays and the screens tag it «А» / «Б»).
func (c Choice) Show(subject, entrySub string) (show, decided bool) {
	mine := c.For(subject)
	if entrySub == "" {
		return true, mine != ""
	}
	if mine == "" {
		return true, false
	}
	return Same(mine, entrySub), true
}
