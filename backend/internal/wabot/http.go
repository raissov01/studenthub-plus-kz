package wabot

// API contract (FEATURE_WHATSAPP; every route answers 404 like an unknown one while the switch is off). The student
// routes also need FEATURE_WHATSAPP_PRIVATE (the account features of the private chat; /api/config features.whatsapp_private).
//
// Student (signed in; writes through auth.Write):
//
//	GET    /api/me/whatsapp            -> {"enabled":bool, "linked":bool, "linkedAt":string|null, "remindLessons":bool,
//	                                       "botNumber":string, "lessonReminders":bool}
//	                                      enabled=false: the bot is not configured (secrets missing) — hide the button.
//	                                      lessonReminders: the server can deliver WhatsApp lesson reminders.
//	POST   /api/me/whatsapp/code       {} -> {"code":"AB34XYZ", "expiresAt":RFC3339, "ttlSeconds":600, "botNumber":string}
//	                                      a new one-time code (7 chars, 10 minutes, single use; earlier codes die);
//	                                      429 rate_limited (5 per hour), 503 whatsapp_not_configured
//	PUT    /api/me/whatsapp            {"remindLessons":bool} -> same body as GET; 409 not_linked
//	DELETE /api/me/whatsapp            -> {"linked":false} (unlink; idempotent)
//
// Admin (role admin; audited in audit_log):
//
//	GET    /api/admin/whatsapp         -> {"ready":bool, "envPaused":bool, "paused":bool, "blockedGroups":[hash…]}
//	PUT    /api/admin/whatsapp         {"paused"?:bool, "block"?:string, "unblock"?:string} -> same as GET
//	                                      block/unblock: a group id «…@g.us» or the 24-hex hash the bot logs
//
// Internal (the wabot container only; header X-WA-Bot-Secret = WA_BOT_SECRET, constant-time; refused with 404 when
// the request came through the public proxy, i.e. carries X-Forwarded-For / X-Real-IP / Forwarded):
//
//	POST   /api/internal/wa/message    Incoming JSON (bot.go) -> {"replies":[{"text"?, "document"?:{fileName,mime,data(base64)}, "audio"?:{mime,data(base64),seconds}, "video"?:{key,caption,mime,data(base64),seconds,width,height,thumb(base64)} (text = the plain answer, sent alone if the video fails), "quote"?, "reaction"? (an allow-listed emoji for the incoming message; alone = reaction only, reaction.go), "sticker"?:{key,mime,data(base64)} (sent after text; alone = sticker only, sticker.go)}]}
//	POST   /api/internal/wa/outbox     {} -> {"messages":[{"id", "chat", "text"?, "document"?}]} (offered again after 2 minutes until acknowledged, 5 tries)
//	POST   /api/internal/wa/outbox/ack {"ids":[…]} -> {"ok":true}: these were sent
//	POST   /api/internal/wa/gone       {"chat":"…@g.us"} -> {"ok":true}: the bot left / cannot post; the group's timetable stops
//	Incoming also carries "senderAdmin": the author is an admin of the WhatsApp group (timetable commands).

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
)

// SecretHeader carries WA_BOT_SECRET.
const SecretHeader = "X-WA-Bot-Secret"

func init() {
	me.RegisterExport("whatsapp", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, `select linked_at, remind_lessons from wa_links where user_id = app_user_id()`)
	})
	// sign-up / sign-in by WhatsApp: the one-time links and codes issued to the student (times only, never the secrets)
	me.RegisterExport("whatsapp_web_links", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, `select purpose, created_at, expires_at, used_at from wa_web_links where user_id = app_user_id() order by created_at`)
	})
	me.RegisterExport("whatsapp_login_codes", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, `select attempts, created_at, expires_at, used_at from wa_login_codes where user_id = app_user_id() order by created_at`)
	})
}

var (
	msgNotConfigured = httpx.Msg{KK: "WhatsApp бот әзірге қосылмаған.", RU: "WhatsApp-бот пока не подключён."}
	msgNotLinked     = httpx.Msg{KK: "Алдымен WhatsApp-ты қосыңыз.", RU: "Сначала подключите WhatsApp."}
	msgLastLogin     = httpx.Msg{KK: "WhatsApp — аккаунтқа кірудің жалғыз жолы. Алдымен Telegram, email не Platonus қосыңыз, әйтпесе аккаунтқа кіре алмай қаласыз.", RU: "WhatsApp сейчас единственный способ входа. Сначала добавьте Telegram, email или Platonus, иначе вы потеряете доступ к аккаунту."}
	msgBadBlock      = httpx.Msg{KK: "Топ id-і (…@g.us) не 24 таңбалы хэш керек.", RU: "Нужен id группы (…@g.us) или 24-значный хэш."}
)

// Routes wires the student, admin and internal endpoints.
func Routes(mux httpx.Router) {
	on := func(h http.HandlerFunc) http.Handler { return features.RequireFunc("whatsapp", h) }
	// the account features of the private chat: a second switch (FEATURE_WHATSAPP_PRIVATE), off while only groups run
	priv := func(h http.HandlerFunc) http.Handler {
		return on(features.RequireFunc("whatsapp_private", h).ServeHTTP)
	}
	mux.Handle("GET /api/me/whatsapp", priv(auth.Need(getMine)))
	mux.Handle("POST /api/me/whatsapp/code", priv(auth.Write(auth.Need(postCode))))
	mux.Handle("PUT /api/me/whatsapp", priv(auth.Write(auth.Need(putMine))))
	mux.Handle("DELETE /api/me/whatsapp", priv(auth.Write(auth.Need(deleteMine))))
	mux.Handle("GET /api/admin/whatsapp", on(auth.NeedRole(getAdmin, "admin")))
	mux.Handle("PUT /api/admin/whatsapp", on(auth.Write(auth.NeedRole(putAdmin, "admin"))))
	mux.Handle("POST /api/internal/wa/message", on(internal(postMessage)))
	mux.Handle("POST /api/internal/wa/outbox", on(internal(postOutbox)))
	mux.Handle("POST /api/internal/wa/gone", on(internal(postGone)))
	mux.Handle("POST /api/internal/wa/outbox/ack", on(internal(postAck)))
	signupRoutes(mux)
}

func fail(w http.ResponseWriter, r *http.Request, what string, err error) {
	log.Printf("wabot: %s: %v", what, err)
	httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
}

// internal: only the wabot container, by the shared secret, and never through the public proxy.
func internal(h func(http.ResponseWriter, *http.Request, Settings)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("X-Real-IP") != "" || r.Header.Get("Forwarded") != "" {
			httpx.Error(w, r, http.StatusNotFound, "not_found", httpx.MsgNotFound)
			return
		}
		s := Load()
		if !s.Ready() {
			httpx.Error(w, r, http.StatusServiceUnavailable, "whatsapp_not_configured", msgNotConfigured)
			return
		}
		got := r.Header.Get(SecretHeader)
		if got == "" || subtle.ConstantTimeCompare([]byte(got), []byte(s.Secret)) != 1 {
			httpx.Error(w, r, http.StatusUnauthorized, "unauthorized", httpx.MsgAuth)
			return
		}
		h(w, r, s)
	}
}

type progressKey struct{}

func postMessage(w http.ResponseWriter, r *http.Request, s Settings) {
	var in Incoming
	if err := httpx.Decode(r, &in, 6<<20); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	if in.Joined {
		if !in.Group || !strings.HasSuffix(NormalizeChat(in.Chat), "@g.us") {
			httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
			return
		}
		if err := WelcomeGroup(r.Context(), s, in.Chat); err != nil {
			fail(w, r, "group welcome", err)
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"replies": []Reply{}})
		return
	}

	stream := r.Header.Get("Accept") == "application/x-ndjson"
	ctx := r.Context()
	enc := json.NewEncoder(w)
	if stream {
		w.Header().Set("Content-Type", "application/x-ndjson")
		sent := false
		ctx = context.WithValue(ctx, progressKey{}, func(message string) {
			if sent {
				return
			}
			sent = true
			if enc.Encode(map[string]any{"progress": Reply{Text: message}}) == nil {
				_ = http.NewResponseController(w).Flush()
			}
		})
	}
	replies := Handle(ctx, s, in)
	if replies == nil {
		replies = []Reply{}
	}
	if stream {
		_ = enc.Encode(map[string]any{"replies": replies})
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"replies": replies})
}

func postOutbox(w http.ResponseWriter, r *http.Request, s Settings) {
	msgs := Outbox(r.Context(), s)
	if msgs == nil {
		msgs = []OutMsg{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"messages": msgs})
}

// postAck: the transport sent these outbox messages.
func postAck(w http.ResponseWriter, r *http.Request, _ Settings) {
	var b struct {
		IDs []string `json:"ids"`
	}
	if err := httpx.Decode(r, &b, 8<<10); err != nil || len(b.IDs) > 100 {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	if err := Ack(r.Context(), b.IDs); err != nil {
		fail(w, r, "ack", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true})
}

// postGone: the bot was removed from a group or may not post there: its timetable posts stop.
func postGone(w http.ResponseWriter, r *http.Request, s Settings) {
	var b struct {
		Chat string `json:"chat"`
	}
	if err := httpx.Decode(r, &b, 1<<10); err != nil || !strings.HasSuffix(NormalizeChat(b.Chat), "@g.us") {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	if err := GroupGone(r.Context(), s, b.Chat); err != nil {
		fail(w, r, "gone", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true})
}

func mine(w http.ResponseWriter, r *http.Request, u *auth.User) {
	s := Load()
	l, err := LoadLink(r.Context(), u.ID)
	if err != nil {
		fail(w, r, "load link", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"enabled": s.Ready(), "linked": l.Linked, "linkedAt": l.LinkedAt,
		"remindLessons": l.RemindLessons, "botNumber": s.BotNumber, "lessonReminders": DueLessons != nil})
}

func getMine(w http.ResponseWriter, r *http.Request, u *auth.User) { mine(w, r, u) }

func postCode(w http.ResponseWriter, r *http.Request, u *auth.User) {
	s := Load()
	if !s.Ready() {
		httpx.Error(w, r, http.StatusServiceUnavailable, "whatsapp_not_configured", msgNotConfigured)
		return
	}
	if u.NeedsConsent() {
		httpx.Error(w, r, http.StatusForbidden, "consent_required", httpx.Msg{KK: "Алдымен деректер келісімін беріңіз.", RU: "Сначала дайте согласие на данные."})
		return
	}
	if ok, retry := allow(r.Context(), "wa:code:"+strconv.FormatInt(u.ID, 10), 5, time.Hour); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
		httpx.Error(w, r, http.StatusTooManyRequests, "rate_limited", httpx.MsgSlow)
		return
	}
	code, exp, err := IssueCode(r.Context(), s, u.ID)
	if err != nil {
		fail(w, r, "issue code", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"code": code, "expiresAt": exp.UTC().Format(time.RFC3339), "ttlSeconds": int(CodeTTL.Seconds()), "botNumber": s.BotNumber})
}

func putMine(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var b struct {
		RemindLessons *bool `json:"remindLessons"`
	}
	if err := httpx.Decode(r, &b, 1<<10); err != nil || b.RemindLessons == nil {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	ok, err := SetRemindLessons(r.Context(), u.ID, *b.RemindLessons)
	if err != nil {
		fail(w, r, "remind", err)
		return
	}
	if !ok {
		httpx.Error(w, r, http.StatusConflict, "not_linked", msgNotLinked)
		return
	}
	mine(w, r, u)
}

func deleteMine(w http.ResponseWriter, r *http.Request, u *auth.User) {
	if sole, err := onlyLoginIsWhatsApp(r.Context(), u.ID); err != nil {
		fail(w, r, "unlink check", err)
		return
	} else if sole {
		httpx.Error(w, r, http.StatusConflict, "last_login_method", msgLastLogin)
		return
	}
	if err := Unlink(r.Context(), u.ID); err != nil {
		fail(w, r, "unlink", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"linked": false})
}

func adminState(w http.ResponseWriter, r *http.Request) {
	s := Load()
	var p bool
	blocked := []string{}
	err := db.Tx(r.Context(), func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `select paused from wa_control where id`).Scan(&p); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		rows, err := tx.Query(r.Context(), `select group_hash from wa_group_blocks order by created_at desc limit 500`)
		if err != nil {
			return err
		}
		blocked, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if err != nil {
		fail(w, r, "admin state", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ready": s.Ready(), "envPaused": s.Paused, "paused": p, "blockedGroups": blocked})
}

func getAdmin(w http.ResponseWriter, r *http.Request, _ *auth.User) { adminState(w, r) }

var reGroupHash = regexp.MustCompile(`^[0-9a-f]{24}$`)

// groupHashOf accepts a group id or the hash the logs show.
func groupHashOf(s Settings, v string) (string, bool) {
	v = strings.ToLower(strings.TrimSpace(v))
	if reGroupHash.MatchString(v) {
		return v, true
	}
	if c := NormalizeChat(v); strings.HasSuffix(c, "@g.us") && s.Key != nil {
		return s.HashHex("chat", c), true
	}
	return "", false
}

func putAdmin(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var b struct {
		Paused  *bool  `json:"paused"`
		Block   string `json:"block"`
		Unblock string `json:"unblock"`
	}
	if err := httpx.Decode(r, &b, 2<<10); err != nil || (b.Paused == nil && b.Block == "" && b.Unblock == "") {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	s := Load()
	var block, unblock string
	if b.Block != "" {
		h, ok := groupHashOf(s, b.Block)
		if !ok {
			httpx.Error(w, r, http.StatusBadRequest, "invalid_group", msgBadBlock)
			return
		}
		block = h
	}
	if b.Unblock != "" {
		h, ok := groupHashOf(s, b.Unblock)
		if !ok {
			httpx.Error(w, r, http.StatusBadRequest, "invalid_group", msgBadBlock)
			return
		}
		unblock = h
	}
	err := db.Tx(r.Context(), func(tx pgx.Tx) error {
		ctx := r.Context()
		if b.Paused != nil {
			if _, err := tx.Exec(ctx, `insert into wa_control (id, paused, updated_by, updated_at) values (true, $1, $2, now())
				on conflict (id) do update set paused = excluded.paused, updated_by = excluded.updated_by, updated_at = now()`, *b.Paused, u.ID); err != nil {
				return err
			}
		}
		if block != "" {
			if _, err := tx.Exec(ctx, `insert into wa_group_blocks (group_hash, created_by) values ($1, $2) on conflict do nothing`, block, u.ID); err != nil {
				return err
			}
		}
		if unblock != "" {
			if _, err := tx.Exec(ctx, `delete from wa_group_blocks where group_hash = $1`, unblock); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `insert into audit_log (actor_id, action, meta) values ($1, 'whatsapp_control',
			jsonb_strip_nulls(jsonb_build_object('paused', $2::boolean, 'block', nullif($3, ''), 'unblock', nullif($4, ''))))`, u.ID, b.Paused, block, unblock)
		return err
	})
	if err != nil {
		fail(w, r, "admin put", err)
		return
	}
	adminState(w, r)
}
