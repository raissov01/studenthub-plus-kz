package feeds

import (
	"regexp"
	"slices"
	"strings"
)

// Deterministic category check on top of the AI's answer. The model often files a hackathon or a
// championship as "grant" or "internship", so Events › Hackathons stayed empty while the
// hackathons sat under internships. The title decides when it names the kind outright
// (kk/ru/en keywords); otherwise the AI's category stands. Only the title is read: a summary
// that mentions a hackathon in passing ("winners of the hackathon get an internship") must not
// move the item.

// CategoryByModerator marks an item whose category a moderator set by hand: Reclassify leaves it alone.
const CategoryByModerator = "moderator"

var (
	// хакатон, hackathon, Vibe-a-thon, Ideathon, Datathon … (but not marathon)
	reHackathon = regexp.MustCompile(`хакатон|hackathon|hakaton|[a-z]-?a-?thon\b`)
	reMarathon  = regexp.MustCompile(`marathon`)
	// unambiguous contest words: they win over any category
	reStrongContest = regexp.MustCompile(`чемпионат|championship|олимпиад|olympiad|olimpiad|турнир|tournament|кубок|(^|[^\p{L}])cup([^\p{L}]|$)|жарыс`)
	// «конкурс» / «байқау» also name an application round for a grant or a scholarship, so they
	// only move items the AI did not file as money
	reWeakContest = regexp.MustCompile(`конкурс|байқау|contest|competition|challenge|челлендж`)
)

// moneyCategories keep their category for the weak contest words («Грант конкурсы»).
var moneyCategories = []string{"grant", "scholarship", "startup"}

// Classify returns the category the item should have: "hackathon" when a title names a
// hackathon, "competition" when it names a championship, cup, olympiad or (for a non-grant) a
// contest, else the given category unchanged.
func Classify(category string, titles ...string) string {
	t := strings.ToLower(strings.Join(titles, " \n "))
	if t == "" {
		return category
	}
	if reHackathon.MatchString(reMarathon.ReplaceAllString(t, "")) {
		return "hackathon"
	}
	if category == "hackathon" || category == "competition" {
		return category
	}
	if reStrongContest.MatchString(t) {
		return "competition"
	}
	if !slices.Contains(moneyCategories, category) && reWeakContest.MatchString(t) {
		return "competition"
	}
	return category
}

// OppSubtype is the /api/content subtype of a feed category: hackathons and competitions go to
// «Іс-шаралар» (lib/sections.ts oppPlace), everything else keeps the place of its type.
func OppSubtype(category string) string {
	switch category {
	case "hackathon":
		return "hackathon"
	case "competition":
		return "competition"
	}
	return ""
}
