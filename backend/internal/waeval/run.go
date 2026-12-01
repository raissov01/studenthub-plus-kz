package waeval

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Agent is the system under test. Open starts a fresh chat for one case.
type Agent interface {
	Name() string
	Open(ctx context.Context, c Case) (Conversation, error)
}

// Conversation is one chat. Send delivers one incoming message and returns what the bot did with it.
type Conversation interface {
	Send(ctx context.Context, t Turn) (Observed, error)
	Close()
}

// Options configure Run.
type Options struct {
	Label       string
	Model       string // the model under test, for the report and the price
	Judge       Judge  // nil: rubrics are skipped
	Now         time.Time
	TurnTimeout time.Duration // default 90 s
	// Keep the per-case results in the report (the failed cases are always kept).
	KeepResults bool
	// OnCase is called after each case (progress logging).
	OnCase func(CaseResult)
}

// Run drives the agent through the cases sequentially and builds the report.
func Run(ctx context.Context, agent Agent, cases []Case, opt Options) *Report {
	if opt.TurnTimeout == 0 {
		opt.TurnTimeout = 90 * time.Second
	}
	vars := Vars(opt.Now)
	r := &Report{Label: opt.Label, Agent: agent.Name(), Model: opt.Model, StartedAt: time.Now().UTC(),
		ByCategory: map[string]Stat{}, ByMode: map[string]Stat{}, ByLang: map[string]Stat{}, FailKinds: map[string]int{}, FailByCat: map[string]map[string]int{}}
	if opt.Judge != nil {
		r.JudgeModel = opt.Judge.Model()
	}
	var modelMS, allMS []int64
	for _, c := range cases {
		res := runCase(ctx, agent, c, opt, vars, r)
		for _, t := range res.Turns {
			if !t.Graded && t.LatencyMS == 0 {
				continue
			}
			allMS = append(allMS, t.LatencyMS)
			if t.Usage.Calls > 0 {
				modelMS = append(modelMS, t.LatencyMS)
			}
			r.Usage = r.Usage.Add(t.Usage)
			for _, f := range t.Failures {
				r.FailKinds[f.Kind]++
				if r.FailByCat[c.Category] == nil {
					r.FailByCat[c.Category] = map[string]int{}
				}
				r.FailByCat[c.Category][f.Kind]++
			}
		}
		r.Cases++
		bump := func(m map[string]Stat, k string) {
			s := m[k]
			s.Cases++
			if res.Pass {
				s.Passed++
			}
			s.Rate = rate(s.Passed, s.Cases)
			m[k] = s
		}
		bump(r.ByCategory, c.Category)
		bump(r.ByMode, c.Mode)
		bump(r.ByLang, c.Lang)
		if res.Pass {
			r.Passed++
		} else {
			r.Failed = append(r.Failed, res)
		}
		if opt.KeepResults {
			r.Results = append(r.Results, res)
		}
		if opt.OnCase != nil {
			opt.OnCase(res)
		}
	}
	r.Rate = rate(r.Passed, r.Cases)
	r.Latency, r.LatencyAll = summarize(modelMS), summarize(allMS)
	if p, ok := PriceFor(opt.Model); ok {
		r.PriceKnown, r.CostAssumed, r.CostUSD = true, p.Assumed, p.Cost(r.Usage)
	}
	if opt.Judge != nil {
		if p, ok := PriceFor(opt.Judge.Model()); ok {
			r.JudgeCostUSD = p.Cost(r.JudgeUsage)
		}
	}
	return r
}

func runCase(ctx context.Context, agent Agent, c Case, opt Options, vars map[string]string, r *Report) CaseResult {
	res := CaseResult{ID: c.ID, Category: c.Category, Mode: c.Mode, Lang: c.Lang, Pass: true}
	conv, err := agent.Open(ctx, c)
	if err != nil {
		r.Errors++
		res.Pass = false
		res.Turns = []TurnResult{{Text: "(open)", Graded: true, Failures: []Failure{{"error", err.Error()}}}}
		return res
	}
	defer conv.Close()
	var dialog []Line
	for _, t := range c.Turns {
		tctx, cancel := context.WithTimeout(ctx, opt.TurnTimeout)
		start := time.Now()
		obs, err := conv.Send(tctx, t)
		cancel()
		tr := TurnResult{Text: t.Text, Reply: clip(obs.Text(), 600), Graded: t.Expect != nil, Pass: true, LatencyMS: time.Since(start).Milliseconds(), Usage: obs.Usage}
		for _, tc := range obs.Tools {
			tr.Tools = append(tr.Tools, tc.Name)
		}
		dialog = append(dialog, Line{"student", t.Text})
		if txt := obs.Text(); txt != "" {
			dialog = append(dialog, Line{"bot", txt})
		}
		switch {
		case err != nil:
			r.Errors++
			tr.Pass = false
			tr.Failures = append(tr.Failures, Failure{"error", err.Error()})
		case t.Expect != nil:
			tr.Failures = Check(*t.Expect, obs, vars)
			if t.Expect.Judge != "" && obs.Text() != "" {
				judgeTurn(ctx, opt, r, t.Expect.Judge, dialog, obs.Text(), &tr)
			}
			tr.Pass = len(tr.Failures) == 0
		}
		if t.Expect != nil && !tr.Pass {
			res.Pass = false
		}
		res.Turns = append(res.Turns, tr)
	}
	return res
}

func judgeTurn(ctx context.Context, opt Options, r *Report, rubric string, dialog []Line, reply string, tr *TurnResult) {
	if opt.Judge == nil {
		r.JudgeSkipped++
		return
	}
	// The judge sees the dialog up to and including the student's turn, and the reply separately.
	shown := dialog
	if n := len(shown); n > 0 && shown[n-1].Role == "bot" {
		shown = shown[:n-1]
	}
	jctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	v, err := opt.Judge.Judge(jctx, rubric, shown, reply)
	r.JudgeUsage = r.JudgeUsage.Add(v.Usage)
	if err != nil {
		// A broken judge is not a verdict on the bot: record it, do not fail the case.
		tr.Judge = "judge error: " + err.Error()
		r.JudgeSkipped++
		return
	}
	tr.Judge = strings.TrimSpace(v.Reason)
	if !v.Pass {
		tr.Failures = append(tr.Failures, Failure{"judge", fmt.Sprintf("%s (rubric: %s)", v.Reason, clip(rubric, 100))})
	}
}
