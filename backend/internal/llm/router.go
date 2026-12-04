package llm

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"
)

// Target is one provider and model.
type Target struct {
	Provider Provider
	Model    string
}

func (t Target) label() string { return t.Provider.Name() + ":" + t.Model }

// Router implements Client: it tries the targets in order, moving on only when the failure is the provider's.
type Router struct {
	Role    Role
	Targets []Target
	// Env supplies LLM_TIMEOUT_SEC; nil reads the process environment.
	Env Env
	// Log receives one line per attempt; nil uses the standard logger.
	Log func(format string, args ...any)
}

var _ Client = (*Router)(nil)

func (r *Router) logf(format string, args ...any) {
	if r.Log != nil {
		r.Log(format, args...)
		return
	}
	log.Printf(format, args...)
}

// Configured: at least one provider has a key.
func (r *Router) Configured() bool { return len(r.Targets) > 0 }

// PrimaryModel is the model of the first target ("" when none).
func (r *Router) PrimaryModel() string {
	if len(r.Targets) == 0 {
		return ""
	}
	return r.Targets[0].Model
}

func (r *Router) Complete(ctx context.Context, req Request) (Response, error) { return r.do(ctx, req) }

func (r *Router) CompleteJSON(ctx context.Context, req Request, schema *Schema) (Response, error) {
	req.JSON = true
	if schema != nil {
		req.Schema = schema
	}
	return r.do(ctx, req)
}

func (r *Router) CompleteTools(ctx context.Context, req Request, tools []Tool) (Response, error) {
	req.Tools = tools
	return r.do(ctx, req)
}

func attemptTimeout(req Request, getenv Env) time.Duration {
	if req.Timeout > 0 {
		return req.Timeout
	}
	if n, err := strconv.Atoi(strings.TrimSpace(getenv("LLM_TIMEOUT_SEC"))); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	return 45 * time.Second
}

func (r *Router) do(ctx context.Context, req Request) (Response, error) {
	if len(r.Targets) == 0 {
		return Response{}, ErrOff
	}
	var last error
	for i, t := range r.Targets {
		actx, cancel := ctx, context.CancelFunc(func() {})
		if i < len(r.Targets)-1 {
			// a hung primary must leave time for the backup
			env := r.Env
			if env == nil {
				env = OSEnv
			}
			actx, cancel = context.WithTimeout(ctx, attemptTimeout(req, env))
		}
		start := time.Now()
		resp, err := t.Provider.Call(actx, t.Model, req)
		cancel()
		lat := time.Since(start)
		if err == nil {
			resp.Latency = lat
			r.logf("llm: role=%s provider=%s model=%s ok latency=%dms tokens_in=%d tokens_out=%d cached=%d finish=%s",
				r.Role, t.Provider.Name(), t.Model, lat.Milliseconds(), resp.Usage.PromptTokens, resp.Usage.CompletionTokens, resp.Usage.CachedTokens, resp.FinishReason)
			return resp, nil
		}
		var le *Error
		if !errors.As(err, &le) {
			le = &Error{Provider: t.Provider.Name(), Model: t.Model, Kind: "network", Err: err}
			err = le
		}
		if ctx.Err() != nil {
			// the caller gave up: not the provider's fault, nothing to log or retry
			return Response{}, err
		}
		next := ""
		if i+1 < len(r.Targets) && le.Fallbackable() {
			next = " fallback=" + r.Targets[i+1].label()
		}
		msg := ""
		if le.Message != "" {
			msg = fmt.Sprintf(" msg=%q", le.Message) // the provider's reason for a rejected request, never our text
		}
		r.logf("llm: role=%s provider=%s model=%s FAIL kind=%s status=%d code=%q latency=%dms%s%s",
			r.Role, t.Provider.Name(), t.Model, le.Kind, le.Status, le.Code, lat.Milliseconds(), msg, next)
		last = err
		if next == "" {
			return Response{}, err
		}
	}
	return Response{}, last
}
