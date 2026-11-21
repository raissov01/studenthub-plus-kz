package reader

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
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

func TestMain(m *testing.M) {
	os.Setenv("SESSION_SECRET", strings.Repeat("a", 48))
	os.Setenv("RATE_WRITE_PER_MIN", "10000")
	os.Setenv("FEATURE_READER", "")
	os.Exit(testdb.Main(m, "reader"))
}

func ctx() context.Context { return context.Background() }

// ---------- validation (no database) ----------

func ann(kind string, data string) Annotation {
	return Annotation{ID: "a1b2c3d4e5", Page: 3, Kind: kind, Data: json.RawMessage(data), Rev: 1}
}

func TestClean(t *testing.T) {
	yellow, purple := "yellow", "purple"
	ok := []Annotation{
		ann("highlight", `{"rects":[[0.1,0.2,0.5,0.03]],"quote":"the city","prefix":"in ","suffix":" was"}`),
		ann("highlight", `{"rects":[],"quote":"reflow only","anchor":{"block":"b12","start":4,"end":15}}`),
		ann("ink", `{"tool":"pen","width":0.004,"points":[[0.1,0.1,0.5],[0.2,0.2,1]]}`),
		ann("ink", `{"tool":"marker","width":0.02,"points":[[0,0,0]]}`),
		ann("note", `{"x":0.5,"y":0.5,"text":"Сұрақ: неге?"}`),
		ann("bookmark", `{"label":""}`),
	}
	ok[0].Color = &yellow
	for _, a := range ok {
		if _, good := clean(a); !good {
			t.Errorf("valid rejected: %s %s", a.Kind, a.Data)
		}
	}
	// re-encoded in the checked shape: no extra keys survive
	out, _ := clean(ok[0])
	if !strings.Contains(string(out), `"quote":"the city"`) {
		t.Errorf("re-encoded: %s", out)
	}
	pts := make([]string, MaxPoints+1)
	for i := range pts {
		pts[i] = "[0.1,0.1,0.5]"
	}
	bad := []Annotation{
		ann("circle", `{}`),
		ann("highlight", `{"rects":[[0.1,0.2,0.5,0.03]],"quote":""}`),
		ann("highlight", `{"rects":[[0.9,0.2,0.5,0.03]],"quote":"x"}`),     // runs off the page
		ann("highlight", `{"rects":[[-0.1,0.2,0.5,0.03]],"quote":"x"}`),    // negative
		ann("highlight", `{"rects":[],"quote":"x"}`),                        // nowhere
		ann("highlight", `{"rects":[[0.1,0.2,0.5,0.03]],"quote":"x","script":"<b>"}`), // unknown key
		ann("highlight", `{"rects":[],"quote":"x","anchor":{"block":"b 1","start":0,"end":3}}`),
		ann("highlight", `{"rects":[],"quote":"x","anchor":{"block":"b1","start":5,"end":5}}`),
		ann("highlight", `{"rects":[[0.1,0.2,0.5,0.03]],"quote":"`+strings.Repeat("я", MaxText+1)+`"}`),
		ann("ink", `{"tool":"brush","width":0.01,"points":[[0.1,0.1,0.5]]}`),
		ann("ink", `{"tool":"pen","width":0,"points":[[0.1,0.1,0.5]]}`),
		ann("ink", `{"tool":"pen","width":0.01,"points":[]}`),
		ann("ink", `{"tool":"pen","width":0.01,"points":[[1.5,0.1,0.5]]}`),
		ann("ink", `{"tool":"pen","width":0.01,"points":[`+strings.Join(pts, ",")+`]}`),
		ann("note", `{"x":0.5,"y":0.5,"text":"   "}`),
		ann("note", `{"x":2,"y":0.5,"text":"a"}`),
		ann("note", `[1,2]`),
		ann("bookmark", `{"label":"`+strings.Repeat("x", 121)+`"}`),
		ann("bookmark", ``),
	}
	c := ann("bookmark", `{"label":""}`)
	c.Color = &purple
	bad = append(bad, c)
	for _, mut := range []func(*Annotation){
		func(a *Annotation) { a.ID = "short" },
		func(a *Annotation) { a.ID = "has space 123" },
		func(a *Annotation) { a.Page = 0 },
		func(a *Annotation) { a.Page = 20001 },
		func(a *Annotation) { a.Rev = 0 },
	} {
		a := ann("bookmark", `{"label":""}`)
		mut(&a)
		bad = append(bad, a)
	}
	for i, a := range bad {
		if _, good := clean(a); good {
			t.Errorf("invalid accepted #%d: %s %s", i, a.Kind, a.Data)
		}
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
			880000+seq.Add(1)).Scan(&id)
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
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

func hl(id string, rev int64, quote string) map[string]any {
	return map[string]any{"id": id, "page": 2, "kind": "highlight", "color": "yellow", "rev": rev,
		"data": map[string]any{"rects": [][]float64{{0.1, 0.2, 0.3, 0.02}}, "quote": quote}}
}

func items(t *testing.T, w resp) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, x := range w.json(t)["items"].([]any) {
		out = append(out, x.(map[string]any))
	}
	return out
}

func TestRLSIsolation(t *testing.T) {
	u, other := newUser(t), newUser(t)
	if w := do(t, "GET", "/api/reader/books/374", 0, nil); w.Code != 401 {
		t.Fatalf("anonymous: %d", w.Code)
	}
	w := do(t, "POST", "/api/reader/books/374/sync", u, map[string]any{"upserts": []any{hl("mark-0000001", 10, "mine")}})
	if w.Code != 200 || len(items(t, w)) != 1 {
		t.Fatalf("sync: %d %s", w.Code, w.Body)
	}
	if w := do(t, "PUT", "/api/reader/books/374/progress", u, map[string]any{"page": 12, "pages": 100, "zoom": 1.5}); w.Code != 200 {
		t.Fatalf("progress: %d %s", w.Code, w.Body)
	}
	// the other student sees nothing of it, through the API...
	w = do(t, "GET", "/api/reader/books/374", other, nil)
	if w.Code != 200 || len(w.json(t)["items"].([]any)) != 0 || w.json(t)["progress"] != nil {
		t.Fatalf("other state: %s", w.Body)
	}
	if w := do(t, "GET", "/api/reader/books", other, nil); len(items(t, w)) != 0 {
		t.Fatalf("other books: %s", w.Body)
	}
	// ...cannot overwrite it by reusing the id (it becomes their own row)...
	w = do(t, "POST", "/api/reader/books/374/sync", other, map[string]any{"upserts": []any{hl("mark-0000001", 99, "theirs")}})
	if w.Code != 200 {
		t.Fatalf("other sync: %d %s", w.Code, w.Body)
	}
	if w := do(t, "DELETE", "/api/reader/books/374/annotations/mark-0000001?rev=200", other, nil); w.Code != 200 {
		t.Fatalf("other deletes own copy: %d", w.Code)
	}
	w = do(t, "GET", "/api/reader/books/374", u, nil)
	got := items(t, w)
	if len(got) != 1 || got[0]["deleted"] != false || got[0]["data"].(map[string]any)["quote"] != "mine" {
		t.Fatalf("own state changed: %s", w.Body)
	}
	if p := w.json(t)["progress"].(map[string]any); p["page"].(float64) != 12 || p["zoom"].(float64) != 1.5 {
		t.Fatalf("progress: %v", p)
	}
	// ...and, under RLS, a query without the user filter still returns only the session user's rows
	var n int
	err := db.WithUser(ctx(), other, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx(), `select count(*) from reader_annotations where id = 'mark-0000001' and data->>'quote' = 'mine'`).Scan(&n)
	})
	if err != nil || n != 0 {
		t.Fatalf("RLS leak: n=%d err=%v", n, err)
	}
	err = db.WithUser(ctx(), other, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx(), `insert into reader_progress (user_id, file_id, page) values ($1, '374', 1)`, u)
		return err
	})
	if err == nil {
		t.Fatal("RLS let a student write another student's progress")
	}
	books := items(t, do(t, "GET", "/api/reader/books", u, nil))
	if len(books) != 1 || books[0]["fileId"] != "374" || books[0]["marks"].(float64) != 1 {
		t.Fatalf("books: %v", books)
	}
}

func TestBatchIdempotent(t *testing.T) {
	u := newUser(t)
	batch := map[string]any{
		"upserts": []any{hl("idem-0000001", 100, "first"), hl("idem-0000002", 100, "second"),
			map[string]any{"id": "idem-0000003", "page": 5, "kind": "ink", "color": "red", "rev": 100,
				"data": map[string]any{"tool": "pen", "width": 0.004, "points": [][]float64{{0.1, 0.1, 0.4}, {0.2, 0.3, 0.6}}}}},
	}
	for i := 0; i < 3; i++ {
		if w := do(t, "POST", "/api/reader/books/75/sync", u, batch); w.Code != 200 || len(items(t, w)) != 3 {
			t.Fatalf("send %d: %d %s", i, w.Code, w.Body)
		}
	}
	var n int
	_ = db.Tx(ctx(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx(), `select count(*) from reader_annotations where user_id = $1`, u).Scan(&n)
	})
	if n != 3 {
		t.Fatalf("rows after the same batch 3 times: %d", n)
	}
	// an older revision never overwrites a newer one; the answer carries the stored (newer) copy
	w := do(t, "POST", "/api/reader/books/75/sync", u, map[string]any{"upserts": []any{hl("idem-0000001", 200, "edited")}})
	if got := items(t, w); got[0]["data"].(map[string]any)["quote"] != "edited" || got[0]["rev"].(float64) != 200 {
		t.Fatalf("newer: %s", w.Body)
	}
	w = do(t, "POST", "/api/reader/books/75/sync", u, map[string]any{"upserts": []any{hl("idem-0000001", 150, "stale")}})
	if got := items(t, w); got[0]["data"].(map[string]any)["quote"] != "edited" {
		t.Fatalf("stale overwrote: %s", w.Body)
	}
	// a deletion is a tombstone with its own revision: a stale one is ignored, a newer one wins, re-sending it is a no-op
	w = do(t, "POST", "/api/reader/books/75/sync", u, map[string]any{"deletes": []any{map[string]any{"id": "idem-0000002", "rev": 50}}})
	if items(t, w)[0]["deleted"] != false {
		t.Fatalf("stale delete applied: %s", w.Body)
	}
	for i := 0; i < 2; i++ {
		w = do(t, "POST", "/api/reader/books/75/sync", u, map[string]any{"deletes": []any{map[string]any{"id": "idem-0000002", "rev": 300}}})
		if got := items(t, w); w.Code != 200 || got[0]["deleted"] != true || got[0]["rev"].(float64) != 300 {
			t.Fatalf("delete %d: %s", i, w.Body)
		}
	}
	// an edit older than the deletion does not bring it back
	w = do(t, "POST", "/api/reader/books/75/sync", u, map[string]any{"upserts": []any{hl("idem-0000002", 250, "resurrect")}})
	if items(t, w)[0]["deleted"] != true {
		t.Fatalf("resurrected: %s", w.Body)
	}
	// deleting an unknown id in a batch is fine (made and removed offline)
	if w := do(t, "POST", "/api/reader/books/75/sync", u, map[string]any{"deletes": []any{map[string]any{"id": "never-synced-1", "rev": 1}}}); w.Code != 200 || len(items(t, w)) != 0 {
		t.Fatalf("unknown delete: %d %s", w.Code, w.Body)
	}
	// parallel identical batches still give one row per id
	var wg sync.WaitGroup
	p := map[string]any{"upserts": []any{hl("para-0000001", 1, "p"), hl("para-0000002", 1, "q")}}
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); do(t, "POST", "/api/reader/books/76/sync", u, p) }()
	}
	wg.Wait()
	_ = db.Tx(ctx(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx(), `select count(*) from reader_annotations where user_id = $1 and file_id = '76'`, u).Scan(&n)
	})
	if n != 2 {
		t.Fatalf("parallel: %d rows", n)
	}
	// DELETE one mark
	if w := do(t, "DELETE", "/api/reader/books/75/annotations/idem-0000003", u, nil); w.Code != 200 {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if w := do(t, "DELETE", "/api/reader/books/75/annotations/idem-0000003", u, nil); w.Code != 404 {
		t.Fatalf("delete again: %d", w.Code)
	}
}

func TestValidationAndLimits(t *testing.T) {
	u := newUser(t)
	post := func(body string) resp { return raw(t, "POST", "/api/reader/books/131/sync", u, []byte(body)) }
	for name, body := range map[string]string{
		"bad json":        `{"upserts":`,
		"empty":           `{}`,
		"wrong type":      `{"upserts": {"id": 1}}`,
		"bad kind":        `{"upserts": [{"id":"aaaaaaaa1","page":1,"kind":"circle","rev":1,"data":{}}]}`,
		"bad color":       `{"upserts": [{"id":"aaaaaaaa1","page":1,"kind":"bookmark","color":"#fff","rev":1,"data":{"label":""}}]}`,
		"no rev":          `{"upserts": [{"id":"aaaaaaaa1","page":1,"kind":"bookmark","data":{"label":""}}]}`,
		"nul":             `{"upserts": [{"id":"aaaaaaaa1","page":1,"kind":"note","rev":1,"data":{"x":0,"y":0,"text":"a\u0000"}}]}`,
		"duplicate id":    `{"upserts": [{"id":"aaaaaaaa1","page":1,"kind":"bookmark","rev":1,"data":{"label":""}}], "deletes":[{"id":"aaaaaaaa1","rev":2}]}`,
		"bad delete":      `{"deletes": [{"id":"x","rev":2}]}`,
		"html in unknown": `{"upserts": [{"id":"aaaaaaaa1","page":1,"kind":"note","rev":1,"data":{"x":0,"y":0,"text":"a","html":"<script>"}}]}`,
	} {
		if w := post(body); w.Code != 400 {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	// too many in one batch
	var many []any
	for i := 0; i <= MaxBatch; i++ {
		many = append(many, map[string]any{"id": fmt.Sprintf("many-%07d", i), "page": 1, "kind": "bookmark", "rev": 1, "data": map[string]any{"label": ""}})
	}
	if w := do(t, "POST", "/api/reader/books/131/sync", u, map[string]any{"upserts": many}); w.Code != 400 || w.code() != "bad_batch" {
		t.Fatalf("batch cap: %d %s", w.Code, w.Body)
	}
	// a body over the limit
	if w := raw(t, "POST", "/api/reader/books/131/sync", u, []byte(`{"upserts":[{"id":"aaaaaaaa1","page":1,"kind":"note","rev":1,"data":{"x":0,"y":0,"text":"`+strings.Repeat("x", MaxBody)+`"}}]}`)); w.Code != 400 {
		t.Fatalf("huge body: %d", w.Code)
	}
	// bad file ids are a 404 everywhere
	for _, p := range []string{"/api/reader/books/abc", "/api/reader/books/1%2F2", "/api/reader/books/" + strings.Repeat("1", 13)} {
		if w := do(t, "GET", p, u, nil); w.Code != 404 {
			t.Errorf("%s: %d", p, w.Code)
		}
	}
	// progress validation
	for name, body := range map[string]any{
		"page 0":      map[string]any{"page": 0},
		"page > pages": map[string]any{"page": 10, "pages": 5},
		"zoom":        map[string]any{"page": 1, "zoom": 9},
		"mode":        map[string]any{"page": 1, "mode": "scroll"},
	} {
		if w := do(t, "PUT", "/api/reader/books/131/progress", u, body); w.Code != 400 {
			t.Errorf("progress %s: %d", name, w.Code)
		}
	}
	// the per-book cap: fill to the limit directly, then one more through the API is refused, an edit still passes
	err := db.Tx(ctx(), func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx(), `insert into reader_annotations (user_id, file_id, id, page, kind, data, rev)
			select $1, '132', 'fill-' || lpad(g::text, 7, '0'), 1, 'bookmark', '{"label":""}', 1 from generate_series(1, $2) g`, u, MaxPerBook)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if w := do(t, "POST", "/api/reader/books/132/sync", u, map[string]any{"upserts": []any{hl("over-0000001", 1, "x")}}); w.Code != 409 || w.code() != "limit_reached" {
		t.Fatalf("cap: %d %s", w.Code, w.Body)
	}
	edit := map[string]any{"id": "fill-0000001", "page": 2, "kind": "bookmark", "rev": 5, "data": map[string]any{"label": "Ch. 2"}}
	if w := do(t, "POST", "/api/reader/books/132/sync", u, map[string]any{"upserts": []any{edit}}); w.Code != 200 {
		t.Fatalf("edit at the cap: %d %s", w.Code, w.Body)
	}
	// the rate limit answers 429 with Retry-After
	err = db.Tx(ctx(), func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx(), `insert into rate_limits (key, window_start, hits) values ($1, $2, $3)`,
			fmt.Sprintf("reader:progress:u:%d", u), time.Now().Truncate(time.Hour), ProgressPerHour)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if w := do(t, "PUT", "/api/reader/books/131/progress", u, map[string]any{"page": 1}); w.Code != 429 || w.Header().Get("Retry-After") == "" {
		t.Fatalf("rate limit: %d", w.Code)
	}
}

func TestConsentAndSwitch(t *testing.T) {
	u := newUser(t)
	_ = db.Tx(ctx(), func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx(), `update users set consent_at = null where id = $1`, u)
		return err
	})
	if w := do(t, "POST", "/api/reader/books/1/sync", u, map[string]any{"upserts": []any{hl("cons-0000001", 1, "x")}}); w.Code != 403 {
		t.Fatalf("no consent: %d", w.Code)
	}
	t.Setenv("FEATURE_READER", "off")
	if w := do(t, "GET", "/api/reader/books", u, nil); w.Code != 404 {
		t.Fatalf("off: %d", w.Code)
	}
}
