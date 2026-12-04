// Package llm is the provider-independent model layer: one request/response shape, adapters for OpenAI
// (chat/completions) and Anthropic (Messages API), and a router that makes one fallback attempt on the backup
// provider when the primary is unreachable (docs/LLM_LAYER.md).
//
// Rules the adapters keep so a request never 400s for our own reasons:
//   - `tools` and `tool_choice` exist in a request body ONLY when tools are offered (an empty array or a dangling
//     tool_choice made OpenAI answer 400 once and took the whole chat down).
//   - the GPT-5 / o-series take max_completion_tokens and reject temperature; older models keep max_tokens.
//   - the logs carry provider, model, latency and the failure kind, never message text.
package llm

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"
)

var (
	// ErrOff: no provider has a key, the AI features are off.
	ErrOff = errors.New("chat: AI is not configured")
	// ErrUpstream: the provider failed or answered something unusable.
	ErrUpstream = errors.New("chat: upstream failed")
)

// Doer is the HTTP client (tests replace it).
type Doer interface {
	Do(*http.Request) (*http.Response, error)
}

// Role selects the model for a kind of work (LLM_PLANNER, LLM_VISION).
type Role string

const (
	RoleDefault Role = "default"
	RolePlanner Role = "planner"
	RoleVision  Role = "vision"
	// RoleSummary is the cheap, short job of folding a conversation (LLM_SUMMARY).
	RoleSummary Role = "summary"
	// RoleExpert is the strong, expensive model a turn is handed to (LLM_EXPERT). Unlike every other role it has no
	// default and inherits nothing (docs/LLM_LAYER.md).
	RoleExpert Role = "expert"
)

// Message is one turn. Parts (text and images) replace Text for multimodal user turns; ToolCalls belong to an
// assistant turn, ToolCallID to a "tool" result.
type Message struct {
	Role       string // system, user, assistant, tool
	Text       string
	Parts      []Part
	ToolCalls  []ToolCall
	ToolCallID string
}

// Part is a text piece or an image (an https or data: URL).
type Part struct {
	Text     string
	ImageURL string
	Detail   string // OpenAI image detail, "" = provider default
}

// Tool is a function the model may call; Parameters is a JSON Schema object.
type Tool struct {
	Name        string
	Description string
	Parameters  map[string]any
}

// ToolCall is a function call the model asked for; Args is the JSON arguments text.
type ToolCall struct {
	ID   string
	Name string
	Args string
}

// Schema asks for structured output. Strict uses OpenAI's json_schema mode (every property required, no extras);
// without it OpenAI gets json_object. Anthropic always gets a forced tool carrying the schema.
type Schema struct {
	Name   string
	Schema map[string]any
	Strict bool
}

// Request is one completion. Zero MaxTokens means 1024; a nil Temperature is not sent at all.
type Request struct {
	Messages    []Message
	MaxTokens   int
	Temperature *float64
	Tools       []Tool
	JSON        bool
	Schema      *Schema
	// Effort is Anthropic's output_config.effort (low, medium, high): how much the model thinks before answering. It must
	// stay the same within a conversation (a change invalidates the prompt cache). Other providers ignore it.
	Effort string
	// CacheHistory puts a second cache breakpoint on the last message, so the next round of a tool loop reads the
	// conversation from the prompt cache. Only Anthropic uses it.
	CacheHistory bool
	// Timeout bounds the attempt on the primary provider when a fallback exists (default LLM_TIMEOUT_SEC, 45 s).
	Timeout time.Duration
}

// Temp is a Temperature value.
func Temp(v float64) *float64 { return &v }

// Usage is the provider's token count of one call.
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
	// CachedTokens is the part of the prompt served from the provider's prompt cache.
	CachedTokens int `json:"-"`
}

// Add sums two usages.
func (u Usage) Add(o Usage) Usage {
	return Usage{u.PromptTokens + o.PromptTokens, u.CompletionTokens + o.CompletionTokens, u.TotalTokens + o.TotalTokens, u.CachedTokens + o.CachedTokens}
}

// Response is the answer of one completion. FinishReason is normalised: stop, length, tool_calls, content_filter.
type Response struct {
	Text         string
	ToolCalls    []ToolCall
	FinishReason string
	Usage        Usage
	Provider     string
	Model        string
	Latency      time.Duration
}

// Client is the surface the application uses.
type Client interface {
	// Complete runs a plain (or vision) completion.
	Complete(ctx context.Context, req Request) (Response, error)
	// CompleteJSON asks for one JSON object; schema may be nil (then the prompt must describe the shape).
	CompleteJSON(ctx context.Context, req Request, schema *Schema) (Response, error)
	// CompleteTools offers the tools; no tools means a plain call with no tool fields at all.
	CompleteTools(ctx context.Context, req Request, tools []Tool) (Response, error)
	// Configured reports whether any provider has a key.
	Configured() bool
}

// Provider is one adapter. Call must not retry or fall back; the router does that.
type Provider interface {
	Name() string
	Configured() bool
	Call(ctx context.Context, model string, req Request) (Response, error)
}

// Error is a failed provider call. Kind is network, timeout, status or parse; Code is the provider's error
// type/code. The provider's message is kept only in Message, only for 400/404/422, and never in Error().
type Error struct {
	Provider string
	Model    string
	Kind     string
	Status   int
	Code     string
	// Message is the provider's own error.message for a 400, 404 or 422 answer (clipped, one line), for the router's FAIL
	// log only: it explains a rejected request. Other statuses (401, 403, 429, …) can echo part of a key or an org id
	// and leave it empty. Error() never includes it.
	Message string
	// RetryAfter is the provider's Retry-After hint on a throttled call (0 = none).
	RetryAfter time.Duration
	Err        error
}

func (e *Error) Error() string {
	s := fmt.Sprintf("%v: %s %s", ErrUpstream, e.Provider, e.Kind)
	if e.Status != 0 {
		s += fmt.Sprintf(" status %d", e.Status)
	}
	return s
}

func (e *Error) Unwrap() error { return ErrUpstream }

// Fallbackable: the provider could not serve us (unreachable, timed out, throttled, 5xx, or our credentials or
// quota are refused). A 400-class answer is our own request being wrong; the backup would fail the same way.
func (e *Error) Fallbackable() bool {
	switch e.Kind {
	case "network", "timeout", "refusal":
		return true
	case "status":
		switch {
		case e.Status == 429 || e.Status >= 500:
			return true
		case e.Status == 401 || e.Status == 402 || e.Status == 403 || e.Status == 404 || e.Status == 408:
			return true
		}
	}
	return false
}

func defaultMax(n int) int {
	if n <= 0 {
		return 1024
	}
	return n
}
