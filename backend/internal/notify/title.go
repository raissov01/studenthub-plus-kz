package notify

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A browser push shows a title line and a body. Every push used to be titled "SIVA", so a lock
// screen full of them said nothing. The title is now what the message is about, in the student's
// language: the kind ("Дедлайн", "Жұмыс", "Іс-шара", …) and the message's own headline (the first
// bold part, else its first line), e.g. «Дедлайн: Vibe-a-thon онлайн хакатоны» or
// «Жұмыс: «Kaspi» сізді «Junior Go» вакансиясы бойынша шақырды». The body is the rest.

// pushTitleMax keeps the title to what a notification shows on one or two lines.
const pushTitleMax = 64

var catTitle = map[Category][3]string{ // kk, ru, en
	CatDeadlines:  {"Дедлайн", "Дедлайн", "Deadline"},
	CatDigest:     {"Жаңа мүмкіндіктер", "Новые возможности", "New opportunities"},
	CatEvents:     {"Іс-шара", "Мероприятие", "Event"},
	CatMentors:    {"Ментор", "Ментор", "Mentor"},
	CatMarket:     {"Тегін беремін", "Отдам даром", "Giveaway"},
	CatJobs:       {"Жұмыс", "Работа", "Jobs"},
	CatCommunity:  {"Қауымдастық", "Сообщество", "Community"},
	CatModeration: {"Модерация", "Модерация", "Moderation"},
	CatCafe:       {"Кофехана", "Кофейня", "Café"},
	CatPrint:      {"Полиграфия", "Полиграфия", "Print shop"},
	CatGroups:     {"Тобым", "Моя группа", "My group"},
	CatGrades:     {"Жаңа баға", "Новая оценка", "New mark"},
	CatSocial:     {"Студент ағыны", "Лента", "Feed"},
}

var (
	reBold = regexp.MustCompile(`(?s)<b>(.*?)</b>`)
	reURL  = regexp.MustCompile(`https?://\S+`)
)

// CategoryTitle is the kind of a message in lang (kk, ru, en; anything else reads as kk); an
// unknown category falls back to "SIVA".
func CategoryTitle(c Category, lang string) string {
	t, ok := catTitle[c]
	if !ok {
		return "SIVA"
	}
	switch lang {
	case "ru":
		return t[1]
	case "en":
		return t[2]
	}
	return t[0]
}

// PushText is the title and body of a browser push for a message (Telegram HTML) of category c.
func PushText(c Category, lang, html string) (title, body string) {
	kind := CategoryTitle(c, lang)
	plain := PlainText(html)
	head, rest := "", plain
	if m := reBold.FindStringSubmatch(html); m != nil {
		head = PlainText(m[1])
	} else if line, after, _ := strings.Cut(plain, "\n"); strings.TrimSpace(after) != "" {
		head, rest = line, after
	} else {
		head = plain
	}
	head = clipTitle(trimHead(reURL.ReplaceAllString(head, "")), pushTitleMax-utf8.RuneCountInString(kind)-2)
	if head == "" || strings.EqualFold(head, kind) {
		title = kind
	} else {
		title = kind + ": " + head
	}
	body = strings.TrimSpace(rest)
	if body == "" {
		body = plain
	}
	return title, body
}

// trimHead drops leading symbols and pictographs ("⏰ ", "🎉 ", "📩 ", "— ") and trailing punctuation.
func trimHead(s string) string {
	s = strings.TrimLeftFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '«' && r != '"'
	})
	return strings.TrimRight(strings.TrimSpace(s), " :—–-")
}

// clipTitle cuts s to n runes at a word boundary, with an ellipsis.
func clipTitle(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if n < 8 {
		n = 8
	}
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)[:n-1]
	if i := strings.LastIndex(string(r), " "); i > len(string(r))/2 {
		return strings.TrimRight(string(r)[:i], " ,.;:—–-") + "…"
	}
	return string(r) + "…"
}
