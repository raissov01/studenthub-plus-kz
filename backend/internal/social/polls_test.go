package social

import (
	"strings"
	"testing"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/analytics"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
)

// pollPost creates a student post with a poll and returns the post id and the option ids.
func pollPost(t *testing.T, uid int64, options []string, days int) (string, []float64) {
	t.Helper()
	in := M{"topic": "qa", "body": "Қай уақытта кітапханаға барасыздар?", "poll": M{"options": options, "days": days}}
	p := want(t, do(t, "POST", "/api/social/posts", uid, in), 201).json(t)["post"].(M)
	return p["id"].(string), optionIDs(t, p["poll"].(M))
}

func optionIDs(t *testing.T, poll M) []float64 {
	t.Helper()
	out := []float64{}
	for _, o := range poll["options"].([]any) {
		out = append(out, o.(M)["id"].(float64))
	}
	return out
}

func pollOf(t *testing.T, id string, uid int64) M {
	t.Helper()
	return want(t, do(t, "GET", "/api/social/posts/"+id, uid, nil), 200).json(t)["post"].(M)["poll"].(M)
}

// hidden: no votes and no total in the poll (the viewer did not vote, is not the author, and it is open).
func hidden(poll M) bool {
	if poll["total"] != nil {
		return false
	}
	for _, o := range poll["options"].([]any) {
		if o.(M)["votes"] != nil {
			return false
		}
	}
	return true
}

func votes(t *testing.T, poll M) []float64 {
	t.Helper()
	out := []float64{}
	for _, o := range poll["options"].([]any) {
		out = append(out, o.(M)["votes"].(float64))
	}
	return out
}

func TestPollCreateValidation(t *testing.T) {
	reset(t)
	u := newUser(t, "student")
	body := "Қай уақытта кітапханаға барасыздар?"
	for name, poll := range map[string]M{
		"one option":    {"options": []string{"Таңертең"}},
		"five options":  {"options": []string{"1", "2", "3", "4", "5"}},
		"empty option":  {"options": []string{"Таңертең", "   "}},
		"long option":   {"options": []string{"Таңертең", strings.Repeat("ә", 81)}},
		"duplicate":     {"options": []string{"Кешке", "кешке "}},
		"bad days":      {"options": []string{"Таңертең", "Кешке"}, "days": 2},
		"negative days": {"options": []string{"Таңертең", "Кешке"}, "days": -1},
		"no options":    {"days": 3},
	} {
		r := want(t, do(t, "POST", "/api/social/posts", u, M{"topic": "qa", "body": body, "poll": poll}), 400)
		if !strings.Contains(r.Body.String(), "bad_poll") {
			t.Fatalf("%s: %s", name, r.Body)
		}
	}
	if n := scalar[int](t, `select count(*) from social_posts where user_id = $1`, u); n != 0 {
		t.Fatalf("%d posts stored from invalid polls", n)
	}

	// days default to 3; an 80-character option and a multi-line one (folded to one line) are fine
	id, opts := pollPost(t, u, []string{strings.Repeat("ә", 80), "Түстен\nкейін"}, 0)
	if len(opts) != 2 {
		t.Fatalf("options: %v", opts)
	}
	poll := pollOf(t, id, u)
	closes, err := time.Parse(time.RFC3339, poll["closes_at"].(string))
	if err != nil || closes.Sub(time.Now()) < 71*time.Hour || closes.Sub(time.Now()) > 73*time.Hour {
		t.Fatalf("closes_at %v (%v)", poll["closes_at"], err)
	}
	if poll["options"].([]any)[1].(M)["text"] != "Түстен кейін" || poll["closed"] != false || poll["my_choice"] != nil {
		t.Fatalf("poll: %v", poll)
	}
	id7, _ := pollPost(t, newUser(t, "student"), []string{"Иә", "Жоқ", "Білмеймін"}, 7)
	if d := scalar[float64](t, `select extract(epoch from closes_at - created_at) / 86400 from social_polls where post_id = $1::uuid`, id7); d < 6.99 || d > 7.01 {
		t.Fatalf("7-day poll lasts %v days", d)
	}
	// a post without a poll answers poll: null
	plain := post(t, newUser(t, "student"), "qa", "Сауалнамасыз қарапайым жазба")
	if p := want(t, do(t, "GET", "/api/social/posts/"+plain, 0, nil), 200).json(t)["post"].(M); p["poll"] != nil {
		t.Fatalf("poll of a plain post: %v", p["poll"])
	}
}

func TestPollOptionsPassTheFilter(t *testing.T) {
	reset(t)
	u := newUser(t, "student")
	p := want(t, do(t, "POST", "/api/social/posts", u, M{"topic": "qa", "body": "Деканат туралы не ойлайсыздар?",
		"poll": M{"options": []string{"Жақсы", "нағыз пиздец"}}}), 201).json(t)["post"].(M)
	if p["status"] != "pending" {
		t.Fatalf("status: %v", p["status"])
	}
	items := want(t, do(t, "GET", "/api/admin/social/queue", newUser(t, "admin"), nil), 200).json(t)["items"].([]any)
	if len(items) != 1 || len(items[0].(M)["poll_options"].([]any)) != 2 {
		t.Fatalf("queue: %v", items)
	}
	// a pending post's poll takes no votes
	opt := optionIDs(t, p["poll"].(M))[0]
	want(t, do(t, "POST", "/api/social/posts/"+p["id"].(string)+"/poll", newUser(t, "student"), M{"option_id": opt}), 404)
}

func TestPollVoteOnceAndHiddenResults(t *testing.T) {
	reset(t)
	author, a, b := newUser(t, "student"), newUser(t, "student"), newUser(t, "student")
	id, opts := pollPost(t, author, []string{"Таңертең", "Кешке"}, 3)
	path := "/api/social/posts/" + id + "/poll"

	// before voting: a student and a visitor see the options only; the author sees the results
	if !hidden(pollOf(t, id, a)) || !hidden(pollOf(t, id, 0)) {
		t.Fatal("results shown before voting")
	}
	if p := pollOf(t, id, author); p["total"] != float64(0) || votes(t, p)[0] != 0 {
		t.Fatalf("author: %v", p)
	}

	want(t, do(t, "POST", path, 0, M{"option_id": opts[0]}), 401)
	want(t, do(t, "POST", path, a, M{}), 400)
	want(t, do(t, "POST", path, a, M{"option_id": "x"}), 400)
	// an option of another poll
	_, otherOpts := pollPost(t, newUser(t, "student"), []string{"Иә", "Жоқ"}, 1)
	if r := want(t, do(t, "POST", path, a, M{"option_id": otherOpts[0]}), 400); !strings.Contains(r.Body.String(), "bad_option") {
		t.Fatal(r.Body)
	}
	// a post without a poll
	plain := post(t, newUser(t, "student"), "qa", "Сауалнамасыз қарапайым жазба")
	want(t, do(t, "POST", "/api/social/posts/"+plain+"/poll", a, M{"option_id": opts[0]}), 404)

	p := want(t, do(t, "POST", path, a, M{"option_id": opts[1]}), 200).json(t)["poll"].(M)
	if p["my_choice"] != opts[1] || p["total"] != float64(1) || votes(t, p)[1] != 1 || votes(t, p)[0] != 0 {
		t.Fatalf("after vote: %v", p)
	}
	// final: the same or another option again is 409
	for _, o := range opts {
		if r := want(t, do(t, "POST", path, a, M{"option_id": o}), 409); !strings.Contains(r.Body.String(), "already_voted") {
			t.Fatal(r.Body)
		}
	}
	want(t, do(t, "POST", path, b, M{"option_id": opts[1]}), 200)
	want(t, do(t, "POST", path, author, M{"option_id": opts[0]}), 200)

	// the feed carries the poll too, as each viewer sees it
	feedPoll := func(uid int64) M {
		for _, x := range want(t, do(t, "GET", "/api/social/feed?sort=new", uid, nil), 200).json(t)["posts"].([]any) {
			if x.(M)["id"] == id {
				return x.(M)["poll"].(M)
			}
		}
		t.Fatal("post not in the feed")
		return nil
	}
	if p := feedPoll(b); p["my_choice"] != opts[1] || p["total"] != float64(3) {
		t.Fatalf("feed, voter: %v", p)
	}
	if !hidden(feedPoll(newUser(t, "student"))) || !hidden(feedPoll(0)) {
		t.Fatal("feed shows results to someone who did not vote")
	}
}

func TestPollCloseAndCounters(t *testing.T) {
	reset(t)
	author := newUser(t, "student")
	id, opts := pollPost(t, author, []string{"Бір", "Екі", "Үш"}, 1)
	path := "/api/social/posts/" + id + "/poll"
	voters := []int64{newUser(t, "student"), newUser(t, "student"), newUser(t, "student")}
	for i, uid := range voters {
		want(t, do(t, "POST", path, uid, M{"option_id": opts[i%2]}), 200)
	}
	if v := votes(t, pollOf(t, id, author)); v[0] != 2 || v[1] != 1 || v[2] != 0 {
		t.Fatalf("counters: %v", v)
	}
	// an account deletion takes its vote out of the counters
	if err := me.Delete(ctx(), voters[0]); err != nil {
		t.Fatal(err)
	}
	if p := pollOf(t, id, author); p["total"] != float64(2) || votes(t, p)[0] != 1 {
		t.Fatalf("after account deletion: %v", p)
	}

	exec(t, `update social_polls set closes_at = now() - interval '1 minute' where post_id = $1::uuid`, id)
	p := pollOf(t, id, 0)
	if p["closed"] != true || p["total"] != float64(2) || votes(t, p)[1] != 1 {
		t.Fatalf("closed, visitor: %v", p)
	}
	if r := want(t, do(t, "POST", path, newUser(t, "student"), M{"option_id": opts[2]}), 409); !strings.Contains(r.Body.String(), "poll_closed") {
		t.Fatal(r.Body)
	}
	// the author deleting the post takes the poll with it
	want(t, do(t, "DELETE", "/api/social/posts/"+id, author, nil), 204)
	if n := scalar[int](t, `select count(*) from social_poll_options where post_id = $1::uuid`, id); n != 0 {
		t.Fatalf("%d options left", n)
	}
}

func TestPollVotesLiftHotRankCapped(t *testing.T) {
	reset(t)
	quiet, _ := pollPost(t, newUser(t, "student"), []string{"Иә", "Жоқ"}, 3)
	busy, opts := pollPost(t, newUser(t, "student"), []string{"Иә", "Жоқ"}, 3)
	exec(t, `update social_posts set created_at = now() - interval '3 hours' where id = any($1::uuid[])`, []string{quiet, busy})
	for i := 0; i < 2; i++ {
		want(t, do(t, "POST", "/api/social/posts/"+busy+"/poll", newUser(t, "student"), M{"option_id": opts[0]}), 200)
	}
	// the common feed ranks by the scaled hot (Deviation 25): the poll bonus is inside it; a topic listing keeps the
	// plain hot rank, with the same bonus
	if got := ids(t, want(t, do(t, "GET", "/api/social/feed?sort=hot", 0, nil), 200)); len(got) != 2 || got[0] != busy {
		t.Fatalf("hot order: %v", got)
	}
	if got := ids(t, want(t, do(t, "GET", "/api/social/feed?sort=hot&topic=qa", 0, nil), 200)); len(got) != 2 || got[0] != busy {
		t.Fatalf("topic hot order: %v", got)
	}
	// top is by score only: poll votes do not count there
	if n := scalar[int](t, `select score from social_posts where id = $1::uuid`, busy); n != 0 {
		t.Fatalf("score %d", n)
	}
	// the lift is capped: 1000 poll votes weigh as much as 20 (+10), less than 11 upvotes
	exec(t, `update social_polls set total = 1000 where post_id = $1::uuid`, busy)
	voters := make([]int64, 11)
	for i := range voters {
		voters[i] = newUser(t, "student")
		want(t, do(t, "POST", "/api/social/posts/"+quiet+"/vote", voters[i], M{"value": 1}), 200)
	}
	if got := ids(t, want(t, do(t, "GET", "/api/social/feed?sort=hot", 0, nil), 200)); got[0] != quiet {
		t.Fatalf("capped hot order: %v", got)
	}
}

// A poll is part of its post: a TL0 account's poll post follows the TL0 rules (held for a moderator, a link in the
// text refused) and a muted author's poll post leaves the muter's feeds like any other post.
func TestPollPostTrustAndMutes(t *testing.T) {
	reset(t)
	fresh, me := newFresh(t, "student"), newUser(t, "student")
	in := M{"topic": "qa", "body": "Жаңа аккаунттың сауалнамасы, сілтемесіз", "poll": M{"options": []string{"Иә", "Жоқ"}, "days": 1}}
	p := want(t, do(t, "POST", "/api/social/posts", fresh, in), 201).json(t)["post"].(M)
	if p["status"] != "pending" || p["poll"] == nil {
		t.Fatalf("TL0 poll post: %v", p)
	}
	in["body"] = "Сауалнама және сілтеме example.com"
	want(t, do(t, "POST", "/api/social/posts", fresh, in), 403)

	author := newUser(t, "student")
	id, _ := pollPost(t, author, []string{"Таңертең", "Кешке"}, 3)
	want(t, do(t, "POST", "/api/social/mutes", me, M{"post_id": id}), 201)
	for _, topic := range []string{"all", "qa"} {
		for _, got := range ids(t, want(t, do(t, "GET", "/api/social/feed?sort=hot&topic="+topic, me, nil), 200)) {
			if got == id {
				t.Fatalf("%s: a muted author's poll post is listed", topic)
			}
		}
	}
	// still reachable by its link, and the vote still works there
	if poll := pollOf(t, id, me); poll == nil {
		t.Fatal("poll by link")
	}
}

func TestPollVoteEventIsWhitelisted(t *testing.T) {
	props, ok := analytics.Events["social_poll_vote"]
	if !ok || !props["variant"]("votes") || props["variant"]("other") {
		t.Fatalf("social_poll_vote: %v", props)
	}
}
