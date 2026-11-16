package feeds

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/content"
)

func jobResult() Result {
	return Result{IsRelevant: true, Category: "job", JobSubtype: "parttime", TitleKK: "Курьер", TitleRU: "Курьер на подработку",
		SummaryKK: "Қысқаша.", SummaryRU: "Кратко.", Organizer: "Glovo", City: "Astana", Funding: "unknown", Confidence: 0.8,
		Pay: 150000, PayPer: "month", ApplyURL: "https://example.org/apply"}
}

func TestJobRecordShape(t *testing.T) {
	p := Post{URL: "https://t.me/rabota_astana/5", Text: "Курьер на подработку, оплата 150 000 тг в месяц. https://example.org/apply", Links: []string{"https://example.org/apply"}}
	r, err := Validate(jobResult(), p, now)
	if err != nil || r.Pay != 150000 || r.JobSubtype != "parttime" {
		t.Fatalf("validated %+v %v", r, err)
	}
	raw, dl := Record(7, r, "tg-rabota-astana", "Работа в Астане", now, false, nil)
	if dl != "" {
		t.Fatalf("deadline %q", dl)
	}
	var j content.Job
	if err := json.Unmarshal(raw, &j); err != nil {
		t.Fatal(err)
	}
	if j.ID != "feed-7" || j.Subtype != "parttime" || j.Pay != 150000 || j.Per != "month" || j.City != "astana" ||
		j.Org.RU != "Glovo" || j.Title.RU != "Курьер на подработку" || j.SourceURL != p.URL || j.Contact.Site != "https://example.org/apply" {
		t.Fatalf("job %+v", j)
	}
	if !containsAll(string(raw), `"source":"feed"`, `"category":"job"`, `"note":{`, `"tags":[]`, `"req":[]`) || strings.Contains(string(raw), `"type":`) {
		t.Fatalf("raw %s", raw)
	}
	if !IsJob("job") || IsJob("internship") {
		t.Fatal("IsJob")
	}
}

func TestValidateJobFields(t *testing.T) {
	// pay not written in the post is dropped and caps the confidence; unknown subtype / period fall back
	p := Post{URL: "https://t.me/x/1", Text: "Требуется курьер, график свободный. https://example.org/apply", Links: []string{"https://example.org/apply"}}
	in := jobResult()
	in.JobSubtype, in.PayPer, in.Confidence = "weird", "year", 0.95
	r, err := Validate(in, p, now)
	if err != nil {
		t.Fatal(err)
	}
	if r.Pay != 0 || r.JobSubtype != "parttime" || r.PayPer != "month" || r.Confidence != GuessedCap {
		t.Fatalf("validated %+v", r)
	}
	// job fields do not leak into other categories
	in = jobResult()
	in.Category = "grant"
	r, _ = Validate(in, p, now)
	if r.JobSubtype != "" || r.Pay != 0 || r.PayPer != "" {
		t.Fatalf("grant kept job fields %+v", r)
	}
}

func TestPayMentioned(t *testing.T) {
	cases := []struct {
		text string
		pay  float64
		want bool
	}{
		{"оплата 150 000 тг", 150000, true},
		{"зарплата 150000₸", 150000, true},
		{"от 150к", 150000, true},
		{"150 тыс. тенге", 150000, true},
		{"зарплата 200 000", 150000, false},
		// a longer number, a phone, a year or a date that merely contains the digits is not the pay
		{"зарплата 1500000", 150000, false},
		{"звоните +7 701 150 00 00", 150000, false},
		{"оплата 150 000 тг", 150000, true},
		{"в 2026 год набор", 2026, true},
		{"2026 год", 202, false},
		{"20.11.2026", 202, false},
		{"id 9150000", 150000, false},
		{"от 150 000 до 200 000 тг", 200000, true},
		{"от 1500к", 150000, false},
	}
	for _, c := range cases {
		if got := PayMentioned(c.text, c.pay); got != c.want {
			t.Errorf("PayMentioned(%q, %v) = %v", c.text, c.pay, got)
		}
	}
}

func TestWorkAndTravelAndSummer(t *testing.T) {
	// Work & Travel filed as a job / other: the title moves it to exchange with subtype workandtravel
	if c := Classify("job", "Work and Travel USA 2027", ""); c != "exchange" {
		t.Fatalf("category %s", c)
	}
	if c := Classify("other", "", "Программа Work&Travel"); c != "exchange" {
		t.Fatalf("category %s", c)
	}
	if c := Classify("grant", "Work and Travel грант"); c != "grant" {
		t.Fatalf("a grant stays %s", c)
	}
	r := Result{IsRelevant: true, Category: "exchange", TitleKK: "Work and Travel USA", TitleRU: "Work and Travel USA", Confidence: 0.8}
	raw, _ := Record(1, r, "s", "S", now, true, nil)
	if !containsAll(string(raw), `"subtype":"workandtravel"`, `"type":"mobility"`) {
		t.Fatalf("w&t %s", raw)
	}
	// summer school: opportunity of type intl, subtype exchange (Алмасу және саяхат)
	r = Result{IsRelevant: true, Category: "summer", TitleKK: "Жазғы мектеп", TitleRU: "Летняя школа", Confidence: 0.8}
	raw, _ = Record(2, r, "s", "S", now, true, nil)
	if !containsAll(string(raw), `"subtype":"exchange"`, `"type":"intl"`, `"category":"summer"`) {
		t.Fatalf("summer %s", raw)
	}
	if OppType("summer") != "intl" || OppSubtypeOf("summer") != "exchange" || OppSubtypeOf("grant", "Грант") != "" {
		t.Fatal("mapping")
	}
	if !slices.Contains(content.OppSubtypes, "workandtravel") || !slices.Contains(content.OppSubtypes, "exchange") {
		t.Fatal("content subtypes")
	}
}

func TestPrefilterJobsAndSummer(t *testing.T) {
	s := Source{Category: "job"}
	pad := " Подробности в сообщении, пишите нам сегодня."
	yes := []string{
		"Подработка для студентов в Астане, свободный график" + pad,
		"Требуется курьер, без опыта работы, оплата ежедневно" + pad,
		"Vacancy: part-time barista, flexible schedule, Almaty" + pad,
		"Жарты күн жұмыс студенттерге, тәжірибесіз қабылдаймыз" + pad,
		"Летняя школа по data science для студентов вузов" + pad,
		"Жазғы мектепке қатысыңыз, өтінімдер ашық" + pad,
		"Summer school in Vienna for undergraduate students" + pad,
		"Work and Travel USA 2027: открыт набор участников" + pad,
	}
	for _, x := range yes {
		if ok, why := Prefilter(post(x), s); !ok {
			t.Errorf("rejected %q: %s", x, why)
		}
	}
	// job words are chatter on a scholarship channel; summer programs count everywhere
	if ok, _ := Prefilter(post("Требуется курьер, без опыта работы, оплата ежедневно"+pad), Source{Category: "scholarship"}); ok {
		t.Error("job words passed a scholarship source")
	}
	if ok, _ := Prefilter(post("Summer school in Vienna for undergraduate students"+pad), Source{Category: "scholarship"}); !ok {
		t.Error("summer school rejected")
	}
	// our own job posts are never collected again
	if ok, why := Prefilter(post("Курьер на подработку https://siva.kz/job/feed-12 Подробности в сообщении тут"), s); ok || why != "own feed post" {
		t.Errorf("own job post: %v %s", ok, why)
	}
	if ok, _ := Prefilter(post("Сегодня в городе хорошая погода и мы гуляли по набережной весь день"), s); ok {
		t.Error("chatter passed")
	}
}

func TestEditJobSubtype(t *testing.T) {
	old := map[string]any{"title_kk": "Курьер", "category": "job", "job_subtype": "parttime"}
	next, err := edit(old, map[string]any{"job_subtype": "fulltime"}, "2026-11-14")
	if err != nil || next["job_subtype"] != "fulltime" {
		t.Fatalf("edit %v %v", next, err)
	}
	if _, err := edit(old, map[string]any{"job_subtype": "weekend"}, "2026-11-14"); err == nil {
		t.Fatal("unknown subtype accepted")
	}
	// moving an item into the job category by hand is allowed
	if next, err = edit(map[string]any{"title_kk": "X", "category": "other"}, map[string]any{"category": "job"}, "2026-11-14"); err != nil || next["category"] != "job" {
		t.Fatalf("edit %v %v", next, err)
	}
}

func TestJobSourcesInRegistry(t *testing.T) {
	list, err := LoadRegistry("../../feeds/sources.yaml")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"tg-rabota-astana": false, "tg-almaty-rabota": false, "rss-hh-kz-podrabotka": false, "rss-hh-kz-stazher": false}
	for _, s := range list {
		if _, ok := want[s.ID]; !ok {
			continue
		}
		want[s.ID] = true
		if s.Trust == "high" {
			t.Errorf("%s: a generic job source must not publish itself", s.ID)
		}
		if s.Kind == KindRSS && !strings.HasPrefix(s.URL, "https://hh.kz/search/vacancy/rss?") {
			t.Errorf("%s url %q", s.ID, s.URL)
		}
	}
	for id, ok := range want {
		if !ok {
			t.Errorf("source %s missing", id)
		}
	}
}
