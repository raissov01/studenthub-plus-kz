package katutt

// Change alerts after a re-import: only to students who follow the changed official group (chosen in the picker,
// or «my Platonus group» matching its code) AND turned its alerts on (katu_tt_follow.notify, off by default: the
// opt-in rule). Delivery goes through notify (category «groups»: the student's switch, quiet hours, the daily
// budget, the inbox); the key names the group's version, so a retried run is one message.

import (
	"context"
	"fmt"
	"html"
	"log"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/groups"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/notify"
)

// Send delivers one alert (tests replace it).
var Send = func(ctx context.Context, userID int64, text string, opts notify.Opts) error {
	_, err := notify.Send(ctx, userID, notify.CatGroups, text, opts)
	return err
}

// Link is where an alert opens: the timetable screen.
const alertLink = "/timetable"

type rcpt struct {
	id   int64
	lang string
}

// recipients of one changed group: an explicit follow, or «my Platonus group» (group_id null) when the student's
// study_group, whitespace removed like groups.PlatonusCode, is this group's code exactly.
func recipients(ctx context.Context, c change) ([]rcpt, error) {
	var list []rcpt
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select f.user_id, u.lang from katu_tt_follow f join users u on u.id = f.user_id
			where f.notify and not f.hidden and u.deleted_at is null
			  and (f.group_id = $1 or (f.group_id is null and $2 = $3 and upper(regexp_replace(coalesce(u.study_group, ''), '\s', '', 'g')) = $3))
			order by f.user_id`, c.groupID, c.code, c.baseCode)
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
	return list, err
}

func toEntry(l Lesson) groups.Entry {
	return groups.Entry{Weekday: l.Weekday, Starts: l.Starts, Ends: l.Ends, Subject: l.Subject, Room: l.Room, Teacher: l.Teacher, Kind: l.Kind, Parity: l.Parity, Subgroup: l.Subgroup}
}

func tr(lang, kk, ru string) string {
	if lang == "ru" {
		return ru
	}
	return kk
}

// changeText: «<b>06-057-26-01: ресми кесте өзгерді</b>» and up to four lines of what changed.
func changeText(lang string, c change) string {
	var b strings.Builder
	b.WriteString("<b>" + html.EscapeString(c.code) + ": " + tr(lang, "ресми сабақ кестесі өзгерді", "официальное расписание изменилось") + "</b>")
	for i, l := range c.lines {
		if i == 4 {
			b.WriteString("\n" + fmt.Sprintf(tr(lang, "…және тағы %d өзгеріс", "…и ещё изменений: %d"), len(c.lines)-4))
			break
		}
		switch l.op {
		case "add":
			b.WriteString("\n+ " + html.EscapeString(groups.EntryLine(lang, toEntry(l.after))))
		case "del":
			b.WriteString("\n− " + html.EscapeString(groups.EntryLine(lang, toEntry(l.before))))
		default:
			b.WriteString("\n" + html.EscapeString(groups.EntryLine(lang, toEntry(l.before))) + " → " + html.EscapeString(groups.EntryLine(lang, toEntry(l.after))))
		}
	}
	return b.String()
}

// notifyChanges sends the alerts of a run's changes; it returns how many were handed to notify.
func notifyChanges(ctx context.Context, changes []change) int {
	n := 0
	for _, c := range changes {
		list, err := recipients(ctx, c)
		if err != nil {
			log.Printf("katutt: recipients of %s: %v", c.code, err)
			continue
		}
		texts := map[string]string{}
		for _, r := range list {
			lang := "kk"
			if r.lang == "ru" {
				lang = "ru"
			}
			if _, ok := texts[lang]; !ok {
				texts[lang] = changeText(lang, c)
			}
			if err := Send(ctx, r.id, texts[lang], notify.Opts{Key: fmt.Sprintf("katu:%d:v%d", c.groupID, c.version), Link: alertLink}); err != nil {
				log.Printf("katutt: alert %s to %d: %v", c.code, r.id, err)
				continue
			}
			n++
		}
	}
	return n
}
