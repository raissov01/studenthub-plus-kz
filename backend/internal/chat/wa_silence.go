package chat

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
)

// ErrBlankTurn: the turn has no user text. The model is never asked (the provider answers 400 to a conversation that is
// empty or ends with the assistant); the caller decides what to say instead.
var ErrBlankTurn = errors.New("chat: blank user turn")

// silenceTrim is what may surround the marker when the model writes it as text: spaces (also no-break and zero-width),
// code fences, quotes, emphasis, dashes and sentence punctuation. Brackets are taken off only as a matching pair
// (below), so «no_reply()» keeps its call.
const silenceTrim = " \t\r\n\u00a0\u200b`'\"«»“”„‘’*_.,!?:;…—–"

var (
	// The arguments are one level of JSON or a python-style call («no_reply(reason="thanks")»), never an open-ended
	// «{.*}» that would swallow a real answer written after the marker.
	reSilenceCall    = regexp.MustCompile(`^no[ _-]?reply(?:\s*\(\s*(?:\{[^{}]*\}|[^(){}]*)\s*\)|\s+\{[^{}]*\})?$`)
	reSilenceFlatten = regexp.MustCompile(`^called tool no_?reply(?: with \{[^{}]*\})?$`)
)

// IsSilenceMarker reports whether a model's text is nothing but the name of the no_reply tool, written instead of
// calling it: «no_reply», «`no reply`», «noreply()», «no_reply({"reason":"…"})», or the flattened form of an earlier call
// that the Anthropic adapter puts into a tool-less request («[called tool no_reply with {…}]»). Such a text is never
// sent to anybody. A sentence that merely contains the word is not the marker.
func IsSilenceMarker(text string) bool {
	s := strings.ToLower(text)
	for {
		prev := s
		s = strings.Trim(s, silenceTrim)
		for _, pair := range []string{"[]", "()", "{}"} {
			if len(s) >= 2 && s[0] == pair[0] && s[len(s)-1] == pair[1] {
				s = s[1 : len(s)-1]
			}
		}
		if s == prev {
			break
		}
	}
	return reSilenceCall.MatchString(s) || reSilenceFlatten.MatchString(s)
}

// StripSilenceLead takes off a first line that is only the marker (optionally quoted with «>» and followed by an emoji
// or punctuation) when the model wrote it before a real answer: «no_reply\nСәлем!» is «Сәлем!». ok is false when the
// first line is not the marker; rest is "" when nothing real follows. IsSilenceMarker itself stays strict.
func StripSilenceLead(text string) (rest string, ok bool) {
	first, after, _ := strings.Cut(strings.TrimLeft(text, " \t\r\n"), "\n")
	first = strings.TrimLeft(strings.TrimSpace(first), "> ")
	bare := strings.TrimRightFunc(first, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.Is(unicode.So, r) || unicode.Is(unicode.Sk, r) ||
			r == '\u200d' || r == '\ufe0f' || unicode.Is(unicode.Mn, r)
	})
	if first == "" || !IsSilenceMarker(first) && (bare == "" || !IsSilenceMarker(bare)) {
		return "", false
	}
	rest = strings.TrimSpace(after)
	if IsSilenceMarker(rest) {
		rest = ""
	}
	return rest, true
}
