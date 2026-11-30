package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const maxBody = 25 << 20

// Reply is one message the API wants sent back.
type Reply struct {
	Audio    *Audio    `json:"audio,omitempty"`
	Text     string    `json:"text,omitempty"`
	Document *Document `json:"document,omitempty"`
	Quote    bool      `json:"quote,omitempty"`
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
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.base+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-WA-Bot-Secret", a.secret)
	if len(progress) > 0 {
		req.Header.Set("Accept", "application/x-ndjson")
	}
	resp, err := a.hc.Do(req)
	if err != nil {
		return fmt.Errorf("request failed: %w", scrub(err))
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
				return fmt.Errorf("incomplete message response: %w", err)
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
					return err
				}
				return json.Unmarshal(raw, out)
			}
		}
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return err
	}
	if len(raw) > maxBody {
		return fmt.Errorf("response too large")
	}
	if out == nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	return json.Unmarshal(raw, out)
}

// scrub keeps only the error text without the URL (no secrets or hosts in logs).
func scrub(err error) error {
	if ue, ok := err.(interface{ Unwrap() error }); ok && ue.Unwrap() != nil {
		return ue.Unwrap()
	}
	return err
}

// Message sends an incoming message and returns the replies.
func (a *API) Message(ctx context.Context, in Incoming, progress ...func(Reply)) ([]Reply, error) {
	var out struct {
		Replies []Reply `json:"replies"`
	}
	if err := a.post(ctx, "/api/internal/wa/message", 150*time.Second, in, &out, progress...); err != nil {
		return nil, err
	}
	return out.Replies, nil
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
