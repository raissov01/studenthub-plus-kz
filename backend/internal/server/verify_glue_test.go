package server

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/verify"
)

func verifyFixture(t *testing.T, uid int64) {
	t.Helper()
	launchExec(t, `insert into student_verifications (user_id, method, status, university, verified_at, expires_at)
		values ($1, 'manual', 'verified', 'LAUNCH', now(), now() + interval '100 days')`, uid)
}

func decodeJSON(t *testing.T, body string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		t.Fatalf("json %v: %s", err, body)
	}
	return m
}

// GET /api/me carries studentVerified + verifiedUntil; the switch turns the badge off.
func TestMeStudentVerified(t *testing.T) {
	allFeatures(t)
	v, plain := launchUser(t, "student"), launchUser(t, "student")
	verifyFixture(t, v)
	m := decodeJSON(t, launchRequest(t, "GET", "/api/me", "", v).Body.String())
	if m["studentVerified"] != true || m["verifiedUntil"] == nil {
		t.Fatalf("verified: %v", m)
	}
	m = decodeJSON(t, launchRequest(t, "GET", "/api/me", "", plain).Body.String())
	if m["studentVerified"] != false || m["verifiedUntil"] != nil {
		t.Fatalf("plain: %v", m)
	}
	if m := decodeJSON(t, launchRequest(t, "GET", "/api/me", "", 0).Body.String()); m["studentVerified"] != false {
		t.Fatalf("anonymous: %v", m)
	}
	t.Setenv("FEATURE_VERIFY", "off")
	if m := decodeJSON(t, launchRequest(t, "GET", "/api/me", "", v).Body.String()); m["studentVerified"] != false {
		t.Fatalf("switched off: %v", m)
	}
}

// The badge shows on marketplace items (badge only: an unverified seller's item is still served).
func TestMarketBadge(t *testing.T) {
	allFeatures(t)
	v, plain, viewer := launchUser(t, "student"), launchUser(t, "student"), launchUser(t, "student")
	verifyFixture(t, v)
	item := func(owner int64) string {
		var id int64
		launchExec(t, `insert into market_items (user_id, title, category, condition, university) values ($1, 'Кітап', 'books', 'good', 'LAUNCH')`, owner)
		id = int64(launchCount(t, `select max(id)::int from market_items where user_id = $1`, owner))
		return strconv.FormatInt(id, 10)
	}
	for owner, want := range map[int64]bool{v: true, plain: false} {
		w := launchRequest(t, "GET", "/api/market/items/"+item(owner), "", viewer)
		if w.Code != 200 {
			t.Fatalf("item: %d %s", w.Code, w.Body)
		}
		it := decodeJSON(t, w.Body.String())["item"].(map[string]any)
		if it["studentVerified"] != want {
			t.Fatalf("owner %d: %v", owner, it["studentVerified"])
		}
	}
}

// An organizer checks a student in by scanning the student card QR.
func TestEventCardCheckin(t *testing.T) {
	allFeatures(t)
	admin, student := launchUser(t, "admin"), launchUser(t, "student")
	launchExec(t, `insert into events (title_kk, cat, starts_at, ends_at, university, status, walk_in_allowed, created_by)
		values ('Card check-in', 'other', now() - interval '5 minutes', now() + interval '1 hour', 'LAUNCH', 'published', true, $1)`, admin)
	ev := strconv.Itoa(launchCount(t, `select max(id)::int from events where title_kk = 'Card check-in'`))
	path := "/api/events/" + ev + "/checkin/manual"
	forged := verify.MakeCardToken(student, time.Now())
	forged = forged[:len(forged)-1] + map[bool]string{true: "B", false: "A"}[strings.HasSuffix(forged, "A")]
	if w := launchRequest(t, "POST", path, `{"card":"`+forged+`"}`, admin); w.Code != 400 || !strings.Contains(w.Body.String(), "card_invalid") {
		t.Fatalf("forged card: %d %s", w.Code, w.Body)
	}
	old := verify.MakeCardToken(student, time.Now().Add(-10*time.Minute))
	if w := launchRequest(t, "POST", path, `{"card":"`+old+`"}`, admin); w.Code != 400 {
		t.Fatalf("expired card: %d %s", w.Code, w.Body)
	}
	if w := launchRequest(t, "POST", path, `{"card":"x","ticket":"y"}`, admin); w.Code != 400 {
		t.Fatalf("two identifiers: %d", w.Code)
	}
	if w := launchRequest(t, "POST", path, `{"card":"`+verify.MakeCardToken(student, time.Now())+`"}`, student); w.Code != 403 && w.Code != 404 {
		t.Fatalf("student as organizer: %d %s", w.Code, w.Body)
	}
	w := launchRequest(t, "POST", path, `{"card":"`+verify.MakeCardToken(student, time.Now())+`"}`, admin)
	if w.Code != 200 || decodeJSON(t, w.Body.String())["status"] != "checked_in" {
		t.Fatalf("card check-in: %d %s", w.Code, w.Body)
	}
	if launchCount(t, `select count(*) from event_regs where event_id = $1::bigint and user_id = $2 and checked_in_at is not null`, ev, student) != 1 {
		t.Fatal("not checked in")
	}
	if launchCount(t, `select count(*) from card_scans where user_id = $1 and purpose = 'event' and ref = $2 and scanner_id = $3`, student, ev, admin) != 1 {
		t.Fatal("scan not logged")
	}
	t.Setenv("FEATURE_VERIFY", "off")
	if w := launchRequest(t, "POST", path, `{"card":"`+verify.MakeCardToken(student, time.Now())+`"}`, admin); w.Code != 400 {
		t.Fatalf("card with the switch off: %d", w.Code)
	}
}
