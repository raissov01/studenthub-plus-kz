package wabot

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
)

type GradeChange struct {
	Subject, Kind, Column, Old, New string
	At                              time.Time
}
type GradeHistorySummary struct {
	Since   time.Time
	Entries []GradeChange
}

var gradeDate = regexp.MustCompile(`\b(?:\d{4}-\d{2}-\d{2}|(?:0?[1-9]|[12][0-9]|3[01])[./](?:0?[1-9]|1[0-2])(?:[./]\d{4})?)\b`)
var gradeDayWords = regexp.MustCompile(`(?i)бүгін|бугин|сегодня|today|кеше|вчера|yesterday|күндік|кундик|за день|daily|жаңа|жана|новы|new`)

func requestedGradeDay(q string) (time.Time, bool) {
	q = strings.ToLower(Normalize(q))
	now := Now().In(almaty)
	if raw := gradeDate.FindString(q); raw != "" {
		raw = strings.ReplaceAll(raw, "/", ".")
		format := "2006-01-02"
		if strings.Contains(raw, ".") {
			format = "2.1.2006"
			if strings.Count(raw, ".") == 1 {
				raw += "." + strconv.Itoa(now.Year())
			}
		}
		day, err := time.ParseInLocation(format, raw, almaty)
		if err != nil {
			return time.Time{}, true
		}
		return day, true
	}
	if !gradeDayWords.MatchString(q) {
		return time.Time{}, false
	}
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, almaty)
	if strings.Contains(q, "кеше") || strings.Contains(q, "вчера") || strings.Contains(q, "yesterday") {
		day = day.AddDate(0, 0, -1)
	}
	return day, true
}
func isGradeNext(q string) bool {
	return anyOf(q, "келесі", "тағы", "дальше", "ещё", "еще", "next")
}

func isGradeDayFollowup(q string) bool {
	if _, ok := requestedGradeDay(q); !ok {
		return false
	}
	q = gradeDate.ReplaceAllString(commandLetters.Replace(strings.ToLower(word(q))), "")
	for _, w := range strings.Fields(q) {
		switch w {
		case "бугин", "кеше", "сегодня", "вчера", "today", "yesterday", "ал", "ше", "а", "как", "насчет", "насчёт", "what", "about":
		default:
			return false
		}
	}
	return true
}

func gradeDayReply(ctx context.Context, u *auth.User, data GradesSummary, lang, q string, day time.Time, offset int) ([]Reply, *Session) {
	if day.IsZero() {
		return text(tr(lang, "Күнді «30.11.2026 бағалар» деп жазыңыз.", "Напишите дату: «оценки 30.11.2026».", "Write the date, for example «grades 2026-11-30».")), nil
	}
	if day.After(Now().In(almaty)) {
		return text(tr(lang, "Болашақ күннің бағаларын алдын ала біле алмаймын.", "Оценки за будущий день пока неизвестны.", "Grades for a future day are not known yet.")), nil
	}
	if GradesHistory == nil {
		return text(tr(lang, "Күндік бағалар тарихы қазір қолжетімсіз.", "История оценок по дням сейчас недоступна.", "Daily grade history is unavailable right now.")), nil
	}
	history, err := GradesHistory(ctx, u.ID, data.Year, data.Term, day)
	if errors.Is(err, ErrPlatonusOff) {
		return platonusOffText(lang), nil
	}
	if err != nil {
		return text(tr(lang, "Күндік бағаларды жүктеу мүмкін болмады. Қайталап көріңіз.", "Не удалось загрузить оценки за день. Повторите запрос.", "Could not load the day's grade changes. Please try again.")), nil
	}
	entries := history.Entries
	if subjects := matchingGradeSubjects(q, data.Subjects); len(subjects) == 1 {
		var filtered []GradeChange
		for _, e := range entries {
			if e.Subject == subjects[0].Name {
				filtered = append(filtered, e)
			}
		}
		entries = filtered
	}
	if offset < 0 || offset > len(entries) {
		offset = 0
	}
	next := &Session{Flow: "grades", Step: "daily", GradeDay: day.Format("2006-01-02"), GradeOffset: offset}
	var b strings.Builder
	fmt.Fprintf(&b, "🗓 *%s · %s*", day.Format("02.01.2006"), tr(lang, "баға өзгерістері", "изменения оценок", "grade changes"))
	if len(entries) == 0 {
		b.WriteString("\n\n" + tr(lang, "Жаңа не өзгерген баға тіркелмеген.", "Новых или изменённых оценок не зарегистрировано.", "No new or changed marks were recorded."))
	}
	end := min(offset+5, len(entries))
	for _, e := range entries[offset:end] {
		fmt.Fprintf(&b, "\n\n📚 *%s*", clipRunes(e.Subject, 100))
		label := e.Column
		if _, err := strconv.Atoi(e.Column); err == nil {
			label = gradeWeekLabel(e.Column, lang)
		}
		if e.Kind != "other" && e.Kind != "" {
			label = gradeKindEmoji(e.Kind) + " " + gradeKindLabel(e.Kind, lang) + " · " + label
		} else {
			label = "📊 " + label
		}
		fmt.Fprintf(&b, "\n%s\n⭐ *%s*", label, e.New)
		if strings.TrimSpace(e.Old) != "" && !isGradeNotProvided(e.Old) {
			fmt.Fprintf(&b, " %s %s", tr(lang, "← бұрын:", "← раньше:", "← previously:"), e.Old)
		} else {
			b.WriteString(" " + tr(lang, "· жаңа баға", "· новая оценка", "· new mark"))
		}
		fmt.Fprintf(&b, "\n🕒 %s", e.At.In(almaty).Format("15:04"))
	}
	if end < len(entries) {
		fmt.Fprintf(&b, "\n\n➡️ %s (%d)", tr(lang, "Қалғанын көру: «келесі»", "Остальные: «дальше»", "For the rest, send «next»"), len(entries)-end)
	}
	b.WriteString("\n\nℹ️ " + tr(lang, "Бұл — өзгерісті SIVA анықтаған уақыт. Platonus бағаның нақты қойылған күнін бермейді.", "Указано время обнаружения изменения SIVA. Platonus не сообщает точную дату выставления.", "Times show when SIVA detected the change. Platonus does not provide the exact assignment date."))
	if history.Since.IsZero() || !history.Since.Before(day.AddDate(0, 0, 1)) {
		b.WriteString("\n" + tr(lang, "Бұл күнге толық тарих жиналмаған.", "За этот день полная история не собиралась.", "Full history was not collected for this day."))
	} else if history.Since.After(day) {
		b.WriteString("\n" + tr(lang, "Тарих басталғаны: ", "История ведётся с: ", "History started: ") + history.Since.In(almaty).Format("02.01 15:04"))
	}
	b.WriteString(gradeFreshness(data, lang))
	return gradeTextReplies(b.String()), next
}
