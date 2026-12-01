// Package doccheck keeps the server copy of a signed-in student's «Құжаттарды дайындау» checklists.
//
// The device holds the working copy (frontend AppState.docChecks, features/doccheck); the server copy only lets the
// lists follow the account to another device. A row is the student's own ticks of one list: the list key
// ('prog-<programme>' for a vetted programme, 'opp-<opportunity id>' for a feed opportunity), a title copy, the ticked
// item keys, the item count, an optional own target date and the device's time of the last change, which the device
// uses to merge (the later change wins). Nothing here sends a reminder or a notification.
//
//	GET    /api/me/doc-checklists         → {items: [{key, title: {kk, ru}, done, total, deadline, at}], prunedThrough: ms}
//	PUT    /api/me/doc-checklists/{key}   {title: {kk, ru}, done: [..], total, deadline: "YYYY-MM-DD" | "", at: ms} → {key, applied}
//	DELETE /api/me/doc-checklists/{key}   → cleared (idempotent)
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

// MaxLists caps the active lists of one student; MaxItems the ticks of one list.
const (
	MaxLists      = 100
	MaxItems      = 60
	maxTombstones = 200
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
	msgStale   = httpx.Msg{KK: "Бұл тізімнің өзгерісі ескірген.", RU: "Это изменение списка устарело."}
	msgExists  = httpx.Msg{KK: "Бұл тізім аккаунтта бар.", RU: "Этот список уже есть в аккаунте."}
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

func lockLists(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended('doc_checklists:' || app_user_id()::text, 0))`)
	return err
}

// Retain the newest empty copies so other devices see individual clears. A single cutoff remembers
// the highest pruned version and protects absent keys even after their empty copies are gone.
func pruneTombstones(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `with removed as (
		delete from doc_checklists where user_id = app_user_id() and list_key in (
			select list_key from doc_checklists
			where user_id = app_user_id() and cardinality(done) = 0 and deadline is null
			order by changed_at desc, list_key desc offset $1
		) returning changed_at
	)
	insert into doc_checklist_sync (user_id, pruned_through)
	select app_user_id(), max(changed_at) from removed having count(*) > 0
	on conflict (user_id) do update
	set pruned_through = greatest(doc_checklist_sync.pruned_through, excluded.pruned_through)`, maxTombstones)
	return err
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
	empty := len(done) == 0 && deadline == nil
	createOnly := r.Header.Get("If-None-Match") == "*"
	var full, stale, exists, applied bool
	err := db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
		if err := lockLists(ctx, tx); err != nil {
			return err
		}
		var n int
		var current, prunedThrough *time.Time
		var active bool
		if err := tx.QueryRow(ctx, `
			select count(*) filter (where cardinality(done) > 0 or deadline is not null),
			       max(changed_at) filter (where list_key = $1),
			       coalesce(bool_or(list_key = $1 and (cardinality(done) > 0 or deadline is not null)), false),
			       (select pruned_through from doc_checklist_sync where user_id = app_user_id())
			from doc_checklists where user_id = app_user_id()`, key).Scan(&n, &current, &active, &prunedThrough); err != nil {
			return err
		}
		if createOnly && current != nil {
			exists = true
			return nil
		}
		// The newer change wins. At the same timestamp a clear wins over progress.
		if current != nil && (at.Before(*current) || (at.Equal(*current) && !(empty && active))) {
			return nil
		}
		if current == nil && prunedThrough != nil && !at.After(*prunedThrough) {
			stale = true
			return nil
		}
		if !empty && !active && n >= MaxLists {
			full = true
			return nil
		}
		_, err := tx.Exec(ctx, `insert into doc_checklists (user_id, list_key, title, title_ru, done, total, deadline, changed_at)
			values (app_user_id(), $1, $2, $3, $4, $5, $6::date, $7)
			on conflict (user_id, list_key) do update set title = excluded.title, title_ru = excluded.title_ru, done = excluded.done,
				total = excluded.total, deadline = excluded.deadline, changed_at = excluded.changed_at, updated_at = now()`,
			key, kk, ru, done, b.Total, deadline, at)
		if err != nil {
			return err
		}
		applied = true
		if empty {
			return pruneTombstones(ctx, tx)
		}
		return nil
	})
	if err != nil {
		fail(w, r, "put", err)
		return
	}
	if full {
		httpx.Error(w, r, http.StatusBadRequest, "too_many", msgTooMany)
		return
	}
	if stale {
		httpx.Error(w, r, http.StatusConflict, "stale", msgStale)
		return
	}
	if exists {
		httpx.Error(w, r, http.StatusPreconditionFailed, "already_exists", msgExists)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"key": key, "applied": applied})
}

func del(w http.ResponseWriter, r *http.Request, u *auth.User) {
	key := r.PathValue("key")
	if !reKey.MatchString(key) {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	ctx := r.Context()
	err := db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
		if err := lockLists(ctx, tx); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `update doc_checklists
			set done = '{}', deadline = null, changed_at = greatest(changed_at, $2), updated_at = now()
			where user_id = app_user_id() and list_key = $1 and (cardinality(done) > 0 or deadline is not null)`,
			key, Now().Truncate(time.Millisecond))
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return pruneTombstones(ctx, tx)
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
	var prunedThrough int64
	err := db.WithUser(r.Context(), u.ID, func(tx pgx.Tx) error {
		// Use one statement so items and the cutoff always come from the same committed state.
		rows, err := tx.Query(r.Context(), `select coalesce(c.list_key, ''), coalesce(c.title, ''), coalesce(c.title_ru, ''),
				c.done, coalesce(c.total, 0), coalesce(to_char(c.deadline, 'YYYY-MM-DD'), ''),
				coalesce(c.changed_at, 'epoch'), s.pruned_through
			from (select app_user_id() as user_id) u
			left join doc_checklists c using (user_id)
			left join doc_checklist_sync s using (user_id)
			order by c.list_key`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var it item
			var kk, ru string
			var at time.Time
			var cutoff *time.Time
			if err := rows.Scan(&it.Key, &kk, &ru, &it.Done, &it.Total, &it.Deadline, &at, &cutoff); err != nil {
				return err
			}
			if cutoff != nil {
				prunedThrough = cutoff.UnixMilli()
			}
			if it.Key == "" {
				continue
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
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items, "prunedThrough": prunedThrough})
}
