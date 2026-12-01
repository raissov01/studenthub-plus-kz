package server

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/reqstats"
)

// Building the handler panics on conflicting ServeMux patterns (e.g. two packages claiming
// "POST /api/events"); the feature routes answer 404 while their switch is off.
func TestHandlerBuildsAndSwitchesHide(t *testing.T) {
	t.Setenv("RATE_WRITE_PER_MIN", "10000") // earlier tests in this package share the in-memory limiter
	t.Setenv("FEATURE_EVENTS", "false")
	t.Setenv("FEATURE_AMBASSADOR", "false")
	h := Handler()
	for _, p := range []string{"/api/events/1", "/api/ambassador/rating", "/api/certificates/abcdefgh"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, p, nil))
		if w.Code != http.StatusNotFound {
			t.Errorf("GET %s with switches off: %d", p, w.Code)
		}
	}
	// the shared moderation queue serves every feature, so it stays on (admin only); students'
	// suggestions feed it and the admin content editor is not behind a switch either
	for _, c := range [][2]string{{"GET", "/api/admin/queue"}, {"PATCH", "/api/admin/queue/1"}, {"POST", "/api/submissions"},
		{"GET", "/api/submissions/my"}, {"GET", "/api/admin/content"}, {"POST", "/api/admin/content"}, {"DELETE", "/api/admin/content/adm-1"}} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(c[0], c[1], nil)
		r.Header.Set("Origin", "https://studenthub-plus-kz.vercel.app")
		h.ServeHTTP(w, r)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s anonymous with switches off: %d, want 401", c[0], c[1], w.Code)
		}
	}
}

func TestNULIsBadRequest(t *testing.T) {
	h := Handler()
	for _, p := range []string{"/api/quiz/s/%00", "/api/market/items?q=%00", "/api/qa/questions?q=a%00b"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, p, nil))
		if w.Code != http.StatusBadRequest {
			t.Errorf("GET %s: %d, want 400", p, w.Code)
		}
	}
}

func TestRecovererLogsOnlySafeDiagnostics(t *testing.T) {
	const (
		pathMarker   = "synthetic-path-capability"
		queryMarker  = "synthetic-query-capability"
		headerMarker = "synthetic-header-capability"
		bodyMarker   = "synthetic-body-capability"
		panicMarker  = "synthetic-panic-content"
		methodMarker = "synthetic-method-content"
	)
	mux := http.NewServeMux()
	routes := &collector{mux: mux}
	panicHandler := func(_ http.ResponseWriter, r *http.Request) {
		panic(panicMarker + "\r\n\x1b" + r.URL.String())
	}
	routes.HandleFunc("POST /api/private/{token}", panicHandler)
	routes.HandleFunc("GET /api/health", panicHandler)
	routes.HandleFunc("/api/private/{token}/", panicHandler)
	routes.HandleFunc("/api/", panicHandler)
	var output bytes.Buffer
	h := recoverer(reqstats.Middleware(limit(secure(mux), 1, 0)), routes.routes, log.New(&output, "", 0))

	for _, tt := range []struct {
		name, method, target, wantMethod, wantRoute string
		panicOnRedirect                             bool
	}{
		{name: "capability", method: http.MethodPost, target: "/api/private/" + pathMarker + "?token=" + queryMarker,
			wantMethod: http.MethodPost, wantRoute: "POST /api/private/{token}"},
		{name: "ordinary route", method: http.MethodHead, target: "/api/health",
			wantMethod: http.MethodHead, wantRoute: "GET /api/health"},
		{name: "malformed fallback", method: methodMarker + "\r\n\x1b", target: "/api/unregistered/" + pathMarker + "%0D%0A%1B",
			wantMethod: "other", wantRoute: "unknown"},
		{name: "synthetic redirect", method: http.MethodConnect, target: "/api/private/" + pathMarker + "?token=" + queryMarker,
			wantMethod: http.MethodConnect, wantRoute: "unknown", panicOnRedirect: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			output.Reset()
			r := httptest.NewRequest(http.MethodGet, tt.target, strings.NewReader(bodyMarker))
			r.Method = tt.method
			r.Header.Set("Authorization", "Bearer "+headerMarker)
			w := httptest.NewRecorder()
			if tt.panicOnRedirect {
				h.ServeHTTP(panicOnRedirect{w}, r)
			} else {
				h.ServeHTTP(w, r)
			}
			if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), `"code":"internal"`) {
				t.Fatalf("recovered response = %d %s", w.Code, w.Body.String())
			}
			got := output.String()
			want := `panic method=` + tt.wantMethod + ` route="` + tt.wantRoute + `" status=500 trace="`
			if !strings.HasPrefix(got, want) || !strings.Contains(got, "TestRecovererLogsOnlySafeDiagnostics") {
				t.Errorf("missing safe diagnostic fields or stack frames in %q", got)
			}
			for _, marker := range []string{pathMarker, queryMarker, headerMarker, bodyMarker, panicMarker, methodMarker} {
				if strings.Contains(got, marker) {
					t.Errorf("log exposed %q", marker)
				}
			}
			if strings.Count(got, "\n") != 1 || strings.ContainsAny(got, "\r\x1b") {
				t.Errorf("log contains injected control characters: %q", got)
			}
		})
	}
}

type panicOnRedirect struct{ http.ResponseWriter }

func (w panicOnRedirect) WriteHeader(status int) {
	// ServeMux answers a CONNECT subtree redirect with 301 before Go 1.26 and 307 after.
	if status == http.StatusMovedPermanently || status == http.StatusTemporaryRedirect {
		panic("synthetic redirect write failure")
	}
	w.ResponseWriter.WriteHeader(status)
}
