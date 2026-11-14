package server

import (
	"net/http"
	"strings"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// MsgBusy: the API is at its limit of requests in progress and this one waited too long for a turn.
var MsgBusy = httpx.Msg{KK: "Сервер қазір тым бос емес. Бірнеше секундтан соң қайталаңыз.", RU: "Сервер сейчас перегружен. Повторите через несколько секунд."}

// limit lets at most n requests run at once (API_MAX_INFLIGHT, 64 by default); the rest wait in line for up to wait
// (API_QUEUE_WAIT_MS, 8 s) and then get 503 «busy» with Retry-After. A 9:00 rush on the shared VPS (API MemoryMax
// ~150M, 4 database connections) otherwise had every request build its answer at the same time: memory went to
// ~130 MiB and every answer slowed down together (scripts/load, docs/PWA.md → «Жүктеме»). n <= 0 turns it off.
// WebSocket upgrades (live quiz) hold their connection for minutes and never take a slot; neither does /api/health.
func limit(next http.Handler, n int, wait time.Duration) http.Handler {
	if n <= 0 {
		return next
	}
	slots := make(chan struct{}, n)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/health" || strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			next.ServeHTTP(w, r)
			return
		}
		select {
		case slots <- struct{}{}:
		default:
			t := time.NewTimer(wait)
			select {
			case slots <- struct{}{}:
				t.Stop()
			case <-r.Context().Done():
				t.Stop()
				return // the client is gone
			case <-t.C:
				w.Header().Set("Retry-After", "2")
				httpx.Error(w, r, http.StatusServiceUnavailable, "busy", MsgBusy)
				return
			}
		}
		defer func() { <-slots }()
		next.ServeHTTP(w, r)
	})
}

func limitFromEnv(next http.Handler) http.Handler {
	return limit(next, config.Int("API_MAX_INFLIGHT", 64), time.Duration(config.Int("API_QUEUE_WAIT_MS", 8000))*time.Millisecond)
}
