package chat

import (
	"errors"
	"regexp"
	"strings"
)

// ErrBlankTurn: the turn has no user text. The model is never asked (the provider answers 400 to a conversation that is
// empty or ends with the assistant); the caller decides what to say instead.
var ErrBlankTurn = errors.New("chat: blank user turn")

// silenceTrim is what may surround the marker when the model writes it as text: spaces, code fences, quotes, emphasis
// and sentence punctuation. Brackets are taken off only as a matching pair (below), so «no_reply()» keeps its call.
const silenceTrim = " \t\r\n`'\"«»“”„‘’*_.,!?:;…"

var (
	reSilenceCall    = regexp.MustCompile(`(?s)^no[ _-]?reply(?:\s*\(\s*(?:\{.*\})?\s*\)|\s+\{.*\})?$`)
	reSilenceFlatten = regexp.MustCompile(`(?s)^called tool no_?reply(?: with \{.*\})?$`)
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
