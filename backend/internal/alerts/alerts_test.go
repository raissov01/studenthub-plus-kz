package alerts

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/content"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

func TestMain(m *testing.M) {
	os.Setenv("SESSION_SECRET", strings.Repeat("a", 48))
	os.Setenv("RATE_WRITE_PER_MIN", "10000")
	os.Setenv("FEATURE_ALERTS", "")
	os.Exit(testdb.Main(m, "alerts"))
}

func ctx() context.Context { return context.Background() }

// the real notify path, kept before any test swaps Notify
var realNotify = Notify

// ---------- matching (no database) ----------

func item(kind, id string, rec string) Item {
	var m map[string]any
	if err := json.Unmarshal([]byte(rec), &m); err != nil {
		panic(err)
	}
	m["id"] = id
	return Item{Kind: kind, ID: id, Rec: m}
}

var (
	jobPy = item("jobs", "j1", `{"title":{"kk":"Python әзірлеуші","ru":"Python-разработчик"},"org":{"kk":"Kaspi","ru":"Kaspi"},
		"desc":{"kk":"","ru":"Кешкі ауысым"},"city":"astana","pay":2500,"per":"hour","tags":["noexp","evening"],"deadline":"2026-11-20"}`)
	jobFull = item("jobs", "j2", `{"subtype":"fulltime","title":{"kk":"Бухгалтер","ru":"Бухгалтер"},"org":{"kk":"","ru":""},
		"desc":{"kk":"","ru":""},"city":"almaty","pay":0,"tags":["remote"]}`)
	oppGrant = item("opportunities", "o1", `{"type":"grant","subtype":"scholarship","funded":true,"title":{"kk":"Болашақ гранты","ru":"Грант Болашак"},
		"org":{"kk":"","ru":""},"desc":{"kk":"","ru":""},"city":"remote","req":{"skills":[]},"deadline":"2026-12-31"}`)
	oppIntern = item("opportunities", "o2", `{"type":"company","funded":false,"title":{"kk":"Python тағылымдама","ru":"Стажировка Python"},
		"org":{"kk":"","ru":""},"desc":{"kk":"","ru":""},"city":"astana","req":{"skills":["python"]}}`)
)

func TestMatches(t *testing.T) {
	today := "2026-11-14"
	cases := []struct {
		name string
		s    Search
		it   Item
		want bool
	}{
		{"empty search matches all", Search{}, oppIntern, true},
		{"query words any language, case-insensitive", Search{Query: "PYTHON kaspi"}, jobPy, true},
		{"query word missing", Search{Query: "python java"}, jobPy, false},
		{"query in description", Search{Query: "кешкі"}, jobPy, true},
		{"scope jobs rejects opportunity", Search{Query: "python", Scope: "jobs"}, oppIntern, false},
		{"scope opps rejects job", Search{Scope: "opps"}, jobPy, false},
		{"job category defaults to parttime", Search{Filters: Filters{Category: "parttime"}}, jobPy, true},
		{"job category fulltime", Search{Filters: Filters{Category: "parttime"}}, jobFull, false},
		{"opp type", Search{Filters: Filters{Category: "grant"}}, oppGrant, true},
		{"opp subtype", Search{Filters: Filters{Category: "scholarship"}}, oppGrant, true},
		{"opp category miss", Search{Filters: Filters{Category: "mobility"}}, oppGrant, false},
		{"city", Search{Filters: Filters{City: "astana"}}, jobPy, true},
		{"city miss", Search{Filters: Filters{City: "almaty"}}, jobPy, false},
		{"paid job", Search{Filters: Filters{Pay: "paid"}}, jobPy, true},
		{"unpaid job", Search{Filters: Filters{Pay: "unpaid"}}, jobFull, true},
		{"funded opp is paid", Search{Filters: Filters{Pay: "paid"}}, oppGrant, true},
		{"unfunded opp is unpaid", Search{Filters: Filters{Pay: "paid"}}, oppIntern, false},
		{"no experience job", Search{Filters: Filters{NoExp: true}}, jobPy, true},
		{"no experience job miss", Search{Filters: Filters{NoExp: true}}, jobFull, false},
		{"no experience opp asks skills", Search{Filters: Filters{NoExp: true}}, oppIntern, false},
		{"evening tag", Search{Filters: Filters{Tags: []string{"evening"}}}, jobPy, true},
		{"evening + remote needs both", Search{Filters: Filters{Tags: []string{"evening", "remote"}}}, jobPy, false},
		{"remote opp by city", Search{Filters: Filters{Tags: []string{"remote"}}}, oppGrant, true},
		{"evening never an opp", Search{Filters: Filters{Tags: []string{"evening"}}}, oppGrant, false},
		{"deadline window in", Search{Filters: Filters{DeadlineDays: 7}}, jobPy, true},
		{"deadline window out", Search{Filters: Filters{DeadlineDays: 5}}, jobPy, false},
		{"deadline window needs a deadline", Search{Filters: Filters{DeadlineDays: 30}}, oppIntern, false},
	}
	for _, c := range cases {
		if got := Matches(c.s, c.it, today); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

func TestValid(t *testing.T) {
	ok := []Search{{}, {Query: "  python   dev ", Scope: "jobs"}, {Filters: Filters{Category: "youthpractice", City: "remote", Pay: "unpaid", DeadlineDays: 365, Tags: []string{"evening", "remote"}}}}
	for _, s := range ok {
		if !s.valid() {
			t.Errorf("valid rejected: %+v", s)
		}
	}
	if s := (Search{Query: "  a   b "}); !s.valid() || s.Query != "a b" || s.Scope != "all" {
		t.Errorf("not normalised: %+v", s)
	}
	bad := []Search{{Scope: "events"}, {Query: strings.Repeat("я", 101)}, {Query: "a\x00b"}, {Filters: Filters{Category: "pizza"}},
		{Filters: Filters{City: "paris"}}, {Filters: Filters{Pay: "free"}}, {Filters: Filters{DeadlineDays: -1}}, {Filters: Filters{DeadlineDays: 366}},
		{Filters: Filters{Tags: []string{"night"}}}, {Filters: Filters{Tags: []string{"remote", "remote"}}}}
	for _, s := range bad {
		if s.valid() {
			t.Errorf("invalid accepted: %+v", s)
		}
	}
}

func TestDigestText(t *testing.T) {
	list := []due{}
	for i := 0; i < 7; i++ {
		list = append(list, due{searchID: 4, name: "Python", item: jobPy})
	}
	kk := digestText("kk", list)
	if !strings.HasPrefix(kk, "«Python» сақталған іздеуіңізге жаңа сәйкестік: 7") || !strings.Contains(kk, "• Python әзірлеуші") || !strings.HasSuffix(kk, "…және тағы 2") {
		t.Fatalf("kk: %q", kk)
	}
	if ru := digestText("ru", list[:1]); ru != "По сохранённому поиску «Python» новых совпадений: 1\n• Python-разработчик" {
		t.Fatalf("ru: %q", ru)
	}
	if l := digestLink(list); l != "/alerts?id=4" {
		t.Fatal(l)
	}
	list[1].searchID = 5
	if l := digestLink(list); l != "/alerts" || !strings.HasPrefix(digestText("kk", list), "Сақталған іздеулеріңізге") {
		t.Fatal(l)
	}
}

// ---------- HTTP ----------

var seq atomic.Int64

func newUser(t *testing.T) int64 {
	t.Helper()
	testdb.Need(t)
	var id int64
	err := db.Tx(ctx(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx(), `insert into users (telegram_id, name, consent_at, role, lang) values ($1, 'Тест', now(), 'student', 'kk') returning id`,
			770000+seq.Add(1)).Scan(&id)
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if err := db.Tx(ctx(), func(tx pgx.Tx) error { _, err := tx.Exec(ctx(), sql, args...); return err }); err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := db.Tx(ctx(), func(tx pgx.Tx) error { return tx.QueryRow(ctx(), sql, args...).Scan(&n) }); err != nil {
		t.Fatal(err)
	}
	return n
}

type resp struct{ *httptest.ResponseRecorder }

func (r resp) json(t *testing.T) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(r.Body.Bytes(), &m); err != nil {
		t.Fatalf("json: %v %s", err, r.Body)
	}
	return m
}

func (r resp) code() string {
	var m struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(r.Body.Bytes(), &m)
	return m.Error.Code
}

func raw(t *testing.T, method, path string, uid int64, body []byte) resp {
	t.Helper()
	r := httptest.NewRequest(method, path, bytes.NewReader(body))
	r.Header.Set("Origin", "https://studenthub-plus-kz.vercel.app")
	r.Header.Set("Content-Type", "application/json")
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
	return resp{w}
}

func do(t *testing.T, method, path string, uid int64, body any) resp {
	t.Helper()
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	return raw(t, method, path, uid, b)
}

func TestSavedSearchCRUD(t *testing.T) {
	u, other := newUser(t), newUser(t)
	if w := do(t, "GET", "/api/me/saved-searches", 0, nil); w.Code != 401 {
		t.Fatalf("anonymous list: %d", w.Code)
	}
	if w := do(t, "POST", "/api/me/saved-searches", 0, map[string]any{"query": "x"}); w.Code != 401 {
		t.Fatalf("anonymous create: %d", w.Code)
	}
	w := do(t, "POST", "/api/me/saved-searches", u, map[string]any{"name": "  Кешкі   жұмыс ", "query": "python", "scope": "jobs",
		"filters": map[string]any{"city": "astana", "tags": []string{"evening"}, "noExp": true}})
	if w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	it := w.json(t)["item"].(map[string]any)
	id := int64(it["id"].(float64))
	if it["name"] != "Кешкі жұмыс" || it["alerts"] != true || it["scope"] != "jobs" {
		t.Fatalf("item: %v", it)
	}
	// asking for alerts is the opt-in to the «new opportunities» messages, which are off by default
	if n := count(t, `select count(*) from notify_prefs where user_id = $1 and digest`, u); n != 1 {
		t.Fatalf("digest not switched on by an alert: %d", n)
	}
	// name falls back to the query
	w = do(t, "POST", "/api/me/saved-searches", u, map[string]any{"query": "грант", "scope": "opps"})
	if w.Code != 201 || w.json(t)["item"].(map[string]any)["name"] != "грант" {
		t.Fatalf("default name: %d %s", w.Code, w.Body)
	}
	// the same search twice
	w = do(t, "POST", "/api/me/saved-searches", u, map[string]any{"query": "грант", "scope": "opps", "name": "басқа"})
	if w.Code != 409 || w.code() != "duplicate" {
		t.Fatalf("duplicate: %d %s", w.Code, w.Body)
	}
	// only own rows
	w = do(t, "GET", "/api/me/saved-searches", other, nil)
	if w.Code != 200 || len(w.json(t)["items"].([]any)) != 0 {
		t.Fatalf("other list: %s", w.Body)
	}
	w = do(t, "GET", "/api/me/saved-searches", u, nil)
	if w.Code != 200 || len(w.json(t)["items"].([]any)) != 2 || w.json(t)["max"].(float64) != 10 {
		t.Fatalf("own list: %s", w.Body)
	}
	path := fmt.Sprintf("/api/me/saved-searches/%d", id)
	if w := do(t, "PATCH", path, other, map[string]any{"alerts": false}); w.Code != 404 {
		t.Fatalf("other patch: %d", w.Code)
	}
	if w := do(t, "DELETE", path, other, nil); w.Code != 404 {
		t.Fatalf("other delete: %d", w.Code)
	}
	if w := do(t, "PATCH", path, u, map[string]any{"alerts": false}); w.Code != 200 || w.json(t)["item"].(map[string]any)["alerts"] != false {
		t.Fatalf("patch: %d %s", w.Code, w.Body)
	}
	if w := do(t, "PATCH", path, u, map[string]any{}); w.Code != 400 {
		t.Fatalf("empty patch: %d", w.Code)
	}
	if w := do(t, "PATCH", path, u, map[string]any{"name": ""}); w.Code != 400 {
		t.Fatalf("empty name: %d", w.Code)
	}
	if w := do(t, "PATCH", "/api/me/saved-searches/abc", u, map[string]any{"alerts": true}); w.Code != 404 {
		t.Fatalf("bad id: %d", w.Code)
	}
	if w := do(t, "DELETE", path, u, nil); w.Code != 200 {
		t.Fatalf("delete: %d", w.Code)
	}
	if w := do(t, "DELETE", path, u, nil); w.Code != 404 {
		t.Fatalf("delete again: %d", w.Code)
	}
}

func TestSavedSearchBadInput(t *testing.T) {
	u := newUser(t)
	for name, body := range map[string]string{
		"bad json":       `{"query":`,
		"wrong type":     `{"query": 5}`,
		"scope type":     `{"scope": ["jobs"]}`,
		"bad scope":      `{"scope": "events"}`,
		"nul escaped":    `{"query": "a\u0000b"}`,
		"huge query":     `{"query": "` + strings.Repeat("x", 101) + `"}`,
		"huge body":      `{"query": "` + strings.Repeat("x", 5000) + `"}`,
		"bad city":       `{"filters": {"city": "london"}}`,
		"bad tag":        `{"filters": {"tags": ["night"]}}`,
		"deadline type":  `{"filters": {"deadlineDays": "7"}}`,
		"deadline range": `{"filters": {"deadlineDays": 1000}}`,
		"long name":      `{"name": "` + strings.Repeat("n", 81) + `"}`,
		"filters array":  `{"filters": []}`,
	} {
		w := raw(t, "POST", "/api/me/saved-searches", u, []byte(body))
		if w.Code != 400 {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	if n := count(t, `select count(*) from saved_searches where user_id = $1`, u); n != 0 {
		t.Fatalf("stored %d", n)
	}
}

func TestSavedSearchCap(t *testing.T) {
	u := newUser(t)
	for i := 0; i < MaxPerUser; i++ {
		if w := do(t, "POST", "/api/me/saved-searches", u, map[string]any{"query": fmt.Sprintf("q%d", i)}); w.Code != 201 {
			t.Fatalf("create %d: %d %s", i, w.Code, w.Body)
		}
	}
	w := do(t, "POST", "/api/me/saved-searches", u, map[string]any{"query": "eleventh"})
	if w.Code != 409 || w.code() != "limit_reached" {
		t.Fatalf("cap: %d %s", w.Code, w.Body)
	}
	// parallel saves cannot pass the cap together
	exec(t, `delete from saved_searches where user_id = $1 and query in ('q0', 'q1')`, u)
	var wg sync.WaitGroup
	var created atomic.Int64
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if do(t, "POST", "/api/me/saved-searches", u, map[string]any{"query": fmt.Sprintf("p%d", i)}).Code == 201 {
				created.Add(1)
			}
		}()
	}
	wg.Wait()
	if created.Load() != 2 || count(t, `select count(*) from saved_searches where user_id = $1`, u) != MaxPerUser {
		t.Fatalf("parallel: created %d", created.Load())
	}
}

func TestSwitchedOff(t *testing.T) {
	u := newUser(t)
	t.Setenv("FEATURE_ALERTS", "off")
	if w := do(t, "GET", "/api/me/saved-searches", u, nil); w.Code != 404 {
		t.Fatalf("off: %d", w.Code)
	}
}

// ---------- the daily run ----------

type sent struct {
	user            int64
	key, link, text string
}

func runWith(t *testing.T, now time.Time, items []Item) []sent {
	t.Helper()
	var opps, jobs []content.Record
	for _, it := range items {
		b, _ := json.Marshal(it.Rec)
		if it.Kind == "jobs" {
			jobs = append(jobs, content.RawRecord(b, ""))
		} else {
			opps = append(opps, content.RawRecord(b, ""))
		}
	}
	Source = func(context.Context, time.Time) content.Content {
		return content.Content{Opportunities: opps, Jobs: jobs}
	}
	var got []sent
	Notify = func(_ context.Context, user int64, key, link, text string) error {
		got = append(got, sent{user, key, link, text})
		return nil
	}
	if err := db.Tx(ctx(), func(tx pgx.Tx) error { _, err := Run(ctx(), tx, now); return err }); err != nil {
		t.Fatal(err)
	}
	return got
}

func mine(list []sent, u int64) []sent {
	var out []sent
	for _, s := range list {
		if s.user == u {
			out = append(out, s)
		}
	}
	return out
}

func TestRunDigestDedup(t *testing.T) {
	testdb.Need(t)
	exec(t, `truncate content_first_seen, saved_search_hits, saved_search_digests`)
	day1 := time.Date(2026, 11, 14, 4, 0, 0, 0, time.UTC) // 09:00 Almaty
	u, quiet, gone := newUser(t), newUser(t), newUser(t)
	exec(t, `update users set lang = 'ru' where id = $1`, u)
	before := day1.Add(-48 * time.Hour)
	var py, gr int64
	_ = db.Tx(ctx(), func(tx pgx.Tx) error {
		_ = tx.QueryRow(ctx(), `insert into saved_searches (user_id, name, query, scope, created_at) values ($1, 'Python', 'python', 'all', $2) returning id`, u, before).Scan(&py)
		return tx.QueryRow(ctx(), `insert into saved_searches (user_id, name, query, scope, filters, created_at) values ($1, 'Гранттар', '', 'opps', '{"category":"grant"}', $2) returning id`, u, before).Scan(&gr)
	})
	exec(t, `insert into saved_searches (user_id, name, query, alerts, created_at) values ($1, 'off', 'python', false, $2)`, quiet, before)
	exec(t, `insert into saved_searches (user_id, name, query, created_at) values ($1, 'gone', 'python', $2)`, gone, before)
	exec(t, `update users set deleted_at = now() where id = $1`, gone)

	// the first run ever learns the existing items: nothing is new
	if got := runWith(t, before.Add(time.Hour), []Item{jobPy}); len(got) != 0 {
		t.Fatalf("bootstrap sent %v", got)
	}
	// a new Python internship appears: one digest, deep link to that search, Russian
	got := mine(runWith(t, day1, []Item{jobPy, oppIntern}), u)
	if len(got) != 1 || got[0].link != fmt.Sprintf("/alerts?id=%d", py) || got[0].key != fmt.Sprintf("alerts:%d:2026-11-14", u) ||
		got[0].text != "По сохранённому поиску «Python» новых совпадений: 1\n• Стажировка Python" {
		t.Fatalf("day 1: %+v", got)
	}
	if n := count(t, `select count(*) from saved_search_hits where user_id = $1`, u); n != 1 {
		t.Fatalf("hits %d", n)
	}
	if n := count(t, `select count(*) from saved_searches where id = $1 and last_alert_at is not null`, py); n != 1 {
		t.Fatal("last_alert_at not set")
	}
	// same day, another new match: no second digest today, and the item is not consumed
	if got := mine(runWith(t, day1.Add(6*time.Hour), []Item{jobPy, oppIntern, oppGrant}), u); len(got) != 0 {
		t.Fatalf("second digest the same day: %+v", got)
	}
	// next day: only the grant (the internship already alerted once); it matches a different search than yesterday
	got = mine(runWith(t, day1.Add(24*time.Hour), []Item{jobPy, oppIntern, oppGrant}), u)
	if len(got) != 1 || got[0].link != fmt.Sprintf("/alerts?id=%d", gr) || !strings.Contains(got[0].text, "Грант Болашак") || strings.Contains(got[0].text, "Стажировка") {
		t.Fatalf("day 2: %+v", got)
	}
	// day 3: nothing new, nothing sent
	if got := mine(runWith(t, day1.Add(48*time.Hour), []Item{jobPy, oppIntern, oppGrant}), u); len(got) != 0 {
		t.Fatalf("day 3: %+v", got)
	}
	// an item matching two searches alerts once, under the list link
	both := item("opportunities", "o9", `{"type":"grant","funded":true,"title":{"kk":"Python гранты","ru":"Python грант"},"org":{"kk":"","ru":""},"desc":{"kk":"","ru":""},"city":"astana","req":{}}`)
	got = mine(runWith(t, day1.Add(72*time.Hour), []Item{jobPy, oppIntern, oppGrant, both}), u)
	if len(got) != 1 || got[0].link != fmt.Sprintf("/alerts?id=%d", py) || strings.Count(got[0].text, "•") != 1 {
		t.Fatalf("two searches: %+v", got)
	}
	// alerts off and deleted accounts never get one
	if n := count(t, `select count(*) from saved_search_digests where user_id = any($1)`, []int64{quiet, gone}); n != 0 {
		t.Fatalf("muted/deleted got %d digests", n)
	}
	// an item older than the search does not count
	late := newUser(t)
	exec(t, `insert into saved_searches (user_id, name, query, created_at) values ($1, 'late', 'python', $2)`, late, day1.Add(95*time.Hour))
	if got := mine(runWith(t, day1.Add(96*time.Hour), []Item{jobPy, oppIntern, both}), late); len(got) != 0 {
		t.Fatalf("old items alerted to a new search: %+v", got)
	}
}

func TestRunThroughNotify(t *testing.T) {
	testdb.Need(t)
	exec(t, `truncate content_first_seen, saved_search_hits, saved_search_digests`)
	u := newUser(t)
	now := time.Now()
	var id int64
	_ = db.Tx(ctx(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx(), `insert into saved_searches (user_id, name, query, created_at) values ($1, 'Python', 'python', $2) returning id`, u, now.Add(-time.Hour)).Scan(&id)
	})
	runWith(t, now.Add(-30*time.Minute), []Item{jobPy}) // bootstrap
	var opps []content.Record
	b, _ := json.Marshal(oppIntern.Rec)
	opps = append(opps, content.RawRecord(b, ""))
	b, _ = json.Marshal(jobPy.Rec)
	Source = func(context.Context, time.Time) content.Content {
		return content.Content{Opportunities: opps, Jobs: []content.Record{content.RawRecord(b, "")}}
	}
	Notify = realNotify
	if err := db.Tx(ctx(), func(tx pgx.Tx) error { _, err := Run(ctx(), tx, now); return err }); err != nil {
		t.Fatal(err)
	}
	if n := count(t, `select count(*) from notify_outbox where user_id = $1 and category = 'digest' and kind = 'digest'`, u); n != 1 {
		t.Fatalf("outbox rows %d", n)
	}
	if n := count(t, `select count(*) from notifications where user_id = $1 and category = 'digest' and link = $2`, u, fmt.Sprintf("/alerts?id=%d", id)); n != 1 {
		t.Fatalf("inbox rows %d", n)
	}
}
