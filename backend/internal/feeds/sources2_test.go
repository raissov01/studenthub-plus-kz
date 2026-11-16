package feeds

import (
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

// realistic titles from the scout's sources; the AI's usual wrong answer on the left
func TestClassifyScoutTitles(t *testing.T) {
	cases := []struct{ ai, title, want string }{
		// research: a lab / institute programme is research, not an internship or a summer school
		{"internship", "CERN Summer Student Programme 2027 | Fully funded", "research"},
		{"internship", "Полностью финансируемая летняя стажировка в Max Planck Institutes (CaCTüS)", "research"},
		{"summer", "Stanford Summer Research Program 2027 in USA (Fully Funded)", "research"},
		{"scholarship", "Rockefeller University USA Summer Fellowship 2027 (Fully Funded)", "research"},
		{"internship", "«Ғылыми тағылымдамалар» бағдарламасы бойынша құжаттарды қабылдау мерзімі аяқталады", "research"},
		{"summer", "Летняя исследовательская программа EPFL в Швейцарии", "research"},
		{"other", "Научная стажировка в Германии для студентов", "research"},
		// summit
		{"scholarship", "Leadership and Peace Summit Morocco 2027 (Fully Funded)", "summit"},
		{"conference", "European Youth Summit 2027 in Spain | Fully Funded Conference", "summit"},
		{"exchange", "IRENA Youth Forum 2027 in Abu Dhabi, UAE | Fully Funded", "summit"},
		{"other", "MUNCommunity'26: delegate applications close today", "summit"},
		// olympiad
		{"competition", "ICPC Regional Contest 2026 пройдёт 14 ноября в 5 городах Казахстана", "olympiad"},
		{"competition", "Қазақстан спорттық бағдарламалау чемпионатының бірінші іріктеу кезеңіне тіркелу ашық", "olympiad"},
		// camp
		{"other", "Международный молодёжный лагерь «Друзья» в Абу-Даби", "camp"},
		{"exchange", "Медиалагерь ICYF-2026 в Анталье", "camp"},
	}
	for _, c := range cases {
		if got := Classify(c.ai, c.title); got != c.want {
			t.Errorf("Classify(%s, %q) = %s, want %s", c.ai, c.title, got, c.want)
		}
	}
}

func TestResultsAnnouncementsAreNotOpportunities(t *testing.T) {
	pad := " Подробности в канале федерации, следите за обновлениями."
	no := []string{
		"Итоги ICPC Kazakhstan Regional 2026: поздравляем победителей!" + pad,
		"Жеңімпаздар жарияланды: республикалық олимпиада нәтижелері" + pad,
		"Results of the national olympiad and the list of winners are published" + pad,
		"Победители конкурса эссе объявлены, спасибо всем участникам" + pad,
	}
	for _, x := range no {
		if ok, why := Prefilter(post(x), Source{Relevant: true}); ok || why != "results announcement" {
			t.Errorf("%q: %v %q", x, ok, why)
		}
		if !ResultsPost(x) {
			t.Errorf("ResultsPost(%q)", x)
		}
	}
	yes := []string{
		"Итоги первого этапа подведены. Регистрация на второй этап открыта до 20 ноября" + pad,
		"Результаты отбора опубликованы, дедлайн подачи заявок на следующий набор 1 декабря" + pad,
		"Қазақстан спорттық бағдарламалау чемпионатының іріктеу кезеңіне тіркелу ашық" + pad,
	}
	for _, x := range yes {
		if ok, why := Prefilter(post(x), Source{Relevant: true}); !ok {
			t.Errorf("%q rejected: %s", x, why)
		}
	}
}

func TestPrefilterNewCategories(t *testing.T) {
	pad := " Подробности и условия участия в сообщении, пишите нам сегодня."
	generic := Source{Category: "other"}
	yes := []string{
		"Youth Leadership Camp in Korea 2027, fully funded camp for students" + pad,
		"Лагерь для студентов в Анталье, открыта запись" + pad,
		"Summer research program at ETH Zurich for undergraduates" + pad,
		"Исследовательская программа для студентов бакалавриата" + pad,
		"Зерттеу бағдарламасына студенттер қабылданады" + pad,
		"Model UN Almaty 2027: открыт приём делегатов" + pad,
		"Youth Summit 2027 in Madrid, fully funded" + pad,
		"Молодёжный форум в Алматы собирает студентов" + pad,
		"Олимпиада по программированию для студентов" + pad,
	}
	for _, x := range yes {
		if ok, why := Prefilter(post(x), generic); !ok {
			t.Errorf("rejected %q: %s", x, why)
		}
	}
	// the floodgates stay shut on generic chatter: «campus», plain talk about science and weather
	no := []string{
		"Новый campus открылся в центре города, жители гуляли там весь вечер и фотографировались",
		"Сегодня на кампусе было тихо, студенты гуляли по набережной и пили кофе весь день",
		"Хорошая погода в городе, мы гуляли по набережной и ели мороженое вместе с друзьями",
		"Мой друг рассказывал про свой университет и общежитие, там очень шумно по вечерам",
	}
	for _, x := range no {
		if ok, _ := Prefilter(post(x), generic); ok {
			t.Errorf("chatter passed: %q", x)
		}
	}
}

func TestPayMentionedWords(t *testing.T) {
	for _, c := range []struct {
		text string
		pay  float64
		want bool
	}{
		{"оплата 150 тысяч тенге", 150000, true},
		{"от 150 тысяч", 150000, true},
		{"150 мыңнан бастап", 150000, true},
		{"150 тысяч", 15000, false},
		{"Зарплата 150 000 2026 года", 150000, true},
		{"Зарплата 150 000 2026 года", 150000202, false},
		{"1 500 000 тг", 1500000, true},
		{"1 500 000 тг", 150000, false},
	} {
		if got := PayMentioned(c.text, c.pay); got != c.want {
			t.Errorf("PayMentioned(%q, %v) = %v", c.text, c.pay, got)
		}
	}
}

// two feeds of one site list the same post: the second source costs no AI call and becomes an "other source"
func TestSamePostInTwoSourcesIsOneItem(t *testing.T) {
	testdb.Need(t)
	t.Setenv("FEATURE_FEEDS", "true")
	exec(t, `insert into feed_sources (id, kind, handle, name) values ('src-oc-a', 'tg_public', 'oca_chan', 'OC A'), ('src-oc-b', 'tg_public', 'ocb_chan', 'OC B') on conflict do nothing`)
	t.Cleanup(func() { exec(t, `delete from feed_sources where id in ('src-oc-a', 'src-oc-b')`) })
	const url = "https://opportunitiescorners.com/cern-summer-student-programme-2027/"
	var itemA, postB int64
	err := db.Tx(ctxb(), func(tx pgx.Tx) error {
		pa, _, err := InsertPost(ctxb(), tx, Post{SourceID: "src-oc-a", ExternalID: "a1", URL: url, Text: "CERN Summer Student Programme 2027"}, "processed", "")
		if err != nil {
			return err
		}
		itemA, err = InsertItem(ctxb(), tx, NewItem{PostID: pa, Source: Source{ID: "src-oc-a", Name: "OC A", Trust: "medium"},
			Result: Result{IsRelevant: true, Category: "research", TitleKK: "CERN", TitleRU: "CERN", Funding: "fully", Confidence: 0.7, SourceURL: url}, Status: StatusPending})
		if err != nil {
			return err
		}
		postB, _, err = InsertPost(ctxb(), tx, Post{SourceID: "src-oc-b", ExternalID: "b1", URL: url, Text: "CERN Summer Student Programme 2027"}, "new", "")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var seen bool
	err = db.Tx(ctxb(), func(tx pgx.Tx) error {
		var err error
		seen, err = markSamePost(ctxb(), tx, storedPost{ID: postB, Post: Post{URL: url}, Source: Source{ID: "src-oc-b"}})
		return err
	})
	if err != nil || !seen {
		t.Fatalf("same post not recognised: %v %v", seen, err)
	}
	if st := q1[string](t, `select status from feed_posts where id = $1`, postB); st != "duplicate" {
		t.Errorf("post status %s", st)
	}
	if n := q1[int](t, `select jsonb_array_length(extra_sources) from feed_items where id = $1`, itemA); n != 1 {
		t.Errorf("extra sources %d", n)
	}
	// a post nobody read yet is not a duplicate
	if ok, err := func() (bool, error) {
		var ok bool
		err := db.Tx(ctxb(), func(tx pgx.Tx) error {
			var e error
			ok, e = markSamePost(ctxb(), tx, storedPost{ID: -1, Post: Post{URL: "https://example.org/other"}, Source: Source{ID: "src-oc-b"}})
			return e
		})
		return ok, err
	}(); ok || err != nil {
		t.Errorf("unseen post: %v %v", ok, err)
	}
}
