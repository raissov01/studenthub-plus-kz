package llm

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// Billable: SIVA_TEST_LIVE_LLM=1 plus keys in the environment. LIVE_MODELS is a comma list of provider:model specs
// (default: the layer's defaults). Every path (plain, system-cache, tools round trip, JSON, forced-schema, vision)
// must return HTTP 200 and a usable answer.
func TestLiveProviders(t *testing.T) {
	if os.Getenv("SIVA_TEST_LIVE_LLM") != "1" {
		t.Skip("set SIVA_TEST_LIVE_LLM=1 (and provider keys) to run live provider checks")
	}
	specs := strings.Split(os.Getenv("LIVE_MODELS"), ",")
	if os.Getenv("LIVE_MODELS") == "" {
		specs = []string{DefaultPrimary, DefaultFallback}
	}
	tools := []Tool{{Name: "weather", Description: "Current weather for a city.", Parameters: map[string]any{
		"type": "object", "properties": map[string]any{"city": map[string]any{"type": "string"}}, "required": []string{"city"}, "additionalProperties": false}}}
	png := "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
	for _, spec := range specs {
		pn, model := ParseSpec(spec)
		p := newProvider(OSEnv, pn, defaultHTTP)
		if p == nil || !p.Configured() {
			t.Errorf("%s: no key", spec)
			continue
		}
		run := func(name string, req Request, check func(Response) bool) {
			t.Run(spec+"/"+name, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
				defer cancel()
				start := time.Now()
				resp, err := p.Call(ctx, model, req)
				t.Logf("RESULT %s %s latency=%dms err=%v", spec, name, time.Since(start).Milliseconds(), err)
				if err != nil {
					t.Fatal(err)
				}
				if !check(resp) {
					t.Fatalf("unusable answer: text=%q calls=%v finish=%s", resp.Text, resp.ToolCalls, resp.FinishReason)
				}
			})
		}
		sys := []Message{{Role: "system", Text: "You are terse."}, {Role: "system", Text: "Today is a test."}}
		run("plain", Request{Messages: append(append([]Message{}, sys...), Message{Role: "user", Text: "Say hello in one word."}), MaxTokens: 200, Temperature: Temp(0.2)},
			func(r Response) bool { return strings.TrimSpace(r.Text) != "" })
		run("json_object", Request{JSON: true, MaxTokens: 300, Messages: append(append([]Message{}, sys...), Message{Role: "user", Text: `Return a JSON object {"lang":"kk","reply":"..."} greeting a student in Kazakh.`})},
			func(r Response) bool {
				var v map[string]any
				return json.Unmarshal([]byte(r.Text), &v) == nil && v["lang"] != nil
			})
		run("json_schema", Request{MaxTokens: 300, Schema: &Schema{Name: "plan", Strict: true, Schema: map[string]any{"type": "object", "additionalProperties": false,
			"required": []string{"lang", "reply"}, "properties": map[string]any{"lang": map[string]any{"type": "string"}, "reply": map[string]any{"type": "string"}}}},
			Messages: append(append([]Message{}, sys...), Message{Role: "user", Text: "Greet a student in Russian."})},
			func(r Response) bool {
				var v map[string]any
				return json.Unmarshal([]byte(r.Text), &v) == nil && v["reply"] != nil
			})
		run("tools_call", Request{Tools: tools, MaxTokens: 300, Messages: append(append([]Message{}, sys...), Message{Role: "user", Text: "What is the weather in Astana right now? Use the tool."})},
			func(r Response) bool {
				return len(r.ToolCalls) == 1 && r.ToolCalls[0].Name == "weather" && json.Valid([]byte(r.ToolCalls[0].Args))
			})
		run("tools_roundtrip", Request{Tools: tools, MaxTokens: 300, Messages: append(append([]Message{}, sys...),
			Message{Role: "user", Text: "Weather in Astana?"},
			Message{Role: "assistant", ToolCalls: []ToolCall{{ID: "call_1", Name: "weather", Args: `{"city":"Astana"}`}}},
			Message{Role: "tool", ToolCallID: "call_1", Text: "-5 C, snow"})},
			func(r Response) bool { return strings.TrimSpace(r.Text) != "" })
		run("no_tools_after_tools", Request{MaxTokens: 200, Messages: append(append([]Message{}, sys...),
			Message{Role: "user", Text: "Weather in Astana?"},
			Message{Role: "assistant", Text: "calling", ToolCalls: []ToolCall{{ID: "call_1", Name: "weather", Args: `{"city":"Astana"}`}}},
			Message{Role: "tool", ToolCallID: "call_1", Text: "-5 C, snow"})},
			func(r Response) bool { return strings.TrimSpace(r.Text) != "" })
		run("vision", Request{MaxTokens: 200, Messages: []Message{{Role: "user", Parts: []Part{{Text: "Describe this image in a few words."}, {ImageURL: png, Detail: "low"}}}}},
			func(r Response) bool { return strings.TrimSpace(r.Text) != "" })
	}
}
