package groups

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func pollOf(t *testing.T, b map[string]any) map[string]any {
	t.Helper()
	p, ok := b["poll"].(map[string]any)
	if !ok {
		t.Fatalf("no poll: %v", b)
	}
	return p
}

// broadcastOf finds announcement bid in the group view of uid.
func broadcastOf(t *testing.T, uid, gid, bid int64) map[string]any {
	t.Helper()
	for _, b := range want(t, do(t, "GET", fmt.Sprintf("/api/groups/%d", gid), uid, nil), 200)["broadcasts"].([]any) {
		if m := b.(map[string]any); int64(m["id"].(float64)) == bid {
			return m
		}
	}
	t.Fatalf("announcement %d not in the group view of %d", bid, uid)
	return nil
}

func TestBroadcastPolls(t *testing.T) {
	star, m1, m2, outsider := newUser(t, "kk"), newUser(t, "ru"), newUser(t, "kk"), newUser(t, "kk")
	g := newGroup(t, star, "ПОЛ-1", "")
	joinGroup(t, m1, g.code)
	joinGroup(t, m2, g.code)
	path := fmt.Sprintf("/api/groups/%d/broadcasts", g.id)
	poll := func(q string, opts []string, closes string) map[string]any {
		return map[string]any{"body": "", "poll": map[string]any{"question": q, "options": opts, "closes_on": closes}}
	}

	// bad polls: 400 before anything is stored
	for _, bad := range []any{
		poll("Қашан?", []string{"Дс"}, "2026-11-20"),
		poll("Қашан?", []string{"1", "2", "3", "4", "5", "6", "7"}, "2026-11-20"),
		poll("Қашан?", []string{"Дс", " дс "}, "2026-11-20"),
		poll("", []string{"Дс", "Сс"}, "2026-11-20"),
		poll(strings.Repeat("я", 201), []string{"Дс", "Сс"}, "2026-11-20"),
		poll("Қашан?", []string{"Дс", strings.Repeat("я", 81)}, "2026-11-20"),
		poll("Қашан?", []string{"Дс", "Сс"}, "2026-11-12"), // yesterday (Now = 2026-11-13)
		poll("Қашан?", []string{"Дс", "Сс"}, "2027-03-01"), // > 60 days
		poll("Қашан?", []string{"Дс", "Сс"}, "20-11-2026"),
		poll("Қашан?", []string{"Дс", ""}, "2026-11-20"),
		`{"body":"x","poll":{"question":"q","options":"a,b","closes_on":"2026-11-20"}}`,
		`{"body":"x","poll":{"question":"q\u0000","options":["a","b"],"closes_on":"2026-11-20"}}`,
		map[string]any{"body": ""},
	} {
		if w := do(t, "POST", path, star, bad); w.Code != 400 {
			t.Fatalf("bad poll %v: %d %s", bad, w.Code, w.Body)
		}
	}
	if n := count(t, `select count(*) from group_broadcasts where group_id = $1`, g.id); n != 0 {
		t.Fatalf("bad polls stored %d announcements", n)
	}
	// permissions: a member cannot post one, an outsider does not see the group
	want(t, do(t, "POST", path, m1, poll("Қашан?", []string{"Дс", "Сс"}, "2026-11-20")), 403)
	want(t, do(t, "POST", path, outsider, poll("Қашан?", []string{"Дс", "Сс"}, "2026-11-20")), 404)

	// a poll alone: its question is the announcement; closes at the end of 2026-11-14 (Almaty)
	b := want(t, do(t, "POST", path, star, poll("Консультация қашан?", []string{"Сейсенбі", "Бейсенбі", "Жұма"}, "2026-11-14")), 201)["broadcast"].(map[string]any)
	if b["body"] != "Консультация қашан?" {
		t.Fatalf("body: %v", b)
	}
	p := pollOf(t, b)
	if p["closed"] != false || len(p["options"].([]any)) != 3 || p["total"] != float64(0) {
		t.Fatalf("starosta sees the new poll with totals: %v", p)
	}
	bid := int64(b["id"].(float64))
	vote := fmt.Sprintf("%s/%d/vote", path, bid)
	// the members were told (once each, in their language), the poll question included
	if in := inbox(t, m1); len(in) != 1 || !strings.Contains(in[0], "Опрос: Консультация қашан?") {
		t.Fatalf("m1 inbox: %v", in)
	}

	// before voting a member sees options without totals
	mp := pollOf(t, broadcastOf(t, m1, g.id, bid))
	if mp["total"] != nil || mp["my_vote"] != nil || mp["options"].([]any)[0].(map[string]any)["votes"] != nil {
		t.Fatalf("results before voting: %v", mp)
	}
	// votes: bad input, outsider, non-poll, double
	for _, bad := range []any{`nope`, `{}`, `{"option":"1"}`, `{"option":-1}`, `{"option":6}`, `{"option":3}`} {
		if w := do(t, "POST", vote, m1, bad); w.Code != 400 {
			t.Fatalf("bad vote %v: %d %s", bad, w.Code, w.Body)
		}
	}
	want(t, do(t, "POST", vote, 0, map[string]any{"option": 1}), 401)
	want(t, do(t, "POST", vote, outsider, map[string]any{"option": 1}), 404)
	plain := want(t, do(t, "POST", path, star, map[string]any{"body": "Ертең 9:00"}), 201)["broadcast"].(map[string]any)
	if _, has := plain["poll"]; has {
		t.Fatalf("plain announcement has a poll: %v", plain)
	}
	want(t, do(t, "POST", fmt.Sprintf("%s/%d/vote", path, int64(plain["id"].(float64))), m1, map[string]any{"option": 0}), 404)

	v := pollOf(t, want(t, do(t, "POST", vote, m1, map[string]any{"option": 1}), 200)["broadcast"].(map[string]any))
	if v["my_vote"] != float64(1) || v["total"] != float64(1) || v["options"].([]any)[1].(map[string]any)["votes"] != float64(1) {
		t.Fatalf("after voting: %v", v)
	}
	if w := do(t, "POST", vote, m1, map[string]any{"option": 0}); w.Code != 409 {
		t.Fatalf("double vote: %d", w.Code)
	}
	if n := count(t, `select count(*) from group_poll_votes where broadcast_id = $1`, bid); n != 1 {
		t.Fatalf("votes stored: %d", n)
	}
	// m2 still sees no totals; the starosta does
	if mp := pollOf(t, broadcastOf(t, m2, g.id, bid)); mp["total"] != nil {
		t.Fatalf("m2 sees totals: %v", mp)
	}
	if sp := pollOf(t, broadcastOf(t, star, g.id, bid)); sp["total"] != float64(1) {
		t.Fatalf("starosta totals: %v", sp)
	}

	// the deadline: one nanosecond before is open, the closing moment is closed (then everyone sees the totals)
	closes := time.Date(2026, 11, 15, 0, 0, 0, 0, Almaty)
	old := Now
	t.Cleanup(func() { Now = old })
	Now = func() time.Time { return closes.Add(-time.Nanosecond) }
	want(t, do(t, "POST", vote, m2, map[string]any{"option": 1}), 200)
	Now = func() time.Time { return closes }
	if w := do(t, "POST", vote, star, map[string]any{"option": 0}); w.Code != 409 || !strings.Contains(w.Body.String(), "poll_closed") {
		t.Fatalf("vote at closing: %d %s", w.Code, w.Body)
	}
	Now = old
	// a member who never voted sees the result after closing (clock moved: closed by the API clock)
	m3 := newUser(t, "kk")
	joinGroup(t, m3, g.code)
	Now = func() time.Time { return closes.Add(time.Hour) }
	cp := pollOf(t, broadcastOf(t, m3, g.id, bid))
	if cp["closed"] != true || cp["total"] != float64(2) || cp["my_vote"] != nil {
		t.Fatalf("closed poll for a non-voter: %v", cp)
	}
	// nobody's individual vote is exposed anywhere in the group view
	if body := do(t, "GET", fmt.Sprintf("/api/groups/%d", g.id), star, nil).Body.String(); strings.Contains(body, fmt.Sprintf(`"user_id":%d,"idx"`, m1)) {
		t.Fatal("per-person votes leak")
	}
}
