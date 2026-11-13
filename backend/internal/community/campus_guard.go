package community

import (
	"context"
	"regexp"
	"strings"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
)

// ---------- verified-student gate ----------

// Verifier answers «is this account a verified student?» for the campus feed's writes (post,
// answer, vote, poll vote, best answer). Verification itself lives elsewhere (the
// studentVerified flag of the verification branch); this package only asks.
type Verifier interface {
	IsVerified(ctx context.Context, userID int64) (bool, error)
}

// VerifierFunc adapts a function to Verifier.
type VerifierFunc func(ctx context.Context, userID int64) (bool, error)

func (f VerifierFunc) IsVerified(ctx context.Context, userID int64) (bool, error) {
	return f(ctx, userID)
}

// CampusVerifier is the real check, wired at start-up (internal/server glue). While it is nil every
// account counts as unverified, so with CAMPUS_REQUIRE_VERIFIED=true (the default) nobody can
// write; CAMPUS_REQUIRE_VERIFIED=false (dev, tests, a pilot) lets every member write.
var CampusVerifier Verifier

// campusVerified is the single gate every campus write goes through.
func campusVerified(ctx context.Context, userID int64) (bool, error) {
	if !config.Bool("CAMPUS_REQUIRE_VERIFIED", true) {
		return true, nil
	}
	if CampusVerifier == nil {
		return false, nil
	}
	return CampusVerifier.IsVerified(ctx, userID)
}

// ---------- text filter ----------

// Latin letters that look like Cyrillic ones, so «xуй» or «cука» do not slip through.
var lookalike = strings.NewReplacer("a", "а", "e", "е", "o", "о", "p", "р", "c", "с", "x", "х", "y", "у", "k", "к", "m", "м", "t", "т", "h", "н", "b", "в", "ё", "е")

// Keep these three lists equal to frontend/src/lib/campusfeed.ts (INSIDE, STARTS, WORDS).
// Roots that make a word obscene wherever they appear inside it (Russian mat).
var profaneInside = []string{"хуй", "хуя", "пизд", "еблан", "ебло", "заеб", "наеб", "выеб", "уеб", "бляд", "блят", "мудак", "мудил", "пидор", "пидар", "гандон", "залуп", "шлюх"}

// Short words that are obscene only as a whole word («бля», not «бляха»; «сука», not «сукно»).
var profaneWord = map[string]bool{"бля": true, "сука": true, "суки": true, "суку": true, "сукой": true, "амың": true}

// Word starts that are obscene (Kazakh and Russian), where a root search would hit innocent words
// («есік» has «сік» inside).
var profaneStart = []string{"хуе", "нахуе", "охуе", "ахуе", "ебан", "ебат", "ебал", "ебуч", "сучк", "сучар", "қотақ", "қотағ", "сігей", "сігем", "сікті", "сіктір", "сікей", "амыңа", "амыңды", "көтіңе", "көтіңді"}

var wordRe = regexp.MustCompile(`[\p{L}]+`)

// HasProfanity reports a Kazakh or Russian obscenity. It is deliberately small and strict: a
// match blocks publishing with a clear message; anything subtler is the moderators' job.
func HasProfanity(s string) bool {
	low := lookalike.Replace(strings.ToLower(s))
	for _, w := range wordRe.FindAllString(low, -1) {
		if profaneWord[w] {
			return true
		}
		for _, root := range profaneInside {
			if strings.Contains(w, root) {
				return true
			}
		}
		for _, p := range profaneStart {
			if strings.HasPrefix(w, p) {
				return true
			}
		}
	}
	return false
}

// campusTextProblem is the campus rule for free text: no obscenity, and no phone, @handle,
// e-mail or link (no DMs, no doxxing, no ads). It returns the error code or "".
func campusTextProblem(s string) string {
	if HasProfanity(s) {
		return "profanity"
	}
	if HasContact(s) {
		return "has_contact"
	}
	return ""
}
