// Package doccheck keeps the server copy of a signed-in student's «Құжаттарды дайындау» checklists.
//
// The device holds the working copy (frontend AppState.docChecks, features/doccheck); the server copy only lets the
// lists follow the account to another device. A row is the student's own ticks of one list: the list key
// ('prog-<programme>' for a vetted programme, 'opp-<opportunity id>' for a feed opportunity), a title copy, the ticked
// item keys, the item count, an optional own target date and the device's time of the last change, which the device
// uses to merge (the later change wins). Nothing here sends a reminder or a notification.
//
//	GET    /api/me/doc-checklists         → {items: [{key, title: {kk, ru}, done, total, deadline, at}]}
//	PUT    /api/me/doc-checklists/{key}   {title: {kk, ru}, done: [..], total, deadline: "YYYY-MM-DD" | "", at: ms} → upsert
//	DELETE /api/me/doc-checklists/{key}   → removed (idempotent)
package doccheck

import (
	"context"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
)

// MaxLists caps the lists of one student; MaxItems the ticks of one list.
const (
	MaxLists = 100
	MaxItems = 60
)

// Now is the clock (tests move it).
var Now = time.Now

var (
	reKey  = regexp.MustCompile(`^(prog|opp)-[A-Za-z0-9_.-]{1,80}$`)
	reItem = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,40}$`)
	reDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

var (
	msgInvalid = httpx.Msg{KK: "Тізім дұрыс емес.", RU: "Неверный список."}
	msgTooMany = httpx.Msg{KK: "Тізімдер тым көп. Керек емесін өшіріңіз.", RU: "Слишком много списков. Удалите ненужные."}
)

// Routes wires the endpoints; the student must be signed in.
func Routes(mux httpx.Router) {
	mux.Handle("GET /api/me/doc-checklists", auth.Need(list))
	mux.Handle("PUT /api/me/doc-checklists/{key}", auth.Write(auth.Need(put)))
	mux.Handle("DELETE /api/me/doc-checklists/{key}", auth.Write(auth.Need(del)))
}

func init() {
	me.RegisterExport("docChecklists", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, `select list_key, title, title_ru, done, total, deadline, changed_at, updated_at
			from doc_checklists where user_id = app_user_id() order by list_key`)
	})
}

func fail(w http.ResponseWriter, r *http.Request, what string, err error) {
	log.Printf("doccheck: %s: %v", what, err)
	httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
}

func clean(s string) string {
	s = strings.Map(func(c rune) rune {
		if unicode.IsControl(c) {
			return ' '
		}
		return c
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

type putBody struct {
	Title    *struct{ KK, RU string } `json:"title"`
	Done     []string                 `json:"done"`
	Total    int                      `json:"total"`
	Deadline string                   `json:"deadline"`
	At       int64                    `json:"at"`
}

func put(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	key := r.PathValue("key")
	var b putBody
	if !reKey.MatchString(key) || httpx.Decode(r, &b, 8<<10) != nil || b.Title == nil {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	kk, ru := clean(b.Title.KK), clean(b.Title.RU)
	if kk == "" {
		kk = ru
	}
	if ru == "" {
		ru = kk
	}
	done := make([]string, 0, len(b.Done))
	seen := map[string]bool{}
	bad := len(b.Done) > MaxItems
	for _, d := range b.Done {
		if !reItem.MatchString(d) {
			bad = true
			break
		}
		if !seen[d] {
			seen[d] = true
			done = append(done, d)
		}
	}
	var deadline *string
	if b.Deadline != "" {
		if _, err := time.Parse("2006-01-02", b.Deadline); err != nil || !reDate.MatchString(b.Deadline) {
			bad = true
		}
		deadline = &b.Deadline
	}
	// the device's clock: refuse nonsense (before 2026, or more than a day ahead of the server)
	at := time.UnixMilli(b.At)
	if bad || kk == "" || utf8.RuneCountInString(kk) > 200 || utf8.RuneCountInString(ru) > 200 || b.Total < 0 || b.Total > MaxItems ||
		b.At <= 0 || at.Year() < 2026 || at.After(Now().Add(24*time.Hour)) {
		httpx.Error(w, r, http.StatusBadRequest, "invalid", msgInvalid)
		return
	}
	var full bool
	err := db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended('doc_checklists:' || app_user_id()::text, 0))`); err != nil {
			return err
		}
		var n int
		var exists bool
		if err := tx.QueryRow(ctx, `select count(*), coalesce(bool_or(list_key = $1), false) from doc_checklists
			where user_id = app_user_id()`, key).Scan(&n, &exists); err != nil {
			return err
		}
		if !exists && n >= MaxLists {
			full = true
			return nil
		}
		// an older change than the stored one is ignored: the later change wins on every device
		_, err := tx.Exec(ctx, `insert into doc_checklists (user_id, list_key, title, title_ru, done, total, deadline, changed_at)
			values (app_user_id(), $1, $2, $3, $4, $5, $6::date, $7)
			on conflict (user_id, list_key) do update set title = excluded.title, title_ru = excluded.title_ru, done = excluded.done,
				total = excluded.total, deadline = excluded.deadline, changed_at = excluded.changed_at, updated_at = now()
			where doc_checklists.changed_at <= excluded.changed_at`, key, kk, ru, done, b.Total, deadline, at)
		return err
	})
	if err != nil {
		fail(w, r, "put", err)
		return
	}
	if full {
		httpx.Error(w, r, http.StatusBadRequest, "too_many", msgTooMany)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"key": key})
}

func del(w http.ResponseWriter, r *http.Request, u *auth.User) {
	key := r.PathValue("key")
	if !reKey.MatchString(key) {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	err := db.WithUser(r.Context(), u.ID, func(tx pgx.Tx) error {
		_, err := tx.Exec(r.Context(), `delete from doc_checklists where user_id = app_user_id() and list_key = $1`, key)
		return err
	})
	if err != nil {
		fail(w, r, "delete", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"deleted": true})
}

type item struct {
	Key      string            `json:"key"`
	Title    map[string]string `json:"title"`
	Done     []string          `json:"done"`
	Total    int               `json:"total"`
	Deadline string            `json:"deadline"`
	At       int64             `json:"at"`
}

func list(w http.ResponseWriter, r *http.Request, u *auth.User) {
	items := []item{}
	err := db.WithUser(r.Context(), u.ID, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `select list_key, title, title_ru, done, total, coalesce(to_char(deadline, 'YYYY-MM-DD'), ''), changed_at
			from doc_checklists where user_id = app_user_id() order by list_key`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var it item
			var kk, ru string
			var at time.Time
			if err := rows.Scan(&it.Key, &kk, &ru, &it.Done, &it.Total, &it.Deadline, &at); err != nil {
				return err
			}
			it.Title = map[string]string{"kk": kk, "ru": ru}
			it.At = at.UnixMilli()
			if it.Done == nil {
				it.Done = []string{}
			}
			items = append(items, it)
		}
		return rows.Err()
	})
	if err != nil {
		fail(w, r, "list", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}
