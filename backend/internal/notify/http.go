package notify

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/cronrun"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/ratelimit"
)

func init() {
	me.RegisterExport("notificationPrefs", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, "select * from notify_prefs where user_id = app_user_id()")
	})
	me.RegisterExport("notificationOutbox", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, "select id, category, text, not_before, state, created_at from notify_outbox where user_id = app_user_id() order by id")
	})
}

var (
	MsgQuiet = httpx.Msg{KK: "Тыныш уақыт ҚҚ:ММ форматында болуы керек, басы мен соңы әртүрлі.", RU: "Тихие часы — в формате ЧЧ:ММ, начало и конец должны отличаться."}
	MsgCap   = httpx.Msg{KK: "Күндік шек 1-ден 3-ке дейін болуы керек.", RU: "Дневной лимит — от 1 до 3."}
)

// Routes wires GET/PUT /api/me/notifications, the in-site inbox (GET /api/me/inbox, POST
// /api/me/inbox/read) and the hourly outbox job GET /api/cron/notify.
func Routes(mux httpx.Router) {
	mux.HandleFunc("GET /api/me/notifications", auth.Need(getPrefs))
	mux.HandleFunc("PUT /api/me/notifications", auth.Write(auth.Need(putPrefs)))
	mux.HandleFunc("GET /api/cron/notify", cron)
	mux.HandleFunc("GET /api/me/inbox", auth.Need(getInbox))
	mux.HandleFunc("POST /api/me/inbox/read", auth.Write(auth.Need(markRead)))
}

// PrefsJSON is the wire shape of Prefs.
type PrefsJSON struct {
	Categories map[Category]bool `json:"categories"`
	QuietHours QuietJSON         `json:"quietHours"`
	DailyCap   int               `json:"dailyCap"`
	Locked     []Category        `json:"locked"`
}

type QuietJSON struct {
	Enabled  bool   `json:"enabled"`
	Start    string `json:"start"`
	End      string `json:"end"`
	Timezone string `json:"timezone"`
}

// JSON renders p for the API: the categories the student is offered (ShownFor; CatSocial only while the feed is on for
// them).
func (p Prefs) JSON(userID int64) PrefsJSON {
	cats := map[Category]bool{}
	for _, c := range ShownFor(userID) {
		cats[c] = p.Allows(c)
	}
	return PrefsJSON{
		Categories: cats,
		QuietHours: QuietJSON{Enabled: p.QuietEnabled, Start: Clock(p.QuietStart), End: Clock(p.QuietEnd), Timezone: "Asia/Almaty"},
		DailyCap:   p.DailyCap,
		Locked:     []Category{},
	}
}

func fail(w http.ResponseWriter, r *http.Request, what string, err error) {
	log.Printf("notify: %s: %v", what, err)
	httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
}

func getPrefs(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var p Prefs
	err := db.WithUser(r.Context(), u.ID, func(tx pgx.Tx) error {
		var err error
		p, err = LoadPrefs(r.Context(), tx, u.ID)
		return err
	})
	if err != nil {
		fail(w, r, "get prefs", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"prefs": p.JSON(u.ID)})
}

// prefsPatch: every field optional; only the given ones change.
type prefsPatch struct {
	Categories map[string]bool `json:"categories"`
	QuietHours *struct {
		Enabled *bool   `json:"enabled"`
		Start   *string `json:"start"`
		End     *string `json:"end"`
	} `json:"quietHours"`
	DailyCap *int `json:"dailyCap"`
}

// apply validates the patch onto p; it returns an error code and message on bad input.
func (b prefsPatch) apply(p *Prefs) (string, httpx.Msg) {
	for k, on := range b.Categories {
		c := Category(k)
		switch {
		case c.valid():
			p.On[c] = on
		default:
			return "unknown_category", httpx.MsgBad
		}
	}
	if q := b.QuietHours; q != nil {
		if q.Enabled != nil {
			p.QuietEnabled = *q.Enabled
		}
		for _, f := range []struct {
			in  *string
			out *int
		}{{q.Start, &p.QuietStart}, {q.End, &p.QuietEnd}} {
			if f.in == nil {
				continue
			}
			m, ok := ParseClock(*f.in)
			if !ok {
				return "invalid_quiet_hours", MsgQuiet
			}
			*f.out = m
		}
		if p.QuietStart == p.QuietEnd {
			return "invalid_quiet_hours", MsgQuiet
		}
	}
	if b.DailyCap != nil {
		if *b.DailyCap < 1 || *b.DailyCap > MaxDailyCap {
			return "invalid_daily_cap", MsgCap
		}
		p.DailyCap = *b.DailyCap
	}
	return "", httpx.Msg{}
}

func putPrefs(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var body prefsPatch
	if err := httpx.Decode(r, &body, 4<<10); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	ctx := r.Context()
	var p Prefs
	var bad string
	var badMsg httpx.Msg
	err := db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
		var err error
		if p, err = LoadPrefs(ctx, tx, u.ID); err != nil {
			return err
		}
		if bad, badMsg = body.apply(&p); bad != "" {
			return nil
		}
		return SavePrefs(ctx, tx, u.ID, p)
	})
	if err != nil {
		fail(w, r, "put prefs", err)
		return
	}
	if bad != "" {
		httpx.Error(w, r, http.StatusBadRequest, bad, badMsg)
		return
	}
	// Held-back messages are re-checked on the next hourly run with the new settings
	// (quiet hours shortened or switched off -> they may go out now).
	if pool, err := db.Pool(ctx); err == nil {
		if err := Reschedule(ctx, pool, u.ID, Now()); err != nil {
			log.Printf("notify: reschedule %d: %v", u.ID, err)
		}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"prefs": p.JSON(u.ID)})
}

// Reschedule makes the student's held-back messages due at now, so the next outbox run
// re-checks them against changed settings. Runs as the connection owner. now is the app clock
// (Now() / the bot's clock), not the database's: a Flush run with that same clock must see them due.
func Reschedule(ctx context.Context, q Querier, userID int64, now time.Time) error {
	_, err := q.Exec(ctx, `update notify_outbox set not_before = $2 where user_id = $1 and state = 'pending' and not_before > $2`, userID, now)
	return err
}

func cronAuthorized(r *http.Request) bool {
	want := config.Str("CRON_SECRET", "")
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || want == "" {
		return false
	}
	a, b := sha256.Sum256([]byte(token)), sha256.Sum256([]byte(want))
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1
}

// cron is GET /api/cron/notify (hourly, Authorization: Bearer CRON_SECRET).
func cron(w http.ResponseWriter, r *http.Request) {
	if !cronAuthorized(r) {
		httpx.JSON(w, http.StatusUnauthorized, map[string]bool{"ok": false})
		return
	}
	ctx := context.WithoutCancel(r.Context())
	res, err := Flush(ctx, Now())
	if err != nil {
		log.Printf("notify cron failed: %v", err)
		httpx.JSON(w, http.StatusInternalServerError, map[string]bool{"ok": false})
		return
	}
	line, _ := json.Marshal(res)
	log.Printf("notify cron %s", line)
	// hourly housekeeping: expired rate_limits windows (best effort, never fails the run)
	if n, err := ratelimit.Prune(ctx, 48*time.Hour); err != nil {
		log.Printf("notify cron: rate_limits prune: %v", err)
	} else if n > 0 {
		log.Printf("notify cron: pruned %d rate_limits rows", n)
	}
	if res.Failed == 0 && res.Uncertain == 0 {
		recordCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		if !cronrun.Record(recordCtx, w, r, "/api/cron/notify") {
			return
		}
	}
	httpx.JSON(w, http.StatusOK, struct {
		OK bool `json:"ok"`
		*FlushResult
	}{true, res})
}
