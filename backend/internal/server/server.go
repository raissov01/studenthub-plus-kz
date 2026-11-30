// Package server builds the single HTTP handler behind every /api/* route. cmd/server runs it
// on our own server (and locally); the Next.js site proxies /api/* to it.
//
// Feature packages are wired in routes_<feature>.go files in this package:
//
//	func init() { register(func(mux httpx.Router) { content.Routes(mux) }) }
package server

import (
	"fmt"
	"log"
	"net/http"
	"runtime"
	"strings"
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
		registered := registerAll(mux)
		// reqstats: requests / 5xx / slow per minute for the admin health page (a panic counts as a 500)
		handler = recoverer(reqstats.Middleware(limitFromEnv(secure(mux))), registered, log.Default())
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

func recoverer(next http.Handler, registered []Route, logger *log.Logger) http.Handler {
	patterns := make(map[string]struct{}, len(registered))
	for _, route := range registered {
		patterns[route.Pattern] = struct{}{}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recover() == nil {
				return
			}
			// ServeMux sets Pattern before invoking the route, but synthesized redirects can put
			// a request path there. Accept only registered patterns and classify the API fallback as unknown.
			route := "unknown"
			if _, ok := patterns[r.Pattern]; ok && r.Pattern != "/api/" {
				route = r.Pattern
			}
			const status = http.StatusInternalServerError
			logger.Printf("panic method=%s route=%q status=%d trace=%q", logMethod(r.Method), route, status, panicTrace())
			httpx.Error(w, r, status, "internal", httpx.MsgInternal)
		}()
		next.ServeHTTP(w, r)
	})
}

func logMethod(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodConnect, http.MethodOptions, http.MethodTrace:
		return method
	default:
		return "other"
	}
}

// Record only symbolic frames. Panic values and raw stack arguments can carry request data.
func panicTrace() string {
	var callers [32]uintptr
	n := runtime.Callers(2, callers[:])
	frames := runtime.CallersFrames(callers[:n])
	var trace strings.Builder
	for {
		frame, more := frames.Next()
		fmt.Fprintf(&trace, "%s:%d\n", frame.Function, frame.Line)
		if !more {
			return trace.String()
		}
	}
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
