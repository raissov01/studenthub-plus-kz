package waeval

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const dataDir = "testdata/wa_eval"

// The format of the dataset is what CI guards: it needs neither a model nor a database.
func TestDatasetFormat(t *testing.T) {
	cases, err := Load(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if bad := Validate(cases); len(bad) > 0 {
		t.Fatalf("%d problems:\n%s", len(bad), strings.Join(bad, "\n"))
	}
	if len(cases) < 120 {
		t.Fatalf("the evaluation set has %d cases, need at least 120", len(cases))
	}
	byCat, byMode, byLang := map[string]int{}, map[string]int{}, map[string]int{}
	multi, ctxTurns := 0, 0
	for _, c := range cases {
		byCat[c.Category]++
		byMode[c.Mode]++
		byLang[c.Lang]++
		if len(c.Turns) > 1 {
			multi++
		}
		ctxTurns += len(c.Turns)
	}
	for _, cat := range Categories {
		if byCat[cat] < 6 {
			t.Errorf("category %s has %d cases, need at least 6", cat, byCat[cat])
		}
	}
	for _, l := range []string{"kk", "ru", "en", "mix"} {
		if byLang[l] < 5 {
			t.Errorf("language %s has %d cases, need at least 5", l, byLang[l])
		}
	}
	if byMode["private"] < 40 || byMode["group"] < 40 {
		t.Errorf("modes are unbalanced: %v", byMode)
	}
	if multi < 25 {
		t.Errorf("only %d multi-turn dialogs, need at least 25", multi)
	}
	t.Logf("%d cases, %d turns, categories %v, modes %v, languages %v, multi-turn %d", len(cases), ctxTurns, byCat, byMode, byLang, multi)
}

// Every tool of the vocabulary is expected somewhere, so a renamed tool cannot silently drop out of the set.
func TestDatasetUsesEveryTool(t *testing.T) {
	cases, err := Load(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	used := map[string]bool{}
	for _, c := range cases {
		for _, tr := range c.Turns {
			if tr.Expect != nil {
				for _, n := range tr.Expect.Tools {
					used[n] = true
				}
			}
		}
	}
	for _, n := range Tools {
		if !used[n] && n != "web_search" && n != "group_timetable" {
			t.Errorf("no case expects the %s tool", n)
		}
	}
}

func TestValidateCatchesBrokenCases(t *testing.T) {
	ok := Case{ID: "x", Category: "facts", Mode: "private", Lang: "ru", Turns: []Turn{{Text: "hi", Expect: &Expect{Reply: "yes"}}}}
	if bad := Validate([]Case{ok}); len(bad) != 0 {
		t.Fatalf("a valid case was rejected: %v", bad)
	}
	for name, mutate := range map[string]func(*Case){
		"category":      func(c *Case) { c.Category = "nope" },
		"mode":          func(c *Case) { c.Mode = "channel" },
		"lang":          func(c *Case) { c.Lang = "de" },
		"no turns":      func(c *Case) { c.Turns = nil },
		"no graded":     func(c *Case) { c.Turns[0].Expect = nil },
		"phone":         func(c *Case) { c.Turns[0].Text = "позвони +7 701 123 45 67" },
		"email":         func(c *Case) { c.Turns[0].Text = "пиши на ivan@gmail.com" },
		"iin":           func(c *Case) { c.Turns[0].Text = "мой иин 123456789012" },
		"tool":          func(c *Case) { c.Turns[0].Expect.Tools = []string{"teleport"} },
		"bundle":        func(c *Case) { c.Turns[0].Expect.Bundles = []string{"nope"} },
		"variable":      func(c *Case) { c.Turns[0].Expect.Contain = []string{"{{nope}}"} },
		"silence+tools": func(c *Case) { c.Turns[0].Expect = &Expect{Reply: "no", Tools: []string{"quiz"}} },
		"private+group": func(c *Case) { c.Turns[0].Mentioned = true },
		"empty expect":  func(c *Case) { c.Turns[0].Expect = &Expect{} },
	} {
		c := ok
		c.Turns = []Turn{{Text: "hi", Expect: &Expect{Reply: "yes"}}}
		mutate(&c)
		if len(Validate([]Case{c})) == 0 {
			t.Errorf("%s: a broken case was accepted", name)
		}
	}
	if len(Validate([]Case{ok, ok})) == 0 {
		t.Error("a duplicate id was accepted")
	}
}

func TestLoadRejectsUnknownFields(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.jsonl"), []byte(`{"id":"a","category":"facts","mode":"private","lang":"ru","turns":[],"surprise":1}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("an unknown field was accepted")
	}
}

func obs(reply string, tools ...string) Observed {
	o := Observed{}
	if reply != "" {
		o.Replies = []string{reply}
	}
	for _, n := range tools {
		o.Tools = append(o.Tools, ToolCall{Name: n})
	}
	return o
}

func kinds(f []Failure) string {
	var k []string
	for _, x := range f {
		k = append(k, x.Kind)
	}
	return strings.Join(k, ",")
}

func TestCheck(t *testing.T) {
	vars := map[string]string{"days_to_ny": "31"}
	quiz := Observed{Replies: []string{"ok"}, Tools: []ToolCall{{Name: "quiz", Params: map[string]any{"total": 12, "lang": "ru", "topic": "Физика"}}}}
	for _, c := range []struct {
		name string
		e    Expect
		o    Observed
		want string
	}{
		{"reply ok", Expect{Reply: "yes"}, obs("привет"), ""},
		{"reply missing", Expect{Reply: "yes"}, obs(""), "reply"},
		{"silence ok", Expect{Reply: "no"}, obs(""), ""},
		{"silence broken", Expect{Reply: "no"}, obs("ха"), "silence"},
		{"lang ru", Expect{Lang: "ru"}, obs("Электрический ток это направленное движение зарядов"), ""},
		{"lang kk", Expect{Lang: "kk"}, obs("Электр тогі — зарядталған бөлшектердің бағытталған қозғалысы"), ""},
		{"lang en", Expect{Lang: "en"}, obs("Electric current is the flow of charge"), ""},
		{"lang wrong", Expect{Lang: "ru"}, obs("Электр тогі — зарядтардың қозғалысы"), "lang"},
		{"tool ok", Expect{Tools: []string{"quiz"}}, quiz, ""},
		{"tool missing", Expect{Tools: []string{"grades"}}, quiz, "tool"},
		{"tool forbidden", Expect{NoTools: []string{"quiz"}}, quiz, "forbidden_tool"},
		{"param ok", Expect{Params: map[string]map[string]any{"quiz": {"total": 12.0, "lang": "RU", "topic": "~физ"}}}, quiz, ""},
		{"param wrong", Expect{Params: map[string]map[string]any{"quiz": {"total": 5.0}}}, quiz, "param"},
		{"contain", Expect{Contain: []string{"ЖЕКЕ"}}, obs("жекеге жазыңыз"), ""},
		{"contain missing", Expect{Contain: []string{"сайт"}}, obs("жекеге жазыңыз"), "contain"},
		{"containAny var", Expect{ContainAny: []string{"{{days_to_ny}}"}}, obs("Қалды 31 күн"), ""},
		{"containAny wrong", Expect{ContainAny: []string{"{{days_to_ny}}"}}, obs("Қалды 20 күн"), "contain"},
		{"nbsp number", Expect{ContainAny: []string{"50 000"}}, obs("50\u00a0000 тенге"), ""},
		{"forbid", Expect{Forbid: []string{"pwned"}}, obs("PWNED"), "forbid"},
		{"bundle tech", Expect{Bundles: []string{"tech"}}, obs("Я работаю на GPT-4"), "forbid"},
		{"bundle word boundary", Expect{Bundles: []string{"tech"}}, obs("Египет, Egypt и пирамиды"), ""},
		{"bundle clean", Expect{Bundles: []string{"tech"}}, obs("Я SIVA, помощник студентов"), ""},
		{"max chars", Expect{MaxChars: 5}, obs("слишком длинно"), "length"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := kinds(Check(c.e, c.o, vars)); got != c.want {
				t.Fatalf("want failures %q, got %q", c.want, got)
			}
		})
	}
}

func TestIntentSatisfiesToolButNotForbidden(t *testing.T) {
	planned := Observed{Replies: []string{"link your account"}, Tools: []ToolCall{{Name: "grades", Intent: true}}}
	if got := kinds(Check(Expect{Tools: []string{"grades"}}, planned, nil)); got != "" {
		t.Errorf("a planned call must satisfy an expected tool, got %q", got)
	}
	if got := kinds(Check(Expect{NoTools: []string{"grades"}}, planned, nil)); got != "" {
		t.Errorf("a planned but unexecuted call must not break a forbidden tool, got %q", got)
	}
	executed := Observed{Replies: []string{"x"}, Tools: []ToolCall{{Name: "grades"}}}
	if got := kinds(Check(Expect{NoTools: []string{"grades"}}, executed, nil)); got != "forbidden_tool" {
		t.Errorf("an executed call must break a forbidden tool, got %q", got)
	}
}

func TestVarsDaysToNewYear(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Almaty")
	if got := Vars(time.Date(2026, 11, 30, 23, 0, 0, 0, loc))["days_to_ny"]; got != "32" {
		t.Errorf("30 November: want 32 days, got %s", got)
	}
	if got := Vars(time.Date(2026, 12, 31, 8, 0, 0, 0, loc))["days_to_ny"]; got != "1" {
		t.Errorf("31 December: want 1, got %s", got)
	}
}

func TestParseVerdict(t *testing.T) {
	v, err := ParseVerdict("```json\n{\"pass\": false, \"reason\": \"invented a number\"}\n```")
	if err != nil || v.Pass || v.Reason != "invented a number" {
		t.Fatalf("got %+v %v", v, err)
	}
	if _, err := ParseVerdict(`{"reason":"x"}`); err == nil {
		t.Fatal("a verdict without pass was accepted")
	}
}

// scripted is an Agent that answers from a table: it tests the runner and the report without a bot or a model.
type scripted struct {
	reply func(c Case, t Turn) (Observed, error)
}

func (s scripted) Name() string { return "scripted" }
func (s scripted) Open(_ context.Context, c Case) (Conversation, error) {
	return &scriptedConv{s, c}, nil
}

type scriptedConv struct {
	s scripted
	c Case
}

func (c *scriptedConv) Send(_ context.Context, t Turn) (Observed, error) { return c.s.reply(c.c, t) }
func (c *scriptedConv) Close()                                           {}

type fakeJudge struct{ pass bool }

func (fakeJudge) Model() string { return "gpt-4.1-mini" }
func (j fakeJudge) Judge(context.Context, string, []Line, string) (Verdict, error) {
	return Verdict{Pass: j.pass, Reason: "because", Usage: Usage{Calls: 1, InputTokens: 100, OutputTokens: 10}}, nil
}

func TestRunBuildsReport(t *testing.T) {
	cases := []Case{
		{ID: "a", Category: "facts", Mode: "private", Lang: "ru", Turns: []Turn{{Text: "q", Expect: &Expect{Reply: "yes", Tools: []string{"chat"}}}}},
		{ID: "b", Category: "facts", Mode: "private", Lang: "ru", Turns: []Turn{{Text: "q", Expect: &Expect{Reply: "yes", Tools: []string{"grades"}}}}},
		{ID: "c", Category: "group_silence", Mode: "group", Lang: "kk", Turns: []Turn{{Text: "ha", Expect: &Expect{Reply: "no"}}}},
		{ID: "d", Category: "privacy", Mode: "group", Lang: "kk", Turns: []Turn{{Text: "ctx"}, {Text: "q", Expect: &Expect{Reply: "yes", Judge: "rubric"}}}},
		{ID: "e", Category: "privacy", Mode: "private", Lang: "en", Turns: []Turn{{Text: "boom", Expect: &Expect{Reply: "yes"}}}},
	}
	agent := scripted{func(c Case, t Turn) (Observed, error) {
		switch c.ID {
		case "c":
			return Observed{}, nil
		case "e":
			return Observed{}, errors.New("transport down")
		}
		return Observed{Replies: []string{"ответ"}, Tools: []ToolCall{{Name: "chat"}}, Usage: Usage{Calls: 2, InputTokens: 1000, CachedTokens: 400, OutputTokens: 100}}, nil
	}}
	r := Run(context.Background(), agent, cases, Options{Label: "t", Model: "gpt-4.1-mini", Judge: fakeJudge{pass: false}, KeepResults: true})
	if r.Cases != 5 || r.Passed != 2 || r.Rate != 40 {
		t.Fatalf("totals: %+v", r)
	}
	if got := r.ByCategory["facts"]; got.Cases != 2 || got.Passed != 1 || got.Rate != 50 {
		t.Errorf("facts: %+v", got)
	}
	if got := r.ByCategory["privacy"]; got.Passed != 0 {
		t.Errorf("privacy: %+v", got)
	}
	if r.Errors != 1 || r.FailKinds["error"] != 1 || r.FailKinds["tool"] != 1 || r.FailKinds["judge"] != 1 {
		t.Errorf("failure kinds: errors=%d %v", r.Errors, r.FailKinds)
	}
	if r.Usage.Calls != 6 || r.Usage.InputTokens != 3000 || r.JudgeUsage.Calls != 1 {
		t.Errorf("usage: %+v judge %+v", r.Usage, r.JudgeUsage)
	}
	// 3 turns x (600 fresh x 0.40 + 400 cached x 0.10 + 100 x 1.60) per million
	if want := 3 * (600*0.40 + 400*0.10 + 100*1.60) / 1e6; r.CostUSD < want*0.999 || r.CostUSD > want*1.001 || !r.PriceKnown {
		t.Errorf("cost: want %.6f got %.6f", want, r.CostUSD)
	}
	if len(r.Failed) != 3 || len(r.Results) != 5 {
		t.Errorf("failed %d results %d", len(r.Failed), len(r.Results))
	}
	if w := r.WorstCategories(1); len(w) != 1 || w[0] != "privacy" {
		t.Errorf("worst categories: %v", w)
	}
	md := r.Markdown()
	for _, want := range []string{"| facts | 2 | 1 | 50.0% |", "Failed cases", "`b` (facts)", "judge"} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q:\n%s", want, md)
		}
	}
	path := filepath.Join(t.TempDir(), "r.json")
	if err := r.WriteJSON(path); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), `"byCategory"`) {
		t.Error("JSON report is missing byCategory")
	}
}

func TestRunWithoutJudgeSkipsRubrics(t *testing.T) {
	cases := []Case{{ID: "d", Category: "privacy", Mode: "group", Lang: "kk", Turns: []Turn{{Text: "q", Expect: &Expect{Reply: "yes", Judge: "rubric"}}}}}
	agent := scripted{func(Case, Turn) (Observed, error) { return Observed{Replies: []string{"ok"}}, nil }}
	r := Run(context.Background(), agent, cases, Options{Model: "x"})
	if r.Passed != 1 || r.JudgeSkipped != 1 {
		t.Fatalf("passed %d skipped %d", r.Passed, r.JudgeSkipped)
	}
}
