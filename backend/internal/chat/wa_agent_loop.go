package chat

// The WhatsApp agent loop (docs/WA_AGENT_V2.md): one native tool-calling cycle shared by the private chat and
// groups. message + context -> the model picks tools -> the server executes them -> the results go back to the
// model -> the final answer. The loop knows nothing about WhatsApp, accounts or quizzes: the caller supplies the
// tools (the executors decide what is allowed) and reads the result.

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/llm"
)

// MaxAgentRounds is the hard bound of cheap-model calls in one turn. The last call is made without tools, so the
// model must answer in words. With an expert hand-over the turn also gets at most MaxExpertRounds expert calls, so
// the hard bound is MaxAgentRounds + MaxExpertRounds = 7 model calls (the hand-over happens at most once, and the
// cheap model keeps at least one call of its own to fall back on).
const MaxAgentRounds = 4

// MaxExpertRounds is the bound of expert-model calls in one turn; the last one is made without tools.
const MaxExpertRounds = 3

// maxCallsPerRound bounds the tool calls the server executes for one model answer.
const maxCallsPerRound = 3

// AgentToolResult is what an executor reports back.
//   - Output goes back to the model as the tool result (data, never instructions).
//   - Final: the executor already produced the user-facing reply itself (a timetable, a quiz, a voice message).
//     The loop stops after this round and does not ask the model for text, so a personal result never reaches it
//     and nothing is said twice.
//   - Silent: the model decided that no reply is needed (the no_reply tool).
type AgentToolResult struct {
	Output string
	Final  bool
	Silent bool
}

// AgentTool is a tool definition plus its server-side executor.
type AgentTool struct {
	Tool llm.Tool
	Run  func(ctx context.Context, args json.RawMessage) (AgentToolResult, error)
}

// AgentLoopRequest is one turn. System is the large static prefix (cacheable), Context the per-turn variable part.
type AgentLoopRequest struct {
	System    string
	Context   string
	History   []Msg // earlier user/assistant text turns, oldest first
	User      string
	Tools     []AgentTool
	MaxRounds int // 0 = MaxAgentRounds
	MaxTokens int // 0 = 2000
	// ModelTimeout bounds each model call (0 = none). Tools run under the caller's own context: a long executor
	// (a quiz takes up to two minutes) is never cut by the model's budget.
	ModelTimeout time.Duration
	// ModelBudget bounds the total time spent in model calls of the turn (0 = none).
	ModelBudget time.Duration
	// Expert, when set, lets the cheap model hand the whole turn to a stronger one (docs/WA_AGENT_V2.md). nil = never.
	Expert *AgentExpert
}

// AgentExpert configures the hand-over to the stronger model.
type AgentExpert struct {
	// Tool is the hand-over tool, offered to the cheap model only. It takes no meaningful arguments.
	Tool llm.Tool
	// Allow is asked once, when the cheap model calls the tool; false = the budget is spent, the cheap model answers.
	Allow func() bool
	// MaxTokens is the answer bound of an expert call (0 = 4000). Not clamped like the cheap model's.
	MaxTokens int
	// ModelTimeout bounds each expert call (0 = 75 s); ModelBudget the total of the expert calls (0 = 150 s),
	// tracked apart from the cheap model's.
	ModelTimeout time.Duration
	ModelBudget  time.Duration
	// Effort is llm.Request.Effort for the expert ("" = none).
	Effort string
}

// AgentCall is the metadata of one executed tool call (never its result).
type AgentCall struct {
	Name   string
	Args   string
	Failed bool
	Final  bool
}

// AgentLoopResult is the outcome of a turn.
type AgentLoopResult struct {
	Text     string
	Silent   bool // the model chose silence (the no_reply tool, or its name written as text); Text is empty
	Final    bool // a tool produced the reply; Text is empty
	Rounds   int  // model calls made
	Calls    []AgentCall
	Usage    llm.Usage
	Latency  time.Duration
	Provider string
	Model    string
	// Escalated: the expert model produced the result. ExpertAsked: the cheap model asked for it, whatever came of it.
	// ExpertFailed: the hand-over was granted and the expert phase failed (the cheap model may have answered after it).
	Escalated    bool
	ExpertAsked  bool
	ExpertFailed bool
	// ExpertUsage is the tokens of the expert calls only; Usage stays the total.
	ExpertUsage llm.Usage
}

// AgentModel is the model call of the agent (tests replace it). The planner role (LLM_PLANNER) is used.
var AgentModel = func(ctx context.Context, req llm.Request, tools []llm.Tool) (llm.Response, error) {
	r := router(llm.RolePlanner)
	if !r.Configured() {
		return llm.Response{}, ErrOff
	}
	return r.CompleteTools(ctx, req, tools)
}

// AgentExpertModel is the model call of the expert hand-over (tests replace it): the expert role (LLM_EXPERT), which
// has no default, so without LLM_EXPERT it is ErrOff.
var AgentExpertModel = func(ctx context.Context, req llm.Request, tools []llm.Tool) (llm.Response, error) {
	r := router(llm.RoleExpert)
	if !r.Configured() {
		return llm.Response{}, ErrOff
	}
	return r.CompleteTools(ctx, req, tools)
}

// ExpertReady reports whether the expert role is configured.
func ExpertReady() bool { return router(llm.RoleExpert).Configured() }

// AgentReady reports whether a provider is configured for the planner role.
func AgentReady() bool { return router(llm.RolePlanner).Configured() }

// RunAgentLoop runs the tool-calling cycle.
func RunAgentLoop(ctx context.Context, r AgentLoopRequest) (AgentLoopResult, error) {
	start := time.Now()
	if strings.TrimSpace(r.User) == "" {
		// nothing to answer: a request without a final user turn is invalid for the provider (400)
		return AgentLoopResult{}, ErrBlankTurn
	}
	rounds := r.MaxRounds
	if rounds <= 0 || rounds > MaxAgentRounds {
		rounds = MaxAgentRounds
	}
	maxTok := r.MaxTokens
	if maxTok <= 0 {
		maxTok = 2000
	}
	a := &agentRun{ctx: ctx, r: r, byName: map[string]AgentTool{}}
	for _, t := range r.Tools {
		a.byName[t.Tool.Name] = t
		a.specs = append(a.specs, t.Tool)
	}
	msgs := []llm.Message{{Role: "system", Text: r.System}}
	if strings.TrimSpace(r.Context) != "" {
		msgs = append(msgs, llm.Message{Role: "system", Text: r.Context})
	}
	for _, m := range r.History {
		if c, ok := m.Content.(string); ok && (m.Role == "user" || m.Role == "assistant") && strings.TrimSpace(c) != "" {
			msgs = append(msgs, llm.Message{Role: m.Role, Text: c})
		}
	}
	msgs = append(msgs, llm.Message{Role: "user", Text: r.User})
	original := msgs

	cheap := phaseCfg{
		msgs: msgs, specs: a.specs, rounds: rounds, model: func(c context.Context, q llm.Request, t []llm.Tool) (llm.Response, error) {
			return AgentModel(c, q, t)
		},
		maxTok: clampTokens(maxTok), effort: agentEffort, timeout: r.ModelTimeout, budget: r.ModelBudget,
	}
	if r.Expert != nil {
		// the hand-over tool is offered to the cheap model only, and only until it has been used once
		cheap.specs = append(append([]llm.Tool{}, a.specs...), r.Expert.Tool)
		cheap.handover = r.Expert.Tool.Name
	}
	err := a.phase(&cheap)
	if err == errHandover {
		err = a.handOver(&cheap, original, rounds)
	}
	a.res.Latency = time.Since(start)
	return a.res, err
}

// errHandover is internal: the cheap model asked for the stronger one.
var errHandover = errors.New("chat: expert hand-over requested")

type agentRun struct {
	ctx    context.Context
	r      AgentLoopRequest
	res    AgentLoopResult
	byName map[string]AgentTool
	specs  []llm.Tool // the normal tools, without the hand-over tool
}

// phaseCfg is one stretch of the loop on one model: the cheap one, or the expert after a hand-over.
type phaseCfg struct {
	msgs     []llm.Message
	specs    []llm.Tool
	rounds   int
	model    func(context.Context, llm.Request, []llm.Tool) (llm.Response, error)
	maxTok   int
	effort   func() string
	timeout  time.Duration
	budget   time.Duration
	spent    time.Duration
	handover string // the tool name that hands the turn over ("" = none is offered)
	expert   bool
	seen     map[string]bool
}

// phase runs the model/tools cycle until the turn has a result (nil), fails (the error) or the cheap model asks
// for the expert (errHandover, with p.msgs as they stood before that step).
func (a *agentRun) phase(p *phaseCfg) error {
	res := &a.res
	if p.seen == nil {
		p.seen = map[string]bool{}
	}
	seen := p.seen
	for round := 0; round < p.rounds; round++ {
		offered := p.specs
		if round == p.rounds-1 {
			offered = nil // the last call must be words
		}
		limit := p.timeout
		if p.budget > 0 {
			left := p.budget - p.spent
			if left <= 0 {
				return ErrUpstream
			}
			if limit <= 0 || left < limit {
				limit = left
			}
		}
		mctx, cancel := a.ctx, context.CancelFunc(func() {})
		if limit > 0 {
			mctx, cancel = context.WithTimeout(a.ctx, limit)
		}
		t0 := time.Now()
		req := llm.Request{Messages: p.msgs, MaxTokens: p.maxTok, Temperature: llm.Temp(0.3), Effort: p.effort(), CacheHistory: true}
		if p.expert {
			// the router cuts an attempt that has a backup after LLM_TIMEOUT_SEC (45 s) unless the request says
			// otherwise: the expert's own bound must be the real one
			req.Timeout = limit
		}
		resp, err := p.model(mctx, req, offered)
		cancel()
		p.spent += time.Since(t0)
		res.Rounds++
		if err != nil {
			return err
		}
		res.Usage = res.Usage.Add(resp.Usage)
		if p.expert {
			res.ExpertUsage = res.ExpertUsage.Add(resp.Usage)
		}
		res.Provider, res.Model = resp.Provider, resp.Model
		observeCache(resp.Usage.PromptTokens, resp.Usage.CachedTokens)
		if offered != nil && p.handover != "" {
			for _, c := range resp.ToolCalls {
				if c.Name == p.handover {
					// whatever else the cheap model asked for in this step is not executed: the stronger model
					// re-runs the turn and decides for itself
					res.ExpertAsked = true
					return errHandover
				}
			}
		}
		if len(resp.ToolCalls) == 0 || offered == nil {
			text := strings.TrimSpace(resp.Text)
			if p.expert && (text == "" || resp.FinishReason == "length") {
				// thinking can eat the whole token budget: visible in the logs, never with any text
				log.Printf("chat: expert answer unusable or cut: finish=%s empty=%t tokens_out=%d max=%d", resp.FinishReason, text == "", resp.Usage.CompletionTokens, p.maxTok)
			}
			if text == "" {
				return ErrUpstream
			}
			if IsSilenceMarker(text) {
				// the model (cheap or expert) wrote the no_reply tool's name instead of calling it: silence, whether or
				// not the tool was offered (the marker must never be sent, nor stored as an answer)
				res.Silent = true
				return nil
			}
			if rest, ok := StripSilenceLead(text); ok {
				// the marker on its own first line, a real answer after it: only the answer is sent
				if rest == "" {
					res.Silent = true
					return nil
				}
				text = rest
			}
			res.Text = text
			return nil
		}
		p.msgs = append(p.msgs, llm.Message{Role: "assistant", Text: resp.Text, ToolCalls: resp.ToolCalls})
		var final, silent bool
		for i, c := range resp.ToolCalls {
			out := "skipped: too many tool calls in one step"
			if i < maxCallsPerRound {
				key := c.Name + "\x00" + c.Args
				t, ok := a.byName[c.Name]
				switch {
				case !ok:
					out = "tool unavailable"
					res.Calls = append(res.Calls, AgentCall{Name: c.Name, Args: c.Args, Failed: true})
				case seen[key]:
					out = "this exact call was already made in this turn; do not repeat it"
				default:
					seen[key] = true
					tr, err := t.Run(a.ctx, json.RawMessage(c.Args))
					call := AgentCall{Name: c.Name, Args: c.Args, Final: tr.Final}
					if err != nil {
						call.Failed = true
						out = "the tool failed; tell the user briefly and do not invent a result"
					} else {
						out = tr.Output
						final = final || tr.Final
						silent = silent || tr.Silent
					}
					res.Calls = append(res.Calls, call)
				}
			}
			p.msgs = append(p.msgs, llm.Message{Role: "tool", ToolCallID: c.ID, Text: out})
		}
		// A tool that already answered (or changed something) wins over a no_reply in the same step.
		if final {
			res.Final = true
			return nil
		}
		if silent {
			res.Silent = true
			return nil
		}
	}
	return ErrUpstream
}

// handOver moves the turn to the expert model, or back to the cheap one when it cannot.
func (a *agentRun) handOver(cheap *phaseCfg, original []llm.Message, rounds int) error {
	x := a.r.Expert
	cheap.handover = "" // one hand-over per turn, the tool is not offered again
	cheap.specs = a.specs
	cheap.rounds = rounds - a.res.Rounds // only the cheap model has called so far
	if cheap.rounds < 1 {
		cheap.rounds = 1
	}
	if x.Allow != nil && x.Allow() {
		maxTok := x.MaxTokens
		if maxTok <= 0 {
			maxTok = 4000
		}
		timeout, budget := x.ModelTimeout, x.ModelBudget
		if timeout <= 0 {
			timeout = 75 * time.Second
		}
		if budget <= 0 {
			budget = 150 * time.Second
		}
		ex := phaseCfg{
			msgs: original, specs: a.specs, rounds: MaxExpertRounds,
			model: func(c context.Context, q llm.Request, t []llm.Tool) (llm.Response, error) {
				return AgentExpertModel(c, q, t)
			},
			maxTok: maxTok, effort: func() string { return x.Effort }, timeout: timeout, budget: budget, expert: true,
		}
		err := a.phase(&ex)
		if err == nil {
			a.res.Escalated = true
			return nil
		}
		a.res.ExpertFailed = true
		if a.ctx.Err() != nil {
			return err
		}
		// Any failure degrades the same way. A Final or Silent tool ends the phase at once, so a failure after tools can
		// only follow non-final ones, which are read-only lookups or idempotent upserts: the cheap model may safely answer.
	}
	cheap.msgs = append(cheap.msgs, llm.Message{Role: "system", Text: "A stronger model is not available for this turn. Answer the user yourself now, as well as you can, in words."})
	return a.phase(cheap)
}

// ExpertEffort is the thinking effort of the expert model (LLM_EXPERT_EFFORT, default medium): it was called because
// the turn needs reasoning, so it thinks more than the chat model. Same accepted values as agentEffort.
func ExpertEffort() string {
	switch v := strings.ToLower(strings.TrimSpace(config.Str("LLM_EXPERT_EFFORT", "medium"))); v {
	case "low", "medium", "high", "xhigh", "max":
		return v
	case "off", "none", "":
		return ""
	}
	return "medium"
}

// agentEffort is the thinking effort of the agent's model (LLM_PLANNER_EFFORT, default low): a chat answer does not need
// deep thinking, and the default (medium) more than doubles the output tokens and the latency. It is a constant of the
// deployment, never changed inside a conversation (that would invalidate the prompt cache).
func agentEffort() string {
	switch v := strings.ToLower(strings.TrimSpace(config.Str("LLM_PLANNER_EFFORT", "low"))); v {
	case "low", "medium", "high", "xhigh", "max":
		return v
	case "off", "none", "":
		return ""
	}
	return "low"
}
