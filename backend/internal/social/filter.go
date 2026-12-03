package social

import (
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/community"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/feedback"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/wabot"
)

// Flagged reports text a moderator must see before it is public: an obscenity (the campus list, the WhatsApp
// bot's lexicon with its disguise folding) or a threat (the anonymous-feedback detector). It never rejects: the
// post or comment is stored as pending.
func Flagged(text string) bool {
	return community.HasProfanity(text) || wabot.Profane(text) || feedback.Detect(text) != ""
}

// cleanText trims, normalises line ends, drops control characters and collapses runs of blank lines. ok is false
// when the result is outside min..max runes.
func cleanText(s string, min, max int) (string, bool) {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	var b strings.Builder
	for _, r := range s {
		if r == '\n' || r == '\t' || !unicode.IsControl(r) {
			b.WriteRune(r)
		}
	}
	lines := strings.Split(b.String(), "\n")
	out := make([]string, 0, len(lines))
	blank := 0
	for _, l := range lines {
		l = strings.TrimRight(l, " \t")
		if strings.TrimSpace(l) == "" {
			blank++
			if blank > 1 {
				continue
			}
		} else {
			blank = 0
		}
		out = append(out, l)
	}
	s = strings.TrimSpace(strings.Join(out, "\n"))
	n := utf8.RuneCountInString(s)
	return s, n >= min && n <= max
}

// cleanLink accepts an absolute http(s) URL whose normalized form is at most 500 bytes; "" stays "".
func cleanLink(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", true
	}
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 500 || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return "", false
	}
	// u.String() percent-encodes non-ASCII (Cyrillic ~3x); the DB check is on the stored, normalized form
	norm := u.String()
	if len(norm) > 500 {
		return "", false
	}
	return norm, true
}

// domainOf is the host of a link without "www.".
func domainOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n]))
	}
	return s
}
