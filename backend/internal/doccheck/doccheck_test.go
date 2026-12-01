package doccheck

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

func TestMain(m *testing.M) {
	os.Setenv("SESSION_SECRET", strings.Repeat("t", 48))
	os.Setenv("RATE_WRITE_PER_MIN", "100000")
	os.Setenv("ALLOWED_HOSTS", "localhost")
	os.Exit(testdb.Main(m, "doccheck"))
}

var seq atomic.Int64

func bg() context.Context { return context.Background() }

func newUser(t *testing.T) int64 {
	t.Helper()
	testdb.Need(t)
	var id int64
	n := seq.Add(1)
	err := db.Tx(bg(), func(tx pgx.Tx) error {
		return tx.QueryRow(bg(), `insert into users (telegram_id, name, role, consent_at, bot_inactive)
			values ($1, $2, 'student', now(), true) returning id`, 890000+n, fmt.Sprintf("Студент%d", n)).Scan(&id)
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := db.Tx(bg(), func(tx pgx.Tx) error { return tx.QueryRow(bg(), sql, args...).Scan(&n) }); err != nil {
		t.Fatal(err)
	}
	return n
}

func do(t *testing.T, method, path string, uid int64, body any, headers ...[2]string) *httptest.ResponseRecorder {
	t.Helper()
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	r := httptest.NewRequest(method, path, bytes.NewReader(b))
	r.Header.Set("Origin", "http://localhost")
	for _, h := range headers {
		r.Header.Set(h[0], h[1])
	}
	if uid != 0 {
		tok, err := auth.Sign(auth.Claims{UserID: uid, Version: 1, Exp: time.Now().Add(time.Hour).Unix()})
		if err != nil {
			t.Fatal(err)
		}
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: tok})
	}
	m := http.NewServeMux()
	Routes(m)
	w := httptest.NewRecorder()
	m.ServeHTTP(w, r)
	return w
}

func ms(minutesAgo int) int64 { return Now().Add(-time.Duration(minutesAgo) * time.Minute).UnixMilli() }

func body(done []string, at int64) map[string]any {
	return map[string]any{"title": map[string]string{"kk": "Chevening", "ru": "Chevening"}, "done": done, "total": 4, "deadline": "2027-01-15", "at": at}
}

type listResp struct {
	PrunedThrough int64
	Items         []struct {
		Key      string
		Title    map[string]string
		Done     []string
		Total    int
		Deadline string
		At       int64
	}
}

func get(t *testing.T, uid int64) listResp {
	t.Helper()
	w := do(t, "GET", "/api/me/doc-checklists", uid, nil)
	if w.Code != 200 {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	var got listResp
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestChecklistRoundTripAndLaterChangeWins(t *testing.T) {
	u := newUser(t)
	if got := get(t, u); len(got.Items) != 0 {
		t.Fatalf("rows without a change: %+v", got)
	}
	if w := do(t, "PUT", "/api/me/doc-checklists/prog-sch-chevening", u, body([]string{"passport", "essay", "passport"}, ms(10))); w.Code != 200 {
		t.Fatalf("put: %d %s", w.Code, w.Body)
	}
	got := get(t, u)
	if len(got.Items) != 1 || got.Items[0].Key != "prog-sch-chevening" || strings.Join(got.Items[0].Done, ",") != "passport,essay" ||
		got.Items[0].Deadline != "2027-01-15" || got.Items[0].Total != 4 || got.Items[0].Title["ru"] != "Chevening" {
		t.Fatalf("list: %+v", got)
	}
	// an older change from another device does not overwrite a newer one
	do(t, "PUT", "/api/me/doc-checklists/prog-sch-chevening", u, body([]string{}, ms(20)))
	if got := get(t, u); len(got.Items[0].Done) != 2 {
		t.Fatalf("older change won: %+v", got.Items[0])
	}
	// a newer one does; an empty date clears it
	b := body([]string{"refs"}, ms(1))
	b["deadline"] = ""
	do(t, "PUT", "/api/me/doc-checklists/prog-sch-chevening", u, b)
	if got := get(t, u); strings.Join(got.Items[0].Done, ",") != "refs" || got.Items[0].Deadline != "" {
		t.Fatalf("newer change lost: %+v", got.Items[0])
	}
	if w := do(t, "DELETE", "/api/me/doc-checklists/prog-sch-chevening", u, nil); w.Code != 200 {
		t.Fatalf("delete: %d", w.Code)
	}
	if w := do(t, "DELETE", "/api/me/doc-checklists/prog-sch-chevening", u, nil); w.Code != 200 {
		t.Fatalf("delete is idempotent: %d", w.Code)
	}
	if got := get(t, u); len(got.Items) != 1 || len(got.Items[0].Done) != 0 || got.Items[0].Deadline != "" {
		t.Fatalf("another device must see a clear after DELETE: %+v", got)
	}
	if w := do(t, "PUT", "/api/me/doc-checklists/prog-sch-chevening", u, b); w.Code != 200 || !strings.Contains(w.Body.String(), `"applied":false`) {
		t.Fatalf("stale device write after DELETE: %d %s", w.Code, w.Body)
	}
}

func TestChecklistsAreOwnAndValidated(t *testing.T) {
	a, b := newUser(t), newUser(t)
	if w := do(t, "PUT", "/api/me/doc-checklists/opp-x1", 0, body(nil, ms(1))); w.Code != 401 {
		t.Fatalf("anonymous: %d", w.Code)
	}
	if w := do(t, "GET", "/api/me/doc-checklists", 0, nil); w.Code != 401 {
		t.Fatalf("anonymous list: %d", w.Code)
	}
	do(t, "PUT", "/api/me/doc-checklists/opp-x1", a, body([]string{"t1"}, ms(1)))
	if got := get(t, b); len(got.Items) != 0 {
		t.Fatalf("another student's list leaked: %+v", got)
	}
	do(t, "DELETE", "/api/me/doc-checklists/opp-x1", b, nil) // does nothing to a's row
	if n := count(t, `select count(*) from doc_checklists where user_id = $1`, a); n != 1 {
		t.Fatalf("a's row: %d", n)
	}
	tooMany := make([]string, MaxItems+1)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("i%d", i)
	}
	for name, c := range map[string]struct {
		path string
		body any
	}{
		"bad key":       {"/api/me/doc-checklists/evil", body(nil, ms(1))},
		"bad key chars": {"/api/me/doc-checklists/opp-a%20b", body(nil, ms(1))},
		"bad item":      {"/api/me/doc-checklists/opp-x2", body([]string{"a b"}, ms(1))},
		"too many":      {"/api/me/doc-checklists/opp-x2", body(tooMany, ms(1))},
		"bad date":      {"/api/me/doc-checklists/opp-x2", map[string]any{"title": map[string]string{"kk": "A"}, "done": []string{}, "total": 1, "deadline": "2026-13-40", "at": ms(1)}},
		"no title":      {"/api/me/doc-checklists/opp-x2", map[string]any{"done": []string{}, "at": ms(1)}},
		"future clock":  {"/api/me/doc-checklists/opp-x2", body(nil, Now().Add(72*time.Hour).UnixMilli())},
		"no clock":      {"/api/me/doc-checklists/opp-x2", body(nil, 0)},
		"bad total":     {"/api/me/doc-checklists/opp-x2", map[string]any{"title": map[string]string{"kk": "A"}, "done": []string{}, "total": 99, "at": ms(1)}},
	} {
		if w := do(t, "PUT", c.path, a, c.body); w.Code != 400 {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	if n := count(t, `select count(*) from doc_checklists where user_id = $1`, a); n != 1 {
		t.Fatalf("an invalid list was stored: %d", n)
	}
}

func TestChecklistCap(t *testing.T) {
	u := newUser(t)
	for i := 0; i < MaxLists; i++ {
		if w := do(t, "PUT", fmt.Sprintf("/api/me/doc-checklists/opp-c%d", i), u, body(nil, ms(1))); w.Code != 200 {
			t.Fatalf("put %d: %d", i, w.Code)
		}
	}
	if w := do(t, "PUT", "/api/me/doc-checklists/opp-over", u, body(nil, ms(1))); w.Code != 400 || !strings.Contains(w.Body.String(), "too_many") {
		t.Fatalf("over the cap: %d %s", w.Code, w.Body)
	}
	// an existing list can still change
	if w := do(t, "PUT", "/api/me/doc-checklists/opp-c0", u, body([]string{"x"}, ms(0))); w.Code != 200 {
		t.Fatalf("existing at the cap: %d", w.Code)
	}
}

func putCheck(t *testing.T, u int64, key string, done []string, at int64, wantStatus int, wantResult string) {
	t.Helper()
	b := body(done, at)
	b["deadline"] = ""
	w := do(t, "PUT", "/api/me/doc-checklists/"+key, u, b)
	if w.Code != wantStatus || !strings.Contains(w.Body.String(), wantResult) {
		t.Fatalf("put %s: %d %s, want %d %s", key, w.Code, w.Body, wantStatus, wantResult)
	}
}

func TestChecklistsFollowSecondDeviceAfterHundredClears(t *testing.T) {
	u := newUser(t)
	first, cleared, next := ms(3), ms(2), ms(1)
	for i := 0; i < 100; i++ {
		putCheck(t, u, fmt.Sprintf("opp-list-%03d", i), []string{"id"}, first, 200, `"applied":true`)
	}
	// Device B has the old full snapshot while A clears its working copy.
	old := get(t, u).Items
	if len(old) != 100 {
		t.Fatalf("device B saw %d started lists", len(old))
	}
	putCheck(t, u, "opp-next", []string{"id"}, next, 400, "too_many")
	for _, c := range old {
		putCheck(t, u, c.Key, nil, cleared, 200, `"applied":true`)
	}
	putCheck(t, u, "opp-next", []string{"id"}, next, 200, `"applied":true`)
	// A delayed request from B has both an old version and a version tied with a clear.
	putCheck(t, u, old[0].Key, old[0].Done, old[0].At, 200, `"applied":false`)
	putCheck(t, u, old[1].Key, old[1].Done, cleared, 200, `"applied":false`)
	var active []string
	for _, c := range get(t, u).Items {
		if len(c.Done) != 0 || c.Deadline != "" {
			active = append(active, c.Key)
		}
	}
	if len(active) != 1 || active[0] != "opp-next" {
		t.Fatalf("device B should see only the 101st list: %v", active)
	}
	// An explicit later edit to a previously cleared key can restart it.
	putCheck(t, u, old[0].Key, []string{"cv"}, next, 200, `"applied":true`)
}

func TestChecklistCompactionStillRejectsStaleDeviceWrites(t *testing.T) {
	u, other := newUser(t), newUser(t)
	start, cleared, later := ms(4), ms(3), ms(2)
	putCheck(t, u, "opp-expired", []string{"id"}, start, 200, `"applied":true`)
	putCheck(t, u, "opp-expired", nil, cleared, 200, `"applied":true`)
	for i := 0; i < maxTombstones; i++ {
		putCheck(t, u, fmt.Sprintf("opp-clear-%03d", i), nil, later, 200, `"applied":true`)
	}
	got := get(t, u)
	if len(got.Items) != maxTombstones || got.PrunedThrough != cleared {
		t.Fatalf("unexpected marker retention: %d rows, cutoff %d", len(got.Items), got.PrunedThrough)
	}
	for _, c := range got.Items {
		if c.Key == "opp-expired" {
			t.Fatal("the oldest clear was not compacted")
		}
	}
	putCheck(t, u, "opp-expired", []string{"id"}, start, 409, "stale")
	putCheck(t, u, "opp-expired", []string{"id"}, cleared, 409, "stale")
	putCheck(t, other, "opp-expired", []string{"id"}, start, 200, `"applied":true`)
	if got := get(t, other); got.PrunedThrough != 0 {
		t.Fatalf("another account got the cutoff: %+v", got)
	}
	putCheck(t, u, "opp-expired", []string{"new-id"}, later, 200, `"applied":true`)
}

func TestChecklistImportCreatesOnlyAbsentKeys(t *testing.T) {
	u := newUser(t)
	accountAt, unownedAt := ms(2), ms(1)
	putCheck(t, u, "opp-active", []string{"account"}, accountAt, 200, `"applied":true`)
	putCheck(t, u, "opp-cleared", nil, accountAt, 200, `"applied":true`)
	for _, key := range []string{"opp-active", "opp-cleared", "opp-new"} {
		w := do(t, "PUT", "/api/me/doc-checklists/"+key, u, body([]string{"guest"}, unownedAt), [2]string{"If-None-Match", "*"})
		switch key {
		case "opp-new":
			if w.Code != 200 || !strings.Contains(w.Body.String(), `"applied":true`) {
				t.Fatalf("copy new key: %d %s", w.Code, w.Body)
			}
		default:
			if w.Code != 412 || !strings.Contains(w.Body.String(), "already_exists") {
				t.Fatalf("copy existing key: %d %s", w.Code, w.Body)
			}
		}
	}
	got := get(t, u)
	if len(got.Items) != 3 || strings.Join(got.Items[0].Done, ",") != "account" || len(got.Items[1].Done) != 0 ||
		strings.Join(got.Items[2].Done, ",") != "guest" {
		t.Fatalf("copy changed an existing key: %+v", got)
	}
}
