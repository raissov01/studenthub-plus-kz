// Package content serves GET /api/content: opportunities, jobs and discounts from Google
// Sheets (published CSV links in env), with in-memory and data/*.json fallbacks.
// See docs/CONTENT.md. Ported from legacy/api/content.js and legacy/js/lib/content.
package content

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"net/http"
	"os"
	"time"
)

// Default is the loader used by the HTTP handler; its memory lives as long as the instance.
var Default = &Loader{SheetTTL: time.Minute}

func Routes(mux httpx.Router) {
	mux.HandleFunc("GET /api/content", Handler(Default))
}

// Handler serves GET/HEAD with the given loader.
func Handler(l *Loader) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{
				"error": map[string]string{"code": "method", "message": "Тек GET сұранысы қабылданады."},
			})
			return
		}
		// A client hanging up must not abort the Sheets fetch (and wipe the memory refresh).
		ctx := context.WithoutCancel(r.Context())
		body := l.shared(func() []byte { return encode(safeLoad(l, ctx)) })
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(body)
		}
	}
}

// flight is one Load and its encoded answer, shared by every request that arrives while it runs.
type flight struct {
	done chan struct{}
	body []byte
}

// shared runs load once for all the requests that ask while it is running (the 9:00 rush: thousands of identical
// feed requests a minute used to build and encode the feed, and query the extra sources, once each). Nothing is kept
// after the answer: the next request after it starts a fresh Load, so a change is visible as soon as before.
func (l *Loader) shared(load func() []byte) []byte {
	l.mu.Lock()
	if f := l.inflight; f != nil {
		l.mu.Unlock()
		<-f.done
		return f.body
	}
	f := &flight{done: make(chan struct{})}
	l.inflight = f
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		l.inflight = nil
		l.mu.Unlock()
		close(f.done)
	}()
	f.body = load()
	return f.body
}

func encode(v any) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return []byte(`{"opportunities":[],"jobs":[],"discounts":[],"source":"fallback"}` + "\n")
	}
	return b.Bytes()
}

func safeLoad(l *Loader, ctx context.Context) (c Content) {
	defer func() {
		if v := recover(); v != nil {
			// Load already isolates failures per list; this is a last resort.
			fmt.Fprintf(os.Stderr, "[content] күтпеген қате: %v\n", v)
			c = Content{Opportunities: []Record{}, Jobs: []Record{}, Discounts: []Record{}, Source: "fallback"}
		}
	}()
	return l.Load(ctx, time.Now())
}

// writeJSON matches JSON.stringify output: no HTML escaping of <, > and &.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}
