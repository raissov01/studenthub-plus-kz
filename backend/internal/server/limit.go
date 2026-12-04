package server

import (
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// MsgBusy: the API is at its limit of requests in progress and this one waited too long for a turn.
var MsgBusy = httpx.Msg{KK: "Сервер қазір тым бос емес. Бірнеше секундтан соң қайталаңыз.", RU: "Сервер сейчас перегружен. Повторите через несколько секунд."}

// limit lets at most n requests run at once (API_MAX_INFLIGHT, 64 by default); the rest wait in line for up to wait
// (API_QUEUE_WAIT_MS, 8 s) and then get 503 «busy» with Retry-After. A 9:00 rush on the shared VPS (API MemoryMax
// ~150M, 4 database connections) otherwise had every request build its answer at the same time: memory went to
// ~130 MiB and every answer slowed down together (scripts/load, docs/PWA.md → «Жүктеме»). n <= 0 turns it off.
// The live-quiz WebSocket (GET /api/quiz/live/ws with Upgrade: websocket) holds its connection for minutes and never
// takes a slot; neither does /api/health, nor the edge Caddy's forward_auth check for /files/* (isFilesCheck): pdf.js
// reads a book in 256 KB range chunks and every chunk asks it once, so a few readers would otherwise fill the slots
// (and queue the rest of the API behind them) with a check that is a cache hit or one session lookup.
// An Upgrade header on any other route changes nothing.
func limit(next http.Handler, n int, wait time.Duration) http.Handler {
	if n <= 0 {
		return next
	}
	slots := make(chan struct{}, n)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/health" || isFilesCheck(r) || liveSocket(r) {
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

// liveSocket: the one WebSocket route (quiz/quiz.go). Only the header is client-controlled, so the exemption is tied
// to the method and the exact path too: `Upgrade: websocket` on a POST must not lift the slot cap or the body deadline.
func liveSocket(r *http.Request) bool {
	return r.Method == http.MethodGet && r.URL.Path == "/api/quiz/live/ws" && strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
}

// isFilesCheck: the bodyless GET/HEAD the edge Caddy sends to auth.FilesPath before serving a /files/* request.
func isFilesCheck(r *http.Request) bool {
	return (r.Method == http.MethodGet || r.Method == http.MethodHead) && r.URL.Path == auth.FilesPath
}

func limitFromEnv(next http.Handler) http.Handler {
	body := bodyDeadline(next,
		time.Duration(config.Int("API_BODY_TIMEOUT_MS", 15000))*time.Millisecond,
		time.Duration(config.Int("API_UPLOAD_TIMEOUT_MS", 120000))*time.Millisecond)
	return limit(body, config.Int("API_MAX_INFLIGHT", 64), time.Duration(config.Int("API_QUEUE_WAIT_MS", 8000))*time.Millisecond)
}

// bodyDeadline bounds how long a client may take to send a request body. Without it a slow POST (one byte a second
// against a declared Content-Length) holds one of the limit() slots for ever and a handful of connections from one
// IP starve the whole API. The deadline is set on the connection with http.ResponseController, so it covers the
// body reads of every handler (httpx.ReadAll, MultipartReader, ...) and a read that runs out gets a timeout error.
// Multipart bodies and the file/AI-upload routes get the longer upload budget (a 50 MB quiz upload on a phone link).
// Not applied: WebSocket upgrades (live quiz), /api/internal/wa/ (the bot on the private network), /api/health, and
// requests without a body (their background connection read must not time out and cancel the request context).
// No WriteTimeout is set on the server: AI answers and the wabot NDJSON stream write late and for minutes.
// Once the body has been read (EOF) the deadline is cleared, so long-running handlers are not cut short.
func bodyDeadline(next http.Handler, def, upload time.Duration) http.Handler {
	if def <= 0 {
		return next
	}
	if upload < def {
		upload = def
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body == nil || r.Body == http.NoBody || r.ContentLength == 0 ||
			r.URL.Path == "/api/health" || strings.HasPrefix(r.URL.Path, "/api/internal/wa/") || liveSocket(r) {
			next.ServeHTTP(w, r)
			return
		}
		d := def
		if isUpload(r) {
			d = upload
		}
		rc := http.NewResponseController(w)
		if err := rc.SetReadDeadline(time.Now().Add(d)); err != nil {
			next.ServeHTTP(w, r) // writer without deadlines (tests): nothing to enforce
			return
		}
		r.Body = &deadlineBody{ReadCloser: r.Body, rc: rc}
		next.ServeHTTP(w, r)
	})
}

var uploadPrefixes = []string{"/api/quiz/generate/", "/api/print/uploads", "/api/portfolio/certificates", "/api/notebook/"}

func isUpload(r *http.Request) bool {
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/") {
		return true
	}
	for _, p := range uploadPrefixes {
		if strings.HasPrefix(r.URL.Path, p) {
			return true
		}
	}
	return false
}

// deadlineBody clears the connection read deadline once the body is fully read (or failed / closed).
type deadlineBody struct {
	io.ReadCloser
	rc   *http.ResponseController
	done bool
}

func (b *deadlineBody) clear() {
	if !b.done {
		b.done = true
		_ = b.rc.SetReadDeadline(time.Time{})
	}
}

func (b *deadlineBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil {
		b.clear()
	}
	return n, err
}

func (b *deadlineBody) Close() error {
	err := b.ReadCloser.Close()
	b.clear()
	return err
}
