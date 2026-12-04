package wabot

// The private chat's personal answers (timetable, grades) and the outbox (certificate PDFs that became ready, opt-in
// lesson reminders). The data comes from the packages that already serve the web (server glue sets the funcs):
// lessonremind.Classes for the timetable, the Platonus snapshots for grades.

import (
	"context"
	"crypto/hmac"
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
	Kind                                       string // lecture | practice | lab ("" = not known)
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

// GradesSummary is the refreshed Platonus gradebook summary.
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

// ErrPlatonusOff: Grades / GradesHistory answer it while the Platonus switches are off (FEATURE_PLATONUS_LOGIN /
// FEATURE_PLATONUS_IMPORT): the stored marks are not shown either, the bot says the feature is paused.
var ErrPlatonusOff = errors.New("wabot: platonus switched off")

func platonusOffText(lang string) []Reply {
	return text(tr(lang, "Platonus бағалары уақытша қолжетімсіз. Кейінірек қайталаңыз.",
		"Оценки из Platonus временно недоступны. Повторите позже.",
		"Platonus grades are temporarily unavailable. Try again later."))
}

var (
	// Timetable is the student's classes of a date and whether it is a day off (server glue: lessonremind.Classes).
	Timetable func(ctx context.Context, userID int64, day time.Time) ([]Class, bool, error)
	// Grades is the student's gradebook summary (server glue: live.WAGrades).
	Grades        func(ctx context.Context, userID int64) (GradesSummary, error)
	GradesHistory func(ctx context.Context, userID int64, year, term int, day time.Time) (GradeHistorySummary, error)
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

// OutMsg is one message the bot sends on its own.
type OutMsg struct {
	privateUserID             int64
	privateKind               string
	certificateLinkGeneration string
	ID                        string    `json:"id,omitempty"` // acknowledged with POST /api/internal/wa/outbox/ack
	Chat                      string    `json:"chat"`
	Text                      string    `json:"text,omitempty"`
	Document                  *Document `json:"document,omitempty"`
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
		log.Printf("wabot: outbox enqueue unavailable")
	}
	return deliverable(ctx, s)
}

type pendingRow struct {
	id          string
	uid         int64
	app         int
	langs       string
	trackingRef string
	chatHash    []byte
	created     time.Time
}

func pendingCerts(ctx context.Context, s Settings) []OutMsg {
	if Certs == nil || !Certs.Ready() {
		return nil
	}
	var rows []pendingRow
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		// claim: move next_at forward first, so two outbox calls never check (and send) the same row
		r, err := tx.Query(ctx, `update wa_cert_pending set next_at = $1 where id in
			(select id from wa_cert_pending where next_at <= $2 order by next_at limit 10 for update skip locked)
			returning id::text, user_id, application_id, languages, coalesce(tracking_ref, ''), private_chat_hash, created_at`, Now().Add(PendingEvery), Now())
		if err != nil {
			return err
		}
		rows, err = pgx.CollectRows(r, func(c pgx.CollectableRow) (pendingRow, error) {
			var p pendingRow
			return p, c.Scan(&p.id, &p.uid, &p.app, &p.langs, &p.trackingRef, &p.chatHash, &p.created)
		})
		return err
	})
	if err != nil {
		log.Printf("wabot: pending: %v", err)
		return nil
	}
	var out []OutMsg
	for _, p := range rows {
		if !reCertificateTrackingRef.MatchString(p.trackingRef) || len(p.chatHash) != 32 {
			drop(ctx, p)
			continue
		}
		chat, err := chatOf(ctx, s, p.uid)
		if err != nil {
			continue
		}
		if chat == "" || !hmac.Equal(p.chatHash, s.Hash("chat", chat)) {
			drop(ctx, p)
			continue
		}
		u, blocked, err := loadUser(ctx, p.uid)
		if err != nil {
			continue
		}
		if u == nil || blocked || u.NeedsConsent() {
			drop(ctx, p)
			continue
		}
		var langs []string
		if p.langs != "" {
			langs = strings.Split(p.langs, ",")
		}
		pdf := pdfs(ctx, u, p.app, langs, p.trackingRef)
		if pdf.wrongAccount {
			drop(ctx, p)
			continue
		}
		if pdf.wait && Now().Sub(p.created) <= PendingFor {
			continue
		}
		drop(ctx, p)
		if pdf.generation == "" {
			continue
		}
		base := OutMsg{privateUserID: p.uid, privateKind: "certificate", certificateLinkGeneration: pdf.generation, Chat: chat}
		if len(pdf.docs) > 0 {
			note := base
			note.Text = tr(u.Lang, fmt.Sprintf("Анықтама дайын (№%d).", p.app), fmt.Sprintf("Справка готова (№%d).", p.app), fmt.Sprintf("Your certificate is ready (#%d).", p.app))
			out = append(out, note)
			for _, d := range pdf.docs {
				m := base
				m.Document = d.Document
				out = append(out, m)
			}
		} else {
			base.Text = tr(u.Lang, fmt.Sprintf("Анықтама (№%d) әлі дайын емес не жүктелмеді. Күйін SIVA → Справка бөлімінен қараңыз.", p.app),
				fmt.Sprintf("Справка (№%d) ещё не готова или не скачалась. Статус — в SIVA → Справка.", p.app),
				fmt.Sprintf("Certificate #%d is not ready or could not be downloaded. See SIVA → Certificates.", p.app))
			out = append(out, base)
		}
	}
	return out
}

func drop(ctx context.Context, p pendingRow) {
	_ = db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `delete from wa_cert_pending where id = $1::uuid`, p.id)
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
				where l.remind_lessons and u.deleted_at is null and u.consent_at is not null and l.remind_next_at <= now()
				  and not exists(select 1 from user_blocks b where b.user_id=l.user_id)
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
		chat, err := chatOf(ctx, s, uid)
		if err != nil || chat == "" {
			continue
		}
		u, blocked, err := loadUser(ctx, uid)
		if err != nil || u == nil || blocked || u.NeedsConsent() {
			continue
		}
		due, err := DueLessons(ctx, uid, now)
		if err != nil || len(due) == 0 {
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
			out = append(out, OutMsg{privateUserID: uid, privateKind: "reminder", Chat: chat, Text: tr(u.Lang, fmt.Sprintf("Сабаққа %d минут қалды: %s", l.Left, body),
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

// These were the private text producers before the outbox recorded its owner.
// General conversation and group announcements use different formats.
var legacyPrivateNotice = regexp.MustCompile(`^(?:Анықтама (?:дайын )?\(№|Справка (?:готова )?\(№|Your certificate is ready \(#|Certificate #|Сабаққа -?[0-9]+ минут қалды:|До пары -?[0-9]+ мин:|Class in -?[0-9]+ min:)`)

// enqueue stores the fresh messages until the transport acknowledges them.
func enqueue(ctx context.Context, s Settings, msgs []OutMsg) error {
	if len(msgs) == 0 {
		return nil
	}
	if len(s.Key) != 32 {
		return errCipher
	}
	return db.Tx(ctx, func(tx pgx.Tx) error { return enqueueIn(ctx, tx, s, msgs) })
}

// enqueueIn is enqueue inside the caller's transaction (a producer that must mark its own row in the same commit).
func enqueueIn(ctx context.Context, tx pgx.Tx, s Settings, msgs []OutMsg) error {
	if len(s.Key) != 32 {
		return errCipher
	}
	for _, m := range msgs {
		address := NormalizeChat(m.Chat)
		if address == "" {
			continue
		}
		group := strings.HasSuffix(address, "@g.us")
		if m.privateKind == "certificate" && !reUUID.MatchString(m.certificateLinkGeneration) {
			continue
		}
		switch m.privateKind {
		case "certificate", "reminder":
			if m.privateUserID <= 0 || group {
				continue
			}
		case "work":
			// A paid work belongs to the private chat that ordered it; no account is involved.
			if m.privateUserID != 0 || group {
				continue
			}
		case "":
			if m.privateUserID != 0 || !group && (m.Document != nil || legacyPrivateNotice.MatchString(m.Text)) {
				continue
			}
		default:
			continue
		}
		enc, err := s.Seal(m.privateUserID, address)
		if err != nil {
			return err
		}
		var name, mime string
		var data []byte
		if m.Document != nil {
			name, mime, data = m.Document.FileName, m.Document.Mime, m.Document.Data
		}
		if m.privateUserID != 0 {
			// The certificate lookup or reminder calculation may have completed after
			// unlinking. Acquire the exact binding before accepting this delivery.
			_, err = tx.Exec(ctx, `insert into wa_outbox(chat_enc,body,doc_name,doc_mime,doc_data,delivery_kind,private_user_id,private_chat_hash,certificate_link_generation)
				select $1,$2,$3,$4,$5,$6,l.user_id,l.chat_hash,nullif($9,'')::uuid from wa_links l join users u on u.id=l.user_id
				where l.user_id=$7 and l.chat_hash=$8 and u.deleted_at is null and u.consent_at is not null
				and not exists(select 1 from user_blocks b where b.user_id=l.user_id)
				and ($6 <> 'reminder' or l.remind_lessons)
				and ($6 <> 'certificate' or exists(select 1 from platonus_links p
					where p.user_id=l.user_id and p.link_generation=nullif($9,'')::uuid))
				for key share of l`,
				enc, clipRunes(m.Text, 4000), name, mime, data, m.privateKind, m.privateUserID,
				s.Hash("chat", address), m.certificateLinkGeneration)
		} else {
			kind := "general"
			if m.privateKind == "work" {
				kind = "work"
			}
			_, err = tx.Exec(ctx, `insert into wa_outbox(chat_enc,body,doc_name,doc_mime,doc_data,delivery_kind)
				values ($1,$2,$3,$4,$5,$6)`, enc, clipRunes(m.Text, 4000), name, mime, data, kind)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// deliverable hands out what is due (new, or unacknowledged for RetryAfter); each call counts a try.
func deliverable(ctx context.Context, s Settings) []OutMsg {
	if len(s.Key) != 32 {
		return nil
	}
	var out []OutMsg
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `delete from wa_outbox where id in (select id from wa_outbox o
			where tries >= $1 or created_at <= now() - interval '24 hours' or
				(delivery_kind in ('login_code','link_code') and created_at <= now() - interval '5 minutes') or
				(delivery_kind = 'certificate' and not exists(select 1 from platonus_links p
					where p.user_id=o.private_user_id and p.link_generation=o.certificate_link_generation))
			order by created_at limit 256 for update skip locked)`, MaxTries); err != nil {
			return err
		}
		// All rows enqueued in one transaction share created_at, and RETURNING has no
		// order guarantee. Explicitly retain the producer's sequence in the response.
		r, err := tx.Query(ctx, `with claimed as (
			update wa_outbox set tries = tries + 1, next_at = now() + $1::interval where id in
			(select o.id from wa_outbox o
			 left join wa_agent_jobs j on j.id=o.agent_job_id
			 left join wa_links l on l.user_id=coalesce(o.private_user_id,j.user_id)
			 left join users u on u.id=l.user_id
			 where o.next_at <= now()
			   and o.tries < $3 and o.created_at > clock_timestamp() - interval '24 hours'
			   and (o.agent_job_id is null or (j.expires_at>clock_timestamp() and j.status in ('completed','failed')
			        and not exists(select 1 from wa_outbox prev where prev.agent_job_id=o.agent_job_id
			            and prev.delivery_seq<o.delivery_seq)))
			   and (coalesce(o.private_user_id,j.user_id) is null or
			        ($2 and u.consent_at is not null and u.deleted_at is null
			         and not exists(select 1 from user_blocks b where b.user_id=u.id)))
			   and (o.private_user_id is null or o.private_chat_hash=l.chat_hash)
			   and (o.delivery_kind <> 'reminder' or l.remind_lessons)
			   and (o.delivery_kind not in ('login_code','link_code') or o.created_at > clock_timestamp() - interval '5 minutes')
			   and (o.delivery_kind <> 'certificate' or exists(select 1 from platonus_links p
			        where p.user_id=o.private_user_id and p.link_generation=o.certificate_link_generation for share of p))
			 order by o.created_at,o.delivery_seq limit 30 for update of o skip locked)
			returning *)
			select id::text, chat_enc, body, doc_name, doc_mime, doc_data,
			  coalesce(agent_job_id::text,''), coalesce(agent_body_enc,''), delivery_kind,
			  coalesce(private_user_id,0),private_chat_hash from claimed order by created_at,delivery_seq`, RetryAfter.String(), features.Enabled("whatsapp_private"), MaxTries)
		if err != nil {
			return err
		}
		var quarantine []string
		for r.Next() {
			var id, enc, body, name, mime, jobID, agentBody, kind string
			var privateUID int64
			var data, hash []byte
			if err := r.Scan(&id, &enc, &body, &name, &mime, &data, &jobID, &agentBody, &kind, &privateUID, &hash); err != nil {
				return err
			}
			chat, err := s.Open(privateUID, enc)
			if err != nil {
				continue
			}
			chat = NormalizeChat(chat)
			if chat == "" {
				continue
			}
			if jobID != "" {
				body, err = openAgentOutboxText(s, jobID, chat, agentBody)
				if err != nil {
					continue
				}
			} else if privateUID != 0 {
				if !hmac.Equal(hash, s.Hash("chat", chat)) {
					continue
				}
				if kind == "login_code" || kind == "link_code" { // the code text is sealed at rest
					if body, err = s.Open(privateUID, body); err != nil {
						continue
					}
				}
			} else if kind == "legacy" && !strings.HasSuffix(chat, "@g.us") &&
				(name != "" || mime != "" || len(data) > 0 || legacyPrivateNotice.MatchString(body)) {
				// Old personal notices and private documents have no verifiable owner.
				quarantine = append(quarantine, id)
				continue
			}
			m := OutMsg{ID: id, Chat: chat, Text: body}
			if name != "" {
				m.Document = &Document{FileName: name, Mime: mime, Data: data}
			}
			out = append(out, m)
		}
		if err := r.Err(); err != nil {
			return err
		}
		if len(quarantine) > 0 {
			_, err := tx.Exec(ctx, `delete from wa_outbox where id=any($1::uuid[])`, quarantine)
			return err
		}
		return nil
	})
	if err != nil {
		log.Printf("wabot: outbox poll unavailable")
		return nil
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
