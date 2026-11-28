// Package lessonremind sends «Сабаққа 15 минут қалды: Математика, 1-305» as a browser push before each class of
// the student's timetable (docs/PUSH.md → «Сабақ пен баға»):
//
//	GET  /api/me/lesson-reminders   {enabled, minutes, choices, ownCount, ownSyncedAt}
//	PUT  /api/me/lesson-reminders   {enabled?, minutes?, own?: [{wd, t, end, name, room}]}
//	GET  /api/cron/lessons          every minute (studenthub-lessons.timer), Authorization: Bearer CRON_SECRET
//
// The timetable is what the student sees: the followed official KATU group and their study groups
// (groups.LoadMine: the official period, a starosta's class wins, week parity, one-day changes and cancellations)
// plus the device timetable, which the browser copies here (own) because it otherwise lives only on the device.
// Not on Kazakhstan's fixed public days off nor inside a «Каникулы» period of the student's Platonus academic
// calendar. Each class is reminded at most once (lesson_remind_sends: student, date, start).
//
// Only Web Push (the channel the student turned on in this browser): no Telegram, no inbox row, outside the shared
// daily budget and quiet hours — the student chose the minutes before their own classes, and a reminder held
// until 08:00 for an 08:00 class would be useless. On (15 minutes) by default, but nothing is sent before the
// student allowed notifications in a browser (a push subscription). Off (404) while Web Push is off.
package lessonremind

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/groups"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/webpush"
)

var (
	// Now is the clock (tests move it).
	Now = time.Now
	// Sender is the Web Push sender; nil = push is off (tests replace it).
	Sender = webpush.Default
	// MaxPerRun bounds the students one run looks at (a run takes well under a minute far above it).
	MaxPerRun = 5000
	// KeepSends is how long the «already reminded» log is kept.
	KeepSends = 14 * 24 * time.Hour
)

func init() {
	me.RegisterExport("lessonReminders", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, `select enabled, minutes, own_entries, own_synced_at, updated_at from lesson_remind_prefs where user_id = app_user_id()`)
	})
}

var (
	msgBad = httpx.Msg{KK: "Баптау дұрыс емес: 10, 15 не 30 минут; кестеде күн, уақыт (ҚҚ:ММ) және пән керек.", RU: "Неверная настройка: 10, 15 или 30 минут; в расписании нужны день, время (ЧЧ:ММ) и предмет."}
)

// Routes wires the settings and the cron; 404 (like an unknown route) while Web Push is off.
func Routes(mux httpx.Router) {
	mux.Handle("GET /api/me/lesson-reminders", require(auth.Need(get)))
	mux.Handle("PUT /api/me/lesson-reminders", require(auth.Write(auth.Need(put))))
	mux.Handle("GET /api/cron/lessons", require(cron))
}

func require(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if Sender() == nil {
			httpx.Error(w, r, http.StatusNotFound, "not_found", httpx.MsgNotFound)
			return
		}
		h(w, r)
	})
}

func fail(w http.ResponseWriter, r *http.Request, what string, err error) {
	log.Printf("lessonremind: %s: %v", what, err)
	httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
}

// Prefs is a student's setting (defaults without a row).
type Prefs struct {
	Enabled  bool       `json:"enabled"`
	Minutes  int        `json:"minutes"`
	Own      []OwnEntry `json:"-"`
	OwnAt    *time.Time `json:"-"`
	Choices  []int      `json:"choices"`
	OwnCount int        `json:"ownCount"`
	// OwnSyncedAt: when the device timetable was last copied here (null: never)
	OwnSyncedAt *string `json:"ownSyncedAt"`
}

func defaults() Prefs { return Prefs{Enabled: true, Minutes: DefaultMinutes, Own: []OwnEntry{}} }

func (p Prefs) out() Prefs {
	p.Choices = Choices
	p.OwnCount = len(p.Own)
	if p.OwnAt != nil {
		s := p.OwnAt.UTC().Format(time.RFC3339)
		p.OwnSyncedAt = &s
	}
	return p
}

type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Load reads the student's setting (RLS: own row under WithUser; the owner reads any).
func Load(ctx context.Context, q querier, userID int64) (Prefs, error) {
	p := defaults()
	var own []byte
	err := q.QueryRow(ctx, `select enabled, minutes, own_entries, own_synced_at from lesson_remind_prefs where user_id = $1`, userID).
		Scan(&p.Enabled, &p.Minutes, &own, &p.OwnAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return defaults(), nil
	}
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(own, &p.Own); err != nil || p.Own == nil {
		p.Own = []OwnEntry{}
	}
	return p, nil
}

func get(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var p Prefs
	err := db.WithUser(r.Context(), u.ID, func(tx pgx.Tx) error { var e error; p, e = Load(r.Context(), tx, u.ID); return e })
	if err != nil {
		fail(w, r, "get", err)
		return
	}
	httpx.JSON(w, http.StatusOK, p.out())
}

type patch struct {
	Enabled *bool       `json:"enabled"`
	Minutes *int        `json:"minutes"`
	Own     *[]OwnEntry `json:"own"`
}

func put(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var b patch
	if err := httpx.Decode(r, &b, 64<<10); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	if b.Minutes != nil && !ValidMinutes(*b.Minutes) {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_lesson_reminder", msgBad)
		return
	}
	var own []OwnEntry
	if b.Own != nil {
		var ok bool
		if own, ok = CleanOwn(*b.Own); !ok {
			httpx.Error(w, r, http.StatusBadRequest, "invalid_lesson_reminder", msgBad)
			return
		}
	}
	ctx := r.Context()
	var p Prefs
	err := db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
		var err error
		if p, err = Load(ctx, tx, u.ID); err != nil {
			return err
		}
		if b.Enabled != nil {
			p.Enabled = *b.Enabled
		}
		if b.Minutes != nil {
			p.Minutes = *b.Minutes
		}
		if b.Own != nil {
			now := Now()
			p.Own, p.OwnAt = own, &now
		}
		raw, err := json.Marshal(p.Own)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `insert into lesson_remind_prefs (user_id, enabled, minutes, own_entries, own_synced_at, updated_at)
			values (app_user_id(), $1, $2, $3::jsonb, $4, now())
			on conflict (user_id) do update set enabled = excluded.enabled, minutes = excluded.minutes,
				own_entries = excluded.own_entries, own_synced_at = excluded.own_synced_at, updated_at = now()`,
			p.Enabled, p.Minutes, string(raw), p.OwnAt)
		return err
	})
	if err != nil {
		fail(w, r, "put", err)
		return
	}
	httpx.JSON(w, http.StatusOK, p.out())
}

// Stats is the cron's answer.
type Stats struct {
	Students int `json:"students"` // with a browser subscription and reminders on
	Due      int `json:"due"`
	Sent     int `json:"sent"`
	Failed   int `json:"failed"`
	Holiday  int `json:"holiday"`
	Pruned   int `json:"pruned"`
}

type student struct {
	id      int64
	lang    string
	minutes int
	own     []byte
}

// Run sends every reminder due at now. A class is claimed (lesson_remind_sends) before its push, so two runs at
// once never send it twice; when no browser took it and one may later (5xx, network), the claim is released and the
// next run tries again while the class has not started.
func Run(ctx context.Context, now time.Time) (Stats, error) {
	var st Stats
	sender := Sender()
	if sender == nil {
		return st, nil
	}
	pool, err := db.Pool(ctx)
	if err != nil {
		return st, err
	}
	tag, err := pool.Exec(ctx, `delete from lesson_remind_sends where sent_at < $1`, now.Add(-KeepSends))
	if err != nil {
		return st, err
	}
	st.Pruned = int(tag.RowsAffected())
	rows, err := pool.Query(ctx, `select u.id, coalesce(u.lang, 'kk'), coalesce(p.minutes, $1), coalesce(p.own_entries, '[]'::jsonb)
		from users u left join lesson_remind_prefs p on p.user_id = u.id
		where u.deleted_at is null and coalesce(p.enabled, true)
			and exists (select 1 from push_subscriptions s where s.user_id = u.id)
		order by u.id limit $2`, DefaultMinutes, MaxPerRun)
	if err != nil {
		return st, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (student, error) {
		var s student
		return s, r.Scan(&s.id, &s.lang, &s.minutes, &s.own)
	})
	if err != nil {
		return st, err
	}
	l := now.In(groups.Almaty)
	day := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.UTC)
	for _, s := range list {
		if ctx.Err() != nil {
			return st, ctx.Err()
		}
		st.Students++
		due, holiday, err := dueFor(ctx, s, day, now)
		if err != nil {
			log.Printf("lessonremind: user %d: %v", s.id, err)
			continue
		}
		if holiday {
			st.Holiday++
			continue
		}
		for _, r := range due {
			st.Due++
			sent, err := send(ctx, sender, s, r, now)
			if err != nil {
				log.Printf("lessonremind: user %d %s %s: %v", s.id, r.Date, r.Starts, err)
			}
			if sent {
				st.Sent++
			} else if err != nil {
				st.Failed++
			}
		}
	}
	return st, nil
}

// dueFor is the student's classes of day whose reminder is due at now.
func dueFor(ctx context.Context, s student, day, now time.Time) ([]Reminder, bool, error) {
	var own []OwnEntry
	if err := json.Unmarshal(s.own, &own); err != nil {
		own = nil
	}
	var periods []Period
	if err := db.Tx(ctx, func(tx pgx.Tx) error { var e error; periods, e = holidayPeriods(ctx, tx, s.id); return e }); err != nil {
		return nil, false, err
	}
	if Holiday(day, periods) {
		return nil, true, nil
	}
	var entries []groups.Entry
	var overrides []groups.Override
	starts := map[int64]*time.Time{}
	var official int64
	if features.Enabled("groups") {
		var m *groups.Mine
		if err := db.WithUser(ctx, s.id, func(tx pgx.Tx) error { var e error; m, e = groups.LoadMine(ctx, tx); return e }); err != nil {
			return nil, false, err
		}
		entries, overrides = m.Entries, m.Overrides
		if m.Official != nil {
			official = m.Official.GroupID
		}
		for _, g := range m.Groups {
			if g.SemesterStart != nil {
				if t, ok := groups.ParseDate(*g.SemesterStart); ok {
					starts[g.ID] = &t
				}
			}
		}
	}
	all := Merge(entries, official, own)
	if len(all) == 0 {
		return nil, false, nil
	}
	return Due(groups.Day(all, overrides, day, starts), now, s.minutes), false, nil
}

// holidayPeriods: the «Каникулы» / «Праздники» entries of the student's Platonus academic calendar (if synced).
func holidayPeriods(ctx context.Context, tx pgx.Tx, userID int64) ([]Period, error) {
	var raw []byte
	err := tx.QueryRow(ctx, `select data from platonus_snapshots where user_id = $1 and kind = 'calendar'`, userID).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var cal struct {
		Events []struct {
			Kind, Start, End string
		} `json:"events"`
	}
	if json.Unmarshal(raw, &cal) != nil {
		return nil, nil
	}
	var out []Period
	for _, e := range cal.Events {
		if e.Kind != "holiday" {
			continue
		}
		from, ok1 := groups.ParseDate(e.Start)
		to, ok2 := groups.ParseDate(e.End)
		if !ok1 {
			continue
		}
		if !ok2 || to.Before(from) {
			to = from
		}
		out = append(out, Period{From: from, To: to})
	}
	return out, nil
}

// send claims the class and pushes it to every browser of the student.
func send(ctx context.Context, sender *webpush.Sender, s student, r Reminder, now time.Time) (bool, error) {
	pool, err := db.Pool(ctx)
	if err != nil {
		return false, err
	}
	subj := r.Subject
	if len([]rune(subj)) > 200 {
		subj = string([]rune(subj)[:200])
	}
	tag, err := pool.Exec(ctx, `insert into lesson_remind_sends (user_id, on_date, starts, subject, sent_at) values ($1, $2::date, $3::time, $4, $5)
		on conflict do nothing`, s.id, r.Date, r.Starts, subj, now)
	if err != nil || tag.RowsAffected() == 0 {
		return false, err // already reminded
	}
	release := func() {
		if _, err := pool.Exec(ctx, `delete from lesson_remind_sends where user_id = $1 and on_date = $2::date and starts = $3::time`, s.id, r.Date, r.Starts); err != nil {
			log.Printf("lessonremind: release %d: %v", s.id, err)
		}
	}
	subs, err := webpush.List(ctx, pool, s.id)
	if err != nil || len(subs) == 0 {
		release()
		return false, err
	}
	title, body := Text(s.lang, r)
	payload, err := webpush.Message{Title: title, Body: body, URL: "/timetable", Tag: "lesson-" + r.Date + "-" + strings.ReplaceAll(r.Starts, ":", "")}.Payload()
	if err != nil {
		release()
		return false, err
	}
	// an undelivered reminder is useless once the class began: the push service drops it then
	sd := *sender
	sd.TTL = max(time.Minute, r.At.Sub(now))
	res := sd.SendAll(ctx, pool, subs, payload, "high")
	if res.Delivered > 0 {
		return true, nil
	}
	if res.Retryable {
		release()
	}
	return false, fmt.Errorf("push: %d gone, %d failed", res.Gone, res.Failed)
}

func cron(w http.ResponseWriter, r *http.Request) {
	secret := config.Str("CRON_SECRET", "")
	tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if secret == "" || !ok || subtle.ConstantTimeCompare([]byte(tok), []byte(secret)) != 1 {
		httpx.Error(w, r, http.StatusUnauthorized, "unauthorized", httpx.MsgAuth)
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 50*time.Second)
	defer cancel()
	st, err := Run(ctx, Now())
	if err != nil && !errors.Is(err, context.DeadlineExceeded) {
		fail(w, r, "cron", err)
		return
	}
	httpx.JSON(w, http.StatusOK, st)
}
