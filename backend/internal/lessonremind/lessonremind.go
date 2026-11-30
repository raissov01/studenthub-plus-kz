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
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/cronrun"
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
	me.RegisterExport("lessonReminderSends", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, `select on_date, starts, subject, state, attempts, sent_at from lesson_remind_sends where user_id = app_user_id() order by on_date, starts`)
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
		if !p.Enabled {
			// switched off: the device timetable copy is not kept (the browser sends it again when turned on)
			p.Own, p.OwnAt = []OwnEntry{}, nil
			own, b.Own = nil, nil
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
	Students int  `json:"students"` // with a browser subscription, reminders on and some timetable
	Due      int  `json:"due"`
	Sent     int  `json:"sent"`
	Failed   int  `json:"failed"`
	Holiday  int  `json:"holiday"`
	Pruned   int  `json:"pruned"`
	Capped   bool `json:"capped,omitempty"`  // more students than MaxPerRun: the rest waited (logged)
	Stopped  bool `json:"stopped,omitempty"` // the run's deadline came first (logged)
	Left     int  `json:"left,omitempty"`    // students not looked at because of Capped / Stopped
}

// MaxAttempts: a class whose push failed transiently is tried once more by the next run, then given up.
const MaxAttempts = 2

type student struct {
	id      int64
	lang    string
	minutes int
	own     []byte
}

// a student's group timetable and holidays, kept for a few minutes: the cron runs every minute, the timetable changes
// rarely (a starosta's one-day change shows within CacheFor)
type cached struct {
	at        time.Time
	day       string
	entries   []groups.Entry
	overrides []groups.Override
	starts    map[int64]*time.Time
	official  int64
	periods   []Period
}

var (
	// CacheFor is how long a student's timetable is reused between runs.
	CacheFor = 5 * time.Minute
	cacheMu  sync.Mutex
	cache    = map[int64]cached{}
)

// ResetCache forgets every cached timetable (tests).
func ResetCache() { cacheMu.Lock(); cache = map[int64]cached{}; cacheMu.Unlock() }

// Run sends every reminder due at now. A class is claimed (lesson_remind_sends, its primary key) before its push, so
// two runs at once never send it twice; a transient push failure leaves it to the next run once (MaxAttempts) and
// never counts towards the subscription's failures (webpush.SendTimed).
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
	l := now.In(groups.Almaty)
	day := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.UTC)
	tag, err := pool.Exec(ctx, `delete from lesson_remind_sends where on_date < $1::date`, day.Add(-KeepSends).Format("2006-01-02"))
	if err != nil {
		return st, err
	}
	st.Pruned = int(tag.RowsAffected())
	// only students who have a timetable at all: a study group, an official one (picked, or their Platonus group) or
	// classes kept on the device
	rows, err := pool.Query(ctx, `select u.id, coalesce(u.lang, 'kk'), coalesce(p.minutes, $1), coalesce(p.own_entries, '[]'::jsonb)
		from users u left join lesson_remind_prefs p on p.user_id = u.id
		where u.deleted_at is null and coalesce(p.enabled, true)
			and exists (select 1 from push_subscriptions s where s.user_id = u.id)
			and (jsonb_array_length(coalesce(p.own_entries, '[]'::jsonb)) > 0 or u.study_group is not null
				or exists (select 1 from study_group_members m where m.user_id = u.id)
				or exists (select 1 from katu_tt_follow f where f.user_id = u.id and f.group_id is not null and not f.hidden))
		order by u.id limit $2`, DefaultMinutes, MaxPerRun+1)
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
	if len(list) > MaxPerRun {
		list = list[:MaxPerRun]
		st.Capped = true
		log.Printf("lessonremind: more than %d students with reminders: the rest are not looked at (raise MaxPerRun or precompute a daily queue)", MaxPerRun)
	}
	for i, s := range list {
		if ctx.Err() != nil {
			st.Stopped, st.Left = true, len(list)-i
			log.Printf("lessonremind: the run's deadline came with %d students left (precompute a daily queue)", st.Left)
			return st, nil
		}
		st.Students++
		due, holiday, err := dueFor(ctx, s, day, now)
		if err != nil {
			st.Failed++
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
				st.Failed++
				log.Printf("lessonremind: user %d %s %s: %v", s.id, r.Date, r.Starts, err)
			}
			if sent {
				st.Sent++
			}
		}
	}
	return st, nil
}

// load is the student's group timetable and holidays for day (cached for CacheFor).
func load(ctx context.Context, uid int64, day, now time.Time) (cached, error) {
	key := day.Format("2006-01-02")
	cacheMu.Lock()
	c, ok := cache[uid]
	cacheMu.Unlock()
	if ok && c.day == key && now.Sub(c.at) < CacheFor && !now.Before(c.at) {
		return c, nil
	}
	c = cached{at: now, day: key, starts: map[int64]*time.Time{}}
	if err := db.Tx(ctx, func(tx pgx.Tx) error { var e error; c.periods, e = holidayPeriods(ctx, tx, uid); return e }); err != nil {
		return c, err
	}
	if features.Enabled("groups") {
		var m *groups.Mine
		if err := db.WithUser(ctx, uid, func(tx pgx.Tx) error { var e error; m, e = groups.LoadMine(ctx, tx); return e }); err != nil {
			return c, err
		}
		c.entries, c.overrides = m.Entries, m.Overrides
		if m.Official != nil {
			c.official = m.Official.GroupID
		}
		for _, g := range m.Groups {
			if g.SemesterStart != nil {
				if t, ok := groups.ParseDate(*g.SemesterStart); ok {
					c.starts[g.ID] = &t
				}
			}
		}
	}
	cacheMu.Lock()
	if len(cache) > 4*MaxPerRun {
		cache = map[int64]cached{}
	}
	cache[uid] = c
	cacheMu.Unlock()
	return c, nil
}

// dueFor is the student's classes of day whose reminder is due at now.
func dueFor(ctx context.Context, s student, day, now time.Time) ([]Reminder, bool, error) {
	var own []OwnEntry
	if err := json.Unmarshal(s.own, &own); err != nil {
		own = nil
	}
	c, err := load(ctx, s.id, day, now)
	if err != nil {
		return nil, false, err
	}
	if Holiday(day, c.periods) {
		return nil, true, nil
	}
	wd := (int(day.Weekday()) + 6) % 7
	classes := DayClasses(groups.Day(c.entries, c.overrides, day, c.starts), c.official, own, day.Format("2006-01-02"), wd)
	return Due(classes, now, s.minutes), false, nil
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

// send claims the class (a new row, or the second attempt of a transient failure) and pushes it to every browser.
func send(ctx context.Context, sender *webpush.Sender, s student, r Reminder, now time.Time) (bool, error) {
	pool, err := db.Pool(ctx)
	if err != nil {
		return false, err
	}
	subj := r.Subject
	if len([]rune(subj)) > 200 {
		subj = string([]rune(subj)[:200])
	}
	var attempt int
	err = pool.QueryRow(ctx, `insert into lesson_remind_sends as s (user_id, on_date, starts, subject, sent_at) values ($1, $2::date, $3::time, $4, $5)
		on conflict (user_id, on_date, starts) do update set attempts = s.attempts + 1, state = 'sending', sent_at = excluded.sent_at
			where s.state = 'retry' and s.attempts < $6
		returning attempts`, s.id, r.Date, r.Starts, subj, now, MaxAttempts).Scan(&attempt)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil // already reminded (or given up, or another run has it)
	}
	if err != nil {
		return false, err
	}
	finish := func(state string) error {
		_, err := pool.Exec(ctx, `update lesson_remind_sends set state = $4 where user_id = $1 and on_date = $2::date and starts = $3::time`, s.id, r.Date, r.Starts, state)
		return err
	}
	subs, err := webpush.List(ctx, pool, s.id)
	if err != nil || len(subs) == 0 {
		return false, errors.Join(err, finish("failed"))
	}
	title, body := Text(s.lang, r)
	payload, err := webpush.Message{Title: title, Body: body, URL: "/timetable", Tag: "lesson-" + r.Date + "-" + strings.ReplaceAll(r.Starts, ":", "")}.Payload()
	if err != nil {
		return false, errors.Join(err, finish("failed"))
	}
	// an undelivered reminder is useless once the class began: the push service drops it then
	sd := *sender
	sd.TTL = max(time.Minute, r.At.Sub(now))
	res := sd.SendTimed(ctx, pool, subs, payload, "high")
	if res.Delivered > 0 {
		return true, finish("sent")
	}
	state := "failed"
	if res.Retryable && attempt < MaxAttempts {
		state = "retry"
	}
	return false, errors.Join(fmt.Errorf("push (attempt %d): %d gone, %d failed", attempt, res.Gone, res.Failed), finish(state))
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
	if err == nil && ctx.Err() == nil && !st.Capped && !st.Stopped && st.Failed == 0 &&
		!cronrun.Record(ctx, w, r, "/api/cron/lessons") {
		return
	}
	httpx.JSON(w, http.StatusOK, st)
}

// Classes is the student's timetable of one date exactly as the reminder sees it (the followed official group with
// the subgroup choice, their study groups, the device timetable copied here), and whether the date is a day off.
// Used by the WhatsApp bot's «кесте» (internal/wabot). day is a date in Asia/Almaty.
func Classes(ctx context.Context, userID int64, day time.Time) ([]groups.Occurrence, bool, error) {
	l := day.In(groups.Almaty)
	d := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.UTC)
	var p Prefs
	if err := db.WithUser(ctx, userID, func(tx pgx.Tx) error { var e error; p, e = Load(ctx, tx, userID); return e }); err != nil {
		return nil, false, err
	}
	c, err := load(ctx, userID, d, Now())
	if err != nil {
		return nil, false, err
	}
	if Holiday(d, c.periods) {
		return nil, true, nil
	}
	wd := (int(d.Weekday()) + 6) % 7
	return DayClasses(groups.Day(c.entries, c.overrides, d, c.starts), c.official, p.Own, d.Format("2006-01-02"), wd), false, nil
}
