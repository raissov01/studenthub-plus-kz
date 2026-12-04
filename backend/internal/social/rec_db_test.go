package social

import (
	"math"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

func recReset(t *testing.T) {
	t.Helper()
	reset(t)
	exec(t, `truncate social_feed_sessions, social_user_topic_aff, social_user_author_aff, social_feedback, social_rec_events`)
	exec(t, `update social_rec_state set rolled_at = now() - interval '1 hour'`)
	exec(t, `update users set social_personalize = true where not social_personalize`)
}

// recStudent is a student of KATU with a faculty and a course.
func recStudent(t *testing.T, faculty string, course int) int64 {
	t.Helper()
	id := newUser(t, "student")
	exec(t, `update users set faculty = $2, course = $3, lang = 'kk' where id = $1`, id, faculty, course)
	return id
}

// recInsert stores a published student post of the given age and returns its id.
func recInsert(t *testing.T, uid int64, topic, body string, age time.Duration) string {
	t.Helper()
	return scalar[string](t, `insert into social_posts (kind, user_id, topic_id, body, created_at)
		values ('student', $1, (select id from social_topics where slug = $2), $3, now() - $4::interval) returning id::text`, uid, topic, body, age)
}

func rollup(t *testing.T) RollupReport {
	t.Helper()
	var rep RollupReport
	err := db.Tx(ctx(), func(tx pgx.Tx) error {
		var err error
		// «now» of the pass = the database clock + the 2 s the pass stops short of: everything written so far is in,
		// everything written after this call is for the next pass
		var now time.Time
		if err := tx.QueryRow(ctx(), `select clock_timestamp()`).Scan(&now); err != nil {
			return err
		}
		rep, err = Rollup(ctx(), tx, now.Add(2*time.Second))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func near(a, b float64) bool { return math.Abs(a-b) < 0.01 }

func forYou(t *testing.T, uid int64, query string) (ids []string, m M) {
	t.Helper()
	r := want(t, do(t, "GET", "/api/social/feed?topic=foryou"+query, uid, nil), 200)
	return ids2(t, r), r.json(t)
}

func ids2(t *testing.T, r resp) []string { t.Helper(); return ids(t, r) }

func TestForYouPagesDoNotRepeat(t *testing.T) {
	recReset(t)
	viewer := recStudent(t, "agro", 2)
	authors := []int64{recStudent(t, "agro", 2), recStudent(t, "vet", 1), recStudent(t, "eng", 3), recStudent(t, "eng", 4)}
	topics := []string{"grants", "qa", "events", "general", "materials"}
	all := map[string]bool{}
	for i := 0; i < 23; i++ {
		all[recInsert(t, authors[i%4], topics[i%5], "Жазба нөмірі "+strings.Repeat("а", i+1), time.Duration(i)*time.Hour)] = true
	}
	own := recInsert(t, viewer, "qa", "Өз жазбам, маған ұсынылмайды", time.Minute)

	p1, m1 := forYou(t, viewer, "&limit=10&sort=top")
	if len(p1) != 10 || m1["personalized"] != true || !reUUID.MatchString(m1["session_id"].(string)) || m1["next_cursor"] == nil {
		t.Fatalf("page 1: %d posts, %v", len(p1), m1["personalized"])
	}
	c1 := m1["next_cursor"].(string)
	p2, m2 := forYou(t, viewer, "&limit=10&cursor="+c1)
	p3, m3 := forYou(t, viewer, "&limit=10&cursor="+m2["next_cursor"].(string))
	if len(p2) != 10 || len(p3) != 3 || m3["next_cursor"] != nil || m2["session_id"] != m1["session_id"] {
		t.Fatalf("pages %d %d %d next %v", len(p1), len(p2), len(p3), m3["next_cursor"])
	}
	seen := map[string]bool{}
	for _, id := range append(append(append([]string{}, p1...), p2...), p3...) {
		if seen[id] || !all[id] || id == own {
			t.Fatalf("post %s repeated, unknown or the viewer's own", id)
		}
		seen[id] = true
	}
	if len(seen) != 23 {
		t.Fatalf("%d of 23 posts over the pages", len(seen))
	}
	// the same cursor is the same page, whatever happened in between
	recInsert(t, authors[0], "qa", "Сессиядан кейін шыққан жаңа жазба", 0)
	again, _ := forYou(t, viewer, "&limit=10&cursor="+c1)
	if strings.Join(again, ",") != strings.Join(p2, ",") {
		t.Fatal("a cursor page changed")
	}
	// a tampered cursor and a rec cursor on the common feed are 400; a common-feed cursor restarts «Сен үшін»
	want(t, do(t, "GET", "/api/social/feed?topic=foryou&cursor=AAAA", viewer, nil), 400)
	hot := want(t, do(t, "GET", "/api/social/feed?limit=5", viewer, nil), 200).json(t)["next_cursor"].(string)
	_ = hot // a common-feed cursor restarts «Сен үшін» (TestCursorEdgeCasesRestart); here it would serve a session
	want(t, do(t, "GET", "/api/social/feed?cursor="+c1, viewer, nil), 400)

	// a new ranking: what the earlier pages sent goes behind what is new, and the feed is never empty
	f1, mf := forYou(t, viewer, "&limit=10")
	if len(f1) != 10 || all[f1[0]] || mf["session_id"] == m1["session_id"] {
		t.Fatalf("fresh session: %d posts, first one already served: %v", len(f1), all[f1[0]])
	}
	for _, id := range f1[1:] {
		if !all[id] {
			t.Fatalf("unexpected post %s", id)
		}
	}
	posts := mf["posts"].([]any)
	if _, has := posts[1].(M)["why"]; has {
		t.Fatalf("a post shown again carries a reason: %v", posts[1].(M)["why"])
	}
	// a cursor whose session is gone ranks again instead of failing
	exec(t, `delete from social_feed_sessions where id = $1::uuid`, m1["session_id"])
	g, mg := forYou(t, viewer, "&limit=10&cursor="+c1)
	if len(g) != 10 || mg["session_id"] == m1["session_id"] {
		t.Fatalf("lost session: %d posts", len(g))
	}
	// a post removed after the ranking drops out of its page
	_, mh := forYou(t, viewer, "&limit=5")
	exec(t, `update social_posts set status = 'removed' where id = any($1::uuid[])`, ids2(t, want(t, do(t, "GET", "/api/social/feed?topic=foryou&limit=5&cursor="+mh["next_cursor"].(string), viewer, nil), 200))[:2])
	h2, _ := forYou(t, viewer, "&limit=5&cursor="+mh["next_cursor"].(string))
	if len(h2) != 3 {
		t.Fatalf("page with two removed posts has %d", len(h2))
	}
}

func TestForYouSwitchVisitorAndPrivacyToggle(t *testing.T) {
	recReset(t)
	viewer, author := recStudent(t, "agro", 2), recStudent(t, "agro", 2)
	a := recInsert(t, author, "grants", "Грант туралы жазба, бәріне пайдалы", time.Hour)
	recInsert(t, author, "qa", "Сұрақ: жатақханаға қалай тұруға болады?", 2*time.Hour)
	hot := strings.Join(ids2(t, want(t, do(t, "GET", "/api/social/feed", 0, nil), 200)), ",")

	// a visitor: the common hot feed, marked as not personalized, with a hot cursor
	g, mg := forYou(t, 0, "")
	if strings.Join(g, ",") != hot || mg["personalized"] != false || mg["session_id"] != nil {
		t.Fatalf("visitor: %v %v", g, mg["personalized"])
	}
	want(t, do(t, "POST", "/api/social/impressions", 0, M{"session_id": newUUID(), "items": []M{{"post_id": a, "dwell_ms": 1500}}}), 401)

	// the switch is on by default; the student's impressions are stored
	if s := want(t, do(t, "GET", "/api/social/settings", viewer, nil), 200).json(t); s["personalize"] != true {
		t.Fatalf("%v", s)
	}
	_, m := forYou(t, viewer, "")
	if m["personalized"] != true {
		t.Fatal("a signed-in student must get the personalized feed")
	}
	sid := m["session_id"].(string)
	want(t, do(t, "POST", "/api/social/impressions", viewer, M{"session_id": sid, "items": []M{{"post_id": a, "dwell_ms": 4000, "opened": true}}}), 204)
	exec(t, `insert into social_user_topic_aff (user_id, topic_id, score) values ($1, 1, 3)`, viewer)
	exec(t, `insert into social_user_author_aff (user_id, target, score) values ($1, 'ch:1', 3)`, viewer)
	want(t, do(t, "POST", "/api/social/posts/"+a+"/hide", viewer, nil), 200)
	if n := scalar[int](t, `select count(*) from social_impressions where user_id = $1`, viewer); n != 1 {
		t.Fatalf("%d impressions", n)
	}

	// off: what was learned is deleted, nothing more is logged, «Сен үшін» is the plain hot feed
	if s := want(t, do(t, "PUT", "/api/social/settings", viewer, M{"personalize": false}), 200).json(t); s["personalize"] != false {
		t.Fatalf("%v", s)
	}
	for _, table := range []string{"social_impressions", "social_user_topic_aff", "social_user_author_aff", "social_feed_sessions"} {
		if n := scalar[int](t, `select count(*) from `+table+` where user_id = $1`, viewer); n != 0 {
			t.Fatalf("%s keeps %d rows of a student who switched personalization off", table, n)
		}
	}
	want(t, do(t, "POST", "/api/social/impressions", viewer, M{"session_id": newUUID(), "items": []M{{"post_id": a, "dwell_ms": 4000}}}), 204)
	if n := scalar[int](t, `select count(*) from social_impressions where user_id = $1`, viewer); n != 0 {
		t.Fatalf("%d impressions logged with personalization off", n)
	}
	off, mo := forYou(t, viewer, "")
	if strings.Join(off, ",") != hot || mo["personalized"] != false {
		t.Fatalf("off: %v %v", off, mo["personalized"])
	}
	for _, p := range mo["posts"].([]any) {
		if _, has := p.(M)["why"]; has {
			t.Fatal("the plain feed carries a reason")
		}
	}
	// a reaction of a student who is off teaches nothing
	want(t, do(t, "POST", "/api/social/posts/"+a+"/like", viewer, M{"liked": true}), 200)
	rollup(t)
	if n := scalar[int](t, `select count(*) from social_user_topic_aff where user_id = $1`, viewer); n != 0 {
		t.Fatal("affinity learned with personalization off")
	}
	want(t, do(t, "PUT", "/api/social/settings", viewer, M{}), 400)
	want(t, do(t, "PUT", "/api/social/settings", viewer, M{"personalize": true}), 200)
	if _, m := forYou(t, viewer, ""); m["personalized"] != true {
		t.Fatal("back on")
	}
	want(t, do(t, "GET", "/api/social/settings", 0, nil), 401)

	// FEATURE_SOCIAL_REC off: the tab does not exist, the rest of the feed is untouched
	t.Setenv("FEATURE_SOCIAL_REC", "off")
	want(t, do(t, "GET", "/api/social/feed?topic=foryou", viewer, nil), 404)
	want(t, do(t, "GET", "/api/social/feed?topic=foryou", 0, nil), 404)
	want(t, do(t, "POST", "/api/social/impressions", viewer, M{"session_id": sid, "items": []M{{"post_id": a}}}), 404)
	want(t, do(t, "POST", "/api/social/posts/"+a+"/hide", viewer, nil), 404)
	want(t, do(t, "GET", "/api/social/settings", viewer, nil), 404)
	want(t, do(t, "PUT", "/api/social/settings", viewer, M{"personalize": true}), 404)
	want(t, do(t, "GET", "/api/social/feed", viewer, nil), 200)
}

func TestImpressionsTakePositionFromTheSession(t *testing.T) {
	recReset(t)
	viewer, author, other := recStudent(t, "agro", 2), recStudent(t, "vet", 1), recStudent(t, "eng", 1)
	for i := 0; i < 6; i++ {
		recInsert(t, []int64{author, other}[i%2], "qa", "Сұрақ нөмірі "+strings.Repeat("?", i+1), time.Duration(i)*time.Hour)
	}
	own := recInsert(t, viewer, "qa", "Өз жазбамды өзім көрдім", time.Minute)
	page, m := forYou(t, viewer, "&limit=4")
	sid := m["session_id"].(string)
	send := func(uid int64, body any, code int) {
		t.Helper()
		want(t, do(t, "POST", "/api/social/impressions", uid, body), code)
	}

	send(viewer, M{"session_id": sid, "items": []M{{"post_id": page[2], "dwell_ms": 1200}, {"post_id": page[0], "dwell_ms": 59000, "opened": true},
		{"post_id": own, "dwell_ms": 5000}, {"post_id": newUUID(), "dwell_ms": 5000}}}, 204)
	// the client cannot choose the position, the source or the propensity: unknown fields are ignored
	send(viewer, M{"session_id": sid, "items": []M{{"post_id": page[2], "dwell_ms": 2000, "position": 0, "source": "explore", "propensity": 0.01}, {"post_id": page[0], "dwell_ms": 59000}}}, 204)
	type row struct {
		surface  string
		position *int16
		source   *string
		dwell    int
		opened   bool
	}
	get := func(post string) (r row, n int) {
		err := db.Tx(ctx(), func(tx pgx.Tx) error {
			if err := tx.QueryRow(ctx(), `select count(*) from social_impressions where user_id = $1 and post_id = $2::uuid`, viewer, post).Scan(&n); err != nil || n == 0 {
				return err
			}
			return tx.QueryRow(ctx(), `select surface, position, source, dwell_ms, opened from social_impressions where user_id = $1 and post_id = $2::uuid order by id limit 1`,
				viewer, post).Scan(&r.surface, &r.position, &r.source, &r.dwell, &r.opened)
		})
		if err != nil {
			t.Fatal(err)
		}
		return r, n
	}
	if r, n := get(page[2]); n != 1 || r.surface != "foryou" || r.position == nil || *r.position != 2 || r.source == nil || r.dwell != 3200 || r.opened {
		t.Fatalf("%+v x%d", r, n)
	}
	if r, _ := get(page[0]); r.dwell != 60000 || !r.opened || *r.position != 0 {
		t.Fatalf("dwell is capped at a minute and «opened» stays: %+v", r)
	}
	if _, n := get(own); n != 0 {
		t.Fatal("the student's own post was logged")
	}
	if n := scalar[int](t, `select count(*) from social_impressions where user_id = $1`, viewer); n != 2 {
		t.Fatalf("%d rows", n)
	}
	// another feed (a session id the server does not know), and the post page
	send(viewer, M{"session_id": newUUID(), "items": []M{{"post_id": page[1], "dwell_ms": 1500}}}, 204)
	send(viewer, M{"session_id": newUUID(), "surface": "post", "items": []M{{"post_id": page[1], "opened": true}}}, 204)
	if n := scalar[int](t, `select count(*) from social_impressions where user_id = $1 and post_id = $2::uuid and position is null and surface in ('feed', 'post')`, viewer, page[1]); n != 2 {
		t.Fatalf("%d", n)
	}
	// somebody else's session id is refused, and nothing is logged
	stranger := recStudent(t, "eng", 2)
	send(stranger, M{"session_id": sid, "items": []M{{"post_id": page[3], "dwell_ms": 1500}}}, 400)
	if n := scalar[int](t, `select count(*) from social_impressions where user_id = $1`, stranger); n != 0 {
		t.Fatalf("stranger rows %d", n)
	}
	// a post that is not public is not logged
	exec(t, `update social_posts set status = 'pending' where id = $1::uuid`, page[3])
	send(viewer, M{"session_id": sid, "items": []M{{"post_id": page[3], "dwell_ms": 1500}}}, 204)
	if _, n := get(page[3]); n != 0 {
		t.Fatal("a pending post was logged")
	}
	for _, bad := range []any{M{"session_id": "x", "items": []M{{"post_id": page[0]}}}, M{"session_id": sid}, M{"session_id": sid, "items": []M{{"post_id": "nope"}}},
		M{"session_id": sid, "items": []M{{"post_id": page[0], "dwell_ms": -5}}}, "{", M{"session_id": sid, "items": make([]M, 51)}} {
		send(viewer, bad, 400)
	}
	// seen once a moment ago: the next ranking puts these behind the posts not seen yet
	next, _ := forYou(t, viewer, "&limit=2")
	for _, id := range next {
		if id == page[0] || id == page[1] || id == page[2] {
			t.Fatalf("a post seen a moment ago leads the next ranking: %v", next)
		}
	}
}

func TestRollupOnFixture(t *testing.T) {
	recReset(t)
	author := recStudent(t, "eng", 4)
	var agro []int64
	for i := 0; i < 6; i++ {
		agro = append(agro, recStudent(t, "agro", 2))
	}
	vet := recStudent(t, "vet", 1)
	a := recInsert(t, author, "grants", "Грант үшін", 2*time.Hour)                        // short text: 3 s is «read»
	b := recInsert(t, author, "qa", strings.Repeat("Ұзақ сұрақ мәтіні. ", 20), time.Hour) // 380 characters: 9.5 s
	imp := func(uid int64, post string, dwell int, opened bool, ago time.Duration) {
		t.Helper()
		exec(t, `insert into social_impressions (user_id, post_id, session_id, dwell_ms, opened, seen_at, updated_at)
			values ($1, $2::uuid, gen_random_uuid(), $3, $4, now() - $5::interval, now() - $5::interval)`, uid, post, dwell, opened, ago)
	}
	// post a: six agro students saw it (four opened it, one read it, one scrolled past), and one vet student scrolled past
	for i, uid := range agro {
		switch {
		case i < 4:
			imp(uid, a, 500, true, 15*time.Minute)
		case i == 4:
			imp(uid, a, 3500, false, 15*time.Minute)
		default:
			imp(uid, a, 300, false, 15*time.Minute)
		}
	}
	imp(vet, a, 200, false, 15*time.Minute)
	// post b: three agro students; 5 s is not enough for a long text, 12 s is
	imp(agro[1], b, 5000, false, 15*time.Minute)
	imp(agro[2], b, 12000, false, 15*time.Minute)
	imp(agro[3], b, 12000, false, 15*time.Minute)
	want(t, do(t, "POST", "/api/social/posts/"+a+"/like", agro[0], M{"liked": true}), 200)
	want(t, do(t, "POST", "/api/social/posts/"+a+"/save", agro[0], M{"saved": true}), 200)
	want(t, do(t, "POST", "/api/social/posts/"+b+"/vote", agro[0], M{"value": -1}), 200)
	want(t, do(t, "POST", "/api/social/posts/"+b+"/comments", agro[1], M{"body": "Мен де осыны білгім келеді"}), 201)
	want(t, do(t, "POST", "/api/social/posts/"+b+"/hide", agro[3], nil), 200)
	want(t, do(t, "POST", "/api/social/posts/"+a+"/like", author, M{"liked": true}), 200) // own post: teaches nothing
	exec(t, `insert into social_feed_sessions (id, user_id, algo, ids, sources, reasons, propensity, created_at)
		values (gen_random_uuid(), $1, 'rec_v1', '{}', '{}', '{}', '{}', now() - interval '3 hours')`, vet)

	rep := rollup(t)
	if rep.Posts != 2 || rep.Sessions != 1 {
		t.Fatalf("%+v", rep)
	}
	type stats struct{ viewers, engaged, scroll, hides int }
	st := func(post string) (s stats) {
		err := db.Tx(ctx(), func(tx pgx.Tx) error {
			return tx.QueryRow(ctx(), `select viewers, engaged, scroll_past, hides from social_post_stats where post_id = $1::uuid`, post).Scan(&s.viewers, &s.engaged, &s.scroll, &s.hides)
		})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	if s := st(a); s != (stats{7, 5, 2, 0}) {
		t.Fatalf("post a: %+v", s)
	}
	// b: agro[1] commented (engaged without reading long enough), agro[2] and agro[3] read it; agro[3] hid it
	if s := st(b); s != (stats{3, 3, 0, 1}) {
		t.Fatalf("post b: %+v", s)
	}
	cohorts := func(post string) string {
		return scalar[string](t, `select coalesce(string_agg(cohort || '=' || viewers || '/' || engaged, ' ' order by cohort), '') from social_post_cohort_stats where post_id = $1::uuid`, post)
	}
	// k-anonymity: the vet student (alone in the cohort) and post b's three viewers leave no cohort row
	if c := cohorts(a); c != "course:katu/2=6/5 fac:katu/agro=6/5 uni:katu=7/5" {
		t.Fatalf("cohorts of a: %s", c)
	}
	if c := cohorts(b); c != "" {
		t.Fatalf("cohorts of b: %s", c)
	}
	topic := func(uid int64, slug string) float64 {
		return scalar[float64](t, `select coalesce((select a.score::float8 from social_user_topic_aff a join social_topics t on t.id = a.topic_id where a.user_id = $1 and t.slug = $2), 0)`, uid, slug)
	}
	auth := func(uid int64) float64 {
		return scalar[float64](t, `select coalesce((select score::float8 from social_user_author_aff where user_id = $1 and target = $2), 0)`, uid, "u:"+itoa64(author))
	}
	checks := []struct {
		name      string
		got, want float64
	}{
		{"like + save + open", topic(agro[0], "grants"), 3.5},
		{"downvote", topic(agro[0], "qa"), -1},
		{"author: like + save + open − downvote", auth(agro[0]), 2.5},
		{"open", topic(agro[1], "grants"), 0.5},
		{"comment (5 s on a long text is not a read)", topic(agro[1], "qa"), 2},
		{"read", topic(agro[2], "qa"), 0.15},
		{"hide + read", topic(agro[3], "qa"), -3.85},
		{"author: hide + read + open", auth(agro[3]), -1.35},
		{"read a short text", topic(agro[4], "grants"), 0.15},
		{"scroll past", topic(agro[5], "grants"), -0.05},
		{"scroll past (vet)", topic(vet, "grants"), -0.05},
		{"own post", topic(author, "grants"), 0},
	}
	for _, c := range checks {
		if !near(c.got, c.want) {
			t.Errorf("%s: %.3f, want %.3f", c.name, c.got, c.want)
		}
	}
	// exactly once: another pass with nothing new changes nothing
	rollup(t)
	if !near(topic(agro[0], "grants"), 3.5) || !near(topic(vet, "grants"), -0.05) || st(a) != (stats{7, 5, 2, 0}) {
		t.Fatalf("a second pass counted again: %.3f %.3f", topic(agro[0], "grants"), topic(vet, "grants"))
	}
	// a longer dwell later adds only the difference: −0.05 becomes +0.15
	exec(t, `update social_impressions set dwell_ms = 4000, updated_at = now() where user_id = $1`, vet)
	rollup(t)
	if !near(topic(vet, "grants"), 0.15) || st(a) != (stats{7, 6, 1, 0}) {
		t.Fatalf("after a longer dwell: %.3f %+v", topic(vet, "grants"), st(a))
	}
	// decay: a score halves in 21 days, then the new signal is added
	exec(t, `update social_user_topic_aff set score = 4, updated_at = now() - interval '21 days' where user_id = $1`, vet)
	want(t, do(t, "POST", "/api/social/posts/"+a+"/like", vet, M{"liked": true}), 200)
	rollup(t)
	if !near(topic(vet, "grants"), 3) {
		t.Fatalf("decayed score %.3f, want 3", topic(vet, "grants"))
	}
	// the ranking reads it: the affinity (decayed to now) and, for a new agro student, the post with its reason
	err := db.Tx(ctx(), func(tx pgx.Tx) error {
		u, err := loadRecUser(ctx(), tx, agro[0], Weights(), time.Now())
		if err != nil {
			return err
		}
		if !near(u.TopicAff["grants"], 3.5) || !near(u.AuthorAff["u:"+itoa64(author)], 2.5) || !u.Seen[a].Acted || u.Uni != "katu" || u.Faculty != "agro" || u.Course != 2 {
			t.Errorf("state: %+v", u)
		}
		pool, err := livePool(ctx(), tx, Weights(), time.Now())
		if err != nil {
			return err
		}
		for _, p := range pool {
			if p.ID == a && (p.Viewers != 7 || p.Engaged != 6 || p.Cohorts["fac:katu/agro"].Viewers != 6 || p.Lang != "kk" || p.TopicMean <= Weights().DefaultRate) {
				t.Errorf("pool: %+v", p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	fresh := recStudent(t, "agro", 2)
	_, m := forYou(t, fresh, "")
	found := false
	for _, p := range m["posts"].([]any) {
		if p.(M)["id"] == a {
			found = true
			y, _ := p.(M)["why"].(M)
			if y == nil || y["text_kk"] == "" || y["text_ru"] == "" || strings.Contains(y["text_kk"].(string), "топ") {
				t.Fatalf("why of a popular post: %v", y)
			}
		}
	}
	if !found {
		t.Fatal("the popular post is not recommended")
	}
	// the hidden post is gone for the student who hid it, and comes back with the undo
	hidden, _ := forYou(t, agro[3], "")
	if strings.Contains(strings.Join(hidden, ","), b) {
		t.Fatal("a hidden post is recommended")
	}
	want(t, do(t, "DELETE", "/api/social/posts/"+b+"/hide", agro[3], nil), 200)
	back, _ := forYou(t, agro[3], "")
	if !strings.Contains(strings.Join(back, ","), b) {
		t.Fatal("the post did not come back after the undo")
	}
	want(t, do(t, "POST", "/api/social/posts/"+newUUID()+"/hide", agro[3], nil), 404)

	// retention: impressions older than 90 days go with the daily cron
	exec(t, `update social_impressions set seen_at = now() - interval '91 days' where user_id = $1`, vet)
	if err := db.Tx(ctx(), func(tx pgx.Tx) error { return pruneRec(ctx(), tx) }); err != nil {
		t.Fatal(err)
	}
	if n := scalar[int](t, `select count(*) from social_impressions where user_id = $1`, vet); n != 0 {
		t.Fatal("old impressions kept")
	}
	// «my data»: a student reads only their own rows; the aggregates and sessions are server-only
	err = db.WithUser(ctx(), agro[0], func(tx pgx.Tx) error {
		var n, mine int
		if err := tx.QueryRow(ctx(), `select count(*), count(*) filter (where user_id = $1) from social_impressions`, agro[0]).Scan(&n, &mine); err != nil {
			return err
		}
		if n != 1 || mine != 1 {
			t.Errorf("app_user sees %d impressions, %d own", n, mine)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"social_post_stats", "social_post_cohort_stats", "social_feed_sessions", "social_rec_state", "social_rec_events"} {
		if db.WithUser(ctx(), agro[0], func(tx pgx.Tx) error { _, err := tx.Exec(ctx(), `select * from `+table); return err }) == nil {
			t.Errorf("app_user reads %s", table)
		}
	}
}

func itoa64(n int64) string { return strconv.FormatInt(n, 10) }

func TestRollupCron(t *testing.T) {
	recReset(t)
	t.Setenv("CRON_SECRET", "cron-secret-for-tests")
	call := func(token string) *httptest.ResponseRecorder {
		r := request(t, "GET", "/api/cron/social-rec", 0, nil)
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	exec(t, `delete from cron_runs where endpoint = '/api/cron/social-rec'`)
	if w := call(""); w.Code != 401 {
		t.Fatalf("no secret: %d", w.Code)
	}
	if w := call("wrong"); w.Code != 401 {
		t.Fatalf("wrong secret: %d", w.Code)
	}
	if n := scalar[int](t, `select count(*) from cron_runs where endpoint = '/api/cron/social-rec'`); n != 0 {
		t.Fatal("a refused call was recorded")
	}
	before := scalar[time.Time](t, `select rolled_at from social_rec_state`)
	if w := call("cron-secret-for-tests"); w.Code != 200 || !strings.Contains(w.Body.String(), `"posts"`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if n := scalar[int](t, `select count(*) from cron_runs where endpoint = '/api/cron/social-rec'`); n != 1 {
		t.Fatal("the run was not recorded")
	}
	if !scalar[time.Time](t, `select rolled_at from social_rec_state`).After(before) {
		t.Fatal("the rollup did not move on")
	}
	t.Setenv("FEATURE_SOCIAL_REC", "off")
	if w := call("cron-secret-for-tests"); w.Code != 404 {
		t.Fatalf("switch off: %d", w.Code)
	}
}

func TestRollupMarksAnEarlierImpressionEngaged(t *testing.T) {
	recReset(t)
	author, reader := recStudent(t, "eng", 4), recStudent(t, "agro", 2)
	p := recInsert(t, author, "qa", "Кеше көрілген, бүгін ұнаған жазба", 72*time.Hour)
	exec(t, `insert into social_impressions (user_id, post_id, session_id, dwell_ms, seen_at, updated_at)
		values ($1, $2::uuid, gen_random_uuid(), 300, now() - interval '2 days', now() - interval '2 days')`, reader, p)
	rollup(t)
	if scalar[bool](t, `select engaged from social_impressions where user_id = $1`, reader) {
		t.Fatal("a scroll-past is engaged")
	}
	want(t, do(t, "POST", "/api/social/posts/"+p+"/save", reader, M{"saved": true}), 200)
	rollup(t)
	if !scalar[bool](t, `select engaged from social_impressions where user_id = $1`, reader) {
		t.Fatal("the save did not mark the earlier impression")
	}
	if v, e := scalar[int](t, `select viewers from social_post_stats where post_id = $1::uuid`, p), scalar[int](t, `select engaged from social_post_stats where post_id = $1::uuid`, p); v != 1 || e != 1 {
		t.Fatalf("stats %d/%d", v, e)
	}
}

// forYouAll is every post «Сен үшін» has for the student over all its pages.
func forYouAll(t *testing.T, uid int64) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	got, m := forYou(t, uid, "&limit=50")
	for {
		for _, id := range got {
			out[id] = true
		}
		next, _ := m["next_cursor"].(string)
		if next == "" {
			return out
		}
		got, m = forYou(t, uid, "&limit=50&cursor="+next)
	}
}

// A muted channel's and a muted student's posts never enter «Сен үшін» (social_mutes, loadMuteKeys).
func TestForYouSkipsMutedAuthors(t *testing.T) {
	recReset(t)
	viewer, other, author := recStudent(t, "agro", 2), recStudent(t, "agro", 2), recStudent(t, "vet", 1)
	ch := channelPosts(t, "muted-ch", "grants", 2, 1)
	student := recInsert(t, author, "qa", "Жасырылатын студенттің жазбасы", time.Hour)
	kept := recInsert(t, other, "qa", "Басқа студенттің жазбасы қалады", time.Hour)
	if f := forYouAll(t, viewer); !f[ch[0]] || !f[ch[1]] || !f[student] || !f[kept] {
		t.Fatalf("before the mutes: %v", f)
	}
	want(t, do(t, "POST", "/api/social/mutes", viewer, M{"post_id": ch[0]}), 201)
	want(t, do(t, "POST", "/api/social/mutes", viewer, M{"post_id": student}), 201)
	f := forYouAll(t, viewer)
	if f[ch[0]] || f[ch[1]] || f[student] || !f[kept] {
		t.Fatalf("after the mutes: %v", f)
	}
	// someone else's tab is not affected
	if f := forYouAll(t, other); !f[ch[1]] || !f[student] {
		t.Fatalf("another student's tab: %v", f)
	}
}

// A merged duplicate (social_posts.dup_of) never enters «Сен үшін»; the post it repeats does.
func TestForYouSkipsDuplicates(t *testing.T) {
	recReset(t)
	viewer := recStudent(t, "agro", 2)
	a := channelPosts(t, "first-ch", "grants", 1, 2)[0]
	b := channelPosts(t, "second-ch", "grants", 1, 1)[0]
	if f := forYouAll(t, viewer); !f[a] || !f[b] {
		t.Fatalf("before the merge: %v", f)
	}
	exec(t, `update social_posts set dup_of = $1::uuid where id = $2::uuid`, a, b)
	if f := forYouAll(t, viewer); !f[a] || f[b] {
		t.Fatalf("after the merge: %v", f)
	}
}

// A TL0 post held for a moderator (hold_reason «trust») is not a candidate until it is published.
func TestForYouSkipsPostsHeldForTrust(t *testing.T) {
	recReset(t)
	viewer, fresh := recStudent(t, "agro", 2), newFresh(t, "student")
	p := want(t, do(t, "POST", "/api/social/posts", fresh, M{"topic": "qa", "body": "Жаңа аккаунттың алғашқы жазбасы"}), 201).json(t)["post"].(M)
	if p["status"] != "pending" {
		t.Fatalf("TL0 post: %v", p["status"])
	}
	if f := forYouAll(t, viewer); f[p["id"].(string)] {
		t.Fatal("a held post is recommended")
	}
	exec(t, `update social_posts set status = 'published', hold_reason = null where id = $1::uuid`, p["id"])
	if f := forYouAll(t, viewer); !f[p["id"].(string)] {
		t.Fatal("the published post is not recommended")
	}
}

// A poll vote marks the impression of the post engaged (also an impression from before the vote).
func TestRollupPollVoteIsEngaged(t *testing.T) {
	recReset(t)
	author, reader := recStudent(t, "eng", 4), recStudent(t, "agro", 2)
	p, opts := pollPost(t, author, []string{"Иә", "Жоқ"}, 3)
	exec(t, `insert into social_impressions (user_id, post_id, session_id, dwell_ms, seen_at, updated_at)
		values ($1, $2::uuid, gen_random_uuid(), 300, now() - interval '2 days', now() - interval '2 days')`, reader, p)
	rollup(t)
	if scalar[bool](t, `select engaged from social_impressions where user_id = $1`, reader) {
		t.Fatal("a scroll-past is engaged")
	}
	want(t, do(t, "POST", "/api/social/posts/"+p+"/poll", reader, M{"option_id": opts[0]}), 200)
	rollup(t)
	if !scalar[bool](t, `select engaged from social_impressions where user_id = $1`, reader) {
		t.Fatal("the poll vote did not mark the impression")
	}
}
