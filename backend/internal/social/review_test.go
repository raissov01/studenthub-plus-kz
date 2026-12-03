package social

import (
	"encoding/base64"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/feeds"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
)

// Two comments committing at the same moment must both be counted (the counter trigger locks the post row).
func TestConcurrentCommentsAreAllCounted(t *testing.T) {
	reset(t)
	author := newUser(t, "student")
	id := post(t, author, "qa", "Бір мезетте жазылған пікірлер саналатын жазба")
	const writers, rounds = 4, 5
	users := make([]int64, writers)
	for i := range users {
		users[i] = newUser(t, "student")
	}
	for round := 0; round < rounds; round++ {
		start := make(chan struct{})
		var wg sync.WaitGroup
		codes := make([]int, writers)
		for i, uid := range users {
			r := request(t, "POST", "/api/social/posts/"+id+"/comments", uid, M{"body": fmt.Sprintf("Қатар пікір %d-%d", round, i)})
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
			if c != 201 {
				t.Fatalf("round %d writer %d: status %d", round, i, c)
			}
		}
	}
	if n := scalar[int](t, `select comments from social_posts where id = $1::uuid`, id); n != writers*rounds {
		t.Fatalf("comment counter %d, want %d", n, writers*rounds)
	}
}

// The same for reactions on one post.
func TestConcurrentVotesAreAllCounted(t *testing.T) {
	reset(t)
	id := post(t, newUser(t, "student"), "qa", "Бір мезетте берілген дауыстар саналатын жазба")
	const voters = 8
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < voters; i++ {
		r := request(t, "POST", "/api/social/posts/"+id+"/vote", newUser(t, "student"), M{"value": 1})
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			mux.ServeHTTP(httptest.NewRecorder(), r)
		}()
	}
	close(start)
	wg.Wait()
	if n := scalar[int](t, `select up from social_posts where id = $1::uuid`, id); n != voters {
		t.Fatalf("up counter %d, want %d", n, voters)
	}
}

// Images have their own budget: a page of them does not spend the JSON reads, and a signed-in student is counted
// by the account, not by the (shared) address.
func TestImageReadsHaveTheirOwnBudget(t *testing.T) {
	reset(t)
	a, b := newUser(t, "student"), newUser(t, "student")
	t.Setenv("SOCIAL_READS_PER_MIN", "3")
	name := strings.Repeat("0", 32) + ".jpg"
	for i := 0; i < 10; i++ {
		want(t, do(t, "GET", "/api/social/images/"+name, a, nil), 404) // no such image, but never 429
	}
	for i := 0; i < 3; i++ {
		want(t, do(t, "GET", "/api/social/topics", a, nil), 200)
	}
	want(t, do(t, "GET", "/api/social/topics", a, nil), 429)
	want(t, do(t, "GET", "/api/social/topics", b, nil), 200) // same address, another account
	t.Setenv("SOCIAL_IMAGE_READS_PER_MIN", "2")
	want(t, do(t, "GET", "/api/social/images/"+name, b, nil), 404)
	want(t, do(t, "GET", "/api/social/images/"+name, b, nil), 404)
	want(t, do(t, "GET", "/api/social/images/"+name, b, nil), 429)
}

// Outside the preview list every route is a 404, whatever the session or the origin.
func TestPreviewHidesWritesAs404(t *testing.T) {
	in, out := newUser(t, "student"), newUser(t, "student")
	t.Setenv("SOCIAL_FEED_PREVIEW_USERS", fmt.Sprint(in))
	body := M{"topic": "general", "body": "Алдын ала қарау тізімінен тыс жазба"}
	want(t, do(t, "POST", "/api/social/posts", 0, body), 404) // signed out: not a 401
	want(t, do(t, "POST", "/api/social/posts", out, body), 404)
	want(t, do(t, "DELETE", "/api/social/topics/grants/follow", 0, nil), 404)
	r := request(t, "POST", "/api/social/posts", out, body)
	r.Header.Set("Origin", "https://evil.example") // not a 403 bad_origin
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 404 {
		t.Fatalf("hostile origin outside the preview: %d", w.Code)
	}
	r = request(t, "POST", "/api/social/posts", in, body)
	r.Header.Set("Origin", "https://evil.example") // inside the preview the origin guard still answers
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("hostile origin inside the preview: %d", w.Code)
	}
	want(t, do(t, "POST", "/api/social/posts", in, body), 201)
}

func TestTamperedCursorIs400(t *testing.T) {
	reset(t)
	post(t, newUser(t, "student"), "qa", "Курсорды тексеруге арналған жазба")
	id := "00000000-0000-0000-0000-000000000000"
	for _, raw := range []string{
		`{"s":"new","c":9223372036854775807,"id":"` + id + `"}`,
		`{"s":"new","c":-9223372036854775808,"id":"` + id + `"}`,
		`{"s":"top","v":1,"c":99999999999999999,"id":"` + id + `"}`,
		`{"s":"hot","t":9223372036854775807,"h":1,"id":"` + id + `"}`,
		`{"s":"hot","t":1,"h":1,"id":"` + id + `"}`,
	} {
		sort := strings.Split(raw, `"`)[3]
		c := base64.RawURLEncoding.EncodeToString([]byte(raw))
		want(t, do(t, "GET", "/api/social/feed?sort="+sort+"&cursor="+c, 0, nil), 400)
	}
}

func TestAuthorCannotEraseAModeratorRemoval(t *testing.T) {
	reset(t)
	a, admin := newUser(t, "student"), newUser(t, "admin")
	id := post(t, a, "qa", "Модератор алып тастайтын жазба")
	want(t, do(t, "DELETE", "/api/social/posts/"+id, admin, nil), 204)
	want(t, do(t, "DELETE", "/api/social/posts/"+id, a, nil), 204)
	if s := scalar[string](t, `select status from social_posts where id = $1::uuid`, id); s != StatusRemoved {
		t.Fatalf("status %q", s)
	}
}

func TestDeletedCommentCannotBePublished(t *testing.T) {
	reset(t)
	a, b, admin := newUser(t, "student"), newUser(t, "student"), newUser(t, "admin")
	id := post(t, a, "qa", "Өшірілген пікір қайта шықпайтын жазба")
	c := want(t, do(t, "POST", "/api/social/posts/"+id+"/comments", a, M{"body": "Жауабы бар пікір"}), 201).json(t)["comment"].(M)["id"].(string)
	want(t, do(t, "POST", "/api/social/posts/"+id+"/comments", b, M{"body": "Жауап", "parent_id": strings.ToUpper(c)}), 201)
	want(t, do(t, "DELETE", "/api/social/comments/"+c, a, nil), 204)
	want(t, do(t, "POST", "/api/admin/social/comment/"+c+"/decision", admin, M{"action": "publish"}), 409)
	if s := scalar[string](t, `select status from social_comments where id = $1::uuid`, c); s != StatusRemoved {
		t.Fatalf("status %q", s)
	}
	// an upper-case id in a report is the same item
	want(t, do(t, "POST", "/api/social/report", b, M{"target": "post", "id": strings.ToUpper(id), "reason": "spam"}), 204)
	if n := scalar[int](t, `select count(*) from social_reports where post_id = $1::uuid`, id); n != 1 {
		t.Fatalf("reports %d", n)
	}
}

// Account deletion: a comment with someone else's comment anywhere below it stays as a placeholder.
func TestAccountDeletionKeepsOtherPeoplesReplies(t *testing.T) {
	reset(t)
	gone, other := newUser(t, "student"), newUser(t, "student")
	id := post(t, other, "qa", "Аккаунт өшкенде бөтен жауаптар қалатын жазба")
	say := func(uid int64, parent, body string) string {
		t.Helper()
		in := M{"body": body}
		if parent != "" {
			in["parent_id"] = parent
		}
		return want(t, do(t, "POST", "/api/social/posts/"+id+"/comments", uid, in), 201).json(t)["comment"].(M)["id"].(string)
	}
	root := say(gone, "", "Өшетін адамның пікірі")
	own := say(gone, root, "Өз пікіріне өз жауабы")
	theirs := say(other, own, "Бөтен адамның жауабы")
	lonely := say(gone, "", "Жауапсыз пікір")
	ownOnly := say(gone, lonely, "Тек өз жауабы")
	if err := me.Delete(ctx(), gone); err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{root, own} {
		if n := scalar[int](t, `select count(*) from social_comments where id = $1::uuid and user_id is null and body = $2 and status = 'removed'`, c, Deleted); n != 1 {
			t.Fatalf("comment %s above another student's reply is not a placeholder", c)
		}
	}
	if n := scalar[int](t, `select count(*) from social_comments where id = $1::uuid and body = 'Бөтен адамның жауабы'`, theirs); n != 1 {
		t.Fatal("another student's reply was lost")
	}
	if n := scalar[int](t, `select count(*) from social_comments where id = any($1::uuid[])`, []string{lonely, ownOnly}); n != 0 {
		t.Fatalf("%d of the deleted student's own comments survived", n)
	}
	if n := scalar[int](t, `select comments from social_posts where id = $1::uuid`, id); n != 1 {
		t.Fatalf("comment counter %d", n)
	}
}

func TestBridgeRemembersSkippedItems(t *testing.T) {
	reset(t)
	exec(t, `insert into feed_sources (id, kind, handle, name) values ('tg-skip', 'tg_public', 'skipchan', 'Skip')`)
	url := "https://t.me/skipchan/42"
	raw := fmt.Sprintf(`{"channels":[{"handle":"skipchan","name":"Skip","avatar_url":"javascript:alert(1)"}],
		"posts":[{"channel":"skipchan","topic":"grants","title":"Seed","body":"Seed body","source_url":%q,"created_at":"2026-11-20"}]}`, url)
	if _, err := ImportSeed(ctx(), []byte(raw)); err != nil {
		t.Fatal(err)
	}
	if n := scalar[int](t, `select count(*) from social_channels where avatar_url is not null`); n != 0 {
		t.Fatal("a non-http avatar link was stored")
	}
	item := feedItem(t, "tg-skip", "published", feeds.Result{Category: "grant", TitleKK: "Грант", SummaryKK: "Сипаттама", SourceURL: url})
	if rep := mirror(t); rep.Added != 0 || rep.Skipped != 1 {
		t.Fatalf("first pass: %+v", rep)
	}
	if n := scalar[int](t, `select count(*) from social_bridge_skips where feed_item_id = $1`, item); n != 1 {
		t.Fatal("the skipped item is not remembered")
	}
	if rep := mirror(t); rep.Added != 0 || rep.Skipped != 0 {
		t.Fatalf("second pass read the item again: %+v", rep)
	}
}
