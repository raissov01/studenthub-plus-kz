package social

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/ratelimit"
)

const day = 24 * time.Hour

func ago(d time.Duration) *time.Duration { return &d }

func TestComputeTrustBoundaries(t *testing.T) {
	cases := []struct {
		name  string
		f     trustFacts
		staff bool
		level int
	}{
		{"brand new", trustFacts{Age: time.Hour}, false, TL0},
		{"3 days, no activity", trustFacts{Age: 3 * day}, false, TL0},
		{"2d23h with 3 comments", trustFacts{Age: 3*day - time.Second, Comments: 3}, false, TL0},
		{"3 days, 2 comments", trustFacts{Age: 3 * day, Comments: 2}, false, TL0},
		{"3 days, 3 comments", trustFacts{Age: 3 * day, Comments: 3}, false, TL1},
		{"3 days, 1 published post", trustFacts{Age: 3 * day, Posts: 1}, false, TL1},
		{"3 days, only a pending post", trustFacts{Age: 3 * day, AllPosts: 1}, false, TL0},
		{"verified from minute one", trustFacts{Age: time.Minute, Verified: true}, false, TL1},
		{"tl2 exact", trustFacts{Age: 14 * day, Comments: 15, Posts: 5, Reactions: 10}, false, TL2},
		{"tl2 one day short", trustFacts{Age: 14*day - time.Second, Comments: 15, Posts: 5, Reactions: 10}, false, TL1},
		{"tl2 19 items", trustFacts{Age: 14 * day, Comments: 14, Posts: 5, Reactions: 10}, false, TL1},
		{"tl2 9 reactions", trustFacts{Age: 14 * day, Comments: 15, Posts: 5, Reactions: 9}, false, TL1},
		{"tl2 removal 29d ago", trustFacts{Age: 40 * day, Comments: 20, Reactions: 10, RemovedAgo: ago(29 * day)}, false, TL1},
		{"tl2 removal 30d ago", trustFacts{Age: 40 * day, Comments: 20, Reactions: 10, RemovedAgo: ago(30 * day)}, false, TL2},
		{"demoted 6d23h", trustFacts{Age: 40 * day, Comments: 30, Verified: true, RemovedAgo: ago(7*day - time.Second)}, false, TL0},
		{"demotion over at 7d", trustFacts{Age: 40 * day, Comments: 5, RemovedAgo: ago(7 * day)}, false, TL1},
		{"staff", trustFacts{}, true, TL2},
	}
	for _, c := range cases {
		if got := computeTrust(c.f, c.staff).Level; got != c.level {
			t.Errorf("%s: level %d, want %d", c.name, got, c.level)
		}
	}
	// the first 2 posts of a TL0 author are held, the third is not; a demoted author is always held
	if !computeTrust(trustFacts{AllPosts: 1}, false).Pending || computeTrust(trustFacts{AllPosts: 2}, false).Pending {
		t.Error("first two posts of TL0 are held, the third is not")
	}
	if !computeTrust(trustFacts{Verified: true, AllPosts: 9, RemovedAgo: ago(day)}, false).Pending {
		t.Error("a demoted author's posts are held")
	}
	if computeTrust(trustFacts{Verified: true}, false).Pending || computeTrust(trustFacts{}, true).Pending {
		t.Error("TL1 and staff are not held")
	}
}

func TestLimitsAndReportWeightByLevel(t *testing.T) {
	l0, l1, l2 := limitsOf(computeTrust(trustFacts{}, false)), limitsOf(computeTrust(trustFacts{Verified: true}, false)),
		limitsOf(computeTrust(trustFacts{Age: 20 * day, Comments: 20, Reactions: 10}, false))
	if l0.PostsPerDay != 1 || l0.CommentsPerDay != 10 || l0.Links || l0.Images {
		t.Errorf("TL0 %+v", l0)
	}
	if l1.PostsPerDay != 5 || l1.CommentsPerDay != 60 || !l1.Links || !l1.Images {
		t.Errorf("TL1 %+v", l1)
	}
	if l2.PostsPerDay != 10 || !l2.Links {
		t.Errorf("TL2 %+v", l2)
	}
	if sl := limitsOf(computeTrust(trustFacts{}, true)); sl.PostsPerDay != 5 || !sl.Links || !sl.Images {
		t.Errorf("staff %+v", sl)
	}
	if reportWeight(computeTrust(trustFacts{}, false)) != 1 || reportWeight(computeTrust(trustFacts{Verified: true}, false)) != 1 ||
		reportWeight(computeTrust(trustFacts{Age: 20 * day, Comments: 20, Reactions: 10}, false)) != 2 {
		t.Error("report weights")
	}
}

func TestLinkDetection(t *testing.T) {
	for _, s := range []string{"https://a.kz/x", "http://x", "см. www.site.kz", "t.me/channel", "пишите на grants.kz", "go to example.com now"} {
		if !hasLink(s) {
			t.Errorf("link not found in %q", s)
		}
	}
	for _, s := range []string{"Қарапайым мәтін, сілтеме жоқ.", "e.g. this works", "Привет, как дела? Всё хорошо.", "3.5 балл"} {
		if hasLink(s) {
			t.Errorf("false link in %q", s)
		}
	}
}

// me reads GET /api/social/me.
func meOf(t *testing.T, uid int64) M {
	t.Helper()
	return want(t, do(t, "GET", "/api/social/me", uid, nil), 200).json(t)
}

func level(t *testing.T, uid int64) int { return int(meOf(t, uid)["trust_level"].(float64)) }

func clearBudget(uid int64) {
	ratelimit.Reset(ctx(), fmt.Sprintf("soc:post:u:%d", uid))
	ratelimit.Reset(ctx(), fmt.Sprintf("soc:comment:u:%d", uid))
}

func TestMeEndpoint(t *testing.T) {
	reset(t)
	want(t, do(t, "GET", "/api/social/me", 0, nil), 401)
	u := newFresh(t, "student")
	m := meOf(t, u)
	l := m["limits"].(M)
	if m["trust_level"] != 0.0 || l["posts_per_day"] != 1.0 || l["comments_per_day"] != 10.0 || l["posts_left"] != 1.0 || l["links"] != false || l["images"] != false {
		t.Fatalf("new account: %v", m)
	}
	h := m["next_level_hint"].(M)
	if h["level"] != 1.0 || h["days_left"] != 3.0 || h["comments_left"] != 3.0 || m["posts_held"] != true {
		t.Fatalf("hint: %v", h)
	}
	post(t, u, "general", "Бірінші жазба модерацияға түседі")
	if p := meOf(t, u)["limits"].(M)["posts_left"]; p != 0.0 {
		t.Fatalf("posts_left %v", p)
	}
	// verified: level 1 at once; TL2 has no next level
	v := newUser(t, "student")
	if m := meOf(t, v); m["trust_level"] != 1.0 || m["next_level_hint"].(M)["level"] != 2.0 {
		t.Fatalf("verified: %v", m)
	}
	if a := meOf(t, newUser(t, "admin")); a["trust_level"] != 2.0 || a["next_level_hint"] != nil {
		t.Fatalf("admin: %v", a)
	}
}

func TestTL0RestrictionsAndFirstPostsHeld(t *testing.T) {
	reset(t)
	u, other := newFresh(t, "student"), newUser(t, "student")
	body := func(s string) M { return M{"topic": "general", "body": s} }

	// no links, no images; refused before the budget is spent
	for _, b := range []M{
		{"topic": "general", "body": "Сілтемесі бар жазба мәтіні", "link_url": "https://example.com/x"},
		body("Мәтін ішінде сілтеме: https://example.com/page"),
		body("Мәтін ішінде домен: grants.kz тексеріңіз"),
		{"topic": "general", "body": "Суреті бар жазба мәтіні", "image_ids": []string{"00000000-0000-4000-8000-000000000001"}},
	} {
		r := want(t, do(t, "POST", "/api/social/posts", u, b), 403)
		if !strings.Contains(r.Body.String(), "trust_locked") || !strings.Contains(r.Body.String(), "3 күн") {
			t.Fatal(r.Body)
		}
	}
	if n := scalar[int](t, `select count(*) from social_posts where user_id = $1`, u); n != 0 {
		t.Fatalf("%d posts", n)
	}

	// 1 post a day; the first two wait for a moderator, the third does not
	status := func(id string) string {
		return scalar[string](t, `select status from social_posts where id = $1::uuid`, id)
	}
	p1 := post(t, u, "general", "Бірінші жазбам, модерацияға түседі")
	if status(p1) != "pending" || scalar[string](t, `select hold_reason from social_posts where id = $1::uuid`, p1) != "trust" {
		t.Fatal("first post must be held with reason trust")
	}
	want(t, do(t, "POST", "/api/social/posts", u, body("Екінші жазба сол күні шектен асады")), 429)
	clearBudget(u)
	p2 := post(t, u, "general", "Екінші жазбам, ол да модерацияға түседі")
	if status(p2) != "pending" {
		t.Fatal("second post must be held")
	}
	clearBudget(u)
	if p3 := post(t, u, "general", "Үшінші жазба енді бірден шығады"); status(p3) != "published" {
		t.Fatal("third post is published")
	}
	// moderator publishes a held post: it shows in the queue with the reason
	admin := newUser(t, "admin")
	q := want(t, do(t, "GET", "/api/admin/social/queue", admin, nil), 200).Body.String()
	if !strings.Contains(q, `"hold_reason":"trust"`) {
		t.Fatal(q)
	}

	// comments: 10 a day, no links
	target := post(t, other, "general", "Пікір жазуға арналған жазба")
	clearBudget(u)
	r := want(t, do(t, "POST", "/api/social/posts/"+target+"/comments", u, M{"body": "қараңыз t.me/spam"}), 403)
	if !strings.Contains(r.Body.String(), "trust_locked") {
		t.Fatal(r.Body)
	}
	for i := 0; i < 10; i++ {
		want(t, do(t, "POST", "/api/social/posts/"+target+"/comments", u, M{"body": fmt.Sprintf("пікір %d", i)}), 201)
	}
	want(t, do(t, "POST", "/api/social/posts/"+target+"/comments", u, M{"body": "он бірінші пікір"}), 429)
	if c := meOf(t, u)["limits"].(M)["comments_left"]; c != 0.0 {
		t.Fatalf("comments_left %v", c)
	}
}

func TestTL1UnlocksLinksAndLimits(t *testing.T) {
	reset(t)
	u, other := newFresh(t, "student"), newUser(t, "student")
	target := post(t, other, "general", "Пікір жазуға арналған жазба")
	for i := 0; i < 3; i++ {
		want(t, do(t, "POST", "/api/social/posts/"+target+"/comments", u, M{"body": fmt.Sprintf("пікір %d", i)}), 201)
	}
	if level(t, u) != 0 {
		t.Fatal("3 comments but the account is new: still TL0")
	}
	exec(t, `update users set created_at = now() - interval '3 days' + interval '1 minute' where id = $1`, u)
	if level(t, u) != 0 {
		t.Fatal("2d23h is TL0")
	}
	exec(t, `update users set created_at = now() - interval '3 days' where id = $1`, u)
	if level(t, u) != 1 {
		t.Fatal("3 days and 3 comments is TL1")
	}
	m := meOf(t, u)
	if l := m["limits"].(M); l["posts_per_day"] != 5.0 || l["comments_per_day"] != 60.0 || l["links"] != true || l["images"] != true {
		t.Fatalf("limits %v", l)
	}
	r := want(t, do(t, "POST", "/api/social/posts", u, M{"topic": "general", "body": "Енді сілтемені қоюға болады", "link_url": "https://example.com/x"}), 201).json(t)
	if r["post"].(M)["status"] != "published" {
		t.Fatalf("TL1 post: %v", r["post"])
	}
	// one published post alone also gets TL1
	w := newFresh(t, "student")
	exec(t, `update users set created_at = now() - interval '4 days' where id = $1`, w)
	if level(t, w) != 0 {
		t.Fatal("no activity: TL0")
	}
	post(t, w, "general", "Бірінші жазба модерацияда тұр")
	exec(t, `update social_posts set status = 'published', hold_reason = null where user_id = $1`, w)
	if level(t, w) != 1 {
		t.Fatal("one published post: TL1")
	}
}

func TestTL2BoundariesAndLimits(t *testing.T) {
	reset(t)
	u := newFresh(t, "student")
	exec(t, `update users set created_at = now() - interval '14 days' where id = $1`, u)
	p := post(t, newUser(t, "student"), "general", "Бұл жазбаға пікірлер жазылады")
	exec(t, `insert into social_comments (post_id, user_id, depth, body) select $1::uuid, $2, 0, 'пікір ' || g from generate_series(1, 20) g`, p, u)
	exec(t, `insert into social_posts (kind, user_id, topic_id, body) select 'student', $1, 1, 'жазба ' || g from generate_series(1, 1) g`, u)
	// 21 published items, no reactions yet: TL1
	if level(t, u) != 1 {
		t.Fatalf("no reactions: %v", meOf(t, u))
	}
	react := func(n int) {
		for i := 0; i < n; i++ {
			rid := newUser(t, "student")
			exec(t, `insert into social_reactions (user_id, post_id, kind, value) select $1, id, 'vote', 1 from social_posts where user_id = $2 limit 1`, rid, u)
		}
	}
	react(9)
	if level(t, u) != 1 {
		t.Fatal("9 reactions: TL1")
	}
	// a self-vote, a down-vote and a save are not positive reactions received
	exec(t, `insert into social_reactions (user_id, post_id, kind, value) select $1, id, 'vote', 1 from social_posts where user_id = $1 limit 1`, u)
	if level(t, u) != 1 {
		t.Fatal("own vote must not count")
	}
	react(1)
	m := meOf(t, u)
	if m["trust_level"] != 2.0 || m["limits"].(M)["posts_per_day"] != 10.0 || m["next_level_hint"] != nil {
		t.Fatalf("TL2: %v", m)
	}
	// a removal 10 days ago keeps TL2 away (and 8 days is out of the TL0 demotion)
	exec(t, `update social_comments set status = 'removed', removed_at = now() - interval '10 days' where user_id = $1 and body = 'пікір 1'`, u)
	if level(t, u) != 1 {
		t.Fatalf("removal within 30 days: %v", meOf(t, u))
	}
	exec(t, `update social_comments set removed_at = now() - interval '30 days' where user_id = $1 and body = 'пікір 1'`, u)
	if level(t, u) != 2 {
		t.Fatalf("removal 30 days ago: %v", meOf(t, u))
	}
	// 11 posts a day for TL2 (the 11th is refused); 10 do not hit the TL1 limit of 5
	for i := 0; i < 10; i++ {
		post(t, u, "general", fmt.Sprintf("TL2 күндік жазба нөмірі %d", i))
	}
	want(t, do(t, "POST", "/api/social/posts", u, M{"topic": "general", "body": "Он бірінші жазба шектен асады"}), 429)
}

func TestReportWeightTL2(t *testing.T) {
	reset(t)
	author := newUser(t, "student")
	mk := func(rep ...int64) string {
		id := post(t, author, "general", fmt.Sprintf("Шағымдар салмағы %d", seq.Add(1)))
		for _, u := range rep {
			want(t, do(t, "POST", "/api/social/report", u, M{"target": "post", "id": id, "reason": "spam"}), 204)
		}
		return id
	}
	state := func(id string) string {
		return scalar[string](t, `select status from social_posts where id = $1::uuid`, id)
	}

	// two ordinary reports do not hide, the third does
	a := mk(newUser(t, "student"), newUser(t, "student"))
	if state(a) != "published" {
		t.Fatal("2 reports of TL1 students must not hide")
	}
	want(t, do(t, "POST", "/api/social/report", newUser(t, "student"), M{"target": "post", "id": a, "reason": "spam"}), 204)
	if state(a) != "pending" {
		t.Fatal("3 reports hide")
	}

	// a TL2 member (weight 2) + one ordinary report hide the post
	m := newFresh(t, "student")
	exec(t, `update users set created_at = now() - interval '20 days' where id = $1`, m)
	pp := post(t, author, "general", "TL2 деңгейіне арналған жазба")
	exec(t, `insert into social_comments (post_id, user_id, depth, body) select $1::uuid, $2, 0, 'пікір ' || g from generate_series(1, 20) g`, pp, m)
	for i := 0; i < 10; i++ {
		exec(t, `insert into social_reactions (user_id, comment_id, kind, value) select $1, id, 'like', 1 from social_comments where user_id = $2 limit 1 offset $3`, newUser(t, "student"), m, i)
	}
	if level(t, m) != 2 {
		t.Fatalf("member is %v", meOf(t, m))
	}
	b := mk(m)
	if state(b) != "published" {
		t.Fatal("one TL2 report (weight 2) alone must not hide")
	}
	want(t, do(t, "POST", "/api/social/report", newUser(t, "student"), M{"target": "post", "id": b, "reason": "spam"}), 204)
	if state(b) != "pending" {
		t.Fatal("TL2 report (2) + one ordinary (1) hide")
	}
	if w := scalar[int](t, `select weight from social_reports where post_id = $1::uuid order by id limit 1`, b); w != 2 {
		t.Fatalf("stored weight %d", w)
	}
	// comments are weighed the same way
	c := want(t, do(t, "POST", "/api/social/posts/"+pp+"/comments", author, M{"body": "Шағымданылатын пікір"}), 201).json(t)["comment"].(M)["id"].(string)
	want(t, do(t, "POST", "/api/social/report", m, M{"target": "comment", "id": c, "reason": "spam"}), 204)
	want(t, do(t, "POST", "/api/social/report", newUser(t, "student"), M{"target": "comment", "id": c, "reason": "spam"}), 204)
	if s := scalar[string](t, `select status from social_comments where id = $1::uuid`, c); s != "pending" {
		t.Fatal("comment: TL2 report weighs 2")
	}
}

func TestModeratorRemovalDemotesToTL0ForSevenDays(t *testing.T) {
	reset(t)
	u, admin, other := newUser(t, "student"), newUser(t, "admin"), newUser(t, "student") // u is verified: TL1
	id := post(t, u, "general", "Модератор өшіретін жазба мәтіні")
	if level(t, u) != 1 {
		t.Fatal("verified starts at TL1")
	}
	want(t, do(t, "POST", "/api/admin/social/post/"+id+"/decision", admin, M{"action": "remove"}), 200)
	if scalar[bool](t, `select removed_at is null from social_posts where id = $1::uuid`, id) {
		t.Fatal("removed_at not set")
	}
	m := meOf(t, u)
	if m["trust_level"] != 0.0 || m["demoted_until"] == nil || m["posts_held"] != true {
		t.Fatalf("demoted: %v", m)
	}
	if l := m["limits"].(M); l["posts_per_day"] != 1.0 || l["links"] != false {
		t.Fatalf("limits %v", l)
	}
	clearBudget(u)
	r := want(t, do(t, "POST", "/api/social/posts", u, M{"topic": "general", "body": "Сілтеме https://example.com/x бар", "link_url": "https://example.com"}), 403)
	if !strings.Contains(r.Body.String(), "trust_demoted") || !strings.Contains(r.Body.String(), "7 күн") {
		t.Fatal(r.Body)
	}
	// a post of a demoted author is held, however many posts he has
	pid := post(t, u, "general", "Жазылымнан кейінгі жазба мәтіні")
	if s := scalar[string](t, `select status from social_posts where id = $1::uuid`, pid); s != "pending" {
		t.Fatalf("status %s", s)
	}
	// after 7 days the demotion ends
	exec(t, `update social_posts set removed_at = now() - interval '7 days' where id = $1::uuid`, id)
	if level(t, u) != 1 {
		t.Fatalf("after 7 days: %v", meOf(t, u))
	}

	// a moderator deleting a comment demotes too, while the author's own delete does not
	target := post(t, other, "general", "Пікір жазылатын жазба мәтіні")
	c1 := want(t, do(t, "POST", "/api/social/posts/"+target+"/comments", u, M{"body": "біріншісі"}), 201).json(t)["comment"].(M)["id"].(string)
	want(t, do(t, "DELETE", "/api/social/comments/"+c1, u, nil), 204)
	exec(t, `update social_posts set removed_at = null where id = $1::uuid`, id)
	if level(t, u) != 1 {
		t.Fatal("own delete does not demote")
	}
	c2 := want(t, do(t, "POST", "/api/social/posts/"+target+"/comments", u, M{"body": "екіншісі"}), 201).json(t)["comment"].(M)["id"].(string)
	want(t, do(t, "DELETE", "/api/social/comments/"+c2, admin, nil), 204)
	if level(t, u) != 0 {
		t.Fatal("a moderator's comment removal demotes")
	}
}

func TestStaffAreNotRestricted(t *testing.T) {
	reset(t)
	admin := newFresh(t, "admin") // a brand-new, unconfirmed admin
	r := want(t, do(t, "POST", "/api/social/posts", admin, M{"topic": "general", "body": "Әкімші сілтемені қоя алады https://example.com", "link_url": "https://example.com"}), 201).json(t)
	if r["post"].(M)["status"] != "published" {
		t.Fatalf("admin post: %v", r["post"])
	}
	for i := 0; i < 2; i++ {
		post(t, admin, "general", fmt.Sprintf("Әкімші жазбасы нөмірі %d", i))
	}
}
