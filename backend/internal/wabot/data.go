package wabot

// The private chat's personal answers (timetable, grades) and the outbox (certificate PDFs that became ready, opt-in
// lesson reminders). The data comes from the packages that already serve the web (server glue sets the funcs):
// lessonremind.Classes for the timetable, the Platonus snapshots for grades.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
)

// Class is one class of a day.
type Class struct {
	Starts, Ends, Subject, Room, Teacher, Note string
	Cancelled, Changed                         bool
}

// GradeLine is one subject of the current gradebook.
type GradeLine struct {
	Name, R1, R2, Final, Letter string
	Groups                      []GradeLesson
}
type GradeLesson struct {
	Kind, Code, TK1, TK2 string
	Weeks                map[string]string
}

// Grades is the stored Platonus gradebook summary.
type GradesSummary struct {
	FetchedAt time.Time
	Stale     bool
	Linked    bool // a Platonus link exists
	Synced    bool // a gradebook snapshot exists
	GPA       float64
	HasGPA    bool
	Year      int
	Term      int
	Subjects  []GradeLine
}

// Lesson is a class whose reminder is due now.
type Lesson struct {
	Date, Starts, Subject, Room string
	Left                        int
}

var (
	// Timetable is the student's classes of a date and whether it is a day off (server glue: lessonremind.Classes).
	Timetable func(ctx context.Context, userID int64, day time.Time) ([]Class, bool, error)
	// Grades is the student's gradebook summary (server glue: live.WAGrades).
	Grades func(ctx context.Context, userID int64) (GradesSummary, error)
	// DueLessons lists the classes to remind now (server glue: lessonremind.Due); nil = reminders off.
	DueLessons func(ctx context.Context, userID int64, now time.Time) ([]Lesson, error)
)

var almaty = func() *time.Location {
	if l, err := time.LoadLocation("Asia/Almaty"); err == nil {
		return l
	}
	return time.FixedZone("UTC+5", 5*3600)
}()

var weekdays = [3][7]string{
	{"жексенбі", "дүйсенбі", "сейсенбі", "сәрсенбі", "бейсенбі", "жұма", "сенбі"},
	{"воскресенье", "понедельник", "вторник", "среда", "четверг", "пятница", "суббота"},
	{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"},
}

func timetable(ctx context.Context, u *auth.User, lang string, plusDays int) string {
	if Timetable == nil {
		return tr(lang, "Кесте қазір қолжетімсіз.", "Расписание сейчас недоступно.", "The timetable is not available right now.")
	}
	day := Now().In(almaty).AddDate(0, 0, plusDays)
	head := tr(lang, "Бүгін", "Сегодня", "Today")
	if plusDays == 1 {
		head = tr(lang, "Ертең", "Завтра", "Tomorrow")
	}
	head = fmt.Sprintf("*%s, %s %s*", head, day.Format("02.01"), weekdays[li(lang)][day.Weekday()])
	list, holiday, err := Timetable(ctx, u.ID, day)
	switch {
	case err != nil:
		log.Printf("wabot: timetable: %v", err)
		return tr(lang, "Кестені ашу мүмкін болмады. Кейінірек қайталаңыз.", "Не удалось открыть расписание. Повторите позже.", "Could not load the timetable. Try again later.")
	case holiday:
		return head + "\n" + tr(lang, "Демалыс күні.", "Выходной.", "A day off.")
	case len(list) == 0:
		return head + "\n" + tr(lang, "Сабақ жоқ. Кесте бос болса: SIVA → Кесте бөлімінде тобыңызды таңдаңыз.",
			"Пар нет. Если расписание пустое: выберите группу в SIVA → Расписание.",
			"No classes. If your timetable is empty, pick your group in SIVA → Timetable.")
	}
	var b strings.Builder
	b.WriteString(head)
	for _, c := range list {
		line := c.Starts
		if c.Ends != "" {
			line += "–" + c.Ends
		}
		line += " " + c.Subject
		if c.Room != "" {
			line += " · " + c.Room
		}
		switch {
		case c.Cancelled:
			line = "~" + line + "~ " + tr(lang, "(болмайды)", "(отменена)", "(cancelled)")
		case c.Changed:
			line += " " + tr(lang, "(өзгерді)", "(изменена)", "(changed)")
		}
		if c.Note != "" {
			line += " — " + clipRunes(c.Note, 80)
		}
		b.WriteString("\n" + line)
	}
	return clipRunes(b.String(), MaxReply)
}

func grades(ctx context.Context, u *auth.User, lang string) string {
	if Grades == nil {
		return tr(lang, "Бағалар қазір қолжетімсіз.", "Оценки сейчас недоступны.", "Grades are not available right now.")
	}
	g, err := Grades(ctx, u.ID)
	switch {
	case err != nil:
		log.Printf("wabot: grades: %v", err)
		return tr(lang, "Бағаларды ашу мүмкін болмады. Кейінірек қайталаңыз.", "Не удалось открыть оценки. Повторите позже.", "Could not load grades. Try again later.")
	case !g.Linked:
		return tr(lang, "Бағалар Platonus-тан келеді: SIVA → Баптаулар → Platonus арқылы қосыңыз. Құпиясөзді WhatsApp-қа жібермеңіз.",
			"Оценки приходят из Platonus: подключите его в SIVA → Настройки → Platonus. Не отправляйте пароль в WhatsApp.",
			"Grades come from Platonus: connect it in SIVA → Settings → Platonus. Never send your password over WhatsApp.")
	case !g.Synced || len(g.Subjects) == 0:
		return tr(lang, "Журнал әлі жүктелмеген. SIVA → Бағалар бөлімін ашып, «Жаңарту» басыңыз.",
			"Журнал ещё не загружен. Откройте SIVA → Оценки и нажмите «Обновить».",
			"The gradebook is not loaded yet. Open SIVA → Grades and tap «Refresh».")
	}
	var b strings.Builder
	b.WriteString(tr(lang, "*Бағалар*", "*Оценки*", "*Grades*"))
	if g.Year > 0 {
		fmt.Fprintf(&b, " (%d–%d, %d %s)", g.Year, g.Year+1, g.Term, tr(lang, "семестр", "семестр", "term"))
	}
	if g.HasGPA {
		fmt.Fprintf(&b, "\nGPA: *%.2f*", g.GPA)
	}
	for i, s := range g.Subjects {
		if i == 25 {
			b.WriteString("\n…")
			break
		}
		parts := []string{}
		if s.R1 != "" {
			parts = append(parts, tr(lang, "Р1 ", "Р1 ", "R1 ")+s.R1)
		}
		if s.R2 != "" {
			parts = append(parts, tr(lang, "Р2 ", "Р2 ", "R2 ")+s.R2)
		}
		if s.Final != "" {
			f := tr(lang, "қорытынды ", "итог ", "final ") + s.Final
			if s.Letter != "" {
				f += " (" + s.Letter + ")"
			}
			parts = append(parts, f)
		}
		if len(parts) == 0 {
			parts = append(parts, "—")
		}
		fmt.Fprintf(&b, "\n• %s: %s", clipRunes(s.Name, 60), strings.Join(parts, " · "))
	}
	b.WriteString("\n\n" + tr(lang, "Толығы: SIVA → Бағалар.", "Подробно: SIVA → Оценки.", "Details: SIVA → Grades."))
	return clipRunes(b.String(), MaxReply)
}

// OutMsg is one message the bot sends on its own.
type OutMsg struct {
	ID       string    `json:"id,omitempty"` // acknowledged with POST /api/internal/wa/outbox/ack
	Chat     string    `json:"chat"`
	Text     string    `json:"text,omitempty"`
	Document *Document `json:"document,omitempty"`
}

var (
	// PendingFor: a submitted certificate is waited for this long, then the student is told to look in SIVA.
	PendingFor = 15 * time.Minute
	// PendingEvery: how often one pending certificate is checked.
	PendingEvery = 45 * time.Second
)

// Outbox claims what is due now: ready certificates and opt-in lesson reminders. Each item is handed out once.
func Outbox(ctx context.Context, s Settings) []OutMsg {
	if paused(ctx, s) {
		return nil
	}
	fresh := groupOutbox(ctx, s) // the groups' own opt-in timetable posts
	if features.Enabled("whatsapp_private") {
		fresh = append(fresh, pendingCerts(ctx, s)...)
		fresh = append(fresh, lessonReminders(ctx, s)...)
	}
	if err := enqueue(ctx, s, fresh); err != nil {
		log.Printf("wabot: enqueue: %v", err)
	}
	return deliverable(ctx, s)
}

type pendingRow struct {
	uid     int64
	app     int
	langs   string
	created time.Time
}

func pendingCerts(ctx context.Context, s Settings) []OutMsg {
	if Certs == nil || !Certs.Ready() {
		return nil
	}
	var rows []pendingRow
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		// claim: move next_at forward first, so two outbox calls never check (and send) the same row
		r, err := tx.Query(ctx, `update wa_cert_pending set next_at = $1 where (user_id, application_id) in
			(select user_id, application_id from wa_cert_pending where next_at <= $2 order by next_at limit 10 for update skip locked)
			returning user_id, application_id, languages, created_at`, Now().Add(PendingEvery), Now())
		if err != nil {
			return err
		}
		rows, err = pgx.CollectRows(r, func(c pgx.CollectableRow) (pendingRow, error) {
			var p pendingRow
			return p, c.Scan(&p.uid, &p.app, &p.langs, &p.created)
		})
		return err
	})
	if err != nil {
		log.Printf("wabot: pending: %v", err)
		return nil
	}
	var out []OutMsg
	for _, p := range rows {
		chat, err := chatOf(ctx, s, p.uid)
		if err != nil || chat == "" {
			drop(ctx, p)
			continue
		}
		u, blocked, err := loadUser(ctx, p.uid)
		if err != nil || u == nil || blocked {
			drop(ctx, p)
			continue
		}
		lang := u.Lang
		var langs []string
		if p.langs != "" {
			langs = strings.Split(p.langs, ",")
		}
		docs, ready := pdfs(ctx, u, p.app, langs)
		switch {
		case ready && len(docs) > 0:
			drop(ctx, p)
			out = append(out, OutMsg{Chat: chat, Text: tr(lang, fmt.Sprintf("Анықтама дайын (№%d).", p.app), fmt.Sprintf("Справка готова (№%d).", p.app), fmt.Sprintf("Your certificate is ready (#%d).", p.app))})
			for _, d := range docs {
				out = append(out, OutMsg{Chat: chat, Document: d.Document})
			}
		case Now().Sub(p.created) > PendingFor || ready:
			drop(ctx, p)
			out = append(out, OutMsg{Chat: chat, Text: tr(lang, fmt.Sprintf("Анықтама (№%d) әлі дайын емес не жүктелмеді. Күйін SIVA → Справка бөлімінен қараңыз.", p.app),
				fmt.Sprintf("Справка (№%d) ещё не готова или не скачалась. Статус — в SIVA → Справка.", p.app),
				fmt.Sprintf("Certificate #%d is not ready or could not be downloaded. See SIVA → Certificates.", p.app))})
		}
	}
	return out
}

func drop(ctx context.Context, p pendingRow) {
	_ = db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `delete from wa_cert_pending where user_id = $1 and application_id = $2`, p.uid, p.app)
		return err
	})
}

// MaxReminderUsers bounds one outbox call's reminder scan.
var MaxReminderUsers = 500

func lessonReminders(ctx context.Context, s Settings) []OutMsg {
	if DueLessons == nil {
		return nil
	}
	var users []int64
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `delete from wa_remind_sends where on_date < current_date - 14`); err != nil {
			return err
		}
		// a cursor (remind_next_at): the students least recently looked at first, each at most once a minute
		r, err := tx.Query(ctx, `update wa_links set remind_next_at = now() + interval '1 minute' where user_id in
			(select l.user_id from wa_links l join users u on u.id = l.user_id
				where l.remind_lessons and u.deleted_at is null and l.remind_next_at <= now()
				order by l.remind_next_at limit $1 for update of l skip locked)
			returning user_id`, MaxReminderUsers)
		if err != nil {
			return err
		}
		users, err = pgx.CollectRows(r, pgx.RowTo[int64])
		return err
	})
	if err != nil {
		log.Printf("wabot: reminders: %v", err)
		return nil
	}
	now := Now()
	var out []OutMsg
	for _, uid := range users {
		due, err := DueLessons(ctx, uid, now)
		if err != nil || len(due) == 0 {
			continue
		}
		chat, err := chatOf(ctx, s, uid)
		if err != nil || chat == "" {
			continue
		}
		u, blocked, err := loadUser(ctx, uid)
		if err != nil || u == nil || blocked {
			continue
		}
		for _, l := range due {
			claimed := false
			err := db.Tx(ctx, func(tx pgx.Tx) error {
				t, err := tx.Exec(ctx, `insert into wa_remind_sends (user_id, on_date, starts) values ($1, $2::date, $3::time) on conflict do nothing`, uid, l.Date, l.Starts)
				claimed = t.RowsAffected() == 1
				return err
			})
			if err != nil && !errors.Is(err, context.Canceled) {
				log.Printf("wabot: remind claim: %v", err)
				continue
			}
			if !claimed {
				continue
			}
			body := l.Subject
			if l.Room != "" {
				body += ", " + l.Room
			}
			out = append(out, OutMsg{Chat: chat, Text: tr(u.Lang, fmt.Sprintf("Сабаққа %d минут қалды: %s", l.Left, body),
				fmt.Sprintf("До пары %d мин: %s", l.Left, body), fmt.Sprintf("Class in %d min: %s", l.Left, body))})
		}
	}
	return out
}

// MaxTries: an unacknowledged message is offered again after RetryAfter, this many times at most.
var (
	MaxTries   = 5
	RetryAfter = 2 * time.Minute
)

// enqueue stores the fresh messages until the transport acknowledges them.
func enqueue(ctx context.Context, s Settings, msgs []OutMsg) error {
	if len(msgs) == 0 {
		return nil
	}
	return db.Tx(ctx, func(tx pgx.Tx) error {
		for _, m := range msgs {
			enc, err := s.Seal(0, m.Chat)
			if err != nil {
				return err
			}
			var name, mime string
			var data []byte
			if m.Document != nil {
				name, mime, data = m.Document.FileName, m.Document.Mime, m.Document.Data
			}
			if _, err := tx.Exec(ctx, `insert into wa_outbox (chat_enc, body, doc_name, doc_mime, doc_data) values ($1, $2, $3, $4, $5)`,
				enc, clipRunes(m.Text, 4000), name, mime, data); err != nil {
				return err
			}
		}
		return nil
	})
}

// deliverable hands out what is due (new, or unacknowledged for RetryAfter); each call counts a try.
func deliverable(ctx context.Context, s Settings) []OutMsg {
	var out []OutMsg
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `delete from wa_outbox where tries >= $1 or created_at < now() - interval '1 day'`, MaxTries); err != nil {
			return err
		}
		r, err := tx.Query(ctx, `update wa_outbox set tries = tries + 1, next_at = now() + $1::interval where id in
			(select id from wa_outbox where next_at <= now() order by created_at limit 30 for update skip locked)
			returning id::text, chat_enc, body, doc_name, doc_mime, doc_data`, RetryAfter.String())
		if err != nil {
			return err
		}
		for r.Next() {
			var id, enc, body, name, mime string
			var data []byte
			if err := r.Scan(&id, &enc, &body, &name, &mime, &data); err != nil {
				return err
			}
			chat, err := s.Open(0, enc)
			if err != nil {
				continue
			}
			m := OutMsg{ID: id, Chat: chat, Text: body}
			if name != "" {
				m.Document = &Document{FileName: name, Mime: mime, Data: data}
			}
			out = append(out, m)
		}
		return r.Err()
	})
	if err != nil {
		log.Printf("wabot: outbox: %v", err)
	}
	return out
}

// Ack removes the messages the transport sent.
func Ack(ctx context.Context, ids []string) error {
	var keep []string
	for _, id := range ids {
		if reUUID.MatchString(id) {
			keep = append(keep, id)
		}
	}
	if len(keep) == 0 {
		return nil
	}
	return db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `delete from wa_outbox where id = any($1::uuid[])`, keep)
		return err
	})
}

var reUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
