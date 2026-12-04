package server

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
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
		if r.URL.Path == "/api/health" || r.URL.Path == "/api/quiz/live/ws" { // they never take a slot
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
	ws := httptest.NewRequest("GET", "/api/quiz/live/ws", nil)
	ws.Header.Set("Upgrade", "websocket")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, ws)
	if w.Code != 200 {
		t.Fatal("websocket waited", w.Code)
	}
	// audit 2026-12-04 M1: the Upgrade header alone (another route, or a POST to the socket path) waits like any request
	for _, c := range []struct{ method, path string }{{"POST", "/fast"}, {"GET", "/fast"}, {"POST", "/api/quiz/live/ws"}} {
		fake := httptest.NewRequest(c.method, c.path, nil)
		fake.Header.Set("Upgrade", "websocket")
		fake.Header.Set("Connection", "Upgrade")
		w = httptest.NewRecorder()
		h.ServeHTTP(w, fake)
		if w.Code != 503 {
			t.Fatalf("%s %s with Upgrade skipped the cap: %d", c.method, c.path, w.Code)
		}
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

// A client that sends the body one byte at a time must lose its slot when the deadline passes, so that
// the next request is served (H2). Runs against a real listener: deadlines live on the connection.
func TestBodyDeadlineFreesSlowSlot(t *testing.T) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadAll(r.Body); err != nil {
			http.Error(w, "slow", http.StatusRequestTimeout)
			return
		}
		w.WriteHeader(200)
	})
	h := limit(bodyDeadline(inner, 300*time.Millisecond, 2*time.Second), 1, 150*time.Millisecond)
	srv := httptest.NewUnstartedServer(h)
	srv.Config.ReadHeaderTimeout = time.Second
	srv.Start()
	defer srv.Close()

	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "POST /api/x HTTP/1.1\r\nHost: x\r\nContent-Length: 1000\r\nContent-Type: application/json\r\n\r\n{")
	// the only slot is held by the slow body: a second request is told «busy»
	time.Sleep(50 * time.Millisecond)
	if res, err := http.Post(srv.URL+"/api/y", "application/json", strings.NewReader("{}")); err != nil || res.StatusCode != 503 {
		t.Fatalf("while the slow body holds the slot: %v %v", res, err)
	}
	// after the deadline the slot is free again and the slow connection got an answer / was closed
	time.Sleep(450 * time.Millisecond)
	res, err := http.Post(srv.URL+"/api/y", "application/json", strings.NewReader("{}"))
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("after the deadline: %v %v", res, err)
	}
	conn.SetReadDeadline(time.Now().Add(time.Second))
	line, _ := bufio.NewReader(conn).ReadString('\n')
	if !strings.Contains(line, "408") && line != "" {
		t.Fatalf("slow client answer = %q, want 408 or a closed connection", line)
	}
}

// Audit 2026-12-04 M1: a slow body with `Upgrade: websocket` on a POST still loses its slot at the deadline.
func TestBodyDeadlineIgnoresFakeUpgrade(t *testing.T) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadAll(r.Body); err != nil {
			http.Error(w, "slow", http.StatusRequestTimeout)
			return
		}
		w.WriteHeader(200)
	})
	h := limit(bodyDeadline(inner, 300*time.Millisecond, 2*time.Second), 1, 150*time.Millisecond)
	srv := httptest.NewUnstartedServer(h)
	srv.Config.ReadHeaderTimeout = time.Second
	srv.Start()
	defer srv.Close()
	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "POST /api/quiz/live/ws HTTP/1.1\r\nHost: x\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nContent-Length: 1000\r\nContent-Type: application/json\r\n\r\n{")
	time.Sleep(50 * time.Millisecond)
	if res, err := http.Post(srv.URL+"/api/y", "application/json", strings.NewReader("{}")); err != nil || res.StatusCode != 503 {
		t.Fatalf("the fake upgrade must hold a slot: %v %v", res, err)
	}
	time.Sleep(450 * time.Millisecond)
	if res, err := http.Post(srv.URL+"/api/y", "application/json", strings.NewReader("{}")); err != nil || res.StatusCode != 200 {
		t.Fatalf("after the deadline: %v %v", res, err)
	}
}

// Without a body (GET) or with a finished body the deadline must not cut a long handler short.
func TestBodyDeadlineDoesNotCutLongHandlers(t *testing.T) {
	h := bodyDeadline(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			io.ReadAll(r.Body)
		}
		time.Sleep(400 * time.Millisecond)
		if r.Context().Err() != nil {
			http.Error(w, "cancelled", 499)
			return
		}
		w.WriteHeader(200)
	}), 150*time.Millisecond, 150*time.Millisecond)
	srv := httptest.NewServer(h)
	defer srv.Close()
	for _, m := range []string{"GET", "POST"} {
		req, _ := http.NewRequest(m, srv.URL+"/api/z", strings.NewReader(map[string]string{"GET": "", "POST": "{}"}[m]))
		res, err := http.DefaultClient.Do(req)
		if err != nil || res.StatusCode != 200 {
			t.Fatalf("%s: %v %v", m, res, err)
		}
	}
}

// review 2026-12-04: the forward_auth check for /files/* runs once per pdf.js range chunk; it must not take (or wait
// for) a slot, while any other method on that path, and every other route, still does.
func TestLimitSkipsFilesCheck(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{})
	h := limit(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			close(started)
			<-release
		}
		w.WriteHeader(204)
	}), 1, 50*time.Millisecond)
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/slow", nil))
	}()
	<-started
	defer func() { close(release); <-done }()
	for _, m := range []string{"GET", "HEAD"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(m, "/api/auth/files", nil))
		if w.Code != 204 {
			t.Fatalf("%s files check waited for a slot: %d", m, w.Code)
		}
	}
	for _, c := range []struct{ method, path string }{{"POST", "/api/auth/files"}, {"GET", "/api/auth/files/x"}, {"GET", "/api/auth/me"}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(c.method, c.path, nil))
		if w.Code != 503 {
			t.Fatalf("%s %s skipped the cap: %d", c.method, c.path, w.Code)
		}
	}
}
