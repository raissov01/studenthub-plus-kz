package notify

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestChannelResponseClassification(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		body       string
		accepted   bool
		rejected   int
		retryAfter time.Duration
	}{
		{name: "confirmed", status: 200, body: `{"ok":true,"result":{"message_id":42,"chat":{"id":-100}}}`, accepted: true},
		{name: "rejected", status: 400, body: `{"ok":false,"error_code":400}`, rejected: 400},
		{name: "rate limit", status: 429, body: `{"ok":false,"error_code":429,"parameters":{"retry_after":3600}}`, rejected: 429, retryAfter: time.Hour},
		{name: "missing ok", status: 429, body: `{"error_code":429}`},
		{name: "missing code", status: 429, body: `{"ok":false}`},
		{name: "missing receipt", status: 200, body: `{"ok":true,"result":{}}`},
		{name: "broken body", status: 429, body: `{"ok":false,"error_code":429} garbage`},
		{name: "proxy response", status: 502, body: `Bad Gateway`},
		{name: "contradictory status", status: 502, body: `{"ok":false,"error_code":429}`},
		{name: "contradictory receipt", status: 429, body: `{"ok":false,"error_code":429,"result":{}}`},
		{name: "wrong case outcome", status: 429, body: `{"OK":false,"error_code":429}`},
		{name: "case alias outcome", status: 429, body: `{"ok":true,"OK":false,"error_code":429}`},
		{name: "duplicate outcome", status: 429, body: `{"ok":true,"ok":false,"error_code":429}`},
		{name: "case alias error code", status: 429, body: `{"ok":false,"ERROR_CODE":429}`},
		{name: "duplicate error code", status: 429, body: `{"ok":false,"error_code":400,"error_code":429}`},
		{name: "wrong case result", status: 200, body: `{"ok":true,"Result":{"message_id":42}}`},
		{name: "duplicate result", status: 200, body: `{"ok":true,"result":{},"result":{"message_id":42}}`},
		{name: "wrong case receipt", status: 200, body: `{"ok":true,"result":{"MESSAGE_ID":42}}`},
		{name: "duplicate receipt", status: 200, body: `{"ok":true,"result":{"message_id":0,"message_id":42}}`},
		{name: "invalid receipt", status: 200, body: `{"ok":true,"result":{"message_id":"42"}}`},
		{name: "invalid UTF-8", status: 200, body: "{\"ok\":true,\"result\":{\"message_id\":42,\"text\":\"\xff\"}}"},
		{name: "duplicate parameters", status: 429, body: `{"ok":false,"error_code":429,"parameters":{"retry_after":3600},"parameters":{}}`},
		{name: "duplicate retry delay", status: 429, body: `{"ok":false,"error_code":429,"parameters":{"retry_after":3600,"retry_after":1}}`},
		{name: "case alias retry delay", status: 429, body: `{"ok":false,"error_code":429,"parameters":{"retry_after":3600,"Retry_After":1}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			t.Setenv("TELEGRAM_API_BASE", srv.URL)
			err := Channel(t.Context(), "@test", "test message")
			if (err == nil) != tc.accepted {
				t.Fatalf("accepted=%t, err=%v", tc.accepted, err)
			}
			var rejection *TelegramRejection
			if errors.As(err, &rejection) != (tc.rejected != 0) {
				t.Fatalf("rejected=%d, err=%v", tc.rejected, err)
			}
			if rejection != nil && (rejection.Code != tc.rejected || rejection.RetryAfter != tc.retryAfter) {
				t.Fatalf("rejection: %+v", rejection)
			}
		})
	}
}

func TestChannelDoesNotReplayRedirectedPost(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirected" {
			t.Error("the channel POST was replayed to the redirect target")
		}
		w.Header().Set("Location", "/redirected")
		w.WriteHeader(http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	t.Setenv("TELEGRAM_API_BASE", srv.URL)
	var rejection *TelegramRejection
	if err := Channel(t.Context(), "@test", "test message"); err == nil || errors.As(err, &rejection) {
		t.Fatalf("redirect report: %v", err)
	}
}
