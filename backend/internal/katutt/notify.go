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
	"github.com/raissov01/studenthub-plus-kz/backend/internal/subgroup"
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

// linesFor keeps the change lines that matter to one follower: a class of the other subgroup, by the follower's choice
// (groups.LoadSubgroupChoice + Choice.Show, the same rule as the timetable), is dropped. Without a choice, or when
// it cannot be read, every line stays.
func linesFor(ctx context.Context, c change, uid int64) []diffLine {
	var ch subgroup.Choice
	err := db.WithUser(ctx, uid, func(tx pgx.Tx) error {
		var e error
		ch, e = groups.LoadSubgroupChoice(ctx, tx, c.groupID)
		return e
	})
	if err != nil {
		log.Printf("katutt: subgroup choice of %d: %v", uid, err)
		return c.lines
	}
	if ch.All == "" && len(ch.Subjects) == 0 {
		return c.lines
	}
	shows := func(l Lesson) bool { show, _ := ch.Show(l.Subject, l.Subgroup); return show }
	var out []diffLine
	for _, l := range c.lines {
		switch l.op {
		case "add":
			if shows(l.after) {
				out = append(out, l)
			}
		case "del":
			if shows(l.before) {
				out = append(out, l)
			}
		default:
			if shows(l.before) || shows(l.after) {
				out = append(out, l)
			}
		}
	}
	return out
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
		for _, r := range list {
			lang := "kk"
			if r.lang == "ru" {
				lang = "ru"
			}
			// only the lines that concern the student's own subgroup (a Б-only change does not alert an А student)
			rc := c
			if rc.lines = linesFor(ctx, c, r.id); len(rc.lines) == 0 {
				continue
			}
			if err := Send(ctx, r.id, changeText(lang, rc), notify.Opts{Key: fmt.Sprintf("katu:%d:v%d", c.groupID, c.version), Link: alertLink}); err != nil {
				log.Printf("katutt: alert %s to %d: %v", c.code, r.id, err)
				continue
			}
			n++
		}
	}
	return n
}
