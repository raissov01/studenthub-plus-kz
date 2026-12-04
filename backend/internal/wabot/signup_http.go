package wabot

// The web side of sign-up and sign-in by WhatsApp (docs/WA_SIGNUP.md). All three routes answer 404 while
// FEATURE_WA_SIGNUP (or the bot's switches) is off, are anonymous, go through auth.Write (Origin check, IP throttle) and
// never say whether a number or a token belongs to anything.
//
//	POST /api/auth/whatsapp/request {"phone":"+7 701 …"}              -> {"ok":true,"ttlSeconds":300}
//	POST /api/auth/whatsapp/verify  {"phone":"…","code":"123456"}     -> {"user":{…},"needsConsent":false} + session cookie
//	POST /api/auth/whatsapp/link/peek {"token":"…"}                   -> {"name":"…","tail":"67","userId":1}  (spends nothing)
//	POST /api/auth/whatsapp/link/code {"token":"…"}                   -> {"ok":true,"ttlSeconds":300}  (the bot sends a confirmation code to the chat)
//	POST /api/auth/whatsapp/link    {"token":"…","code":"123456","replace":false} -> {"ok":true,"redirect":"/grades?t=platonus"} + session cookie
//	                                  409 session_conflict: the browser is signed in as another account and replace is not set

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

var (
	msgBadPhone  = httpx.Msg{KK: "Телефон нөмірі дұрыс емес. Мысалы: +7 701 123 45 67.", RU: "Неверный номер телефона. Например: +7 701 123 45 67."}
	msgBadWACode = httpx.Msg{KK: "Код қате немесе мерзімі өткен. Жаңа код сұраңыз.", RU: "Код неверный или устарел. Запросите новый."}
	msgBadLink   = httpx.Msg{KK: "Сілтеме жарамсыз, қолданылған немесе мерзімі өткен. WhatsApp-та жаңасын сұраңыз.", RU: "Ссылка недействительна, уже использована или истекла. Запросите новую в WhatsApp."}
)

// loginMinDuration: the request endpoint takes at least this long, found number or not.
const loginMinDuration = 300 * time.Millisecond

func signupRoutes(mux httpx.Router) {
	gate := func(h http.HandlerFunc) http.Handler {
		return features.RequireFunc("whatsapp", features.RequireFunc("whatsapp_private", features.RequireFunc("wa_signup", auth.Write(h)).ServeHTTP).ServeHTTP)
	}
	mux.Handle("POST /api/auth/whatsapp/request", gate(postLoginRequest))
	mux.Handle("POST /api/auth/whatsapp/verify", gate(postLoginVerify))
	mux.Handle("POST /api/auth/whatsapp/link/peek", gate(postLinkPeek))
	mux.Handle("POST /api/auth/whatsapp/link/code", gate(postLinkCode))
	mux.Handle("POST /api/auth/whatsapp/link", gate(postWebLink))
}

func tooMany(w http.ResponseWriter, r *http.Request, retry time.Duration) {
	w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
	httpx.Error(w, r, http.StatusTooManyRequests, "rate_limited", httpx.MsgSlow)
}

const (
	loginRequestsPerIPHour = 60
	loginRequestsPerIPDay  = 300
)

func postLoginRequest(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	defer func() { time.Sleep(max(0, loginMinDuration-time.Since(start))) }()
	s := Load()
	if !s.Ready() {
		httpx.Error(w, r, http.StatusServiceUnavailable, "whatsapp_not_configured", msgNotConfigured)
		return
	}
	var b struct {
		Phone string `json:"phone"`
	}
	if err := httpx.Decode(r, &b, 1<<10); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	digits, ok := NormalizePhone(b.Phone)
	if !ok {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_phone", msgBadPhone)
		return
	}
	// per IP: 60 an hour and 300 a day (was 200/h, no day cap): one host cannot walk a list of student numbers, a campus
	// NAT still has room (audit 2026-12-04 M6)
	ip := httpx.ClientIP(r)
	if ok, retry := allow(r.Context(), "wa:login:ip:"+ip, loginRequestsPerIPHour, time.Hour); !ok {
		tooMany(w, r, retry)
		return
	}
	if ok, retry := allow(r.Context(), "wa:login:ipday:"+ip, loginRequestsPerIPDay, 24*time.Hour); !ok {
		tooMany(w, r, retry)
		return
	}
	switch err := RequestLoginCode(r.Context(), s, digits); {
	case errors.Is(err, errThrottled):
		tooMany(w, r, time.Hour/3)
		return
	case err != nil:
		log.Printf("wabot: login request: %v", err)
		httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true, "ttlSeconds": int(LoginCodeTTL.Seconds())})
}

func postLoginVerify(w http.ResponseWriter, r *http.Request) {
	s := Load()
	if !s.Ready() {
		httpx.Error(w, r, http.StatusServiceUnavailable, "whatsapp_not_configured", msgNotConfigured)
		return
	}
	var b struct {
		Phone string `json:"phone"`
		Code  string `json:"code"`
	}
	if err := httpx.Decode(r, &b, 1<<10); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	digits, ok := NormalizePhone(b.Phone)
	if !ok {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_phone", msgBadPhone)
		return
	}
	if ok, retry := allow(r.Context(), "wa:login:verip:"+httpx.ClientIP(r), 300, 15*time.Minute); !ok {
		tooMany(w, r, retry)
		return
	}
	u, err := VerifyLoginCode(r.Context(), s, digits, b.Code)
	switch {
	case errors.Is(err, errThrottled):
		tooMany(w, r, 15*time.Minute/3)
		return
	case errors.Is(err, errCodeWrong):
		httpx.Error(w, r, http.StatusBadRequest, "invalid_code", msgBadWACode)
		return
	case err != nil:
		log.Printf("wabot: login verify: %v", err)
		httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
		return
	}
	if err := auth.OpenSession(w, r, u); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_code", msgBadWACode) // a staff role looks like a wrong code
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"user": u, "needsConsent": u.NeedsConsent()})
}

// PlatonusRedirect is where a consumed link leads (the Platonus tab of «Бағалар»).
const PlatonusRedirect = "/grades?t=platonus"

var (
	msgSessionConflict = httpx.Msg{KK: "Бұл браузерде басқа SIVA аккаунты ашық. Оны ауыстыруды растаңыз.", RU: "В этом браузере открыт другой аккаунт SIVA. Подтвердите переключение."}
	msgLinkWait        = httpx.Msg{KK: "Код жақында жіберілді. Бір минуттан кейін қайталаңыз.", RU: "Код только что отправлен. Повторите через минуту."}
)

// linkRequest reads {token} and applies the per-IP throttle shared by the three link routes.
func linkRequest(w http.ResponseWriter, r *http.Request, v any) (Settings, bool) {
	s := Load()
	if !s.Ready() {
		httpx.Error(w, r, http.StatusServiceUnavailable, "whatsapp_not_configured", msgNotConfigured)
		return s, false
	}
	if err := httpx.Decode(r, v, 1<<10); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return s, false
	}
	if ok, retry := allow(r.Context(), "wa:weblink:ip:"+httpx.ClientIP(r), 200, 10*time.Minute); !ok {
		tooMany(w, r, retry)
		return s, false
	}
	return s, true
}

func linkFail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, errLinkInvalid):
		httpx.Error(w, r, http.StatusBadRequest, "invalid_link", msgBadLink)
	case errors.Is(err, errLinkCodeWrong):
		httpx.Error(w, r, http.StatusBadRequest, "invalid_code", msgBadWACode)
	case errors.Is(err, errLinkWait):
		httpx.Error(w, r, http.StatusTooManyRequests, "rate_limited", msgLinkWait)
	default:
		log.Printf("wabot: web link: %v", err)
		httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
	}
}

func postLinkPeek(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Token string `json:"token"`
	}
	s, ok := linkRequest(w, r, &b)
	if !ok {
		return
	}
	info, err := PeekWebLink(r.Context(), s, b.Token)
	if err != nil {
		linkFail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, map[string]any{"name": info.Name, "tail": info.Tail, "userId": info.UserID})
}

func postLinkCode(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Token string `json:"token"`
	}
	s, ok := linkRequest(w, r, &b)
	if !ok {
		return
	}
	if err := SendLinkCode(r.Context(), s, b.Token); err != nil {
		linkFail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true, "ttlSeconds": int(LinkCodeTTL.Seconds())})
}

func postWebLink(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Token   string `json:"token"`
		Code    string `json:"code"`
		Replace bool   `json:"replace"`
	}
	s, ok := linkRequest(w, r, &b)
	if !ok {
		return
	}
	// another account's session is never replaced silently
	if cur := auth.Current(r); cur != nil && !b.Replace {
		if info, err := PeekWebLink(r.Context(), s, b.Token); err == nil && info.UserID != cur.ID {
			httpx.Error(w, r, http.StatusConflict, "session_conflict", msgSessionConflict)
			return
		}
	}
	u, err := ConsumeWebLink(r.Context(), s, b.Token, b.Code)
	if err != nil {
		linkFail(w, r, err)
		return
	}
	if err := auth.OpenSession(w, r, u); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_link", msgBadLink)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true, "redirect": PlatonusRedirect})
}
