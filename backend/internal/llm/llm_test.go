package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func msgs() []Message {
	return []Message{{Role: "system", Text: "static"}, {Role: "system", Text: "variable"}, {Role: "user", Text: "hi"}}
}

func TestOpenAIBodyNoToolsHasNoToolFields(t *testing.T) {
	for _, model := range []string{"gpt-4.1-mini", "gpt-5.4-mini"} {
		b := openAIBody(model, Request{Messages: msgs(), MaxTokens: 100, Temperature: Temp(0.2)}, "", 0)
		if _, ok := b["tools"]; ok {
			t.Errorf("%s: tools present", model)
		}
		if _, ok := b["tool_choice"]; ok {
			t.Errorf("%s: tool_choice present", model)
		}
	}
}

func TestOpenAIBodyModelFamilies(t *testing.T) {
	old := openAIBody("gpt-4.1-mini", Request{Messages: msgs(), MaxTokens: 100, Temperature: Temp(0.2)}, "", 0)
	if old["max_tokens"] != 100 || old["temperature"] != 0.2 || old["max_completion_tokens"] != nil {
		t.Errorf("gpt-4.1: %v", old)
	}
	for _, m := range []string{"gpt-5.4-mini", "gpt-5", "o3-mini", "o4-mini"} {
		n := openAIBody(m, Request{Messages: msgs(), MaxTokens: 100, Temperature: Temp(0.2)}, "none", 0)
		if n["max_completion_tokens"] != 100 || n["max_tokens"] != nil || n["temperature"] != nil {
			t.Errorf("%s: %v", m, n)
		}
	}
	if reasoningFamily("gpt-4.1") || reasoningFamily("gpt-4o") {
		t.Error("gpt-4 is not reasoning family")
	}
}

func TestOpenAIBodyToolsJSONSchema(t *testing.T) {
	tools := []Tool{{Name: "w", Description: "d", Parameters: map[string]any{"type": "object"}}}
	b := openAIBody("gpt-5.4-mini", Request{Messages: msgs(), Tools: tools}, "none", 0)
	if b["tool_choice"] != "auto" || len(b["tools"].([]map[string]any)) != 1 {
		t.Errorf("%v", b)
	}
	j := openAIBody("gpt-5.4-mini", Request{Messages: msgs(), JSON: true}, "none", 0)
	if j["response_format"].(map[string]string)["type"] != "json_object" {
		t.Errorf("%v", j)
	}
	s := openAIBody("gpt-5.4-mini", Request{Messages: msgs(), Schema: &Schema{Name: "x", Schema: map[string]any{"type": "object"}, Strict: true}}, "none", 0)
	if s["response_format"].(map[string]any)["type"] != "json_schema" {
		t.Errorf("%v", s)
	}
}

func TestOpenAIMessageParts(t *testing.T) {
	m := openAIMessage(Message{Role: "user", Parts: []Part{{Text: "t"}, {ImageURL: "data:image/jpeg;base64,AA", Detail: "high"}}})
	raw, _ := json.Marshal(m)
	if !strings.Contains(string(raw), `"image_url":{"detail":"high","url":"data:image/jpeg;base64,AA"}`) {
		t.Error(string(raw))
	}
}

func TestAnthropicBodyBasic(t *testing.T) {
	b := anthropicBody("claude-haiku-5-5", Request{Messages: msgs(), MaxTokens: 50, Temperature: Temp(0.2)})
	if _, ok := b["tools"]; ok {
		t.Error("tools present")
	}
	if _, ok := b["tool_choice"]; ok {
		t.Error("tool_choice present")
	}
	if _, ok := b["temperature"]; ok {
		t.Error("temperature must not be sent")
	}
	sys := b["system"].([]map[string]any)
	if len(sys) != 2 || sys[0]["cache_control"] == nil || sys[1]["cache_control"] != nil {
		t.Errorf("system %v", sys)
	}
	if b["max_tokens"] != 50 {
		t.Error("max_tokens")
	}
	m := b["messages"].([]map[string]any)
	if len(m) != 1 || m[0]["role"] != "user" {
		t.Errorf("%v", m)
	}
}

func TestAnthropicToolsRoundTrip(t *testing.T) {
	req := Request{Tools: []Tool{{Name: "weather", Description: "d", Parameters: map[string]any{"type": "object"}}}, Messages: []Message{
		{Role: "system", Text: "s"}, {Role: "user", Text: "q"},
		{Role: "assistant", ToolCalls: []ToolCall{{ID: "c1", Name: "weather", Args: `{"city":"A"}`}}},
		{Role: "tool", ToolCallID: "c1", Text: "sunny"},
	}}
	b := anthropicBody("m", req)
	raw, _ := json.Marshal(b)
	s := string(raw)
	for _, want := range []string{`"tool_choice":{"type":"auto"}`, `"input_schema"`, `"type":"tool_use"`, `"type":"tool_result"`, `"tool_use_id":"c1"`} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %s in %s", want, s)
		}
	}
	r, err := parseAnthropic("m", req, []byte(`{"content":[{"type":"text","text":"ok"},{"type":"tool_use","id":"t1","name":"weather","input":{"city":"B"}}],"stop_reason":"tool_use","usage":{"input_tokens":5,"output_tokens":3,"cache_read_input_tokens":2}}`))
	if err != nil || len(r.ToolCalls) != 1 || r.ToolCalls[0].Args != `{"city":"B"}` || r.FinishReason != "tool_calls" || r.Usage.PromptTokens != 7 || r.Usage.CachedTokens != 2 {
		t.Errorf("%+v %v", r, err)
	}
}

func TestAnthropicForcedToolJSON(t *testing.T) {
	sch := &Schema{Name: "plan", Schema: map[string]any{"type": "object"}}
	req := Request{Messages: msgs(), Schema: sch, JSON: true}
	b := anthropicBody("m", req)
	if b["tool_choice"].(map[string]string)["name"] != "plan" {
		t.Errorf("%v", b["tool_choice"])
	}
	r, err := parseAnthropic("m", req, []byte(`{"content":[{"type":"tool_use","id":"t","name":"plan","input":{"a":1}}],"stop_reason":"tool_use"}`))
	if err != nil || r.Text != `{"a":1}` || len(r.ToolCalls) != 0 || r.FinishReason != "stop" {
		t.Errorf("%+v %v", r, err)
	}
}

func TestAnthropicJSONWithoutSchemaExtracts(t *testing.T) {
	req := Request{Messages: msgs(), JSON: true}
	b := anthropicBody("m", req)
	if _, ok := b["tools"]; ok {
		t.Error("tools without schema")
	}
	if !strings.Contains(string(mustJSON(b["system"])), "valid JSON object") {
		t.Error("json instruction missing")
	}
	r, _ := parseAnthropic("m", req, []byte("{\"content\":[{\"type\":\"text\",\"text\":\"Here:\\n```json\\n{\\\"a\\\":\\\"}{\\\"}\\n```\"}],\"stop_reason\":\"end_turn\"}"))
	if r.Text != `{"a":"}{"}` {
		t.Errorf("%q", r.Text)
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

func TestAnthropicImageAndStop(t *testing.T) {
	b := anthropicBody("m", Request{Messages: []Message{{Role: "user", Parts: []Part{{Text: "x"}, {ImageURL: "data:image/png;base64,QQ=="}}}}})
	s := string(mustJSON(b))
	if !strings.Contains(s, `"media_type":"image/png"`) || !strings.Contains(s, `"data":"QQ=="`) {
		t.Error(s)
	}
	r, _ := parseAnthropic("m", Request{}, []byte(`{"content":[{"type":"text","text":"x"}],"stop_reason":"max_tokens"}`))
	if r.FinishReason != "length" {
		t.Error(r.FinishReason)
	}
}

func TestParseOpenAI(t *testing.T) {
	r, err := parseOpenAI("m", []byte(`{"choices":[{"finish_reason":"stop","message":{"content":"x","tool_calls":[{"id":"1","function":{"name":"n","arguments":"{}"}}]}}],"usage":{"prompt_tokens":4,"completion_tokens":2,"total_tokens":6,"prompt_tokens_details":{"cached_tokens":3}}}`))
	if err != nil || r.Text != "x" || r.FinishReason != "tool_calls" || r.Usage.CachedTokens != 3 || len(r.ToolCalls) != 1 {
		t.Errorf("%+v %v", r, err)
	}
	if _, err := parseOpenAI("m", []byte(`{"choices":[]}`)); err == nil {
		t.Error("no choices must fail")
	}
}

// --- router / fallback ---

type fake struct {
	name  string
	errs  []*Error
	calls int
	mu    sync.Mutex
}

func (f *fake) Name() string     { return f.name }
func (f *fake) Configured() bool { return true }
func (f *fake) Call(ctx context.Context, model string, req Request) (Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if len(f.errs) >= f.calls && f.errs[f.calls-1] != nil {
		e := *f.errs[f.calls-1]
		e.Provider, e.Model = f.name, model
		return Response{}, &e
	}
	return Response{Text: f.name, Provider: f.name, Model: model}, nil
}

func router(p, b *fake) (*Router, *[]string) {
	var logs []string
	r := &Router{Role: RoleDefault, Targets: []Target{{p, "m1"}}, Log: func(f string, a ...any) { logs = append(logs, f) }}
	if b != nil {
		r.Targets = append(r.Targets, Target{b, "m2"})
	}
	return r, &logs
}

func TestFallbackOnProviderFailures(t *testing.T) {
	for name, e := range map[string]*Error{
		"5xx": {Kind: "status", Status: 503}, "429": {Kind: "status", Status: 429}, "network": {Kind: "network"},
		"timeout": {Kind: "timeout"}, "401": {Kind: "status", Status: 401},
	} {
		p, b := &fake{name: "p", errs: []*Error{e}}, &fake{name: "b"}
		r, _ := router(p, b)
		resp, err := r.Complete(context.Background(), Request{})
		if err != nil || resp.Text != "b" || p.calls != 1 || b.calls != 1 {
			t.Errorf("%s: %+v %v", name, resp, err)
		}
	}
}

func TestNoFallbackOn400(t *testing.T) {
	p, b := &fake{name: "p", errs: []*Error{{Kind: "status", Status: 400, Code: "invalid_request_error"}}}, &fake{name: "b"}
	r, logs := router(p, b)
	_, err := r.Complete(context.Background(), Request{})
	if err == nil || b.calls != 0 {
		t.Fatalf("err %v backup calls %d", err, b.calls)
	}
	if len(*logs) != 1 || !strings.Contains((*logs)[0], "FAIL") || strings.Contains((*logs)[0], "fallback=") {
		t.Errorf("%v", *logs)
	}
}

func TestParseErrorNoFallbackAndBothFail(t *testing.T) {
	p, b := &fake{name: "p", errs: []*Error{{Kind: "parse"}}}, &fake{name: "b"}
	r, _ := router(p, b)
	if _, err := r.Complete(context.Background(), Request{}); err == nil || b.calls != 0 {
		t.Error("parse must not fall back")
	}
	p, b = &fake{name: "p", errs: []*Error{{Kind: "status", Status: 500}}}, &fake{name: "b", errs: []*Error{{Kind: "status", Status: 500}}}
	r, _ = router(p, b)
	if _, err := r.Complete(context.Background(), Request{}); err == nil || p.calls != 1 || b.calls != 1 {
		t.Errorf("one fallback only: %v %d %d", err, p.calls, b.calls)
	}
}

func TestOffWhenNoTargets(t *testing.T) {
	if _, err := (&Router{}).Complete(context.Background(), Request{}); err != ErrOff {
		t.Error(err)
	}
}

func TestLogHasNoMessageText(t *testing.T) {
	p, b := &fake{name: "p", errs: []*Error{{Kind: "status", Status: 500}}}, &fake{name: "b"}
	r, logs := router(p, b)
	_, _ = r.Complete(context.Background(), Request{Messages: []Message{{Role: "user", Text: "SECRET-TEXT"}}})
	for _, l := range *logs {
		if strings.Contains(l, "SECRET") {
			t.Error(l)
		}
	}
}

func TestHungPrimaryTimesOutToBackup(t *testing.T) {
	release := make(chan struct{})
	hang := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer hang.Close()
	defer close(release)
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"content":[{"type":"text","text":"backup"}],"stop_reason":"end_turn"}`)
	}))
	defer ok.Close()
	r := &Router{Log: func(string, ...any) {}, Targets: []Target{
		{&OpenAI{Key: "k", BaseURL: hang.URL, HTTP: http.DefaultClient}, "gpt-5.4-mini"},
		{&Anthropic{Key: "k", BaseURL: ok.URL, HTTP: http.DefaultClient}, "claude-haiku-5-5"}}}
	resp, err := r.Complete(context.Background(), Request{Messages: msgs(), Timeout: 100 * time.Millisecond})
	if err != nil || resp.Text != "backup" || resp.Provider != "anthropic" {
		t.Errorf("%+v %v", resp, err)
	}
}

func TestEndToEndHeadersAndStatusMapping(t *testing.T) {
	var hdr http.Header
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hdr, path = r.Header.Clone(), r.URL.Path
		w.WriteHeader(400)
		_, _ = io.WriteString(w, `{"error":{"type":"invalid_request_error","message":"echo SECRET"}}`)
	}))
	defer srv.Close()
	a := &Anthropic{Key: "ak", BaseURL: srv.URL, HTTP: http.DefaultClient}
	_, err := a.Call(context.Background(), "m", Request{Messages: msgs()})
	le, _ := err.(*Error)
	if le == nil || le.Status != 400 || le.Fallbackable() || le.Code != "invalid_request_error" || strings.Contains(le.Error(), "SECRET") {
		t.Fatalf("%+v", err)
	}
	if hdr.Get("x-api-key") != "ak" || hdr.Get("anthropic-version") == "" || path != "/v1/messages" {
		t.Errorf("%v %s", hdr, path)
	}
}

func TestConfigSpecsAndNew(t *testing.T) {
	env := func(m map[string]string) Env { return func(k string) string { return m[k] } }
	p, f := Specs(env(nil), RoleDefault, "")
	if p != DefaultPrimary || f != DefaultFallback {
		t.Errorf("%s %s", p, f)
	}
	p, _ = Specs(env(map[string]string{"OPENAI_MODEL": "gpt-4.1-mini"}), RoleDefault, "")
	if p != "openai:gpt-4.1-mini" {
		t.Error(p)
	}
	p, _ = Specs(env(map[string]string{"LLM_PRIMARY": "openai:a", "OPENAI_MODEL": "legacy", "LLM_PLANNER": "anthropic:x"}), RolePlanner, "")
	if p != "anthropic:x" {
		t.Error(p)
	}
	p, _ = Specs(env(map[string]string{"OPENAI_VISION_MODEL": "gpt-4o"}), RoleVision, "")
	if p != "openai:gpt-4o" {
		t.Error(p)
	}
	_, f = Specs(env(map[string]string{"LLM_FALLBACK": "off"}), RoleDefault, "")
	if f != "" {
		t.Error(f)
	}
	if pr, m := ParseSpec("gpt-4.1"); pr != "openai" || m != "gpt-4.1" {
		t.Error(pr, m)
	}
	// no anthropic key: fallback disabled
	r := New(env(map[string]string{"OPENAI_API_KEY": "k"}), RoleDefault, "", nil)
	if len(r.Targets) != 1 || r.Targets[0].Model != "gpt-5.4-mini" {
		t.Errorf("%+v", r.Targets)
	}
	r = New(env(map[string]string{"OPENAI_API_KEY": "k", "ANTHROPIC_API_KEY": "a"}), RoleDefault, "", nil)
	if len(r.Targets) != 2 || r.Targets[1].Provider.Name() != "anthropic" {
		t.Errorf("%+v", r.Targets)
	}
	if New(env(nil), RoleDefault, "", nil).Configured() {
		t.Error("no keys must be off")
	}
}

func TestAnthropicToolHistoryWithoutToolsIsFlattened(t *testing.T) {
	b := anthropicBody("m", Request{Messages: []Message{{Role: "user", Text: "q"},
		{Role: "assistant", ToolCalls: []ToolCall{{ID: "c", Name: "w", Args: "{}"}}}, {Role: "tool", ToolCallID: "c", Text: "r"}}})
	s := string(mustJSON(b))
	if strings.Contains(s, "tool_use") || strings.Contains(s, "tool_result") {
		t.Error(s)
	}
}

func TestReasoningEffortAndBudget(t *testing.T) {
	cases := []struct {
		model string
		tools bool
		want  string
	}{{"gpt-5.4-mini", false, "none"}, {"gpt-5.4-mini", true, "none"}, {"gpt-5.1", false, "none"}, {"gpt-5-mini", false, "minimal"},
		{"gpt-5-mini", true, ""}, {"o3-mini", false, ""}, {"gpt-4.1-mini", false, ""}}
	for _, c := range cases {
		if got := reasoningEffort(c.model, c.tools, ""); got != c.want {
			t.Errorf("%s tools=%v: %q want %q", c.model, c.tools, got, c.want)
		}
	}
	if reasoningEffort("gpt-5.4-mini", false, "off") != "" || reasoningEffort("gpt-5.4-mini", true, "low") != "" || reasoningEffort("gpt-5.4-mini", false, "low") != "low" {
		t.Error("override")
	}
	// none: the cap is the caller's; any thinking: the caller's cap plus the reserve; a retry adds more
	if b := openAIBody("gpt-5.4-mini", Request{Messages: msgs(), MaxTokens: 900}, "none", 0); b["max_completion_tokens"] != 900 || b["reasoning_effort"] != "none" {
		t.Errorf("%v", b)
	}
	if b := openAIBody("o3-mini", Request{Messages: msgs(), MaxTokens: 900}, "", 0); b["max_completion_tokens"] != 900+reasoningReserve || b["reasoning_effort"] != nil {
		t.Errorf("%v", b)
	}
	if b := openAIBody("gpt-4.1", Request{Messages: msgs(), MaxTokens: 900}, "none", 0); b["reasoning_effort"] != nil {
		t.Error("non-reasoning model got effort")
	}
}

func TestOpenAIRetriesAfterExhaustedReasoningBudget(t *testing.T) {
	var caps []float64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		caps = append(caps, b["max_completion_tokens"].(float64))
		if len(caps) == 1 {
			_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"length","message":{"content":""}}],"usage":{"prompt_tokens":50,"completion_tokens":100,"total_tokens":150,"completion_tokens_details":{"reasoning_tokens":100}}}`)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"content":"ok"}}],"usage":{"prompt_tokens":50,"completion_tokens":30,"total_tokens":80,"completion_tokens_details":{"reasoning_tokens":5}}}`)
	}))
	defer srv.Close()
	o := &OpenAI{Key: "k", BaseURL: srv.URL, HTTP: http.DefaultClient, Effort: "low"}
	r, err := o.Call(context.Background(), "gpt-5.4-mini", Request{Messages: msgs(), MaxTokens: 100})
	if err != nil || r.Text != "ok" || len(caps) != 2 || caps[1] <= caps[0] {
		t.Errorf("%+v %v %v", r, err, caps)
	}
	// both calls were paid for: the first one's tokens are not dropped
	if u := r.Usage; u.PromptTokens != 100 || u.CompletionTokens != 130 || u.TotalTokens != 230 || u.ReasoningTokens != 105 {
		t.Errorf("usage not summed: %+v", u)
	}
	// a provider that omits completion_tokens_details still gets the retry
	caps = nil
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		caps = append(caps, b["max_completion_tokens"].(float64))
		if len(caps) == 1 {
			_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"length","message":{"content":""}}],"usage":{"completion_tokens":100}}`)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"content":"ok"}}]}`)
	}))
	defer srv2.Close()
	o2 := &OpenAI{Key: "k", BaseURL: srv2.URL, HTTP: http.DefaultClient, Effort: "low"}
	if r, err := o2.Call(context.Background(), "gpt-5.4-mini", Request{Messages: msgs(), MaxTokens: 100}); err != nil || r.Text != "ok" || len(caps) != 2 {
		t.Errorf("no details: %+v %v %v", r, err, caps)
	}
	// a plain model that ends empty at the cap is not a reasoning case: no retry
	caps = nil
	srv3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		caps = append(caps, 1)
		_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"length","message":{"content":""}}],"usage":{"completion_tokens":100}}`)
	}))
	defer srv3.Close()
	o3 := &OpenAI{Key: "k", BaseURL: srv3.URL, HTTP: http.DefaultClient}
	if _, err := o3.Call(context.Background(), "gpt-4.1-mini", Request{Messages: msgs(), MaxTokens: 100}); err != nil || len(caps) != 1 {
		t.Errorf("gpt-4.1 retried: %v %v", err, caps)
	}
}

func TestOpenAIDropsRefusedReasoningEffort(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		n++
		if b["reasoning_effort"] != nil {
			w.WriteHeader(400)
			_, _ = io.WriteString(w, `{"error":{"type":"invalid_request_error","code":"unsupported_value","param":"reasoning_effort","message":"x"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"content":"ok"}}]}`)
	}))
	defer srv.Close()
	o := &OpenAI{Key: "k", BaseURL: srv.URL, HTTP: http.DefaultClient}
	r, err := o.Call(context.Background(), "gpt-5.4-mini", Request{Messages: msgs()})
	if err != nil || r.Text != "ok" || n != 2 {
		t.Errorf("%+v %v %d", r, err, n)
	}
}
