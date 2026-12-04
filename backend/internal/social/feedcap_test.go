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
	mix := func(others, capped []Post, limit int) ([]Post, *stream, *stream, bool) {
		o, c := &stream{rows: others}, &stream{rows: capped, capped: true}
		page, more := mixPage("new", []*stream{o, c}, limit)
		return page, o, c, more
	}
	// lifehacks are newer than every other post: one per page of 4
	page, o, c, more := mix(mk("o", 5, 6, 7, 8, 9), mk("c", 1, 2, 3, 4, 10), 4)
	lastO, _ := o.frontier()
	lastC, _ := c.frontier()
	if len(page) != 4 || page[0].ID != "c0" || page[1].ID != "o0" || page[3].ID != "o2" || lastO.ID != "o2" || lastC.ID != "c0" || !more {
		t.Fatalf("page %v", page)
	}
	// limit < 4: still one lifehack per page (max(limit/capShare, 1)), never more while other posts remain
	page, _, c, _ = mix(mk("o", 5), mk("c", 1), 2)
	if lastC, _ = c.frontier(); len(page) != 2 || page[0].ID != "c0" || page[1].ID != "o0" || lastC == nil {
		t.Fatalf("small page %v", page)
	}
	page, _, _, _ = mix(mk("o", 5, 6), mk("c", 1, 2), 2)
	if page[0].ID != "c0" || page[1].ID != "o0" {
		t.Fatalf("small page with others %v", page)
	}
	page, _, _, _ = mix(mk("o", 5, 6), mk("c", 1, 2), 3)
	if len(page) != 3 || page[0].ID != "c0" || page[1].ID != "o0" || page[2].ID != "o1" {
		t.Fatalf("page of 3 %v", page)
	}
	page, _, _, _ = mix(mk("o", 5), mk("c", 1, 2), 1)
	if len(page) != 1 || page[0].ID != "c0" {
		t.Fatalf("page of 1 %v", page)
	}
	// other posts used up: lifehacks fill the page
	page, o, _, more = mix(nil, mk("c", 1, 2, 3, 4, 5), 4)
	if lastO, _ = o.frontier(); len(page) != 4 || lastO != nil || !more {
		t.Fatalf("fill %v", page)
	}
}

// The diversity rule passes over a third post of one author in a window of 10 for the next post of another author;
// the passed-over posts stay at the frontier and the rows taken beyond it are listed for the cursor.
func TestMixPageDiversity(t *testing.T) {
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	rows := []Post{}
	// 6 posts of channel 1, then one each of channels 2..5
	for i := 0; i < 10; i++ {
		ch := int64(1)
		if i >= 6 {
			ch = int64(i - 4)
		}
		rows = append(rows, Post{ID: fmt.Sprintf("00000000-0000-0000-0000-%012d", 99-i), channelID: ch, created: at.Add(-time.Duration(i) * time.Hour)})
	}
	o := &stream{rows: rows}
	page, more := mixPage("new", []*stream{o, {capped: true}}, 6)
	got := []int64{}
	for _, p := range page {
		got = append(got, p.channelID)
	}
	if fmt.Sprint(got) != "[1 1 2 3 4 5]" || !more {
		t.Fatalf("page %v more %v", got, more)
	}
	last, ahead := o.frontier()
	if last.ID != rows[1].ID || len(ahead) != 4 {
		t.Fatalf("frontier %v ahead %v", last.ID, ahead)
	}
	// nothing else at hand: the rule gives way
	o2 := &stream{rows: rows[:6]}
	if page, _ := mixPage("new", []*stream{o2, {capped: true}}, 6); len(page) != 6 {
		t.Fatalf("single author page %v", page)
	}
	// the next page starts from the frontier and skips the rows already shown
	o3 := &stream{rows: rows[2:], shown: map[string]bool{}}
	for _, p := range page[2:] {
		o3.shown[p.ID] = true
	}
	page2, more := mixPage("new", []*stream{o3, {capped: true}}, 6)
	if len(page2) != 4 || more || page2[0].ID != rows[2].ID {
		t.Fatalf("second page %v", page2)
	}
	if id, ok := longID(shortID(rows[3].ID)); !ok || id != rows[3].ID {
		t.Fatalf("short id round trip: %s", id)
	}
}
