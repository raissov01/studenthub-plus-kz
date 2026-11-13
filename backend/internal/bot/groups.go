package bot

// Study groups (internal/groups, wired in internal/server/glue_groups.go): /today lists the
// student's classes from their group timetable, /start group_<code> joins a group.

import (
	"context"
	"html"
	"net/url"
	"regexp"
	"time"
)

var (
	// GroupToday renders /today; ok is false when the student is in no group. Nil = feature not wired.
	GroupToday func(ctx context.Context, userID int64, lang string, now time.Time) (text string, ok bool, err error)
	// GroupJoin adds the student to the group with this code and returns the group's name.
	GroupJoin func(ctx context.Context, userID int64, code string) (name string, err error)
)

var groupStartRe = regexp.MustCompile(`^group_([A-Za-z0-9]{8})$`)

func (s *session) tr(kk, ru string) string {
	if s.lang() == "ru" {
		return ru
	}
	return kk
}

func (s *session) groupButton(query string) [][]Button {
	return [][]Button{{{Text: s.tr("Менің тобым", "Моя группа"), URL: s.b.Cfg.SiteURL + "/group" + query}}}
}

func (s *session) sendToday(ctx context.Context) error {
	if GroupToday == nil {
		return s.send(ctx, s.L().Help, s.siteButton(s.lang()))
	}
	text, ok, err := GroupToday(ctx, s.user.ID, s.lang(), s.b.now())
	if err != nil {
		return err
	}
	if !ok {
		return s.send(ctx, s.tr("Сіз әлі ешбір топқа қосылмағансыз. Старостадан топ кодын не сілтемесін сұраңыз.",
			"Вы ещё не состоите в группе. Попросите у старосты код или ссылку группы."), s.groupButton(""))
	}
	return s.send(ctx, text, [][]Button{{{Text: s.tr("Кестені ашу", "Открыть расписание"), URL: s.b.Cfg.SiteURL + "/timetable"}}})
}

// startGroup: a consented account joins right here; otherwise the site opens with the code filled in.
func (s *session) startGroup(ctx context.Context, code string) error {
	if GroupJoin == nil || !s.user.ConsentAt.Valid {
		return s.send(ctx, s.tr("Топқа қосылу үшін сайтты ашыңыз.", "Чтобы вступить в группу, откройте сайт."), s.groupButton("?join="+url.QueryEscape(code)))
	}
	name, err := GroupJoin(ctx, s.user.ID, code)
	if err != nil {
		return s.send(ctx, s.tr("Топқа қосылу мүмкін болмады: код қате не топ толы. Кодты старостадан тексеріңіз.",
			"Не удалось вступить в группу: неверный код или группа заполнена. Уточните код у старосты."), s.groupButton("?join="+url.QueryEscape(code)))
	}
	return s.send(ctx, s.tr("Сіз «"+html.EscapeString(name)+"» тобына қосылдыңыз. Бүгінгі сабақтар: /today",
		"Вы вступили в группу «"+html.EscapeString(name)+"». Пары на сегодня: /today"), s.groupButton(""))
}
