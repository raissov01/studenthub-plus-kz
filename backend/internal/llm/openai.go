package llm

import (
	"context"
	"encoding/json"
	"log"
	"strings"
)

// OpenAI is the chat/completions adapter (also any OpenAI-compatible base URL).
type OpenAI struct {
	Key     string
	BaseURL string
	HTTP    Doer
	// Effort overrides reasoning_effort ("" = automatic, "off" = never send).
	Effort string
}

func (o *OpenAI) Name() string     { return "openai" }
func (o *OpenAI) Configured() bool { return o.Key != "" }

// reasoningFamily: GPT-5 and the o-series take max_completion_tokens (it also pays for hidden reasoning) and reject
// a non-default temperature.
func reasoningFamily(model string) bool {
	m := strings.ToLower(model)
	if i := strings.LastIndex(m, "/"); i >= 0 {
		m = m[i+1:]
	}
	if strings.HasPrefix(m, "gpt-5") {
		return true
	}
	for _, p := range []string{"o1", "o3", "o4"} {
		if m == p || strings.HasPrefix(m, p+"-") {
			return true
		}
	}
	return false
}

// reasoningReserve is added to a reasoning model's token cap when it may think: hidden reasoning tokens are paid
// from max_completion_tokens, so a cap sized for a plain model would end in an empty or cut answer.
const reasoningReserve = 1024

// reasoningEffort is the reasoning_effort to send for a model ("" = send none). Verified against the live API:
// gpt-5.<n>=1 (5.1, 5.4 ...) accepts "none" together with tools, JSON and vision; "minimal" is refused there.
// The older gpt-5 / mini / nano accept "minimal", but not together with tools. An explicit LLM_REASONING_EFFORT
// ("off" = never send) wins.
func reasoningEffort(model string, hasTools bool, override string) string {
	switch strings.ToLower(override) {
	case "off":
		return ""
	case "":
	default:
		if hasTools && override != "none" {
			return ""
		}
		return override
	}
	if !reasoningFamily(model) {
		return ""
	}
	m := strings.ToLower(model)
	if i := strings.LastIndex(m, "/"); i >= 0 {
		m = m[i+1:]
	}
	if rest, ok := strings.CutPrefix(m, "gpt-5."); ok && rest != "" && rest[0] >= '1' && rest[0] <= '9' {
		return "none"
	}
	if strings.HasPrefix(m, "gpt-5") {
		if hasTools {
			return ""
		}
		return "minimal"
	}
	return "" // o-series: effort cannot be turned down this far, only the budget grows
}

// openAIBody builds the request body. The model decides the token and temperature fields; tools and tool_choice
// are present only when tools are offered. effort "" sends no reasoning_effort; extra is added to a reasoning
// model's token cap (the retry after an exhausted budget).
func openAIBody(model string, req Request, effort string, extra int) map[string]any {
	msgs := make([]map[string]any, 0, len(req.Messages))
	for _, m := range req.Messages {
		msgs = append(msgs, openAIMessage(m))
	}
	body := map[string]any{"model": model, "messages": msgs}
	max := defaultMax(req.MaxTokens)
	if reasoningFamily(model) {
		if effort != "none" {
			max += reasoningReserve
		}
		body["max_completion_tokens"] = max + extra
		if effort != "" {
			body["reasoning_effort"] = effort
		}
	} else {
		body["max_tokens"] = max
		if req.Temperature != nil {
			body["temperature"] = *req.Temperature
		}
	}
	if len(req.Tools) > 0 {
		specs := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			fn := map[string]any{"name": t.Name, "description": t.Description}
			if t.Parameters != nil {
				fn["parameters"] = t.Parameters
			}
			specs = append(specs, map[string]any{"type": "function", "function": fn})
		}
		body["tools"] = specs
		body["tool_choice"] = "auto"
	}
	switch {
	case req.Schema != nil && req.Schema.Strict:
		name := req.Schema.Name
		if name == "" {
			name = "answer"
		}
		body["response_format"] = map[string]any{"type": "json_schema", "json_schema": map[string]any{"name": name, "strict": true, "schema": req.Schema.Schema}}
	case req.JSON || req.Schema != nil:
		body["response_format"] = map[string]string{"type": "json_object"}
	}
	return body
}

func openAIMessage(m Message) map[string]any {
	out := map[string]any{"role": m.Role}
	if m.Role == "tool" {
		out["tool_call_id"] = m.ToolCallID
		out["content"] = m.Text
		return out
	}
	if len(m.Parts) > 0 {
		parts := make([]map[string]any, 0, len(m.Parts))
		for _, p := range m.Parts {
			if p.ImageURL != "" {
				img := map[string]any{"url": p.ImageURL}
				if p.Detail != "" {
					img["detail"] = p.Detail
				}
				parts = append(parts, map[string]any{"type": "image_url", "image_url": img})
			} else {
				parts = append(parts, map[string]any{"type": "text", "text": p.Text})
			}
		}
		out["content"] = parts
	} else {
		out["content"] = m.Text
	}
	if len(m.ToolCalls) > 0 {
		raw := make([]map[string]any, 0, len(m.ToolCalls))
		for _, tc := range m.ToolCalls {
			raw = append(raw, map[string]any{"id": tc.ID, "type": "function", "function": map[string]any{"name": tc.Name, "arguments": tc.Args}})
		}
		out["tool_calls"] = raw
	}
	return out
}

type openAIReply struct {
	Choices []struct {
		FinishReason string `json:"finish_reason"`
		Message      struct {
			Content   string `json:"content"`
			ToolCalls []struct {
				ID       string `json:"id"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens        int `json:"prompt_tokens"`
		CompletionTokens    int `json:"completion_tokens"`
		TotalTokens         int `json:"total_tokens"`
		PromptTokensDetails struct {
			CachedTokens int `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
		CompletionTokensDetails struct {
			ReasoningTokens int `json:"reasoning_tokens"`
		} `json:"completion_tokens_details"`
	} `json:"usage"`
}

func parseOpenAI(model string, b []byte) (Response, error) {
	var d openAIReply
	if err := json.Unmarshal(b, &d); err != nil || len(d.Choices) == 0 {
		return Response{}, &Error{Provider: "openai", Model: model, Kind: "parse", Err: err}
	}
	c := d.Choices[0]
	r := Response{Text: c.Message.Content, FinishReason: c.FinishReason, Provider: "openai", Model: model, Usage: Usage{
		PromptTokens: d.Usage.PromptTokens, CompletionTokens: d.Usage.CompletionTokens, TotalTokens: d.Usage.TotalTokens,
		CachedTokens: d.Usage.PromptTokensDetails.CachedTokens, ReasoningTokens: d.Usage.CompletionTokensDetails.ReasoningTokens}}
	for _, tc := range c.Message.ToolCalls {
		r.ToolCalls = append(r.ToolCalls, ToolCall{ID: tc.ID, Name: tc.Function.Name, Args: tc.Function.Arguments})
	}
	if len(r.ToolCalls) > 0 && (r.FinishReason == "" || r.FinishReason == "stop") {
		r.FinishReason = "tool_calls"
	}
	return r, nil
}

// Effort is LLM_REASONING_EFFORT (tests set it directly); "" = automatic per model.
func (o *OpenAI) effortSetting() string {
	if o.Effort != "" {
		return o.Effort
	}
	return OSEnv("LLM_REASONING_EFFORT")
}

func (o *OpenAI) Call(ctx context.Context, model string, req Request) (Response, error) {
	base := strings.TrimRight(o.BaseURL, "/")
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	url := base + "/chat/completions"
	hdr := map[string]string{"Authorization": "Bearer " + o.Key}
	effort := reasoningEffort(model, len(req.Tools) > 0, o.effortSetting())
	extra := 0
	var spent Usage // usage of the calls already made (a retried call still cost tokens)
	for attempt := 0; ; attempt++ {
		b, err := post(ctx, o.HTTP, "openai", model, url, hdr, openAIBody(model, req, effort, extra))
		if err != nil {
			// a model that does not take our reasoning_effort: ask again without it (a body we built is otherwise valid)
			if le, ok := err.(*Error); ok && le.Status == 400 && effort != "" && strings.Contains(le.Code, "reasoning_effort") && attempt < 2 {
				log.Printf("llm: provider=openai model=%s reasoning_effort=%s refused (%s), retrying without it", model, effort, le.Code)
				effort = ""
				continue
			}
			return Response{}, err
		}
		r, err := parseOpenAI(model, b)
		if err != nil {
			return r, err
		}
		r.Usage = spent.Add(r.Usage)
		// the hidden reasoning ate the whole cap and left no answer: say so and ask once more with a larger cap
		if r.FinishReason == "length" && strings.TrimSpace(r.Text) == "" && len(r.ToolCalls) == 0 && reasoningFamily(model) && r.Usage.CompletionTokens > 0 && extra == 0 {
			log.Printf("llm: provider=openai model=%s reasoning budget exhausted (reasoning_tokens=%d of %d), retrying with a larger cap", model, r.Usage.ReasoningTokens, r.Usage.CompletionTokens)
			spent = r.Usage
			extra = 2048 + defaultMax(req.MaxTokens)
			continue
		}
		return r, nil
	}
}
