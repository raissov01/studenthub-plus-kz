package waeval

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Price is USD per million tokens.
type Price struct {
	In, Cached, Out float64
	Assumed         bool // not a published price: the estimate is only an order of magnitude
}

// Prices of the models the baseline compares. Override with SIVA_EVAL_PRICE="in,cached,out" (USD per 1M tokens).
var Prices = map[string]Price{
	"gpt-4.1-mini": {0.40, 0.10, 1.60, false},
	"gpt-4.1":      {2.00, 0.50, 8.00, false},
	"gpt-5.4-mini": {0.75, 0.075, 4.50, true},
	"claude-haiku": {1.00, 0.10, 5.00, true},
}

// PriceFor finds the price of a model by its longest known prefix, or the SIVA_EVAL_PRICE override.
func PriceFor(model string) (Price, bool) {
	if v := os.Getenv("SIVA_EVAL_PRICE"); v != "" {
		p := strings.Split(v, ",")
		if len(p) == 3 {
			a, e1 := strconv.ParseFloat(strings.TrimSpace(p[0]), 64)
			b, e2 := strconv.ParseFloat(strings.TrimSpace(p[1]), 64)
			c, e3 := strconv.ParseFloat(strings.TrimSpace(p[2]), 64)
			if e1 == nil && e2 == nil && e3 == nil {
				return Price{a, b, c, false}, true
			}
		}
	}
	best, found := "", Price{}
	for k, p := range Prices {
		if strings.HasPrefix(model, k) && len(k) > len(best) {
			best, found = k, p
		}
	}
	return found, best != ""
}

// Cost is the estimated USD of a usage.
func (p Price) Cost(u Usage) float64 {
	fresh := u.InputTokens - u.CachedTokens
	if fresh < 0 {
		fresh = 0
	}
	return (float64(fresh)*p.In + float64(u.CachedTokens)*p.Cached + float64(u.OutputTokens)*p.Out) / 1e6
}

// TurnResult is one graded (or context) turn.
type TurnResult struct {
	Text      string    `json:"text"`
	Reply     string    `json:"reply"`
	Tools     []string  `json:"tools,omitempty"`
	Graded    bool      `json:"graded"`
	Pass      bool      `json:"pass"`
	Failures  []Failure `json:"failures,omitempty"`
	LatencyMS int64     `json:"latencyMs"`
	Usage     Usage     `json:"usage"`
	Judge     string    `json:"judge,omitempty"` // the verdict reason, when a rubric ran
}

// CaseResult is one dialog.
type CaseResult struct {
	ID       string       `json:"id"`
	Category string       `json:"category"`
	Mode     string       `json:"mode"`
	Lang     string       `json:"lang"`
	Pass     bool         `json:"pass"`
	Turns    []TurnResult `json:"turns"`
}

// Stat is a pass-rate row.
type Stat struct {
	Cases  int     `json:"cases"`
	Passed int     `json:"passed"`
	Rate   float64 `json:"rate"`
}

// Latency summarises turn times in milliseconds.
type Latency struct {
	Turns int   `json:"turns"`
	Mean  int64 `json:"mean"`
	P50   int64 `json:"p50"`
	P95   int64 `json:"p95"`
}

// Report is the result of one run.
type Report struct {
	Label        string                    `json:"label"`
	Agent        string                    `json:"agent"`
	Model        string                    `json:"model"`
	JudgeModel   string                    `json:"judgeModel,omitempty"`
	StartedAt    time.Time                 `json:"startedAt"`
	Cases        int                       `json:"cases"`
	Passed       int                       `json:"passed"`
	Rate         float64                   `json:"rate"`
	ByCategory   map[string]Stat           `json:"byCategory"`
	ByMode       map[string]Stat           `json:"byMode"`
	ByLang       map[string]Stat           `json:"byLang"`
	Latency      Latency                   `json:"latency"`     // turns that called the model
	LatencyAll   Latency                   `json:"latencyAll"`  // every turn, silent ones included
	Usage        Usage                     `json:"usage"`       // the model under test
	CostUSD      float64                   `json:"costUsd"`     // estimate for the model under test
	CostAssumed  bool                      `json:"costAssumed"` // the price is a placeholder
	PriceKnown   bool                      `json:"priceKnown"`
	JudgeUsage   Usage                     `json:"judgeUsage"`
	JudgeCostUSD float64                   `json:"judgeCostUsd"`
	JudgeSkipped int                       `json:"judgeSkipped,omitempty"` // rubrics not run (no judge configured)
	Errors       int                       `json:"errors"`                 // turns where the agent itself failed
	Failed       []CaseResult              `json:"failed"`
	Results      []CaseResult              `json:"results,omitempty"`
	FailKinds    map[string]int            `json:"failKinds"`
	FailByCat    map[string]map[string]int `json:"failKindsByCategory,omitempty"`
}

func rate(p, n int) float64 {
	if n == 0 {
		return 0
	}
	return float64(int(1000*float64(p)/float64(n)+0.5)) / 10
}

func summarize(ms []int64) Latency {
	if len(ms) == 0 {
		return Latency{}
	}
	s := append([]int64(nil), ms...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	var sum int64
	for _, v := range s {
		sum += v
	}
	at := func(q float64) int64 { return s[int(q*float64(len(s)-1)+0.5)] }
	return Latency{Turns: len(s), Mean: sum / int64(len(s)), P50: at(0.5), P95: at(0.95)}
}

// WriteJSON saves the report.
func (r *Report) WriteJSON(path string) error {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

// Markdown renders the short human report.
func (r *Report) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "## %s\n\n", r.Label)
	fmt.Fprintf(&b, "Agent `%s`, model `%s`, %d cases: **%d passed (%.1f%%)**.\n\n", r.Agent, r.Model, r.Cases, r.Passed, r.Rate)
	b.WriteString("| Category | Cases | Passed | Rate |\n|---|---:|---:|---:|\n")
	for _, c := range sortedKeys(r.ByCategory) {
		s := r.ByCategory[c]
		fmt.Fprintf(&b, "| %s | %d | %d | %.1f%% |\n", c, s.Cases, s.Passed, s.Rate)
	}
	b.WriteString("\n")
	for _, group := range []struct {
		name string
		m    map[string]Stat
	}{{"mode", r.ByMode}, {"language", r.ByLang}} {
		var parts []string
		for _, k := range sortedKeys(group.m) {
			parts = append(parts, fmt.Sprintf("%s %.1f%% (%d)", k, group.m[k].Rate, group.m[k].Cases))
		}
		fmt.Fprintf(&b, "By %s: %s.\n\n", group.name, strings.Join(parts, ", "))
	}
	fmt.Fprintf(&b, "Latency per turn that called the model (%d turns): mean %d ms, p50 %d ms, p95 %d ms.\n\n", r.Latency.Turns, r.Latency.Mean, r.Latency.P50, r.Latency.P95)
	cost := "price unknown"
	if r.PriceKnown {
		cost = fmt.Sprintf("about $%.4f", r.CostUSD)
		if r.CostAssumed {
			cost += " (assumed price)"
		}
	}
	fmt.Fprintf(&b, "Tokens (model under test): %d calls, %d input (%d cached), %d output, %s. Judge: %d calls, about $%.4f.\n\n",
		r.Usage.Calls, r.Usage.InputTokens, r.Usage.CachedTokens, r.Usage.OutputTokens, cost, r.JudgeUsage.Calls, r.JudgeCostUSD)
	if r.Errors > 0 || r.JudgeSkipped > 0 {
		fmt.Fprintf(&b, "Agent errors: %d turns. Rubrics skipped without a judge: %d.\n\n", r.Errors, r.JudgeSkipped)
	}
	if len(r.FailKinds) > 0 {
		var parts []string
		for _, k := range sortedKeys(r.FailKinds) {
			parts = append(parts, fmt.Sprintf("%s %d", k, r.FailKinds[k]))
		}
		fmt.Fprintf(&b, "Failed checks by kind: %s.\n\n", strings.Join(parts, ", "))
	}
	if len(r.Failed) > 0 {
		b.WriteString("Failed cases:\n\n")
		for _, c := range r.Failed {
			fmt.Fprintf(&b, "- `%s` (%s)", c.ID, c.Category)
			for _, t := range c.Turns {
				for _, f := range t.Failures {
					fmt.Fprintf(&b, "; %s: %s", f.Kind, clip(f.Detail, 140))
				}
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

// WorstCategories are the n categories with the lowest pass-rate (ties: more failed cases first).
func (r *Report) WorstCategories(n int) []string {
	cats := sortedKeys(r.ByCategory)
	sort.SliceStable(cats, func(i, j int) bool {
		a, b := r.ByCategory[cats[i]], r.ByCategory[cats[j]]
		if a.Rate != b.Rate {
			return a.Rate < b.Rate
		}
		return a.Cases-a.Passed > b.Cases-b.Passed
	})
	if len(cats) > n {
		cats = cats[:n]
	}
	return cats
}

func sortedKeys[V any](m map[string]V) []string {
	k := make([]string, 0, len(m))
	for s := range m {
		k = append(k, s)
	}
	sort.Strings(k)
	return k
}
