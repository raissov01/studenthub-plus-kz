package wabot

// The web side of sign-up and sign-in by WhatsApp (docs/WA_SIGNUP.md). All three routes answer 404 while
// FEATURE_WA_SIGNUP (or the bot's switches) is off, are anonymous, go through auth.Write (Origin check, IP throttle) and
// never say whether a number or a token belongs to anything.
//
//	POST /api/auth/whatsapp/request {"phone":"+7 701 …"}              -> {"ok":true,"ttlSeconds":300}
//	POST /api/auth/whatsapp/verify  {"phone":"…","code":"123456"}     -> {"user":{…},"needsConsent":false} + session cookie
//	POST /api/auth/whatsapp/link    {"token":"…"}                      -> {"ok":true,"redirect":"/grades?t=platonus"} + session cookie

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
	mux.Handle("POST /api/auth/whatsapp/link", gate(postWebLink))
}

func tooMany(w http.ResponseWriter, r *http.Request, retry time.Duration) {
	w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
	httpx.Error(w, r, http.StatusTooManyRequests, "rate_limited", httpx.MsgSlow)
}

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
	if ok, retry := allow(r.Context(), "wa:login:ip:"+httpx.ClientIP(r), 20, time.Hour); !ok {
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
	if ok, retry := allow(r.Context(), "wa:login:verip:"+httpx.ClientIP(r), 30, 15*time.Minute); !ok {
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

func postWebLink(w http.ResponseWriter, r *http.Request) {
	s := Load()
	if !s.Ready() {
		httpx.Error(w, r, http.StatusServiceUnavailable, "whatsapp_not_configured", msgNotConfigured)
		return
	}
	var b struct {
		Token string `json:"token"`
	}
	if err := httpx.Decode(r, &b, 1<<10); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	if ok, retry := allow(r.Context(), "wa:weblink:ip:"+httpx.ClientIP(r), 20, 10*time.Minute); !ok {
		tooMany(w, r, retry)
		return
	}
	u, err := ConsumeWebLink(r.Context(), s, b.Token)
	switch {
	case errors.Is(err, errLinkInvalid):
		httpx.Error(w, r, http.StatusBadRequest, "invalid_link", msgBadLink)
		return
	case err != nil:
		log.Printf("wabot: web link: %v", err)
		httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
		return
	}
	if err := auth.OpenSession(w, r, u); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_link", msgBadLink)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true, "redirect": PlatonusRedirect})
}
