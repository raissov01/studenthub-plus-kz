package alerts

import (
	"slices"
	"strings"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/content"
)

// Scopes: everything, vacancies only, opportunities (internships, grants, feed items) only.
var Scopes = []string{"all", "jobs", "opps"}

// Pays: paid (a job with pay, a funded opportunity) or unpaid.
var Pays = []string{"paid", "unpaid"}

// Tags a job filter may ask for (content JobTags + «evening», see b2b.JobTags).
var Tags = []string{"noexp", "daily", "remote", "near", "evening"}

// Filters narrow a saved search. Zero values mean «any». The same rules are in frontend/src/lib/alerts.ts.
type Filters struct {
	// Category: an opportunity type or subtype (content.OppTypes / OppSubtypes) or a job subtype (JobSubtypes).
	Category string `json:"category,omitempty"`
	City     string `json:"city,omitempty"`
	Pay      string `json:"pay,omitempty"`
	// NoExp: jobs tagged «без опыта»; opportunities that ask for no skills.
	NoExp bool `json:"noExp,omitempty"`
	// DeadlineDays: only items whose deadline is within this many days (1..365).
	DeadlineDays int `json:"deadlineDays,omitempty"`
	// Tags: every one must be on the job («evening», «remote», ...); an opportunity matches only «remote» (city remote).
	Tags []string `json:"tags,omitempty"`
}

// Search is what a student saved.
type Search struct {
	Query   string  `json:"query"`
	Scope   string  `json:"scope"`
	Filters Filters `json:"filters"`
}

// Item is one /api/content record in its JSON shape.
type Item struct {
	Kind string         // "jobs" | "opportunities"
	ID   string         // the record id
	Rec  map[string]any // decoded JSON
}

// Key is the item's stable key ("jobs:b2b-3").
func (it Item) Key() string { return it.Kind + ":" + it.ID }

func str(m map[string]any, k string) string { s, _ := m[k].(string); return s }

func bi(m map[string]any, k string) (string, string) {
	o, _ := m[k].(map[string]any)
	return str(o, "kk"), str(o, "ru")
}

func strs(v any) []string {
	arr, _ := v.([]any)
	out := make([]string, 0, len(arr))
	for _, x := range arr {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// Title is the item's title in the language (ru falls back to kk).
func (it Item) Title(lang string) string {
	kk, ru := bi(it.Rec, "title")
	if lang == "ru" && ru != "" {
		return ru
	}
	if kk == "" {
		return ru
	}
	return kk
}

// queryMatches: every word of the query is somewhere in title, organisation or description (kk or ru),
// case-insensitive — the frontend's lib/search.ts matches().
func queryMatches(q string, it Item) bool {
	words := strings.Fields(strings.ToLower(q))
	if len(words) == 0 {
		return true
	}
	var parts []string
	for _, k := range []string{"title", "org", "desc"} {
		kk, ru := bi(it.Rec, k)
		parts = append(parts, kk, ru)
	}
	hay := strings.ToLower(strings.Join(parts, " "))
	for _, w := range words {
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return true
}

func daysUntil(deadline, today string) (int, bool) {
	d, err1 := time.Parse("2006-01-02", deadline)
	t, err2 := time.Parse("2006-01-02", today)
	if err1 != nil || err2 != nil {
		return 0, false
	}
	return int(d.Sub(t).Hours() / 24), true
}

// Matches reports whether the item satisfies the search on day today (YYYY-MM-DD, Almaty).
func Matches(s Search, it Item, today string) bool {
	job := it.Kind == "jobs"
	switch s.Scope {
	case "jobs":
		if !job {
			return false
		}
	case "opps":
		if it.Kind != "opportunities" {
			return false
		}
	}
	f := s.Filters
	if f.Category != "" {
		if job {
			sub := str(it.Rec, "subtype")
			if sub == "" {
				sub = "parttime"
			}
			if sub != f.Category {
				return false
			}
		} else if str(it.Rec, "type") != f.Category && str(it.Rec, "subtype") != f.Category {
			return false
		}
	}
	if f.City != "" && str(it.Rec, "city") != f.City {
		return false
	}
	if f.Pay != "" {
		var paid bool
		if job {
			pay, _ := it.Rec["pay"].(float64)
			paid = pay > 0
		} else {
			paid, _ = it.Rec["funded"].(bool)
		}
		if paid != (f.Pay == "paid") {
			return false
		}
	}
	if f.NoExp {
		if job {
			if !slices.Contains(strs(it.Rec["tags"]), "noexp") {
				return false
			}
		} else {
			req, _ := it.Rec["req"].(map[string]any)
			if len(strs(req["skills"])) > 0 {
				return false
			}
		}
	}
	if len(f.Tags) > 0 {
		if job {
			tags := strs(it.Rec["tags"])
			for _, t := range f.Tags {
				if !slices.Contains(tags, t) {
					return false
				}
			}
		} else if len(f.Tags) != 1 || f.Tags[0] != "remote" || str(it.Rec, "city") != "remote" {
			return false
		}
	}
	if f.DeadlineDays > 0 {
		left, ok := daysUntil(str(it.Rec, "deadline"), today)
		if !ok || left < 0 || left > f.DeadlineDays {
			return false
		}
	}
	return queryMatches(s.Query, it)
}

// valid reports whether the search is well formed (the API answers 400 otherwise).
func (s *Search) valid() bool {
	s.Query = strings.Join(strings.Fields(s.Query), " ")
	if s.Scope == "" {
		s.Scope = "all"
	}
	if len([]rune(s.Query)) > 100 || strings.ContainsRune(s.Query, 0) || !slices.Contains(Scopes, s.Scope) {
		return false
	}
	f := &s.Filters
	if f.Category != "" && !slices.Contains(content.OppTypes, f.Category) && !slices.Contains(content.OppSubtypes, f.Category) && !slices.Contains(content.JobSubtypes, f.Category) {
		return false
	}
	if f.City != "" && !slices.Contains(content.Cities, f.City) {
		return false
	}
	if f.Pay != "" && !slices.Contains(Pays, f.Pay) {
		return false
	}
	if f.DeadlineDays < 0 || f.DeadlineDays > 365 {
		return false
	}
	if len(f.Tags) > len(Tags) {
		return false
	}
	seen := map[string]bool{}
	for _, t := range f.Tags {
		if !slices.Contains(Tags, t) || seen[t] {
			return false
		}
		seen[t] = true
	}
	return true
}

// Items flattens /api/content into matchable items.
func Items(c content.Content) []Item {
	var out []Item
	add := func(kind string, recs []content.Record) {
		for _, r := range recs {
			raw, err := jsonMarshal(r)
			if err != nil {
				continue
			}
			var m map[string]any
			if jsonUnmarshal(raw, &m) != nil {
				continue
			}
			id := str(m, "id")
			if id == "" || len(id) > 180 {
				continue
			}
			out = append(out, Item{Kind: kind, ID: id, Rec: m})
		}
	}
	add("opportunities", c.Opportunities)
	add("jobs", c.Jobs)
	return out
}
