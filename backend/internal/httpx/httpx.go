// Package httpx holds small JSON and error helpers shared by all API handlers.
package httpx

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
)

func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Msg is a user-facing message in both UI languages.
type Msg struct{ KK, RU string }

// Lang picks kk or ru from ?lang=, then the Accept-Language header; kk by default.
func Lang(r *http.Request) string {
	if l := r.URL.Query().Get("lang"); l == "ru" || l == "kk" {
		return l
	}
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Accept-Language")), "ru") {
		return "ru"
	}
	return "kk"
}

// Error writes {"error":{"code","message"}} with the message in the request's language.
func Error(w http.ResponseWriter, r *http.Request, status int, code string, m Msg) {
	text := m.KK
	if Lang(r) == "ru" {
		text = m.RU
	}
	JSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": text}})
}

var (
	MsgBad      = Msg{"Сұраныс дұрыс емес.", "Некорректный запрос."}
	MsgNotFound = Msg{"Мұндай бет жоқ.", "Такой страницы нет."}
	MsgMethod   = Msg{"Бұл әдіс қолданылмайды.", "Метод не поддерживается."}
	MsgInternal = Msg{"Серверде қате шықты. Кейінірек қайталаңыз.", "Ошибка на сервере. Повторите позже."}
	MsgAuth     = Msg{"Алдымен аккаунтқа кіріңіз (Telegram не email).", "Сначала войдите в аккаунт (Telegram или email)."}
	MsgForbid   = Msg{"Бұл әрекетке рұқсат жоқ.", "Нет доступа к этому действию."}
	MsgSlow     = Msg{"Сұраныс тым жиі жіберілді. Сәл күтіп, қайталаңыз.", "Слишком частые запросы. Подождите и повторите."}
)

// ErrNUL: a JSON string held U+0000, which Postgres text and jsonb refuse (it was a 500).
var ErrNUL = errors.New("httpx: NUL character in JSON")

// Decode reads a JSON body of at most maxBytes into v. A "\u0000" anywhere is refused.
func Decode(r *http.Request, v any, maxBytes int64) error {
	raw, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, maxBytes))
	if err != nil {
		return err
	}
	if bytes.Contains(raw, []byte(`\u0000`)) {
		return ErrNUL
	}
	return json.NewDecoder(bytes.NewReader(raw)).Decode(v)
}

// HasNUL reports a NUL byte in the decoded path or query: Postgres refuses it in text parameters.
func HasNUL(r *http.Request) bool {
	return strings.ContainsRune(r.URL.Path, 0) || strings.Contains(r.URL.RawQuery, "%00") ||
		strings.ContainsRune(r.URL.RawQuery, 0)
}

// ClientIP returns the caller's IP as the reverse proxy in front reports it: X-Real-Ip (production Caddy sets it to
// the TCP peer with `header_up X-Real-IP {remote_host}`, overwriting what the client sent), then the first
// X-Forwarded-For entry. The value is the per-IP rate-limit key, so only a well-formed IP is taken (canonical form):
// when the header that would be used is not one, the TCP peer (RemoteAddr) is used instead and nothing a client wrote
// becomes a key (no made-up or 64 KB keys in rate_limits).
func ClientIP(r *http.Request) string {
	for _, h := range []string{"X-Real-Ip", "X-Forwarded-For"} {
		v := strings.TrimSpace(strings.Split(r.Header.Get(h), ",")[0])
		if v == "" {
			continue
		}
		if ip := net.ParseIP(v); ip != nil {
			return ip.String()
		}
		break
	}
	return remoteIP(r)
}

func remoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.String()
	}
	return "unknown"
}
