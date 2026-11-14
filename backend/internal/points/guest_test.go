package points

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

func TestGuestAmount(t *testing.T) {
	cases := []struct {
		in   []string
		xp   int
		ok   bool
		name string
	}{
		{[]string{"class"}, 10, true, "one"},
		{[]string{"class", "task", "save", "quiz"}, 45, true, "all four"},
		{[]string{"class", "class", "class"}, 10, true, "repeats count once"},
		{nil, 0, false, "empty"},
		{[]string{"class", "mint_coins"}, 0, false, "unknown name refuses the whole claim"},
		{[]string{"a", "b", "c", "d", "e", "f", "g", "h", "i"}, 0, false, "too many"},
	}
	for _, c := range cases {
		xp, ok := GuestAmount(c.in)
		if xp != c.xp || ok != c.ok {
			t.Errorf("%s: GuestAmount(%v) = %d, %v; want %d, %v", c.name, c.in, xp, ok, c.xp, c.ok)
		}
	}
	// the cap holds whatever the table grows to
	GuestXP["test_big"] = 500
	defer delete(GuestXP, "test_big")
	if xp, ok := GuestAmount([]string{"test_big", "class"}); xp != GuestCap || !ok {
		t.Errorf("cap: got %d %v, want %d", xp, ok, GuestCap)
	}
}

func guestXPRows(t *testing.T, uid int64) (rows, xp int) {
	t.Helper()
	rows = count(t, `select count(*) from xp_events where user_id = $1 and reason = 'guest_claim'`, uid)
	xp = count(t, `select coalesce(sum(delta), 0)::int from xp_events where user_id = $1 and reason = 'guest_claim'`, uid)
	return
}

func TestGuestClaimAPI(t *testing.T) {
	uid := newUser(t, "student", "", "")
	body := map[string]any{"key": "guestkey0001", "actions": []string{"class", "task", "save", "quiz"}}

	// no session: 401
	if w := do(t, "POST", "/api/points/guest", 0, body); w.Code != http.StatusUnauthorized {
		t.Fatalf("anon: %d %s", w.Code, w.Body)
	}
	// bad input: 400, never 500
	for _, b := range []any{
		map[string]any{"key": "short", "actions": []string{"class"}},
		map[string]any{"key": "guestkey0001", "actions": []string{}},
		map[string]any{"key": "guestkey0001", "actions": []string{"class", "admin_adjust"}},
		map[string]any{"key": "guestkey0001", "actions": "class"},
		map[string]any{"key": 12345678, "actions": []string{"class"}},
		map[string]any{"key": "guestkey0001", "actions": []string{"class\x00"}},
		map[string]any{"key": "guestkey0001", "actions": []string{strings.Repeat("x", 2000)}},
	} {
		if w := do(t, "POST", "/api/points/guest", uid, b); w.Code != http.StatusBadRequest {
			t.Fatalf("bad body %v: %d %s", b, w.Code, w.Body)
		}
	}
	// raw garbage: broken JSON, NUL bytes, a huge body
	for _, raw := range []string{"{", "\x00\x00", `{"key":"guestkey0001","actions":["class"]`, `{"key":"guestkey0001","actions":["` + strings.Repeat("a", 5000) + `"]}`} {
		r := httptest.NewRequest("POST", "/api/points/guest", strings.NewReader(raw))
		r.Header.Set("Origin", "http://localhost")
		tok, _ := auth.Sign(auth.Claims{UserID: uid, Version: 1, Exp: time.Now().Add(time.Hour).Unix()})
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: tok})
		w := httptest.NewRecorder()
		handler().ServeHTTP(w, r)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("raw %q: %d %s", raw[:min(len(raw), 20)], w.Code, w.Body)
		}
	}
	if rows, _ := guestXPRows(t, uid); rows != 0 {
		t.Fatalf("a refused claim paid: %d rows", rows)
	}

	// happy path: the server's table decides, XP only
	w := do(t, "POST", "/api/points/guest", uid, body)
	if w.Code != http.StatusOK {
		t.Fatalf("claim: %d %s", w.Code, w.Body)
	}
	r := decode[struct {
		Award Award   `json:"award"`
		Me    Summary `json:"me"`
	}](t, w)
	if r.Award.XP != 45 || r.Award.Coins != 0 || r.Award.Duplicate {
		t.Fatalf("award = %+v", r.Award)
	}
	if r.Me.XP != 45 || r.Me.Coins != 0 {
		t.Fatalf("me = xp %d coins %d", r.Me.XP, r.Me.Coins)
	}

	// idempotent: the same key, another key, other actions — paid once per account
	for _, b := range []any{body, map[string]any{"key": "guestkey0002", "actions": []string{"quiz"}}} {
		w := do(t, "POST", "/api/points/guest", uid, b)
		if w.Code != http.StatusOK {
			t.Fatalf("repeat: %d %s", w.Code, w.Body)
		}
		if a := decode[struct{ Award Award }](t, w).Award; !a.Duplicate || a.XP != 0 {
			t.Fatalf("repeat award = %+v", a)
		}
	}
	if rows, xp := guestXPRows(t, uid); rows != 1 || xp != 45 {
		t.Fatalf("ledger rows %d xp %d", rows, xp)
	}
	if coins, ledger := balance(t, uid); coins != 0 || ledger != 0 {
		t.Fatalf("guest XP minted coins: %d / %d", coins, ledger)
	}
}

func TestGuestClaimParallelPaysOnce(t *testing.T) {
	uid := newUser(t, "student", "", "")
	var wg sync.WaitGroup
	codes := make([]int, 10)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codes[i] = do(t, "POST", "/api/points/guest", uid, map[string]any{"key": fmt.Sprintf("parallel%04d", i), "actions": []string{"class", "save"}}).Code
		}(i)
	}
	wg.Wait()
	for _, c := range codes {
		if c != http.StatusOK {
			t.Fatalf("codes %v", codes)
		}
	}
	if rows, xp := guestXPRows(t, uid); rows != 1 || xp != 20 {
		t.Fatalf("parallel claims: rows %d xp %d", rows, xp)
	}
}

func TestGuestClaimOldAccountAndConsent(t *testing.T) {
	old := newUser(t, "student", "", "")
	exec(t, `update users set created_at = now() - interval '40 days' where id = $1`, old)
	w := do(t, "POST", "/api/points/guest", old, map[string]any{"key": "guestkey0003", "actions": []string{"class"}})
	if w.Code != http.StatusConflict || errCode(w) != "guest_claim_closed" {
		t.Fatalf("old account: %d %s", w.Code, w.Body)
	}
	fresh := newUser(t, "student", "", "")
	exec(t, `update users set consent_at = null where id = $1`, fresh)
	w = do(t, "POST", "/api/points/guest", fresh, map[string]any{"key": "guestkey0004", "actions": []string{"class"}})
	if w.Code != http.StatusForbidden || errCode(w) != "consent_required" {
		t.Fatalf("no consent: %d %s", w.Code, w.Body)
	}
}

func TestGuestClaimRateLimited(t *testing.T) {
	os.Setenv("POINTS_GUEST_PER_HOUR", "2")
	defer os.Setenv("POINTS_GUEST_PER_HOUR", "100000")
	uid := newUser(t, "student", "", "")
	var last int
	for i := 0; i < 3; i++ {
		last = do(t, "POST", "/api/points/guest", uid, map[string]any{"key": fmt.Sprintf("ratelimit%03d", i), "actions": []string{"class"}}).Code
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("third claim within the hour: %d", last)
	}
}

func TestProfileSetupClaim(t *testing.T) {
	claim := func(uid int64) (int, string, Award) {
		w := do(t, "POST", "/api/points/claim", uid, map[string]any{"action": "profile_setup", "ref": "profile"})
		var a Award
		if w.Code == http.StatusOK {
			a = decode[struct{ Award Award }](t, w).Award
		}
		return w.Code, errCode(w), a
	}
	if w := do(t, "POST", "/api/points/claim", 0, map[string]any{"action": "profile_setup"}); w.Code != http.StatusUnauthorized {
		t.Fatalf("anon: %d", w.Code)
	}
	// no faculty / course yet: 409, nothing paid
	uid := newUser(t, "student", "Сейфуллин университеті", "")
	if code, ec, _ := claim(uid); code != http.StatusConflict || ec != "profile_incomplete" {
		t.Fatalf("incomplete: %d %s", code, ec)
	}
	exec(t, `update users set faculty = 'Экономика', course = 2 where id = $1`, uid)
	// university + faculty + course + Telegram (newUser links one): 50 XP, no coins
	code, _, a := claim(uid)
	if code != http.StatusOK || a.XP != 50 || a.Coins != 0 {
		t.Fatalf("complete: %d %+v", code, a)
	}
	if code, _, a := claim(uid); code != http.StatusOK || !a.Duplicate || a.XP != 0 {
		t.Fatalf("again: %d %+v", code, a)
	}
	if n := count(t, `select count(*) from xp_events where user_id = $1 and reason = 'profile_setup'`, uid); n != 1 {
		t.Fatalf("rows %d", n)
	}

	// an email-only account without verification is not done: the third step is missing
	var mail int64
	n := seq.Add(1)
	if err := db.Tx(bg(), func(tx pgx.Tx) error {
		return tx.QueryRow(bg(), `insert into users (email, name, role, consent_at, university, faculty, course, bot_inactive)
			values ($1, 'Email Студент', 'student', now(), 'Сейфуллин университеті', 'Экономика', 2, true) returning id`,
			fmt.Sprintf("setup%d@example.kz", n)).Scan(&mail)
	}); err != nil {
		t.Fatal(err)
	}
	if code, ec, _ := claim(mail); code != http.StatusConflict || ec != "profile_incomplete" {
		t.Fatalf("no trust step: %d %s", code, ec)
	}
}
