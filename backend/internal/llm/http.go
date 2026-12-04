package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// post sends one JSON request and returns the 2xx body. Every failure is an *Error: no text of the request is kept;
// of the provider's answer only its error type/code and, for a 4xx, its own clipped error message (for the log).
func post(ctx context.Context, doer Doer, provider, model, url string, headers map[string]string, body any) ([]byte, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, &Error{Provider: provider, Model: model, Kind: "parse", Err: err}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return nil, &Error{Provider: provider, Model: model, Kind: "network", Err: err}
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := doer.Do(req)
	if err != nil {
		kind := "network"
		if errors.Is(err, context.DeadlineExceeded) || isTimeout(err) {
			kind = "timeout"
		}
		return nil, &Error{Provider: provider, Model: model, Kind: kind, Err: err}
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		kind := "network"
		if errors.Is(err, context.DeadlineExceeded) || isTimeout(err) {
			kind = "timeout"
		}
		return nil, &Error{Provider: provider, Model: model, Kind: kind, Status: res.StatusCode, Err: err}
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		e := &Error{Provider: provider, Model: model, Kind: "status", Status: res.StatusCode, Code: errorCode(b)}
		switch res.StatusCode {
		case 400, 404, 422:
			// a rejected request: its message explains what was wrong. Others (401, 403, 429, …) can echo part of a key
			// or an organisation id and are never kept.
			e.Message = errorMessage(b)
		}
		if n, err := strconv.Atoi(res.Header.Get("Retry-After")); err == nil && n > 0 && n <= 120 {
			e.RetryAfter = time.Duration(n) * time.Second
		}
		return nil, e
	}
	return b, nil
}

func isTimeout(err error) bool {
	var t interface{ Timeout() bool }
	return errors.As(err, &t) && t.Timeout()
}

// errorCode reads the provider's machine-readable error type/code from an error body (OpenAI and Anthropic shapes).
func errorCode(b []byte) string {
	var e struct {
		Error struct {
			Type string `json:"type"`
			Code any    `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(b, &e) != nil {
		return ""
	}
	code := e.Error.Type
	if s, ok := e.Error.Code.(string); ok && s != "" {
		code += "/" + s
	}
	if len(code) > 80 {
		code = code[:80]
	}
	return code
}

// errorMessage reads the provider's human-readable error.message (OpenAI and Anthropic shapes) as one line of at most
// 200 characters: it says why a request was rejected («messages: at least one message is required»).
func errorMessage(b []byte) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(b, &e) != nil {
		return ""
	}
	m := strings.Join(strings.Fields(e.Error.Message), " ")
	if r := []rune(m); len(r) > 200 {
		m = string(r[:200])
	}
	return m
}
