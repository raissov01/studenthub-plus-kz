package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync/atomic"
	"time"
)

const maxBody = 25 << 20

// Reply is one message the API wants sent back.
type Reply struct {
	Audio    *Audio    `json:"audio,omitempty"`
	Text     string    `json:"text,omitempty"`
	Document *Document `json:"document,omitempty"`
	Video    *Video    `json:"video,omitempty"` // a how-to clip; Text is its caption
	Quote    bool      `json:"quote,omitempty"`
	// Reaction is an emoji for the incoming message (sent after the text; alone it is a reaction-only reply).
	Reaction string `json:"reaction,omitempty"`
	// Sticker is sent after Text; alone it is a sticker-only reply.
	Sticker *Sticker `json:"sticker,omitempty"`
}

// OutMsg is a queued proactive message (reminders etc.).
type OutMsg struct {
	ID       string    `json:"id"`
	Chat     string    `json:"chat"`
	Text     string    `json:"text,omitempty"`
	Document *Document `json:"document,omitempty"`
}

// API is the HTTP client to the SIVA backend.
type API struct {
	base, secret string
	hc           *http.Client
}

func NewAPI(base, secret string) *API {
	return &API{base: strings.TrimRight(base, "/"), secret: secret, hc: &http.Client{}}
}

func (a *API) post(ctx context.Context, path string, timeout time.Duration, in, out any, progress ...func(Reply)) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return a.postJSON(ctx, a.hc, path, body, out, progress...)
}

func (a *API) postJSON(ctx context.Context, client *http.Client, path string, body []byte, out any, progress ...func(Reply)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.base+path, bytes.NewReader(body))
	if err != nil {
		return errAPIRequest
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-WA-Bot-Secret", a.secret)
	if len(progress) > 0 {
		req.Header.Set("Accept", "application/x-ndjson")
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var op *net.OpError
		var dns *net.DNSError
		if (errors.As(err, &op) && op.Op == "dial") || errors.As(err, &dns) {
			return errAPIDial
		}
		return errAPIRequest
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return fmt.Errorf("api status %d", resp.StatusCode)
	}
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "application/x-ndjson") {
		dec := json.NewDecoder(io.LimitReader(resp.Body, maxBody+1))
		notified := false
		for {
			var frame struct {
				Progress *Reply          `json:"progress"`
				Replies  json.RawMessage `json:"replies"`
			}
			if err := dec.Decode(&frame); err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return errors.New("incomplete message response")
			}
			if frame.Progress != nil && !notified && len(progress) > 0 {
				notified = true
				progress[0](*frame.Progress)
			}
			if frame.Replies != nil {
				raw, err := json.Marshal(struct {
					Replies json.RawMessage `json:"replies"`
				}{frame.Replies})
				if err != nil {
					return errAPIResponse
				}
				return decodeAPIResponse(raw, out)
			}
		}
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("api response read failed")
	}
	if len(raw) > maxBody {
		return fmt.Errorf("response too large")
	}
	if out == nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	return decodeAPIResponse(raw, out)
}

func decodeAPIResponse(body []byte, out any) error {
	if err := json.Unmarshal(body, out); err != nil {
		return errAPIResponse
	}
	return nil
}

// Keep error categories distinguishable while excluding connection metadata and
// response values from the errors the transport logs.
var (
	errAPIDial     = errors.New("api connection failed")
	errAPIRequest  = errors.New("api request failed")
	errAPIResponse = errors.New("invalid api response")
)

// scrub keeps only the error text without the URL (no secrets or hosts in logs).
func scrub(err error) error {
	if ue, ok := err.(interface{ Unwrap() error }); ok && ue.Unwrap() != nil {
		return ue.Unwrap()
	}
	return err
}

// Message sends an incoming message and returns the replies. Its retry loop only
// repeats failed connection attempts. The standard transport can independently
// reconnect and rewind a POST body if none of the request bytes were written.
func (a *API) Message(ctx context.Context, in Incoming, progress ...func(Reply)) ([]Reply, error) {
	ctx, cancel := context.WithTimeout(ctx, 150*time.Second)
	defer cancel()
	body, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	client := *a.hc
	if client.Transport == nil {
		client.Transport = http.DefaultTransport
	}
	_, traceable := client.Transport.(*http.Transport)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	var out struct {
		Replies []Reply `json:"replies"`
	}
	const maxAttempts = 11
	backoff := 250 * time.Millisecond
	for attempt := 1; ; attempt++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var gotConn atomic.Bool
		attemptCtx := ctx
		if traceable {
			attemptCtx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
				GotConn: func(httptrace.GotConnInfo) { gotConn.Store(true) },
			})
		}
		err := a.postJSON(attemptCtx, &client, "/api/internal/wa/message", body, &out, progress...)
		if err == nil {
			return out.Replies, nil
		}
		// The standard transport traces connection acquisition before dispatch.
		// A custom RoundTripper can return a dial error without calling the trace.
		if !traceable || !errors.Is(err, errAPIDial) || gotConn.Load() || attempt == maxAttempts {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(backoff):
			backoff = min(2*backoff, 15*time.Second)
		}
	}
}

// Outbox claims the queued proactive messages.
func (a *API) Outbox(ctx context.Context) ([]OutMsg, error) {
	var out struct {
		Messages []OutMsg `json:"messages"`
	}
	if err := a.post(ctx, "/api/internal/wa/outbox", 30*time.Second, struct{}{}, &out); err != nil {
		return nil, err
	}
	return out.Messages, nil
}

// Ack confirms the outbox messages that were sent (at-least-once delivery: unacked ones are redelivered).
func (a *API) Ack(ctx context.Context, ids []string) error {
	return a.post(ctx, "/api/internal/wa/outbox/ack", 15*time.Second, struct {
		IDs []string `json:"ids"`
	}{ids}, nil)
}

type goneStatusError int

func (s goneStatusError) Error() string { return fmt.Sprintf("api status %d", s) }

// Gone tells the API the bot can no longer post to a group. The response body is ignored.
func (a *API) Gone(ctx context.Context, chat string) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	body, err := json.Marshal(struct {
		Chat string `json:"chat"`
	}{chat})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.base+"/api/internal/wa/gone", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-WA-Bot-Secret", a.secret)
	resp, err := a.hc.Do(req)
	if err != nil {
		return fmt.Errorf("request failed: %w", scrub(err))
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return goneStatusError(resp.StatusCode)
	}
	return nil
}
