package feeds

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/content"
)

// every section gets only its own items: realistic titles from the registry's sources, the category
// the AI might have answered, the category the deterministic check must leave
func TestClassifySections(t *testing.T) {
	cases := []struct {
		ai, title, want string
	}{
		// hh.kz: sales "trainee" ads are jobs, real internships stay
		{"internship", "Менеджер по продажам (стажёр)", "job"},
		{"internship", "Стажёр продавца-консультанта", "job"},
		{"internship", "Курьер-стажёр на заказы", "job"},
		{"internship", "Software QA Engineer/Intern (AI-Powered)", "internship"},
		{"job", "Стажировка в отделе аналитики Kaspi", "internship"},
		{"job", "Intern Data Analyst, Astana", "internship"},
		{"other", "Тағылымдама: деректер талдаушысы", "internship"},
		{"internship", "Подработка для студентов: оператор call-центра", "job"},
		{"other", "Подработка в Астане, свободный график", "job"},
		{"other", "Жарты күн жұмыс, тәжірибесіз", "job"},
		{"job", "Курьер на подработку", "job"},
		// summer vs internship
		{"internship", "Летняя школа по искусственному интеллекту", "summer"},
		{"other", "Жазғы мектеп: Data Science", "summer"},
		{"course", "Hansen Summer Institute on Leadership", "summer"},
		{"exchange", "Summer school in Vienna 2027", "summer"},
		{"summer", "Summer Internship at Kaspi.kz", "internship"},
		{"summer", "Paid summer internship, CERN", "research"},
		// Work & Travel: exchange (subtype workandtravel is set when the record is built)
		{"job", "Work and Travel USA 2027: набор открыт", "exchange"},
		{"summer", "Work&Travel: летняя программа", "exchange"},
		{"other", "Воркэнд Трэвел для студентов", "exchange"},
		{"internship", "Work and Travel USA — сезонная работа", "exchange"},
		// academic mobility
		{"exchange", "Erasmus+: семестр за рубежом для студентов КазНУ", "mobility"},
		{"exchange", "Обмен на семестр в партнёрском вузе Польши", "mobility"},
		{"exchange", "Erasmus+ алмасу", "exchange"},
		{"other", "Курс по Python на весь семестр", "other"},
		{"conference", "Конференция по итогам семестра", "conference"},
		{"other", "Академическая мобильность в Германии", "mobility"},
		{"exchange", "Академиялық ұтқырлық бағдарламасы", "mobility"},
		{"exchange", "Semester abroad at TU Berlin", "mobility"},
		{"exchange", "Youth cultural exchange in Japan", "exchange"},
		// reviewer cases: vacancies stay vacancies
		{"job", "Стажёр бухгалтера", "job"},
		{"job", "Стажёр в агентство недвижимости", "job"},
		{"internship", "Стажёр в агентство недвижимости", "job"},
		{"internship", "Sales trainee, Almaty", "job"},
		{"internship", "Вакансия стажёра в отдел аналитики", "internship"},
		{"course", "Part-time MBA course", "course"},
		{"job", "Вожатый в летний лагерь", "job"},
		{"other", "Network travel booking intern", "internship"},
		{"grant", "Work and Travel грант", "grant"},
		// scholarships and grants
		{"grant", "DAAD fellowship, fully funded", "scholarship"},
		{"other", "Стипендия Правительства Республики Корея (GKS)", "scholarship"},
		{"grant", "Chevening Scholarship 2027", "scholarship"},
		{"grant", "Грант на развитие студенческого стартапа", "grant"},
		{"scholarship", "Болашақ бағдарламасы", "scholarship"},
		// hackathons and contests keep winning over the rest
		{"internship", "Astana Hub Hackathon 2026", "hackathon"},
		{"grant", "IVL Cup 2026: кейс-чемпионат", "competition"},
		{"scholarship", "Олимпиада по математике для студентов", "olympiad"},
		// the new academic / abroad sections
		{"competition", "Республиканская олимпиада по физике", "olympiad"},
		{"other", "International Olympiad in Informatics", "olympiad"},
		{"other", "Олимпийские игры: набор волонтёров", "other"},
		{"hackathon", "Олимпиада и хакатон AI Cup", "hackathon"},
		{"other", "Youth Leadership Camp in Korea 2027", "camp"},
		{"summer", "Летний лагерь для молодёжи в Германии", "camp"},
		{"exchange", "Международный языковой лагерь в Турции", "camp"},
		{"other", "Жазғы лагерь: ағылшын тілі", "camp"},
		{"course", "IT bootcamp: Python за 3 месяца", "course"},
		{"course", "Буткемп по data science", "course"},
		{"internship", "Camp counselor internship", "internship"},
		{"exchange", "Camp America: Work and Travel", "exchange"},
		{"conference", "Youth Summit Astana 2027", "summit"},
		{"other", "Model UN Almaty 2027", "summit"},
		{"conference", "Молодёжный форум «Digital Bridge»", "summit"},
		{"conference", "Global Education Summit", "summit"},
		{"conference", "Научная молодёжная конференция", "conference"},
		{"conference", "Международный симпозиум по физике", "conference"},
		{"internship", "Summer research program at ETH Zurich", "research"},
		{"scholarship", "DAAD research fellowship for undergraduates", "research"},
		{"other", "Undergraduate research program REU 2027", "research"},
		{"other", "Научно-исследовательская программа для студентов", "research"},
		{"internship", "Market research intern, Almaty", "internship"},
		{"internship", "User research intern at Kaspi", "internship"},
		{"grant", "Research grant for a startup idea", "grant"},
		// untouched
		{"conference", "Форум молодёжи Central Asia 2026", "conference"},
		{"volunteer", "Волонтёры на международный форум", "volunteer"},
		{"startup", "Акселератор Astana Hub: набор", "startup"},
	}
	for _, c := range cases {
		if got := Classify(c.ai, c.title); got != c.want {
			t.Errorf("Classify(%s, %q) = %s, want %s", c.ai, c.title, got, c.want)
		}
	}
	// the record of each section lands in its place
	for _, c := range []struct{ cat, title, typ, sub string }{
		{"exchange", "Work and Travel USA 2027", "mobility", "workandtravel"},
		{"summer", "Летняя школа", "intl", "exchange"},
		{"mobility", "Erasmus+ семестр за рубежом", "mobility", ""},
		{"mobility", "Work and Travel USA", "mobility", "workandtravel"},
		{"grant", "Work and Travel грант", "grant", ""},
		{"scholarship", "Work and Travel stipend", "grant", ""},
		{"scholarship", "Chevening", "grant", ""},
		{"internship", "Стажировка", "company", ""},
		{"camp", "Youth Leadership Camp", "intl", "camp"},
		{"summit", "Youth Summit", "intl", "summit"},
		{"research", "Summer research program", "intl", "research"},
		{"olympiad", "Олимпиада по физике", "grant", "competition"},
	} {
		raw, _ := Record(1, Result{Category: c.cat, TitleKK: c.title, TitleRU: c.title}, "s", "S", now, true, nil)
		var o content.Opportunity
		if err := json.Unmarshal(raw, &o); err != nil || o.Type != c.typ || o.Subtype != c.sub {
			t.Errorf("%s: type %q subtype %q (%v)", c.cat, o.Type, o.Subtype, err)
		}
	}
}

// the AI's wrong answer is overridden inside Validate, and a note says so
func TestValidateOverridesSectionByTitle(t *testing.T) {
	p := Post{URL: "https://t.me/x/1", Text: "Менеджер по продажам (стажёр). Оплата 200 000 тг, обучение за счёт компании."}
	r, err := Validate(Result{IsRelevant: true, Category: "internship", TitleKK: "Менеджер по продажам (стажёр)", Confidence: 0.9, Pay: 200000, PayPer: "month"}, p, now)
	if err != nil || r.Category != "job" || r.JobSubtype != "parttime" || r.Pay != 200000 || len(r.Notes) == 0 {
		t.Fatalf("validated %+v %v", r, err)
	}
}

// One category, one place: every category the AI may return maps to exactly one opportunity type and at most one
// subtype that /api/content accepts, so an item is never listed under two sections.
func TestPlaceIsSingleAndValid(t *testing.T) {
	for _, c := range Categories {
		if IsJob(c) {
			continue
		}
		typ, sub := Place(c, "Programme")
		if !slices.Contains(content.OppTypes, typ) {
			t.Errorf("%s: type %q is not an opportunity type", c, typ)
		}
		if sub != "" && !slices.Contains(content.OppSubtypes, sub) {
			t.Errorf("%s: subtype %q is not an opportunity subtype", c, sub)
		}
	}
}

func TestPracticeIsItsOwnPlace(t *testing.T) {
	cases := []struct{ cat, title, want string }{
		{"internship", "Производственная практика для студентов 3 курса", "practice"},
		{"other", "Өндірістік тәжірибе: ақпараттық технологиялар", "practice"},
		{"internship", "Summer Internship at Kaspi", "internship"},
		{"internship", "Молодёжная практика в акимате", "internship"},
		{"internship", "Student research programme at CERN", "research"},
	}
	for _, c := range cases {
		got := Classify(c.cat, c.title)
		if got != c.want {
			t.Errorf("%q: category %q, want %q", c.title, got, c.want)
		}
	}
	typ, sub := Place("practice", "x")
	if typ != "company" || sub != "practice" {
		t.Errorf("practice placed at %s/%s", typ, sub)
	}
	if typ, sub := Place("conference", "x"); typ != "intl" || sub != "conference" {
		t.Errorf("conference placed at %s/%s", typ, sub)
	}
	// a scholarship that mentions an internship stays a scholarship-money item: one primary category
	if got := Classify("scholarship", "Стипендия на стажировку в Германии"); got == "internship" || got == "practice" {
		t.Errorf("scholarship became %q", got)
	}
}
