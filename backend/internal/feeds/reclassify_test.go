package feeds

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

// call runs one admin feeds request as uid (0 = signed out); raw is the body as sent.
func call(t *testing.T, method, path string, uid int64, raw string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, bytes.NewReader([]byte(raw)))
	r.Header.Set("Origin", "https://studenthub-plus-kz.vercel.app")
	r.Header.Set("Content-Type", "application/json")
	if uid != 0 {
		ver := q1[int](t, `select session_version from users where id = $1`, uid)
		tok, err := auth.Sign(auth.Claims{UserID: uid, Version: ver, Exp: time.Now().Add(time.Hour).Unix()})
		if err != nil {
			t.Fatal(err)
		}
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: tok})
	}
	m := http.NewServeMux()
	Routes(httpx.Router(m))
	w := httptest.NewRecorder()
	m.ServeHTTP(w, r)
	return w
}

// an item stored the way the collector stored it before the classifier existed (category as the AI said)
func storedItem(t *testing.T, n int, status, category, titleKK string) (int64, int64) {
	t.Helper()
	var item, sub int64
	err := db.Tx(ctxb(), func(tx pgx.Tx) error {
		pid, _, err := InsertPost(ctxb(), tx, Post{SourceID: "src-cls", ExternalID: fmt.Sprint(n), URL: fmt.Sprintf("https://t.me/cls_chan/%d", n), Text: titleKK}, "processed", "")
		if err != nil {
			return err
		}
		r := Result{IsRelevant: true, Category: category, TitleKK: titleKK, TitleRU: titleKK, Funding: "unknown", Deadline: "2099-12-01",
			SourceURL: fmt.Sprintf("https://t.me/cls_chan/%d", n), Confidence: 0.9}
		item, err = InsertItem(ctxb(), tx, NewItem{PostID: pid, Source: Source{ID: "src-cls", Name: "Cls", Trust: "high"}, Result: r, Status: status})
		if err != nil {
			return err
		}
		var s *int64
		if err := tx.QueryRow(ctxb(), `select submission_id from feed_items where id = $1`, item).Scan(&s); err != nil {
			return err
		}
		if s != nil {
			sub = *s
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return item, sub
}

func TestReclassifyAndModeratorCategory(t *testing.T) {
	testdb.Need(t)
	t.Setenv("FEATURE_FEEDS", "true")
	t.Setenv("SESSION_SECRET", strings.Repeat("f", 48))
	t.Setenv("RATE_WRITE_PER_MIN", "1000")
	exec(t, `insert into feed_sources (id, kind, handle, name) values ('src-cls', 'tg_public', 'cls_chan', 'Cls') on conflict do nothing`)
	t.Cleanup(func() { exec(t, `delete from feed_sources where id = 'src-cls'`) })
	admin := q1[int64](t, `insert into users (telegram_id, name, role, consent_at) values (99101, 'Cls admin', 'admin', now()) returning id`)
	mod := q1[int64](t, `insert into users (telegram_id, name, role, consent_at) values (99102, 'Cls moderator', 'student', now()) returning id`)
	exec(t, `insert into admin_grants (user_id, scope, granted_by, reason) values ($1, 'moderator', $2, 'feeds test')`, mod, admin)
	student := q1[int64](t, `insert into users (telegram_id, name, role, consent_at) values (99103, 'Cls student', 'student', now()) returning id`)

	vibe, _ := storedItem(t, 1, StatusPublished, "grant", "Vibe-a-thon онлайн хакатоны")
	cup, cupSub := storedItem(t, 2, StatusPending, "grant", "IVL Cup 2026 кейс-чемпионаты")
	google, _ := storedItem(t, 3, StatusPublished, "internship", "Google-дің 2027 жылғы тағылымдамасы")
	edtech, _ := storedItem(t, 4, StatusPublished, "internship", "EdTech hackathon")
	if cupSub == 0 {
		t.Fatal("the pending item has no queue submission")
	}

	// a moderator corrects one published item by hand: the backfill must keep that choice
	path := fmt.Sprintf("/api/admin/feeds/items/%d/category", edtech)
	for _, c := range []struct {
		uid  int64
		body string
		code int
	}{
		{0, `{"category":"conference"}`, 401},
		{student, `{"category":"conference"}`, 403},
		{mod, `{"category":"party"}`, 400},
		{mod, `{"category":123}`, 400},
		{mod, `{"category":"conf` + "\x00" + `"}`, 400},
		{mod, `not json`, 400},
		{mod, `{"category":"` + strings.Repeat("x", 5000) + `"}`, 400},
	} {
		if w := call(t, "POST", path, c.uid, c.body); w.Code != c.code {
			t.Errorf("uid %d body %.40q: %d %s", c.uid, c.body, w.Code, w.Body)
		}
	}
	if w := call(t, "POST", "/api/admin/feeds/items/abc/category", mod, `{"category":"conference"}`); w.Code != 400 {
		t.Errorf("bad id: %d", w.Code)
	}
	if w := call(t, "POST", "/api/admin/feeds/items/999999999/category", mod, `{"category":"conference"}`); w.Code != 404 {
		t.Errorf("missing item: %d", w.Code)
	}
	// only published items: a pending one is edited in the moderation queue
	if w := call(t, "POST", fmt.Sprintf("/api/admin/feeds/items/%d/category", cup), mod, `{"category":"conference"}`); w.Code != 404 {
		t.Errorf("pending item: %d", w.Code)
	}
	if w := call(t, "POST", path, mod, `{"category":"conference"}`); w.Code != 200 {
		t.Fatalf("set category: %d %s", w.Code, w.Body)
	}
	if got := q1[string](t, `select category || ':' || (data->>'category') || ':' || (data->>'category_by') from feed_items where id = $1`, edtech); got != "conference:conference:moderator" {
		t.Errorf("after the moderator: %s", got)
	}
	if n := q1[int](t, `select count(*)::int from audit_log where action = 'feed_category' and actor_id = $1`, mod); n != 1 {
		t.Errorf("audit rows %d", n)
	}

	// the backfill: admin only
	if w := call(t, "POST", "/api/admin/feeds/reclassify", 0, ``); w.Code != 401 {
		t.Errorf("signed out: %d", w.Code)
	}
	if w := call(t, "POST", "/api/admin/feeds/reclassify", mod, ``); w.Code != 403 {
		t.Errorf("moderator: %d", w.Code)
	}
	w := call(t, "POST", "/api/admin/feeds/reclassify", admin, ``)
	if w.Code != 200 {
		t.Fatalf("reclassify: %d %s", w.Code, w.Body)
	}
	var res ReclassifyResult
	_ = json.Unmarshal(w.Body.Bytes(), &res)
	if res.Changed != 2 || res.To["hackathon"] != 1 || res.To["competition"] != 1 || res.Checked < 3 {
		t.Fatalf("result %+v", res)
	}
	for id, want := range map[int64]string{vibe: "hackathon", cup: "competition", google: "internship", edtech: "conference"} {
		if got := q1[string](t, `select category || ':' || (data->>'category') from feed_items where id = $1`, id); got != want+":"+want {
			t.Errorf("item %d: %s, want %s", id, got, want)
		}
	}
	// the pending item's queue payload follows, so approving it keeps the new category
	if got := q1[string](t, `select payload->>'category' from submissions where id = $1`, cupSub); got != "competition" {
		t.Errorf("queue payload %s", got)
	}
	// /api/content: the hackathon now sits in Events › Hackathons (subtype), the internship stays put
	recs, err := Published(ctxb())
	if err != nil {
		t.Fatal(err)
	}
	subtypes := map[string]string{}
	for _, rec := range recs {
		raw, _ := json.Marshal(rec)
		var o struct {
			ID      string `json:"id"`
			Subtype string `json:"subtype"`
		}
		_ = json.Unmarshal(raw, &o)
		subtypes[o.ID] = o.Subtype
	}
	if subtypes[IDPrefix+itoa(vibe)] != "hackathon" || subtypes[IDPrefix+itoa(google)] != "" {
		t.Errorf("subtypes %v", subtypes)
	}
	// running it again changes nothing
	w = call(t, "POST", "/api/admin/feeds/reclassify", admin, ``)
	_ = json.Unmarshal(w.Body.Bytes(), &res)
	if w.Code != 200 || res.Changed != 0 {
		t.Errorf("second run %d %+v", w.Code, res)
	}
	// switched off: both routes are gone
	t.Setenv("FEATURE_FEEDS", "false")
	if w := call(t, "POST", path, mod, `{"category":"hackathon"}`); w.Code != 404 {
		t.Errorf("feature off: %d", w.Code)
	}
}
