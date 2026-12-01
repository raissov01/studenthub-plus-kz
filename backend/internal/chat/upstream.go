package chat

// The chat's upstream for other AI features (the notebook, internal/notebook): the same model layer (internal/llm:
// LLM_PRIMARY / LLM_FALLBACK, the legacy OPENAI_* settings) and HTTP client as POST /api/chat, so a feature built on
// it is not a second chat stack. Unlike the chat's own call it also returns the token usage (the notebook reports
// cost per book and question). Embeddings stay OpenAI-only (upstreamPost).

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/llm"
)

var (
	// ErrOff: no provider has a key, the AI features are off.
	ErrOff = llm.ErrOff
	// ErrUpstream: the provider failed or answered something unusable.
	ErrUpstream = llm.ErrUpstream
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
type Usage = llm.Usage

// Msg is one message of a completion; Content is a string or a list of parts (text, image_url).
type Msg struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

// Completion is one request to the model layer.
type Completion struct {
	Role      llm.Role // "" = the default model; planner / vision pick LLM_PLANNER / LLM_VISION
	Messages  []Msg
	MaxTokens int  // capped at 4000
	JSON      bool // one JSON object
	Schema    *llm.Schema
}

// router builds the model router of a role from the current settings (read per call, like every setting here).
func router(role llm.Role) *llm.Router { return llm.New(llm.OSEnv, role, "", Client) }

// Ready reports whether any provider has a key.
func Ready() bool { return router(llm.RoleDefault).Configured() }

// PerMinute is the chat's per-minute limit (CHAT_LIMIT_PER_MIN), shared by the features built on this upstream.
func PerMinute() int { return load().limitMin }

// Model is the chat's primary model name (LLM_PRIMARY, or the legacy OPENAI_MODEL).
func Model() string {
	primary, _ := llm.Specs(llm.OSEnv, llm.RoleDefault, "")
	_, m := llm.ParseSpec(primary)
	return m
}

// Sanitize makes untrusted text safe for one line of a prompt (the chat's catalog rule): no control characters or
// line breaks, no angle brackets, collapsed spaces, at most n characters.
func Sanitize(s string, n int) string { return sanitize(s, n) }

// toLLM converts a message: Content is a string or the OpenAI-style parts list (text, image_url).
func toLLM(m Msg) llm.Message {
	out := llm.Message{Role: m.Role}
	switch c := m.Content.(type) {
	case string:
		out.Text = c
	case []map[string]any:
		for _, p := range c {
			out.Parts = append(out.Parts, toPart(p))
		}
	case []any:
		for _, p := range c {
			if pm, ok := p.(map[string]any); ok {
				out.Parts = append(out.Parts, toPart(pm))
			}
		}
	case nil:
	default:
		b, _ := json.Marshal(c)
		out.Text = string(b)
	}
	return out
}

func toPart(p map[string]any) llm.Part {
	if t, _ := p["type"].(string); t == "image_url" {
		switch u := p["image_url"].(type) {
		case string:
			return llm.Part{ImageURL: u}
		case map[string]string:
			return llm.Part{ImageURL: u["url"], Detail: u["detail"]}
		case map[string]any:
			url, _ := u["url"].(string)
			detail, _ := u["detail"].(string)
			return llm.Part{ImageURL: url, Detail: detail}
		}
	}
	text, _ := p["text"].(string)
	return llm.Part{Text: text}
}

func clampTokens(n int) int {
	if n <= 0 || n > 4000 {
		return 4000
	}
	return n
}

// Complete runs one completion and returns the first choice's text.
func Complete(ctx context.Context, c Completion) (string, Usage, error) {
	r := router(c.Role)
	if !r.Configured() {
		return "", Usage{}, ErrOff
	}
	msgs := make([]llm.Message, 0, len(c.Messages))
	for _, m := range c.Messages {
		msgs = append(msgs, toLLM(m))
	}
	req := llm.Request{Messages: msgs, MaxTokens: clampTokens(c.MaxTokens), Temperature: llm.Temp(0.2)}
	var resp llm.Response
	var err error
	if c.JSON || c.Schema != nil {
		resp, err = r.CompleteJSON(ctx, req, c.Schema)
	} else {
		resp, err = r.Complete(ctx, req)
	}
	if err != nil {
		return "", Usage{}, err
	}
	observeCache(resp.Usage.PromptTokens, resp.Usage.CachedTokens)
	if strings.TrimSpace(resp.Text) == "" {
		return "", resp.Usage, ErrUpstream
	}
	return resp.Text, resp.Usage, nil
}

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
