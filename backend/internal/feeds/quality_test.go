package feeds

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

// feed-211 in prod: a Commonwealth / Africa-only scholarship published with «Қазақстандық
// студенттер де қатыса алады».
const commonwealthElig = "Citizens of eligible low and middle-income Commonwealth countries; young people from Africa; refugees and displaced students"

func TestExcludesKZ(t *testing.T) {
	for _, c := range []struct {
		elig string
		want bool
	}{
		{commonwealthElig, true},
		{"US citizens or permanent residents", true},
		{"Open to EU citizens only", true},
		{"Граждане США в возрасте 18–25 лет", true},
		{"Students from African countries", true},
		{"Young people from Latin America and the Caribbean", true},
		// Kazakhstan, the region, the CIS or everyone named: not excluded
		{"Citizens of Commonwealth countries and Kazakhstan", false},
		{"Citizens of the Commonwealth of Independent States", false},
		{"Студенты из стран СНГ", false},
		{"Open to all nationalities", false},
		{"Students from Africa, Asia and Latin America", false},
		{"Студенты вузов РК", false},
		{"Bachelor students of any field", false},
		{"", false},
		// review: negated, partial or merely mentioned restrictions are not a restriction
		{"Non-US citizens", false},
		{"Международные студенты, кроме граждан США", false},
		{"EU citizens and international students", false},
		{"Indian citizens and international students", false},
		{"International students; applicants from Africa are encouraged", false},
		{"Иностранные студенты, в т.ч. из Африки", false},
		{"Citizens of Commonwealth and other countries", false},
		{"Priority to Commonwealth citizens; other nationalities also eligible", false},
		{"Граждане ЕС и других стран", false},
		{"Студенты из Латинской Америки и других регионов", false},
		{"Students from developing countries, especially Africa", false},
		{"Students of African studies programs", false},
		{"граждане естественнонаучных специальностей", false},
		{"Граждане ЕСЛИ", false},
		// «азия» inside another word does not name Asia
		{"Граждане США, учащиеся гимназий", true},
		{"US citizens, fantasia and small countries", true},
		{"Граждане США и студенты Азии", false},
	} {
		if got := ExcludesKZ(c.elig); got != c.want {
			t.Errorf("ExcludesKZ(%q) = %v, want %v", c.elig, got, c.want)
		}
	}
}

func TestValidateNotForKZ(t *testing.T) {
	now := time.Date(2026, 11, 14, 6, 0, 0, 0, time.UTC)
	p := Post{URL: "https://www.scholars4dev.com/1/", Text: "Online learning scholarships for developing countries. " + commonwealthElig}
	base := Result{IsRelevant: true, Category: "scholarship", TitleKK: "Онлайн білім алу гранттары", Funding: "fully", Confidence: 0.9,
		Eligibility: commonwealthElig, KZEligible: "unknown",
		SummaryKK: "Онлайн магистратураға гранттар. Қазақстандық студенттер де қатыса алады."}
	// the eligibility text alone excludes Kazakhstan, whatever the model said
	for _, kz := range []string{"unknown", "yes", ""} {
		r := base
		r.KZEligible = kz
		if _, err := Validate(r, p, now); !errors.Is(err, ErrNotForKZ) || !errors.Is(err, ErrIrrelevant) {
			t.Errorf("kz_eligible %q: err %v", kz, err)
		}
	}
	// the model's "no" alone: not rejected, but capped so it waits for a moderator, with the model's reason
	r := base
	r.Eligibility, r.KZEligible, r.Reason = "Undergraduate students", "no", "only for EU universities"
	got, err := Validate(r, Post{URL: p.URL, Text: "Undergraduate students may apply."}, now)
	if err != nil || got.KZEligible != "no" || got.Confidence != GuessedCap || len(got.Notes) == 0 || !strings.Contains(got.Notes[0], "only for EU universities") {
		t.Errorf("kz_eligible no: %v %q %v %v", err, got.KZEligible, got.Confidence, got.Notes)
	}
}

func TestValidateDropsUnbackedKZClaim(t *testing.T) {
	now := time.Date(2026, 11, 14, 6, 0, 0, 0, time.UTC)
	r := Result{IsRelevant: true, Category: "scholarship", TitleKK: "Онлайн оқу гранттары", Funding: "fully", Confidence: 0.9,
		Eligibility: "Students from developing countries", EligibilityKK: "Дамушы елдердің студенттері", EligibilityRU: "Студенты из развивающихся стран",
		KZEligible: "yes",
		SummaryKK:  "Онлайн магистратураға гранттар бар. Қазақстандық студенттер де қатыса алады.",
		SummaryRU:  "Есть стипендии на онлайн-магистратуру! Студенты из Казахстана могут подавать заявки."}
	p := Post{URL: "https://www.scholars4dev.com/2/", Text: "Online master's scholarships for students from developing countries."}
	got, err := Validate(r, p, now)
	if err != nil {
		t.Fatal(err)
	}
	if got.SummaryKK != "Онлайн магистратураға гранттар бар." || got.SummaryRU != "Есть стипендии на онлайн-магистратуру!" {
		t.Errorf("summaries %q / %q", got.SummaryKK, got.SummaryRU)
	}
	if got.KZEligible != "unknown" || len(got.Notes) != 2 || got.Confidence != 0.9 {
		t.Errorf("kz %q notes %v confidence %v", got.KZEligible, got.Notes, got.Confidence)
	}
	// a sentence that only mentions Kazakhstan is not an eligibility claim
	r2 := r
	r2.SummaryKK, r2.SummaryRU = "Қазақстандық қордың байқауы.", "Конкурс от казахстанского фонда. Призы для студентов."
	if got, _ := Validate(r2, p, now); got.SummaryKK != r2.SummaryKK || got.SummaryRU != r2.SummaryRU || len(got.Notes) != 0 {
		t.Errorf("mention cut: %q / %q %v", got.SummaryKK, got.SummaryRU, got.Notes)
	}
	// the whole summary is the claim: kept, the confidence capped for the moderator
	r2.SummaryKK = "Қазақстандық студенттер қатыса алады."
	if got, _ := Validate(r2, p, now); got.SummaryKK != r2.SummaryKK || got.Confidence != GuessedCap || len(got.Notes) != 1 {
		t.Errorf("only claim: %q %v %v", got.SummaryKK, got.Confidence, got.Notes)
	}
	// a word that merely contains «азия» / «all countries» (гимназия, small countries) does not back the claim
	pw := p
	pw.Text += " Для учащихся гимназий. Фантазия приветствуется. Small countries only."
	if got, _ := Validate(r, pw, now); strings.Contains(got.SummaryKK, "Қазақстандық") || got.KZEligible != "unknown" {
		t.Errorf("claim backed by a substring: %q %q", got.SummaryKK, got.KZEligible)
	}
	// the post names Kazakhstan: the sentence stays
	p.Text += " Applicants from Kazakhstan and Central Asia are welcome."
	if got, _ := Validate(r, p, now); !strings.Contains(got.SummaryKK, "Қазақстандық") || len(got.Notes) != 0 {
		t.Errorf("backed claim dropped: %q %v", got.SummaryKK, got.Notes)
	}
}

func TestNormOrganizer(t *testing.T) {
	for in, want := range map[string]string{
		"International Venture League, xVenture, AI Startify Incubator, Foundry и hackathon.kz": "International Venture League, xVenture, AI Startify Incubator, Foundry, hackathon.kz",
		"Astana Hub и Khan Tengri":    "Astana Hub, Khan Tengri",
		"Astana Hub және Khan Tengri": "Astana Hub, Khan Tengri",
		"KIMEP University":            "KIMEP University",
		"Министерство науки и высшего образования РК": "Министерство науки и высшего образования РК",
		"Johnson & Johnson": "Johnson & Johnson",
	} {
		if got := NormOrganizer(in); got != want {
			t.Errorf("NormOrganizer(%q) = %q, want %q", in, got, want)
		}
	}
	r, err := Validate(Result{IsRelevant: true, Category: "startup", TitleKK: "IVL Cup", Funding: "none", Organizer: "Foundry и hackathon.kz"},
		Post{URL: "https://t.me/x/1", Text: "IVL Cup"}, time.Date(2026, 11, 14, 6, 0, 0, 0, time.UTC))
	if err != nil || r.Organizer != "Foundry, hackathon.kz" {
		t.Errorf("validated organizer %q (%v)", r.Organizer, err)
	}
}

func TestSimilarTitles(t *testing.T) {
	for _, c := range []struct {
		a, b       []string
		orgA, orgB string
		want       bool
	}{
		// prod: feed-195 and feed-79, the same deadline
		{[]string{"KIMEP AI Challenge гранты", "Гранты KIMEP AI Challenge"}, []string{"KIMEP AI Challenge 2026", "KIMEP AI Challenge 2026"},
			"KIMEP University", "KIMEP University · School of Computer Science and AI", true},
		{[]string{"Generation Regen Challenge 2027"}, []string{"Generation Regen Challenge"}, "", "Generation Regen", true},
		// one distinctive word is too little to merge («Chevening стипендиясы» / «Chevening шәкіртақысы»)
		{[]string{"Chevening стипендиясы"}, []string{"Chevening шәкіртақысы 2027"}, "", "", false},
		// different events of one organizer
		{[]string{"KIMEP AI Challenge"}, []string{"KIMEP Business Challenge"}, "KIMEP University", "KIMEP University", false},
		{[]string{"Chevening стипендиясы"}, []string{"Fulbright стипендиясы"}, "", "", false},
		// one shared distinctive word is not enough
		{[]string{"Astana Hub грант"}, []string{"Astana Hub акселераторы"}, "Astana Hub", "Astana Hub", false},
		// similar titles, unrelated organizers
		{[]string{"Youth Climate Challenge 2026"}, []string{"Youth Climate Challenge"}, "UNICEF", "Kaspi", false},
		{[]string{"гранты 2026"}, []string{"гранты 2026"}, "", "", false},
		// an organizer missing: two shared words merge only as the very same set, else three are needed
		{[]string{"Case Championship"}, []string{"Case Championship"}, "", "Deloitte", true},
		{[]string{"Case Championship"}, []string{"Case Championship Almaty"}, "", "Deloitte", false},
		{[]string{"Youth Climate Challenge 2026"}, []string{"Youth Climate Challenge Almaty"}, "", "UNICEF", true},
	} {
		if got := SimilarTitles(c.a, c.b, c.orgA, c.orgB); got != c.want {
			t.Errorf("SimilarTitles(%q, %q, %q, %q) = %v, want %v", c.a, c.b, c.orgA, c.orgB, got, c.want)
		}
	}
}

func TestClassifyContestsFiledAsMoney(t *testing.T) {
	for _, c := range []struct{ ai, kk, ru, want string }{
		{"grant", "Walk of Water фотобайқауы 2026", "Фотоконкурс Walk of Water 2026", "competition"},
		{"grant", "Generation Regen Challenge 2027", "Generation Regen Challenge 2027", "competition"},
		{"scholarship", "Эссе байқауы", "Конкурс эссе", "competition"},
		{"startup", "IVL Cup 2026 стартап чемпионаты", "IVL Cup 2026 чемпионат стартапов", "competition"},
		// the application round of money or study stays
		{"grant", "«Жас ғалым» грант конкурсы", "Конкурс на грант «Жас ғалым»", "grant"},
		{"scholarship", "Магистратураға оқу конкурсы", "Конкурс на обучение в магистратуре", "scholarship"},
		{"grant", "KIMEP AI Challenge гранты", "Гранты KIMEP AI Challenge", "grant"},
		{"startup", "Pizza Pitch стартаптар байқауы", "Pizza Pitch конкурс стартапов", "startup"},
	} {
		if got := Classify(c.ai, c.kk, c.ru); got != c.want {
			t.Errorf("Classify(%q, %q, %q) = %q, want %q", c.ai, c.kk, c.ru, got, c.want)
		}
	}
}

// «Кімге» per language: the translated eligibility, else the post's wording in both.
func TestRecordAudience(t *testing.T) {
	now := time.Date(2026, 11, 14, 6, 0, 0, 0, time.UTC)
	r := Result{Category: "scholarship", TitleKK: "T", Eligibility: "Bachelor students", EligibilityKK: "Бакалавр студенттері", EligibilityRU: "Студенты бакалавриата"}
	var rec struct {
		Feed FeedMeta `json:"feed"`
	}
	raw, _ := Record(1, r, "s", "S", now, true, nil)
	_ = json.Unmarshal(raw, &rec)
	if rec.Feed.Audience.KK != "Бакалавр студенттері" || rec.Feed.Audience.RU != "Студенты бакалавриата" || rec.Feed.Eligibility != "Bachelor students" {
		t.Errorf("audience %+v", rec.Feed)
	}
	r.EligibilityKK, r.EligibilityRU = "", ""
	raw, _ = Record(1, r, "s", "S", now, true, nil)
	_ = json.Unmarshal(raw, &rec)
	if rec.Feed.Audience.KK != "Bachelor students" || rec.Feed.Audience.RU != "Bachelor students" {
		t.Errorf("old item audience %+v", rec.Feed.Audience)
	}
	// a job lists it as its requirement in both languages
	r.Category, r.EligibilityKK, r.EligibilityRU = "job", "Студенттер", "Студенты"
	raw, _ = Record(1, r, "s", "S", now, true, nil)
	if !strings.Contains(string(raw), `"req":[{"kk":"Студенттер","ru":"Студенты"}]`) {
		t.Errorf("job record %s", raw)
	}
}

// The near-duplicate check in the database: the second KIMEP AI Challenge item is found, a
// different challenge of the same day is not.
func TestDuplicateSimilarTitle(t *testing.T) {
	testdb.Need(t)
	exec(t, `insert into feed_sources (id, kind, handle, name) values ('src-dup', 'tg_public', 'dup_chan', 'Dup') on conflict do nothing`)
	t.Cleanup(func() { exec(t, `delete from feed_sources where id = 'src-dup'`) })
	var first int64
	err := db.Tx(ctxb(), func(tx pgx.Tx) error {
		pid, _, err := InsertPost(ctxb(), tx, Post{SourceID: "src-dup", ExternalID: "1", URL: "https://t.me/dup_chan/1", Text: "KIMEP AI Challenge"}, "processed", "")
		if err != nil {
			return err
		}
		first, err = InsertItem(ctxb(), tx, NewItem{PostID: pid, Source: Source{ID: "src-dup", Name: "Dup", Trust: "high"}, Status: StatusPublished,
			Result: Result{Category: "competition", TitleKK: "KIMEP AI Challenge 2026", TitleRU: "KIMEP AI Challenge 2026",
				Organizer: "KIMEP University · School of Computer Science and AI", Deadline: "2099-11-22", Funding: "unknown"}})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		r    Result
		want int64
	}{
		{Result{TitleKK: "KIMEP AI Challenge гранты", TitleRU: "Гранты KIMEP AI Challenge", Organizer: "KIMEP University", Deadline: "2099-11-22"}, first},
		{Result{TitleKK: "KIMEP AI Challenge гранты", TitleRU: "Гранты KIMEP AI Challenge", Organizer: "KIMEP University", Deadline: "2099-11-23"}, 0},
		{Result{TitleKK: "KIMEP Business Challenge", TitleRU: "KIMEP Business Challenge", Organizer: "KIMEP University", Deadline: "2099-11-22"}, 0},
		// a rejected item never hides a new one through the fuzzy match
		{Result{}, -1},
		{Result{TitleKK: "KIMEP AI Challenge гранты", TitleRU: "Гранты KIMEP AI Challenge", Organizer: "KIMEP University", Deadline: "2099-11-22"}, 0},
	} {
		if c.want == -1 {
			exec(t, `update feed_items set status = 'rejected' where id = $1`, first)
			continue
		}
		var got int64
		var why string
		if err := db.Tx(ctxb(), func(tx pgx.Tx) error {
			var err error
			got, why, err = Duplicate(ctxb(), tx, "", c.r, 0, 0)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if got != c.want {
			t.Errorf("%s / %s: duplicate of %d (%s), want %d", c.r.TitleKK, c.r.Deadline, got, why, c.want)
		}
	}
}

// A moderator-approved item (auto = false) is reached only with ?reviewed=1; a hand-set category never.
func TestReclassifyReviewed(t *testing.T) {
	testdb.Need(t)
	t.Setenv("FEATURE_FEEDS", "true")
	t.Setenv("SESSION_SECRET", strings.Repeat("f", 48))
	t.Setenv("RATE_WRITE_PER_MIN", "1000")
	exec(t, `insert into feed_sources (id, kind, handle, name) values ('src-cls', 'tg_public', 'cls_chan', 'Cls') on conflict do nothing`)
	admin := q1[int64](t, `insert into users (telegram_id, name, role, consent_at) values (99877, 'Rev admin', 'admin', now()) returning id`)
	cup, _ := storedItem(t, 21, StatusPublished, "startup", "IVL Cup 2026 стартап чемпионаты")
	photo, _ := storedItem(t, 22, StatusPublished, "grant", "Walk of Water фотобайқауы 2026")
	kept, _ := storedItem(t, 23, StatusPublished, "grant", "Debate чемпионаты")
	exec(t, `update feed_items set auto = false where id = any($1)`, []int64{cup, photo, kept})
	exec(t, `update feed_items set data = data || '{"category_by": "moderator"}' where id = $1`, kept)

	if w := call(t, "POST", "/api/admin/feeds/reclassify", admin, ``); w.Code != 200 {
		t.Fatalf("reclassify: %d %s", w.Code, w.Body)
	}
	if got := q1[string](t, `select category from feed_items where id = $1`, cup); got != "startup" {
		t.Errorf("reviewed item moved without ?reviewed=1: %s", got)
	}
	w := call(t, "POST", "/api/admin/feeds/reclassify?reviewed=1", admin, ``)
	var res ReclassifyResult
	_ = json.Unmarshal(w.Body.Bytes(), &res)
	if w.Code != 200 || !res.Reviewed || res.To["competition"] < 2 {
		t.Fatalf("reviewed run %d %+v", w.Code, res)
	}
	for id, want := range map[int64]string{cup: "competition", photo: "competition", kept: "grant"} {
		if got := q1[string](t, `select category from feed_items where id = $1`, id); got != want {
			t.Errorf("item %d: %s, want %s", id, got, want)
		}
	}
}
