package notify

import (
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/webpush"
)

func TestPushTextTitles(t *testing.T) {
	cases := []struct {
		c          Category
		lang, text string
		title      string
		bodyHas    string
	}{
		// the bot's deadline reminder: a generic head line, the item in bold
		{CatDeadlines, "kk", "⏰ Мерзім жақындап қалды\n\n<b>Vibe-a-thon онлайн хакатоны</b>\n3 күн қалды (15 қараша)", "Дедлайн: Vibe-a-thon онлайн хакатоны", "3 күн қалды"},
		{CatDeadlines, "ru", "⏰ Срок приближается\n\n<b>Стажировка Google 2027</b>\nОсталось 6 дней", "Дедлайн: Стажировка Google 2027", "Осталось 6 дней"},
		{CatDeadlines, "en", "<b>Google internship</b>\n6 days left", "Deadline: Google internship", "6 days left"},
		// an employer's answer: one line, so the title carries it and the body repeats it whole
		{CatJobs, "kk", "🎉 «Kaspi» сізді «Junior Go» вакансиясы бойынша шақырды.\nhttps://siva.kz/mine", "Жұмыс: «Kaspi» сізді «Junior Go» вакансиясы бойынша шақырды.", "https://siva.kz/mine"},
		{CatJobs, "ru", "«Kaspi» отказала по вакансии «Junior Go». Посмотрите другие вакансии: https://siva.kz/jobs", "Работа: «Kaspi» отказала по вакансии «Junior Go». Посмотрите…", "Посмотрите другие вакансии"},
		{CatEvents, "ru", "Мероприятие завтра", "Мероприятие: Мероприятие завтра", "Мероприятие завтра"},
		{CatCafe, "kk", "Тапсырыс №482 дайын", "Кофехана: Тапсырыс №482 дайын", "№482"},
		// an unknown category and an empty headline fall back
		{Category("nope"), "kk", "Сәлем", "SIVA: Сәлем", "Сәлем"},
		{CatModeration, "kk", "<b>🎉</b> Өтінім мақұлданды", "Модерация", "Өтінім мақұлданды"},
		{CatEvents, "kk", "Іс-шара", "Іс-шара", "Іс-шара"},
	}
	for _, c := range cases {
		title, body := PushText(c.c, c.lang, c.text)
		if title != c.title || !strings.Contains(body, c.bodyHas) {
			t.Errorf("PushText(%s, %s, %q) = %q / %q, want %q / …%q…", c.c, c.lang, c.text, title, body, c.title, c.bodyHas)
		}
		if strings.Contains(title, "<") || utf8.RuneCountInString(title) > pushTitleMax+2 {
			t.Errorf("title %q: HTML or too long", title)
		}
	}
	// every switchable category has its own title in all three languages
	for _, c := range append(Categories, CatCafe, CatPrint) {
		for _, l := range []string{"kk", "ru", "en"} {
			if CategoryTitle(c, l) == "SIVA" {
				t.Errorf("%s/%s has no title", c, l)
			}
		}
	}
	if CategoryTitle(CatDeadlines, "de") != "Дедлайн" {
		t.Error("an unknown language must read as kk")
	}
	long := "<b>" + strings.Repeat("Өте ұзақ тақырып ", 20) + "</b>"
	if title, _ := PushText(CatDigest, "kk", long); utf8.RuneCountInString(title) > pushTitleMax || !strings.HasSuffix(title, "…") {
		t.Errorf("long title %q", title)
	}
}

// The push that leaves the dispatcher carries the specific title in the receiver's language and the deep link.
func TestPushTitleFollowsCategoryAndLang(t *testing.T) {
	testdb.Need(t)
	f := newFakePush(t)
	d := pushDispatcher(t, f)
	var mu sync.Mutex
	var seen []webpush.Message
	d.sawPush = func(m webpush.Message) { mu.Lock(); seen = append(seen, m); mu.Unlock() }
	uid, _ := newUser(t)
	exec(t, `update users set lang = 'ru' where id = $1`, uid)
	f.subscribe(t, uid, "/ru", 201)
	if r := dsend(t, d, uid, CatEvents, "<b>Хакатон Astana Code</b> начнётся завтра в 10:00", Opts{Now: at(12, 0), Link: "/event/5"}); r != Sent {
		t.Fatalf("result %s", r)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 1 || seen[0].Title != "Мероприятие: Хакатон Astana Code" || seen[0].URL != "/event/5" || seen[0].Title == "SIVA" {
		t.Fatalf("push %+v", seen)
	}
}
