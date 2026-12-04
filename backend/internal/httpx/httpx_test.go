package httpx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Postgres refuses NUL in text and jsonb: a "\u0000" that reached SQL was a 500 (SQLSTATE 08P01/22P05).
func TestDecodeRefusesNUL(t *testing.T) {
	var v struct{ Code string }
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"code":"a\u0000b"}`))
	if err := Decode(r, &v, 1<<10); err == nil {
		t.Fatalf("NUL accepted: %q", v.Code)
	}
	r = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"code":"Қазақ é"} `))
	if err := Decode(r, &v, 1<<10); err != nil || v.Code != "Қазақ é" {
		t.Fatalf("valid body: %v %q", err, v.Code)
	}
	r = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"code":"`+strings.Repeat("a", 2000)+`"}`))
	if err := Decode(r, &v, 1<<10); err == nil {
		t.Fatal("body over the limit accepted")
	}
}

func TestHasNUL(t *testing.T) {
	for p, want := range map[string]bool{"/api/quiz/s/%00": true, "/api/market/items?q=%00": true, "/api/x?q=a%2500": false, "/api/x?q=%D0%9A": false} {
		if got := HasNUL(httptest.NewRequest(http.MethodGet, p, nil)); got != want {
			t.Errorf("%s: %v", p, got)
		}
	}
}

// Audit 2026-12-04 H3: the per-IP key must be an IP, never arbitrary header text.
func TestClientIP(t *testing.T) {
	for _, c := range []struct {
		real, xff, remote, want string
	}{
		{"203.0.113.7", "", "10.0.0.1:5000", "203.0.113.7"},
		{" 203.0.113.7 ", "198.51.100.1", "10.0.0.1:5000", "203.0.113.7"},
		{"", "198.51.100.1, 10.0.0.2", "10.0.0.1:5000", "198.51.100.1"},
		{"2001:DB8::1", "", "10.0.0.1:5000", "2001:db8::1"},
		{"", "", "10.0.0.1:5000", "10.0.0.1"},
		{"", "", "[2001:db8::2]:443", "2001:db8::2"},
		// garbage in the header that would be used: the TCP peer, not the next header
		{"not-an-ip", "198.51.100.1", "10.0.0.1:5000", "10.0.0.1"},
		{strings.Repeat("9", 70000), "", "10.0.0.1:5000", "10.0.0.1"},
		{"203.0.113.7:80", "", "10.0.0.1:5000", "10.0.0.1"},
		{"", "evil, 198.51.100.1", "10.0.0.1:5000", "10.0.0.1"},
		{"", "", "garbage", "unknown"},
	} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = c.remote
		if c.real != "" {
			r.Header.Set("X-Real-Ip", c.real)
		}
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if got := ClientIP(r); got != c.want {
			t.Errorf("real=%.20q xff=%q remote=%q: got %q, want %q", c.real, c.xff, c.remote, got, c.want)
		}
	}
}
