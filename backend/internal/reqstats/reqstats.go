// Package reqstats counts API answers per minute in memory — requests, 5xx answers and slow answers — for the admin
// health page (GET /api/admin/health → "api"). Fixed size (one bucket per minute of the last Window), no per-path or
// per-user data, a few atomic adds per request: cheap enough for the small shared VPS. It restarts empty with the
// process; that is fine for «how is it going right now».
package reqstats

import (
	"net/http"
	"sync"
	"time"
)

// Window is how far back Snapshot looks.
const Window = 15 * time.Minute

// SlowAfter: an answer slower than this counts as slow.
const SlowAfter = 2 * time.Second

const buckets = 16 // Window in minutes + the current, partial minute

type bucket struct {
	minute   int64 // unix minute this bucket holds; another value = stale
	requests int64
	errors   int64 // 5xx
	slow     int64
	totalMs  int64
}

var (
	mu   sync.Mutex
	ring [buckets]bucket
	now  = time.Now
)

// Record adds one answer.
func Record(status int, took time.Duration) {
	t := now()
	m := t.Unix() / 60
	mu.Lock()
	b := &ring[m%buckets]
	if b.minute != m {
		*b = bucket{minute: m}
	}
	b.requests++
	if status >= 500 {
		b.errors++
	}
	if took >= SlowAfter {
		b.slow++
	}
	b.totalMs += took.Milliseconds()
	mu.Unlock()
}

// Summary is the last Window.
type Summary struct {
	WindowMinutes int     `json:"windowMinutes"`
	Requests      int64   `json:"requests"`
	Errors5xx     int64   `json:"errors5xx"`
	ErrorRate     float64 `json:"errorRate"` // 0..1
	Slow          int64   `json:"slow"`
	AvgMs         int64   `json:"avgMs"`
}

// Snapshot sums the buckets of the last Window.
func Snapshot() Summary {
	m := now().Unix() / 60
	var s Summary
	var total int64
	mu.Lock()
	for _, b := range ring {
		if b.minute > m-int64(Window/time.Minute) && b.minute <= m {
			s.Requests += b.requests
			s.Errors5xx += b.errors
			s.Slow += b.slow
			total += b.totalMs
		}
	}
	mu.Unlock()
	s.WindowMinutes = int(Window / time.Minute)
	if s.Requests > 0 {
		s.ErrorRate = float64(s.Errors5xx) / float64(s.Requests)
		s.AvgMs = total / s.Requests
	}
	return s
}

// Reset empties the counters (tests).
func Reset() {
	mu.Lock()
	ring = [buckets]bucket{}
	mu.Unlock()
}

type recorder struct {
	http.ResponseWriter
	status int
}

func (r *recorder) WriteHeader(code int) {
	if r.status == 0 {
		r.status = code
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *recorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(b)
}

// Flush keeps streaming answers working through the wrapper.
func (r *recorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap lets http.ResponseController reach the real writer.
func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// Middleware records every answer of next. A panic is counted as a 500 by the recoverer outside it.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := now()
		rec := &recorder{ResponseWriter: w}
		defer func() {
			status := rec.status
			if v := recover(); v != nil {
				Record(http.StatusInternalServerError, now().Sub(start))
				panic(v)
			}
			if status == 0 {
				status = http.StatusOK
			}
			Record(status, now().Sub(start))
		}()
		next.ServeHTTP(rec, r)
	})
}
