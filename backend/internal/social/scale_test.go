package social

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

// channelPosts inserts n posts of a channel (created hours ago: start, start+1, …) and returns their ids.
func channelPosts(t *testing.T, handle, topic string, n, start int) []string {
	t.Helper()
	exec(t, `insert into social_channels (key, handle, name) values ('tg:' || $1, $1, $1) on conflict do nothing`, handle)
	out := []string{}
	for i := 0; i < n; i++ {
		out = append(out, scalar[string](t, `insert into social_posts (kind, channel_id, topic_id, body, source_key, created_at)
			select 'channel', c.id, t.id, $3, $3, now() - make_interval(hours => $4)
			from social_channels c, social_topics t where c.key = 'tg:' || $1 and t.slug = $2 returning id::text`,
			handle, topic, fmt.Sprintf("%s жазбасы %d", handle, i), start+i))
	}
	return out
}

// A very active channel does not crowd the common feed: at most 2 of its posts in any 10 of a page while others
// are at hand, its posts passed over come on later pages, and paging shows every post once in every sort.
func TestCommonFeedDiversity(t *testing.T) {
	reset(t)
	owner := map[string]string{}
	for _, id := range channelPosts(t, "loud", "grants", 16, 1) {
		owner[id] = "loud"
	}
	for i, h := range []string{"quiet1", "quiet2", "quiet3", "quiet4"} {
		for _, id := range channelPosts(t, h, []string{"events", "internships", "general", "exams"}[i], 2, 20+i*2) {
			owner[id] = h
		}
	}
	total := len(owner)
	for _, sort := range []string{"hot", "new", "top"} {
		for _, limit := range []int{10, 4, 7} {
			seen := map[string]bool{}
			quiet := total - 16
			cursor := ""
			for page := 0; page < 30; page++ {
				r := want(t, do(t, "GET", fmt.Sprintf("/api/social/feed?sort=%s&limit=%d&cursor=%s", sort, limit, cursor), 0, nil), 200)
				got := ids(t, r)
				loud := 0
				for i, id := range got {
					if seen[id] {
						t.Fatalf("%s/%d: %s repeated", sort, limit, id)
					}
					seen[id] = true
					if owner[id] == "loud" {
						loud++
					} else {
						quiet--
					}
					// in any window of 10 ending here, at most 2 of the loud channel while quiet posts remain
					if quiet > 0 {
						n := 0
						for _, x := range got[max(0, i-9) : i+1] {
							if owner[x] == "loud" {
								n++
							}
						}
						if n > 2 {
							t.Fatalf("%s/%d page %d: %d loud posts in a window: %v", sort, limit, page, n, got)
						}
					}
				}
				next, _ := r.json(t)["next_cursor"].(string)
				if next == "" {
					break
				}
				cursor = next
			}
			if len(seen) != total {
				t.Fatalf("%s/%d: %d of %d posts seen", sort, limit, len(seen), total)
			}
		}
	}
	// a topic listing is not balanced: the loud channel's grants come in plain order
	if g := ids(t, do(t, "GET", "/api/social/feed?topic=grants&sort=new&limit=10", 0, nil)); len(g) != 10 {
		t.Fatalf("grants: %v", g)
	}
}

// The hot rank of the common feed is divided by the author's and the topic's activity: a two-day-old post of a
// quiet channel in a quiet topic outranks a one-day-old post of a channel that posts all day.
func TestCommonFeedScaledHot(t *testing.T) {
	reset(t)
	loud := channelPosts(t, "loud", "grants", 40, 24)
	quiet := channelPosts(t, "quiet", "events", 1, 40)
	rank := func(topic string) map[string]int {
		r := want(t, do(t, "GET", "/api/social/feed?sort=hot&limit=50&topic="+topic, 0, nil), 200)
		out := map[string]int{}
		for i, id := range ids(t, r) {
			out[id] = i
		}
		return out
	}
	all := rank("all")
	if all[quiet[0]] > 2 {
		t.Fatalf("quiet post at %d in the common feed", all[quiet[0]])
	}
	if all[quiet[0]] > all[loud[3]] {
		t.Fatalf("quiet post %d after the loud channel's 4th %d", all[quiet[0]], all[loud[3]])
	}
	// unscaled in a topic listing: the loud channel's newest grant leads its topic
	if g := rank("grants"); g[loud[0]] != 0 {
		t.Fatalf("grants: newest at %d", g[loud[0]])
	}
}

func TestMixCursorTamperIs400(t *testing.T) {
	reset(t)
	channelPosts(t, "loud", "grants", 3, 1)
	id := "00000000-0000-0000-0000-000000000000"
	short := base64.RawURLEncoding.EncodeToString(make([]byte, 16))
	many := strings.TrimSuffix(strings.Repeat(`"`+short+`",`, maxAhead+1), ",")
	for _, raw := range []string{
		`{"s":"new","m":true,"id":"","a":["x"]}`,                    // not a short id
		`{"s":"new","m":true,"id":"","b":["` + short + `=="]}`,      // padding
		`{"s":"new","id":"` + id + `","a":["` + short + `"]}`,       // an ahead list outside the common feed
		`{"s":"new","m":true,"id":"","a":[` + many + `]}`,           // longer than maxAhead
		`{"s":"new","m":true,"id":"","l":{"id":"nope"},"a":[]}`,     // bad lifehack frontier
		`{"s":"new","m":true,"id":"","a":["` + short + `"],"c":-5}`, // time out of range
	} {
		c := base64.RawURLEncoding.EncodeToString([]byte(raw))
		want(t, do(t, "GET", "/api/social/feed?sort=new&cursor="+c, 0, nil), 400)
	}
	// a valid one pages
	c := base64.RawURLEncoding.EncodeToString([]byte(`{"s":"new","m":true,"id":"","a":["` + short + `"]}`))
	want(t, do(t, "GET", "/api/social/feed?sort=new&cursor="+c, 0, nil), 200)
	// on a topic listing it is 400
	want(t, do(t, "GET", "/api/social/feed?topic=grants&sort=new&cursor="+c, 0, nil), 400)
}

// ---------- mutes ----------

func TestMuteChannelAndStudent(t *testing.T) {
	reset(t)
	t.Setenv("SOCIAL_POSTS_PER_DAY", "100")
	me, other, third := newUser(t, "student"), newUser(t, "student"), newUser(t, "student")
	ch := channelPosts(t, "noisy", "grants", 2, 1)
	theirs := post(t, other, "qa", "Басқа студенттің сұрағы осында")
	mine := post(t, me, "qa", "Менің өз сұрағым осында тұр")
	feedIDs := func(uid int64, topic string) map[string]bool {
		out := map[string]bool{}
		for _, id := range ids(t, want(t, do(t, "GET", "/api/social/feed?sort=new&topic="+topic, uid, nil), 200)) {
			out[id] = true
		}
		return out
	}

	// visitors and writes without a session
	want(t, do(t, "GET", "/api/social/mutes", 0, nil), 401)
	want(t, do(t, "POST", "/api/social/mutes", 0, M{"post_id": ch[0]}), 401)
	// bad bodies
	want(t, do(t, "POST", "/api/social/mutes", me, M{}), 400)
	want(t, do(t, "POST", "/api/social/mutes", me, M{"post_id": ch[0], "comment_id": ch[0]}), 400)
	want(t, do(t, "POST", "/api/social/mutes", me, M{"post_id": "nope"}), 404)
	want(t, do(t, "POST", "/api/social/mutes", me, M{"post_id": "00000000-0000-0000-0000-000000000000"}), 404)
	want(t, do(t, "POST", "/api/social/mutes", me, M{"post_id": mine}), 400) // own_item

	// mute the channel (twice: the same mute) and the student
	m1 := want(t, do(t, "POST", "/api/social/mutes", me, M{"post_id": ch[1]}), 201).json(t)["mute"].(M)
	if m1["type"] != "channel" || m1["name"] != "noisy" || m1["handle"] != "noisy" {
		t.Fatalf("channel mute: %v", m1)
	}
	if again := want(t, do(t, "POST", "/api/social/mutes", me, M{"post_id": ch[0]}), 201).json(t)["mute"].(M); again["id"] != m1["id"] {
		t.Fatalf("second mute: %v vs %v", again, m1)
	}
	m2 := want(t, do(t, "POST", "/api/social/mutes", me, M{"post_id": theirs}), 201).json(t)["mute"].(M)
	if m2["type"] != "user" || m2["handle"] != nil || !strings.HasPrefix(m2["name"].(string), "Студент") {
		t.Fatalf("student mute: %v", m2)
	}
	list := want(t, do(t, "GET", "/api/social/mutes", me, nil), 200).json(t)["mutes"].([]any)
	if len(list) != 2 || list[0].(M)["id"] != m2["id"] {
		t.Fatalf("mutes: %v", list)
	}
	// gone from every feed of the student, still there for others
	for _, topic := range []string{"all", "grants", "qa"} {
		f := feedIDs(me, topic)
		if f[ch[0]] || f[ch[1]] || f[theirs] {
			t.Fatalf("%s: muted posts shown: %v", topic, f)
		}
	}
	if f := feedIDs(me, "qa"); !f[mine] {
		t.Fatalf("own post hidden: %v", f)
	}
	if f := feedIDs(third, "all"); !f[ch[0]] || !f[theirs] {
		t.Fatalf("someone else's feed: %v", f)
	}
	// a comment of the muted student is marked, another's is not; a visitor sees no marks
	c1 := want(t, do(t, "POST", "/api/social/posts/"+mine+"/comments", other, M{"body": "Жасырылған студенттің пікірі"}), 201).json(t)["comment"].(M)["id"].(string)
	want(t, do(t, "POST", "/api/social/posts/"+mine+"/comments", third, M{"body": "Басқа пікір"}), 201)
	marks := func(uid int64) map[string]bool {
		out := map[string]bool{}
		for _, c := range want(t, do(t, "GET", "/api/social/posts/"+mine+"/comments", uid, nil), 200).json(t)["comments"].([]any) {
			out[c.(M)["id"].(string)] = c.(M)["muted"].(bool)
		}
		return out
	}
	if m := marks(me); len(m) != 2 || !m[c1] {
		t.Fatalf("marks: %v", m)
	}
	for id, v := range marks(0) {
		if v {
			t.Fatalf("visitor sees a mute mark on %s", id)
		}
	}
	// a mute from a comment is the same mute
	if m := want(t, do(t, "POST", "/api/social/mutes", me, M{"comment_id": c1}), 201).json(t)["mute"].(M); m["id"] != m2["id"] {
		t.Fatalf("comment mute: %v", m)
	}
	// another student cannot remove my mute; I can, and again is fine
	want(t, do(t, "DELETE", "/api/social/mutes", other, M{"id": m1["id"]}), 204)
	if n := len(want(t, do(t, "GET", "/api/social/mutes", me, nil), 200).json(t)["mutes"].([]any)); n != 2 {
		t.Fatalf("someone else removed my mute: %d left", n)
	}
	want(t, do(t, "DELETE", "/api/social/mutes", me, M{"id": m1["id"]}), 204)
	want(t, do(t, "DELETE", "/api/social/mutes", me, M{"id": m1["id"]}), 204)
	want(t, do(t, "DELETE", "/api/social/mutes", me, M{"id": "x"}), 400)
	if f := feedIDs(me, "all"); !f[ch[0]] || f[theirs] {
		t.Fatalf("after unmuting the channel: %v", f)
	}
	// account deletion of the muted student takes the mute along
	exec(t, `delete from users where id = $1`, other)
	if n := len(want(t, do(t, "GET", "/api/social/mutes", me, nil), 200).json(t)["mutes"].([]any)); n != 0 {
		t.Fatalf("%d mutes after the muted account went", n)
	}
}

// ---------- duplicates ----------

func TestCanonicalLinkAndKeys(t *testing.T) {
	for in, want := range map[string]string{
		"https://www.Example.org/grant/?utm_source=tg&utm_medium=x&id=5#top": "example.org/grant?id=5",
		"http://example.org/grant?id=5&fbclid=abc":                           "example.org/grant?id=5",
		"https://example.org/grant?b=2&a=1":                                  "example.org/grant?a=1&b=2",
		"https://example.org/":                                               "",
		"https://example.org/?utm_source=x":                                  "",
		"https://t.me/studygrants/100":                                       "",
		"https://bit.ly/abc":                                                 "",
		"ftp://example.org/x":                                                "",
		"":                                                                   "",
	} {
		if got := canonicalLink(in); got != want {
			t.Errorf("canonicalLink(%q) = %q, want %q", in, got, want)
		}
	}
	if titleKey("Грант", "2027-01-01") != "" || titleKey("Болашақ стипендиясы 2027", "") != "" {
		t.Error("a short title gave a key")
	}
	if a, b := titleKey("Болашақ стипендиясы — 2027!", "2027-02-01"), titleKey("болашақ  стипендиясы 2027", "2027-02-01"); a == "" || a != b {
		t.Errorf("title keys %q %q", a, b)
	}
	body := "Корея үкіметінің GKS стипендиясы магистратура мен докторантураға толық қаржыландыру береді: оқу ақысы, жатақхана, ай сайынғы стипендия және ұшу билеті."
	h1, ok1 := simhash(body)
	h2, ok2 := simhash(body + " Тіркелу ашық.")
	if !ok1 || !ok2 {
		t.Fatal("simhash of a long body")
	}
	if d := bitsDiff(h1, h2); d > 16 {
		t.Errorf("near-identical bodies differ in %d bits", d)
	}
	if _, ok := simhash("қысқа мәтін"); ok {
		t.Error("simhash of a short body")
	}
}

func bitsDiff(a, b int64) int {
	x, n := uint64(a^b), 0
	for ; x != 0; x &= x - 1 {
		n++
	}
	return n
}

// The same opportunity from several channels is shown once, with the other channels in also_in; a different
// deadline is never merged; the bridge merges into a seed post; older rows are fingerprinted by Dedupe.
func TestDuplicatesMerge(t *testing.T) {
	reset(t)
	seed := `{"channels": [{"handle": "a", "name": "Channel A"}, {"handle": "b", "name": "Channel B"}, {"handle": "c", "name": "Channel C"}],
	"posts": [
	 {"channel": "a", "topic": "grants", "title": "Бірінші", "body": "Бір мәтін", "source_url": "https://t.me/a/1", "link_url": "https://www.daad.de/grant/?id=7", "created_at": "2026-11-20"},
	 {"channel": "b", "topic": "grants", "title": "Екінші", "body": "Басқа мәтін", "source_url": "https://t.me/b/1", "link_url": "https://daad.de/grant?id=7&utm_source=tg", "created_at": "2026-11-21"},
	 {"channel": "c", "topic": "grants", "title": "Үшінші", "body": "Тағы мәтін", "source_url": "https://t.me/c/1", "link_url": "https://daad.de/grant?id=7", "deadline": "2027-03-01", "created_at": "2026-11-22"},
	 {"channel": "a", "topic": "events", "title": "Астана хакатоны студенттерге арналған", "body": "Хакатон", "source_url": "https://t.me/a/2", "deadline": "2027-01-15", "created_at": "2026-11-20"},
	 {"channel": "b", "topic": "events", "title": "Астана хакатоны — студенттерге арналған!", "body": "Хакатон тағы", "source_url": "https://t.me/b/2", "deadline": "2027-01-15", "created_at": "2026-11-23"},
	 {"channel": "a", "topic": "general", "title": null, "body": "Корея үкіметінің GKS стипендиясы магистратура мен докторантураға толық қаржыландыру береді: оқу ақысы, жатақхана, ай сайынғы стипендия және ұшу билеті. Құжат қабылдау қазан айында басталады.", "source_url": "https://t.me/a/3", "created_at": "2026-11-20"},
	 {"channel": "c", "topic": "general", "title": null, "body": "Корея үкіметінің GKS стипендиясы магистратура мен докторантураға толық қаржыландыру береді: оқу ақысы, жатақхана, ай сайынғы стипендия және ұшу билеті. Құжат қабылдау қазан айында басталады!", "source_url": "https://t.me/c/3", "created_at": "2026-11-21"}
	]}`
	if rep, err := ImportSeed(ctx(), []byte(seed)); err != nil || rep.Added != 7 {
		t.Fatalf("seed: %+v %v", rep, err)
	}
	byTitle := map[string]M{}
	bodies := map[string]bool{}
	for _, p := range want(t, do(t, "GET", "/api/social/feed?sort=new&limit=50", 0, nil), 200).json(t)["posts"].([]any) {
		m := p.(M)
		if s, ok := m["title"].(string); ok {
			byTitle[s] = m
		} else {
			bodies[m["body"].(string)] = true
		}
	}
	// link with tracking parameters: A shown with B; C has a deadline A has not, so it is merged too (A: no deadline)
	first, ok := byTitle["Бірінші"]
	if !ok || byTitle["Екінші"] != nil || byTitle["Үшінші"] != nil {
		t.Fatalf("link duplicates: %v", byTitle)
	}
	also := first["also_in"].([]any)
	if len(also) != 2 || also[0].(M)["name"] != "Channel B" || also[0].(M)["url"] != "https://t.me/b/1" || also[0].(M)["handle"] != "b" {
		t.Fatalf("also_in: %v", also)
	}
	// title + deadline
	if byTitle["Астана хакатоны студенттерге арналған"] == nil || byTitle["Астана хакатоны — студенттерге арналған!"] != nil {
		t.Fatalf("title duplicates: %v", byTitle)
	}
	// near-identical body
	if len(bodies) != 1 {
		t.Fatalf("body duplicates: %v", bodies)
	}
	// topic counts leave the duplicates out
	if n := scalar[int](t, `select count(*) from social_posts where dup_of is null`); n != 3 {
		t.Fatalf("%d posts shown", n)
	}
	// a different deadline is a different opportunity
	exec(t, `update social_posts set dup_of = null, fp_link = null where source_key like 'seed:%'`)
	exec(t, `update social_posts set deadline = '2027-05-01' where source_url = 'https://t.me/a/1'`)
	if n := runDedupe(t); n != 7 {
		t.Fatalf("dedupe looked at %d posts", n)
	}
	if d := scalar[int](t, `select count(*) from social_posts where dup_of is not null`); d != 3 {
		// B joins A (no deadline on B), C has 2027-03-01 ≠ 2027-05-01: C stays; hackathon and GKS merge
		t.Fatalf("%d duplicates after the backfill", d)
	}
	if s := scalar[string](t, `select coalesce(dup_of::text, '') from social_posts where source_url = 'https://t.me/c/1'`); s != "" {
		t.Fatalf("another deadline merged: %s", s)
	}
	// a second backfill has nothing to do
	if n := runDedupe(t); n != 0 {
		t.Fatalf("second dedupe looked at %d posts", n)
	}
	// a student who shares the same link is not a duplicate
	u := newUser(t, "student")
	id := want(t, do(t, "POST", "/api/social/posts", u, M{"topic": "grants", "body": "Мына грантты көріңдер", "link_url": "https://daad.de/grant?id=7"}), 201).json(t)["post"].(M)["id"].(string)
	if s := scalar[string](t, `select coalesce(dup_of::text, '') from social_posts where id = $1::uuid`, id); s != "" {
		t.Fatalf("student post merged: %s", s)
	}
}

func runDedupe(t *testing.T) int {
	t.Helper()
	var n int
	if err := db.Tx(ctx(), func(tx pgx.Tx) (err error) { n, err = Dedupe(ctx(), tx); return }); err != nil {
		t.Fatal(err)
	}
	return n
}
