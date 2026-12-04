package social

// Fixes from the final backend review before FEATURE_SOCIAL_FEED is turned on.

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
)

// «Сен үшін» carries the same attachments as the common feed (the poll, also_in), and an author muted in the middle
// of a session drops out of the later pages of that session.
func TestForYouPollsAlsoInAndMidSessionMute(t *testing.T) {
	recReset(t)
	viewer, author, other := recStudent(t, "agro", 2), recStudent(t, "vet", 1), recStudent(t, "eng", 3)
	pollID, _ := pollPost(t, author, []string{"Таңертең", "Кешке"}, 3)
	var authorPosts []string
	for i := 0; i < 6; i++ {
		authorPosts = append(authorPosts, recInsert(t, author, "qa", fmt.Sprintf("Автордың жазбасы %d", i), time.Duration(i+1)*time.Hour))
		recInsert(t, other, "qa", fmt.Sprintf("Басқа автордың жазбасы %d", i), time.Duration(i+1)*time.Hour)
	}
	all := forYouAll(t, viewer)
	if !all[pollID] {
		t.Fatal("the poll post is not recommended")
	}
	// the first page of a session: every post has also_in, the poll post has its poll
	r := want(t, do(t, "GET", "/api/social/feed?topic=foryou&limit=50", viewer, nil), 200).json(t)
	for _, p := range r["posts"].([]any) {
		pm := p.(M)
		if _, ok := pm["also_in"].([]any); !ok {
			t.Fatalf("post without also_in: %v", pm)
		}
		if pm["id"] == pollID {
			poll, ok := pm["poll"].(M)
			if !ok || len(poll["options"].([]any)) != 2 {
				t.Fatalf("poll missing in «Сен үшін»: %v", pm["poll"])
			}
		}
	}
	// a session of pages of 2: mute the author after the first page; no later page of it shows the author
	_, m := forYou(t, viewer, "&limit=2")
	want(t, do(t, "POST", "/api/social/mutes", viewer, M{"post_id": authorPosts[0]}), 201)
	next, _ := m["next_cursor"].(string)
	for next != "" {
		r := want(t, do(t, "GET", "/api/social/feed?topic=foryou&limit=2&cursor="+next, viewer, nil), 200).json(t)
		if r["session_id"] != m["session_id"] {
			t.Fatal("the session changed")
		}
		for _, p := range r["posts"].([]any) {
			if a, _ := p.(M)["author"].(M); a != nil && p.(M)["id"] != nil {
				id := p.(M)["id"].(string)
				if id == pollID || contains(authorPosts, id) {
					t.Fatalf("a muted author's post %s on a later page of the session", id)
				}
			}
		}
		next, _ = r["next_cursor"].(string)
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// The trust level's «reactions received» reads only the student's own posts and comments and the reactions on them
// through their indexes: never a scan of every reaction (EXPLAIN with sequential scans priced out).
func TestTrustReactionsUseIndexes(t *testing.T) {
	reset(t)
	author := newUser(t, "student")
	var fans []int64
	for i := 0; i < 5; i++ {
		fans = append(fans, newUser(t, "student"))
	}
	p := post(t, author, "qa", "Реакциялар саналатын жазба")
	c := want(t, do(t, "POST", "/api/social/posts/"+p+"/comments", fans[0], M{"body": "Реакция алатын пікір"}), 201).json(t)["comment"].(M)["id"].(string)
	mine := want(t, do(t, "POST", "/api/social/posts/"+p+"/comments", author, M{"body": "Автордың өз пікірі"}), 201).json(t)["comment"].(M)["id"].(string)
	for _, f := range fans {
		want(t, do(t, "POST", "/api/social/posts/"+p+"/like", f, M{"liked": true}), 200)
		want(t, do(t, "POST", "/api/social/comments/"+mine+"/vote", f, M{"value": 1}), 200)
		want(t, do(t, "POST", "/api/social/comments/"+c+"/vote", f, M{"value": 1}), 200) // not the author's
	}
	want(t, do(t, "POST", "/api/social/posts/"+p+"/vote", author, M{"value": 1}), 200) // own reaction: not counted
	var n int
	err := db.Tx(ctx(), func(tx pgx.Tx) error {
		var age, removed *float64
		var v bool
		var c1, c2, c3 int
		return tx.QueryRow(ctx(), trustSQL, author).Scan(&age, &v, &c1, &c2, &c3, &n, &removed)
	})
	if err != nil {
		t.Fatal(err)
	}
	if n != 10 {
		t.Fatalf("reactions received %d, want 10", n)
	}
	var plan []string
	err = db.Tx(ctx(), func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx(), `set local enable_seqscan = off`); err != nil {
			return err
		}
		rows, err := tx.Query(ctx(), `explain `+trustSQL, author)
		if err != nil {
			return err
		}
		plan, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(plan, "\n")
	if strings.Contains(text, "Seq Scan on social_reactions") {
		t.Fatalf("trust SQL scans every reaction:\n%s", text)
	}
	for _, idx := range []string{"social_reactions_post", "social_reactions_comment"} {
		if !strings.Contains(text, idx) {
			t.Fatalf("trust SQL does not read %s:\n%s", idx, text)
		}
	}
}

// One urgent report hides a student's item at once only from a counted (7-day) TL1+ reporter whose last three
// decided reports were not all rejected; any other urgent report is an ordinary weighted one, and the item still
// comes first in the moderators' queue while it stays published.
func TestUrgentInstantHideNeedsATrustedReporter(t *testing.T) {
	reset(t)
	t.Setenv("SOCIAL_POSTS_PER_DAY", "100")
	author, admin := newUser(t, "student"), newUser(t, "admin")
	// a counted reporter (8 days old) still at TL0: no published activity, not confirmed by the university
	tl0 := newFresh(t, "student")
	exec(t, `update users set created_at = now() - interval '8 days' where id = $1`, tl0)
	a := post(t, author, "general", "TL0 шағымымен жасырылмайтын жазба")
	reportAs(t, tl0, "post", a, "bullying")
	if s := statusOf(t, "social_posts", a); s != StatusPublished {
		t.Fatalf("a TL0 reporter hid an item at once: %s", s)
	}
	// a TL1 account younger than 7 days is not a counted reporter
	young := newUser(t, "student")
	b := post(t, author, "general", "Жас аккаунттың шағымымен жасырылмайтын жазба")
	reportAs(t, young, "post", b, "self_harm")
	if s := statusOf(t, "social_posts", b); s != StatusPublished {
		t.Fatalf("an uncounted reporter hid an item at once: %s", s)
	}
	// both stay published and come first in the queue, marked urgent and flagged
	items := want(t, do(t, "GET", "/api/admin/social/queue", admin, nil), 200).json(t)["items"].([]any)
	got := map[string]M{}
	for _, it := range items {
		got[it.(M)["id"].(string)] = it.(M)
	}
	for _, id := range []string{a, b} {
		if it := got[id]; it == nil || it["urgent"] != true || it["flagged"] != true {
			t.Fatalf("urgent published item %s in the queue: %v", id, it)
		}
	}
	// the TL0 report still counts as an ordinary weighted report: two more counted ones reach SOCIAL_REPORTS_HIDE
	reportAs(t, reporter(t), "post", a, "spam")
	reportAs(t, reporter(t), "post", a, "spam")
	if s := statusOf(t, "social_posts", a); s != StatusPending {
		t.Fatalf("three counted reports including the TL0 one: %s", s)
	}
	// a trusted reporter hides at once…
	trusted := reporter(t)
	c := post(t, author, "general", "Сенімді шағымшы бірден жасыратын жазба")
	reportAs(t, trusted, "post", c, "personal_data")
	if s := statusOf(t, "social_posts", c); s != StatusPending {
		t.Fatalf("a trusted reporter: %s", s)
	}
	// …until their last three decided reports were all rejected
	mod := moderator(t)
	decide := func(id, action string) {
		t.Helper()
		want(t, do(t, "POST", "/api/admin/social/post/"+id+"/decision", mod, M{"action": action}), 200)
	}
	decide(c, "publish")
	for i := 0; i < 2; i++ {
		id := post(t, author, "general", fmt.Sprintf("Негізсіз шағым %d", i))
		reportAs(t, trusted, "post", id, "spam")
		decide(id, "publish")
	}
	d := post(t, author, "general", "Үш рет қабылданбаған шағымшының жазбасы")
	reportAs(t, trusted, "post", d, "bullying")
	if s := statusOf(t, "social_posts", d); s != StatusPublished {
		t.Fatalf("a reporter whose last three reports were rejected hid an item at once: %s", s)
	}
	// one upheld report among the last three gives the instant hide back
	decide(d, "remove")
	e := post(t, newUser(t, "student"), "general", "Қайтадан бірден жасырылатын жазба") // the author is demoted now
	reportAs(t, trusted, "post", e, "bullying")
	if s := statusOf(t, "social_posts", e); s != StatusPending {
		t.Fatalf("after an upheld report: %s", s)
	}
}

// Two identical impression batches at once update the same rows in the same (sorted) order: no deadlock.
func TestConcurrentImpressionBatchesDoNotDeadlock(t *testing.T) {
	recReset(t)
	viewer := recStudent(t, "agro", 2)
	for i := 0; i < 40; i++ {
		recInsert(t, recStudent(t, "vet", 1), "qa", fmt.Sprintf("Көрсетілім жазбасы %d", i), time.Duration(i+1)*time.Minute)
	}
	page, m := forYou(t, viewer, "&limit=40")
	items := []M{}
	for _, id := range page {
		items = append(items, M{"post_id": id, "dwell_ms": 700})
	}
	body := M{"session_id": m["session_id"], "items": items}
	for round := 0; round < 5; round++ {
		start := make(chan struct{})
		var wg sync.WaitGroup
		codes := make([]int, 6)
		for i := range codes {
			r := request(t, "POST", "/api/social/impressions", viewer, body)
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				w := httptest.NewRecorder()
				mux.ServeHTTP(w, r)
				codes[i] = w.Code
			}()
		}
		close(start)
		wg.Wait()
		for i, c := range codes {
			if c != 204 {
				t.Fatalf("round %d batch %d: %d", round, i, c)
			}
		}
	}
}

// Impressions have their own per-account budget (not RATE_WRITE_PER_MIN, not per IP), a daily row cap, and refuse
// another student's feed session; the Origin check stays.
func TestImpressionsBudgetCapAndSession(t *testing.T) {
	recReset(t)
	viewer, other := recStudent(t, "agro", 2), recStudent(t, "agro", 2)
	for i := 0; i < 4; i++ {
		recInsert(t, recStudent(t, "vet", 1), "qa", fmt.Sprintf("Бюджет жазбасы %d", i), time.Duration(i+1)*time.Hour)
	}
	page, m := forYou(t, viewer, "&limit=4")
	sid := m["session_id"].(string)
	batch := M{"session_id": sid, "items": []M{{"post_id": page[0], "dwell_ms": 500}}}
	// the write budget does not apply (per account or per IP)
	t.Setenv("RATE_WRITE_PER_MIN", "1")
	t.Setenv("SOCIAL_IMPRESSIONS_PER_MIN", "3")
	for i := 0; i < 3; i++ {
		want(t, do(t, "POST", "/api/social/impressions", viewer, batch), 204)
	}
	want(t, do(t, "POST", "/api/social/impressions", viewer, batch), 429) // the impressions budget
	t.Setenv("SOCIAL_IMPRESSIONS_PER_MIN", "100000")
	t.Setenv("RATE_WRITE_PER_MIN", "100000")
	// another student's session is refused; an id the server never issued is a list it did not rank
	want(t, do(t, "POST", "/api/social/impressions", other, batch), 400)
	want(t, do(t, "POST", "/api/social/impressions", other, M{"session_id": newUUID(), "items": []M{{"post_id": page[1], "dwell_ms": 500}}}), 204)
	// a hostile origin
	r := request(t, "POST", "/api/social/impressions", viewer, batch)
	r.Header.Set("Origin", "https://evil.example")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("hostile origin: %d", w.Code)
	}
	// the daily cap counts the student's rows of the last 24 hours
	t.Setenv("SOCIAL_IMPRESSIONS_PER_DAY", "2")
	want(t, do(t, "POST", "/api/social/impressions", viewer, M{"session_id": sid, "items": []M{{"post_id": page[1], "dwell_ms": 500}}}), 204)
	want(t, do(t, "POST", "/api/social/impressions", viewer, M{"session_id": sid, "items": []M{{"post_id": page[2], "dwell_ms": 500}}}), 429)
	if n := scalar[int](t, `select count(*) from social_impressions where user_id = $1`, viewer); n != 2 {
		t.Fatalf("rows after the cap: %d", n)
	}
}

// The comment counter trigger locks the post FOR NO KEY UPDATE: a report (a foreign key to the post, FOR KEY SHARE)
// is not blocked by a comment being written on the same post.
func TestCommentTriggerDoesNotBlockForeignKeys(t *testing.T) {
	reset(t)
	author, commenter, rep := newUser(t, "student"), newUser(t, "student"), newUser(t, "student")
	p := post(t, author, "qa", "Құлыпты тексеретін жазба")
	pool, err := db.Pool(ctx())
	if err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx())
	if _, err := tx.Exec(ctx(), `insert into social_comments (post_id, user_id, body) values ($1::uuid, $2, 'Ашық транзакциядағы пікір')`, p, commenter); err != nil {
		t.Fatal(err)
	}
	err = db.Tx(ctx(), func(t2 pgx.Tx) error {
		if _, err := t2.Exec(ctx(), `set local lock_timeout = '2s'`); err != nil {
			return err
		}
		_, err := t2.Exec(ctx(), `insert into social_reports (reporter_id, post_id, reason) values ($1, $2::uuid, 'spam')`, rep, p)
		return err
	})
	if err != nil {
		t.Fatalf("a report waits for the comment's post lock: %v", err)
	}
}

// «My data» lists the student's appeals (without the deciding admin's account id).
func TestExportHasAppeals(t *testing.T) {
	reset(t)
	author := newUser(t, "student")
	p := post(t, author, "qa", "Шағымдалатын жазба")
	exec(t, `update social_posts set status = 'removed', removed_at = now(), mod_reason = 'spam' where id = $1::uuid`, p)
	exec(t, `insert into social_appeals (user_id, post_id, note) values ($1, $2::uuid, 'Менің шағымым')`, author, p)
	m := http.NewServeMux()
	me.Routes(m)
	w := httptest.NewRecorder()
	m.ServeHTTP(w, request(t, "GET", "/api/me/export", author, nil))
	if w.Code != 200 {
		t.Fatalf("export: %d %s", w.Code, w.Body)
	}
	got := resp{w}.json(t)
	list, ok := got["socialAppeals"].([]any)
	if !ok || len(list) != 1 || list[0].(M)["note"] != "Менің шағымым" {
		t.Fatalf("socialAppeals: %v", got["socialAppeals"])
	}
	if _, has := list[0].(M)["decided_by"]; has {
		t.Fatal("the export names the deciding admin")
	}
}

// Edge cases of paging: «Сен үшін» given a cursor of the common feed starts from the top; «following» whose follows
// dropped to none between two pages starts again; a tampered cursor is still 400.
func TestCursorEdgeCasesRestart(t *testing.T) {
	recReset(t)
	viewer := recStudent(t, "agro", 2)
	for i := 0; i < 8; i++ {
		recInsert(t, recStudent(t, "vet", 1), []string{"qa", "grants"}[i%2], fmt.Sprintf("Курсор жазбасы %d", i), time.Duration(i+1)*time.Hour)
	}
	hot := want(t, do(t, "GET", "/api/social/feed?limit=3", viewer, nil), 200).json(t)["next_cursor"].(string)
	r := want(t, do(t, "GET", "/api/social/feed?topic=foryou&limit=3&cursor="+hot, viewer, nil), 200).json(t)
	if r["personalized"] != true || len(r["posts"].([]any)) != 3 {
		t.Fatalf("foryou with a hot cursor: %v", r)
	}
	// personalization off: the hot cursor pages the common feed it came from
	exec(t, `update users set social_personalize = false where id = $1`, viewer)
	first := ids(t, want(t, do(t, "GET", "/api/social/feed?limit=3", viewer, nil), 200))
	second := ids(t, want(t, do(t, "GET", "/api/social/feed?topic=foryou&limit=3&cursor="+hot, viewer, nil), 200))
	for _, id := range second {
		if contains(first, id) {
			t.Fatalf("the hot cursor did not page: %v then %v", first, second)
		}
	}
	exec(t, `update users set social_personalize = true where id = $1`, viewer)
	want(t, do(t, "GET", "/api/social/feed?topic=foryou&cursor="+base64.RawURLEncoding.EncodeToString([]byte(`{"s":"top"}`)), viewer, nil), 400)

	// following: a page with one follow, then the follow is dropped
	want(t, do(t, "POST", "/api/social/topics/qa/follow", viewer, nil), 200)
	c := want(t, do(t, "GET", "/api/social/feed?topic=following&sort=new&limit=2", viewer, nil), 200).json(t)["next_cursor"].(string)
	want(t, do(t, "DELETE", "/api/social/topics/qa/follow", viewer, nil), 200)
	r = want(t, do(t, "GET", "/api/social/feed?topic=following&sort=new&limit=2&cursor="+c, viewer, nil), 200).json(t)
	if len(r["posts"].([]any)) != 2 {
		t.Fatalf("following restarted: %v", r)
	}
	// and the other way round: a common-feed cursor of «following», then a follow appears
	c = want(t, do(t, "GET", "/api/social/feed?topic=following&sort=hot&limit=2", viewer, nil), 200).json(t)["next_cursor"].(string)
	want(t, do(t, "POST", "/api/social/topics/grants/follow", viewer, nil), 200)
	want(t, do(t, "GET", "/api/social/feed?topic=following&sort=hot&limit=2&cursor="+c, viewer, nil), 200)
	// a topic's cursor still does not page the common feed
	tc := want(t, do(t, "GET", "/api/social/feed?topic=qa&sort=new&limit=2", viewer, nil), 200).json(t)["next_cursor"].(string)
	want(t, do(t, "GET", "/api/social/feed?sort=new&cursor="+tc, viewer, nil), 400)
}

// A TL0 account's image upload is refused at upload time: nothing is stored.
func TestTL0ImageUploadRefused(t *testing.T) {
	reset(t)
	fresh := newFresh(t, "student")
	before := scalar[int](t, `select count(*) from social_images`)
	r := upload(t, fresh, "file", jpegBytes(t, 40, 30))
	if r.Code != 403 || !strings.Contains(r.Body.String(), "trust_locked") {
		t.Fatalf("TL0 upload: %d %s", r.Code, r.Body)
	}
	if n := scalar[int](t, `select count(*) from social_images`); n != before {
		t.Fatal("a TL0 upload was stored")
	}
	want(t, upload(t, newUser(t, "student"), "file", jpegBytes(t, 40, 30)), 201)
}

// The rollup stops before the oldest writing transaction still open: a reaction it commits later is counted by the
// next pass instead of falling behind the mark.
func TestRollupWaitsForOpenTransactions(t *testing.T) {
	recReset(t)
	viewer, author := recStudent(t, "agro", 2), recStudent(t, "vet", 1)
	p := recInsert(t, author, "grants", "Ұзақ транзакцияның реакциясы", time.Hour)
	rollup(t)
	pool, err := db.Pool(ctx())
	if err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(ctx(), `insert into social_reactions (user_id, post_id, kind) values ($1, $2::uuid, 'like')`, viewer, p); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	rollup(t) // the reaction is not visible yet
	if err := tx.Commit(ctx()); err != nil {
		t.Fatal(err)
	}
	rollup(t)
	if aff := scalar[float64](t, `select coalesce(sum(score), 0)::float8 from social_user_topic_aff where user_id = $1`, viewer); aff <= 0 {
		t.Fatalf("the reaction of a long transaction was lost: affinity %v", aff)
	}
}
