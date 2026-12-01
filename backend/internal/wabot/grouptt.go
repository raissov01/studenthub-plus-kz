package wabot

// «Сива, кестені жазып тұр 06-057-25-02»: a WhatsApp group asks the bot to post its official KATU timetable (public
// university data). Only a group admin turns it on, changes or stops it; the bot confirms the group it found.
// What it posts — the group's own opt-in, the only messages the bot ever sends to a group unprompted:
//   - 07:30 Asia/Almaty (plus 0–90 s per group) on a study day: today's classes (time, room, teacher, subgroup tags);
//   - Sunday 20:00: tomorrow's classes;
//   - optional «сабақ 10 минуттан кейін» reminders (off by default; «Сива, еске сал қос / өшір»).
// Days off (public holidays, data/kz-holidays.json) and days without classes are skipped; «кесте өзгерді» when the
// official timetable changed since the last digest. At most WA_GROUP_PROACTIVE_DAILY (2) digests per group per day;
// reminders are capped by the day's classes. Removed from the group (POST /api/internal/wa/gone) = turned off.

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"log"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

// TTGroup is one official KATU timetable group.
type TTGroup struct {
	ID      int64
	Code    string
	Version int
}

// GroupDay is the official group's classes of a date (all subgroups, tagged) and whether it is a day off (server glue:
// groups.Day over the group's entries and one-day changes, lessonremind.Holiday).
var GroupDay func(ctx context.Context, ttGroupID int64, day time.Time) ([]Class, bool, error)

// Group timetable commands.
const (
	gtNone = iota
	gtEnable
	gtDisable
	gtStatus
	gtRemindOn
	gtRemindOff
	gtHelp
)

var (
	reGTEnable  = regexp.MustCompile(`(?i)(кесте\S*\s+(жазып|жіберіп|салып|еске\s+сал\S*|тастап)\s*(тұр|отыр|тур)?|кестені?\s+қос|кесте\s+қос|(пиши|присылай|кидай|отправляй|публикуй|напоминай)\S*\s+.{0,12}расписани|(post|send|keep)\s+(the\s+|our\s+)?timetable)`)
	reGTDisable = regexp.MustCompile(`(?i)(кесте\S*\s+(тоқтат|токтат|жазба|жіберме)|(останови|прекрати|перестань|не\s+присылай|выключи)\S*\s+.{0,20}расписани|stop\s+(the\s+)?timetable)`)
	reGTStatus  = regexp.MustCompile(`(?i)(кесте\s+баптау|кесте\s+күйі|настройк\S*\s+расписани|timetable\s+settings|timetable\s+status)`)
	reGTRemind  = regexp.MustCompile(`(?i)(еске\s+сал\S*|напомина\S*|reminders?)\s+(қос|косу|қосу|өшір|ошир|вкл\S*|выкл\S*|on|off)`)
	reGTCode    = regexp.MustCompile(`(\d{2})[-\s.]?(\d{3})[-\s.]?(\d{2})[-\s.]?(\d{2})(?:\s+([a-zа-яәіңғүұқөһ]{1,2}))?(?:$|[^\p{L}\d])`)
)

// ParseGroupCmd reads a group timetable command and the group code in it.
func ParseGroupCmd(q string) (cmd int, code string) {
	t := Normalize(q)
	if m := reGTCode.FindStringSubmatch(strings.ToLower(t)); m != nil {
		code = m[1] + "-" + m[2] + "-" + m[3] + "-" + m[4]
		if m[5] != "" {
			code += " " + m[5]
		}
	}
	if publicExamSchedule(t) {
		return gtNone, code
	}
	// The per-lesson reminder toggle «еске сал қос/өшір» has no group code;
	// enabling the daily timetable uses its own explicit command verbs.
	if scheduleHelpQuestion(t) {
		return gtHelp, code
	}
	hasCode := code != ""
	remindToggle := reGTRemind.MatchString(t) && !hasCode
	switch {
	case reGTDisable.MatchString(t):
		return gtDisable, code
	case remindToggle:
		m := reGTRemind.FindStringSubmatch(t)
		w := strings.ToLower(m[2])
		if strings.HasPrefix(w, "өш") || strings.HasPrefix(w, "ош") || strings.HasPrefix(w, "вык") || w == "off" {
			return gtRemindOff, code
		}
		return gtRemindOn, code
	case reGTEnable.MatchString(t):
		if fuzzyScheduleCommand(t) == gtHelp {
			return gtHelp, code
		}
		return gtEnable, code
	case reGTStatus.MatchString(t):
		return gtStatus, code
	}
	return fuzzyScheduleCommand(t), code
}

// findTTGroups: the official groups of a code («06-057-25-02», optionally with the language / letter suffix);
// near ones (one digit off, same institute) as suggestions when nothing matches.
func findTTGroups(ctx context.Context, code string) (exact []TTGroup, near []string, err error) {
	base, suffix, _ := strings.Cut(code, " ")
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select group_id, code, version from katu_tt_groups where base_code = $1 and not stale order by code limit 10`, base)
		if err != nil {
			return err
		}
		exact, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (TTGroup, error) {
			var g TTGroup
			return g, r.Scan(&g.ID, &g.Code, &g.Version)
		})
		if err != nil || len(exact) > 0 {
			return err
		}
		rows, err = tx.Query(ctx, `select distinct base_code from katu_tt_groups where base_code like $1 and not stale limit 2000`, base[:2]+"-%")
		if err != nil {
			return err
		}
		codes, err := pgx.CollectRows(rows, pgx.RowTo[string])
		for _, c := range codes {
			if digitDistance(c, base) == 1 && len(near) < 3 {
				near = append(near, c)
			}
		}
		return err
	})
	if suffix != "" && len(exact) > 1 {
		var keep []TTGroup
		for _, g := range exact {
			if strings.EqualFold(g.Code, base+" "+suffix) {
				keep = append(keep, g)
			}
		}
		if len(keep) > 0 {
			exact = keep
		}
	}
	return exact, near, err
}

func digitDistance(a, b string) int {
	if len(a) != len(b) {
		return 99
	}
	n := 0
	for i := range a {
		if a[i] != b[i] {
			n++
		}
	}
	return n
}

type gtRow struct {
	hash, code, status, lang string
	ttID                     int64
	reminders                bool
}

func loadGT(ctx context.Context, hash string) (*gtRow, error) {
	var r gtRow
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select group_hash, code, status, lang, tt_group_id, reminders from wa_group_timetable where group_hash = $1`, hash).
			Scan(&r.hash, &r.code, &r.status, &r.lang, &r.ttID, &r.reminders)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func gtExec(ctx context.Context, q string, args ...any) error {
	return db.Tx(ctx, func(tx pgx.Tx) error { _, err := tx.Exec(ctx, q, args...); return err })
}

// groupTimetableCmd handles the commands; ok false = not a timetable command (the normal answer path continues).
func groupTimetableCmd(ctx context.Context, s Settings, in Incoming, q, lang string) (string, bool) {
	cmd, code := ParseGroupCmd(q)
	return groupTimetableRun(ctx, s, in, q, lang, cmd, code)
}

// groupTimetableRun executes an already parsed group timetable command (the agent's group_timetable tool passes the
// command itself). cmd gtNone with a bare yes/no in q confirms or declines the pending group.
func groupTimetableRun(ctx context.Context, s Settings, in Incoming, q, lang string, cmd int, code string) (string, bool) {
	hash := s.HashHex("chat", in.Chat)
	if cmd == gtNone {
		if !IsYes(q) && !IsNo(q) {
			return "", false
		}
		row, err := loadGT(ctx, hash)
		if err != nil || row == nil || row.status != "pending" {
			return "", false // a bare «иә» with nothing to confirm: the usual path
		}
		if !in.SenderAdmin {
			return notAdmin(lang), true
		}
		if IsNo(q) {
			_ = gtExec(ctx, `delete from wa_group_timetable where group_hash = $1`, hash)
			return tr(lang, "Жарайды, қоспадым.", "Хорошо, не включаю.", "Okay, not turned on."), true
		}
		if err := gtExec(ctx, `update wa_group_timetable set status = 'active', updated_at = now() where group_hash = $1`, hash); err != nil {
			log.Printf("wabot: group timetable confirm: %v", err)
			return gtError(lang), true
		}
		return tr(lang, fmt.Sprintf("Дайын: %s кестесін оқу күндері 07:30-да, жексенбіде 20:00-де ертеңгісін жазамын. Сабақ алдында еске салу: «Сива, еске сал қос». Тоқтату: «Сива, кестені тоқтат».", row.code),
			fmt.Sprintf("Готово: расписание %s — в учебные дни в 07:30, в воскресенье в 20:00 на завтра. Напоминания перед парой: «Сива, напоминания вкл». Остановить: «Сива, останови расписание».", row.code),
			fmt.Sprintf("Done: %s timetable at 07:30 on study days, Sunday 20:00 for tomorrow. Reminders before classes: «Siva, reminders on». Stop: «Siva, stop timetable».", row.code)), true
	}
	if ok, _ := allow(ctx, "wa:gtcmd:"+hash, 20, time.Hour); !ok {
		return gtError(lang), true
	}
	if cmd == gtHelp {
		if code == "" {
			code = "06-057-25-02"
		}
		return tr(lang, "Кестені топ әкімшісі қосады. Осы топта «Сива, расписание қос "+code+"» деп жазыңыз. Топ кодын растауды сұрасам, «Сива, иә» деңіз. Кесте оқу күндері 07:30-да келеді. Сабақ алдында еске салу: «Сива, еске сал қос».",
			"Расписание включает админ группы: напишите здесь «Сива, включи расписание "+code+"», затем подтвердите «Сива, да». Расписание приходит в учебные дни в 07:30. Перед парой: «Сива, напоминания вкл».",
			"A group admin can enable the timetable: write «Siva, enable timetable "+code+"» here, then confirm «Siva, yes». It arrives at 07:30 on study days. Class reminders: «Siva, reminders on»."), true
	}
	if cmd == gtStatus {
		row, err := loadGT(ctx, hash)
		if err != nil {
			return gtError(lang), true
		}
		if row == nil {
			return tr(lang, "Бұл топта кесте қосылмаған. Әкімші: «Сива, кестені жазып тұр 06-057-25-02».",
				"В этой группе расписание не включено. Админ: «Сива, пиши расписание 06-057-25-02».",
				"No timetable in this group. An admin: «Siva, post timetable 06-057-25-02»."), true
		}
		rem := tr(lang, "өшірулі", "выкл", "off")
		if row.reminders {
			rem = tr(lang, "қосулы", "вкл", "on")
		}
		st := tr(lang, "қосулы", "включено", "on")
		if row.status == "pending" {
			st = tr(lang, "растау күтілуде", "ждёт подтверждения", "waiting for confirmation")
		}
		return tr(lang, fmt.Sprintf("Кесте: %s (%s). Таңертеңгі 07:30, жексенбі 20:00. Сабақ алдында еске салу: %s.", row.code, st, rem),
			fmt.Sprintf("Расписание: %s (%s). Утром 07:30, в воскресенье 20:00. Напоминания перед парой: %s.", row.code, st, rem),
			fmt.Sprintf("Timetable: %s (%s). Mornings 07:30, Sunday 20:00. Reminders before classes: %s.", row.code, st, rem)), true
	}
	if !in.SenderAdmin {
		return notAdmin(lang), true
	}
	switch cmd {
	case gtDisable:
		_ = gtExec(ctx, `delete from wa_group_timetable where group_hash = $1`, hash)
		return tr(lang, "Кесте жазу тоқтатылды.", "Расписание больше не публикуется.", "The timetable is off."), true
	case gtRemindOn, gtRemindOff:
		row, err := loadGT(ctx, hash)
		if err != nil || row == nil || row.status != "active" {
			return tr(lang, "Алдымен кестені қосыңыз: «Сива, кестені жазып тұр <топ>».", "Сначала включите расписание: «Сива, пиши расписание <группа>».", "Turn the timetable on first: «Siva, post timetable <group>»."), true
		}
		on := cmd == gtRemindOn
		_ = gtExec(ctx, `update wa_group_timetable set reminders = $2, updated_at = now() where group_hash = $1`, hash, on)
		if on {
			return tr(lang, "Әр сабақтан 10 минут бұрын еске саламын.", "Буду напоминать за 10 минут до пары.", "I'll remind 10 minutes before each class."), true
		}
		return tr(lang, "Сабақ алдындағы еске салу өшірілді.", "Напоминания перед парой выключены.", "Reminders before classes are off."), true
	}
	// enable
	if code == "" {
		return tr(lang, "Топ кодын жазыңыз: «Сива, кестені жазып тұр 06-057-25-02».", "Напишите код группы: «Сива, пиши расписание 06-057-25-02».", "Send the group code: «Siva, post timetable 06-057-25-02»."), true
	}
	exact, near, err := findTTGroups(ctx, code)
	if err != nil {
		log.Printf("wabot: group timetable find: %v", err)
		return tr(lang, "Қате шықты, кейінірек қайталаңыз.", "Ошибка, повторите позже.", "Something went wrong, try again later."), true
	}
	switch {
	case len(exact) == 0 && len(near) > 0:
		return tr(lang, code+" тобын таппадым. Мүмкін: ", "Группу "+code+" не нашёл. Возможно: ", "Could not find group "+code+". Maybe: ") + strings.Join(near, ", "), true
	case len(exact) == 0:
		return tr(lang, code+" тобын ресми ҚАТУ кестесінен таппадым. Топ кодын тексеріңіз.", "Группу "+code+" не нашёл в официальном расписании КАТУ. Проверьте код группы.", "Could not find group "+code+" in the official KATU timetable. Check the group code."), true
	case len(exact) > 1:
		var codes []string
		for _, g := range exact {
			codes = append(codes, g.Code)
		}
		return tr(lang, "Бірнешеуі бар, нақтылаңыз: ", "Их несколько, уточните: ", "There are several, pick one: ") + strings.Join(codes, ", "), true
	}
	g := exact[0]
	enc, err := s.Seal(0, NormalizeChat(in.Chat))
	if err != nil {
		return gtError(lang), true
	}
	err = gtExec(ctx, `insert into wa_group_timetable (group_hash, chat_enc, tt_group_id, code, status, lang, enabled_by, last_version)
		values ($1, $2, $3, $4, 'pending', $5, $6, $7)
		on conflict (group_hash) do update set chat_enc = excluded.chat_enc, tt_group_id = excluded.tt_group_id, code = excluded.code,
			status = 'pending', lang = excluded.lang, enabled_by = excluded.enabled_by, last_version = excluded.last_version, updated_at = now()`,
		hash, enc, g.ID, g.Code, lang, s.HashHex("sender", in.Sender), g.Version)
	if err != nil {
		log.Printf("wabot: group timetable save: %v", err)
		return tr(lang, "Қате шықты, кейінірек қайталаңыз.", "Ошибка, повторите позже.", "Something went wrong, try again later."), true
	}
	return tr(lang, fmt.Sprintf("%s тобы, дұрыс па? *Сива, иә* / *Сива, жоқ*", g.Code), fmt.Sprintf("Группа %s, верно? *Сива, да* / *Сива, нет*", g.Code), fmt.Sprintf("Group %s, right? *Siva, yes* / *Siva, no*", g.Code)), true
}

func gtError(lang string) string {
	return tr(lang, "Қате шықты, кейінірек қайталаңыз.", "Ошибка, повторите позже.", "Something went wrong, try again later.")
}

func notAdmin(lang string) string {
	return tr(lang, "Кестені тек топ әкімшісі қосып-өшіре алады.", "Расписание может включать и выключать только админ группы.", "Only a group admin can change the timetable.")
}

// GroupGone clears context and turns the timetable off when the bot is removed or cannot post.
func GroupGone(ctx context.Context, s Settings, chat string) error {
	group := NormalizeChat(chat)
	if err := groupContexts.forget(ctx, s, group); err != nil {
		return err
	}
	hash := s.HashHex("chat", group)
	return db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `delete from wa_outbox where id = (select outbox_id from wa_group_welcomes where group_hash=$1)`, hash); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `delete from wa_group_timetable where group_hash=$1`, hash)
		return err
	})
}

// ---------- the outbox side ----------

func proactiveDaily() int { return max(1, config.Int("WA_GROUP_PROACTIVE_DAILY", 2)) }

// jitter spreads the groups' 07:30 over 0–90 s (stable per group and day).
func jitter(hash string, day time.Time) time.Duration {
	h := fnv.New32a()
	h.Write([]byte(hash + day.Format("2006-01-02")))
	return time.Duration(h.Sum32()%91) * time.Second
}

type gtActive struct {
	gtRow
	enc                    string
	lastDigest, lastSunday *time.Time
	sentOn                 *time.Time
	sentCount              int
	lastVersion            *int
	version                int
}

// GroupDigest is the post: the header, «кесте өзгерді», the classes, the link.
func GroupDigest(lang, code string, day time.Time, tomorrow bool, classes []Class, changed bool) string {
	head := tr(lang, "Бүгін", "Сегодня", "Today")
	if tomorrow {
		head = tr(lang, "Ертең", "Завтра", "Tomorrow")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "*%s · %s, %s %s*", code, head, day.Format("02.01"), weekdays[li(lang)][day.Weekday()])
	if changed {
		b.WriteString("\n" + tr(lang, "⚠️ Кесте өзгерді.", "⚠️ Расписание изменилось.", "⚠️ The timetable changed."))
	}
	for _, c := range classes {
		line := c.Starts
		if c.Ends != "" {
			line += "–" + c.Ends
		}
		line += " " + c.Subject
		if c.Room != "" {
			line += " · " + c.Room
		}
		if c.Teacher != "" {
			line += " · " + c.Teacher
		}
		switch {
		case c.Cancelled:
			line = "~" + line + "~ " + tr(lang, "(болмайды)", "(отменена)", "(cancelled)")
		case c.Changed:
			line += " " + tr(lang, "(өзгерді)", "(изменена)", "(changed)")
		}
		b.WriteString("\n" + line)
	}
	b.WriteString("\n\n" + tr(lang, "Толық кесте: ", "Полное расписание: ", "Full timetable: ") + config.SiteURL() + "/timetable")
	return clipRunes(b.String(), MaxReply)
}

// sameDate: a scanned date column (UTC midnight) against an Almaty date.
func sameDate(p *time.Time, d time.Time) bool {
	return p != nil && p.UTC().Format("2006-01-02") == d.Format("2006-01-02")
}

// groupOutbox: the digests and reminders due now for every active group.
func groupOutbox(ctx context.Context, s Settings) []OutMsg {
	if GroupDay == nil {
		return nil
	}
	var rows []gtActive
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		r, err := tx.Query(ctx, `select w.group_hash, w.code, w.status, w.lang, w.tt_group_id, w.reminders, w.chat_enc, w.last_digest, w.last_sunday,
				w.sent_on, w.sent_count, w.last_version, coalesce(k.version, 0)
			from wa_group_timetable w left join katu_tt_groups k on k.group_id = w.tt_group_id
			where w.status = 'active' order by w.group_hash limit 2000`)
		if err != nil {
			return err
		}
		rows, err = pgx.CollectRows(r, func(c pgx.CollectableRow) (gtActive, error) {
			var g gtActive
			return g, c.Scan(&g.hash, &g.code, &g.status, &g.lang, &g.ttID, &g.reminders, &g.enc, &g.lastDigest, &g.lastSunday,
				&g.sentOn, &g.sentCount, &g.lastVersion, &g.version)
		})
		return err
	})
	if err != nil {
		log.Printf("wabot: group outbox: %v", err)
		return nil
	}
	now := Now().In(almaty)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, almaty)
	dayStr := today.Format("2006-01-02") // dates go to Postgres as text: a time.Time would be shifted to UTC (the day before)
	var out []OutMsg
	for _, g := range rows {
		chat, err := s.Open(0, g.enc)
		if err != nil {
			continue
		}
		sent := g.sentCount
		if !sameDate(g.sentOn, today) {
			sent = 0
		}
		// the morning digest (Monday–Saturday) and Sunday's «tomorrow»
		var target time.Time
		kind := ""
		switch {
		case now.Weekday() != time.Sunday && !sameDate(g.lastDigest, today) && !now.Before(today.Add(7*time.Hour+30*time.Minute+jitter(g.hash, today))) && now.Hour() < 12:
			kind, target = "digest", today
		case now.Weekday() == time.Sunday && !sameDate(g.lastSunday, today) && !now.Before(today.Add(20*time.Hour+jitter(g.hash, today))) && now.Hour() < 23:
			kind, target = "sunday", today.AddDate(0, 0, 1)
		}
		if kind != "" {
			col := map[string]string{"digest": "last_digest", "sunday": "last_sunday"}[kind]
			classes, holiday, err := GroupDay(ctx, g.ttID, target)
			switch {
			case err != nil:
				log.Printf("wabot: group day %s: %v", g.hash, err)
			case holiday || len(classes) == 0 || sent >= proactiveDaily():
				_ = gtExec(ctx, `update wa_group_timetable set `+col+` = $2::date where group_hash = $1`, g.hash, dayStr)
			default:
				// claim the slot first (one outbox call posts it once), then count it
				var claimed bool
				_ = db.Tx(ctx, func(tx pgx.Tx) error {
					t, err := tx.Exec(ctx, `update wa_group_timetable set `+col+` = $2::date,
						sent_count = case when sent_on = $2::date then sent_count + 1 else 1 end, sent_on = $2::date, last_version = $3
						where group_hash = $1 and status = 'active' and (`+col+` is null or `+col+` <> $2::date)`, g.hash, dayStr, g.version)
					claimed = err == nil && t.RowsAffected() == 1
					return err
				})
				if claimed {
					changed := g.lastVersion != nil && *g.lastVersion != g.version && g.version > 0
					out = append(out, OutMsg{Chat: chat, Text: GroupDigest(g.lang, g.code, target, kind == "sunday", classes, changed)})
				}
			}
		}
		if !g.reminders {
			continue
		}
		classes, holiday, err := GroupDay(ctx, g.ttID, today)
		if err != nil || holiday {
			continue
		}
		for _, c := range classes {
			if c.Cancelled {
				continue
			}
			at, err := time.ParseInLocation("2006-01-02 15:04", today.Format("2006-01-02")+" "+c.Starts, almaty)
			if err != nil || now.Before(at.Add(-10*time.Minute)) || !now.Before(at) {
				continue
			}
			var claimed bool
			_ = db.Tx(ctx, func(tx pgx.Tx) error {
				t, err := tx.Exec(ctx, `insert into wa_group_remind_sends (group_hash, on_date, starts) values ($1, $2::date, $3::time) on conflict do nothing`, g.hash, dayStr, c.Starts)
				claimed = err == nil && t.RowsAffected() == 1
				return err
			})
			if !claimed {
				continue
			}
			left := max(1, int(at.Sub(now).Minutes()+0.999))
			body := c.Subject
			if c.Room != "" {
				body += ", " + c.Room
			}
			out = append(out, OutMsg{Chat: chat, Text: tr(g.lang, fmt.Sprintf("Сабақ %d минуттан кейін басталады: %s", left, body),
				fmt.Sprintf("Пара через %d мин: %s", left, body), fmt.Sprintf("Class in %d min: %s", left, body))})
		}
	}
	_ = gtExec(ctx, `delete from wa_group_remind_sends where on_date < $1::date - 7`, dayStr)
	return out
}
