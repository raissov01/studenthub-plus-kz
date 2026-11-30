// Package tasks is the server side of spec 02 «Тапсырмалар» (FEATURE_ASSIGNMENTS, on by default).
// Assignments themselves stay on the student's device; to be reminded about one, the device keeps a
// copy of its title and due moment here (task_reminders), keyed by the device's own id:
//
//	PUT    /api/me/task-reminders/{key}  {title, dueAt, allDay}  → upsert (a retry is harmless)
//	DELETE /api/me/task-reminders/{key}                          → done, deleted, reminder turned off
//	GET    /api/cron/tasks (every 10 minutes, Authorization: Bearer CRON_SECRET)
//
// The cron sends two reminders through notify (category «deadlines», so the student's switch, quiet
// hours, daily budget and idempotency all apply): at 19:00 Almaty the evening before the due day and
// 2 hours before the due moment. A reminder whose moment falls into quiet hours waits for them to end
// while it still makes sense (the evening one until the 2-hour one is due, that one until the due
// moment); a reminder that is already late when the task is saved is never sent.
package tasks

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/cronrun"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/notify"
)

// Feature is the switch name (FEATURE_ASSIGNMENTS).
const Feature = "assignments"

// MaxPerUser caps the stored reminders of one student (past ones are pruned by the cron).
const MaxPerUser = 200

// Category is the notify category of task reminders: the student's «Дедлайндар» switch.
var Category = notify.CatDeadlines

// Now is the clock (tests move it).
var Now = time.Now

// Almaty is UTC+5 all year since 2024-03-01.
var almaty = time.FixedZone("Asia/Almaty", 5*3600)

var reKey = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

var (
	msgInvalid = httpx.Msg{KK: "Тапсырманың атауы не мерзімі дұрыс емес.", RU: "Неверное название или срок задания."}
	msgPast    = httpx.Msg{KK: "Мерзімі өтіп кеткен тапсырмаға еске салу қойылмайды.", RU: "Для просроченного задания напоминание не ставится."}
	msgTooMany = httpx.Msg{KK: "Еске салулар тым көп. Орындалған тапсырмаларды белгілеңіз.", RU: "Слишком много напоминаний. Отметьте выполненные задания."}
	msgMissing = httpx.Msg{KK: "Бұл тапсырмаға еске салу жоқ.", RU: "Для этого задания нет напоминания."}
)

// Times returns when the two reminders of a due moment fire: eve = 19:00 Almaty on the day before the
// due day (nil when that is not before the 2-hour one), h2 = 2 hours before the due moment.
func Times(due time.Time) (eve *time.Time, h2 time.Time) {
	h2 = due.Add(-2 * time.Hour)
	l := due.In(almaty)
	e := time.Date(l.Year(), l.Month(), l.Day()-1, 19, 0, 0, 0, almaty)
	if e.Before(h2) {
		eve = &e
	}
	return eve, h2
}

func init() {
	me.RegisterExport("taskReminders", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, `select task_key, title, due_at, all_day, sent_eve_at, sent_h2_at, created_at, updated_at
			from task_reminders where user_id = app_user_id() order by due_at`)
	})
}

// Routes wires the endpoints; all of them need FEATURE_ASSIGNMENTS.
func Routes(mux httpx.Router) {
	h := func(pattern string, fn http.HandlerFunc) { mux.Handle(pattern, features.Require(Feature, fn)) }
	h("PUT /api/me/task-reminders/{key}", auth.Write(auth.Need(put)))
	h("DELETE /api/me/task-reminders/{key}", auth.Write(auth.Need(del)))
	h("GET /api/cron/tasks", cron)
}

func fail(w http.ResponseWriter, r *http.Request, what string, err error) {
	log.Printf("tasks: %s: %v", what, err)
	httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
}

// cleanTitle trims, folds whitespace and drops control characters; "" when nothing is left.
func cleanTitle(s string) string {
	s = strings.Map(func(c rune) rune {
		if unicode.IsControl(c) {
			return ' '
		}
		return c
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

type putBody struct {
	Title  *string `json:"title"`
	DueAt  *string `json:"dueAt"`
	AllDay *bool   `json:"allDay"`
}

// put: PUT /api/me/task-reminders/{key} {title, dueAt (RFC 3339), allDay?} → {key, dueAt, eveAt, h2At}.
func put(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	key := r.PathValue("key")
	var b putBody
	if !reKey.MatchString(key) || httpx.Decode(r, &b, 4<<10) != nil || b.Title == nil || b.DueAt == nil {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	title := cleanTitle(*b.Title)
	due, err := time.Parse(time.RFC3339, *b.DueAt)
	if title == "" || utf8.RuneCountInString(title) > 200 || err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "invalid", msgInvalid)
		return
	}
	now := Now()
	if !due.After(now) {
		httpx.Error(w, r, http.StatusBadRequest, "due_past", msgPast)
		return
	}
	if due.After(now.AddDate(2, 0, 0)) {
		httpx.Error(w, r, http.StatusBadRequest, "invalid", msgInvalid)
		return
	}
	allDay := b.AllDay != nil && *b.AllDay
	eve, h2 := Times(due)
	// a reminder that is already late when the task is saved is marked handled, never sent
	var sentEve, sentH2 *time.Time
	if eve == nil || !now.Before(h2) {
		sentEve = &now
	}
	if !now.Before(h2) {
		sentH2 = &now
	}
	var full bool
	err = db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
		// the per-user cap, checked under a per-user lock so parallel PUTs cannot pass it together
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended('task_reminders:' || app_user_id()::text, 0))`); err != nil {
			return err
		}
		var n int
		var exists bool
		if err := tx.QueryRow(ctx, `select count(*), coalesce(bool_or(task_key = $1), false) from task_reminders where user_id = app_user_id()`, key).Scan(&n, &exists); err != nil {
			return err
		}
		if !exists && n >= MaxPerUser {
			full = true
			return nil
		}
		// same due moment: keep what was already sent; a new one starts over
		_, err := tx.Exec(ctx, `insert into task_reminders (user_id, task_key, title, due_at, all_day, eve_at, h2_at, sent_eve_at, sent_h2_at)
			values (app_user_id(), $1, $2, $3, $4, $5, $6, $7, $8)
			on conflict (user_id, task_key) do update set title = excluded.title, all_day = excluded.all_day, updated_at = now(),
				sent_eve_at = case when task_reminders.due_at = excluded.due_at then task_reminders.sent_eve_at else excluded.sent_eve_at end,
				sent_h2_at = case when task_reminders.due_at = excluded.due_at then task_reminders.sent_h2_at else excluded.sent_h2_at end,
				due_at = excluded.due_at, eve_at = excluded.eve_at, h2_at = excluded.h2_at`,
			key, title, due, allDay, eve, h2, sentEve, sentH2)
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
	httpx.JSON(w, http.StatusOK, map[string]any{"key": key, "dueAt": due.UTC(), "eveAt": eve, "h2At": h2.UTC(),
		"eveSent": sentEve != nil, "h2Sent": sentH2 != nil})
}

// del: DELETE /api/me/task-reminders/{key}. Someone else's key, or one never saved, is 404 (RLS hides it).
func del(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	key := r.PathValue("key")
	if !reKey.MatchString(key) {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	var n int64
	err := db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `delete from task_reminders where user_id = app_user_id() and task_key = $1`, key)
		n = tag.RowsAffected()
		return err
	})
	if err != nil {
		fail(w, r, "delete", err)
		return
	}
	if n == 0 {
		httpx.Error(w, r, http.StatusNotFound, "not_found", msgMissing)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"deleted": true})
}

// Stats is the cron's answer.
type Stats struct {
	Candidates int `json:"candidates"`
	Sent       int `json:"sent"`
	Quiet      int `json:"quiet"`
	Off        int `json:"off"`
	Pruned     int `json:"pruned"`
	Failed     int `json:"failed,omitempty"`
}

type due struct {
	id, user int64
	lang     string
	title    string
	at       time.Time
	allDay   bool
	eve, h2  bool
}

// RunReminders sends what is due at now. Each reminder goes once: the notify key is the row id, the
// due moment and the kind, and the row is marked right after the send.
func RunReminders(ctx context.Context, now time.Time) (Stats, error) {
	var st Stats
	pool, err := db.Pool(ctx)
	if err != nil {
		return st, err
	}
	tag, err := pool.Exec(ctx, `delete from task_reminders where due_at < $1`, now.Add(-24*time.Hour))
	if err != nil {
		return st, err
	}
	st.Pruned = int(tag.RowsAffected())
	rows, err := pool.Query(ctx, `select t.id, t.user_id, coalesce(u.lang, 'kk'), t.title, t.due_at, t.all_day,
			(t.sent_eve_at is null and t.eve_at <= $1 and t.h2_at > $1),
			(t.sent_h2_at is null and t.h2_at <= $1 and t.due_at > $1)
		from task_reminders t join users u on u.id = t.user_id and u.deleted_at is null
		where (t.sent_eve_at is null and t.eve_at <= $1 and t.h2_at > $1) or (t.sent_h2_at is null and t.h2_at <= $1 and t.due_at > $1)
		order by t.h2_at, t.id limit 2000`, now)
	if err != nil {
		return st, err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (due, error) {
		var d due
		return d, row.Scan(&d.id, &d.user, &d.lang, &d.title, &d.at, &d.allDay, &d.eve, &d.h2)
	})
	if err != nil {
		return st, err
	}
	for _, d := range list {
		st.Candidates++
		prefs, err := notify.LoadPrefs(ctx, pool, d.user)
		if err != nil {
			return st, err
		}
		if !prefs.Allows(Category) {
			st.Off++
			continue // the student may switch reminders back on while the window is open
		}
		if prefs.Quiet(now) {
			st.Quiet++
			continue // a later run sends it once the quiet hours end, if it is still in time
		}
		kind := "eve"
		if d.h2 {
			kind = "h2" // the 2-hour one replaces a late evening one
		}
		text := Text(d.lang, d.title, d.at, d.allDay, now)
		if _, err := notify.Send(ctx, d.user, Category, text, notify.Opts{Now: now, Link: "/calendar",
			Key: fmt.Sprintf("task:%d:%d:%s", d.id, d.at.Unix(), kind)}); err != nil {
			st.Failed++
			log.Printf("tasks: reminder %d: %v", d.id, err)
			continue
		}
		q := `update task_reminders set sent_eve_at = coalesce(sent_eve_at, $2) where id = $1`
		if kind == "h2" {
			q = `update task_reminders set sent_eve_at = coalesce(sent_eve_at, $2), sent_h2_at = $2 where id = $1`
		}
		if _, err := pool.Exec(ctx, q, d.id, now); err != nil {
			return st, err
		}
		st.Sent++
	}
	return st, nil
}

// Text is the reminder: the task's title and when it is due, relative to now («бүгін 18:00», «ертең»).
func Text(lang, title string, at time.Time, allDay bool, now time.Time) string {
	l, n := at.In(almaty), now.In(almaty)
	day := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, almaty)
	today := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, almaty)
	days := int(day.Sub(today).Hours()+0.5) / 24
	ru := lang == "ru"
	var when string
	switch {
	case days <= 0 && ru:
		when = "сегодня"
	case days <= 0:
		when = "бүгін"
	case days == 1 && ru:
		when = "завтра"
	case days == 1:
		when = "ертең"
	default:
		when = l.Format("02.01")
	}
	if !allDay {
		when += " " + l.Format("15:04")
	}
	if ru {
		return fmt.Sprintf("Напоминание: «%s» — срок %s.", title, when)
	}
	return fmt.Sprintf("Еске салу: «%s» — мерзімі %s.", title, when)
}

func cron(w http.ResponseWriter, r *http.Request) {
	secret := config.Str("CRON_SECRET", "")
	tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if secret == "" || !ok || subtle.ConstantTimeCompare([]byte(tok), []byte(secret)) != 1 {
		httpx.Error(w, r, http.StatusUnauthorized, "unauthorized", httpx.MsgAuth)
		return
	}
	st, err := RunReminders(r.Context(), Now())
	if err != nil && !errors.Is(err, context.Canceled) {
		fail(w, r, "cron", err)
		return
	}
	if err == nil && r.Context().Err() == nil && st.Failed == 0 && !cronrun.Record(r.Context(), w, r, "/api/cron/tasks") {
		return
	}
	httpx.JSON(w, http.StatusOK, st)
}
