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
	reStrongContest = regexp.MustCompile(`чемпионат|championship|турнир|tournament|кубок|(^|[^\p{L}])cup([^\p{L}]|$)|жарыс`)
	// олимпиада, olympiad (not «олимпийский»): academic olympiads are their own category, shown with the contests
	reOlympiad = regexp.MustCompile(`олимпиад|olympiad|olimpiad|(^|[^\p{L}])(icpc|ioi|ioai|egoi)([^\p{L}]|$)|спортивн\p{L}* программирован|спорттық бағдарламалау`)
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

// moneyCategories keep their category for the weak contest words («Грант конкурсы») when the
// title names the money or the study (reMoneyRound); a startup keeps it always.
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
	if reOlympiad.MatchString(t) {
		return "olympiad"
	}
	if category == "hackathon" || category == "competition" || category == "olympiad" {
		return category
	}
	category = applySectionRules(category, t)
	// a camp, a summit or a research program that says "challenge" in passing is still that
	if slices.Contains([]string{"camp", "summit", "research", "practice"}, category) {
		return category
	}
	if reStrongContest.MatchString(t) {
		return "competition"
	}
	if reWeakContest.MatchString(t) {
		// «конкурс» on a grant / scholarship is its application round only when the title names the
		// money or the study: «Фотобайқау», «Generation Regen Challenge» filed as a grant are contests
		if !slices.Contains(moneyCategories, category) || (category != "startup" && !reMoneyRound.MatchString(t)) {
			return "competition"
		}
	}
	return category
}

// reMoneyRound: words that make «конкурс / challenge» the application round of a grant or a
// scholarship (money, study, a degree, a university), not a contest.
var reMoneyRound = regexp.MustCompile(reMoney.String() + `|fellowship|bursary|funding|fund([^\p{L}]|$)|финансир|қаржыланд|обучени|(^|[^\p{L}])оқу([^\p{L}]|$)|оқуға|оқуын|study|tuition|магистратур|докторантур|phd`)

// OppSubtype is the /api/content subtype of a feed category: hackathons and competitions go to
// «Іс-шаралар» (lib/sections.ts oppPlace), everything else keeps the place of its type.
func OppSubtype(category string) string {
	switch category {
	case "hackathon":
		return "hackathon"
	case "competition", "olympiad":
		return "competition"
	case "camp", "summit", "research", "practice", "conference":
		return category
	}
	return ""
}

// Place is the one primary place of a feed category in /api/content: an opportunity type and an optional subtype
// (lib/sections.ts oppPlace picks the section and tab from exactly these two). One category, one place: an item is
// never listed under two sections.
func Place(category string, titles ...string) (typ, subtype string) {
	return OppType(category), OppSubtypeOf(category, titles...)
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
	// summer school / program (a camp is its own category)
	reSummer = regexp.MustCompile(`летн\p{L}* (школ|программ|институт|академи)|жазғы (мектеп|бағдарлама|академия)|summer[ -](school|program|institute|academy)`)
	// a youth / leadership / language camp, a summer camp (not a bootcamp)
	reCamp     = regexp.MustCompile(`медиа-?лагер|media camp|(youth|leadership|language|international|summer|winter|english|stem|science|лидерск\p{L}*|молодёжн\p{L}*|молодежн\p{L}*|языков\p{L}*|летн\p{L}*|зимн\p{L}*|международн\p{L}*)[ -]+(camp|лагер)|жастар лагер|лидерлік лагер|жазғы лагер|(^|[^\p{L}])camp([^\p{L}]|$)`)
	reBootcamp = regexp.MustCompile(`boot\s?camp|буткемп|boot-camp`)
	// summits, forums of the youth, Model UN
	reSummit = regexp.MustCompile(`саммит|summit|model united nations|model un([^\p{L}]|$)|(^|[^\p{L}])mun([^\p{L}]|$)|модель оон|youth forum|молодёжн\p{L}* форум|молодежн\p{L}* форум|жастар форум|youth conference|молодёжн\p{L}* конференц|молодежн\p{L}* конференц|muncommunity|delegate applications`)
	// money words: a scholarship / grant / degree / university in the title keeps the post out of summit
	reMoney = regexp.MustCompile(`scholarship|стипенд|шәкіртақы|bursary|(^|[^\p{L}])grant|грант|universit|college|университет|master|bachelor|магистр|бакалавр`)
	// an academic conference stays a conference
	reAcademicConf = regexp.MustCompile(`научн|ғылыми|scientific|academic conference|research conference|симпозиум|symposium`)
	// student research programs and fellowships (not market / user research)
	// Research programmes. Plain phrases first (no institute needed); a lab / institute name counts only with a
	// programme word (reResearchWord) and without a degree word: «Max Planck PhD scholarship» is a scholarship.
	// research > internship > summer.
	reResearch     = regexp.MustCompile(`(undergraduate|student|summer|academic|scientific|youth) research|ғылыми тағылымдама|научн\p{L}* стажировк|research (program|programme|fellowship|internship|scholar|assistantship|opportunit)|научно-исследовательск\p{L}* (программ|стажиров|практик)|исследовательск\p{L}* (программ|стажиров|стипенд)|студенческ\p{L}* исследовани|ғылыми-зерттеу|зерттеу (бағдарлама|тағылымдама|стипенди)|(^|[^\p{L}])reu([^\p{L}]|$)`)
	reInstitute    = regexp.MustCompile(`(^|[^\p{L}])(cern|церн|epfl|эпфл)([^\p{L}]|$)|max.?planck|макс.?планк|helmholtz|fraunhofer`)
	reResearchWord = regexp.MustCompile(`summer|intern|стажиров|стажёр|research|programme|program|исследоват|зерттеу|тағылымдама|ғылыми|научн|летн|жазғы`)
	reDegree       = regexp.MustCompile(`master|bachelor|магистр|бакалавр|(^|[^\p{L}])phd|doctoral|докторант`)
	// «Summer Student Programme» at a lab; at a company it is an internship
	reSummerStudent = regexp.MustCompile(`summer student (program|programme)`)
	reCompany       = regexp.MustCompile(`google|microsoft|amazon|apple|(^|[^\p{L}])meta([^\p{L}]|$)|nvidia|kpmg|deloitte|pwc|mckinsey|(^|[^\p{L}])bcg|bloomberg|kaspi|halyk|jusan|bank|банк|(^|[^\p{L}])(ltd|llc|inc|corp|тоо)([^\p{L}]|$)`)
	// a summer fellowship counts as research only at a university / institute / lab
	reSummerFellowship = regexp.MustCompile(`summer fellowship`)
	reAcademicHost     = regexp.MustCompile(`universit|institut|laborator|(^|[^\p{L}])lab([^\p{L}]|$)|университет|институт|лаборатор`)
	reNotResearch      = regexp.MustCompile(`market research|marketing research|user research|ux research|маркетингов\p{L}* исследовани|исследовани\p{L}* рынка|опрос`)
	// a practice placement required by a course or a degree programme (производственная / учебная / преддипломная практика,
	// өндірістік / оқу тәжірибесі): its own list «Практика», not an internship. «Молодёжная практика» is a job subtype.
	rePractice = regexp.MustCompile(`производственн\p{L}* практик|учебн\p{L}* практик|преддипломн\p{L}* практик|практик\p{L}* (для )?студент|студенческ\p{L}* практик|өндірістік (тәжірибе|практика)|оқу (тәжірибе|практика)|диплом алдындағы (тәжірибе|практика)|студенттік (тәжірибе|практика)|(^|[^\p{L}])практика([^\p{L}]|$)|practicum|work placement|industrial (training|placement)`)
	// «молодёжная практика» (a paid placement for graduates) is a vacancy subtype, not this
	reYouthPractice = regexp.MustCompile(`молодёжн\p{L}* практик|молодежн\p{L}* практик|жастар практика`)
	// semester exchange, Erasmus+, academic mobility
	reMobility = regexp.MustCompile(`академическ\p{L}* мобильн|академиялық ұтқырлық|academic mobility|semester abroad|exchange semester|study abroad semester|семестр\p{L}* (за рубежом|по обмену|в партн\p{L}+ вуз)|обмен\p{L}* семестр|семестр\p{L}* шетел|шетелдегі семестр`)
	reStipend  = regexp.MustCompile(`стипенд|scholarship|fellowship|шәкіртақы|bursary`)
)

type sectionRule struct {
	re   *regexp.Regexp
	also *regexp.Regexp // when set, the title must match this too
	not  *regexp.Regexp // the rule does not apply when the title also matches this
	from []string
	to   string
}

var researchFrom = []string{"internship", "scholarship", "grant", "other", "course", "exchange", "summer", "mobility", "conference"}

var sectionRules = []sectionRule{
	// Work & Travel is an exchange program, not a vacancy or a camp, whatever the AI filed it as
	{re: reWorkTravel, from: []string{"job", "other", "summer", "internship", "mobility", "course", "conference", "volunteer"}, to: "exchange"},
	// a paid internship in summer is an internship, a vacancy titled intern is an internship
	{re: reStrongIntern, from: []string{"job", "summer", "other"}, to: "internship"},
	// a "стажёр" in a sales / courier / cashier role is a vacancy
	{re: reJobRole, not: regexp.MustCompile(`стажировк|internship|тағылымдама`), from: []string{"internship"}, to: "job"},
	{re: reJobWord, not: reStrongIntern, from: []string{"internship", "other"}, to: "job"},
	// a camp counsellor vacancy ("Вожатый в летний лагерь") stays a job: "job" is not in the from-list
	// a research program or fellowship is research, even when the AI called it an internship, a scholarship or a summer school
	// a practice placement is «Практика» (the research rules below win for a research programme)
	{re: rePractice, not: reYouthPractice, from: []string{"internship", "other", "course", "volunteer"}, to: "practice"},
	{re: reResearch, not: reNotResearch, from: append([]string{"practice"}, researchFrom...), to: "research"},
	{re: reInstitute, also: reResearchWord, not: reDegree, from: researchFrom, to: "research"},
	{re: reSummerStudent, not: reCompany, from: researchFrom, to: "research"},
	{re: reSummerFellowship, also: reAcademicHost, not: reDegree, from: researchFrom, to: "research"},
	// youth / leadership / language camps abroad; "Вожатый в летний лагерь" (job) and bootcamps stay put
	{re: reCamp, not: regexp.MustCompile(reStrongIntern.String() + `|` + reWorkTravel.String() + `|` + reBootcamp.String()), from: []string{"other", "course", "exchange", "summer", "conference", "volunteer", "mobility"}, to: "camp"},
	{re: reSummer, not: regexp.MustCompile(reStrongIntern.String() + `|` + reWorkTravel.String()), from: []string{"other", "course", "exchange", "mobility", "conference", "volunteer", "internship"}, to: "summer"},
	// summits, youth forums, Model UN; a scientific conference stays a conference
	{re: reSummit, not: reAcademicConf, from: []string{"conference", "other", "exchange", "course", "volunteer", "summer"}, to: "summit"},
	// a "fully funded" summit filed as a scholarship is a summit; a scholarship at "Summit University" or for a degree is not
	{re: reSummit, not: regexp.MustCompile(reAcademicConf.String() + `|` + reMoney.String()), from: []string{"scholarship", "grant"}, to: "summit"},
	{re: reMobility, from: []string{"exchange", "other"}, to: "mobility"},
	{re: reStipend, from: []string{"grant", "other"}, to: "scholarship"},
}

func applySectionRules(category, t string) string {
	for _, r := range sectionRules {
		if r.re.MatchString(t) && (r.also == nil || r.also.MatchString(t)) && (r.not == nil || !r.not.MatchString(t)) && slices.Contains(r.from, category) {
			category = r.to
		}
	}
	return category
}
