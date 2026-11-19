package feeds

import (
	"regexp"
	"strings"
	"unicode"
)

// ---------- who can apply: is Kazakhstan in? ----------
// The site is for students in Kazakhstan. The model used to write «Қазақстандық студенттер де
// қатыса алады» for a Commonwealth-only scholarship (Kazakhstan is not in the Commonwealth), and
// such items were published. Two deterministic guards on top of the model's kz_eligible answer:
// an eligibility that restricts citizenship to a group without Kazakhstan makes the item not
// relevant, and a summary sentence that claims Kazakhstani eligibility the post never states is
// dropped.

// KZEligibility values the model may return.
var KZEligibility = []string{"yes", "no", "unknown"}

var (
	// a citizenship / region restriction that leaves Kazakhstan out
	reExcludesKZ = regexp.MustCompile(`commonwealth|(^|[^\p{L}])africa([^\p{L}]|$)|(^|[^\p{L}])african (citizens?|nationals?|countries|students|youth)|африк|latin america|латинск\p{L}* америк|caribbean|карибск|pacific island|` +
		`(^|[^\p{L}])(u\.\s?s\.|us|usa|u\.s\.a\.|american|uk|british|eu|eea|european union|canadian|australian|new zealand|indian|nigerian|pakistani)\s+(citizens?|nationals?|residents?|students only|permanent residents?)|` +
		`citizens? (or permanent residents? )?of (the )?(united states|usa|united kingdom|uk|eu|european union|canada|australia|new zealand|india|nigeria|pakistan)|green card|` +
		`граждан\p{L}* (сша|ес|евросоюза|великобритании|канады|австралии|индии)([^\p{L}]|$)`)
	// Kazakhstan, the region, the CIS, Asia, everyone or international students named
	kzNamed = `kazakh|qazaq|казах|қазақ|(^|[^\p{L}])(рк|kz|cis|снг|тмд)([^\p{L}]|$)|central asia|центральн\p{L}* ази|орталық ази|` +
		`independent states|независимых государств|тәуелсіз мемлекеттер|(^|[^\p{L}])asia|(^|[^\p{L}])ази[яиюй]|` +
		`(^|[^\p{L}])(all countries|any country|any nationality|all nationalities|all over the world|worldwide|open to (all|everyone))|` +
		`(^|[^\p{L}])(все\p{L}* стран|любой стран|любых стран|барлық ел|кез келген ел)|` +
		`(^|[^\p{L}])(international (students|applicants)|международн\p{L}* (студент|абитуриент)|иностранн\p{L}* (студент|граждан)|шетелдік)`
	// a restriction word negated right before it: «Non-US citizens», «кроме граждан США»
	reNegated = regexp.MustCompile(`(non|except|excluding|other than|кроме|за исключением|помимо)[\s\-–]*$`)
	// … unless the same text names Kazakhstan, Central Asia, the CIS, Asia, everyone, other
	// countries or international students
	reIncludesKZ = regexp.MustCompile(kzNamed + `|other (countries|nationalities|regions)|других (стран|регионов)|developing countries|развивающ`)
	// a summary sentence that says Kazakhstani students / citizens can take part: Kazakhstan, a
	// person word and an "may apply" word in one sentence
	reKZWord     = regexp.MustCompile(`қазақстан|казахстан|kazakhstan|(^|[^\p{L}])(рк|қр)([^\p{L}]|$)`)
	reKZPerson   = regexp.MustCompile(`студент|азамат|жастар|граждан|молодеж|молодёж|student|citizen|applicant|participant|участник|үміткер|қатысушы`)
	reKZMayApply = regexp.MustCompile(`қатыса|өтінім|бере алады|тапсыра алады|может|могут|вправе|подать|подавать|участвовать|can apply|may apply|can participate|eligible|are welcome`)
	// what the post may say to back such a claim: Kazakhstan / the region named, or open to everyone
	reKZBacking = regexp.MustCompile(kzNamed + `|(^|[^\p{L}])(\.kz)`)
)

// ExcludesKZ reports whether an eligibility text restricts applicants to a group that leaves
// Kazakhstan out (Commonwealth countries, Africa, US / EU citizens …) without naming Kazakhstan,
// Central Asia, the CIS, Asia, other countries or international students anywhere in it. A
// negated restriction («Non-US citizens», «кроме граждан США») does not count.
func ExcludesKZ(eligibility ...string) bool {
	t := strings.ToLower(strings.Join(eligibility, " \n "))
	if reIncludesKZ.MatchString(t) {
		return false
	}
	for _, m := range reExcludesKZ.FindAllStringIndex(t, -1) {
		before := t[:m[0]]
		// the match may start with the separator before the word («-us citizens»)
		for _, r := range t[m[0]:m[1]] {
			if unicode.IsLetter(r) {
				break
			}
			before += string(r)
		}
		if !reNegated.MatchString(before) {
			return true
		}
	}
	return false
}

// kzClaim: a sentence says students / citizens of Kazakhstan may apply.
func kzClaim(sentence string) bool {
	t := strings.ToLower(sentence)
	return reKZWord.MatchString(t) && reKZPerson.MatchString(t) && reKZMayApply.MatchString(t)
}

// dropKZClaims removes the sentences of a summary that claim Kazakhstani eligibility; the
// second result tells whether something was removed. A summary made only of such a claim is
// kept as it is (the caller lowers the confidence instead).
func dropKZClaims(s string) (string, bool) {
	var keep []string
	cut := false
	for _, sent := range sentences(s) {
		if kzClaim(sent) {
			cut = true
			continue
		}
		keep = append(keep, sent)
	}
	if !cut || len(keep) == 0 {
		return s, cut
	}
	return strings.Join(keep, " "), true
}

// sentences splits a plain text after . ! ? … followed by a space.
func sentences(s string) []string {
	var out []string
	rs := []rune(s)
	start := 0
	for i, r := range rs {
		if (r == '.' || r == '!' || r == '?' || r == '…') && (i+1 == len(rs) || rs[i+1] == ' ') {
			if t := strings.TrimSpace(string(rs[start : i+1])); t != "" {
				out = append(out, t)
			}
			start = i + 1
		}
	}
	if t := strings.TrimSpace(string(rs[start:])); t != "" {
		out = append(out, t)
	}
	return out
}

// ---------- organizer lists ----------

// a Russian «и» / Kazakh «және» joining two Latin-script names: «Foundry и hackathon.kz».
// Cyrillic names keep theirs («Министерство науки и высшего образования»).
var reOrgJoiner = regexp.MustCompile(`([\p{Latin}\d.)»"])\s+(?:и|және)\s+([\p{Latin}\d«"])`)

// NormOrganizer makes an organizer list language-neutral: names joined by ", ", never by a
// Russian or Kazakh conjunction (the same string is shown in both languages).
func NormOrganizer(s string) string {
	for {
		n := reOrgJoiner.ReplaceAllString(s, "$1, $2")
		if n == s {
			return s
		}
		s = n
	}
}
