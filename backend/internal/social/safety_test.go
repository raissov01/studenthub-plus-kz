package social

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/notify"
)

// ---------- receipts are recorded, not delivered ----------

var (
	receiptsMu sync.Mutex
	receipts   []sentNote
)

func init() {
	ModerationSend = func(_ context.Context, userID int64, text string, opts notify.Opts) error {
		receiptsMu.Lock()
		receipts = append(receipts, sentNote{userID, text, opts.Link})
		receiptsMu.Unlock()
		return nil
	}
}

func receiptsFor(uid int64) []sentNote {
	receiptsMu.Lock()
	defer receiptsMu.Unlock()
	var out []sentNote
	for _, n := range receipts {
		if n.user == uid {
			out = append(out, n)
		}
	}
	return out
}

// channelPost inserts a published channel post and returns its id.
func channelPost(t *testing.T, body string) string {
	t.Helper()
	key := fmt.Sprintf("tg:safety%d", seq.Add(1))
	exec(t, `insert into social_channels (key, handle, name) values ($1, $1, 'Ресми арна') on conflict do nothing`, key)
	return scalar[string](t, `insert into social_posts (kind, channel_id, topic_id, body)
		select 'channel', c.id, t.id, $2 from social_channels c, social_topics t where c.key = $1 and t.slug = 'grants' returning id::text`, key, body)
}

func moderator(t *testing.T) int64 {
	t.Helper()
	id := newUser(t, "student")
	exec(t, `insert into admin_grants (user_id, scope, reason) values ($1, 'moderator', 'safety test')`, id)
	return id
}

func reportAs(t *testing.T, uid int64, target, id, reason string) {
	t.Helper()
	want(t, do(t, "POST", "/api/social/report", uid, M{"target": target, "id": id, "reason": reason}), 204)
}

func statusOf(t *testing.T, table, id string) string {
	t.Helper()
	return scalar[string](t, `select status from `+table+` where id = $1::uuid`, id)
}

// ---------- M19.1 privacy ----------

func TestAuthorShortNameAndVisitorAnonymity(t *testing.T) {
	reset(t)
	a, b := newUser(t, "student"), newUser(t, "student")
	exec(t, `update users set name = 'Аружан Тестова' where id = $1`, a)
	id := post(t, a, "general", "Студенттің жазбасы, аты қысқа көрінеді")
	want(t, do(t, "POST", "/api/social/posts/"+id+"/comments", a, M{"body": "Автордың пікірі"}), 201)
	ch := channelPost(t, "Арна жазбасы өзгеріссіз")

	authorOf := func(uid int64, pid string) M {
		return want(t, do(t, "GET", "/api/social/posts/"+pid, uid, nil), 200).json(t)["post"].(M)["author"].(M)
	}
	if au := authorOf(b, id); au["name"] != "Аружан Т." || au["verified"] != true {
		t.Fatalf("signed-in view: %v", au)
	}
	if au := authorOf(0, id); au["name"] != UserName || au["verified"] != false || au["avatar_url"] != nil {
		t.Fatalf("visitor view: %v", au)
	}
	if au := authorOf(0, ch); au["name"] != "Ресми арна" || au["type"] != "channel" || au["verified"] != true {
		t.Fatalf("channel for a visitor: %v", au)
	}
	// the feed and the comments say the same; the full surname appears nowhere in a visitor's answer
	for _, path := range []string{"/api/social/feed?sort=new", "/api/social/posts/" + id + "/comments"} {
		if body := do(t, "GET", path, 0, nil).Body.String(); strings.Contains(body, "Тестова") || strings.Contains(body, "Аружан") {
			t.Fatalf("%s leaks the name to a visitor: %s", path, body)
		}
		if body := do(t, "GET", path, b, nil).Body.String(); strings.Contains(body, "Тестова") || !strings.Contains(body, "Аружан Т.") {
			t.Fatalf("%s for a student: %s", path, body)
		}
	}
	// the mutes list shows the short name too
	want(t, do(t, "POST", "/api/social/mutes", b, M{"post_id": id}), 201)
	if body := do(t, "GET", "/api/social/mutes", b, nil).Body.String(); !strings.Contains(body, "Аружан Т.") || strings.Contains(body, "Тестова") {
		t.Fatalf("mutes: %s", body)
	}
}

// ---------- M19.2 counted reports, channels, urgent reasons ----------

func TestFreshAccountsCannotHide(t *testing.T) {
	reset(t)
	author := newUser(t, "student")
	id := post(t, author, "general", "Жаңа аккаунттар жасыра алмайтын жазба")
	for i := 0; i < 4; i++ {
		reportAs(t, newUser(t, "student"), "post", id, "spam") // accounts younger than 7 days
	}
	if s := statusOf(t, "social_posts", id); s != StatusPublished {
		t.Fatalf("four fresh accounts hid the post: %s", s)
	}
	// an urgent reason from a fresh account does not hide either
	reportAs(t, newUser(t, "student"), "post", id, "self_harm")
	if s := statusOf(t, "social_posts", id); s != StatusPublished {
		t.Fatalf("a fresh urgent report hid the post: %s", s)
	}
	// counted reporters do
	for i := 0; i < 3; i++ {
		reportAs(t, reporter(t), "post", id, "spam")
	}
	if s := statusOf(t, "social_posts", id); s != StatusPending {
		t.Fatalf("three counted reports: %s", s)
	}
}

func TestChannelPostIsFlaggedNotHidden(t *testing.T) {
	reset(t)
	admin := newUser(t, "admin")
	ch := channelPost(t, "Ресми арнаның грант туралы жазбасы")
	for i := 0; i < 3; i++ {
		reportAs(t, reporter(t), "post", ch, "scam")
	}
	reportAs(t, reporter(t), "post", ch, "self_harm")
	if s := statusOf(t, "social_posts", ch); s != StatusPublished {
		t.Fatalf("channel post hidden: %s", s)
	}
	want(t, do(t, "GET", "/api/social/posts/"+ch, 0, nil), 200)
	items := want(t, do(t, "GET", "/api/admin/social/queue", admin, nil), 200).json(t)["items"].([]any)
	if len(items) != 1 || items[0].(M)["id"] != ch || items[0].(M)["flagged"] != true || items[0].(M)["urgent"] != true {
		t.Fatalf("queue: %v", items)
	}
	// publishing clears the flag: out of the queue
	want(t, do(t, "POST", "/api/admin/social/post/"+ch+"/decision", admin, M{"action": "publish"}), 200)
	if n := len(want(t, do(t, "GET", "/api/admin/social/queue", admin, nil), 200).json(t)["items"].([]any)); n != 0 {
		t.Fatalf("still queued: %d", n)
	}
}

func TestUrgentReasonsHideAtOnceAndComeFirst(t *testing.T) {
	reset(t)
	author, admin := newUser(t, "student"), newUser(t, "admin")
	older := post(t, author, "general", "Үш шағыммен жасырылатын ескі жазба")
	for i := 0; i < 3; i++ {
		reportAs(t, reporter(t), "post", older, "spam")
	}
	for _, reason := range []string{"bullying", "personal_data", "self_harm"} {
		id := post(t, author, "general", "Шұғыл себеппен жасырылатын жазба "+reason)
		reportAs(t, reporter(t), "post", id, reason)
		if s := statusOf(t, "social_posts", id); s != StatusPending {
			t.Fatalf("%s: one counted report must hide, got %s", reason, s)
		}
		if r := scalar[string](t, `select mod_reason from social_posts where id = $1::uuid`, id); r != reason {
			t.Fatalf("%s: mod_reason %s", reason, r)
		}
	}
	items := want(t, do(t, "GET", "/api/admin/social/queue", admin, nil), 200).json(t)["items"].([]any)
	if len(items) != 4 {
		t.Fatalf("queue: %d", len(items))
	}
	for i, it := range items {
		urgent := it.(M)["urgent"] == true
		if (i < 3) != urgent {
			t.Fatalf("queue order: item %d urgent=%v (%v)", i, urgent, it)
		}
	}
	if items[3].(M)["id"] != older {
		t.Fatal("the non-urgent item comes last")
	}
	// every reason is accepted, anything else is not
	id := post(t, author, "general", "Барлық себептерді тексеретін жазба")
	for _, reason := range Reasons {
		want(t, do(t, "POST", "/api/social/report", newUser(t, "student"), M{"target": "post", "id": id, "reason": reason}), 204)
	}
	want(t, do(t, "POST", "/api/social/report", newUser(t, "student"), M{"target": "post", "id": id, "reason": "boring"}), 400)
}

// ---------- M19.3 own submissions and admin decisions ----------

func TestModeratorCannotDecideOwnOrUndoAdmin(t *testing.T) {
	reset(t)
	mod, admin, author := moderator(t), newUser(t, "admin"), newUser(t, "student")
	own := post(t, mod, "general", "Модератордың өз жазбасы, шағым түседі")
	for i := 0; i < 3; i++ {
		reportAs(t, reporter(t), "post", own, "spam")
	}
	r := want(t, do(t, "POST", "/api/admin/social/post/"+own+"/decision", mod, M{"action": "publish"}), 403)
	if !strings.Contains(r.Body.String(), "own_submission") {
		t.Fatalf("code: %s", r.Body)
	}
	other := post(t, author, "general", "Автордың басқа жазбасы бар")
	cid := want(t, do(t, "POST", "/api/social/posts/"+other+"/comments", author, M{"body": "Басқаның пікірі"}), 201).json(t)["comment"].(M)["id"].(string)
	myc := want(t, do(t, "POST", "/api/social/posts/"+other+"/comments", mod, M{"body": "Модератор пікірі"}), 201).json(t)["comment"].(M)["id"].(string)
	want(t, do(t, "POST", "/api/admin/social/comment/"+myc+"/decision", mod, M{"action": "remove"}), 403)
	want(t, do(t, "POST", "/api/admin/social/comment/"+cid+"/decision", mod, M{"action": "remove", "reason": "abuse"}), 200)

	// what an admin removed, a moderator cannot publish; an admin can
	// (the comment's removal demoted its author: another student from here)
	author = newUser(t, "student")
	id := post(t, author, "general", "Әкімші өшіретін жазба")
	want(t, do(t, "POST", "/api/admin/social/post/"+id+"/decision", admin, M{"action": "remove"}), 200)
	if !scalar[bool](t, `select removed_by_admin from social_posts where id = $1::uuid`, id) {
		t.Fatal("removed_by_admin not set")
	}
	r = want(t, do(t, "POST", "/api/admin/social/post/"+id+"/decision", mod, M{"action": "publish"}), 403)
	if !strings.Contains(r.Body.String(), "admin_decision") {
		t.Fatalf("code: %s", r.Body)
	}
	want(t, do(t, "POST", "/api/admin/social/post/"+id+"/decision", admin, M{"action": "publish"}), 200)
	// a moderator's removal stays undoable by moderators
	id2 := post(t, newUser(t, "student"), "general", "Модератор өшіретін жазба")
	want(t, do(t, "DELETE", "/api/social/posts/"+id2, mod, nil), 204)
	want(t, do(t, "POST", "/api/admin/social/post/"+id2+"/decision", moderator(t), M{"action": "publish"}), 200)
	want(t, do(t, "POST", "/api/admin/social/post/"+id2+"/decision", admin, M{"action": "remove", "reason": "nonsense"}), 400)
}

// ---------- M19.4 score, M19.5 counters ----------

func TestScoreCountsDistinctOtherCommenters(t *testing.T) {
	reset(t)
	a, b, c := newUser(t, "student"), newUser(t, "student"), newUser(t, "student")
	id := post(t, a, "general", "Рейтингті тексеретін жазба")
	score := func() int { return scalar[int](t, `select score from social_posts where id = $1::uuid`, id) }
	for i := 0; i < 3; i++ {
		comment(t, a, id, "", fmt.Sprintf("автордың өз пікірі %d", i))
	}
	if s := score(); s != 0 {
		t.Fatalf("the author's own comments moved the score: %d", s)
	}
	comment(t, b, id, "", "бірінші")
	comment(t, b, id, "", "екінші")
	if s := score(); s != 2 {
		t.Fatalf("one other commenter: %d, want 2", s)
	}
	cc := comment(t, c, id, "", "үшінші")
	if s := score(); s != 4 {
		t.Fatalf("two other commenters: %d, want 4", s)
	}
	if n := scalar[int](t, `select comments from social_posts where id = $1::uuid`, id); n != 6 {
		t.Fatalf("comments %d", n)
	}
	want(t, do(t, "DELETE", "/api/social/comments/"+cc["id"].(string), c, nil), 204)
	if s := score(); s != 2 {
		t.Fatalf("after the delete: %d", s)
	}
}

func TestCountersMoveByOneAndRepair(t *testing.T) {
	reset(t)
	a, b, c := newUser(t, "student"), newUser(t, "student"), newUser(t, "student")
	id := post(t, a, "general", "Санауыштарды тексеретін жазба")
	vote := func(uid int64, v int) {
		want(t, do(t, "POST", "/api/social/posts/"+id+"/vote", uid, M{"value": v}), 200)
	}
	counts := func() string {
		return scalar[string](t, `select up || '/' || down || '/' || likes || '/' || comments from social_posts where id = $1::uuid`, id)
	}
	vote(b, 1)
	vote(c, -1)
	want(t, do(t, "POST", "/api/social/posts/"+id+"/like", b, M{"liked": true}), 200)
	want(t, do(t, "POST", "/api/social/posts/"+id+"/save", c, M{"saved": true}), 200)
	if got := counts(); got != "1/1/1/0" {
		t.Fatalf("counts %s", got)
	}
	vote(c, 1) // -1 → +1: one row updated
	vote(b, 0)
	if got := counts(); got != "1/0/1/0" {
		t.Fatalf("after changes %s", got)
	}
	// a broken counter is put right by the repair function
	exec(t, `update social_posts set up = 40, comments = 9, commenters = 7 where id = $1::uuid`, id)
	exec(t, `select social_recount($1::uuid, null)`, id)
	if got := counts(); got != "1/0/1/0" || scalar[int](t, `select commenters from social_posts where id = $1::uuid`, id) != 0 {
		t.Fatalf("after repair %s", counts())
	}
}

// ---------- M19.5 hot window ----------

func TestHotWindowAndIndex(t *testing.T) {
	reset(t)
	u := newUser(t, "student")
	old := post(t, u, "general", "Отыз күннен асқан ескі жазба")
	exec(t, `update social_posts set created_at = now() - interval '40 days' where id = $1::uuid`, old)
	fresh := post(t, u, "general", "Бүгінгі жаңа жазба")
	has := func(sort string) bool {
		for _, id := range ids(t, want(t, do(t, "GET", "/api/social/feed?topic=general&sort="+sort, 0, nil), 200)) {
			if id == old {
				return true
			}
		}
		return false
	}
	if has("hot") {
		t.Fatal("a 40-day-old post in hot")
	}
	if !has("new") || !has("top") {
		t.Fatal("an old post must stay in new and top")
	}
	// the author's own pending post is in their feed (the second UNION ALL branch), not in anyone else's
	exec(t, `update social_posts set status = 'pending', hold_reason = 'filter' where id = $1::uuid`, fresh)
	in := func(uid int64) bool {
		for _, id := range ids(t, want(t, do(t, "GET", "/api/social/feed", uid, nil), 200)) {
			if id == fresh {
				return true
			}
		}
		return false
	}
	if !in(u) || in(newUser(t, "student")) || in(0) {
		t.Fatal("own pending branch")
	}

	// seeded: 6000 posts over a year; the hot query of the common feed reads an index range, never the whole table
	exec(t, `insert into social_posts (kind, user_id, topic_id, body, created_at)
		select 'student', $1, (select id from social_topics where slug = case when g % 4 = 0 then 'lifehacks' else 'general' end),
			'seed ' || g, now() - (g * interval '87 minutes') from generate_series(1, 6000) g`, u)
	exec(t, `analyze social_posts`)
	plan := explainFeed(t, u)
	if strings.Contains(plan, "Seq Scan on social_posts") {
		t.Fatalf("hot reads the whole table:\n%s", plan)
	}
	if !strings.Contains(plan, "Index") {
		t.Fatalf("no index in the plan:\n%s", plan)
	}
}

// explainFeed captures the SQL of one hot page of the common feed and returns its EXPLAIN.
func explainFeed(t *testing.T, uid int64) string {
	t.Helper()
	var plan []string
	err := db.Tx(ctx(), func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx(), `set local enable_seqscan = on`); err != nil {
			return err
		}
		now := time.Now()
		rows, err := tx.Query(ctx(), `explain `+hotSQLForTest(), uid, now, almatyDate(now))
		if err != nil {
			return err
		}
		plan, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(plan, "\n")
}

// hotSQLForTest is the published branch of the common hot feed as feed() builds it (scaled rank, 30-day window).
func hotSQLForTest() string {
	return scaledWith + `select * from (select ` + postColumnsScaled + `, p.id as pid` + postFrom + scaledFrom +
		` where p.status = 'published' and p.dup_of is null and t.slug <> 'lifehacks' and p.created_at > $2::timestamptz - interval '` + HotWindow + `') q
		order by hot desc, pid desc limit 41`
}

// ---------- M19.6 reply vs delete ----------

func TestReplyAndDeleteDoNotDeadlock(t *testing.T) {
	reset(t)
	a, b := newUser(t, "student"), newUser(t, "student")
	id := post(t, a, "general", "Жауап пен өшіру бір уақытта")
	for i := 0; i < 15; i++ {
		parent := comment(t, a, id, "", fmt.Sprintf("ата пікір %d", i))["id"].(string)
		var wg sync.WaitGroup
		codes := make([]int, 2)
		wg.Add(2)
		go func() {
			defer wg.Done()
			codes[0] = do(t, "POST", "/api/social/posts/"+id+"/comments", b, M{"body": "жауап", "parent_id": parent}).Code
		}()
		go func() { defer wg.Done(); codes[1] = do(t, "DELETE", "/api/social/comments/"+parent, a, nil).Code }()
		wg.Wait()
		if codes[1] != 204 || (codes[0] != 201 && codes[0] != 404) {
			t.Fatalf("round %d: reply %d, delete %d", i, codes[0], codes[1])
		}
	}
	// the lock order itself: a comment's post row is locked before the comment
	err := db.Tx(ctx(), func(tx pgx.Tx) error {
		c := comment(t, b, id, "", "тағы бір")["id"].(string)
		_, err := lockItem(ctx(), tx, "comment", c)
		return err
	})
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		t.Fatalf("lock: %v", err)
	}
}

// ---------- receipts and appeals ----------

func TestReceiptsAndAppeal(t *testing.T) {
	reset(t)
	author, admin, mod := newUser(t, "student"), newUser(t, "admin"), moderator(t)
	r1 := reporter(t)
	id := post(t, author, "general", "Біреуді қудалайтын жазба деп шағым түседі")
	reportAs(t, r1, "post", id, "bullying")
	if got := receiptsFor(r1); len(got) != 1 || !strings.Contains(got[0].text, "Шағымыңыз қабылданды") {
		t.Fatalf("reporter receipt: %v", got)
	}
	got := receiptsFor(author)
	if len(got) != 1 || !strings.Contains(got[0].text, "уақытша жасырылды") || !strings.Contains(got[0].text, "буллинг") || got[0].link != "/feed?id="+id {
		t.Fatalf("author receipt: %v", got)
	}
	// the author's view: why, and the appeal button
	p := want(t, do(t, "GET", "/api/social/posts/"+id, author, nil), 200).json(t)["post"].(M)
	if m := p["moderation"].(M); m["hold"] != "reports" || m["reason"] != "bullying" || m["can_appeal"] != true || m["appeal"] != "none" {
		t.Fatalf("moderation: %v", m)
	}
	// moderator removes: the author gets the removal, the reporter the outcome
	want(t, do(t, "POST", "/api/admin/social/post/"+id+"/decision", mod, M{"action": "remove"}), 200)
	if got := receiptsFor(author); len(got) != 2 || !strings.Contains(got[1].text, "модератор шешімімен өшірілді") {
		t.Fatalf("removal receipt: %v", got)
	}
	if got := receiptsFor(r1); len(got) != 2 || !strings.Contains(got[1].text, "өшірілді") {
		t.Fatalf("reporter outcome: %v", got)
	}

	// appeal: only the author, once, with a note of at most 500
	want(t, do(t, "POST", "/api/social/appeal", r1, M{"target": "post", "id": id}), 404)
	want(t, do(t, "POST", "/api/social/appeal", author, M{"target": "post", "id": id, "note": strings.Repeat("ж", 501)}), 400)
	want(t, do(t, "POST", "/api/social/appeal", author, M{"target": "post", "id": id, "note": "Бұл қудалау емес, әзіл еді"}), 201)
	if r := want(t, do(t, "POST", "/api/social/appeal", author, M{"target": "post", "id": id}), 409); !strings.Contains(r.Body.String(), "appeal_exists") {
		t.Fatalf("second appeal: %s", r.Body)
	}
	// a removal demotes the author (TL0: one post a day): the rest is another student's
	author2 := newUser(t, "student")
	published := post(t, author2, "general", "Жарияланған жазбаға шағым жоқ")
	want(t, do(t, "POST", "/api/social/appeal", author2, M{"target": "post", "id": published}), 409)

	// the admin queue (admins only) and the decision
	want(t, do(t, "GET", "/api/admin/social/appeals", mod, nil), 403)
	items := want(t, do(t, "GET", "/api/admin/social/appeals", admin, nil), 200).json(t)["items"].([]any)
	if len(items) != 1 || items[0].(M)["item_id"] != id || items[0].(M)["note"] != "Бұл қудалау емес, әзіл еді" {
		t.Fatalf("appeals: %v", items)
	}
	aid := fmt.Sprint(int64(items[0].(M)["id"].(float64)))
	want(t, do(t, "POST", "/api/admin/social/appeals/"+aid+"/decision", mod, M{"action": "reverse"}), 403)
	want(t, do(t, "POST", "/api/admin/social/appeals/"+aid+"/decision", admin, M{"action": "maybe"}), 400)
	want(t, do(t, "POST", "/api/admin/social/appeals/"+aid+"/decision", admin, M{"action": "reverse"}), 200)
	if s := statusOf(t, "social_posts", id); s != StatusPublished {
		t.Fatalf("reversed: %s", s)
	}
	if got := receiptsFor(author); !strings.Contains(got[len(got)-1].text, "қайтарылды") {
		t.Fatalf("appeal receipt: %v", got)
	}
	want(t, do(t, "POST", "/api/admin/social/appeals/"+aid+"/decision", admin, M{"action": "reverse"}), 404) // decided once
	if n := scalar[int](t, `select count(*) from audit_log where action = 'social_appeal' and actor_id = $1`, admin); n != 1 {
		t.Fatalf("audit %d", n)
	}

	// uphold on a held comment removes it and marks the admin's decision
	c := comment(t, author2, published, "", "Шағымға ұшырайтын пікір")["id"].(string)
	reportAs(t, reporter(t), "comment", c, "self_harm")
	want(t, do(t, "POST", "/api/social/appeal", author2, M{"target": "comment", "id": c}), 201)
	cl := want(t, do(t, "GET", "/api/social/posts/"+published+"/comments", author2, nil), 200).json(t)["comments"].([]any)
	if m := cl[0].(M)["moderation"].(M); m["appeal"] != "open" || m["can_appeal"] != false {
		t.Fatalf("comment moderation: %v", m)
	}
	aid2 := scalar[int64](t, `select id from social_appeals where comment_id = $1::uuid`, c)
	want(t, do(t, "POST", "/api/admin/social/appeals/"+fmt.Sprint(aid2)+"/decision", admin, M{"action": "uphold"}), 200)
	if s := statusOf(t, "social_comments", c); s != StatusRemoved || !scalar[bool](t, `select removed_by_admin from social_comments where id = $1::uuid`, c) {
		t.Fatalf("upheld: %s", s)
	}
	// the author still sees their own removed comment with the decision; others see the placeholder
	cl = want(t, do(t, "GET", "/api/social/posts/"+published+"/comments", author2, nil), 200).json(t)["comments"].([]any)
	if len(cl) != 1 || cl[0].(M)["body"] != "Шағымға ұшырайтын пікір" || cl[0].(M)["moderation"].(M)["appeal"] != "upheld" {
		t.Fatalf("author's removed comment: %v", cl)
	}
	if n := len(want(t, do(t, "GET", "/api/social/posts/"+published+"/comments", r1, nil), 200).json(t)["comments"].([]any)); n != 0 {
		t.Fatalf("others see %d", n)
	}
	if got := receiptsFor(author2); !strings.Contains(got[len(got)-1].text, "өзгеріссіз") {
		t.Fatalf("upheld receipt: %v", got[len(got)-1])
	}
}

// ---------- filters ----------

func TestPersonalDataFilter(t *testing.T) {
	for _, s := range []string{
		"звоните +7 701 234 56 78", "тел: 8 (701) 234-56-78", "87012345678", "мой номер 7012345678.", "+77071234567",
		"ИИН 990101300123", "жсн:990101300123 қалды",
	} {
		if !PersonalData(s) {
			t.Errorf("missed: %q", s)
		}
	}
	for _, s := range []string{
		"грант 750 000 тг", "2024-2025 оқу жылы", "15.05.2025 сағат 10:00", "аудитория 7-301", "1234567890123 (13 цифр)",
		"IELTS 7.5 керек", "Курс 1, топ 2, 30 орын",
	} {
		if PersonalData(s) {
			t.Errorf("false positive: %q", s)
		}
	}
}

func TestPhoneAndIINAreHeld(t *testing.T) {
	reset(t)
	u, fresh := newUser(t, "student"), newFresh(t, "student")
	r := want(t, do(t, "POST", "/api/social/posts", u, M{"topic": "general", "body": "Сатамын, хабарласыңыз 8 701 234 56 78"}), 201).json(t)["post"].(M)
	if r["status"] != StatusPending || r["moderation"].(M)["reason"] != "personal_data" || r["moderation"].(M)["hold"] != "filter" {
		t.Fatalf("phone post: %v", r)
	}
	id := post(t, u, "general", "Кәдімгі жазба, пікір күтеді")
	c := want(t, do(t, "POST", "/api/social/posts/"+id+"/comments", u, M{"body": "менің ЖСН 990101300123"}), 201).json(t)["comment"].(M)
	if c["status"] != StatusPending {
		t.Fatalf("iin comment: %v", c)
	}
	p := want(t, do(t, "POST", "/api/social/posts", u, M{"topic": "qa", "body": "Қай нұсқа ыңғайлы?",
		"poll": M{"options": []string{"жазыңыз 87012345678", "жоқ"}}}), 201).json(t)["post"].(M)
	if p["status"] != StatusPending {
		t.Fatalf("poll option with a phone: %v", p["status"])
	}
	// a new account cannot smuggle a link in through a poll option
	r2 := want(t, do(t, "POST", "/api/social/posts", fresh, M{"topic": "qa", "body": "Қайсысы жақсы деп ойлайсыз?",
		"poll": M{"options": []string{"t.me/spamchannel", "жоқ"}}}), 403)
	if !strings.Contains(r2.Body.String(), "trust_locked") {
		t.Fatalf("poll link: %s", r2.Body)
	}
}

// ---------- kill switch ----------

func TestWriteKillSwitch(t *testing.T) {
	reset(t)
	u, other, admin := newUser(t, "student"), reporter(t), newUser(t, "admin")
	id := post(t, u, "general", "Тоқтату алдындағы жазба")
	cid := comment(t, u, id, "", "тоқтату алдындағы пікір")["id"].(string)
	t.Setenv("SOCIAL_WRITE_ENABLED", "false")
	for _, c := range []struct {
		path string
		body M
	}{
		{"/api/social/posts", M{"topic": "general", "body": "Тоқтатылған кездегі жазба"}},
		{"/api/social/posts/" + id + "/comments", M{"body": "пікір"}},
		{"/api/social/posts/" + id + "/vote", M{"value": 1}},
		{"/api/social/posts/" + id + "/like", M{"liked": true}},
		{"/api/social/posts/" + id + "/poll", M{"option_id": 1}},
		{"/api/social/comments/" + cid + "/vote", M{"value": 1}},
		{"/api/social/comments/" + cid + "/like", M{"liked": true}},
		{"/api/social/images", nil},
	} {
		r := do(t, "POST", c.path, other, c.body)
		if r.Code != 503 || !strings.Contains(r.Body.String(), "writes_paused") || !strings.Contains(r.Body.String(), "уақытша") {
			t.Errorf("%s: %d %s", c.path, r.Code, r.Body)
		}
	}
	want(t, do(t, "GET", "/api/social/feed", 0, nil), 200)
	want(t, do(t, "GET", "/api/social/posts/"+id+"/comments", other, nil), 200)
	reportAs(t, other, "post", id, "spam")
	want(t, do(t, "POST", "/api/social/posts/"+id+"/save", other, M{"saved": true}), 200)
	want(t, do(t, "POST", "/api/social/posts", admin, M{"topic": "general", "body": "Модератор түсіндірмесі жазылады"}), 201)
}
