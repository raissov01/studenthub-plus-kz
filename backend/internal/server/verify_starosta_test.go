package server

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/verify"
)

// starostaFixture: a group of the LAUNCH university with star as starosta and the members.
func starostaFixture(t *testing.T, university string, star int64, members ...int64) int64 {
	t.Helper()
	launchExec(t, `insert into study_groups (university, name, join_code) values ($1, 'ВТ-21-1',
		(select string_agg(substr('ABCDEFGHJKLMNPQRSTUVWXYZ23456789', 1 + floor(random() * 32)::int, 1), '') from generate_series(1, 8)))`, university)
	gid := int64(launchCount(t, `select max(id)::int from study_groups`))
	launchExec(t, `insert into study_group_members (group_id, user_id, role) values ($1, $2, 'starosta')`, gid, star)
	for _, m := range members {
		launchExec(t, `insert into study_group_members (group_id, user_id) values ($1, $2)`, gid, m)
	}
	return gid
}

func pendingRequest(t *testing.T, uid int64, university string) int64 {
	t.Helper()
	launchExec(t, `insert into student_verifications (user_id, method, status, university) values ($1, 'manual', 'pending', $2)`, uid, university)
	return int64(launchCount(t, `select max(id)::int from student_verifications where user_id = $1`, uid))
}

func TestStarostaVerifier(t *testing.T) {
	allFeatures(t)
	star, unverifiedStar, otherStar := launchUser(t, "student"), launchUser(t, "student"), launchUser(t, "student")
	m1, m2, m3, m4, outsider, admin := launchUser(t, "student"), launchUser(t, "student"), launchUser(t, "student"), launchUser(t, "student"), launchUser(t, "student"), launchUser(t, "admin")
	verifyFixture(t, star)      // verified for LAUNCH
	verifyFixture(t, otherStar) // verified, but starosta of another group
	gid := starostaFixture(t, "LAUNCH", star, m1, m2, m3, m4)
	gid2 := starostaFixture(t, "LAUNCH", unverifiedStar, m1)
	starostaFixture(t, "LAUNCH", otherStar, outsider)
	r1, r2, r3 := pendingRequest(t, m1, "LAUNCH"), pendingRequest(t, m2, "LAUNCH"), pendingRequest(t, m3, "LAUNCH")
	rOther := pendingRequest(t, m4, "OTHER UNI") // the request names another university than the group's
	launchExec(t, `update student_verifications set photo = '0123456789abcdef0123456789abcdef.jpg' where id = $1`, r1)

	// the group queue: starosta only (404 outsider, 403 member); an unverified starosta cannot confirm
	q := fmt.Sprintf("/api/groups/%d/verifications", gid)
	if w := launchRequest(t, "GET", q, "", 0); w.Code != 401 {
		t.Fatalf("anon queue: %d", w.Code)
	}
	if w := launchRequest(t, "GET", q, "", outsider); w.Code != 404 {
		t.Fatalf("outsider queue: %d", w.Code)
	}
	if w := launchRequest(t, "GET", q, "", m1); w.Code != 403 {
		t.Fatalf("member queue: %d", w.Code)
	}
	w := launchRequest(t, "GET", q, "", star)
	got := decodeJSON(t, w.Body.String())
	if w.Code != 200 || got["can_verify"] != true || got["limit"] != float64(60) || len(got["requests"].([]any)) != 3 {
		t.Fatalf("starosta queue: %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "photo") {
		t.Fatalf("queue shows the photo: %s", w.Body)
	}
	if g := decodeJSON(t, launchRequest(t, "GET", fmt.Sprintf("/api/groups/%d/verifications", gid2), "", unverifiedStar).Body.String()); g["can_verify"] != false || len(g["requests"].([]any)) != 0 {
		t.Fatalf("unverified starosta queue: %v", g)
	}

	decide := func(id, uid int64, body string) int {
		return launchRequest(t, "POST", fmt.Sprintf("/api/console/verifications/%d", id), body, uid).Code
	}
	approve := `{"approve": true}`
	// who may not decide: an unverified starosta, a plain member, a starosta of another group, nobody for another
	// university's request; the photo stays with the dean's office
	for _, c := range []struct {
		id, uid int64
		name    string
	}{{r1, unverifiedStar, "unverified starosta"}, {r1, m2, "member"}, {r1, otherStar, "other group's starosta"}, {rOther, star, "other university"}} {
		if code := decide(c.id, c.uid, approve); code != 403 {
			t.Fatalf("%s decides: %d", c.name, code)
		}
	}
	if w := launchRequest(t, "GET", fmt.Sprintf("/api/console/verifications/%d/photo", r1), "", star); w.Code != 403 {
		t.Fatalf("starosta photo: %d", w.Code)
	}
	if code := decide(r1, star, `{"approve": "yes"}`); code != 400 {
		t.Fatalf("bad body: %d", code)
	}

	// approve: method starosta, the reviewer, audited
	if code := decide(r1, star, approve); code != 200 {
		t.Fatalf("starosta approves: %d", code)
	}
	if launchCount(t, `select count(*)::int from student_verifications where id = $1 and status = 'verified' and method = 'starosta' and reviewer_id = $2 and photo is null`, r1, star) != 1 {
		t.Fatal("approved row")
	}
	if launchCount(t, `select count(*)::int from audit_log where actor_id = $1 and action = 'student_verify_starosta_approve' and target_id = $2`, star, m1) != 1 {
		t.Fatal("audit")
	}
	// decided: no longer a pending request of the group, so the starosta has no say (an admin gets 409)
	if code := decide(r1, star, approve); code != 403 {
		t.Fatalf("decided twice by the starosta: %d", code)
	}
	if code := decide(r1, admin, approve); code != 409 {
		t.Fatalf("decided twice by an admin: %d", code)
	}
	// reject works too, and does not use the quota
	if code := decide(r2, star, `{"approve": false, "reason": "Бұл студент біздің топта оқымайды"}`); code != 200 {
		t.Fatalf("starosta rejects: %d", code)
	}
	if launchCount(t, `select count(*)::int from audit_log where actor_id = $1 and action = 'student_verify_starosta_reject'`, star) != 1 {
		t.Fatal("reject audit")
	}

	// the quota: one per semester here
	old := verify.StarostaQuota
	verify.StarostaQuota = 1
	t.Cleanup(func() { verify.StarostaQuota = old })
	if code := decide(r3, star, approve); code != 429 {
		t.Fatalf("over the quota: %d", code)
	}
	if g := decodeJSON(t, launchRequest(t, "GET", q, "", star).Body.String()); g["used"] != float64(1) || g["limit"] != float64(1) {
		t.Fatalf("quota in the queue: %v", g)
	}
	// an admin is not bound by the starosta quota
	if code := decide(r3, admin, approve); code != 200 {
		t.Fatalf("admin approves: %d", code)
	}

	// admins list and revoke starosta confirmations
	list := launchRequest(t, "GET", "/api/console/verifications?status=verified", "", admin).Body.String()
	if !strings.Contains(list, `"method":"starosta"`) {
		t.Fatalf("console list: %s", list)
	}
	rv := fmt.Sprintf("/api/console/verifications/%d/revoke", r1)
	if w := launchRequest(t, "POST", rv, `{"reason":"Қате растау"}`, star); w.Code != 403 {
		t.Fatalf("starosta revokes: %d", w.Code)
	}
	for _, bad := range []string{`{}`, `{"reason":""}`, `{"reason":5}`, `nope`, `{"reason":"` + strings.Repeat("я", 301) + `"}`} {
		if w := launchRequest(t, "POST", rv, bad, admin); w.Code != 400 {
			t.Fatalf("bad revoke %s: %d", bad, w.Code)
		}
	}
	if w := launchRequest(t, "POST", "/api/console/verifications/999999/revoke", `{"reason":"x"}`, admin); w.Code != 404 {
		t.Fatalf("unknown revoke: %d", w.Code)
	}
	if w := launchRequest(t, "POST", rv, `{"reason":"Қате растау"}`, admin); w.Code != 200 {
		t.Fatalf("admin revokes: %d %s", w.Code, w.Body)
	}
	if launchCount(t, `select count(*)::int from student_verifications where id = $1 and status = 'revoked'`, r1) != 1 ||
		launchCount(t, `select count(*)::int from audit_log where actor_id = $1 and action = 'student_verify_revoke' and target_id = $2`, admin, m1) != 1 {
		t.Fatal("revoked row / audit")
	}
	if w := launchRequest(t, "POST", rv, `{"reason":"again"}`, admin); w.Code != 409 {
		t.Fatalf("revoke twice: %d", w.Code)
	}
	// a revoked confirmation still counts against the quota
	if g := decodeJSON(t, launchRequest(t, "GET", q, "", star).Body.String()); g["used"] != float64(1) {
		t.Fatalf("revoked confirmation hands the slot back: %v", g)
	}

	// switched off: the hook refuses, the queue is gone
	t.Setenv("FEATURE_GROUPS", "false")
	r4 := pendingRequest(t, m1, "LAUNCH")
	if code := decide(r4, star, approve); code != 403 {
		t.Fatalf("groups off: %d", code)
	}
	t.Setenv("FEATURE_GROUPS", "true")
	t.Setenv("FEATURE_VERIFY", "false")
	if w := launchRequest(t, "GET", q, "", star); w.Code != 404 {
		t.Fatalf("verify off queue: %d", w.Code)
	}
}

func TestSemesterStart(t *testing.T) {
	for in, want := range map[string]string{
		"2026-11-14T10:00:00+05:00": "2026-09-01", "2027-01-20T10:00:00+05:00": "2026-09-01",
		"2027-02-01T00:00:00+05:00": "2027-02-01", "2027-08-31T23:00:00+05:00": "2027-02-01",
		"2027-09-01T00:00:00+05:00": "2027-09-01", "2026-08-31T19:30:00Z": "2026-09-01", // 00:30 Almaty on 1 September
	} {
		at, _ := time.Parse(time.RFC3339, in)
		if got := verify.SemesterStart(at).Format("2006-01-02"); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}
