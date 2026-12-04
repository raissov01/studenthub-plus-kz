package chat

// The WhatsApp agent loop (docs/WA_AGENT_V2.md): one native tool-calling cycle shared by the private chat and
// groups. message + context -> the model picks tools -> the server executes them -> the results go back to the
// model -> the final answer. The loop knows nothing about WhatsApp, accounts or quizzes: the caller supplies the
// tools (the executors decide what is allowed) and reads the result.

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/llm"
)

// MaxAgentRounds is the hard bound of model calls in one turn. The last call is made without tools, so the model
// must answer in words.
const MaxAgentRounds = 4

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
}

// AgentModel is the model call of the agent (tests replace it). The planner role (LLM_PLANNER) is used.
var AgentModel = func(ctx context.Context, req llm.Request, tools []llm.Tool) (llm.Response, error) {
	r := router(llm.RolePlanner)
	if !r.Configured() {
		return llm.Response{}, ErrOff
	}
	return r.CompleteTools(ctx, req, tools)
}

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
	var res AgentLoopResult

	byName := map[string]AgentTool{}
	var specs []llm.Tool
	for _, t := range r.Tools {
		byName[t.Tool.Name] = t
		specs = append(specs, t.Tool)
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

	seen := map[string]bool{}
	var spent time.Duration
	for round := 0; round < rounds; round++ {
		offered := specs
		if round == rounds-1 {
			offered = nil // the last call must be words
		}
		limit := r.ModelTimeout
		if r.ModelBudget > 0 {
			left := r.ModelBudget - spent
			if left <= 0 {
				res.Latency = time.Since(start)
				return res, ErrUpstream
			}
			if limit <= 0 || left < limit {
				limit = left
			}
		}
		mctx, cancel := ctx, context.CancelFunc(func() {})
		if limit > 0 {
			mctx, cancel = context.WithTimeout(ctx, limit)
		}
		t0 := time.Now()
		resp, err := AgentModel(mctx, llm.Request{Messages: msgs, MaxTokens: clampTokens(maxTok), Temperature: llm.Temp(0.3), Effort: agentEffort(), CacheHistory: true}, offered)
		cancel()
		spent += time.Since(t0)
		res.Rounds++
		if err != nil {
			res.Latency = time.Since(start)
			return res, err
		}
		res.Usage = res.Usage.Add(resp.Usage)
		res.Provider, res.Model = resp.Provider, resp.Model
		observeCache(resp.Usage.PromptTokens, resp.Usage.CachedTokens)
		if len(resp.ToolCalls) == 0 || offered == nil {
			text := strings.TrimSpace(resp.Text)
			if text == "" {
				res.Latency = time.Since(start)
				return res, ErrUpstream
			}
			res.Latency = time.Since(start)
			if IsSilenceMarker(text) {
				// the model wrote the no_reply tool's name instead of calling it: silence, whether or not the tool was
				// offered (the marker must never be sent, nor stored as an answer)
				res.Silent = true
				return res, nil
			}
			if rest, ok := StripSilenceLead(text); ok {
				// the marker on its own first line, a real answer after it: only the answer is sent
				if rest == "" {
					res.Silent = true
					return res, nil
				}
				text = rest
			}
			res.Text = text
			return res, nil
		}
		msgs = append(msgs, llm.Message{Role: "assistant", Text: resp.Text, ToolCalls: resp.ToolCalls})
		var final, silent bool
		for i, c := range resp.ToolCalls {
			out := "skipped: too many tool calls in one step"
			if i < maxCallsPerRound {
				key := c.Name + "\x00" + c.Args
				t, ok := byName[c.Name]
				switch {
				case !ok:
					out = "tool unavailable"
					res.Calls = append(res.Calls, AgentCall{Name: c.Name, Args: c.Args, Failed: true})
				case seen[key]:
					out = "this exact call was already made in this turn; do not repeat it"
				default:
					seen[key] = true
					tr, err := t.Run(ctx, json.RawMessage(c.Args))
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
			msgs = append(msgs, llm.Message{Role: "tool", ToolCallID: c.ID, Text: out})
		}
		// A tool that already answered (or changed something) wins over a no_reply in the same step.
		if final {
			res.Final = true
			res.Latency = time.Since(start)
			return res, nil
		}
		if silent {
			res.Silent = true
			res.Latency = time.Since(start)
			return res, nil
		}
	}
	res.Latency = time.Since(start)
	return res, ErrUpstream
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
