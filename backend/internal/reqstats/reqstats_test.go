package reqstats

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func at(t time.Time) func() {
	old := now
	now = func() time.Time { return t }
	return func() { now = old }
}

func TestWindowCountsAndExpiry(t *testing.T) {
	Reset()
	base := time.Date(2026, 11, 14, 9, 0, 0, 0, time.UTC)
	defer at(base)()
	Record(200, 100*time.Millisecond)
	Record(500, 300*time.Millisecond)
	Record(503, 3*time.Second)
	Record(404, 0)
	s := Snapshot()
	if s.Requests != 4 || s.Errors5xx != 2 || s.Slow != 1 || s.ErrorRate != 0.5 || s.AvgMs != 850 || s.WindowMinutes != 15 {
		t.Fatalf("%+v", s)
	}
	// 14 minutes later the answers still count; 15 minutes later they are gone
	now = func() time.Time { return base.Add(14 * time.Minute) }
	Record(200, 0)
	if s := Snapshot(); s.Requests != 5 {
		t.Fatalf("14 min: %+v", s)
	}
	now = func() time.Time { return base.Add(15 * time.Minute) }
	if s := Snapshot(); s.Requests != 1 || s.Errors5xx != 0 {
		t.Fatalf("15 min: %+v", s)
	}
	// a bucket reused after a full turn of the ring starts empty
	now = func() time.Time { return base.Add(16 * time.Minute) }
	Record(500, 0)
	if s := Snapshot(); s.Requests != 2 || s.Errors5xx != 1 {
		t.Fatalf("ring reuse: %+v", s)
	}
}

func TestEmptyHasNoDivisionByZero(t *testing.T) {
	Reset()
	if s := Snapshot(); s.Requests != 0 || s.ErrorRate != 0 || s.AvgMs != 0 {
		t.Fatalf("%+v", s)
	}
}

func TestMiddlewareStatuses(t *testing.T) {
	Reset()
	h := Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			w.Write([]byte("x")) // implicit 200
		case "/empty": // no write at all: 200
		case "/err":
			w.WriteHeader(502)
		case "/panic":
			panic("boom")
		}
	}))
	for _, p := range []string{"/ok", "/empty", "/err"} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", p, nil))
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("panic swallowed: the recoverer outside must still see it")
			}
		}()
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/panic", nil))
	}()
	if s := Snapshot(); s.Requests != 4 || s.Errors5xx != 2 {
		t.Fatalf("%+v", s)
	}
}
