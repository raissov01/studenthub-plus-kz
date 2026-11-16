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
	// Work & Travel: «Work and Travel USA», «Work&Travel», «воркэнд трэвел» (seasonal work abroad for students)
	// (whole words: "Network travel booking intern" is not one)
	reWorkTravel = regexp.MustCompile(`(^|[^\p{L}])(work\s*(?:&|and|n)?\s*travel|ворк\s*(?:энд|&)?\s*тр[эе]вел|воркэнд)([^\p{L}]|$)`)
)

// IsWorkAndTravel: a title names the Work & Travel program.
func IsWorkAndTravel(titles ...string) bool {
	return reWorkTravel.MatchString(strings.ToLower(strings.Join(titles, " \n ")))
}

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
	category = applySectionRules(category, t)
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

// OppSubtypeOf is OppSubtype refined by the title: a Work & Travel post gets "workandtravel"
// (Тағылымдама › Work & Travel), a summer school "exchange" (Алмасу және саяхат).
func OppSubtypeOf(category string, titles ...string) string {
	if st := OppSubtype(category); st != "" {
		return st
	}
	// only an exchange / mobility post: a grant or a scholarship that mentions the program stays put
	if (category == "exchange" || category == "mobility") && IsWorkAndTravel(titles...) {
		return "workandtravel"
	}
	if category == "summer" {
		return "exchange"
	}
	return ""
}

// ---------- section rules ----------
// Each section of the site (internships, jobs, summer programs, Work & Travel, academic mobility,
// scholarships) gets only what belongs there. The AI mixes them up (a sales "trainee" ad as an
// internship, a paid summer internship as a summer school), so a strong title keyword moves the
// item: rules run in order, each sees the category left by the previous one, and only moves items
// filed under one of its "from" categories. Hackathons and contests are decided above.

var (
	// an unambiguous internship. Neither "стажёр" nor "trainee" is here: hh.kz "Стажёр бухгалтера",
	// "Sales trainee" are vacancies
	reStrongIntern = regexp.MustCompile(`стажировк|internship|(^|[^\p{L}])intern([^\p{L}]|$)|тағылымдама`)
	// a plain vacancy role: a "стажёр / trainee" in such a role is a job
	reJobRole = regexp.MustCompile(`менеджер по продаж|sales manager|sales representative|sales trainee|trainee.{0,20}sales|торговый представитель|продавц|кассир|курьер|водител|call.?центр|оператор|промоутер|официант|бариста|barista|консультант по продаж|агент по недвижим|агентств\p{L}* недвижим|риелтор|риэлтор|real estate agent|бухгалтер|администратор|сатушы`)
	// «подработка», «part-time», «без опыта», «жарты күн»
	reJobWord = regexp.MustCompile(`подработк|part.?time|parttime|без опыта|жарты күн|тәжірибесіз`)
	// summer school / program / camp
	reSummer = regexp.MustCompile(`летн\p{L}* (школ|программ|институт|академи|лагер)|жазғы (мектеп|бағдарлама|лагерь|академия)|summer[ -](school|program|camp|institute|academy)`)
	// semester exchange, Erasmus+, academic mobility
	reMobility = regexp.MustCompile(`академическ\p{L}* мобильн|академиялық ұтқырлық|academic mobility|semester abroad|exchange semester|study abroad semester|семестр\p{L}* (за рубежом|по обмену|в партн\p{L}+ вуз)|обмен\p{L}* семестр|семестр\p{L}* шетел|шетелдегі семестр`)
	reStipend  = regexp.MustCompile(`стипенд|scholarship|fellowship|шәкіртақы|bursary`)
)

type sectionRule struct {
	re   *regexp.Regexp
	not  *regexp.Regexp // the rule does not apply when the title also matches this
	from []string
	to   string
}

var sectionRules = []sectionRule{
	// Work & Travel is an exchange program, not a vacancy or a camp, whatever the AI filed it as
	{re: reWorkTravel, from: []string{"job", "other", "summer", "internship", "mobility", "course", "conference", "volunteer"}, to: "exchange"},
	// a paid internship in summer is an internship, a vacancy titled intern is an internship
	{re: reStrongIntern, from: []string{"job", "summer", "other"}, to: "internship"},
	// a "стажёр" in a sales / courier / cashier role is a vacancy
	{re: reJobRole, not: regexp.MustCompile(`стажировк|internship|тағылымдама`), from: []string{"internship"}, to: "job"},
	{re: reJobWord, not: reStrongIntern, from: []string{"internship", "other"}, to: "job"},
	// a camp counsellor vacancy ("Вожатый в летний лагерь") stays a job: "job" is not in the from-list
	{re: reSummer, not: regexp.MustCompile(reStrongIntern.String() + `|` + reWorkTravel.String()), from: []string{"other", "course", "exchange", "mobility", "conference", "volunteer", "internship"}, to: "summer"},
	{re: reMobility, from: []string{"exchange", "other"}, to: "mobility"},
	{re: reStipend, from: []string{"grant", "other"}, to: "scholarship"},
}

func applySectionRules(category, t string) string {
	for _, r := range sectionRules {
		if r.re.MatchString(t) && (r.not == nil || !r.not.MatchString(t)) && slices.Contains(r.from, category) {
			category = r.to
		}
	}
	return category
}
