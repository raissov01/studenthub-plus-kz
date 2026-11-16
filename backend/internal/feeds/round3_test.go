package feeds

import (
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

// posts that start with «results» but open something stay in: a call, a next round, a new intake
func TestResultsPostKeepsRealOpportunities(t *testing.T) {
	keep := []string{
		"Результаты отбора на программу X и открыт второй набор",
		"Winners of the 2026 edition announced! The 2027 call is now open, submit your project by March 1",
		"Жеңімпаздар марапатталды. Жаңа маусымға өтініш беру басталды",
		"Призёры прошлых лет получили награды. Объявляем конкурс на 2027 год, приём работ до 1 марта",
		"Итоги первого тура опубликованы. Второй тур пройдёт 1 декабря, участникам придёт письмо",
		"Results of the hackathon are out. Next hackathon in Astana, sign up: forms.gle/x",
		"Итоги года: лучшие стипендии 2027 для студентов из Казахстана, подборка",
		"Results-driven startup accelerator for students in Central Asia: join the programme and build a company",
		"Results-driven mentors needed for our youth programme, apply this week",
		"Победитель прошлого года рассказал, как готовиться. Регистрация на новый чемпионат открыта",
	}
	for _, x := range keep {
		if ResultsPost(x) {
			t.Errorf("ResultsPost dropped %q", x)
		}
	}
	// a leading emoji / bullet does not hide a report; a mid-text mention is not a report
	if !ResultsPost("🏆 Итоги республиканской олимпиады: поздравляем всех призёров и их наставников") {
		t.Error("emoji-led report kept")
	}
	if ResultsPost("Приглашаем на хакатон. В прошлом году мы публиковали результаты и победителей на сайте, регистрация открыта") {
		t.Error("mid-text mention dropped")
	}
	// a source that is relevant by construction is never filtered here (the AI decides)
	if ok, _ := Prefilter(post("Итоги ICPC Kazakhstan Regional 2026: поздравляем победителей, следите за обновлениями в канале"), Source{Relevant: true}); !ok {
		t.Error("relevant source filtered")
	}
}

func TestClassifyResearchFalsePositives(t *testing.T) {
	cases := []struct{ ai, title, want string }{
		// companies and degree scholarships are not research programmes
		{"internship", "Summer Student Internship at KPMG Almaty", "internship"},
		{"internship", "Google Summer Student Program 2027", "internship"},
		{"scholarship", "EPFL Excellence Fellowship master's scholarship", "scholarship"},
		{"scholarship", "Chevening summer fellowship", "scholarship"},
		{"scholarship", "Max Planck PhD scholarship", "scholarship"},
		{"scholarship", "Max Planck PhD scholarship programme", "scholarship"},
		// the real ones keep their place
		{"internship", "Summer Student Programme at DESY", "research"},
		{"scholarship", "Rockefeller University USA Summer Fellowship 2027 (Fully Funded)", "research"},
		{"scholarship", "Helmholtz summer research stay for students", "research"},
		{"scholarship", "CERN Summer Student Programme 2027 | Fully funded", "research"},
		{"internship", "ETH Zurich Summer Research Fellowship for master's students", "research"},
		// summits: not a degree scholarship, not a "Summit University"
		{"scholarship", "Fully funded master's scholarship at Summit University", "scholarship"},
		{"scholarship", "Global Youth Summit Scholarship for KZ students", "scholarship"},
		{"grant", "Summit College bachelor grant", "grant"},
		{"scholarship", "Leadership and Peace Summit Morocco 2027 (Fully Funded)", "summit"},
		{"scholarship", "Global Youth Summit 2027 in Seoul, fully funded", "summit"},
	}
	for _, c := range cases {
		if got := Classify(c.ai, c.title); got != c.want {
			t.Errorf("Classify(%s, %q) = %s, want %s", c.ai, c.title, got, c.want)
		}
	}
}

// posts without a permalink never merge; an irrelevant verdict passes on to the next copy
func TestMarkSamePostEmptyURLAndIrrelevant(t *testing.T) {
	testdb.Need(t)
	t.Setenv("FEATURE_FEEDS", "true")
	exec(t, `insert into feed_sources (id, kind, handle, name) values ('src-mp-a', 'tg_public', 'mpa_chan', 'MP A'), ('src-mp-b', 'tg_public', 'mpb_chan', 'MP B') on conflict do nothing`)
	t.Cleanup(func() { exec(t, `delete from feed_sources where id in ('src-mp-a', 'src-mp-b')`) })
	const url = "https://example.org/posts/not-an-opportunity"
	var emptyB, irrB int64
	err := db.Tx(ctxb(), func(tx pgx.Tx) error {
		pa, _, err := InsertPost(ctxb(), tx, Post{SourceID: "src-mp-a", ExternalID: "e1", URL: "", Text: "first item without a link"}, "processed", "")
		if err != nil {
			return err
		}
		if _, err = InsertItem(ctxb(), tx, NewItem{PostID: pa, Source: Source{ID: "src-mp-a", Name: "MP A", Trust: "medium"},
			Result: Result{IsRelevant: true, Category: "other", TitleKK: "A", TitleRU: "A", Funding: "unknown", Confidence: 0.7}, Status: StatusPending}); err != nil {
			return err
		}
		emptyB, _, err = InsertPost(ctxb(), tx, Post{SourceID: "src-mp-b", ExternalID: "e2", URL: "", Text: "another unrelated item without a link"}, "new", "")
		if err != nil {
			return err
		}
		if _, _, err = InsertPost(ctxb(), tx, Post{SourceID: "src-mp-a", ExternalID: "i1", URL: url, Text: "an essay about student life"}, "irrelevant", "not an opportunity"); err != nil {
			return err
		}
		irrB, _, err = InsertPost(ctxb(), tx, Post{SourceID: "src-mp-b", ExternalID: "i2", URL: url, Text: "an essay about student life"}, "new", "")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	same := func(id int64, u, src string) bool {
		var ok bool
		err := db.Tx(ctxb(), func(tx pgx.Tx) error {
			var e error
			ok, e = markSamePost(ctxb(), tx, storedPost{ID: id, Post: Post{URL: u}, Source: Source{ID: src}})
			return e
		})
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if same(emptyB, "", "src-mp-b") || same(emptyB, "  ", "src-mp-b") {
		t.Error("an empty URL merged unrelated posts")
	}
	if st := q1[string](t, `select status from feed_posts where id = $1`, emptyB); st != "new" {
		t.Errorf("empty-URL post status %s", st)
	}
	if !same(irrB, url, "src-mp-b") {
		t.Error("the irrelevant verdict did not pass on")
	}
	if st := q1[string](t, `select status from feed_posts where id = $1`, irrB); st != "irrelevant" {
		t.Errorf("copy status %s", st)
	}
}

// the lookup index exists (migrations/20261117000100_feed_posts_url.sql)
func TestFeedPostsURLIndex(t *testing.T) {
	testdb.Need(t)
	if n := q1[int](t, `select count(*)::int from pg_indexes where indexname = 'feed_posts_url'`); n != 1 {
		t.Errorf("feed_posts_url index missing (%d)", n)
	}
}
