package chat

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/llm"
)

// expertModel is the fake AgentExpertModel: it plays steps like loopModel.
type expertModel struct {
	steps []llm.Response
	errs  []error
	reqs  []llm.Request
	tools [][]llm.Tool
}

func useExpertModel(t *testing.T, m *expertModel) {
	t.Helper()
	old := AgentExpertModel
	AgentExpertModel = func(_ context.Context, req llm.Request, tools []llm.Tool) (llm.Response, error) {
		i := len(m.reqs)
		m.reqs = append(m.reqs, req)
		m.tools = append(m.tools, tools)
		if i < len(m.errs) && m.errs[i] != nil {
			return llm.Response{}, m.errs[i]
		}
		if i >= len(m.steps) {
			i = len(m.steps) - 1
		}
		return m.steps[i], nil
	}
	t.Cleanup(func() { AgentExpertModel = old })
}

const handoverName = "think_harder"

func handoverTool() llm.Tool {
	return llm.Tool{Name: handoverName, Description: "hand over", Parameters: map[string]any{"type": "object"}}
}

func names(ts []llm.Tool) string {
	var n []string
	for _, t := range ts {
		n = append(n, t.Name)
	}
	return strings.Join(n, ",")
}

func askExpert(extra ...llm.ToolCall) llm.Response {
	return toolCalls(append([]llm.ToolCall{{ID: "h", Name: handoverName, Args: `{}`}}, extra...)...)
}

func expertReq(allow func() bool, tools ...AgentTool) AgentLoopRequest {
	return AgentLoopRequest{System: "sys", Context: "ctx", User: "solve it", Tools: tools,
		Expert: &AgentExpert{Tool: handoverTool(), Allow: allow, Effort: "medium", MaxTokens: 5000}}
}

func yes() bool { return true }

func TestAgentLoopWithoutExpertNeverOffersTheHandover(t *testing.T) {
	m := &loopModel{steps: []llm.Response{{Text: "hi"}}}
	useLoopModel(t, m)
	runs := 0
	res, err := RunAgentLoop(context.Background(), AgentLoopRequest{User: "q", Tools: []AgentTool{echoTool("search", AgentToolResult{}, &runs)}})
	if err != nil || res.Text != "hi" || res.Escalated || res.ExpertAsked {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if names(m.tools[0]) != "search" || m.reqs[0].Effort != agentEffort() || m.reqs[0].MaxTokens != 2000 {
		t.Fatalf("request changed: tools=%s req=%+v", names(m.tools[0]), m.reqs[0])
	}
}

func TestAgentLoopHandOverGoesToTheExpertWithTheOriginalMessages(t *testing.T) {
	m := &loopModel{steps: []llm.Response{askExpert(llm.ToolCall{ID: "o", Name: "search", Args: `{"q":"x"}`})}}
	useLoopModel(t, m)
	m.steps[0].Usage = llm.Usage{PromptTokens: 100, CompletionTokens: 5, TotalTokens: 105}
	x := &expertModel{steps: []llm.Response{{Text: " the answer ", Usage: llm.Usage{PromptTokens: 300, CompletionTokens: 200, TotalTokens: 500}, Provider: "anthropic", Model: "big"}}}
	useExpertModel(t, x)
	runs := 0
	granted := 0
	req := expertReq(func() bool { granted++; return true }, echoTool("search", AgentToolResult{Output: "r"}, &runs))
	req.History = []Msg{{Role: "user", Content: "earlier"}, {Role: "assistant", Content: "reply"}}
	res, err := RunAgentLoop(context.Background(), req)
	if err != nil || res.Text != "the answer" || !res.Escalated || !res.ExpertAsked {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if runs != 0 || granted != 1 {
		t.Fatalf("the other tool of the hand-over step must not run (runs=%d), Allow once (%d)", runs, granted)
	}
	if names(m.tools[0]) != "search,"+handoverName {
		t.Fatalf("cheap tools: %s", names(m.tools[0]))
	}
	if len(x.reqs) != 1 || names(x.tools[0]) != "search" {
		t.Fatalf("expert tools: %v", x.tools)
	}
	got := x.reqs[0].Messages
	if len(got) != 5 || got[0].Text != "sys" || got[1].Text != "ctx" || got[2].Text != "earlier" || got[4].Role != "user" || got[4].Text != "solve it" {
		t.Fatalf("expert must start from the original messages: %+v", got)
	}
	if x.reqs[0].Effort != "medium" || x.reqs[0].MaxTokens != 5000 {
		t.Fatalf("effort/max tokens: %+v", x.reqs[0])
	}
	if res.Rounds != 2 || res.Usage.TotalTokens != 605 || res.ExpertUsage.PromptTokens != 300 || res.ExpertUsage.CompletionTokens != 200 || res.Model != "big" {
		t.Fatalf("accounting: %+v", res)
	}
}

func TestAgentLoopExpertDefaults(t *testing.T) {
	m := &loopModel{steps: []llm.Response{askExpert()}}
	useLoopModel(t, m)
	x := &expertModel{steps: []llm.Response{{Text: "ok"}}}
	useExpertModel(t, x)
	if _, err := RunAgentLoop(context.Background(), AgentLoopRequest{User: "q", Expert: &AgentExpert{Tool: handoverTool(), Allow: yes}}); err != nil {
		t.Fatal(err)
	}
	if x.reqs[0].MaxTokens != 4000 || x.reqs[0].Effort != "" {
		t.Fatalf("defaults: %+v", x.reqs[0])
	}
}

func TestAgentLoopHandOverDeniedCheapModelAnswers(t *testing.T) {
	m := &loopModel{steps: []llm.Response{askExpert(), {Text: "my own answer"}}}
	useLoopModel(t, m)
	x := &expertModel{steps: []llm.Response{{Text: "must not be asked"}}}
	useExpertModel(t, x)
	res, err := RunAgentLoop(context.Background(), expertReq(func() bool { return false }))
	if err != nil || res.Text != "my own answer" || res.Escalated || !res.ExpertAsked || len(x.reqs) != 0 {
		t.Fatalf("res=%+v err=%v expert calls=%d", res, err, len(x.reqs))
	}
	if strings.Contains(names(m.tools[1]), handoverName) {
		t.Fatalf("the hand-over tool must not be offered again: %s", names(m.tools[1]))
	}
	last := m.reqs[1].Messages[len(m.reqs[1].Messages)-1]
	if last.Role != "system" || !strings.Contains(last.Text, "yourself") {
		t.Fatalf("the cheap model needs the note: %+v", last)
	}
}

func TestAgentLoopExpertErrorFallsBackToTheCheapModel(t *testing.T) {
	for name, x := range map[string]*expertModel{
		"error": {steps: []llm.Response{{}}, errs: []error{ErrUpstream}},
		"empty": {steps: []llm.Response{{Text: "  "}}},
	} {
		t.Run(name, func(t *testing.T) {
			m := &loopModel{steps: []llm.Response{askExpert(), {Text: "cheap answer"}}}
			useLoopModel(t, m)
			useExpertModel(t, x)
			res, err := RunAgentLoop(context.Background(), expertReq(yes))
			if err != nil || res.Text != "cheap answer" || res.Escalated || !res.ExpertAsked {
				t.Fatalf("res=%+v err=%v", res, err)
			}
		})
	}
}

func TestAgentLoopExpertMayRunToolsThenAnswer(t *testing.T) {
	m := &loopModel{steps: []llm.Response{askExpert()}}
	useLoopModel(t, m)
	x := &expertModel{steps: []llm.Response{toolCalls(llm.ToolCall{ID: "1", Name: "search", Args: `{"q":"a"}`}), {Text: "done"}}}
	useExpertModel(t, x)
	runs := 0
	res, err := RunAgentLoop(context.Background(), expertReq(yes, echoTool("search", AgentToolResult{Output: "found"}, &runs)))
	if err != nil || res.Text != "done" || !res.Escalated || runs != 1 || len(res.Calls) != 1 || res.Rounds != 3 {
		t.Fatalf("res=%+v err=%v runs=%d", res, err, runs)
	}
	last := x.reqs[1].Messages
	if got := last[len(last)-1]; got.Role != "tool" || got.Text != "found" {
		t.Fatalf("tool result: %+v", got)
	}
}

func TestAgentLoopExpertFinalToolEndsTheTurn(t *testing.T) {
	m := &loopModel{steps: []llm.Response{askExpert()}}
	useLoopModel(t, m)
	x := &expertModel{steps: []llm.Response{toolCalls(llm.ToolCall{ID: "1", Name: "timetable", Args: `{}`})}}
	useExpertModel(t, x)
	runs := 0
	res, err := RunAgentLoop(context.Background(), expertReq(yes, echoTool("timetable", AgentToolResult{Output: "shown", Final: true}, &runs)))
	if err != nil || !res.Final || !res.Escalated || len(x.reqs) != 1 {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

func TestAgentLoopExpertFailureAfterToolsStillFallsBackToTheCheapModel(t *testing.T) {
	m := &loopModel{steps: []llm.Response{askExpert(), {Text: "cheap answer"}}}
	useLoopModel(t, m)
	x := &expertModel{steps: []llm.Response{toolCalls(llm.ToolCall{ID: "1", Name: "search", Args: `{}`}), {}}, errs: []error{nil, ErrUpstream}}
	useExpertModel(t, x)
	runs := 0
	res, err := RunAgentLoop(context.Background(), expertReq(yes, echoTool("search", AgentToolResult{}, &runs)))
	if err != nil || res.Text != "cheap answer" || res.Escalated || !res.ExpertFailed || runs != 1 || len(m.reqs) != 2 {
		t.Fatalf("res=%+v err=%v cheap calls=%d runs=%d", res, err, len(m.reqs), runs)
	}
}

func TestAgentLoopOnlyOneHandOverPerTurn(t *testing.T) {
	m := &loopModel{steps: []llm.Response{askExpert(), askExpert(), {Text: "final"}}}
	useLoopModel(t, m)
	x := &expertModel{steps: []llm.Response{{}}, errs: []error{ErrUpstream}}
	useExpertModel(t, x)
	grants := 0
	runs := 0
	res, err := RunAgentLoop(context.Background(), expertReq(func() bool { grants++; return true }, echoTool("search", AgentToolResult{}, &runs)))
	if grants != 1 || len(x.reqs) != 1 {
		t.Fatalf("grants=%d expert calls=%d", grants, len(x.reqs))
	}
	// the second ask is not a hand-over: it is an unknown tool to the executor and the loop goes on
	if err != nil || res.Text != "final" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

func call(id, name, args string) llm.Response {
	return toolCalls(llm.ToolCall{ID: id, Name: name, Args: args})
}

// The worst path: the cheap model works for two rounds, asks for the hand-over on round index 2, the expert spends all its
// three calls without executing anything and fails, and the cheap model has exactly one tools-less call left.
func TestAgentLoopHandOverWorstPathIsThreePlusThreePlusOne(t *testing.T) {
	m := &loopModel{steps: []llm.Response{call("a", "search", `{"q":"1"}`), call("b", "search", `{"q":"2"}`), askExpert(), {Text: "cheap last words"}}}
	useLoopModel(t, m)
	x := &expertModel{steps: []llm.Response{call("x", "nope", `{"n":1}`), call("y", "nope", `{"n":2}`), call("z", "nope", `{"n":3}`)}}
	useExpertModel(t, x)
	runs := 0
	res, err := RunAgentLoop(context.Background(), expertReq(yes, echoTool("search", AgentToolResult{Output: "r"}, &runs)))
	if err != nil || res.Text != "cheap last words" || res.Escalated || !res.ExpertFailed || !res.ExpertAsked {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if len(m.reqs) != 4 || len(x.reqs) != 3 || res.Rounds != 7 || runs != 2 {
		t.Fatalf("cheap=%d expert=%d rounds=%d runs=%d", len(m.reqs), len(x.reqs), res.Rounds, runs)
	}
	if x.tools[2] != nil || len(x.tools[0]) != 1 {
		t.Fatalf("expert tools per call: %v", x.tools)
	}
	if m.tools[3] != nil {
		t.Fatalf("the single fallback call must be offered no tools: %v", m.tools[3])
	}
}

// A hand-over after the cheap model already ran a non-final tool: the expert starts clean; the cheap fallback keeps what
// it had and gets the rest of its rounds (rounds - used, here 4 - 2 = 2: one with tools, the last without).
func TestAgentLoopHandOverAfterAToolAndFallbackRounds(t *testing.T) {
	m := &loopModel{steps: []llm.Response{call("a", "search", `{"q":"1"}`), askExpert(), call("b", "search", `{"q":"2"}`), {Text: "answer"}}}
	useLoopModel(t, m)
	x := &expertModel{steps: []llm.Response{{}}, errs: []error{ErrUpstream}}
	useExpertModel(t, x)
	runs := 0
	res, err := RunAgentLoop(context.Background(), expertReq(yes, echoTool("search", AgentToolResult{Output: "SECRET-RESULT"}, &runs)))
	if err != nil || res.Text != "answer" || runs != 2 || len(m.reqs) != 4 {
		t.Fatalf("res=%+v err=%v runs=%d cheap=%d", res, err, runs, len(m.reqs))
	}
	for _, msg := range x.reqs[0].Messages {
		if msg.Role == "tool" || len(msg.ToolCalls) > 0 || strings.Contains(msg.Text, "SECRET-RESULT") {
			t.Fatalf("the expert must start from the original messages: %+v", msg)
		}
	}
	fb := m.reqs[2].Messages
	var hasResult, hasHandover bool
	for _, msg := range fb {
		hasResult = hasResult || (msg.Role == "tool" && msg.Text == "SECRET-RESULT")
		for _, c := range msg.ToolCalls {
			hasHandover = hasHandover || c.Name == handoverName
		}
	}
	if !hasResult || hasHandover {
		t.Fatalf("the cheap fallback keeps its earlier tool results (%v) and not the hand-over step (%v)", hasResult, hasHandover)
	}
	if names(m.tools[2]) != "search" || m.tools[3] != nil {
		t.Fatalf("fallback tools: %v / %v", names(m.tools[2]), m.tools[3])
	}
}

// Expert time never eats the cheap model's budget and the other way round; the expert call carries its own Timeout.
func TestAgentLoopExpertAndCheapBudgetsAreSeparate(t *testing.T) {
	remaining := func(ctx context.Context) time.Duration {
		dl, ok := ctx.Deadline()
		if !ok {
			return -1
		}
		return time.Until(dl)
	}
	var cheapLeft []time.Duration
	calls := 0
	oldC := AgentModel
	AgentModel = func(ctx context.Context, _ llm.Request, _ []llm.Tool) (llm.Response, error) {
		cheapLeft = append(cheapLeft, remaining(ctx))
		calls++
		time.Sleep(100 * time.Millisecond)
		if calls == 1 {
			return askExpert(), nil
		}
		return llm.Response{Text: "cheap"}, nil
	}
	t.Cleanup(func() { AgentModel = oldC })
	var expertLeft time.Duration
	var expertReqTimeout time.Duration
	oldE := AgentExpertModel
	AgentExpertModel = func(ctx context.Context, req llm.Request, _ []llm.Tool) (llm.Response, error) {
		expertLeft, expertReqTimeout = remaining(ctx), req.Timeout
		time.Sleep(600 * time.Millisecond)
		return llm.Response{}, ErrUpstream
	}
	t.Cleanup(func() { AgentExpertModel = oldE })
	req := expertReq(yes)
	req.ModelBudget = 2 * time.Second
	req.Expert.ModelTimeout = 30 * time.Second
	req.Expert.ModelBudget = 40 * time.Second
	res, err := RunAgentLoop(context.Background(), req)
	if err != nil || res.Text != "cheap" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if expertLeft < 25*time.Second || expertLeft > 30*time.Second || expertReqTimeout < 25*time.Second || expertReqTimeout > 30*time.Second {
		t.Fatalf("the expert call must be bound by its own timeout, not the cheap budget: ctx %s, request %s", expertLeft, expertReqTimeout)
	}
	// cheap budget 2 s: its first call slept 0.1 s and the expert 0.6 s. The expert's time must NOT count, so about 1.9 s
	// is left for the fallback (1.3 s if it counted); the wide gap keeps the check steady on a loaded machine
	if len(cheapLeft) != 2 || cheapLeft[1] > 2*time.Second || cheapLeft[1] < 1600*time.Millisecond {
		t.Fatalf("cheap deadlines %v", cheapLeft)
	}
}

func TestAgentLoopExpertFailedIsReportedAndDeniedIsNot(t *testing.T) {
	m := &loopModel{steps: []llm.Response{askExpert(), {Text: "cheap"}}}
	useLoopModel(t, m)
	useExpertModel(t, &expertModel{steps: []llm.Response{{}}, errs: []error{ErrUpstream}})
	res, _ := RunAgentLoop(context.Background(), expertReq(yes))
	if !res.ExpertFailed || res.Escalated {
		t.Fatalf("%+v", res)
	}
	m2 := &loopModel{steps: []llm.Response{askExpert(), {Text: "cheap"}}}
	useLoopModel(t, m2)
	res, _ = RunAgentLoop(context.Background(), expertReq(func() bool { return false }))
	if res.ExpertFailed || !res.ExpertAsked {
		t.Fatalf("%+v", res)
	}
}
