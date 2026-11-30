// Package server builds the single HTTP handler behind every /api/* route. cmd/server runs it
// on our own server (and locally); the Next.js site proxies /api/* to it.
//
// Feature packages are wired in routes_<feature>.go files in this package:
//
//	func init() { register(func(mux httpx.Router) { content.Routes(mux) }) }
package server

import (
	"log"
	"net/http"
	"runtime/debug"
	"sync"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/launch"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/reqstats"
)

var (
	routes  []func(httpx.Router)
	once    sync.Once
	handler http.Handler
)

func register(fn func(httpx.Router)) { routes = append(routes, fn) }

// Handler returns the API handler, built once per instance.
func Handler() http.Handler {
	once.Do(func() {
		mux := http.NewServeMux()
		registerAll(mux)
		// reqstats: requests / 5xx / slow per minute for the admin health page (a panic counts as a 500)
		handler = recoverer(reqstats.Middleware(limitFromEnv(secure(mux))))
	})
	return handler
}

func secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		if h.Get("Cache-Control") == "" {
			h.Set("Cache-Control", "no-store")
		}
		if httpx.HasNUL(r) { // Postgres refuses NUL in text parameters: it was a 500 on every search
			httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				log.Printf("panic %s %s: %v\n%s", r.Method, r.URL.Path, v, debug.Stack())
				httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func registerAll(mux *http.ServeMux) []Route {
	registered := &collector{mux: mux}
	registered.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	for _, fn := range routes {
		fn(registered)
	}
	launch.Routes(registered, cronJobs(registered.routes))
	registered.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		httpx.Error(w, r, http.StatusNotFound, "not_found", httpx.MsgNotFound)
	})
	return registered.routes
}
