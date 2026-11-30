package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
)

func TestGoneRequiresMembershipSignal(t *testing.T) {
	for _, err := range []error{nil, context.DeadlineExceeded, context.Canceled, &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}, errors.New("HTTP 503"), whatsmeow.ErrGroupNotFound, whatsmeow.ErrIQNotFound, whatsmeow.ErrIQGone, &whatsmeow.IQError{Code: 500, Text: "internal-server-error"}, &whatsmeow.IQError{Code: 408, Text: "timeout"}} {
		if isGoneErr(fmt.Errorf("temporary: %w", err)) {
			t.Errorf("temporary failure marked group gone: %v", err)
		}
	}
	for _, err := range []error{whatsmeow.ErrNotInGroup, whatsmeow.ErrIQForbidden, &whatsmeow.IQError{Code: 403, Text: "not-a-participant"}} {
		if !isGoneErr(fmt.Errorf("wrapped: %w", err)) {
			t.Errorf("membership failure missed: %v", err)
		}
	}
}

func TestOnlyConfirmedGroupErrorNotifiesRemoval(t *testing.T) {
	group := types.NewJID("123", types.GroupServer)
	var removed []string
	w := &WA{onGone: func(chat string) { removed = append(removed, chat) }}
	w.reportGone(group, context.DeadlineExceeded)
	w.reportGone(types.NewJID("123", types.DefaultUserServer), whatsmeow.ErrIQForbidden)
	w.reportGone(group, fmt.Errorf("group send: %w", whatsmeow.ErrNotInGroup))
	if len(removed) != 1 || removed[0] != group.String() {
		t.Fatalf("unexpected group removal notifications: %q", removed)
	}
}

func TestGoneReportRetriesTransientFailure(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/internal/wa/gone" || r.Header.Get("X-WA-Bot-Secret") != testSecret {
			t.Error("unexpected group removal request")
		}
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	handleGone(context.Background(), slog.New(slog.NewTextHandler(io.Discard, nil)), NewAPI(srv.URL, testSecret), "123@g.us")
	if calls.Load() != 2 {
		t.Fatalf("removal attempts: %d", calls.Load())
	}
}

func TestGoneReportStopsOnRejectionOrCancellation(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusServiceUnavailable} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				if status == http.StatusServiceUnavailable {
					cancel()
				}
				w.WriteHeader(status)
			}))
			defer srv.Close()
			handleGone(ctx, slog.New(slog.NewTextHandler(io.Discard, nil)), NewAPI(srv.URL, testSecret), "123@g.us")
			if calls.Load() != 1 {
				t.Fatalf("removal attempts: %d", calls.Load())
			}
		})
	}
}
