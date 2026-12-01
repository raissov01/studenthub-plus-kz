package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"
)

// post sends one JSON request and returns the 2xx body. Every failure is an *Error: no text of the request or of
// the provider's message is kept.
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
			Type  string `json:"type"`
			Code  any    `json:"code"`
			Param string `json:"param"`
		} `json:"error"`
	}
	if json.Unmarshal(b, &e) != nil {
		return ""
	}
	code := e.Error.Type
	if s, ok := e.Error.Code.(string); ok && s != "" {
		code += "/" + s
	}
	if e.Error.Param == "reasoning_effort" {
		code += "/reasoning_effort"
	}
	if len(code) > 80 {
		code = code[:80]
	}
	return code
}
