package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLimitQueuesThenAnswersBusy(t *testing.T) {
	release := make(chan struct{})
	var mu sync.Mutex
	running, peak := 0, 0
	h := limit(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/health" || r.URL.Path == "/api/quiz/live" { // they never take a slot
			w.WriteHeader(200)
			return
		}
		mu.Lock()
		running++
		peak = max(peak, running)
		mu.Unlock()
		if r.URL.Path == "/slow" {
			<-release
		}
		mu.Lock()
		running--
		mu.Unlock()
		w.WriteHeader(200)
	}), 2, 100*time.Millisecond)
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", "/slow", nil))
			codes[i] = w.Code
		}()
	}
	for {
		mu.Lock()
		r := running
		mu.Unlock()
		if r == 2 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	// both slots taken: a third request waits, then gets 503 busy with Retry-After
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/fast", nil))
	if w.Code != 503 || w.Header().Get("Retry-After") != "2" || !strings.Contains(w.Body.String(), `"busy"`) {
		t.Fatalf("over the limit: %d %v %s", w.Code, w.Header(), w.Body)
	}
	// health and websocket upgrades never wait
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/health", nil))
	if w.Code != 200 {
		t.Fatal("health waited", w.Code)
	}
	ws := httptest.NewRequest("GET", "/api/quiz/live", nil)
	ws.Header.Set("Upgrade", "websocket")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, ws)
	if w.Code != 200 {
		t.Fatal("websocket waited", w.Code)
	}
	// a client that gives up while waiting frees nothing and gets nothing
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/fast", nil).WithContext(ctx))
	if w.Code != 200 || w.Body.Len() != 0 { // nothing written: the recorder keeps its default
		t.Fatalf("cancelled: %d %q", w.Code, w.Body)
	}
	// a waiting request gets the slot as soon as one frees up
	done := make(chan int)
	go func() {
		w := httptest.NewRecorder()
		limitWait(h, w)
		done <- w.Code
	}()
	time.Sleep(20 * time.Millisecond)
	close(release)
	if c := <-done; c != 200 {
		t.Fatalf("queued request: %d", c)
	}
	wg.Wait()
	if codes[0] != 200 || codes[1] != 200 || peak > 2 {
		t.Fatalf("codes %v peak %d", codes, peak)
	}
	if limit(http.NotFoundHandler(), 0, time.Second) == nil {
		t.Fatal("n=0 must pass through")
	}
}

func limitWait(h http.Handler, w http.ResponseWriter) {
	h.ServeHTTP(w, httptest.NewRequest("GET", "/fast", nil))
}
