package feeds

import (
	"hash/fnv"
	"math/bits"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ---------- prefilter ----------

// keywords: stems in kk / ru / en. A post must contain at least one (cheap, before any AI).
var keywords = []string{
	// grants, scholarships
	"грант", "стипенд", "scholarship", "fellowship", "bursary", "болашақ", "bolashak", "chevening", "fulbright",
	"daad", "erasmus", "эразмус", "mext", "gks", "csc", "türkiye burs", "stipendium",
	// mobility, exchange, programs
	"мобильност", "ұтқырлық", "mobility", "exchange", "обмен", "алмасу", "summer school", "winter school",
	"летн", "зимн", "жазғы мектеп", "магистратур", "master", "phd", "докторантур", "bachelor", "бакалавриат",
	// startups, hackathons, competitions
	"хакатон", "hackathon", "стартап", "startup", "акселерат", "accelerat", "инкубат", "incubat", "pitch", "питч",
	"конкурс", "байқау", "competition", "contest", "challenge", "олимпиад", "olympiad", "чемпионат", "championship",
	"кубок", "турнир", "prize", "приз", "жүлде",
	// internships, jobs
	"стажир", "тағылымдама", "internship", "intern ", "практик", "вакансия", "vacancy", "карьер", "career",
	"трудоустр", "жұмысқа", "junior",
	// summer programs, Work & Travel
	"летняя школа", "летняя программа", "жазғы мектеп", "жазғы бағдарлама", "summer program", "summer camp", "work and travel", "work & travel", "work&travel", "воркэнд", "ворк энд",
	// camps, summits, research programs, olympiads (a bare "camp" would match "campus": spaces around it)
	"лагер", " camp ", " camp,", " camp.", "camp:", "research program", "research fellowship", "research intern", "summer research",
	"исследовательск", "зерттеу", "научн", "ғылыми", "model un", "muncommunity",
	// events
	"конференц", "conference", "форум", "forum", "summit", "саммит", "семинар", "workshop", "воркшоп", "митап", "meetup",
	"тренинг", "training", "bootcamp", "буткемп", "курс", "course", "мастер-класс", "masterclass", "webinar", "вебинар",
	// volunteering
	"волонт", "volunteer", "ерікті",
	// calls to apply
	"дедлайн", "deadline", "өтінім", "заявк", "apply", "registration", "регистрац", "тіркел", "қабылдау", "приём", "прием",
	"набор", "admission", "отбор", "іріктеу", "участ", "қатыс",
}

// jobKeywords count only for a job / internship source: on a scholarship channel «жұмыс» or «требуется»
// is chatter. (Summer programs and Work & Travel stay in keywords for every source.)
var jobKeywords = []string{
	"подработк", "вакансии", "требуется", "требуются", "без опыта", "жұмыс", "жарты күн", "тәжірибесіз",
	"part-time", "part time", "parttime", "full-time", "entry level", "entry-level", "no experience", "hiring",
	"молодёжная практика", "молодежная практика", "жастар практикасы", "зарплат", "жалақы", "стажёр", "стажер",
}

// negative: obvious ads and noise; any hit drops the post unless it also names a grant/scholarship.
var negative = []string{"#реклама", "реклама", "промокод", "скидк", "розыгрыш", "giveaway", "казино", "ставки", "букмекер", "airdrop", "криптовалют", "крипто-"}

var strong = []string{"грант", "стипенд", "scholarship", "fellowship", "хакатон", "hackathon", "erasmus", "стажир", "internship"}

// Prefilter decides whether a post is worth an AI call; reason explains a rejection.
func Prefilter(p Post, s Source) (ok bool, reason string) {
	text := strings.ToLower(p.Text)
	// our own channel posts (FEEDS_PUBLISH_CHANNEL) link back to /opportunity/feed-<n>: never re-collect them
	if strings.Contains(text, "/opportunity/"+IDPrefix) || strings.Contains(text, "/job/"+IDPrefix) {
		return false, "own feed post"
	}
	if utf8.RuneCountInString(strings.TrimSpace(p.Text)) < 40 {
		return false, "too short"
	}
	// results / winners announcements are news, unless the same post opens a registration
	if !s.Relevant && ResultsPost(p.Text) {
		return false, "results announcement"
	}
	hasStrong := containsAny(text, strong)
	if containsAny(text, negative) && !hasStrong {
		return false, "advertising"
	}
	if s.Relevant || hasStrong || containsAny(text, keywords) || ((s.Category == "job" || s.Category == "internship") && containsAny(text, jobKeywords)) {
		return true, ""
	}
	return false, "no keywords"
}

func containsAny(s string, words []string) bool {
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// ---------- normalization, simhash ----------

// NormTitle folds case, punctuation and spacing for the title+deadline dedupe key.
func NormTitle(s string) string {
	s = strings.ToLower(strings.ReplaceAll(s, "ё", "е"))
	var b strings.Builder
	space := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteRune(r)
			space = false
		} else {
			space = true
		}
	}
	return b.String()
}

var urlRe = regexp.MustCompile(`https?://[^\s<>"'«»()\[\]]+`)

// URLsIn lists the http(s) URLs written in text (trailing punctuation trimmed).
func URLsIn(text string) []string {
	var out []string
	for _, u := range urlRe.FindAllString(text, -1) {
		out = append(out, strings.TrimRight(u, ".,;:!?…"))
	}
	return out
}

// CanonicalURL drops the scheme, www., fragment, tracking parameters and a trailing slash, so
// the same page linked from two channels compares equal. "" for anything that is not http(s).
func CanonicalURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	q := u.Query()
	for k := range q {
		lk := strings.ToLower(k)
		if strings.HasPrefix(lk, "utm_") || lk == "fbclid" || lk == "gclid" || lk == "ref" || lk == "si" {
			q.Del(k)
		}
	}
	path := strings.TrimRight(u.EscapedPath(), "/")
	out := host + path
	if enc := q.Encode(); enc != "" {
		out += "?" + enc
	}
	return out
}

// Simhash is a 64-bit simhash over word 3-shingles of the normalized text; near-duplicate
// posts (the same announcement reposted with an extra line) differ in a few bits.
func Simhash(text string) uint64 {
	words := strings.Fields(NormTitle(urlRe.ReplaceAllString(text, " ")))
	if len(words) == 0 {
		return 0
	}
	var v [64]int
	add := func(sh string) {
		h := fnv.New64a()
		_, _ = h.Write([]byte(sh))
		x := h.Sum64()
		for i := 0; i < 64; i++ {
			if x&(1<<uint(i)) != 0 {
				v[i]++
			} else {
				v[i]--
			}
		}
	}
	if len(words) < 3 {
		add(strings.Join(words, " "))
	} else {
		for i := 0; i+3 <= len(words); i++ {
			add(words[i] + " " + words[i+1] + " " + words[i+2])
		}
	}
	var out uint64
	for i := 0; i < 64; i++ {
		if v[i] > 0 {
			out |= 1 << uint(i)
		}
	}
	return out
}

// Hamming is the number of differing bits.
func Hamming(a, b uint64) int { return bits.OnesCount64(a ^ b) }

// NearDuplicate: simhash distance threshold for "the same post". A repost with an emoji and a
// hashtag line differs in 8-9 bits, two different announcements from one template in ~24.
const NearDuplicate = 12

var (
	// the post STARTS with results / winners (an emoji or a bullet before it is fine); «results» as a whole word
	// only («Results-driven accelerator» is not a report)
	reResultsHead = regexp.MustCompile(`^[^\p{L}\p{N}]*(итог|результат|победител|жеңімпаз|нәтижелер|лауреат|призёр|призер|winners?([^\p{L}-]|$)|results([^\p{L}-]|$)|списки? (допущ|участник))`)
	// the same post still opens something: a registration, a call, a next round, a new intake
	reRegOpen = regexp.MustCompile(`регистрац|тіркел|заявк|анкет|приём работ|прием работ|набор|өтініш|өтінім|қабылдау|қатысу|байқау жариял|(конкурс|набор) объяв|объявля\p{L}* (конкурс|набор)|второй тур|следующ\p{L}* (этап|тур|набор|конкурс)|лучшие.{0,40}стипенд|открыт|ашық|apply|application|registration|deadline|дедлайн|call (is )?(now )?open|open call|submit|sign.?up|next (hackathon|round|call|edition|intake)`)
)

// ResultsPost: the post starts with results or winners and opens nothing (no registration, call,
// next round or new intake): a report, not an opportunity.
func ResultsPost(text string) bool {
	return reResultsHead.MatchString(strings.ToLower(text)) && !reRegOpen.MatchString(strings.ToLower(text))
}

// ---------- near-duplicate titles ----------

// titleNoise are the kind words and filler a title adds around the name of an opportunity: two
// channels call the same event «KIMEP AI Challenge гранты» and «KIMEP AI Challenge 2026».
var titleNoise = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`грант гранты гранта грантов гранттар гранттары гранттық grant grants
		стипендия стипендии стипендий шәкіртақы шәкіртақысы scholarship scholarships fellowship fellowships
		конкурс конкурса конкурсы байқау байқауы байқауына contest competition
		программа программы бағдарлама бағдарламасы program programme
		для на в во по и с к от из үшін және мен пен бен арналған the of for and in on at to a an
		студентов студенттерге студенттер студенттерге студенттік students student
		жылғы года год 2025 2026 2027 2028 2029 2030
		онлайн online открыт открыта открыты ашық набор қабылдау registration open call new жаңа`) {
		titleNoise[w] = true
	}
}

// titleTokens are the distinctive words of a set of titles (kk, ru): normalized, kind words,
// filler and bare numbers dropped.
func titleTokens(titles ...string) map[string]bool {
	out := map[string]bool{}
	for _, t := range titles {
		for _, w := range strings.Fields(NormTitle(t)) {
			if titleNoise[w] || isDigits(w) {
				continue
			}
			out[w] = true
		}
	}
	return out
}

func isDigits(s string) bool {
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return s != ""
}

// SimilarTitles: two items with the same deadline are one opportunity when their distinctive
// title words nearly coincide (at least two shared, one of them not the organizer's name, the
// smaller set at least 80% inside the other) and their organizers do not contradict (one is empty, or they share a word).
// «KIMEP AI Challenge гранты» / «KIMEP AI Challenge 2026» are one; «KIMEP AI Challenge» /
// «KIMEP Business Challenge» or «Chevening» / «Fulbright» are not.
func SimilarTitles(a, b []string, orgA, orgB string) bool {
	ta, tb := titleTokens(a...), titleTokens(b...)
	if len(ta) == 0 || len(tb) == 0 {
		return false
	}
	oa, ob := titleTokens(orgA), titleTokens(orgB)
	// the organizer's own name in both titles («Astana Hub грант» / «Astana Hub акселераторы») does
	// not make them one: at least one shared word must be something else
	shared, own := 0, false
	for w := range ta {
		if tb[w] {
			shared++
			own = own || (!oa[w] && !ob[w])
		}
	}
	if shared < 2 || !own || float64(shared) < 0.8*float64(min(len(ta), len(tb))) {
		return false
	}
	if len(oa) == 0 || len(ob) == 0 {
		// no organizer to confirm it: three shared words, or the very same words
		return shared >= 3 || (shared == len(ta) && shared == len(tb))
	}
	for w := range oa {
		if ob[w] {
			return true
		}
	}
	return false
}
