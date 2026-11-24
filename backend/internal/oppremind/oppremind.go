// Package oppremind is the site side of «Дедлайнды еске сал» on an opportunity or a vacancy.
//
// A deadline reminder exists only because the student asked for it. The ask lands in the `reminders` table (the same
// rows the bot's /start remind_<id> link and «Еске салу» button write); the daily bot cron (internal/bot RunCron) is the
// only sender and reads nothing else, so an opportunity the student did not mark never produces a push, an inbox entry
// or a Telegram message. Saving or bookmarking an item is a separate, device-only act and creates no row here.
//
//	GET    /api/me/opp-reminders        → {items: [{id, deadline}]}  (active reminders of the student)
//	PUT    /api/me/opp-reminders/{id}   {title: {kk, ru}, deadline: "YYYY-MM-DD"} → upsert (a retry is harmless)
//	DELETE /api/me/opp-reminders/{id}   → reminder turned off
package oppremind

import (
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
	"log"
)

// MaxPerUser caps the active reminders of one student.
const MaxPerUser = 100

// Now is the clock (tests move it).
var Now = time.Now

var almaty = time.FixedZone("Asia/Almaty", 5*3600)

var reID = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,80}$`)

var (
	msgInvalid = httpx.Msg{KK: "Атауы не мерзімі дұрыс емес.", RU: "Неверное название или срок."}
	msgPast    = httpx.Msg{KK: "Мерзімі өтіп кеткен. Еске салу қойылмайды.", RU: "Срок уже прошёл. Напоминание не ставится."}
	msgTooMany = httpx.Msg{KK: "Еске салулар тым көп. Керек емесін өшіріңіз.", RU: "Слишком много напоминаний. Отключите ненужные."}
)

// Routes wires the endpoints; the student must be signed in.
func Routes(mux httpx.Router) {
	mux.Handle("GET /api/me/opp-reminders", auth.Need(list))
	mux.Handle("PUT /api/me/opp-reminders/{id}", auth.Write(auth.Need(put)))
	mux.Handle("DELETE /api/me/opp-reminders/{id}", auth.Write(auth.Need(del)))
}

func fail(w http.ResponseWriter, r *http.Request, what string, err error) {
	log.Printf("oppremind: %s: %v", what, err)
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
	Deadline *string                  `json:"deadline"`
}

func put(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	id := r.PathValue("id")
	var b putBody
	if !reID.MatchString(id) || httpx.Decode(r, &b, 4<<10) != nil || b.Title == nil || b.Deadline == nil {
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
	dl, err := time.ParseInLocation("2006-01-02", *b.Deadline, almaty)
	if kk == "" || utf8.RuneCountInString(kk) > 200 || utf8.RuneCountInString(ru) > 200 || err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "invalid", msgInvalid)
		return
	}
	now := Now().In(almaty)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, almaty)
	if dl.Before(today) {
		httpx.Error(w, r, http.StatusBadRequest, "deadline_past", msgPast)
		return
	}
	if dl.After(today.AddDate(3, 0, 0)) {
		httpx.Error(w, r, http.StatusBadRequest, "invalid", msgInvalid)
		return
	}
	var full bool
	err = db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended('opp_reminders:' || app_user_id()::text, 0))`); err != nil {
			return err
		}
		var n int
		var exists bool
		if err := tx.QueryRow(ctx, `select count(*), coalesce(bool_or(opportunity_id = $1), false) from reminders
			where user_id = app_user_id() and status = 'active'`, id).Scan(&n, &exists); err != nil {
			return err
		}
		if !exists && n >= MaxPerUser {
			full = true
			return nil
		}
		// a finished (submitted / dismissed) reminder becomes active again when the student asks anew
		_, err := tx.Exec(ctx, `insert into reminders (user_id, opportunity_id, title, title_ru, deadline)
			values (app_user_id(), $1, $2, $3, $4::date)
			on conflict (user_id, opportunity_id) do update set title = excluded.title, title_ru = excluded.title_ru,
				deadline = excluded.deadline, status = 'active', updated_at = now()`, id, kk, ru, *b.Deadline)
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
	httpx.JSON(w, http.StatusOK, map[string]any{"id": id, "deadline": *b.Deadline})
}

func del(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id := r.PathValue("id")
	if !reID.MatchString(id) {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	err := db.WithUser(r.Context(), u.ID, func(tx pgx.Tx) error {
		_, err := tx.Exec(r.Context(), `delete from reminders where user_id = app_user_id() and opportunity_id = $1`, id)
		return err
	})
	if err != nil {
		fail(w, r, "delete", err)
		return
	}
	// idempotent: turning off a reminder that is not there is fine
	httpx.JSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func list(w http.ResponseWriter, r *http.Request, u *auth.User) {
	items := []map[string]string{}
	err := db.WithUser(r.Context(), u.ID, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `select opportunity_id, to_char(deadline, 'YYYY-MM-DD') from reminders
			where user_id = app_user_id() and status = 'active' order by deadline, opportunity_id`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, d string
			if err := rows.Scan(&id, &d); err != nil {
				return err
			}
			items = append(items, map[string]string{"id": id, "deadline": d})
		}
		return rows.Err()
	})
	if err != nil {
		fail(w, r, "list", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}
