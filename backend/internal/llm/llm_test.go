package llm

import (
	"context"
	"encoding/json"
	"fmt"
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
		b := openAIBody(model, Request{Messages: msgs(), MaxTokens: 100, Temperature: Temp(0.2)})
		if _, ok := b["tools"]; ok {
			t.Errorf("%s: tools present", model)
		}
		if _, ok := b["tool_choice"]; ok {
			t.Errorf("%s: tool_choice present", model)
		}
	}
}

func TestOpenAIBodyModelFamilies(t *testing.T) {
	old := openAIBody("gpt-4.1-mini", Request{Messages: msgs(), MaxTokens: 100, Temperature: Temp(0.2)})
	if old["max_tokens"] != 100 || old["temperature"] != 0.2 || old["max_completion_tokens"] != nil {
		t.Errorf("gpt-4.1: %v", old)
	}
	for _, m := range []string{"gpt-5.4-mini", "gpt-5", "o3-mini", "o4-mini"} {
		n := openAIBody(m, Request{Messages: msgs(), MaxTokens: 100, Temperature: Temp(0.2)})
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
	b := openAIBody("gpt-5.4-mini", Request{Messages: msgs(), Tools: tools})
	if b["tool_choice"] != "auto" || len(b["tools"].([]map[string]any)) != 1 {
		t.Errorf("%v", b)
	}
	j := openAIBody("gpt-5.4-mini", Request{Messages: msgs(), JSON: true})
	if j["response_format"].(map[string]string)["type"] != "json_object" {
		t.Errorf("%v", j)
	}
	s := openAIBody("gpt-5.4-mini", Request{Messages: msgs(), Schema: &Schema{Name: "x", Schema: map[string]any{"type": "object"}, Strict: true}})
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

// The agent runs on Anthropic's haiku with OpenAI as its own backup, while every other role keeps OpenAI first.
func TestRoleSpecificFallbackForThePlanner(t *testing.T) {
	m := map[string]string{"OPENAI_API_KEY": "k", "ANTHROPIC_API_KEY": "a", "LLM_PRIMARY": "openai:gpt-5.4-mini", "LLM_FALLBACK": "anthropic:claude-haiku-5-5",
		"LLM_PLANNER": "anthropic:claude-haiku-5-5", "LLM_PLANNER_FALLBACK": "openai:gpt-5.4-mini"}
	env := func(k string) string { return m[k] }
	p, f := Specs(env, RolePlanner, "")
	if p != "anthropic:claude-haiku-5-5" || f != "openai:gpt-5.4-mini" {
		t.Fatalf("planner: %s %s", p, f)
	}
	r := New(env, RolePlanner, "", nil)
	if len(r.Targets) != 2 || r.Targets[0].Provider.Name() != "anthropic" || r.Targets[1].Provider.Name() != "openai" {
		t.Fatalf("planner targets %+v", r.Targets)
	}
	for _, role := range []Role{RoleDefault, RoleVision} {
		p, f := Specs(env, role, "")
		if p != "openai:gpt-5.4-mini" || f != "anthropic:claude-haiku-5-5" {
			t.Fatalf("%s: %s %s", role, p, f)
		}
	}
	m["LLM_PLANNER_FALLBACK"] = "off"
	if _, f := Specs(env, RolePlanner, ""); f != "" {
		t.Fatalf("an explicit off must disable the planner backup: %q", f)
	}
}

func TestAnthropicEffortAndSecondCacheBreakpoint(t *testing.T) {
	req := Request{Messages: []Message{{Role: "system", Text: "static"}, {Role: "system", Text: "dynamic"}, {Role: "user", Text: "a"}, {Role: "assistant", Text: "b"}, {Role: "user", Text: "c"}}, Effort: "low", CacheHistory: true}
	b := anthropicBody("claude-haiku-5-5", req)
	oc, _ := b["output_config"].(map[string]any)
	if oc["effort"] != "low" {
		t.Fatalf("effort not sent: %v", b["output_config"])
	}
	system, _ := b["system"].([]map[string]any)
	if len(system) == 0 || system[0]["cache_control"] == nil {
		t.Fatal("the static prefix lost its cache breakpoint")
	}
	msgs, _ := b["messages"].([]map[string]any)
	last, _ := msgs[len(msgs)-1]["content"].([]map[string]any)
	if len(last) == 0 || last[len(last)-1]["cache_control"] == nil {
		t.Fatalf("the history lacks the second cache breakpoint: %v", msgs[len(msgs)-1])
	}
	// without the flags neither field is sent
	b = anthropicBody("claude-haiku-5-5", Request{Messages: []Message{{Role: "user", Text: "x"}}})
	if _, ok := b["output_config"]; ok {
		t.Error("output_config must be absent without an effort")
	}
	msgs, _ = b["messages"].([]map[string]any)
	if blocks, _ := msgs[0]["content"].([]map[string]any); blocks[len(blocks)-1]["cache_control"] != nil {
		t.Error("no history breakpoint expected")
	}
}

func TestAnthropicRefusalAndEmptyAnswerFallBackToTheBackup(t *testing.T) {
	for name, body := range map[string]string{
		"refusal": `{"content":[{"type":"text","text":"I can't help with that"}],"stop_reason":"refusal","usage":{}}`,
		"empty":   `{"content":[],"stop_reason":"end_turn","usage":{}}`,
	} {
		_, err := parseAnthropic("claude-haiku-5-5", Request{}, []byte(body))
		le, ok := err.(*Error)
		if !ok || le.Kind != "refusal" || !le.Fallbackable() {
			t.Errorf("%s: %v", name, err)
		}
	}
	// a tool call without text is a normal answer
	if _, err := parseAnthropic("m", Request{}, []byte(`{"content":[{"type":"tool_use","id":"1","name":"t","input":{}}],"stop_reason":"tool_use","usage":{}}`)); err != nil {
		t.Errorf("tool_use must pass: %v", err)
	}
	p, b := &fake{name: "p", errs: []*Error{{Kind: "refusal"}}}, &fake{name: "b"}
	r, _ := router(p, b)
	resp, err := r.Complete(context.Background(), Request{})
	if err != nil || resp.Text != "b" || p.calls != 1 || b.calls != 1 {
		t.Fatalf("a refusal must go to the backup once: %+v %v", resp, err)
	}
}

func TestEffortIsSentOnlyToModelsThatKnowIt(t *testing.T) {
	for model, want := range map[string]bool{"claude-haiku-5-5": true, "claude-sonnet-5-5": true, "claude-opus-5-1": true, "claude-haiku-4-5": false, "claude-3-5-haiku": false, "claude-sonnet-4": false} {
		b := anthropicBody(model, Request{Messages: []Message{{Role: "user", Text: "x"}}, Effort: "xhigh"})
		_, has := b["output_config"]
		if has != want {
			t.Errorf("%s: output_config=%v want %v", model, has, want)
		}
	}
	b := anthropicBody("claude-haiku-5-5", Request{Messages: []Message{{Role: "user", Text: "x"}}, Effort: "xhigh"})
	if oc, _ := b["output_config"].(map[string]any); oc["effort"] != "xhigh" {
		t.Fatalf("xhigh must be passed as it is: %v", b["output_config"])
	}
}

// anthropicRoles is the role sequence of a built Anthropic request.
func anthropicRoles(b map[string]any) []string {
	var roles []string
	for _, m := range b["messages"].([]map[string]any) {
		roles = append(roles, m["role"].(string))
	}
	return roles
}

func TestAnthropicBodyBlankFinalUserTurnStillEndsWithTheUser(t *testing.T) {
	// The API answers 400 to «messages: []» and to a conversation that ends with the assistant. A blank final user turn
	// (silently dropped as an empty block) must not produce either.
	for name, req := range map[string]Request{
		"no history":   {Messages: []Message{{Role: "system", Text: "s"}, {Role: "user", Text: "  "}}},
		"with history": {Messages: []Message{{Role: "system", Text: "s"}, {Role: "user", Text: "сәлем"}, {Role: "assistant", Text: "Сәлем!"}, {Role: "user", Text: ""}}},
		"with tools":   {Messages: []Message{{Role: "user", Text: "q"}, {Role: "assistant", Text: "a"}, {Role: "user"}}, Tools: []Tool{{Name: "no_reply"}}},
	} {
		b := anthropicBody("claude-haiku-5-5", req)
		roles := anthropicRoles(b)
		if len(roles) == 0 || roles[0] != "user" || roles[len(roles)-1] != "user" {
			t.Errorf("%s: roles %v", name, roles)
		}
		for _, m := range b["messages"].([]map[string]any) {
			for _, blk := range m["content"].([]map[string]any) {
				if txt, ok := blk["text"].(string); ok && strings.TrimSpace(txt) == "" {
					t.Errorf("%s: an empty text block was sent", name)
				}
			}
		}
	}
}

func TestAnthropicBodyKeepsAnIntendedTrailingAssistantTurnAndMergesUserTurns(t *testing.T) {
	// a caller that ends with its own assistant turn is not changed (the fix is only for a dropped user turn)
	b := anthropicBody("m", Request{Messages: []Message{{Role: "user", Text: "q"}, {Role: "assistant", Text: "prefill"}}})
	if roles := anthropicRoles(b); len(roles) != 2 || roles[1] != "assistant" {
		t.Errorf("roles %v", roles)
	}
	// two user turns in a row (an assistant turn dropped from the history) become one user message with both texts
	b = anthropicBody("m", Request{Messages: []Message{{Role: "user", Text: "бірінші"}, {Role: "user", Text: "екінші"}}})
	ms := b["messages"].([]map[string]any)
	if len(ms) != 1 || ms[0]["role"] != "user" || len(ms[0]["content"].([]map[string]any)) != 2 {
		t.Errorf("messages %+v", ms)
	}
}

func TestStatus4xxKeepsTheProvidersMessageForTheLog(t *testing.T) {
	long := strings.Repeat("x", 400)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		_, _ = io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"messages: at least one message is required\nsecond line `+long+`"}}`)
	}))
	defer srv.Close()
	var lines []string
	r := &Router{Role: RolePlanner, Log: func(f string, a ...any) { lines = append(lines, fmt.Sprintf(f, a...)) },
		Targets: []Target{{&Anthropic{Key: "k", BaseURL: srv.URL, HTTP: http.DefaultClient}, "claude-haiku-5-5"}}}
	_, err := r.Complete(context.Background(), Request{Messages: []Message{{Role: "user", Text: "SECRET-TEXT"}}})
	le, _ := err.(*Error)
	if le == nil || le.Status != 400 || !strings.HasPrefix(le.Message, "messages: at least one message is required second line") ||
		strings.ContainsAny(le.Message, "\n\r") || len([]rune(le.Message)) > 200 {
		t.Fatalf("message %q err %v", le.Message, err)
	}
	if strings.Contains(le.Error(), "at least one") {
		t.Error("the provider's message must not leak into Error() (it is printed by callers)")
	}
	if len(lines) != 1 || !strings.Contains(lines[0], "FAIL") || !strings.Contains(lines[0], `msg="messages: at least one message is required`) || strings.Contains(lines[0], "SECRET") {
		t.Fatalf("log: %v", lines)
	}
}

func TestStatus5xxLogHasNoProviderMessage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		_, _ = io.WriteString(w, `{"error":{"type":"api_error","message":"internal"}}`)
	}))
	defer srv.Close()
	_, err := (&Anthropic{Key: "k", BaseURL: srv.URL, HTTP: http.DefaultClient}).Call(context.Background(), "m", Request{Messages: msgs()})
	if le, _ := err.(*Error); le == nil || le.Status != 500 || le.Message != "" {
		t.Fatalf("%+v", err)
	}
}

func TestStatusMessageIsLoggedOnlyForRequestErrors(t *testing.T) {
	for status, keep := range map[int]bool{400: true, 404: true, 422: true, 401: false, 403: false, 429: false, 409: false} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"error":{"type":"x","message":"Incorrect API key provided: sk-abc***xyz for org-123"}}`)
		}))
		_, err := (&Anthropic{Key: "k", BaseURL: srv.URL, HTTP: http.DefaultClient}).Call(context.Background(), "m", Request{Messages: msgs()})
		srv.Close()
		le, _ := err.(*Error)
		if le == nil || le.Status != status || (le.Message != "") != keep {
			t.Errorf("%d: %+v", status, err)
		}
	}
}

// The expert role is an opt-in: no LLM_EXPERT means no target, whatever else is configured.
func TestExpertRoleHasNoDefaultAndInheritsNothing(t *testing.T) {
	m := map[string]string{"OPENAI_API_KEY": "k", "ANTHROPIC_API_KEY": "a", "LLM_PRIMARY": "openai:gpt-5.4-mini", "OPENAI_MODEL": "legacy",
		"LLM_FALLBACK": "anthropic:claude-haiku-5-5", "LLM_PLANNER": "anthropic:claude-haiku-5-5"}
	env := func(k string) string { return m[k] }
	if p, f := Specs(env, RoleExpert, ""); p != "" || f != "" {
		t.Fatalf("unset expert must have no specs: %q %q", p, f)
	}
	if New(env, RoleExpert, "", nil).Configured() {
		t.Fatal("unset LLM_EXPERT must not be configured")
	}
	m["LLM_EXPERT_FALLBACK"] = "openai:gpt-5.4-mini"
	if New(env, RoleExpert, "", nil).Configured() {
		t.Fatal("a backup without a primary must not configure the role")
	}
	delete(m, "LLM_EXPERT_FALLBACK")
	m["LLM_EXPERT"] = "anthropic:claude-sonnet-5-5"
	r := New(env, RoleExpert, "", nil)
	if len(r.Targets) != 1 || r.Targets[0].Provider.Name() != "anthropic" || r.Targets[0].Model != "claude-sonnet-5-5" {
		t.Fatalf("exactly the expert must be a target: %+v", r.Targets)
	}
	m["LLM_EXPERT_FALLBACK"] = "openai:gpt-5.4"
	r = New(env, RoleExpert, "", nil)
	if len(r.Targets) != 2 || r.Targets[1].Provider.Name() != "openai" || r.Targets[1].Model != "gpt-5.4" {
		t.Fatalf("LLM_EXPERT_FALLBACK must add the second target: %+v", r.Targets)
	}
	m["LLM_EXPERT_FALLBACK"] = "off"
	if r = New(env, RoleExpert, "", nil); len(r.Targets) != 1 {
		t.Fatalf("off disables the backup: %+v", r.Targets)
	}
}
