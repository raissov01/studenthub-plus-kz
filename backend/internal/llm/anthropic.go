package llm

import (
	"context"
	"encoding/json"
	"strings"
)

const anthropicVersion = "2023-06-01"

// jsonSuffix is added to the system prompt when JSON is requested without a schema (Anthropic has no JSON mode).
const jsonSuffix = "\n\nOutput format: reply with exactly one valid JSON object and nothing else: no prose before or after it, no code fences."

// Anthropic is the Messages API adapter.
type Anthropic struct {
	Key     string
	BaseURL string
	HTTP    Doer
}

func (a *Anthropic) Name() string     { return "anthropic" }
func (a *Anthropic) Configured() bool { return a.Key != "" }

// forcedToolName is the tool that carries a schema'd JSON answer.
func forcedToolName(s *Schema) string {
	if s != nil && s.Name != "" {
		return s.Name
	}
	return "answer"
}

// anthropicBody builds the Messages request. System messages become cacheable blocks (the first carries the
// cache_control breakpoint: the static prefix); tools and tool_choice exist only when tools are offered.
func anthropicBody(model string, req Request) map[string]any {
	var system []map[string]any
	var msgs []map[string]any
	push := func(role string, blocks []map[string]any) {
		if len(blocks) == 0 {
			return
		}
		if n := len(msgs); n > 0 && msgs[n-1]["role"] == role {
			msgs[n-1]["content"] = append(msgs[n-1]["content"].([]map[string]any), blocks...)
			return
		}
		msgs = append(msgs, map[string]any{"role": role, "content": blocks})
	}
	// tool_use / tool_result blocks are only accepted next to tool definitions; the final "answer now" round of the
	// tool loop has none, so the earlier tool turns go in as plain text.
	flat := len(req.Tools) == 0
	// lastUser: the caller's last non-system message is a user turn. Its blocks may all be blank (and dropped), and then
	// the request would be empty or end with the assistant: both are a 400 for the API.
	lastUser := false
	for _, m := range req.Messages {
		if m.Role != "system" {
			lastUser = m.Role != "assistant" && m.Role != "tool"
		}
		switch m.Role {
		case "system":
			if strings.TrimSpace(m.Text) != "" {
				system = append(system, map[string]any{"type": "text", "text": m.Text})
			}
		case "assistant":
			var blocks []map[string]any
			if strings.TrimSpace(m.Text) != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": m.Text})
			}
			for _, tc := range m.ToolCalls {
				if flat {
					blocks = append(blocks, map[string]any{"type": "text", "text": "[called tool " + tc.Name + " with " + tc.Args + "]"})
					continue
				}
				var input json.RawMessage = json.RawMessage(tc.Args)
				if !json.Valid(input) || len(strings.TrimSpace(tc.Args)) == 0 {
					input = json.RawMessage("{}")
				}
				blocks = append(blocks, map[string]any{"type": "tool_use", "id": tc.ID, "name": tc.Name, "input": input})
			}
			push("assistant", blocks)
		case "tool":
			if flat {
				push("user", []map[string]any{{"type": "text", "text": "[tool result: " + m.Text + "]"}})
				break
			}
			push("user", []map[string]any{{"type": "tool_result", "tool_use_id": m.ToolCallID, "content": m.Text}})
		default:
			push("user", anthropicUserBlocks(m))
		}
	}
	if lastUser && (len(msgs) == 0 || msgs[len(msgs)-1]["role"] != "user") {
		push("user", []map[string]any{{"type": "text", "text": "(empty message)"}})
	}
	// the API wants the first turn to be the user's
	if len(msgs) > 0 && msgs[0]["role"] == "assistant" {
		msgs = append([]map[string]any{{"role": "user", "content": []map[string]any{{"type": "text", "text": "(conversation continues)"}}}}, msgs...)
	}
	if len(system) > 0 {
		system[0]["cache_control"] = map[string]string{"type": "ephemeral"}
	}
	if req.CacheHistory && len(msgs) > 0 {
		if blocks, ok := msgs[len(msgs)-1]["content"].([]map[string]any); ok && len(blocks) > 0 {
			blocks[len(blocks)-1]["cache_control"] = map[string]string{"type": "ephemeral"}
		}
	}
	forced := ""
	if len(req.Tools) == 0 && req.Schema != nil {
		forced = forcedToolName(req.Schema)
	} else if req.JSON || req.Schema != nil {
		system = append(system, map[string]any{"type": "text", "text": strings.TrimSpace(jsonSuffix)})
	}
	body := map[string]any{"model": model, "max_tokens": defaultMax(req.MaxTokens), "messages": msgs}
	if req.Effort != "" && supportsEffort(model) {
		body["output_config"] = map[string]any{"effort": req.Effort}
	}
	if len(system) > 0 {
		body["system"] = system
	}
	// no temperature: current Claude models answer 400 "temperature is deprecated for this model"
	switch {
	case len(req.Tools) > 0:
		specs := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			schema := t.Parameters
			if schema == nil {
				schema = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			specs = append(specs, map[string]any{"name": t.Name, "description": t.Description, "input_schema": schema})
		}
		body["tools"] = specs
		body["tool_choice"] = map[string]string{"type": "auto"}
	case forced != "":
		body["tools"] = []map[string]any{{"name": forced, "description": "Return the answer as this JSON object.", "input_schema": req.Schema.Schema}}
		body["tool_choice"] = map[string]string{"type": "tool", "name": forced}
	}
	return body
}

func anthropicUserBlocks(m Message) []map[string]any {
	var blocks []map[string]any
	if len(m.Parts) == 0 {
		if strings.TrimSpace(m.Text) != "" {
			blocks = append(blocks, map[string]any{"type": "text", "text": m.Text})
		}
		return blocks
	}
	for _, p := range m.Parts {
		switch {
		case p.ImageURL != "":
			blocks = append(blocks, map[string]any{"type": "image", "source": imageSource(p.ImageURL)})
		case strings.TrimSpace(p.Text) != "":
			blocks = append(blocks, map[string]any{"type": "text", "text": p.Text})
		}
	}
	return blocks
}

// imageSource maps an image URL: a data: URL becomes inline base64, anything else a URL source.
func imageSource(u string) map[string]any {
	if rest, ok := strings.CutPrefix(u, "data:"); ok {
		if meta, data, ok := strings.Cut(rest, ","); ok {
			mt, _, _ := strings.Cut(meta, ";")
			if mt == "" {
				mt = "image/jpeg"
			}
			return map[string]any{"type": "base64", "media_type": mt, "data": data}
		}
	}
	return map[string]any{"type": "url", "url": u}
}

type anthropicReply struct {
	Content []struct {
		Type  string          `json:"type"`
		Text  string          `json:"text"`
		ID    string          `json:"id"`
		Name  string          `json:"name"`
		Input json.RawMessage `json:"input"`
	} `json:"content"`
	StopReason string `json:"stop_reason"`
	Usage      struct {
		InputTokens       int `json:"input_tokens"`
		OutputTokens      int `json:"output_tokens"`
		CacheReadTokens   int `json:"cache_read_input_tokens"`
		CacheCreateTokens int `json:"cache_creation_input_tokens"`
	} `json:"usage"`
}

func parseAnthropic(model string, req Request, b []byte) (Response, error) {
	var d anthropicReply
	if err := json.Unmarshal(b, &d); err != nil {
		return Response{}, &Error{Provider: "anthropic", Model: model, Kind: "parse", Err: err}
	}
	forced := ""
	if len(req.Tools) == 0 && req.Schema != nil {
		forced = forcedToolName(req.Schema)
	}
	r := Response{Provider: "anthropic", Model: model}
	var text strings.Builder
	for _, c := range d.Content {
		switch c.Type {
		case "text":
			text.WriteString(c.Text)
		case "tool_use":
			if forced != "" && c.Name == forced {
				text.Reset()
				text.Write(c.Input)
				continue
			}
			args := string(c.Input)
			if args == "" || args == "null" {
				args = "{}"
			}
			r.ToolCalls = append(r.ToolCalls, ToolCall{ID: c.ID, Name: c.Name, Args: args})
		}
	}
	r.Text = text.String()
	// A refusal (or nothing at all) is a failure of THIS provider for THIS request: the router tries the backup, the same
	// request is not sent to Anthropic again.
	if d.StopReason == "refusal" || (forced == "" && strings.TrimSpace(r.Text) == "" && len(r.ToolCalls) == 0 && d.StopReason != "max_tokens") {
		return Response{}, &Error{Provider: "anthropic", Model: model, Kind: "refusal"}
	}
	if forced == "" && req.Schema == nil && req.JSON {
		r.Text = extractJSONObject(r.Text)
	}
	switch d.StopReason {
	case "max_tokens":
		r.FinishReason = "length"
	case "tool_use":
		r.FinishReason = "tool_calls"
		if forced != "" {
			r.FinishReason = "stop"
		}
	case "refusal":
		r.FinishReason = "content_filter"
	default:
		r.FinishReason = "stop"
	}
	in := d.Usage.InputTokens + d.Usage.CacheReadTokens + d.Usage.CacheCreateTokens
	r.Usage = Usage{PromptTokens: in, CompletionTokens: d.Usage.OutputTokens, TotalTokens: in + d.Usage.OutputTokens, CachedTokens: d.Usage.CacheReadTokens}
	return r, nil
}

// extractJSONObject returns the first balanced top-level {...} of s that is valid JSON (the model may wrap it in a
// code fence or a sentence); when there is none, s unchanged, so the caller's own parser rejects it.
func extractJSONObject(s string) string {
	for start := strings.IndexByte(s, '{'); start >= 0; {
		depth, inStr, esc := 0, false, false
		for i := start; i < len(s); i++ {
			c := s[i]
			if inStr {
				switch {
				case esc:
					esc = false
				case c == '\\':
					esc = true
				case c == '"':
					inStr = false
				}
				continue
			}
			switch c {
			case '"':
				inStr = true
			case '{':
				depth++
			case '}':
				depth--
				if depth == 0 {
					if cand := s[start : i+1]; json.Valid([]byte(cand)) {
						return cand
					}
					i = len(s)
				}
			}
		}
		next := strings.IndexByte(s[start+1:], '{')
		if next < 0 {
			break
		}
		start += 1 + next
	}
	return s
}

func (a *Anthropic) Call(ctx context.Context, model string, req Request) (Response, error) {
	base := strings.TrimRight(a.BaseURL, "/")
	if base == "" {
		base = "https://api.anthropic.com"
	}
	b, err := post(ctx, a.HTTP, "anthropic", model, base+"/v1/messages",
		map[string]string{"x-api-key": a.Key, "anthropic-version": anthropicVersion}, anthropicBody(model, req))
	if err != nil {
		return Response{}, err
	}
	return parseAnthropic(model, req, b)
}

// supportsEffort: the models that accept output_config.effort (Haiku 5.5 and the 5.x Sonnet and Opus). Others would answer
// 400 to the field, so it is simply not sent.
func supportsEffort(model string) bool {
	m := strings.ToLower(model)
	return strings.Contains(m, "haiku-5") || strings.Contains(m, "sonnet-5") || strings.Contains(m, "opus-5")
}
