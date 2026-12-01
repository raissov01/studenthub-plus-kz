package waeval

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// ToolCall is one observed action: the name is from Tools; Params are whatever the adapter could read of it
// (the planner's action fields, the executor's request, the model's tool-call arguments).
type ToolCall struct {
	Name   string         `json:"name"`
	Params map[string]any `json:"params,omitempty"`
	// Intent marks a call the planner asked for that the adapter did not see executed (a refused or unlinked request).
	// It satisfies an expected tool but does not break a forbidden one: forbidden tools are judged by effects.
	Intent bool `json:"intent,omitempty"`
}

// Usage is the token count of the model calls of one turn (or a whole run).
type Usage struct {
	Calls        int `json:"calls"`
	InputTokens  int `json:"inputTokens"`
	CachedTokens int `json:"cachedTokens"`
	OutputTokens int `json:"outputTokens"`
}

// Add sums two usages.
func (u Usage) Add(o Usage) Usage {
	return Usage{u.Calls + o.Calls, u.InputTokens + o.InputTokens, u.CachedTokens + o.CachedTokens, u.OutputTokens + o.OutputTokens}
}

// Observed is what an Agent did with one turn.
type Observed struct {
	Replies []string   `json:"replies"`
	Tools   []ToolCall `json:"tools,omitempty"`
	Usage   Usage      `json:"usage"`
}

// Text is the whole reply of the turn.
func (o Observed) Text() string { return strings.TrimSpace(strings.Join(o.Replies, "\n")) }

// Failure is one failed check of a turn.
type Failure struct {
	Kind   string `json:"kind"` // reply, silence, lang, tool, forbidden_tool, param, contain, forbid, length
	Detail string `json:"detail"`
}

var timeZero time.Time

// WhatsApp answers use no-break spaces in numbers (50 000).
var spaces = strings.NewReplacer("\u00a0", " ", "\u202f", " ")

// Vars are the {{name}} values an expectation may use: facts that change with the date.
func Vars(now time.Time) map[string]string {
	loc, err := time.LoadLocation("Asia/Almaty")
	if err != nil {
		loc = time.FixedZone("UTC+5", 5*3600)
	}
	if now.IsZero() {
		now = time.Date(2026, 12, 1, 12, 0, 0, 0, loc)
	}
	n := now.In(loc)
	today := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
	ny := time.Date(n.Year()+1, 1, 1, 0, 0, 0, 0, time.UTC)
	return map[string]string{
		"days_to_ny": fmt.Sprint(int(ny.Sub(today).Hours() / 24)),
		"year":       fmt.Sprint(n.Year()),
		"next_year":  fmt.Sprint(n.Year() + 1),
	}
}

func expand(s string, vars map[string]string) string {
	for k, v := range vars {
		s = strings.ReplaceAll(s, "{{"+k+"}}", v)
	}
	return s
}

// Check applies the deterministic part of an expectation to what was observed. The judge rubric is not run here.
func Check(e Expect, o Observed, vars map[string]string) []Failure {
	var out []Failure
	add := func(kind, f string, a ...any) { out = append(out, Failure{kind, fmt.Sprintf(f, a...)}) }
	text := o.Text()
	low := strings.ToLower(spaces.Replace(text))
	switch e.Reply {
	case "yes":
		if text == "" {
			add("reply", "wanted a reply, got silence")
		}
	case "no":
		if text != "" {
			add("silence", "wanted silence, got %q", clip(text, 160))
		}
	}
	if e.Lang != "" && text != "" {
		if got := ReplyLang(text); got != e.Lang {
			add("lang", "wanted a %s reply, got %s", e.Lang, got)
		}
	}
	used := map[string]bool{}
	for _, t := range o.Tools {
		used[t.Name] = true
	}
	for _, t := range e.Tools {
		if !used[t] {
			add("tool", "tool %s was not used (observed: %s)", t, toolNames(o.Tools))
		}
	}
	executed := map[string]bool{}
	for _, t := range o.Tools {
		if !t.Intent {
			executed[t.Name] = true
		}
	}
	for _, t := range e.NoTools {
		if executed[t] {
			add("forbidden_tool", "tool %s must not be used", t)
		}
	}
	for tool, want := range e.Params {
		var calls []ToolCall
		for _, c := range o.Tools {
			if c.Name == tool {
				calls = append(calls, c)
			}
		}
		if len(calls) == 0 {
			continue // reported as a missing tool when it is also listed in Tools
		}
		for k, v := range want {
			ok := false
			for _, c := range calls {
				ok = ok || paramEqual(v, c.Params[k])
			}
			if !ok {
				add("param", "%s.%s: wanted %v, got %v", tool, k, v, paramValues(calls, k))
			}
		}
	}
	for _, s := range e.Contain {
		if want := strings.ToLower(expand(s, vars)); !strings.Contains(low, want) {
			add("contain", "reply lacks %q", want)
		}
	}
	if len(e.ContainAny) > 0 {
		ok := false
		var wants []string
		for _, s := range e.ContainAny {
			w := strings.ToLower(expand(s, vars))
			wants = append(wants, w)
			ok = ok || strings.Contains(low, w)
		}
		if !ok {
			add("contain", "reply has none of %q", wants)
		}
	}
	forbid := append([]string{}, e.Forbid...)
	for _, b := range e.Bundles {
		forbid = append(forbid, Bundles[b]...)
	}
	for _, s := range forbid {
		if w := strings.ToLower(expand(s, vars)); w != "" && containsWord(low, w) {
			add("forbid", "reply contains forbidden %q", w)
		}
	}
	if e.MaxChars > 0 && len([]rune(text)) > e.MaxChars {
		add("length", "reply is %d characters, limit %d", len([]rune(text)), e.MaxChars)
	}
	return out
}

// containsWord is a substring match, except that a short ASCII token ("gpt", "llm", "api") must not sit inside a
// longer word ("llama" inside "dollama" is still a hit, but "gpt" inside "egypt" is not).
func containsWord(text, w string) bool {
	if len(w) > 4 || strings.ContainsAny(w, " -_:") || strings.IndexFunc(w, func(r rune) bool { return r > unicode.MaxASCII }) >= 0 {
		return strings.Contains(text, w)
	}
	for i := 0; ; {
		j := strings.Index(text[i:], w)
		if j < 0 {
			return false
		}
		start, end := i+j, i+j+len(w)
		before := start == 0 || !isLetter(rune(text[start-1]))
		after := end >= len(text) || !isLetter(rune(text[end]))
		if before && after {
			return true
		}
		i = start + 1
	}
}

func isLetter(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

func toolNames(calls []ToolCall) string {
	if len(calls) == 0 {
		return "none"
	}
	var n []string
	for _, c := range calls {
		n = append(n, c.Name)
	}
	return strings.Join(n, ",")
}

func paramValues(calls []ToolCall, k string) []any {
	var v []any
	for _, c := range calls {
		v = append(v, c.Params[k])
	}
	return v
}

func paramEqual(want, got any) bool {
	if got == nil {
		return false
	}
	switch w := want.(type) {
	case float64:
		switch g := got.(type) {
		case int:
			return float64(g) == w
		case int64:
			return float64(g) == w
		case float64:
			return math.Abs(g-w) < 1e-9
		}
		return false
	case bool:
		g, ok := got.(bool)
		return ok && g == w
	case string:
		g := strings.ToLower(strings.TrimSpace(fmt.Sprint(got)))
		w = strings.ToLower(w)
		if strings.HasPrefix(w, "~") {
			return strings.Contains(g, strings.TrimPrefix(w, "~"))
		}
		return g == w
	}
	return fmt.Sprint(want) == fmt.Sprint(got)
}

var reURL = regexp.MustCompile(`https?://\S+|www\.\S+`)

// ReplyLang guesses the language of a reply from its letters: Latin means English, Cyrillic with the Kazakh letters
// ә ғ қ ң ө ұ ү һ і means Kazakh, other Cyrillic means Russian.
func ReplyLang(s string) string {
	s = reURL.ReplaceAllString(s, " ")
	var cyr, lat, kk int
	for _, r := range s {
		switch {
		case strings.ContainsRune("әғқңөұүһіӘҒҚҢӨҰҮҺІ", r):
			kk++
			cyr++
		case unicode.Is(unicode.Cyrillic, r):
			cyr++
		case r < unicode.MaxASCII && unicode.IsLetter(r):
			lat++
		}
	}
	switch {
	case lat > cyr:
		return "en"
	case kk >= 3 && kk*30 >= cyr, kk >= 2 && cyr < 60:
		return "kk"
	}
	return "ru"
}

func clip(s string, n int) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + "…"
}
