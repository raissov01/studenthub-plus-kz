package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type progressTransport struct {
	Transport
	sent chan Outgoing
}

func (p progressTransport) Send(_ context.Context, _ string, m Outgoing) error {
	p.sent <- m
	return nil
}

func TestHandleDeliversProgressBeforeGenerationCompletes(t *testing.T) {
	tr := progressTransport{sent: make(chan Outgoing, 3)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "application/x-ndjson" {
			t.Error("stream not requested")
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		fmt.Fprintln(w, `{"progress":{"text":"Квиз жасалып жатыр…"}}`)
		w.(http.Flusher).Flush()
		select {
		case m := <-tr.sent:
			if m.Text != "Квиз жасалып жатыр…" {
				t.Error("wrong progress")
			}
		case <-time.After(3 * time.Second):
			t.Error("progress was buffered until final reply")
		}
		// An accidental repeated interim frame must not spam the chat.
		fmt.Fprintln(w, `{"progress":{"text":"duplicate"}}`)
		fmt.Fprintln(w, `{"replies":[{"text":"/quiz/42/edit"}]}`)
	}))
	defer srv.Close()
	handle(context.Background(), slog.New(slog.NewTextHandler(io.Discard, nil)), NewAPI(srv.URL, testSecret), tr, Incoming{Chat: "test-private", Text: "квиз жаса"})
	select {
	case m := <-tr.sent:
		if m.Text != "/quiz/42/edit" {
			t.Fatal("wrong final reply", m.Text)
		}
	default:
		t.Fatal("final link not sent")
	}
	if len(tr.sent) != 0 {
		t.Fatal("extra progress messages sent")
	}
}

func TestAPITruncatedProgressIsNotSuccessfulCompletion(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "application/x-ndjson")
		fmt.Fprintln(w, `{"progress":{"text":"working"}}`)
	}))
	defer srv.Close()
	calls := 0
	_, err := NewAPI(srv.URL, testSecret).Message(context.Background(), Incoming{}, func(Reply) { calls++ })
	if err == nil || !strings.Contains(err.Error(), "incomplete") || calls != 1 || requests.Load() != 1 {
		t.Fatal("truncated stream accepted or replayed", err, calls, requests.Load())
	}
}
