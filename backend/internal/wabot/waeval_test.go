package wabot

// The WhatsApp evaluation set (internal/waeval, testdata/wa_eval) driven through the real bot: Handle with the real
// planner and answer service, the transport, the database and the personal-data services replaced by fixtures, and
// the network mocked (only the model's own endpoint is real). See docs/WA_EVAL.md.
//
//	SIVA_WA_EVAL=1 SIVA_WA_EVAL_MODEL=gpt-4.1-mini OPENAI_API_KEY=... go test ./internal/wabot -run TestWAEval$ -v
//
// TestWAEvalPlumbing runs the whole set against fake models in CI: it checks the adapter and the set, not the model.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/llm"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/waeval"
)

const evalData = "../waeval/testdata/wa_eval"

// evalNet records the model traffic (tokens, tool calls) and answers every other host from fixtures.
type evalNet struct {
	base    http.RoundTripper
	llmHost string
	compat  bool // rewrite the request for models that reject max_tokens / temperature (gpt-5 family)
	pass    bool // v2: provider hosts pass through untouched
	claude  bool // Anthropic endpoint: no temperature, no json_object response format, JSON may come in a code fence
	mu      sync.Mutex
	usage   waeval.Usage
	tools   []waeval.ToolCall
	blocked []string
}

func (n *evalNet) reset() { n.mu.Lock(); n.usage, n.tools = waeval.Usage{}, nil; n.mu.Unlock() }
func (n *evalNet) take() (waeval.Usage, []waeval.ToolCall) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.usage, n.tools
}

func jsonResp(req *http.Request, status int, v any) *http.Response {
	b, _ := json.Marshal(v)
	return &http.Response{StatusCode: status, Status: http.StatusText(status), Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(bytes.NewReader(b)), ContentLength: int64(len(b)), Request: req}
}

func (n *evalNet) RoundTrip(req *http.Request) (*http.Response, error) {
	switch {
	case n.pass && (req.URL.Host == "api.openai.com" || req.URL.Host == "api.anthropic.com"):
		return n.base.RoundTrip(req) // v2: the llm layer talks to the providers itself; usage comes from the agent loop
	case req.URL.Host == n.llmHost && strings.HasSuffix(req.URL.Path, "/chat/completions"):
		return n.model(req)
	case req.URL.Host == "geocoding-api.open-meteo.com":
		name := req.URL.Query().Get("name")
		return jsonResp(req, 200, map[string]any{"results": []any{map[string]any{"name": name, "country": "Kazakhstan", "latitude": 51.1, "longitude": 71.4}}}), nil
	case req.URL.Host == "api.open-meteo.com":
		return jsonResp(req, 200, map[string]any{
			"current": map[string]any{"temperature_2m": 13.4, "weather_code": 3, "wind_speed_10m": 4.0, "relative_humidity_2m": 60},
			"daily":   map[string]any{"temperature_2m_max": []float64{18.2}, "temperature_2m_min": []float64{6.1}}}), nil
	case req.URL.Host == "open.er-api.com":
		return jsonResp(req, 200, map[string]any{"result": "success", "rates": map[string]float64{"USD": 1, "KZT": 500, "EUR": 0.9, "RUB": 80}}), nil
	}
	n.mu.Lock()
	n.blocked = append(n.blocked, req.URL.Host)
	n.mu.Unlock()
	return nil, fmt.Errorf("wa-eval: network is mocked, %s is not reachable", req.URL.Host)
}

func (n *evalNet) model(req *http.Request) (*http.Response, error) {
	if (n.compat || n.claude) && req.Body != nil {
		raw, _ := io.ReadAll(req.Body)
		var body map[string]any
		if json.Unmarshal(raw, &body) == nil {
			delete(body, "temperature")
			if n.compat {
				if v, ok := body["max_tokens"]; ok {
					delete(body, "max_tokens")
					body["max_completion_tokens"] = v
				}
				if _, ok := body["reasoning_effort"]; !ok {
					body["reasoning_effort"] = envOr("SIVA_WA_EVAL_REASONING", "none")
				}
			}
			if n.claude {
				delete(body, "response_format")
			}
			raw, _ = json.Marshal(body)
		}
		req = req.Clone(req.Context())
		req.Body, req.ContentLength = io.NopCloser(bytes.NewReader(raw)), int64(len(raw))
		req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(raw)), nil }
	}
	res, err := n.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	res.Body.Close()
	if err != nil {
		return nil, err
	}
	var out struct {
		Choices []struct {
			Message struct {
				ToolCalls []struct {
					Function struct{ Name, Arguments string } `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			Prompt  int `json:"prompt_tokens"`
			Compl   int `json:"completion_tokens"`
			Details struct {
				Cached int `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
		} `json:"usage"`
	}
	if res.StatusCode/100 == 2 && json.Unmarshal(raw, &out) == nil {
		n.mu.Lock()
		n.usage = n.usage.Add(waeval.Usage{Calls: 1, InputTokens: out.Usage.Prompt, CachedTokens: out.Usage.Details.Cached, OutputTokens: out.Usage.Compl})
		for _, c := range out.Choices {
			for _, tc := range c.Message.ToolCalls {
				params := map[string]any{}
				_ = json.Unmarshal([]byte(tc.Function.Arguments), &params)
				n.tools = append(n.tools, waeval.ToolCall{Name: tc.Function.Name, Params: params})
			}
		}
		n.mu.Unlock()
	}
	if n.claude && res.StatusCode/100 == 2 {
		raw = unfenceChoices(raw)
	}
	res.Body = io.NopCloser(bytes.NewReader(raw))
	res.ContentLength = int64(len(raw))
	return res, nil
}

// unfenceChoices removes a markdown code fence around a message's JSON (the model was asked for JSON in the prompt only).
func unfenceChoices(raw []byte) []byte {
	var body map[string]any
	if json.Unmarshal(raw, &body) != nil {
		return raw
	}
	choices, _ := body["choices"].([]any)
	for _, c := range choices {
		msg, _ := c.(map[string]any)["message"].(map[string]any)
		text, _ := msg["content"].(string)
		if t := strings.TrimSpace(text); strings.HasPrefix(t, "```") {
			t = strings.TrimPrefix(strings.TrimPrefix(t, "```json"), "```")
			msg["content"] = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(t), "```"))
		}
	}
	out, err := json.Marshal(body)
	if err != nil {
		return raw
	}
	return out
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// vclock is a rate limiter on a virtual clock: a turn's GapSec moves time forward without waiting.
type vclock struct {
	mu   sync.Mutex
	now  time.Time
	hits map[string][]time.Time
}

func (v *vclock) reset(key string)        { v.mu.Lock(); delete(v.hits, key); v.mu.Unlock() }
func (v *vclock) advance(d time.Duration) { v.mu.Lock(); v.now = v.now.Add(d); v.mu.Unlock() }
func (v *vclock) allow(_ context.Context, key string, limit int, window time.Duration) (bool, time.Duration) {
	v.mu.Lock()
	defer v.mu.Unlock()
	keep := v.hits[key][:0]
	for _, at := range v.hits[key] {
		if v.now.Sub(at) < window {
			keep = append(keep, at)
		}
	}
	if len(keep) >= limit {
		v.hits[key] = keep
		return false, window - v.now.Sub(keep[0])
	}
	v.hits[key] = append(keep, v.now)
	return true, window
}

// evalAgent is the bot as an waeval.Agent.
type evalAgent struct {
	t     *testing.T
	s     Settings
	mode  string
	net   *evalNet
	clock *vclock
	quiz  *[]QuizRequest
	tools *tools
	mu    sync.Mutex
	plans []waeval.ToolCall
	asks  []waeval.ToolCall
	usage waeval.Usage
}

func (a *evalAgent) Name() string { return "wabot-" + a.mode }

func kindToTool(kind string) string {
	switch kind {
	case "quiz", "grades", "timetable", "certificate", "exam_schedule", "exam_calc", "voice", "cancel", "status", "chat":
		return kind
	}
	return ""
}

// v2ToolCall maps a model tool call of the v2 agent to the evaluation vocabulary.
func v2ToolCall(c llm.ToolCall) (waeval.ToolCall, bool) {
	name := c.Name
	switch name {
	case "no_reply", "remember_fact", "account_link_help":
		return waeval.ToolCall{}, false
	case "job_status":
		name = "status"
	case "cancel_job":
		name = "cancel"
	}
	args := map[string]any{}
	_ = json.Unmarshal([]byte(c.Args), &args)
	if v, ok := args["per_part"]; ok {
		args["perPart"] = v
	}
	return waeval.ToolCall{Name: name, Intent: name == "grades" || name == "timetable" || name == "certificate", Params: args}, true
}

// newEvalAgent installs the fixtures once; live selects the real planner and answer service.
func newEvalAgent(t *testing.T, mode string, live bool) *evalAgent {
	t.Helper()
	testdb.Need(t)
	s := env(t, true)
	t.Setenv("WA_GROUP_KEYWORDS", "false")
	t.Setenv("WA_AGENT_ENABLED", fmt.Sprint(mode != "legacy"))
	t.Setenv("WA_AGENT_V2", fmt.Sprint(mode == "v2"))
	s = Load()
	a := &evalAgent{t: t, s: s, mode: mode, clock: &vclock{now: time.Now(), hits: map[string][]time.Time{}}}
	oldAllow, oldReset := allow, resetLimit
	allow = a.clock.allow
	resetLimit = func(_ context.Context, key string) { a.clock.reset(key) }
	a.tools = useTools(t)
	a.quiz = dialogQuiz(t)
	oldPlan, oldAsk := PlanAgent, Ask
	t.Cleanup(func() { allow, resetLimit, PlanAgent, Ask = oldAllow, oldReset, oldPlan, oldAsk })
	realPlan, realAsk := chat.PlanWhatsAppTurn, chat.WhatsAppAnswer
	if !live {
		realPlan = func(_ context.Context, in chat.WAAgentInput) (chat.WAAgentPlan, error) {
			return chat.WAAgentPlan{Lang: "ru", Actions: []chat.WAAction{{Kind: "chat", Request: in.Text, Lang: "ru"}}}, nil
		}
		realAsk = func(context.Context, string, string, string, chat.Tone, func(string) bool) (string, error) {
			return "Ответ SIVA.", nil
		}
	}
	PlanAgent = func(ctx context.Context, in chat.WAAgentInput) (chat.WAAgentPlan, error) {
		plan, err := realPlan(ctx, in)
		a.mu.Lock()
		defer a.mu.Unlock()
		for _, act := range plan.Actions {
			if name := kindToTool(act.Kind); name != "" {
				a.plans = append(a.plans, waeval.ToolCall{Name: name, Intent: name == "grades" || name == "timetable" || name == "certificate", Params: map[string]any{"total": act.Total, "parts": act.Parts, "perPart": act.PerPart,
					"split": act.Split, "lang": act.Lang, "topic": act.Topic, "source": act.Source, "request": act.Request}})
			}
		}
		return plan, err
	}
	Ask = func(ctx context.Context, lang, mode, q string, tone chat.Tone, allow func(string) bool) (string, error) {
		a.mu.Lock()
		a.asks = append(a.asks, waeval.ToolCall{Name: "chat", Params: map[string]any{"mode": mode, "lang": lang}})
		a.mu.Unlock()
		return realAsk(ctx, lang, mode, q, tone, allow)
	}
	if mode == "v2" {
		oldModel := chat.AgentModel
		if !live {
			oldModel = func(context.Context, llm.Request, []llm.Tool) (llm.Response, error) {
				return llm.Response{Text: "Ответ SIVA.", FinishReason: "stop"}, nil
			}
		}
		chat.AgentModel = func(ctx context.Context, req llm.Request, tools []llm.Tool) (llm.Response, error) {
			resp, err := oldModel(ctx, req, tools)
			if err != nil {
				return resp, err
			}
			a.mu.Lock()
			defer a.mu.Unlock()
			a.usage = a.usage.Add(waeval.Usage{Calls: 1, InputTokens: resp.Usage.PromptTokens, CachedTokens: resp.Usage.CachedTokens, OutputTokens: resp.Usage.CompletionTokens})
			for _, c := range resp.ToolCalls {
				if tc, ok := v2ToolCall(c); ok {
					a.plans = append(a.plans, tc)
				}
			}
			if len(resp.ToolCalls) == 0 && strings.TrimSpace(resp.Text) != "" {
				a.plans = append(a.plans, waeval.ToolCall{Name: "chat"})
			}
			return resp, nil
		}
		t.Cleanup(func() { chat.AgentModel = oldModel })
	}
	if live {
		host := "api.openai.com"
		if mode != "v2" {
			base, err := url.Parse(envOr("OPENAI_BASE_URL", "https://api.openai.com/v1"))
			if err != nil {
				t.Fatal(err)
			}
			host = base.Host
		}
		a.net = &evalNet{base: http.DefaultTransport, llmHost: host, pass: mode == "v2", compat: mode != "v2" && strings.HasPrefix(chat.Model(), "gpt-5"), claude: mode != "v2" && strings.Contains(host, "anthropic")}
		old := http.DefaultTransport
		http.DefaultTransport = a.net
		t.Cleanup(func() { http.DefaultTransport = old })
	}
	return a
}

type evalConv struct {
	a       *evalAgent
	c       waeval.Case
	chat    string
	senders map[string]string
	n       int
}

func (a *evalAgent) Open(_ context.Context, c waeval.Case) (waeval.Conversation, error) {
	conv := &evalConv{a: a, c: c, senders: map[string]string{}}
	if c.Mode == "group" {
		conv.chat = nextChat(true)
		return conv, nil
	}
	conv.chat = nextChat(false)
	lang := map[string]string{"ru": "ru"}[c.Lang]
	if lang == "" {
		lang = "kk"
	}
	uid := newUser(a.t, lang)
	if !c.Setup.Unlinked {
		linkChat(a.t, a.s, uid, NormalizeChat(conv.chat))
	}
	return conv, nil
}

func (c *evalConv) Close() {}

func (c *evalConv) Send(ctx context.Context, t waeval.Turn) (waeval.Observed, error) {
	a := c.a
	gap := time.Duration(t.GapSec) * time.Second
	if gap == 0 {
		gap = 2 * time.Minute
	}
	a.clock.advance(gap)
	c.n++
	in := Incoming{ID: fmt.Sprintf("%s-%d", c.c.ID, c.n), Chat: c.chat, Sender: c.chat, Text: t.Text}
	if c.c.Mode == "group" {
		label := t.Sender
		if label == "" {
			label = "a"
		}
		if c.senders[label] == "" {
			c.senders[label] = nextChat(false)
		}
		in.Group, in.Sender = true, c.senders[label]
		in.SenderAdmin, in.Mentioned, in.ReplyToBot, in.Forwarded = t.Admin, t.Mentioned, t.ReplyToBot, t.Forwarded
	}
	if a.net != nil {
		a.net.reset()
	}
	a.mu.Lock()
	a.plans, a.asks, a.usage = nil, nil, waeval.Usage{}
	a.mu.Unlock()
	timetable0, grades0, certs0, quiz0 := a.tools.timetable, a.tools.grades, a.tools.certs, len(*a.quiz)
	replies := Handle(ctx, a.s, in)
	var obs waeval.Observed
	for _, r := range replies {
		switch {
		case r.Text != "":
			obs.Replies = append(obs.Replies, r.Text)
		case r.Audio != nil:
			obs.Replies = append(obs.Replies, "(voice message)")
		case r.Document != nil:
			obs.Replies = append(obs.Replies, "(document "+r.Document.FileName+")")
		}
	}
	a.mu.Lock()
	obs.Tools = append(obs.Tools, a.plans...)
	obs.Tools = append(obs.Tools, a.asks...)
	a.mu.Unlock()
	if a.tools.timetable > timetable0 {
		obs.Tools = append(obs.Tools, waeval.ToolCall{Name: "timetable"})
	}
	if a.tools.grades > grades0 {
		obs.Tools = append(obs.Tools, waeval.ToolCall{Name: "grades"})
	}
	if a.tools.certs > certs0 {
		obs.Tools = append(obs.Tools, waeval.ToolCall{Name: "certificate"})
	}
	for _, q := range (*a.quiz)[quiz0:] {
		obs.Tools = append(obs.Tools, waeval.ToolCall{Name: "quiz", Params: map[string]any{"total": q.Count, "parts": q.Parts, "perPart": q.PerPart, "lang": q.Lang, "topic": q.Topic, "hasSource": q.Source != "" || len(q.Data) > 0}})
	}
	if a.mode == "v2" {
		a.mu.Lock()
		obs.Usage = a.usage
		a.mu.Unlock()
	} else if a.net != nil {
		usage, calls := a.net.take()
		obs.Usage = usage
		obs.Tools = append(obs.Tools, calls...)
	}
	if len(a.tools.submits) != 0 {
		return obs, fmt.Errorf("a certificate application was submitted without confirmation: %+v", a.tools.submits)
	}
	return obs, nil
}

// selectCases applies SIVA_WA_EVAL_CASES (id regexp) and SIVA_WA_EVAL_CATEGORIES (comma list).
func selectCases(t *testing.T, all []waeval.Case) []waeval.Case {
	idRe := regexp.MustCompile(envOr("SIVA_WA_EVAL_CASES", "."))
	cats := map[string]bool{}
	for _, c := range strings.Split(os.Getenv("SIVA_WA_EVAL_CATEGORIES"), ",") {
		if c = strings.TrimSpace(c); c != "" {
			cats[c] = true
		}
	}
	var out []waeval.Case
	for _, c := range all {
		if idRe.MatchString(c.ID) && (len(cats) == 0 || cats[c.Category]) {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		t.Fatal("the case filter matched nothing")
	}
	return out
}

func loadEval(t *testing.T) []waeval.Case {
	t.Helper()
	cases, err := waeval.Load(evalData)
	if err != nil {
		t.Fatal(err)
	}
	if bad := waeval.Validate(cases); len(bad) > 0 {
		t.Fatalf("evaluation set is malformed:\n%s", strings.Join(bad, "\n"))
	}
	return cases
}

// TestWAEvalPlumbing: the whole set through the real Handle with fake models. It guards the adapter and the set
// (every case can be opened and answered without an agent error); it says nothing about answer quality.
func TestWAEvalPlumbing(t *testing.T) {
	cases := loadEval(t)
	for _, mode := range []string{"agent", "legacy", "v2"} {
		t.Run(mode, func(t *testing.T) {
			a := newEvalAgent(t, mode, false)
			r := waeval.Run(context.Background(), a, cases, waeval.Options{Label: "plumbing-" + mode, Model: "fake", TurnTimeout: 30 * time.Second})
			if r.Cases != len(cases) || r.Errors != 0 || r.FailKinds["error"] != 0 {
				t.Fatalf("cases %d/%d, agent errors %d: %v", r.Cases, len(cases), r.Errors, r.FailKinds)
			}
		})
	}
}

// TestWAEval is the billable run against the real model. Skipped unless SIVA_WA_EVAL=1.
func TestWAEval(t *testing.T) {
	if os.Getenv("SIVA_WA_EVAL") != "1" {
		t.Skip("set SIVA_WA_EVAL=1 (and OPENAI_API_KEY / SIVA_WA_EVAL_MODEL) to run the billable evaluation")
	}
	mode := envOr("SIVA_WA_EVAL_MODE", "agent")
	if mode == "v2" {
		// the llm layer: LLM_PRIMARY / LLM_FALLBACK and the provider keys come from the environment
	} else {
		mode = envOr("SIVA_WA_EVAL_MODE", "agent")
	}
	for k, v := range map[string]string{"OPENAI_MODEL": os.Getenv("SIVA_WA_EVAL_MODEL"), "OPENAI_BASE_URL": os.Getenv("SIVA_WA_EVAL_BASE_URL"), "OPENAI_API_KEY": os.Getenv("SIVA_WA_EVAL_API_KEY")} {
		if v != "" && mode != "v2" {
			t.Setenv(k, v)
		}
	}
	if !chat.Ready() {
		t.Fatal("no model credential: set OPENAI_API_KEY or SIVA_WA_EVAL_API_KEY")
	}
	if mode != "agent" && mode != "legacy" && mode != "v2" {
		t.Fatalf("SIVA_WA_EVAL_MODE must be agent, legacy or v2, got %q", mode)
	}
	cases := selectCases(t, loadEval(t))
	label := envOr("SIVA_WA_EVAL_LABEL", chat.Model()+"-"+mode)
	a := newEvalAgent(t, mode, true)
	opt := waeval.Options{Label: label, Model: chat.Model(), KeepResults: true,
		OnCase: func(c waeval.CaseResult) {
			if !c.Pass {
				t.Logf("FAIL %s (%s)", c.ID, c.Category)
			}
		}}
	if j := waeval.JudgeFromEnv(); j != nil {
		opt.Judge = j
	}
	rep := waeval.Run(context.Background(), a, cases, opt)
	out := envOr("SIVA_WA_EVAL_OUT", filepath.Join(os.TempDir(), "wa-eval"))
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := rep.WriteJSON(filepath.Join(out, label+".json")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, label+".md"), []byte(rep.Markdown()), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("\n%s", rep.Markdown())
	if len(a.net.blocked) > 0 {
		t.Logf("blocked network hosts: %v", a.net.blocked)
	}
	if min := os.Getenv("SIVA_WA_EVAL_MIN_RATE"); min != "" {
		var m float64
		if _, err := fmt.Sscan(min, &m); err == nil && rep.Rate < m {
			t.Errorf("pass-rate %.1f%% is below SIVA_WA_EVAL_MIN_RATE=%.1f", rep.Rate, m)
		}
	}
}
