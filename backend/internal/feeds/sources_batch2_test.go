package feeds

import (
	"slices"
	"testing"
)

func TestSourcesRegistryBatch2(t *testing.T) {
	list, err := LoadRegistry("../../feeds/sources.yaml")
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]Source{}
	count := map[string]int{}
	for _, s := range list {
		byID[s.ID] = s
		count[s.Category]++
	}
	for _, id := range []string{"tg-grantscholar", "tg-bolashak-news", "tg-cpfed", "rss-oc-conferences", "rss-od-contests", "tg-timun", "tg-nauka-kz"} {
		if _, ok := byID[id]; !ok {
			t.Errorf("source %s missing", id)
		}
	}
	for _, id := range []string{"tg-nauka-kz", "tg-timun"} {
		if byID[id].Enabled {
			t.Errorf("%s must stay disabled", id)
		}
	}
	// a channel with holiday greetings keeps the keyword prefilter
	for _, id := range []string{"tg-bolashak-news", "tg-cpfed", "tg-stagirovky", "tg-studyqa"} {
		if byID[id].Relevant {
			t.Errorf("%s must not be relevant:true", id)
		}
	}
	// channels with greetings / results posts go through the review queue, not auto-publish
	for _, id := range []string{"tg-bolashak-news", "tg-cpfed"} {
		if byID[id].Trust == "high" {
			t.Errorf("%s must not auto-publish", id)
		}
	}
	for _, s := range list {
		if !slices.Contains(Categories, s.Category) {
			t.Errorf("%s: category %s", s.ID, s.Category)
		}
	}
	t.Logf("sources per category: %v", count)
}
