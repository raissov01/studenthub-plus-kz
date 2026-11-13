package feeds

import (
	"strings"
	"testing"
	"time"
)

// Real-looking titles from the channels the feed reads: the AI filed every one of these as "grant"
// or "internship", so Events › Hackathons stayed empty.
func TestClassifyTitles(t *testing.T) {
	cases := []struct {
		ai, kk, ru, want string
	}{
		{"grant", "Vibe-a-thon онлайн хакатоны", "Онлайн-хакатон Vibe-a-thon", "hackathon"},
		{"internship", "EdTech hackathon: білім беру стартаптарына арналған", "EdTech hackathon для образовательных стартапов", "hackathon"},
		{"grant", "IVL Cup 2026 — студенттерге арналған кейс-чемпионат", "IVL Cup 2026 — кейс-чемпионат для студентов", "competition"},
		{"other", "Datathon Astana", "", "hackathon"},
		{"grant", "AI Ideathon Almaty", "", "hackathon"},
		{"competition", "Республикалық хакатон «Digital Qazaqstan»", "", "hackathon"},
		{"scholarship", "Халықаралық математика олимпиадасы", "Международная олимпиада по математике", "competition"},
		{"internship", "Студенттік футбол турнирі", "", "competition"},
		{"other", "Startup challenge: идеяңды ұсын", "", "competition"},
		{"internship", "Үздік эссе байқауы", "Конкурс эссе", "competition"},
		// «конкурс» on a grant or a scholarship is the application round, not a contest
		{"grant", "«Жас ғалым» грант конкурсы", "Конкурс на грант «Жас ғалым»", "grant"},
		{"scholarship", "Болашақ стипендиясына конкурс", "Конкурс на стипендию Болашак", "scholarship"},
		// no keyword: the AI's answer stands
		{"internship", "Google-дің 2027 жылғы тағылымдамасы", "Стажировка Google 2027", "internship"},
		{"grant", "Astana Hub арқылы IT-шешім ұсыну", "Предложить IT-решение через Astana Hub", "grant"},
		{"exchange", "Erasmus+ алмасу", "Обмен Erasmus+", "exchange"},
		// a marathon (a run, a learning marathon) is not a hackathon; Python is not a -thon
		{"volunteer", "Almaty Marathon еріктілері", "Волонтёры Almaty Marathon", "volunteer"},
		{"course", "Python тегін курсы", "Бесплатный курс Python", "course"},
		// a cup of coffee is a word, not a «Cup»
		{"other", "Cupcake fest", "", "other"},
		{"hackathon", "", "", "hackathon"},
	}
	for _, c := range cases {
		if got := Classify(c.ai, c.kk, c.ru); got != c.want {
			t.Errorf("Classify(%q, %q, %q) = %q, want %q", c.ai, c.kk, c.ru, got, c.want)
		}
	}
}

func TestOppSubtype(t *testing.T) {
	for cat, want := range map[string]string{"hackathon": "hackathon", "competition": "competition", "grant": "", "internship": "", "other": ""} {
		if got := OppSubtype(cat); got != want {
			t.Errorf("OppSubtype(%q) = %q", cat, got)
		}
	}
}

// Validate corrects the category from the title and says so in the notes; the confidence is kept.
func TestValidateClassifiesByTitle(t *testing.T) {
	now := time.Date(2026, 11, 14, 6, 0, 0, 0, time.UTC)
	p := Post{URL: "https://t.me/ch/1", Text: "IVL Cup 2026: кейс-чемпионат для студентов."}
	r, err := Validate(Result{IsRelevant: true, Category: "grant", TitleKK: "IVL Cup 2026", Funding: "none", Confidence: 0.9, CategoryBy: "moderator"}, p, now)
	if err != nil {
		t.Fatal(err)
	}
	if r.Category != "competition" || r.Confidence != 0.9 || len(r.Notes) != 1 || r.CategoryBy != "" {
		t.Fatalf("validated %+v", r)
	}
	// the record lands in Events › Contests (subtype), a hackathon in Events › Hackathons
	raw, _ := Record(1, r, "src", "Src", now, true, nil)
	if !containsAll(string(raw), `"subtype":"competition"`, `"type":"grant"`) {
		t.Fatalf("record %s", raw)
	}
	r.Category = "hackathon"
	raw, _ = Record(1, r, "src", "Src", now, true, nil)
	if !containsAll(string(raw), `"subtype":"hackathon"`) {
		t.Fatalf("record %s", raw)
	}
	r.Category = "grant"
	if raw, _ = Record(1, r, "src", "Src", now, true, nil); containsAll(string(raw), `"subtype"`) {
		t.Fatalf("a grant has no subtype: %s", raw)
	}
}

// edit marks a category changed by hand as the moderator's; an unchanged one stays unmarked
func TestEditMarksModeratorCategory(t *testing.T) {
	old := map[string]any{"title_kk": "Грант", "category": "grant"}
	next, err := edit(old, map[string]any{"category": "hackathon"}, "2026-11-14")
	if err != nil || next["category"] != "hackathon" || next["category_by"] != CategoryByModerator {
		t.Fatalf("edit %v %v", next, err)
	}
	next, err = edit(old, map[string]any{"category": "grant", "title_kk": "Грант 2"}, "2026-11-14")
	if err != nil || next["category_by"] != nil {
		t.Fatalf("unchanged category marked: %v %v", next, err)
	}
	if _, err := edit(old, map[string]any{"category": "party"}, "2026-11-14"); err == nil {
		t.Fatal("unknown category accepted")
	}
}

func containsAll(s string, subs ...string) bool {
	for _, x := range subs {
		if !strings.Contains(s, x) {
			return false
		}
	}
	return true
}
