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

	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
)

var (
	// ErrOff: no OPENAI_API_KEY, the AI features are off.
	ErrOff = errors.New("chat: AI is not configured")
	// ErrUpstream: the provider failed or answered something unusable.
	ErrUpstream = errors.New("chat: upstream failed")
)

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
		Usage Usage `json:"usage"`
	}
	if err := upstreamPost(ctx, "/chat/completions", body, &data); err != nil {
		return "", Usage{}, err
	}
	if len(data.Choices) == 0 || strings.TrimSpace(data.Choices[0].Message.Content) == "" {
		return "", data.Usage, ErrUpstream
	}
	return data.Choices[0].Message.Content, data.Usage, nil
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
