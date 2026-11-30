package chat

// The chat's upstream for other AI features (the notebook, internal/notebook): the same OPENAI_* settings, key,
// base URL, default model and HTTP client as POST /api/chat, so a feature built on it is not a second chat stack.
// Unlike the chat's own call it also returns the token usage (the notebook reports cost per book and question).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
)

var (
	// ErrOff: no OPENAI_API_KEY, the AI features are off.
	ErrOff = errors.New("chat: AI is not configured")
	// ErrUpstream: the provider failed or answered something unusable.
	ErrUpstream = errors.New("chat: upstream failed")
)

// cacheStats counts prompt-token caching across calls (OpenAI automatic prompt caching), logged cheaply, no PII.
var cacheStats struct {
	mu                    sync.Mutex
	calls, prompt, cached int64
	lastLog               time.Time
}

// observeCache records the cache hit of one call and logs a rolling summary at most once a minute.
func observeCache(prompt, cached int) {
	cacheStats.mu.Lock()
	cacheStats.calls++
	cacheStats.prompt += int64(prompt)
	cacheStats.cached += int64(cached)
	logNow := time.Since(cacheStats.lastLog) > time.Minute && cacheStats.calls > 0
	calls, p, c := cacheStats.calls, cacheStats.prompt, cacheStats.cached
	if logNow {
		cacheStats.lastLog = time.Now()
	}
	cacheStats.mu.Unlock()
	if logNow {
		pct := 0.0
		if p > 0 {
			pct = 100 * float64(c) / float64(p)
		}
		log.Printf("chat: prompt cache: %d calls, %d/%d prompt tokens cached (%.0f%%)", calls, c, p, pct)
	}
}

// CacheStats returns the running totals (tests / health).
func CacheStats() (calls, promptTokens, cachedTokens int64) {
	cacheStats.mu.Lock()
	defer cacheStats.mu.Unlock()
	return cacheStats.calls, cacheStats.prompt, cacheStats.cached
}

// Usage is the provider's token count of one call.
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// Add sums two usages.
func (u Usage) Add(o Usage) Usage {
	return Usage{u.PromptTokens + o.PromptTokens, u.CompletionTokens + o.CompletionTokens, u.TotalTokens + o.TotalTokens}
}

// Msg is one message of a completion; Content is a string or a list of parts (text, image_url).
type Msg struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

// Completion is one /chat/completions request.
type Completion struct {
	Model     string // "" = OPENAI_MODEL, the chat's model
	Messages  []Msg
	MaxTokens int  // capped at 4000
	JSON      bool // response_format json_object
}

// Ready reports whether a key is configured.
func Ready() bool { return load().apiKey != "" }

// PerMinute is the chat's per-minute limit (CHAT_LIMIT_PER_MIN), shared by the features built on this upstream.
func PerMinute() int { return load().limitMin }

// Model is the chat's model (OPENAI_MODEL).
func Model() string { return load().model }

// VisionModel reads page images (OPENAI_VISION_MODEL, the chat's model by default), as quiz photo notes do.
func VisionModel() string { return config.Str("OPENAI_VISION_MODEL", load().model) }

// Sanitize makes untrusted text safe for one line of a prompt (the chat's catalog rule): no control characters or
// line breaks, no angle brackets, collapsed spaces, at most n characters.
func Sanitize(s string, n int) string { return sanitize(s, n) }

func upstreamPost(ctx context.Context, path string, body any, out any) error {
	cfg := load()
	if cfg.apiKey == "" {
		return ErrOff
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(cfg.baseURL, "/")+path, bytes.NewReader(payload))
	if err != nil {
		return ErrUpstream
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+cfg.apiKey)
	res, err := Client.Do(req)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("chat: upstream %s: %v", path, err)
		}
		return ErrUpstream
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		return ErrUpstream
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		log.Printf("chat: upstream %s status %d", path, res.StatusCode)
		return fmt.Errorf("%w: status %d", ErrUpstream, res.StatusCode)
	}
	if json.Unmarshal(b, out) != nil {
		return ErrUpstream
	}
	return nil
}

// Complete runs one completion and returns the first choice's text.
func Complete(ctx context.Context, c Completion) (string, Usage, error) {
	model := c.Model
	if model == "" {
		model = load().model
	}
	maxTokens := c.MaxTokens
	if maxTokens <= 0 || maxTokens > 4000 {
		maxTokens = 4000
	}
	body := map[string]any{"model": model, "messages": c.Messages, "max_tokens": maxTokens, "temperature": 0.2}
	if c.JSON {
		body["response_format"] = map[string]string{"type": "json_object"}
	}
	var data struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			Usage
			PromptTokensDetails struct {
				CachedTokens int `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
		} `json:"usage"`
	}
	if err := upstreamPost(ctx, "/chat/completions", body, &data); err != nil {
		return "", Usage{}, err
	}
	observeCache(data.Usage.PromptTokens, data.Usage.PromptTokensDetails.CachedTokens)
	if len(data.Choices) == 0 || strings.TrimSpace(data.Choices[0].Message.Content) == "" {
		return "", data.Usage.Usage, ErrUpstream
	}
	return data.Choices[0].Message.Content, data.Usage.Usage, nil
}

// Embed returns one vector per input (OpenAI /embeddings; dims > 0 asks for shortened vectors).
func Embed(ctx context.Context, model string, inputs []string, dims int) ([][]float32, Usage, error) {
	body := map[string]any{"model": model, "input": inputs, "encoding_format": "float"}
	if dims > 0 {
		body["dimensions"] = dims
	}
	var data struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
		Usage Usage `json:"usage"`
	}
	if err := upstreamPost(ctx, "/embeddings", body, &data); err != nil {
		return nil, Usage{}, err
	}
	out := make([][]float32, len(inputs))
	for _, d := range data.Data {
		if d.Index < 0 || d.Index >= len(out) || len(d.Embedding) == 0 || (dims > 0 && len(d.Embedding) != dims) {
			return nil, data.Usage, ErrUpstream
		}
		out[d.Index] = d.Embedding
	}
	for _, v := range out {
		if v == nil {
			return nil, data.Usage, ErrUpstream
		}
	}
	return out, data.Usage, nil
}

// ToolCallOut is one function call the model asked for.
type ToolCallOut struct {
	ID   string
	Name string
	Args string
}

// CompleteTools runs one completion offering the given OpenAI tool specs. It returns the assistant message (to echo
// back when there are tool calls), the parsed calls and the text content. Content is "" while the model is calling tools.
func CompleteTools(ctx context.Context, model string, maxTokens int, messages []map[string]any, tools []map[string]any) (assistant map[string]any, calls []ToolCallOut, content string, usage Usage, err error) {
	if model == "" {
		model = load().model
	}
	if maxTokens <= 0 || maxTokens > 4000 {
		maxTokens = 4000
	}
	// messages are raw OpenAI message objects ({role, content} and, for a follow-up, assistant tool_calls / tool
	// results). The body matches the plain Complete path exactly when there are no tools: no `tools`, no
	// `tool_choice` (OpenAI returns 400 on an empty tools array or tool_choice without tools).
	body := map[string]any{"model": model, "messages": messages, "max_tokens": maxTokens, "temperature": 0.2}
	if len(tools) > 0 {
		body["tools"] = tools
		body["tool_choice"] = "auto"
	}
	var data struct {
		Choices []struct {
			Message struct {
				Content   string `json:"content"`
				ToolCalls []struct {
					ID       string `json:"id"`
					Type     string `json:"type"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			Usage
			PromptTokensDetails struct {
				CachedTokens int `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
		} `json:"usage"`
	}
	if err = upstreamPost(ctx, "/chat/completions", body, &data); err != nil {
		return nil, nil, "", Usage{}, err
	}
	observeCache(data.Usage.PromptTokens, data.Usage.PromptTokensDetails.CachedTokens)
	usage = data.Usage.Usage
	if len(data.Choices) == 0 {
		return nil, nil, "", usage, ErrUpstream
	}
	m := data.Choices[0].Message
	assistant = map[string]any{"role": "assistant", "content": m.Content}
	if len(m.ToolCalls) > 0 {
		raw := make([]map[string]any, 0, len(m.ToolCalls))
		for _, tc := range m.ToolCalls {
			calls = append(calls, ToolCallOut{ID: tc.ID, Name: tc.Function.Name, Args: tc.Function.Arguments})
			raw = append(raw, map[string]any{"id": tc.ID, "type": "function",
				"function": map[string]any{"name": tc.Function.Name, "arguments": tc.Function.Arguments}})
		}
		assistant["tool_calls"] = raw
	}
	return assistant, calls, m.Content, usage, nil
}
