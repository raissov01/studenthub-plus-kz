package social

import (
	"fmt"
	"testing"
	"time"
)

// The common feed holds lifehacks to a quarter of each page while other posts remain; the held-back ones come on
// later pages, so paging still shows every post once. topic=lifehacks is not capped.
func TestCommonFeedCapsLifehacks(t *testing.T) {
	reset(t)
	t.Setenv("SOCIAL_POSTS_PER_DAY", "100")
	u := newUser(t, "student")
	topicOf := map[string]string{}
	// 9 lifehacks newer than 6 other posts: unbalanced, the feed would open with lifehacks only
	for i := 0; i < 15; i++ {
		topic := "lifehacks"
		if i >= 9 {
			topic = []string{"grants", "qa", "general"}[i%3]
		}
		id := post(t, u, topic, fmt.Sprintf("Баланс тексеретін жазба нөмір %d", i))
		exec(t, `update social_posts set created_at = now() - make_interval(hours => $2) where id = $1::uuid`, id, i+1)
		topicOf[id] = topic
	}

	for _, sort := range []string{"new", "hot", "top"} {
		for _, topic := range []string{"all", "following"} {
			seen := map[string]bool{}
			others := 6
			cursor := ""
			for page := 0; page < 20; page++ {
				r := want(t, do(t, "GET", "/api/social/feed?topic="+topic+"&sort="+sort+"&limit=4&cursor="+cursor, 0, nil), 200)
				got := ids(t, r)
				lh := 0
				for _, id := range got {
					if seen[id] {
						t.Fatalf("%s/%s: %s repeated", sort, topic, id)
					}
					seen[id] = true
					if topicOf[id] == "lifehacks" {
						lh++
					}
				}
				if others > 0 && lh > 1 {
					t.Fatalf("%s/%s page %d: %d lifehacks of %d while other posts remain", sort, topic, page, lh, len(got))
				}
				others -= len(got) - lh
				next, _ := r.json(t)["next_cursor"].(string)
				if next == "" {
					break
				}
				cursor = next
			}
			if len(seen) != 15 || others != 0 {
				t.Fatalf("%s/%s: %d posts seen, %d others left", sort, topic, len(seen), others)
			}
		}
	}

	// the first page of «new»: the newest lifehack, then the other posts in order
	first := ids(t, want(t, do(t, "GET", "/api/social/feed?sort=new&limit=4", 0, nil), 200))
	if topicOf[first[0]] != "lifehacks" || topicOf[first[1]] == "lifehacks" || topicOf[first[3]] == "lifehacks" {
		t.Fatalf("first page: %v", first)
	}
	// topic=lifehacks is not capped
	if q := ids(t, do(t, "GET", "/api/social/feed?topic=lifehacks&sort=new&limit=4", 0, nil)); len(q) != 4 {
		t.Fatalf("lifehacks: %v", q)
	}
	// a cursor of the common feed does not page a topic, and the other way round
	c, _ := do(t, "GET", "/api/social/feed?sort=new&limit=4", 0, nil).json(t)["next_cursor"].(string)
	want(t, do(t, "GET", "/api/social/feed?topic=qa&sort=new&cursor="+c, 0, nil), 400)
	c, _ = do(t, "GET", "/api/social/feed?topic=lifehacks&sort=new&limit=2", 0, nil).json(t)["next_cursor"].(string)
	want(t, do(t, "GET", "/api/social/feed?sort=new&cursor="+c, 0, nil), 400)
}

func TestMixPage(t *testing.T) {
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	mk := func(prefix string, hours ...int) []Post {
		out := []Post{}
		for i, h := range hours {
			out = append(out, Post{ID: fmt.Sprintf("%s%d", prefix, i), created: at.Add(-time.Duration(h) * time.Hour)})
		}
		return out
	}
	// lifehacks are newer than every other post: one per page of 4
	page, lastO, lastC, more := mixPage("new", mk("o", 5, 6, 7, 8, 9), mk("c", 1, 2, 3, 4, 10), 4)
	if len(page) != 4 || page[0].ID != "c0" || page[1].ID != "o0" || page[3].ID != "o2" || lastO.ID != "o2" || lastC.ID != "c0" || !more {
		t.Fatalf("page %v", page)
	}
	// limit < 4: no lifehack while other posts remain
	page, _, lastC, _ = mixPage("new", mk("o", 5), mk("c", 1), 2)
	if len(page) != 2 || page[0].ID != "o0" || page[1].ID != "c0" || lastC == nil {
		t.Fatalf("small page %v", page)
	}
	page, _, _, _ = mixPage("new", mk("o", 5, 6), mk("c", 1), 2)
	if page[0].ID != "o0" || page[1].ID != "o1" {
		t.Fatalf("small page with others %v", page)
	}
	// other posts used up: lifehacks fill the page
	page, lastO, _, more = mixPage("new", nil, mk("c", 1, 2, 3, 4, 5), 4)
	if len(page) != 4 || lastO != nil || !more {
		t.Fatalf("fill %v", page)
	}
}
