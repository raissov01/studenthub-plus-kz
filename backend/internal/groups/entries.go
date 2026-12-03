package groups

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"html"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/notify"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/safego"
)

// Send delivers one member's alert through the shared dispatcher (category «groups»: switchable,
// quiet hours, daily budget, inbox row, deduplicated by opts.Key). Tests replace it.
var Send = func(ctx context.Context, userID int64, text string, opts notify.Opts) error {
	_, err := notify.Send(ctx, userID, notify.CatGroups, text, opts)
	return err
}

// Async runs the fan-out after the response (tests make it synchronous).
var Async = func(fn func()) { safego.Go("groups: entries fan-out", fn) }

// EntryIn is a class as the starosta enters it.
type EntryIn struct {
	Weekday *int   `json:"wd"`
	Starts  string `json:"t"`
	Ends    string `json:"end"`
	Subject string `json:"subject"`
	Room    string `json:"room"`
	Teacher string `json:"teacher"`
	Kind    string `json:"kind"`
	Parity  string `json:"parity"`
}

func (in EntryIn) clean() (Entry, bool) {
	var e Entry
	if in.Weekday == nil || *in.Weekday < 0 || *in.Weekday > 6 || !reHM.MatchString(in.Starts) || !reHM.MatchString(in.Ends) || in.Ends <= in.Starts {
		return e, false
	}
	var ok [3]bool
	e.Subject, ok[0] = cleanLine(in.Subject, 1, 120)
	e.Room, ok[1] = cleanLine(in.Room, 0, 40)
	e.Teacher, ok[2] = cleanLine(in.Teacher, 0, 80)
	if !ok[0] || !ok[1] || !ok[2] {
		return e, false
	}
	e.Weekday, e.Starts, e.Ends = *in.Weekday, in.Starts, in.Ends
	e.Kind, e.Parity = in.Kind, in.Parity
	if e.Kind == "" {
		e.Kind = "lecture"
	}
	if e.Parity == "" {
		e.Parity = "every"
	}
	if e.Kind != "lecture" && e.Kind != "practice" && e.Kind != "lab" {
		return e, false
	}
	if e.Parity != "every" && e.Parity != "num" && e.Parity != "den" {
		return e, false
	}
	return e, true
}

func badEntry(w http.ResponseWriter, r *http.Request, index int) {
	m := MsgEntry
	if index >= 0 {
		m = httpx.Msg{KK: fmt.Sprintf("%d-жол: %s", index+1, MsgEntry.KK), RU: fmt.Sprintf("Строка %d: %s", index+1, MsgEntry.RU)}
	}
	httpx.JSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{"code": "invalid_entry", "message": pick(httpx.Lang(r), m), "index": index}})
}

func pick(lang string, m httpx.Msg) string {
	if lang == "ru" {
		return m.RU
	}
	return m.KK
}

// addEntries adds one or many classes (a single form, «repeat on other days», a pasted table,
// or «import my own timetable»). No alert: building the timetable is not a change.
func addEntries(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	gid, ok := pathInt(r, "id")
	if !ok {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoGroup)
		return
	}
	var in struct {
		Entries []EntryIn `json:"entries"`
	}
	if err := httpx.Decode(r, &in, 64<<10); err != nil || len(in.Entries) == 0 {
		badEntry(w, r, -1)
		return
	}
	if len(in.Entries) > MaxEntries {
		httpx.Error(w, r, http.StatusBadRequest, "too_many_entries", MsgMaxEntries)
		return
	}
	list := make([]Entry, len(in.Entries))
	for i, x := range in.Entries {
		e, ok := x.clean()
		if !ok {
			badEntry(w, r, i)
			return
		}
		list[i] = e
	}
	tooMany := false
	var out []Entry
	answered, err := starosta(w, r, u, gid, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select 1 from study_groups where id = $1 for update`, gid); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `select count(*) from group_timetable_entries where group_id = $1`, gid).Scan(&n); err != nil {
			return err
		}
		if n+len(list) > MaxEntries {
			tooMany = true
			return nil
		}
		for _, e := range list {
			got, err := scanEntry(tx.QueryRow(ctx, `insert into group_timetable_entries (group_id, weekday, starts, ends, subject, room, teacher, kind, parity)
				values ($1, $2, $3::time, $4::time, $5, $6, $7, $8, $9) returning `+entryCols, gid, e.Weekday, e.Starts, e.Ends, e.Subject, e.Room, e.Teacher, e.Kind, e.Parity))
			if err != nil {
				return err
			}
			out = append(out, got)
		}
		return nil
	})
	if answered {
		return
	}
	if err != nil {
		fail(w, r, "add entries", err)
		return
	}
	if tooMany {
		httpx.Error(w, r, http.StatusBadRequest, "too_many_entries", MsgMaxEntries)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"entries": out})
}

func loadEntry(ctx context.Context, tx pgx.Tx, gid, eid int64) (Entry, error) {
	return scanEntry(tx.QueryRow(ctx, `select `+entryCols+` from group_timetable_entries where id = $1 and group_id = $2`, eid, gid))
}

func editEntry(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	gid, ok1 := pathInt(r, "id")
	eid, ok2 := pathInt(r, "entryId")
	if !ok1 || !ok2 {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoEntry)
		return
	}
	var in struct {
		EntryIn
		Notify *bool `json:"notify"`
	}
	if err := httpx.Decode(r, &in, 8<<10); err != nil {
		badEntry(w, r, -1)
		return
	}
	e, ok := in.EntryIn.clean()
	if !ok {
		badEntry(w, r, -1)
		return
	}
	var old, got Entry
	missing := false
	answered, err := starosta(w, r, u, gid, func(tx pgx.Tx) error {
		var err error
		if old, err = loadEntry(ctx, tx, gid, eid); errors.Is(err, pgx.ErrNoRows) {
			missing = true
			return nil
		} else if err != nil {
			return err
		}
		got, err = scanEntry(tx.QueryRow(ctx, `update group_timetable_entries set weekday = $3, starts = $4::time, ends = $5::time, subject = $6,
			room = $7, teacher = $8, kind = $9, parity = $10, updated_at = now() where id = $1 and group_id = $2 returning `+entryCols,
			eid, gid, e.Weekday, e.Starts, e.Ends, e.Subject, e.Room, e.Teacher, e.Kind, e.Parity))
		return err
	})
	if answered {
		return
	}
	if err != nil {
		fail(w, r, "edit entry", err)
		return
	}
	if missing {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoEntry)
		return
	}
	if (in.Notify == nil || *in.Notify) && changed(old, got) {
		key := fmt.Sprintf("edit:%d:%s", eid, digest(old, got))
		alert(ctx, gid, u.ID, key, "/timetable", func(lang, group string) string { return editText(lang, group, old, got) })
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"entry": got})
}

func deleteEntry(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	gid, ok1 := pathInt(r, "id")
	eid, ok2 := pathInt(r, "entryId")
	if !ok1 || !ok2 {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoEntry)
		return
	}
	var old Entry
	missing := false
	answered, err := starosta(w, r, u, gid, func(tx pgx.Tx) error {
		var err error
		if old, err = loadEntry(ctx, tx, gid, eid); errors.Is(err, pgx.ErrNoRows) {
			missing = true
			return nil
		} else if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `delete from group_timetable_entries where id = $1 and group_id = $2`, eid, gid)
		return err
	})
	if answered {
		return
	}
	if err != nil {
		fail(w, r, "delete entry", err)
		return
	}
	if missing {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoEntry)
		return
	}
	if r.URL.Query().Get("notify") != "0" {
		alert(ctx, gid, u.ID, fmt.Sprintf("delete:%d", eid), "/timetable", func(lang, group string) string {
			return fmt.Sprintf("<b>%s: %s</b>\n%s", html.EscapeString(group), tr(lang, "сабақ кестеден алынды", "пара убрана из расписания"), html.EscapeString(entryLine(lang, old)))
		})
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"deleted": eid})
}

// ---------- one-day overrides ----------

type overrideIn struct {
	Cancelled bool    `json:"cancelled"`
	Room      *string `json:"room"`
	Starts    *string `json:"t"`
	Ends      *string `json:"end"`
	Note      string  `json:"note"`
}

func putOverride(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	gid, ok1 := pathInt(r, "id")
	eid, ok2 := pathInt(r, "entryId")
	if !ok1 || !ok2 {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoEntry)
		return
	}
	date, ok := ParseDate(r.PathValue("date"))
	if !ok {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_date", MsgDate)
		return
	}
	var in overrideIn
	if err := httpx.Decode(r, &in, 4<<10); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_override", MsgOverride)
		return
	}
	note, okN := cleanLine(in.Note, 0, 200)
	var room *string
	if in.Room != nil {
		v, okR := cleanLine(*in.Room, 0, 40)
		if !okR {
			okN = false
		}
		room = &v
	}
	timesOK := (in.Starts == nil) == (in.Ends == nil) && (in.Starts == nil || (reHM.MatchString(*in.Starts) && reHM.MatchString(*in.Ends) && *in.Ends > *in.Starts))
	if !okN || !timesOK || (!in.Cancelled && room == nil && in.Starts == nil) {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_override", MsgOverride)
		return
	}
	if in.Cancelled { // a cancelled class keeps its room and time; only the note says why
		room, in.Starts, in.Ends = nil, nil, nil
	}
	t := today()
	if date.Before(t) || date.After(t.AddDate(0, 0, 200)) {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_override", MsgOverride)
		return
	}
	var e Entry
	var before *Override
	missing, noClass, same := false, false, false
	answered, err := starosta(w, r, u, gid, func(tx pgx.Tx) error {
		var err error
		if e, err = loadEntry(ctx, tx, gid, eid); errors.Is(err, pgx.ErrNoRows) {
			missing = true
			return nil
		} else if err != nil {
			return err
		}
		var start *time.Time
		var s *string
		if err := tx.QueryRow(ctx, `select to_char(semester_start, 'YYYY-MM-DD') from study_groups where id = $1`, gid).Scan(&s); err != nil {
			return err
		}
		if s != nil {
			v, _ := ParseDate(*s)
			start = &v
		}
		if !Occurs(e, date, start) {
			noClass = true
			return nil
		}
		o, err := scanOverride(tx.QueryRow(ctx, `select `+overrideCols+` from group_timetable_overrides where entry_id = $1 and on_date = $2::date`, eid, date.Format("2006-01-02")))
		if err == nil {
			before = &o
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		nn := nullable(note)
		if before != nil && before.Cancelled == in.Cancelled && eqp(before.Room, room) && eqp(before.Starts, in.Starts) && eqp(before.Ends, in.Ends) && eqp(before.Note, nn) {
			same = true
			return nil
		}
		_, err = tx.Exec(ctx, `insert into group_timetable_overrides (entry_id, group_id, on_date, cancelled, room, starts, ends, note)
			values ($1, $2, $3::date, $4, $5, $6::time, $7::time, $8)
			on conflict (entry_id, on_date) do update set cancelled = excluded.cancelled, room = excluded.room, starts = excluded.starts,
				ends = excluded.ends, note = excluded.note, updated_at = now()`,
			eid, gid, date.Format("2006-01-02"), in.Cancelled, room, in.Starts, in.Ends, nn)
		return err
	})
	if answered {
		return
	}
	if err != nil {
		fail(w, r, "override", err)
		return
	}
	if missing {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoEntry)
		return
	}
	if noClass {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_override", MsgOverride)
		return
	}
	o := Override{EntryID: eid, GroupID: gid, Date: date.Format("2006-01-02"), Cancelled: in.Cancelled, Room: room, Starts: in.Starts, Ends: in.Ends, Note: nullable(note)}
	if !same {
		key := fmt.Sprintf("override:%d:%s:%s", eid, o.Date, digest(o.Cancelled, deref(o.Room), deref(o.Starts), deref(o.Ends), deref(o.Note)))
		alert(ctx, gid, u.ID, key, "/timetable", func(lang, group string) string { return overrideText(lang, group, e, before, o, date) })
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"override": o})
}

func deleteOverride(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	gid, ok1 := pathInt(r, "id")
	eid, ok2 := pathInt(r, "entryId")
	if !ok1 || !ok2 {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoEntry)
		return
	}
	date, ok := ParseDate(r.PathValue("date"))
	if !ok {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_date", MsgDate)
		return
	}
	var e Entry
	removed := false
	answered, err := starosta(w, r, u, gid, func(tx pgx.Tx) error {
		var err error
		if e, err = loadEntry(ctx, tx, gid, eid); errors.Is(err, pgx.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `delete from group_timetable_overrides where entry_id = $1 and on_date = $2::date`, eid, date.Format("2006-01-02"))
		removed = err == nil && tag.RowsAffected() == 1
		return err
	})
	if answered {
		return
	}
	if err != nil {
		fail(w, r, "delete override", err)
		return
	}
	if !removed {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoEntry)
		return
	}
	if !date.Before(today()) {
		key := fmt.Sprintf("restore:%d:%s:%d", eid, date.Format("2006-01-02"), Now().Unix()/60)
		alert(ctx, gid, u.ID, key, "/timetable", func(lang, group string) string {
			return fmt.Sprintf("<b>%s: %s %s</b>\n%s", html.EscapeString(group), html.EscapeString(dayLabel(lang, date, today())),
				tr(lang, "сабақ әдеттегідей өтеді", "пара проходит как обычно"), html.EscapeString(entryLine(lang, e)))
		})
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"deleted": true})
}

// ---------- announcements ----------

func broadcast(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	gid, ok := pathInt(r, "id")
	if !ok {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoGroup)
		return
	}
	var in struct {
		Body    string  `json:"body"`
		DueDate string  `json:"due_date"`
		LinkURL string  `json:"link_url"`
		Poll    *PollIn `json:"poll"`
	}
	if err := httpx.Decode(r, &in, 8<<10); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_broadcast", MsgBroadcast)
		return
	}
	var poll *cleanPoll
	if in.Poll != nil {
		p, ok := in.Poll.clean()
		if !ok {
			httpx.Error(w, r, http.StatusBadRequest, "invalid_poll", MsgPoll)
			return
		}
		poll = &p
	}
	body, okB := cleanText(in.Body, 0, 1000)
	if okB && body == "" {
		// a poll alone: its question is the announcement
		if poll == nil {
			okB = false
		} else {
			body = poll.question
		}
	}
	link := strings.TrimSpace(in.LinkURL)
	if !okB || (link != "" && !reHTTPS.MatchString(link)) {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_broadcast", MsgBroadcast)
		return
	}
	var due *time.Time
	if in.DueDate != "" {
		d, ok := ParseDate(in.DueDate)
		if !ok {
			httpx.Error(w, r, http.StatusBadRequest, "invalid_date", MsgDate)
			return
		}
		due = &d
	}
	var b Broadcast
	limited := false
	answered, err := starosta(w, r, u, gid, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select 1 from study_groups where id = $1 for update`, gid); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `select count(*) from group_broadcasts where group_id = $1 and created_at > $2`, gid, Now().Add(-24*time.Hour)).Scan(&n); err != nil {
			return err
		}
		if n >= MaxBroadcasts {
			limited = true
			return nil
		}
		var dueS any
		if due != nil {
			dueS = due.Format("2006-01-02")
		}
		if err := tx.QueryRow(ctx, `insert into group_broadcasts (group_id, author_id, body, due_date, link_url, created_at)
			values ($1, app_user_id(), $2, $3::date, nullif($4, ''), $5)
			returning id, group_id, body, to_char(due_date, 'YYYY-MM-DD'), link_url, created_at`, gid, body, dueS, link, Now()).
			Scan(&b.ID, &b.GroupID, &b.Body, &b.DueDate, &b.LinkURL, &b.CreatedAt); err != nil {
			return err
		}
		if poll == nil {
			return nil
		}
		if err := insertPoll(ctx, tx, gid, b.ID, *poll); err != nil {
			return err
		}
		bs := []Broadcast{b}
		if err := attachPolls(ctx, tx, bs); err != nil {
			return err
		}
		b = bs[0]
		return nil
	})
	if answered {
		return
	}
	if err != nil {
		fail(w, r, "broadcast", err)
		return
	}
	if limited {
		httpx.Error(w, r, http.StatusTooManyRequests, "rate_limited", MsgBroadcastRL)
		return
	}
	alert(ctx, gid, u.ID, fmt.Sprintf("broadcast:%d", b.ID), fmt.Sprintf("/group?id=%d", gid), func(lang, group string) string {
		s := fmt.Sprintf("<b>%s: %s</b>\n%s", html.EscapeString(group), tr(lang, "старостаның хабарламасы", "объявление старосты"), html.EscapeString(body))
		if due != nil {
			s += "\n" + tr(lang, "Мерзімі: ", "Срок: ") + due.Format("02.01.2006")
		}
		if link != "" {
			s += "\n" + html.EscapeString(link)
		}
		if poll != nil {
			s += "\n" + tr(lang, "Сауалнама: ", "Опрос: ") + html.EscapeString(poll.question)
		}
		return s
	})
	httpx.JSON(w, http.StatusCreated, map[string]any{"broadcast": b})
}

// ---------- alerts ----------

// alert sends one message to every member except the actor, each in their language, after the
// response. The key names the change (not the attempt), so a retry or a double click is one
// notification per member.
func alert(ctx context.Context, gid, actor int64, key, link string, text func(lang, group string) string) {
	ctx = context.WithoutCancel(ctx)
	Async(func() {
		type rcpt struct {
			id   int64
			lang string
		}
		var group string
		var list []rcpt
		err := db.Tx(ctx, func(tx pgx.Tx) error {
			if err := tx.QueryRow(ctx, `select name from study_groups where id = $1`, gid).Scan(&group); err != nil {
				return err
			}
			rows, err := tx.Query(ctx, `select m.user_id, u.lang from study_group_members m join users u on u.id = m.user_id
				where m.group_id = $1 and m.user_id <> $2 and u.deleted_at is null order by m.user_id`, gid, actor)
			if err != nil {
				return err
			}
			list, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (rcpt, error) {
				var x rcpt
				err := r.Scan(&x.id, &x.lang)
				return x, err
			})
			return err
		})
		if err != nil {
			log.Printf("groups: alert %d %s: %v", gid, key, err)
			return
		}
		texts := map[string]string{}
		for _, m := range list {
			lang := "kk"
			if m.lang == "ru" {
				lang = "ru"
			}
			if _, ok := texts[lang]; !ok {
				texts[lang] = text(lang, group)
			}
			if err := Send(ctx, m.id, texts[lang], notify.Opts{Key: fmt.Sprintf("group:%d:%s", gid, key), Link: link}); err != nil {
				log.Printf("groups: alert %d to %d: %v", gid, m.id, err)
			}
		}
	})
}

func digest(v ...any) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprint(v...))))[:16]
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func eqp(a, b *string) bool { return (a == nil && b == nil) || (a != nil && b != nil && *a == *b) }

func changed(a, b Entry) bool {
	a.ID, b.ID = 0, 0
	return a != b
}

// entryLine: «Сәрсенбі 10:00–11:20 Математика (практика), ауд. 305».
func entryLine(lang string, e Entry) string {
	s := capitalize(weekdayName(lang, e.Weekday)) + " " + e.Starts + "–" + e.Ends + " " + e.Title()
	if k := kindName(lang, e.Kind); k != "" {
		s += " (" + k + ")"
	}
	if e.Room != "" {
		s += ", " + tr(lang, "ауд. ", "ауд. ") + e.Room
	}
	if p := parityName(lang, e.Parity); p != "" {
		s += ", " + p
	}
	return s
}

func capitalize(s string) string {
	for i, r := range s {
		return strings.ToUpper(string(r)) + s[i+len(string(r)):]
	}
	return s
}

func editText(lang, group string, a, b Entry) string {
	var parts []string
	add := func(label, x, y string) {
		if x != y {
			if x == "" {
				x = "—"
			}
			if y == "" {
				y = "—"
			}
			parts = append(parts, label+x+" → "+y)
		}
	}
	add(tr(lang, "күні: ", "день: "), weekdayName(lang, a.Weekday), weekdayName(lang, b.Weekday))
	add(tr(lang, "уақыты: ", "время: "), a.Starts+"–"+a.Ends, b.Starts+"–"+b.Ends)
	add(tr(lang, "пән: ", "предмет: "), a.Subject, b.Subject)
	add(tr(lang, "ауд. ", "ауд. "), a.Room, b.Room)
	add(tr(lang, "оқытушы: ", "преподаватель: "), a.Teacher, b.Teacher)
	add(tr(lang, "түрі: ", "тип: "), kindName(lang, a.Kind), kindName(lang, b.Kind))
	add(tr(lang, "апта: ", "неделя: "), parityName(lang, a.Parity), parityName(lang, b.Parity))
	if a.Parity != b.Parity && (a.Parity == "every" || b.Parity == "every") {
		parts[len(parts)-1] = tr(lang, "апта: ", "неделя: ") + orEvery(lang, a.Parity) + " → " + orEvery(lang, b.Parity)
	}
	return fmt.Sprintf("<b>%s: %s</b>\n%s %s %s\n%s", html.EscapeString(group), tr(lang, "кесте өзгерді", "расписание изменено"),
		html.EscapeString(capitalize(weekdayName(lang, a.Weekday))), a.Starts, html.EscapeString(a.Subject), html.EscapeString(strings.Join(parts, "; ")))
}

func orEvery(lang, p string) string {
	if p == "every" {
		return tr(lang, "әр апта", "каждую неделю")
	}
	return parityName(lang, p)
}

// overrideText: «ВТ-21-1: бүгін Математика болмайды» / «ВТ-21-1: бүгін Математика — ауд. 305 → 412».
func overrideText(lang, group string, e Entry, before *Override, o Override, date time.Time) string {
	when := dayLabel(lang, date, today())
	// what the class looked like before this change (the earlier override applied)
	room, starts, ends := e.Room, e.Starts, e.Ends
	if before != nil && !before.Cancelled {
		if before.Room != nil {
			room = *before.Room
		}
		if before.Starts != nil && before.Ends != nil {
			starts, ends = *before.Starts, *before.Ends
		}
	}
	head := fmt.Sprintf("%s: %s %s %s", group, when, e.Starts, e.Subject)
	var body string
	if o.Cancelled {
		head += " " + tr(lang, "— болмайды", "— отменена")
	} else {
		var parts []string
		if o.Room != nil && *o.Room != room {
			x := room
			if x == "" {
				x = "—"
			}
			parts = append(parts, tr(lang, "ауд. ", "ауд. ")+x+" → "+*o.Room)
		}
		if o.Starts != nil && (*o.Starts != starts || *o.Ends != ends) {
			parts = append(parts, starts+"–"+ends+" → "+*o.Starts+"–"+*o.Ends)
		}
		if before != nil && before.Cancelled {
			parts = append([]string{tr(lang, "сабақ болады", "пара состоится")}, parts...)
		}
		if len(parts) == 0 {
			parts = append(parts, tr(lang, "өзгеріс", "изменение"))
		}
		body = strings.Join(parts, "; ")
	}
	s := "<b>" + html.EscapeString(head) + "</b>"
	if body != "" {
		s += "\n" + html.EscapeString(body)
	}
	if o.Note != nil {
		s += "\n" + html.EscapeString(*o.Note)
	}
	return s
}
