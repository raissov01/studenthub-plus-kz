package content

import (
	"context"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The 9:00 rush: requests that arrive while a Load runs share it (one build, one encode, one round of the extra
// sources); the next request after the answer loads again, so nothing goes stale.
func TestConcurrentRequestsShareOneLoad(t *testing.T) {
	var loads atomic.Int32
	release := make(chan struct{})
	RegisterExtra("rush-test", func(ctx context.Context) (map[string][]Record, error) {
		if loads.Add(1) == 1 {
			<-release // hold the first Load until every request below is waiting on it
		}
		return nil, nil
	})
	t.Cleanup(func() { RegisterExtra("rush-test", nil) })
	l := newLoader(nil, func(string) string { return "" }, nil)
	h := Handler(l)
	const n = 40
	var wg sync.WaitGroup
	bodies := make([]string, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := httptest.NewRecorder()
			h(w, httptest.NewRequest("GET", "/api/content", nil))
			if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Content-Type") != "application/json; charset=utf-8" {
				t.Errorf("%d %v", w.Code, w.Header())
			}
			bodies[i] = w.Body.String()
		}()
	}
	// wait until the first load is running and the rest have joined it
	deadline := time.Now().Add(5 * time.Second)
	for loads.Load() < 1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	if got := loads.Load(); got >= n/2 {
		t.Fatalf("%d loads for %d concurrent requests: not shared", got, n)
	}
	for _, b := range bodies {
		if b != bodies[0] || len(b) < 10 {
			t.Fatalf("different or empty bodies: %q vs %q", b, bodies[0])
		}
	}
	// after the answer: a fresh load
	before := loads.Load()
	w := httptest.NewRecorder()
	h(w, httptest.NewRequest("GET", "/api/content", nil))
	if loads.Load() != before+1 {
		t.Fatal("a request after the shared answer did not load again")
	}
	// HEAD: headers, no body
	w = httptest.NewRecorder()
	h(w, httptest.NewRequest("HEAD", "/api/content", nil))
	if w.Code != 200 || w.Body.Len() != 0 {
		t.Fatalf("HEAD: %d %q", w.Code, w.Body)
	}
}

// With SheetTTL a sheet is fetched once a minute at most, not once per request; without it (tests, old behaviour) each Load fetches.
func TestSheetTTLAvoidsRefetching(t *testing.T) {
	s := newSheets(t, okSheets(sheetsData()))
	l := newLoader(s, s.env(allPaths), nil)
	now := time.Now()
	l.Load(t.Context(), now)
	l.Load(t.Context(), now)
	if s.calls != 6 {
		t.Fatalf("no TTL: %d sheet fetches for 2 loads, want 6", s.calls)
	}
	s.calls = 0
	l = newLoader(s, s.env(allPaths), nil)
	l.SheetTTL = time.Minute
	first := l.Load(t.Context(), now)
	second := l.Load(t.Context(), now)
	if s.calls != 3 || len(second.Opportunities) != len(first.Opportunities) || second.Source != "sheets" {
		t.Fatalf("TTL: %d fetches, %+v", s.calls, second)
	}
	// the TTL ran out: fetched again
	l.mu.Lock()
	for k, e := range l.memory {
		e.fetched = e.fetched.Add(-2 * time.Minute)
		l.memory[k] = e
	}
	l.mu.Unlock()
	l.Load(t.Context(), now)
	if s.calls != 6 {
		t.Fatalf("after the TTL: %d fetches, want 6", s.calls)
	}
	if Default.SheetTTL != time.Minute {
		t.Fatal("the HTTP loader must not fetch Google Sheets on every request")
	}
}
