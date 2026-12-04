package social

import (
	"fmt"
	"strings"
	"testing"
)

// The admins' appeals screen (docs/SOCIAL.md → «Модерация түбіртегі»): the open and decided lists, the reports
// behind a hide, the admin's note to the student, and a comment its author deleted.

func appealsOf(t *testing.T, uid int64, status string) []any {
	t.Helper()
	path := "/api/admin/social/appeals"
	if status != "" {
		path += "?status=" + status
	}
	return want(t, do(t, "GET", path, uid, nil), 200).json(t)["items"].([]any)
}

func TestAdminAppealsListAndDecisionNote(t *testing.T) {
	reset(t)
	exec(t, `truncate social_appeals`)
	author, admin, mod, student := newUser(t, "student"), newUser(t, "admin"), moderator(t), newUser(t, "student")
	exec(t, `update users set name = 'Аружан Тестова' where id = $1`, author)
	r1 := reporter(t)
	id := post(t, author, "general", "Шағым түсетін жазба, апелляция экраны үшін")
	want(t, do(t, "POST", "/api/social/report", r1, M{"target": "post", "id": id, "reason": "bullying", "note": "Маған қатысты"}), 204)
	want(t, do(t, "POST", "/api/social/appeal", author, M{"target": "post", "id": id, "note": "Бұл әзіл еді"}), 201)

	// admins only; an unknown filter is a bad request
	want(t, do(t, "GET", "/api/admin/social/appeals", mod, nil), 403)
	want(t, do(t, "GET", "/api/admin/social/appeals", student, nil), 403)
	want(t, do(t, "GET", "/api/admin/social/appeals?status=decided", student, nil), 403)
	want(t, do(t, "GET", "/api/admin/social/appeals?status=all", admin, nil), 400)

	items := appealsOf(t, admin, "")
	if len(items) != 1 {
		t.Fatalf("open: %v", items)
	}
	it := items[0].(M)
	if it["item_id"] != id || it["status"] != StatusPending || it["hold_reason"] != "reports" || it["mod_reason"] != "bullying" ||
		it["appeal_status"] != "open" || it["decided_at"] != nil || it["decision_note"] != nil || it["author_name"] != "Аружан Тестова" ||
		it["reports"] != float64(1) || it["reasons"].(M)["bullying"] != float64(1) || it["deleted"] != false {
		t.Fatalf("open item: %v", it)
	}
	if notes := it["notes"].([]any); len(notes) != 1 || notes[0] != "Маған қатысты" {
		t.Fatalf("notes: %v", notes)
	}
	for k := range it { // who reported is never listed, to admins either
		if strings.Contains(k, "reporter") {
			t.Fatalf("reporter disclosed: %v", it)
		}
	}
	if n := len(appealsOf(t, admin, "decided")); n != 0 {
		t.Fatalf("decided before any decision: %d", n)
	}

	aid := fmt.Sprint(int64(it["id"].(float64)))
	path := "/api/admin/social/appeals/" + aid + "/decision"
	want(t, do(t, "POST", path, mod, M{"action": "reverse"}), 403)
	want(t, do(t, "POST", path, student, M{"action": "reverse"}), 403)
	want(t, do(t, "POST", path, admin, M{"action": "reverse", "note": strings.Repeat("ж", 501)}), 400)
	got := want(t, do(t, "POST", path, admin, M{"action": "reverse", "note": "Ереже бұзылмаған <b>"}), 200).json(t)
	if got["status"] != "reversed" || got["item_status"] != StatusPublished {
		t.Fatalf("reverse answer: %v", got)
	}
	if s := statusOf(t, "social_posts", id); s != StatusPublished {
		t.Fatalf("reversed post: %s", s)
	}
	// the report that hid it is closed as rejected
	if o := scalar[string](t, `select outcome from social_reports where post_id = $1::uuid`, id); o != "rejected" {
		t.Fatalf("report outcome: %s", o)
	}
	rc := receiptsFor(author)
	if last := rc[len(rc)-1].text; !strings.Contains(last, "қайтарылды") || !strings.Contains(last, "Ереже бұзылмаған &lt;b&gt;") {
		t.Fatalf("receipt with the note: %q", last)
	}
	if n := len(appealsOf(t, admin, "open")); n != 0 {
		t.Fatalf("open after the decision: %d", n)
	}
	dec := appealsOf(t, admin, "decided")
	if len(dec) != 1 {
		t.Fatalf("decided: %v", dec)
	}
	d := dec[0].(M)
	if d["appeal_status"] != "reversed" || d["decided_at"] == nil || d["decision_note"] != "Ереже бұзылмаған <b>" || d["decided_by_name"] == nil || d["status"] != StatusPublished {
		t.Fatalf("decided item: %v", d)
	}
	if n := scalar[int](t, `select count(*) from audit_log where action = 'social_appeal' and actor_id = $1 and (meta->>'note')::bool`, admin); n != 1 {
		t.Fatalf("audit note flag: %d", n)
	}

	// uphold with a note: the held comment is removed and the author hears the note
	c := comment(t, author, id, "", "Шағымға ұшырайтын пікір, апелляция")["id"].(string)
	reportAs(t, reporter(t), "comment", c, "self_harm")
	want(t, do(t, "POST", "/api/social/appeal", author, M{"target": "comment", "id": c}), 201)
	aid2 := scalar[int64](t, `select id from social_appeals where comment_id = $1::uuid`, c)
	got = want(t, do(t, "POST", fmt.Sprintf("/api/admin/social/appeals/%d/decision", aid2), admin, M{"action": "uphold", "note": "Ережені оқыңыз"}), 200).json(t)
	if got["status"] != "upheld" || got["item_status"] != StatusRemoved {
		t.Fatalf("uphold answer: %v", got)
	}
	rc = receiptsFor(author)
	if last := rc[len(rc)-1].text; !strings.Contains(last, "өзгеріссіз") || !strings.Contains(last, "Ережені оқыңыз") {
		t.Fatalf("upheld receipt: %q", last)
	}
	if dec := appealsOf(t, admin, "decided"); len(dec) != 2 || dec[0].(M)["appeal_status"] != "upheld" {
		t.Fatalf("newest decision first: %v", dec)
	}
}

func TestAdminAppealOfDeletedComment(t *testing.T) {
	reset(t)
	exec(t, `truncate social_appeals`)
	author, admin := newUser(t, "student"), newUser(t, "admin")
	p := post(t, newUser(t, "student"), "general", "Пікірлер астындағы жазба")
	c := comment(t, author, p, "", "Кейін автор өшіретін пікір")["id"].(string)
	// a comment with a reply stays as a «[deleted]» row (one without replies is gone, its appeal with it)
	comment(t, newUser(t, "student"), p, c, "Жауап пікір")
	reportAs(t, reporter(t), "comment", c, "bullying")
	want(t, do(t, "POST", "/api/social/appeal", author, M{"target": "comment", "id": c, "note": "Қате"}), 201)
	want(t, do(t, "DELETE", "/api/social/comments/"+c, author, nil), 204)

	items := appealsOf(t, admin, "")
	if len(items) != 1 || items[0].(M)["deleted"] != true || items[0].(M)["body"] != "" {
		t.Fatalf("deleted comment: %v", items)
	}
	path := fmt.Sprintf("/api/admin/social/appeals/%d/decision", int64(items[0].(M)["id"].(float64)))
	if r := want(t, do(t, "POST", path, admin, M{"action": "reverse"}), 409); !strings.Contains(r.Body.String(), "deleted") {
		t.Fatalf("reverse a deleted comment: %s", r.Body)
	}
	want(t, do(t, "POST", path, admin, M{"action": "uphold"}), 200)
}

func TestAdminAppealsFlagOff(t *testing.T) {
	t.Setenv("FEATURE_SOCIAL_FEED", "false")
	admin := newUser(t, "admin")
	for _, c := range [][2]string{{"GET", "/api/admin/social/appeals"}, {"GET", "/api/admin/social/appeals?status=decided"}, {"POST", "/api/admin/social/appeals/1/decision"}} {
		if r := do(t, c[0], c[1], admin, M{"action": "uphold"}); r.Code != 404 || !strings.Contains(r.Body.String(), "not_found") {
			t.Errorf("%s %s: %d %s", c[0], c[1], r.Code, r.Body)
		}
	}
}
