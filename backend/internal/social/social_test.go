package social

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/analytics"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

func TestMain(m *testing.M) {
	os.Setenv("SESSION_SECRET", strings.Repeat("s", 48))
	os.Setenv("RATE_WRITE_PER_MIN", "100000")
	os.Setenv("SOCIAL_READS_PER_MIN", "100000")
	os.Setenv("ALLOWED_HOSTS", "localhost")
	os.Setenv("FEATURE_SOCIAL_FEED", "on")
	os.Setenv("FEATURE_SOCIAL_REC", "on")
	os.Setenv("SOCIAL_IMPRESSIONS_PER_MIN", "100000")
	recPoolTTL = 0 // every ranking reads the pool anew
	dir, err := os.MkdirTemp("", "social-uploads-")
	if err != nil {
		panic(err)
	}
	os.Setenv("UPLOAD_DIR", dir)
	code := testdb.Main(m, "social")
	os.RemoveAll(dir)
	os.Exit(code)
}

func ctx() context.Context { return context.Background() }

// fixedVariants: UserVariant(1), (2), (3) and VariantOf("d:abc") under SOCIAL_REACTION_VARIANT=ab.
const fixedVariants = "voteslikesvotesvotes"

var seq atomic.Int64

// newUser is a student the university confirmed (trust level 1 from the start), so the older tests run with the
// ordinary limits; trust_test.go uses newFresh for an unconfirmed account.
func newUser(t *testing.T, role string) int64 {
	t.Helper()
	id := newFresh(t, role)
	exec(t, `update users set university_verified_at = now() where id = $1`, id)
	return id
}

// reporter is a student whose reports count toward the auto-hide (the shared rule: an account at least 7 days old).
func reporter(t *testing.T) int64 {
	t.Helper()
	id := newUser(t, "student")
	exec(t, `update users set created_at = now() - interval '8 days' where id = $1`, id)
	return id
}

func newFresh(t *testing.T, role string) int64 {
	t.Helper()
	testdb.Need(t)
	n := seq.Add(1)
	var id int64
	err := db.Tx(ctx(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx(), `insert into users (telegram_id, name, university, role, consent_at, is_adult)
			values ($1, $2, 'KATU', $3::user_role, now(), true) returning id`, 7700000+n, "Студент "+strconv.FormatInt(n, 10), role).Scan(&id)
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if err := db.Tx(ctx(), func(tx pgx.Tx) error { _, err := tx.Exec(ctx(), sql, args...); return err }); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func scalar[T any](t *testing.T, sql string, args ...any) T {
	t.Helper()
	var v T
	if err := db.Tx(ctx(), func(tx pgx.Tx) error { return tx.QueryRow(ctx(), sql, args...).Scan(&v) }); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return v
}

// reset empties the feed between tests that count rows.
func reset(t *testing.T) {
	t.Helper()
	testdb.Need(t)
	exec(t, `truncate social_posts, social_channels, social_topic_follows, feed_sources cascade`)
}

var mux = func() *http.ServeMux { m := http.NewServeMux(); Routes(m); return m }()

type resp struct{ *httptest.ResponseRecorder }

func (r resp) json(t *testing.T) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(r.Body.Bytes(), &m); err != nil {
		t.Fatalf("json: %v %s", err, r.Body)
	}
	return m
}

func request(t *testing.T, method, path string, uid int64, body any) *http.Request {
	t.Helper()
	var rd *bytes.Reader
	switch b := body.(type) {
	case nil:
		rd = bytes.NewReader(nil)
	case string:
		rd = bytes.NewReader([]byte(b))
	default:
		raw, _ := json.Marshal(b)
		rd = bytes.NewReader(raw)
	}
	r := httptest.NewRequest(method, path, rd)
	r.Header.Set("Origin", "http://localhost")
	if uid != 0 {
		tok, err := auth.Sign(auth.Claims{UserID: uid, Version: 1, Exp: time.Now().Add(time.Hour).Unix()})
		if err != nil {
			t.Fatal(err)
		}
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: tok})
	}
	return r
}

func do(t *testing.T, method, path string, uid int64, body any) resp {
	t.Helper()
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, request(t, method, path, uid, body))
	return resp{w}
}

func want(t *testing.T, r resp, code int) resp {
	t.Helper()
	if r.Code != code {
		t.Fatalf("status %d, want %d: %s", r.Code, code, r.Body)
	}
	return r
}

type M = map[string]any

// post creates a student post and returns its id.
func post(t *testing.T, uid int64, topic, body string) string {
	t.Helper()
	r := want(t, do(t, "POST", "/api/social/posts", uid, M{"topic": topic, "body": body}), 201)
	return r.json(t)["post"].(M)["id"].(string)
}

func ids(t *testing.T, r resp) []string {
	t.Helper()
	out := []string{}
	for _, p := range r.json(t)["posts"].([]any) {
		out = append(out, p.(M)["id"].(string))
	}
	return out
}

// ---------- switch and preview ----------

func TestFlagOffIs404(t *testing.T) {
	t.Setenv("FEATURE_SOCIAL_FEED", "false")
	uid := newUser(t, "admin")
	for _, c := range [][2]string{
		{"GET", "/api/social/topics"}, {"GET", "/api/social/feed"}, {"POST", "/api/social/posts"},
		{"GET", "/api/social/posts/00000000-0000-0000-0000-000000000000"}, {"POST", "/api/social/report"},
		{"POST", "/api/social/topics/grants/follow"}, {"GET", "/api/admin/social/queue"}, {"GET", "/api/admin/social/experiment"},
		{"POST", "/api/social/images"}, {"POST", "/api/admin/social/post/00000000-0000-0000-0000-000000000000/decision"},
	} {
		if r := do(t, c[0], c[1], uid, M{}); r.Code != 404 || !strings.Contains(r.Body.String(), "not_found") {
			t.Errorf("%s %s: %d %s", c[0], c[1], r.Code, r.Body)
		}
	}
}

func TestPreviewUsers(t *testing.T) {
	in, out := newUser(t, "student"), newUser(t, "student")
	t.Setenv("SOCIAL_FEED_PREVIEW_USERS", fmt.Sprintf(" %d , 999999999", in))
	want(t, do(t, "GET", "/api/social/topics", in, nil), 200)
	want(t, do(t, "GET", "/api/social/topics", out, nil), 404)
	want(t, do(t, "GET", "/api/social/feed", 0, nil), 404)
	want(t, do(t, "POST", "/api/social/posts", out, M{"topic": "general", "body": "Алдын ала қарауға кірмейтін жазба"}), 404)
	want(t, do(t, "POST", "/api/social/posts", in, M{"topic": "general", "body": "Алдын ала қараудағы жазба"}), 201)
}

func TestWritesNeedLogin(t *testing.T) {
	testdb.Need(t)
	want(t, do(t, "POST", "/api/social/posts", 0, M{"topic": "general", "body": "Кірмей жазылған жазба"}), 401)
	want(t, do(t, "POST", "/api/social/topics/grants/follow", 0, nil), 401)
	want(t, do(t, "GET", "/api/admin/social/queue", newUser(t, "student"), nil), 403)
	want(t, do(t, "GET", "/api/admin/social/experiment", newUser(t, "student"), nil), 403)
	r := request(t, "POST", "/api/social/posts", newUser(t, "student"), M{"topic": "general", "body": "Бөтен сайттан келген жазба"})
	r.Header.Set("Origin", "https://evil.example")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("hostile origin: %d", w.Code)
	}
}

// ---------- topics ----------

func TestTopicsAndFollow(t *testing.T) {
	reset(t)
	u := newUser(t, "student")
	post(t, u, "grants", "Грант туралы бірінші жазба")
	topics := want(t, do(t, "GET", "/api/social/topics", u, nil), 200).json(t)["topics"].([]any)
	if len(topics) != 10 || topics[0].(M)["slug"] != "grants" || topics[0].(M)["post_count"].(float64) != 1 || topics[0].(M)["followed"] != false {
		t.Fatalf("topics: %v", topics)
	}
	for _, k := range []string{"title_kk", "title_ru", "icon"} {
		if topics[0].(M)[k] == "" {
			t.Errorf("topic without %s", k)
		}
	}
	if r := want(t, do(t, "POST", "/api/social/topics/grants/follow", u, nil), 200); r.json(t)["followed"] != true {
		t.Fatal(r.Body)
	}
	want(t, do(t, "POST", "/api/social/topics/grants/follow", u, nil), 200) // twice is fine
	topics = do(t, "GET", "/api/social/topics", u, nil).json(t)["topics"].([]any)
	if topics[0].(M)["followed"] != true {
		t.Fatal("not followed")
	}
	if r := want(t, do(t, "DELETE", "/api/social/topics/grants/follow", u, nil), 200); r.json(t)["followed"] != false {
		t.Fatal(r.Body)
	}
	want(t, do(t, "POST", "/api/social/topics/nope/follow", u, nil), 404)
}

// ---------- feed ----------

func TestFeedSortingAndPagination(t *testing.T) {
	reset(t)
	t.Setenv("SOCIAL_POSTS_PER_DAY", "100")
	author, voter := newUser(t, "student"), newUser(t, "student")
	var all []string
	for i := 0; i < 7; i++ {
		topic := "general"
		if i%2 == 1 {
			topic = "qa"
		}
		id := post(t, author, topic, fmt.Sprintf("Лентаны тексеретін жазба нөмір %d", i))
		// spread over time: post i is i hours younger than post 0
		exec(t, `update social_posts set created_at = now() - make_interval(hours => $2) where id = $1::uuid`, id, 10-i)
		all = append(all, id)
	}

	// new: youngest first, three pages of 3 + 3 + 1, no repeats
	var got []string
	cursor := ""
	for page := 0; page < 5; page++ {
		r := want(t, do(t, "GET", "/api/social/feed?sort=new&limit=3&cursor="+cursor, 0, nil), 200)
		got = append(got, ids(t, r)...)
		next, _ := r.json(t)["next_cursor"].(string)
		if next == "" {
			break
		}
		cursor = next
	}
	if len(got) != 7 {
		t.Fatalf("new pages: %v", got)
	}
	for i, id := range got {
		if id != all[6-i] {
			t.Fatalf("new order at %d: %v vs %v", i, got, all)
		}
	}

	// topic filter
	if q := ids(t, do(t, "GET", "/api/social/feed?topic=qa&sort=new", 0, nil)); len(q) != 3 || q[0] != all[5] {
		t.Fatalf("topic qa: %v", q)
	}
	want(t, do(t, "GET", "/api/social/feed?topic=nope", 0, nil), 400)
	want(t, do(t, "GET", "/api/social/feed?sort=best", 0, nil), 400)
	want(t, do(t, "GET", "/api/social/feed?period=year", 0, nil), 400)
	want(t, do(t, "GET", "/api/social/feed?cursor=garbage", 0, nil), 400)
	want(t, do(t, "GET", "/api/social/feed?sort=top&cursor="+cursor, 0, nil), 400) // a cursor of another sort

	// following: nothing followed = the common feed; then only the followed topic
	if q := ids(t, do(t, "GET", "/api/social/feed?topic=following&sort=new", voter, nil)); len(q) != 7 {
		t.Fatalf("following fallback: %v", q)
	}
	want(t, do(t, "POST", "/api/social/topics/qa/follow", voter, nil), 200)
	if q := ids(t, do(t, "GET", "/api/social/feed?topic=following&sort=new", voter, nil)); len(q) != 3 {
		t.Fatalf("following: %v", q)
	}

	// top: the oldest post gets a vote and a like (score 2), the second a comment (score 2 * 1), the third a downvote
	want(t, do(t, "POST", "/api/social/posts/"+all[0]+"/vote", voter, M{"value": 1}), 200)
	want(t, do(t, "POST", "/api/social/posts/"+all[0]+"/like", voter, M{"liked": true}), 200)
	want(t, do(t, "POST", "/api/social/posts/"+all[0]+"/like", author, M{"liked": true}), 200)
	want(t, do(t, "POST", "/api/social/posts/"+all[1]+"/comments", voter, M{"body": "Пікір"}), 201)
	want(t, do(t, "POST", "/api/social/posts/"+all[2]+"/vote", voter, M{"value": -1}), 200)
	top := ids(t, do(t, "GET", "/api/social/feed?sort=top&limit=50", 0, nil))
	if top[0] != all[0] || top[1] != all[1] || top[6] != all[2] {
		t.Fatalf("top: %v (all %v)", top, all)
	}
	// top pages keep that order
	r := do(t, "GET", "/api/social/feed?sort=top&limit=2", 0, nil)
	paged := ids(t, r)
	for next, _ := r.json(t)["next_cursor"].(string); next != ""; next, _ = r.json(t)["next_cursor"].(string) {
		r = want(t, do(t, "GET", "/api/social/feed?sort=top&limit=2&cursor="+next, 0, nil), 200)
		paged = append(paged, ids(t, r)...)
	}
	if strings.Join(paged, ",") != strings.Join(top, ",") {
		t.Fatalf("top pages %v, one page %v", paged, top)
	}
	// period: only the two youngest posts are within a day once the others are moved back
	exec(t, `update social_posts set created_at = created_at - interval '3 days' where id <> all($1::uuid[])`, []string{all[5], all[6]})
	if q := ids(t, do(t, "GET", "/api/social/feed?sort=top&period=day", 0, nil)); len(q) != 2 {
		t.Fatalf("top of the day: %v", q)
	}
	if q := ids(t, do(t, "GET", "/api/social/feed?sort=top&period=week", 0, nil)); len(q) != 7 {
		t.Fatalf("top of the week: %v", q)
	}

	// hot: a fresh post without reactions beats a three-day-old post with a score of 3; pages do not repeat
	hot := ids(t, do(t, "GET", "/api/social/feed?sort=hot&limit=50", 0, nil))
	if hot[0] != all[6] || hot[1] != all[5] || hot[2] != all[0] {
		t.Fatalf("hot: %v (all %v)", hot, all)
	}
	r = do(t, "GET", "/api/social/feed?limit=3", 0, nil) // hot is the default sort
	paged = ids(t, r)
	for next, _ := r.json(t)["next_cursor"].(string); next != ""; next, _ = r.json(t)["next_cursor"].(string) {
		r = want(t, do(t, "GET", "/api/social/feed?limit=3&cursor="+next, 0, nil), 200)
		paged = append(paged, ids(t, r)...)
	}
	if strings.Join(paged, ",") != strings.Join(hot, ",") {
		t.Fatalf("hot pages %v, one page %v", paged, hot)
	}
}

func TestHotDeadlineBoost(t *testing.T) {
	reset(t)
	exec(t, `insert into social_channels (key, handle, name) values ('tg:boost', 'boost', 'Boost')`)
	exec(t, `insert into social_posts (kind, channel_id, topic_id, body, deadline, source_key, created_at)
		select 'channel', c.id, t.id, v.body, v.deadline, v.body, now() - interval '5 hours'
		from social_channels c, social_topics t,
		     (values ('soon', current_date + 5), ('far', current_date + 60), ('past', current_date - 2), ('none', null::date)) v(body, deadline)
		where c.key = 'tg:boost' and t.slug = 'grants'`)
	posts := want(t, do(t, "GET", "/api/social/feed", 0, nil), 200).json(t)["posts"].([]any)
	first := posts[0].(M)
	if len(posts) != 4 || first["body"] != "soon" || first["kind"] != "channel" {
		t.Fatalf("boost: %v", posts)
	}
	a := first["author"].(M)
	if a["type"] != "channel" || a["name"] != "Boost" || a["handle"] != "boost" || a["verified"] != true {
		t.Fatalf("channel author: %v", a)
	}
	if first["deadline"] == nil {
		t.Fatalf("deadline: %v", first["deadline"])
	}
}

// ---------- posts ----------

func TestPostShapeValidationAndDelete(t *testing.T) {
	reset(t)
	t.Setenv("SOCIAL_POSTS_PER_DAY", "100")
	u, other, admin := newUser(t, "student"), newUser(t, "student"), newUser(t, "admin")
	r := want(t, do(t, "POST", "/api/social/posts", u, M{"topic": "lifehacks", "title": " Асхана ", "body": "Түскі асты 12:00-ге дейін алған арзан.\r\n\r\n\r\n\r\nТексерілген.", "link_url": "https://www.example.org/menu?x=1"}), 201)
	p := r.json(t)["post"].(M)
	if p["kind"] != "student" || p["status"] != "published" || p["title"] != "Асхана" || p["body"] != "Түскі асты 12:00-ге дейін алған арзан.\n\nТексерілген." {
		t.Fatalf("post: %v", p)
	}
	if a := p["author"].(M); a["type"] != "user" || a["handle"] != nil || a["avatar_url"] != nil || !strings.HasPrefix(a["name"].(string), "Студент") {
		t.Fatalf("author: %v", a)
	}
	if l := p["link"].(M); l["url"] != "https://www.example.org/menu?x=1" || l["domain"] != "example.org" || l["title"] != "example.org" {
		t.Fatalf("link: %v", l)
	}
	if tp := p["topic"].(M); tp["slug"] != "lifehacks" || tp["title_kk"] == "" || tp["title_ru"] == "" {
		t.Fatalf("topic: %v", tp)
	}
	if my := p["my"].(M); my["is_author"] != true || my["vote"].(float64) != 0 || my["liked"] != false || my["saved"] != false {
		t.Fatalf("my: %v", my)
	}
	if len(p["images"].([]any)) != 0 || p["source_url"] != nil || p["deadline"] != nil {
		t.Fatalf("empty fields: %v", p)
	}
	if _, err := time.Parse(time.RFC3339, p["created_at"].(string)); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(r.Body.String(), "user_id") || strings.Contains(r.Body.String(), "telegram") {
		t.Fatalf("account data in the answer: %s", r.Body)
	}
	id := p["id"].(string)
	got := want(t, do(t, "GET", "/api/social/posts/"+id, other, nil), 200).json(t)
	if got["post"].(M)["my"].(M)["is_author"] != false || (got["reaction_variant"] != "votes" && got["reaction_variant"] != "likes") {
		t.Fatalf("get: %v", got)
	}

	for name, body := range map[string]M{
		"short body":   {"topic": "general", "body": "қысқа"},
		"long body":    {"topic": "general", "body": strings.Repeat("ә", 4001)},
		"long title":   {"topic": "general", "body": "Жеткілікті ұзын мәтін", "title": strings.Repeat("т", 201)},
		"bad topic":    {"topic": "nope", "body": "Жеткілікті ұзын мәтін"},
		"bad link":     {"topic": "general", "body": "Жеткілікті ұзын мәтін", "link_url": "javascript:alert(1)"},
		"five images":  {"topic": "general", "body": "Жеткілікті ұзын мәтін", "image_ids": []string{"a", "b", "c", "d", "e"}},
		"alien image":  {"topic": "general", "body": "Жеткілікті ұзын мәтін", "image_ids": []string{"00000000-0000-0000-0000-000000000000"}},
		"not an image": {"topic": "general", "body": "Жеткілікті ұзын мәтін", "image_ids": []string{"x"}},
	} {
		if r := do(t, "POST", "/api/social/posts", u, body); r.Code != 400 {
			t.Errorf("%s: %d %s", name, r.Code, r.Body)
		}
	}
	want(t, do(t, "POST", "/api/social/posts", u, `{"topic":`), 400)
	want(t, do(t, "GET", "/api/social/posts/not-a-uuid", u, nil), 404)
	want(t, do(t, "GET", "/api/social/posts/00000000-0000-0000-0000-000000000000", u, nil), 404)

	// no consent, no writing
	exec(t, `update users set consent_at = null where id = $1`, other)
	want(t, do(t, "POST", "/api/social/posts", other, M{"topic": "general", "body": "Келісімсіз жазылған жазба"}), 403)
	exec(t, `update users set consent_at = now() where id = $1`, other)

	// delete: a stranger may not, the author deletes the row, a moderator marks it removed
	want(t, do(t, "DELETE", "/api/social/posts/"+id, other, nil), 403)
	want(t, do(t, "DELETE", "/api/social/posts/"+id, u, nil), 204)
	want(t, do(t, "GET", "/api/social/posts/"+id, u, nil), 404)
	if n := scalar[int](t, `select count(*) from social_posts where id = $1::uuid`, id); n != 0 {
		t.Fatal("the author's post was not deleted")
	}
	id2 := post(t, u, "general", "Модератор алып тастайтын жазба")
	want(t, do(t, "DELETE", "/api/social/posts/"+id2, admin, nil), 204)
	// the author still opens it (the receipt links here): removed, with the reason and the appeal; others do not
	if p := want(t, do(t, "GET", "/api/social/posts/"+id2, u, nil), 200).json(t)["post"].(M); p["status"] != "removed" || p["moderation"].(M)["can_appeal"] != true {
		t.Fatalf("author's view of a removal: %v", p)
	}
	want(t, do(t, "GET", "/api/social/posts/"+id2, other, nil), 404)
	want(t, do(t, "GET", "/api/social/posts/"+id2, admin, nil), 200)
	if s := scalar[string](t, `select status from social_posts where id = $1::uuid`, id2); s != "removed" {
		t.Fatalf("status %s", s)
	}
	if len(ids(t, do(t, "GET", "/api/social/feed?sort=new", u, nil))) != 0 {
		t.Fatal("a removed post is in the feed")
	}
}

func TestAbusivePostIsPending(t *testing.T) {
	reset(t)
	u, other, admin := newUser(t, "student"), newUser(t, "student"), newUser(t, "admin")
	for _, body := range []string{"Мынау деканат нағыз пиздец болды ғой", "this teacher is a fucking idiot honestly", "Барлығы х у й ғой бұл жерде, достар"} {
		if !Flagged(body) {
			t.Errorf("not flagged: %s", body)
		}
	}
	for _, body := range []string{"Есік алдында кездесейік, сабақ 9-да", "Хлебозавод жанындағы жатақхана арзан", "IELTS 7.0 алу үшін не оқу керек?"} {
		if Flagged(body) {
			t.Errorf("flagged: %s", body)
		}
	}
	r := want(t, do(t, "POST", "/api/social/posts", u, M{"topic": "general", "body": "Мынау деканат нағыз пиздец болды ғой"}), 201)
	p := r.json(t)["post"].(M)
	id := p["id"].(string)
	if p["status"] != "pending" {
		t.Fatalf("status: %v", p["status"])
	}
	// the author sees it (marked pending), nobody else does
	if q := ids(t, do(t, "GET", "/api/social/feed?sort=new", u, nil)); len(q) != 1 {
		t.Fatalf("author feed: %v", q)
	}
	if q := ids(t, do(t, "GET", "/api/social/feed?sort=new", other, nil)); len(q) != 0 {
		t.Fatalf("other feed: %v", q)
	}
	if q := ids(t, do(t, "GET", "/api/social/feed?sort=new", 0, nil)); len(q) != 0 {
		t.Fatalf("visitor feed: %v", q)
	}
	want(t, do(t, "GET", "/api/social/posts/"+id, u, nil), 200)
	want(t, do(t, "GET", "/api/social/posts/"+id, other, nil), 404)
	want(t, do(t, "POST", "/api/social/posts/"+id+"/vote", other, M{"value": 1}), 404)
	want(t, do(t, "POST", "/api/social/posts/"+id+"/comments", other, M{"body": "Пікір"}), 404)

	items := want(t, do(t, "GET", "/api/admin/social/queue", admin, nil), 200).json(t)["items"].([]any)
	if len(items) != 1 || items[0].(M)["id"] != id || items[0].(M)["target"] != "post" || items[0].(M)["hold_reason"] != "filter" {
		t.Fatalf("queue: %v", items)
	}
	if r := want(t, do(t, "POST", "/api/admin/social/post/"+id+"/decision", admin, M{"action": "publish"}), 200); r.json(t)["status"] != "published" {
		t.Fatal(r.Body)
	}
	want(t, do(t, "GET", "/api/social/posts/"+id, other, nil), 200)
	if n := scalar[int](t, `select count(*) from audit_log where action = 'social_decision' and actor_id = $1`, admin); n != 1 {
		t.Fatalf("audit rows: %d", n)
	}
}

// ---------- reactions ----------

func TestVoteLikeSaveToggleAndCounts(t *testing.T) {
	reset(t)
	a, b, c := newUser(t, "student"), newUser(t, "student"), newUser(t, "student")
	id := post(t, a, "general", "Дауыс беруді тексеретін жазба")
	react := func(uid int64, what string, body M) (M, M) {
		t.Helper()
		m := want(t, do(t, "POST", "/api/social/posts/"+id+"/"+what, uid, body), 200).json(t)
		return m["counts"].(M), m["my"].(M)
	}
	counts, my := react(b, "vote", M{"value": 1})
	if counts["up"].(float64) != 1 || counts["down"].(float64) != 0 || my["vote"].(float64) != 1 {
		t.Fatalf("up: %v %v", counts, my)
	}
	react(b, "vote", M{"value": 1}) // the same vote again changes nothing
	counts, my = react(b, "vote", M{"value": -1})
	if counts["up"].(float64) != 0 || counts["down"].(float64) != 1 || my["vote"].(float64) != -1 {
		t.Fatalf("flip: %v %v", counts, my)
	}
	counts, _ = react(c, "vote", M{"value": 1})
	if counts["up"].(float64) != 1 || counts["down"].(float64) != 1 {
		t.Fatalf("two voters: %v", counts)
	}
	counts, my = react(b, "vote", M{"value": 0})
	if counts["up"].(float64) != 1 || counts["down"].(float64) != 0 || my["vote"].(float64) != 0 {
		t.Fatalf("cleared: %v %v", counts, my)
	}
	// like is independent of the vote, and idempotent both ways
	counts, my = react(b, "like", M{"liked": true})
	react(b, "like", M{"liked": true})
	if counts["likes"].(float64) != 1 || my["liked"] != true || my["vote"].(float64) != 0 {
		t.Fatalf("like: %v %v", counts, my)
	}
	counts, my = react(b, "like", M{"liked": false})
	react(b, "like", M{"liked": false})
	if counts["likes"].(float64) != 0 || my["liked"] != false {
		t.Fatalf("unlike: %v %v", counts, my)
	}
	// save is private: no counter
	_, my = react(b, "save", M{"saved": true})
	if my["saved"] != true {
		t.Fatalf("save: %v", my)
	}
	p := want(t, do(t, "GET", "/api/social/posts/"+id, b, nil), 200).json(t)["post"].(M)
	if p["my"].(M)["saved"] != true || p["counts"].(M)["up"].(float64) != 1 || p["my"].(M)["is_author"] != false {
		t.Fatalf("post after reactions: %v", p)
	}
	if p := do(t, "GET", "/api/social/posts/"+id, c, nil).json(t)["post"].(M); p["my"].(M)["saved"] != false || p["my"].(M)["vote"].(float64) != 1 {
		t.Fatalf("another student's view: %v", p["my"])
	}
	_, my = react(b, "save", M{"saved": false})
	if my["saved"] != false {
		t.Fatalf("unsave: %v", my)
	}
	if n := scalar[int](t, `select count(*) from social_reactions where post_id = $1::uuid`, id); n != 1 {
		t.Fatalf("%d reaction rows, want c's vote only", n)
	}
	for _, body := range []any{M{"value": 2}, M{"value": "1"}, M{}, M{"liked": true}} {
		if r := do(t, "POST", "/api/social/posts/"+id+"/vote", b, body); r.Code != 400 {
			t.Errorf("vote %v: %d", body, r.Code)
		}
	}
	want(t, do(t, "POST", "/api/social/posts/"+id+"/like", b, M{"value": 1}), 400)
	want(t, do(t, "POST", "/api/social/posts/00000000-0000-0000-0000-000000000000/vote", b, M{"value": 1}), 404)
	want(t, do(t, "POST", "/api/social/posts/"+id+"/vote", 0, M{"value": 1}), 401)

	// comments: the same two reactions
	cid := want(t, do(t, "POST", "/api/social/posts/"+id+"/comments", a, M{"body": "Пікір"}), 201).json(t)["comment"].(M)["id"].(string)
	m := want(t, do(t, "POST", "/api/social/comments/"+cid+"/vote", b, M{"value": -1}), 200).json(t)
	if m["counts"].(M)["down"].(float64) != 1 || m["my"].(M)["vote"].(float64) != -1 {
		t.Fatalf("comment vote: %v", m)
	}
	m = want(t, do(t, "POST", "/api/social/comments/"+cid+"/like", b, M{"liked": true}), 200).json(t)
	if m["counts"].(M)["likes"].(float64) != 1 || m["my"].(M)["liked"] != true || m["counts"].(M)["down"].(float64) != 1 {
		t.Fatalf("comment like: %v", m)
	}
	m = want(t, do(t, "POST", "/api/social/comments/"+cid+"/vote", b, M{"value": 0}), 200).json(t)
	if m["counts"].(M)["down"].(float64) != 0 {
		t.Fatalf("comment vote cleared: %v", m)
	}
}

// ---------- comments ----------

func TestCommentThreadsAndDepthClamp(t *testing.T) {
	reset(t)
	a, b, admin := newUser(t, "student"), newUser(t, "student"), newUser(t, "admin")
	id := post(t, a, "qa", "Пікірлер тармағын тексеретін жазба")
	other := post(t, a, "qa", "Басқа жазба, бөтен пікірге жауап жоқ")
	reply := func(uid int64, parent, body string) M {
		t.Helper()
		in := M{"body": body}
		if parent != "" {
			in["parent_id"] = parent
		}
		return want(t, do(t, "POST", "/api/social/posts/"+id+"/comments", uid, in), 201).json(t)["comment"].(M)
	}
	c0 := reply(a, "", "нөлінші деңгей")
	if c0["depth"].(float64) != 0 || c0["parent_id"] != nil || c0["post_id"] != id || c0["status"] != "published" || c0["my"].(M)["is_author"] != true {
		t.Fatalf("root: %v", c0)
	}
	c1 := reply(b, c0["id"].(string), "бірінші")
	c2 := reply(a, c1["id"].(string), "екінші")
	c3 := reply(b, c2["id"].(string), "үшінші")
	if c1["depth"].(float64) != 1 || c2["depth"].(float64) != 2 || c3["depth"].(float64) != 3 || c3["parent_id"] != c2["id"] {
		t.Fatalf("depths: %v %v %v", c1["depth"], c2["depth"], c3["depth"])
	}
	// a reply to the deepest level stays at depth 3, attached to the same parent as the comment it answers
	c4 := reply(a, c3["id"].(string), "төртінші")
	c5 := reply(b, c4["id"].(string), "бесінші")
	for _, c := range []M{c4, c5} {
		if c["depth"].(float64) != 3 || c["parent_id"] != c2["id"] {
			t.Fatalf("clamp: %v", c)
		}
	}
	if n := scalar[int](t, `select max(depth) from social_comments where post_id = $1::uuid`, id); n != MaxDepth {
		t.Fatalf("max depth %d", n)
	}
	if n := scalar[int](t, `select comments from social_posts where id = $1::uuid`, id); n != 6 {
		t.Fatalf("comment counter %d", n)
	}

	for name, in := range map[string]M{"empty": {"body": "  "}, "long": {"body": strings.Repeat("ә", 2001)}, "bad parent": {"body": "x", "parent_id": "nope"}} {
		if r := do(t, "POST", "/api/social/posts/"+id+"/comments", a, in); r.Code != 400 {
			t.Errorf("%s: %d", name, r.Code)
		}
	}
	// a parent of another post, an unknown parent, an unknown post
	want(t, do(t, "POST", "/api/social/posts/"+other+"/comments", a, M{"body": "x", "parent_id": c0["id"]}), 404)
	want(t, do(t, "POST", "/api/social/posts/"+id+"/comments", a, M{"body": "x", "parent_id": "00000000-0000-0000-0000-000000000000"}), 404)
	want(t, do(t, "POST", "/api/social/posts/00000000-0000-0000-0000-000000000000/comments", a, M{"body": "x"}), 404)
	want(t, do(t, "POST", "/api/social/posts/"+id+"/comments", 0, M{"body": "x"}), 401)

	// lists: new = youngest first; top = by score
	want(t, do(t, "POST", "/api/social/comments/"+c1["id"].(string)+"/like", a, M{"liked": true}), 200)
	list := want(t, do(t, "GET", "/api/social/posts/"+id+"/comments?sort=top", 0, nil), 200).json(t)["comments"].([]any)
	if len(list) != 6 || list[0].(M)["id"] != c1["id"] || list[0].(M)["counts"].(M)["likes"].(float64) != 1 {
		t.Fatalf("top comments: %v", list)
	}
	list = want(t, do(t, "GET", "/api/social/posts/"+id+"/comments?sort=new", b, nil), 200).json(t)["comments"].([]any)
	if list[0].(M)["id"] != c5["id"] || list[0].(M)["my"].(M)["is_author"] != true {
		t.Fatalf("new comments: %v", list[0])
	}
	want(t, do(t, "GET", "/api/social/posts/"+id+"/comments?sort=old", 0, nil), 400)

	// delete: a stranger may not; a comment with replies becomes «[deleted]», one without is gone
	want(t, do(t, "DELETE", "/api/social/comments/"+c0["id"].(string), b, nil), 403)
	want(t, do(t, "DELETE", "/api/social/comments/"+c0["id"].(string), a, nil), 204)
	want(t, do(t, "DELETE", "/api/social/comments/"+c5["id"].(string), b, nil), 204)
	want(t, do(t, "DELETE", "/api/social/comments/"+c4["id"].(string), admin, nil), 204) // a moderator
	list = do(t, "GET", "/api/social/posts/"+id+"/comments?sort=new", 0, nil).json(t)["comments"].([]any)
	if len(list) != 4 {
		t.Fatalf("after deletes: %d comments", len(list))
	}
	for _, c := range list {
		c := c.(M)
		if c["id"] == c0["id"] && (c["body"] != Deleted || c["status"] != "removed" || c["author"].(M)["name"] != Deleted) {
			t.Fatalf("placeholder: %v", c)
		}
	}
	if n := scalar[int](t, `select comments from social_posts where id = $1::uuid`, id); n != 3 {
		t.Fatalf("comment counter after deletes %d", n)
	}
	if body := scalar[string](t, `select body from social_comments where id = $1::uuid`, c0["id"]); body != Deleted {
		t.Fatalf("stored body %q", body)
	}
}

// ---------- reports ----------

func TestReportsAutoHideAndDecision(t *testing.T) {
	reset(t)
	author, admin := newUser(t, "student"), newUser(t, "admin")
	r1, r2, r3 := reporter(t), reporter(t), reporter(t)
	id := post(t, author, "general", "Шағым түсетін кәдімгі жазба")
	rep := func(uid int64, target, tid, reason string) int {
		t.Helper()
		return do(t, "POST", "/api/social/report", uid, M{"target": target, "id": tid, "reason": reason, "note": "ескерту"}).Code
	}
	if c := rep(author, "post", id, "spam"); c != 400 {
		t.Fatalf("own post: %d", c)
	}
	if c := rep(r1, "post", id, "spam"); c != 204 {
		t.Fatalf("report: %d", c)
	}
	rep(r1, "post", id, "abuse") // the same student again does not count twice
	rep(r1, "post", id, "other")
	if c := rep(r2, "post", id, "abuse"); c != 204 {
		t.Fatalf("report 2: %d", c)
	}
	if s := scalar[string](t, `select status from social_posts where id = $1::uuid`, id); s != "published" {
		t.Fatalf("hidden after two reporters: %s", s)
	}
	rep(r3, "post", id, "spam")
	if s := scalar[string](t, `select status || ':' || hold_reason from social_posts where id = $1::uuid`, id); s != "pending:reports" {
		t.Fatalf("after three reporters: %s", s)
	}
	want(t, do(t, "GET", "/api/social/posts/"+id, r1, nil), 404)
	if p := want(t, do(t, "GET", "/api/social/posts/"+id, author, nil), 200).json(t)["post"].(M); p["status"] != "pending" {
		t.Fatalf("author's view: %v", p["status"])
	}
	for name, in := range map[string]M{
		"bad target": {"target": "user", "id": id, "reason": "spam"},
		"bad reason": {"target": "post", "id": id, "reason": "boring"},
		"long note":  {"target": "post", "id": id, "reason": "spam", "note": strings.Repeat("x", 501)},
	} {
		if r := do(t, "POST", "/api/social/report", r1, in); r.Code != 400 {
			t.Errorf("%s: %d", name, r.Code)
		}
	}
	want(t, do(t, "POST", "/api/social/report", r1, M{"target": "post", "id": "00000000-0000-0000-0000-000000000000", "reason": "spam"}), 404)
	want(t, do(t, "POST", "/api/social/report", 0, M{"target": "post", "id": id, "reason": "spam"}), 401)

	items := want(t, do(t, "GET", "/api/admin/social/queue", admin, nil), 200).json(t)["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("queue: %v", items)
	}
	it := items[0].(M)
	if it["id"] != id || it["hold_reason"] != "reports" || it["reports"].(float64) != 3 || it["reasons"].(M)["spam"].(float64) != 2 || len(it["notes"].([]any)) != 3 {
		t.Fatalf("queue item: %v", it)
	}
	want(t, do(t, "POST", "/api/admin/social/post/"+id+"/decision", r1, M{"action": "publish"}), 403)
	want(t, do(t, "POST", "/api/admin/social/post/"+id+"/decision", admin, M{"action": "approve"}), 400)
	want(t, do(t, "POST", "/api/admin/social/user/"+id+"/decision", admin, M{"action": "publish"}), 400)
	want(t, do(t, "POST", "/api/admin/social/post/00000000-0000-0000-0000-000000000000/decision", admin, M{"action": "publish"}), 404)
	want(t, do(t, "POST", "/api/admin/social/post/"+id+"/decision", admin, M{"action": "publish"}), 200)
	want(t, do(t, "GET", "/api/social/posts/"+id, r1, nil), 200)
	// the decided reports no longer count: one more of the old reporters does not hide it again
	rep(r1, "post", id, "spam")
	if s := scalar[string](t, `select status from social_posts where id = $1::uuid`, id); s != "published" {
		t.Fatalf("re-hidden by a resolved report: %s", s)
	}

	// a comment: three reporters hide it, the moderator removes it
	cid := want(t, do(t, "POST", "/api/social/posts/"+id+"/comments", author, M{"body": "Шағым түсетін пікір"}), 201).json(t)["comment"].(M)["id"].(string)
	for _, u := range []int64{r1, r2, r3} {
		if c := rep(u, "comment", cid, "abuse"); c != 204 {
			t.Fatalf("comment report: %d", c)
		}
	}
	if s := scalar[string](t, `select status from social_comments where id = $1::uuid`, cid); s != "pending" {
		t.Fatalf("comment after three reporters: %s", s)
	}
	if n := scalar[int](t, `select comments from social_posts where id = $1::uuid`, id); n != 0 {
		t.Fatalf("a hidden comment is counted: %d", n)
	}
	if list := do(t, "GET", "/api/social/posts/"+id+"/comments", r1, nil).json(t)["comments"].([]any); len(list) != 0 {
		t.Fatalf("hidden comment listed: %v", list)
	}
	if list := do(t, "GET", "/api/social/posts/"+id+"/comments", author, nil).json(t)["comments"].([]any); len(list) != 1 || list[0].(M)["status"] != "pending" || list[0].(M)["body"] != "Шағым түсетін пікір" {
		t.Fatalf("author's hidden comment: %v", list)
	}
	if r := want(t, do(t, "POST", "/api/admin/social/comment/"+cid+"/decision", admin, M{"action": "remove"}), 200); r.json(t)["status"] != "removed" {
		t.Fatal(r.Body)
	}
	if items := do(t, "GET", "/api/admin/social/queue", admin, nil).json(t)["items"].([]any); len(items) != 0 {
		t.Fatalf("queue after decisions: %v", items)
	}
}

// ---------- limits ----------

func TestDailyLimits(t *testing.T) {
	reset(t)
	u, other := newUser(t, "student"), newUser(t, "student")
	var id string
	for i := 0; i < 5; i++ {
		id = post(t, u, "general", fmt.Sprintf("Күндік шекті тексеретін жазба %d", i))
	}
	r := want(t, do(t, "POST", "/api/social/posts", u, M{"topic": "general", "body": "Алтыншы жазба шектен асады"}), 429)
	if !strings.Contains(r.Body.String(), "daily_limit") {
		t.Fatal(r.Body)
	}
	// an invalid post does not spend the budget, and the limit is per student
	post(t, other, "general", "Басқа студенттің жазбасы өтеді")
	if n := scalar[int](t, `select count(*) from social_posts where user_id = $1`, u); n != 5 {
		t.Fatalf("%d posts", n)
	}

	t.Setenv("SOCIAL_COMMENTS_PER_DAY", "3")
	for i := 0; i < 3; i++ {
		want(t, do(t, "POST", "/api/social/posts/"+id+"/comments", other, M{"body": "пікір"}), 201)
	}
	want(t, do(t, "POST", "/api/social/posts/"+id+"/comments", other, M{"body": "пікір"}), 429)
	want(t, do(t, "POST", "/api/social/posts/"+id+"/comments", u, M{"body": "пікір"}), 201)

	// reads: the per-IP budget
	t.Setenv("SOCIAL_READS_PER_MIN", "2")
	get := func() int {
		r := request(t, "GET", "/api/social/topics", 0, nil)
		r.Header.Set("X-Real-Ip", "203.0.113.77")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Code
	}
	if a, b, c := get(), get(), get(); a != 200 || b != 200 || c != 429 {
		t.Fatalf("read limit: %d %d %d", a, b, c)
	}
}

// ---------- images ----------

func jpegBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 120, 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func upload(t *testing.T, uid int64, field string, data []byte) resp {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile(field, "photo.jpg")
	fw.Write(data)
	mw.Close()
	r := request(t, "POST", "/api/social/images", uid, body.String())
	r.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return resp{w}
}

func TestImages(t *testing.T) {
	reset(t)
	u, other := newUser(t, "student"), newUser(t, "student")
	want(t, upload(t, 0, "file", jpegBytes(t, 40, 30)), 401)
	want(t, upload(t, u, "file", []byte("<svg onload=alert(1)>")), 400)
	want(t, upload(t, u, "file", bytes.Repeat([]byte{0xFF}, imageMaxBytes+10)), 413)
	img := want(t, upload(t, u, "file", jpegBytes(t, 40, 30)), 201).json(t)
	if img["w"].(float64) != 40 || img["h"].(float64) != 30 || !strings.HasPrefix(img["url"].(string), "/api/social/images/") {
		t.Fatalf("image: %v", img)
	}
	url := img["url"].(string)
	// not part of a post yet: the uploader only
	want(t, do(t, "GET", url, u, nil), 200)
	want(t, do(t, "GET", url, other, nil), 404)
	want(t, do(t, "GET", url, 0, nil), 404)
	// another student cannot attach it
	want(t, do(t, "POST", "/api/social/posts", other, M{"topic": "general", "body": "Бөтен суретті тіркеу әрекеті", "image_ids": []any{img["id"]}}), 400)
	p := want(t, do(t, "POST", "/api/social/posts", u, M{"topic": "general", "body": "Суреті бар жазба осындай", "image_ids": []any{img["id"]}}), 201).json(t)["post"].(M)
	images := p["images"].([]any)
	if len(images) != 1 || images[0].(M)["url"] != url || images[0].(M)["w"].(float64) != 40 {
		t.Fatalf("post images: %v", images)
	}
	r := want(t, do(t, "GET", url, 0, nil), 200)
	if r.Header().Get("Content-Type") != "image/jpeg" || !strings.Contains(r.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("headers: %v", r.Header())
	}
	// an image is used once
	want(t, do(t, "POST", "/api/social/posts", u, M{"topic": "general", "body": "Сол суретті екінші рет тіркеу", "image_ids": []any{img["id"]}}), 400)
	if feedPosts := do(t, "GET", "/api/social/feed?sort=new", 0, nil).json(t)["posts"].([]any); len(feedPosts[0].(M)["images"].([]any)) != 1 {
		t.Fatalf("feed images: %v", feedPosts[0])
	}
	// deleting the post deletes the file
	file := filepath.Join(ImageDir(), filepath.Base(url))
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
	want(t, do(t, "DELETE", "/api/social/posts/"+p["id"].(string), u, nil), 204)
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("image file survived: %v", err)
	}
	want(t, do(t, "GET", "/api/social/images/..%2f..%2fetc", 0, nil), 404)

	// a loose upload older than a day is pruned by the daily job
	loose := want(t, upload(t, u, "file", jpegBytes(t, 20, 20)), 201).json(t)
	exec(t, `update social_images set created_at = now() - interval '2 days' where id = $1::uuid`, loose["id"])
	if err := db.Tx(ctx(), func(tx pgx.Tx) error { return daily(ctx(), tx) }); err != nil {
		t.Fatal(err)
	}
	if n := scalar[int](t, `select count(*) from social_images`); n != 0 {
		t.Fatalf("%d images left", n)
	}
}

// ---------- A/B ----------

func TestVariantIsDeterministic(t *testing.T) {
	counts := map[string]int{}
	for id := int64(1); id <= 2000; id++ {
		v := UserVariant(id)
		if v != UserVariant(id) || (v != VariantVotes && v != VariantLikes) {
			t.Fatalf("user %d: %s", id, v)
		}
		counts[v]++
	}
	if counts[VariantVotes] < 850 || counts[VariantLikes] < 850 {
		t.Fatalf("uneven split: %v", counts)
	}
	// fixed assignments: a change of the hash would move students between arms mid-experiment
	if got := UserVariant(1) + UserVariant(2) + UserVariant(3) + VariantOf("d:abc"); got != fixedVariants {
		t.Fatalf("assignments changed: %s", got)
	}
	for _, forced := range []string{VariantVotes, VariantLikes} {
		t.Setenv("SOCIAL_REACTION_VARIANT", forced)
		for id := int64(1); id <= 50; id++ {
			if UserVariant(id) != forced {
				t.Fatalf("override %s: user %d", forced, id)
			}
		}
	}
	t.Setenv("SOCIAL_REACTION_VARIANT", "nonsense") // anything else is the experiment
	if UserVariant(1)+UserVariant(2)+UserVariant(3) != fixedVariants[:len(fixedVariants)-len(VariantOf("d:abc"))] {
		t.Fatal("unknown mode is not ab")
	}
}

func TestVariantInFeedAndDeviceCookie(t *testing.T) {
	reset(t)
	u := newUser(t, "student")
	for i := 0; i < 2; i++ {
		if v := want(t, do(t, "GET", "/api/social/feed", u, nil), 200).json(t)["reaction_variant"]; v != UserVariant(u) {
			t.Fatalf("user variant %v, want %s", v, UserVariant(u))
		}
	}
	// a visitor gets a device cookie once and keeps the variant it maps to
	first := want(t, do(t, "GET", "/api/social/feed", 0, nil), 200)
	cookies := first.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != DeviceCookie || !reDevice.MatchString(cookies[0].Value) || !cookies[0].HttpOnly {
		t.Fatalf("device cookie: %v", cookies)
	}
	if v := first.json(t)["reaction_variant"]; v != VariantOf("d:"+cookies[0].Value) {
		t.Fatalf("visitor variant %v", v)
	}
	for i := 0; i < 3; i++ {
		r := request(t, "GET", "/api/social/feed", 0, nil)
		r.AddCookie(cookies[0])
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if len(w.Result().Cookies()) != 0 || (resp{w}).json(t)["reaction_variant"] != first.json(t)["reaction_variant"] {
			t.Fatalf("returning visitor: %v %s", w.Result().Cookies(), w.Body)
		}
	}
	t.Setenv("SOCIAL_REACTION_VARIANT", "likes")
	forced := want(t, do(t, "GET", "/api/social/feed", 0, nil), 200)
	if forced.json(t)["reaction_variant"] != "likes" || len(forced.Result().Cookies()) != 0 {
		t.Fatalf("forced: %s %v", forced.Body, forced.Result().Cookies())
	}
}

func TestAnalyticsEventsAndExperiment(t *testing.T) {
	testdb.Need(t)
	// the whitelist keeps the social events with their variant and drops free text
	for name, props := range map[string]M{
		"social_feed_view": {"variant": "votes", "topic": "grants", "sort": "hot"}, "social_post_open": {"variant": "likes", "id": "0b9d3c0e-8a52-4c6b-9c68-0d1a3a3b7f11"},
		"social_react": {"variant": "votes", "kind": "vote"}, "social_comment": {"variant": "likes"},
		"social_post_create": {"variant": "votes"}, "social_dwell": {"variant": "likes", "ms": float64(1500)},
	} {
		allowed, ok := analytics.Events[name]
		if !ok {
			t.Fatalf("%s is not an accepted event", name)
		}
		for k, v := range props {
			if check := allowed[k]; check == nil || !check(v) {
				t.Errorf("%s.%s = %v refused", name, k, v)
			}
		}
		if allowed["variant"]("both") || allowed["body"] != nil || allowed["text"] != nil {
			t.Errorf("%s accepts a wrong variant or free text", name)
		}
	}

	exec(t, `delete from analytics_events where name like 'social\_%'`)
	ev := func(anon int, name, variant string, daysAgo int, extra string) {
		t.Helper()
		exec(t, `insert into analytics_events (anon_id, name, props, day) values ($1::uuid, $2, ($3::jsonb || jsonb_build_object('variant', $4::text)),
			(now() at time zone 'Asia/Almaty')::date - $5::int)`, fmt.Sprintf("00000000-0000-0000-0000-%012d", anon), name, extra, variant, daysAgo)
	}
	// votes: device 1 came 8 days ago, back the next day and on day 7; device 2 came 3 days ago and never again
	ev(1, "social_feed_view", "votes", 8, `{}`)
	ev(1, "social_feed_view", "votes", 7, `{}`)
	ev(1, "social_react", "votes", 7, `{"kind":"vote"}`)
	ev(1, "social_react", "votes", 1, `{"kind":"vote"}`)
	ev(1, "social_comment", "votes", 1, `{}`)
	ev(1, "social_dwell", "votes", 1, `{"ms":4000}`)
	ev(2, "social_feed_view", "votes", 3, `{}`)
	ev(2, "social_react", "votes", 3, `{"kind":"vote"}`)
	ev(2, "social_dwell", "votes", 3, `{"ms":2000}`)
	// likes: device 3 came today
	ev(3, "social_feed_view", "likes", 0, `{}`)
	ev(3, "social_post_create", "likes", 0, `{}`)
	// outside the window
	ev(4, "social_feed_view", "likes", 200, `{}`)

	admin := newUser(t, "admin")
	m := want(t, do(t, "GET", "/api/admin/social/experiment?days=30", admin, nil), 200).json(t)
	if m["mode"] != "ab" || m["days"].(float64) != 30 {
		t.Fatalf("summary: %v", m)
	}
	votes, likes := m["variants"].(M)["votes"].(M), m["variants"].(M)["likes"].(M)
	for k, v := range map[string]float64{"users": 2, "reactions": 3, "comments": 1, "posts": 0, "reactions_per_user": 1.5, "comments_per_user": 0.5,
		"d1_eligible": 2, "d1_returned": 1, "d1_rate": 0.5, "d7_eligible": 1, "d7_returned": 1, "d7_rate": 1, "avg_dwell_ms": 3000} {
		if votes[k].(float64) != v {
			t.Errorf("votes.%s = %v, want %v", k, votes[k], v)
		}
	}
	for k, v := range map[string]float64{"users": 1, "posts": 1, "posts_per_user": 1, "d1_eligible": 0, "d1_rate": 0, "avg_dwell_ms": 0} {
		if likes[k].(float64) != v {
			t.Errorf("likes.%s = %v, want %v", k, likes[k], v)
		}
	}
	want(t, do(t, "GET", "/api/admin/social/experiment?days=0", admin, nil), 400)
	// an empty experiment still has both arms
	exec(t, `delete from analytics_events where name like 'social\_%'`)
	m = want(t, do(t, "GET", "/api/admin/social/experiment", admin, nil), 200).json(t)
	if m["variants"].(M)["votes"].(M)["users"].(float64) != 0 || m["variants"].(M)["likes"].(M)["users"].(float64) != 0 {
		t.Fatalf("empty summary: %v", m)
	}
}
