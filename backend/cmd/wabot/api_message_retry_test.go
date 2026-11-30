package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func setAPIDialer(t *testing.T, api *API, dial func(context.Context, string, string) (net.Conn, error)) {
	t.Helper()
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DialContext = dial
	api.hc.Transport = transport
	t.Cleanup(transport.CloseIdleConnections)
}

func TestAPIMessageRetriesFailedDialAndDNSWithOneDispatch(t *testing.T) {
	in := Incoming{ID: "original-incoming-id", Chat: "123@g.us", Group: true, Text: "Siva, how do fractions work?"}
	var requests, dials atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/api/internal/wa/message" || r.Header.Get("X-WA-Bot-Secret") != testSecret {
			t.Error("unexpected request")
		}
		var got Incoming
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil || !reflect.DeepEqual(got, in) {
			t.Error("retry changed the original event")
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		fmt.Fprintln(w, `{"progress":{"text":"working"}}`)
		fmt.Fprintln(w, `{"progress":{"text":"duplicate"}}`)
		fmt.Fprintln(w, `{"replies":[{"text":"done"}]}`)
	}))
	defer srv.Close()
	api := NewAPI(srv.URL, testSecret)
	dialer := &net.Dialer{}
	setAPIDialer(t, api, func(ctx context.Context, network, address string) (net.Conn, error) {
		switch dials.Add(1) {
		case 1:
			return nil, &net.OpError{Op: "dial", Net: network, Err: syscall.ECONNREFUSED}
		case 2:
			return nil, &net.DNSError{Err: "temporary resolution failure", Name: "example.test", IsTemporary: true}
		default:
			return dialer.DialContext(ctx, network, address)
		}
	})
	var progress []string
	replies, err := api.Message(context.Background(), in, func(reply Reply) { progress = append(progress, reply.Text) })
	if err != nil || len(replies) != 1 || replies[0].Text != "done" {
		t.Fatalf("completion: %+v, error: %v", replies, err)
	}
	if dials.Load() != 3 || requests.Load() != 1 || len(progress) != 1 || progress[0] != "working" {
		t.Fatalf("dials=%d requests=%d progress=%q", dials.Load(), requests.Load(), progress)
	}
}

func TestAPIMessageDialRetryUsesCallerDeadlineAndCancellation(t *testing.T) {
	for _, cancelEarly := range []bool{false, true} {
		name := "deadline"
		if cancelEarly {
			name = "cancel"
		}
		t.Run(name, func(t *testing.T) {
			api := NewAPI("http://private-host.example.test", testSecret)
			var dials atomic.Int32
			dialed := make(chan struct{})
			setAPIDialer(t, api, func(context.Context, string, string) (net.Conn, error) {
				if dials.Add(1) == 1 {
					close(dialed)
				}
				return nil, &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
			})
			ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
			defer cancel()
			want := context.DeadlineExceeded
			if cancelEarly {
				want = context.Canceled
				go func() {
					select {
					case <-dialed:
						cancel()
					case <-ctx.Done():
					}
				}()
			}
			_, err := api.Message(ctx, Incoming{ID: "pending"})
			if !errors.Is(err, want) || dials.Load() != 1 {
				t.Fatalf("cancellation=%t dials=%d error=%v", cancelEarly, dials.Load(), err)
			}
		})
	}
}

func TestAPIMessageDoesNotReplayHTTPStatusOrRedirect(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, http.StatusServiceUnavailable, http.StatusTemporaryRedirect} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var requests atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.URL.Path != "/api/internal/wa/message" {
					t.Error("POST followed a redirect")
					w.WriteHeader(http.StatusOK)
					return
				}
				w.Header().Set("Location", "/replay")
				w.WriteHeader(status)
			}))
			defer srv.Close()
			_, err := NewAPI(srv.URL, testSecret).Message(context.Background(), Incoming{ID: "already-dispatched"})
			if err == nil || err.Error() != fmt.Sprintf("api status %d", status) || requests.Load() != 1 {
				t.Fatalf("requests=%d error=%v", requests.Load(), err)
			}
		})
	}
}

func TestAPIMessageDoesNotReplayAfterDispatchEOF(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			t.Error(err)
		}
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		conn.Close()
	}))
	defer srv.Close()
	_, err := NewAPI(srv.URL, testSecret).Message(context.Background(), Incoming{ID: "dispatched-before-disconnect"})
	if !errors.Is(err, errAPIRequest) || requests.Load() != 1 {
		t.Fatalf("requests=%d error=%v", requests.Load(), err)
	}
}

type messageRoundTripper func(*http.Request) (*http.Response, error)

func (f messageRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestAPIMessageDoesNotReplayDialErrorFromCustomRoundTripper(t *testing.T) {
	api := NewAPI("http://private-host.example.test", testSecret)
	calls := 0
	api.hc.Transport = messageRoundTripper(func(*http.Request) (*http.Response, error) {
		calls++
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, err := api.Message(ctx, Incoming{ID: "custom-transport"})
	if !errors.Is(err, errAPIDial) || calls != 1 {
		t.Fatalf("requests=%d error=%v", calls, err)
	}
}

func TestAPIMessageSanitizesMalformedFinalReplyWithoutReplay(t *testing.T) {
	const literal = "123456789012345678901234567890"
	for _, contentType := range []string{"application/json", "application/x-ndjson"} {
		t.Run(contentType, func(t *testing.T) {
			var requests atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requests.Add(1)
				w.Header().Set("Content-Type", contentType)
				fmt.Fprintf(w, `{"replies":[{"audio":{"seconds":%s}}]}`+"\n", literal)
			}))
			defer srv.Close()
			_, err := NewAPI(srv.URL, testSecret).Message(context.Background(), Incoming{ID: "malformed-reply"})
			if !errors.Is(err, errAPIResponse) || strings.Contains(err.Error(), literal) || requests.Load() != 1 {
				t.Fatalf("requests=%d error=%v", requests.Load(), err)
			}
		})
	}
}

func TestAPIDialClassificationDoesNotExposeConnectionMetadata(t *testing.T) {
	const privateHost = "private-host.example.test"
	api := NewAPI("http://private-user:private-password@"+privateHost, testSecret)
	setAPIDialer(t, api, func(context.Context, string, string) (net.Conn, error) {
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "resolver failure", Name: privateHost, Server: "192.0.2.8"}}
	})
	_, err := api.Outbox(context.Background())
	if !errors.Is(err, errAPIDial) || strings.Contains(err.Error(), "private-") || strings.Contains(err.Error(), "192.0.2.8") || strings.Contains(err.Error(), testSecret) {
		t.Fatalf("connection classification: %v", err)
	}
}
