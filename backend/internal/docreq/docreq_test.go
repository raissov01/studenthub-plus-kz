package docreq

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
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

const (
	kazatu = "Сейфуллин университеті"
	enu    = "Л.Н. Гумилев атындағы ЕҰУ"
)

func TestMain(m *testing.M) {
	os.Setenv("SESSION_SECRET", strings.Repeat("d", 48))
	os.Setenv("RATE_WRITE_PER_MIN", "10000")
	os.Setenv("FEATURE_DOCREQ", "true")
	os.Setenv("FEATURE_VERIFY", "false")
	os.Exit(testdb.Main(m, "docreq"))
}

func ctx() context.Context { return context.Background() }

var (
	seq      atomic.Int64
	notified sync.Map // key -> text
	verified sync.Map // user id -> true
)

func init() {
	Notify = func(_ context.Context, userID int64, key, text string) error {
		notified.Store(key, fmt.Sprintf("%d|%s", userID, text))
		return nil
	}
	Verified = func(_ context.Context, userID int64) (bool, error) {
		_, ok := verified.Load(userID)
		return ok, nil
	}
}

func newUser(t *testing.T, role, univ string) int64 {
	t.Helper()
	testdb.Need(t)
	var id int64
	var u any = univ
	if univ == "" {
		u = nil
	}
	err := db.Tx(ctx(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx(), `insert into users (telegram_id, name, consent_at, role, university, lang) values ($1, 'Айжан Сейіт', now(), $2::user_role, $3, 'kk') returning id`,
			660000+seq.Add(1), role, u).Scan(&id)
	})
	if err != nil {
		t.Fatal(err)
	}
	if role == "university_staff" {
		exec(t, `insert into university_staff (user_id, university) values ($1, $2)`, id, univ)
	}
	return id
}

func exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if err := db.Tx(ctx(), func(tx pgx.Tx) error { _, err := tx.Exec(ctx(), sql, args...); return err }); err != nil {
		t.Fatal(err)
	}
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

func request(t *testing.T, uid int64, typ string) int64 {
	t.Helper()
	w := do(t, "POST", "/api/me/doc-requests", uid, map[string]any{"type": typ, "purpose": "Жұмыс орнына", "copies": 2})
	if w.Code != 201 {
		t.Fatalf("request: %d %s", w.Code, w.Body)
	}
	return int64(w.json(t)["item"].(map[string]any)["id"].(float64))
}

func moveReq(t *testing.T, staff, id int64, body map[string]any) resp {
	t.Helper()
	return do(t, "POST", fmt.Sprintf("/api/console/doc-requests/%d", id), staff, body)
}

func TestCanMove(t *testing.T) {
	legal := [][2]string{{"requested", "in_progress"}, {"requested", "rejected"}, {"in_progress", "ready"}, {"in_progress", "rejected"}, {"ready", "collected"}}
	for _, m := range legal {
		if !CanMove(m[0], m[1]) {
			t.Errorf("%v refused", m)
		}
	}
	for _, from := range Statuses {
		for _, to := range Statuses {
			ok := false
			for _, m := range legal {
				ok = ok || (m[0] == from && m[1] == to)
			}
			if !ok && CanMove(from, to) {
				t.Errorf("%s → %s allowed", from, to)
			}
		}
	}
}

func TestStudentFlowAndNotifications(t *testing.T) {
	st := newUser(t, "student", kazatu)
	staff := newUser(t, "university_staff", kazatu)
	if w := do(t, "GET", "/api/me/doc-requests", 0, nil); w.Code != 401 {
		t.Fatalf("anonymous: %d", w.Code)
	}
	if w := do(t, "POST", "/api/me/doc-requests", 0, map[string]any{"type": "study"}); w.Code != 401 {
		t.Fatalf("anonymous create: %d", w.Code)
	}
	w := do(t, "GET", "/api/me/doc-requests", st, nil)
	m := w.json(t)
	if w.Code != 200 || m["blocked"] != nil || len(m["types"].([]any)) != len(Defaults) || m["university"] != kazatu {
		t.Fatalf("mine: %d %s", w.Code, w.Body)
	}
	id := request(t, st, "military")

	// the staff queue of the university shows it with the student's name
	w = do(t, "GET", "/api/console/doc-requests", staff, nil)
	items := w.json(t)["items"].([]any)
	var found map[string]any
	for _, x := range items {
		if int64(x.(map[string]any)["id"].(float64)) == id {
			found = x.(map[string]any)
		}
	}
	if found == nil || found["name"] != "Айжан Сейіт" || found["titleKk"] != "Әскери комиссариатқа анықтама" || found["copies"].(float64) != 2 {
		t.Fatalf("queue: %s", w.Body)
	}

	steps := []map[string]any{
		{"status": "in_progress"},
		{"status": "ready", "pickup": "Тіркеу кеңсесі, 105 каб., ертең 10:00–17:00"},
		{"status": "collected"},
	}
	for _, s := range steps {
		if w := moveReq(t, staff, id, s); w.Code != 200 {
			t.Fatalf("%v: %d %s", s, w.Code, w.Body)
		}
		key := fmt.Sprintf("docreq:%d:%s", id, s["status"])
		v, ok := notified.Load(key)
		if !ok || !strings.HasPrefix(v.(string), fmt.Sprintf("%d|", st)) {
			t.Fatalf("no notification %s", key)
		}
	}
	v, _ := notified.Load(fmt.Sprintf("docreq:%d:ready", id))
	if v.(string) != fmt.Sprintf("%d|«Әскери комиссариатқа анықтама» анықтамаңыз дайын. Алу: Тіркеу кеңсесі, 105 каб., ертең 10:00–17:00", st) {
		t.Fatalf("ready text: %q", v)
	}
	// history in «Құжаттарым»
	w = do(t, "GET", "/api/me/doc-requests", st, nil)
	it := w.json(t)["items"].([]any)[0].(map[string]any)
	hist := it["history"].([]any)
	if it["status"] != "collected" || len(hist) != 4 || hist[2].(map[string]any)["note"] != "Тіркеу кеңсесі, 105 каб., ертең 10:00–17:00" || it["pickup"] == nil {
		t.Fatalf("history: %s", w.Body)
	}
	// Russian text for a Russian-speaking student; rejected with the reason
	exec(t, `update users set lang = 'ru' where id = $1`, st)
	id2 := request(t, st, "study")
	if w := moveReq(t, staff, id2, map[string]any{"status": "rejected", "reason": "Академиялық демалыста"}); w.Code != 200 {
		t.Fatalf("reject: %d %s", w.Code, w.Body)
	}
	v, _ = notified.Load(fmt.Sprintf("docreq:%d:rejected", id2))
	if v.(string) != fmt.Sprintf("%d|Заявка на справку «Справка с места учёбы» отклонена. Причина: Академиялық демалыста", st) {
		t.Fatalf("rejected text: %q", v)
	}
	var audited int
	_ = db.Tx(ctx(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx(), `select count(*) from audit_log where action = 'docreq_status' and actor_id = $1`, staff).Scan(&audited)
	})
	if audited != 4 {
		t.Fatalf("audit rows %d", audited)
	}
}

func TestTransitions(t *testing.T) {
	st := newUser(t, "student", kazatu)
	staff := newUser(t, "university_staff", kazatu)
	id := request(t, st, "study")
	for _, c := range []struct {
		body map[string]any
		code int
	}{
		{map[string]any{"status": "ready", "pickup": "105"}, 409},
		{map[string]any{"status": "collected"}, 409},
		{map[string]any{"status": "done"}, 400},
		{map[string]any{"status": "requested"}, 400},
		{map[string]any{"status": "cancelled"}, 400},
		{map[string]any{"status": 5}, 400},
		{map[string]any{"status": "rejected"}, 400},                                     // no reason
		{map[string]any{"status": "rejected", "reason": strings.Repeat("x", 301)}, 400}, // too long
		{map[string]any{"status": "in_progress"}, 200},
		{map[string]any{"status": "in_progress"}, 409}, // a repeat
		{map[string]any{"status": "ready"}, 400},       // no pickup
		{map[string]any{"status": "ready", "pickup": "a\u0000b"}, 400},
		{map[string]any{"status": "ready", "pickup": "105 каб."}, 200},
		{map[string]any{"status": "rejected", "reason": "кеш"}, 409},
		{map[string]any{"status": "in_progress"}, 409},
		{map[string]any{"status": "collected"}, 200},
		{map[string]any{"status": "rejected", "reason": "кеш"}, 409},
		{map[string]any{"status": "ready", "pickup": "105"}, 409},
	} {
		if w := moveReq(t, staff, id, c.body); w.Code != c.code {
			t.Fatalf("%v: %d %s", c.body, w.Code, w.Body)
		}
	}
	if w := raw(t, "POST", fmt.Sprintf("/api/console/doc-requests/%d", id), staff, []byte(`{"status":`)); w.Code != 400 {
		t.Fatalf("bad json: %d", w.Code)
	}
	if w := moveReq(t, staff, 99999999, map[string]any{"status": "in_progress"}); w.Code != 404 {
		t.Fatalf("missing: %d", w.Code)
	}
	if w := do(t, "POST", "/api/console/doc-requests/abc", staff, map[string]any{"status": "in_progress"}); w.Code != 404 {
		t.Fatalf("bad id: %d", w.Code)
	}
	if w := do(t, "GET", "/api/console/doc-requests?status=weird", staff, nil); w.Code != 400 {
		t.Fatalf("bad filter: %d", w.Code)
	}
	if w := do(t, "GET", "/api/console/doc-requests?status=done", staff, nil); w.Code != 200 || !strings.Contains(w.Body.String(), fmt.Sprintf(`"id":%d`, id)) {
		t.Fatalf("done filter: %s", w.Body)
	}

	// the student cancels while requested only
	id2 := request(t, st, "study")
	if w := do(t, "POST", fmt.Sprintf("/api/me/doc-requests/%d/cancel", id2), st, nil); w.Code != 200 {
		t.Fatalf("cancel: %d %s", w.Code, w.Body)
	}
	if w := do(t, "POST", fmt.Sprintf("/api/me/doc-requests/%d/cancel", id2), st, nil); w.Code != 409 {
		t.Fatalf("cancel twice: %d", w.Code)
	}
	if w := moveReq(t, staff, id2, map[string]any{"status": "in_progress"}); w.Code != 409 {
		t.Fatalf("move cancelled: %d", w.Code)
	}
	id3 := request(t, st, "study")
	moveReq(t, staff, id3, map[string]any{"status": "in_progress"})
	if w := do(t, "POST", fmt.Sprintf("/api/me/doc-requests/%d/cancel", id3), st, nil); w.Code != 409 || w.code() != "not_cancellable" {
		t.Fatalf("cancel in progress: %d", w.Code)
	}
}

func TestPermissionMatrix(t *testing.T) {
	st := newUser(t, "student", kazatu)
	other := newUser(t, "student", kazatu)
	staffK := newUser(t, "university_staff", kazatu)
	staffE := newUser(t, "university_staff", enu)
	admin := newUser(t, "admin", "")
	employer := newUser(t, "employer", "")
	id := request(t, st, "study")

	// another student cannot cancel or see it
	if w := do(t, "POST", fmt.Sprintf("/api/me/doc-requests/%d/cancel", id), other, nil); w.Code != 404 {
		t.Fatalf("other cancel: %d", w.Code)
	}
	if w := do(t, "GET", "/api/me/doc-requests", other, nil); len(w.json(t)["items"].([]any)) != 0 {
		t.Fatalf("other sees: %s", w.Body)
	}
	// students and employers have no console
	for _, u := range []int64{st, employer} {
		if w := do(t, "GET", "/api/console/doc-requests", u, nil); w.Code != 403 {
			t.Fatalf("console %d: %d", u, w.Code)
		}
		if w := moveReq(t, u, id, map[string]any{"status": "in_progress"}); w.Code != 403 {
			t.Fatalf("move %d: %d", u, w.Code)
		}
		if w := do(t, "GET", "/api/console/doc-types", u, nil); w.Code != 403 {
			t.Fatalf("types %d: %d", u, w.Code)
		}
	}
	// staff of another university: not in the queue, a move reads as not found, nothing changes
	if w := do(t, "GET", "/api/console/doc-requests", staffE, nil); strings.Contains(w.Body.String(), fmt.Sprintf(`"id":%d,`, id)) {
		t.Fatalf("ENU staff sees KazATU request: %s", w.Body)
	}
	if w := moveReq(t, staffE, id, map[string]any{"status": "in_progress"}); w.Code != 404 {
		t.Fatalf("ENU staff move: %d %s", w.Code, w.Body)
	}
	if w := do(t, "GET", "/api/me/doc-requests", st, nil); w.json(t)["items"].([]any)[0].(map[string]any)["status"] != "requested" {
		t.Fatal("status changed by another university")
	}
	// a staff member who is also a student of the university cannot process their own request
	exec(t, `insert into doc_requests (user_id, university, doc_type, title_kk, title_ru) values ($1, $2, 'study', 'a', 'b')`, staffK, kazatu)
	var own int64
	_ = db.Tx(ctx(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx(), `select id from doc_requests where user_id = $1`, staffK).Scan(&own)
	})
	if w := moveReq(t, staffK, own, map[string]any{"status": "in_progress"}); w.Code != 403 || w.code() != "own_request" {
		t.Fatalf("own: %d %s", w.Code, w.Body)
	}
	// a staff account without a bound university has no console
	loose := newUser(t, "student", kazatu)
	exec(t, `update users set role = 'university_staff' where id = $1`, loose)
	if w := do(t, "GET", "/api/console/doc-requests", loose, nil); w.Code != 403 {
		t.Fatalf("unbound staff: %d", w.Code)
	}
	// the admin may move any university's request
	if w := moveReq(t, admin, id, map[string]any{"status": "in_progress"}); w.Code != 200 {
		t.Fatalf("admin: %d %s", w.Code, w.Body)
	}
	if w := moveReq(t, staffK, id, map[string]any{"status": "ready", "pickup": "105"}); w.Code != 200 {
		t.Fatalf("own staff: %d %s", w.Code, w.Body)
	}
}

func TestEligibility(t *testing.T) {
	noUniv := newUser(t, "student", "")
	if w := do(t, "POST", "/api/me/doc-requests", noUniv, map[string]any{"type": "study"}); w.Code != 400 || w.code() != "no_university" {
		t.Fatalf("no university: %d %s", w.Code, w.Body)
	}
	staff := newUser(t, "university_staff", kazatu)
	if w := do(t, "POST", "/api/me/doc-requests", staff, map[string]any{"type": "study"}); w.Code != 403 || w.code() != "not_student" {
		t.Fatalf("staff as student: %d %s", w.Code, w.Body)
	}
	noConsent := newUser(t, "student", kazatu)
	exec(t, `update users set consent_at = null where id = $1`, noConsent)
	if w := do(t, "POST", "/api/me/doc-requests", noConsent, map[string]any{"type": "study"}); w.Code != 403 {
		t.Fatalf("no consent: %d", w.Code)
	}
	// with FEATURE_VERIFY on only a verified student may ask
	t.Setenv("FEATURE_VERIFY", "true")
	st := newUser(t, "student", kazatu)
	w := do(t, "GET", "/api/me/doc-requests", st, nil)
	if w.json(t)["blocked"] != "not_verified" {
		t.Fatalf("blocked: %s", w.Body)
	}
	if w := do(t, "POST", "/api/me/doc-requests", st, map[string]any{"type": "study"}); w.Code != 403 || w.code() != "not_verified" {
		t.Fatalf("unverified: %d %s", w.Code, w.Body)
	}
	verified.Store(st, true)
	if w := do(t, "POST", "/api/me/doc-requests", st, map[string]any{"type": "study"}); w.Code != 201 {
		t.Fatalf("verified: %d %s", w.Code, w.Body)
	}
	t.Setenv("FEATURE_VERIFY", "false")
	st2 := newUser(t, "student", kazatu)
	if w := do(t, "POST", "/api/me/doc-requests", st2, map[string]any{"type": "study"}); w.Code != 201 {
		t.Fatalf("verify off: %d %s", w.Code, w.Body)
	}
}

func TestBadInputAndRateLimit(t *testing.T) {
	st := newUser(t, "student", kazatu)
	for name, body := range map[string]string{
		"bad json":     `{"type":`,
		"type number":  `{"type": 1}`,
		"type unknown": `{"type": "passport"}`,
		"type shape":   `{"type": "Study!"}`,
		"copies 0":     `{"type": "study", "copies": 0}`,
		"copies 6":     `{"type": "study", "copies": 6}`,
		"copies text":  `{"type": "study", "copies": "2"}`,
		"purpose long": `{"type": "study", "purpose": "` + strings.Repeat("я", 301) + `"}`,
		"purpose nul":  `{"type": "study", "purpose": "a\u0000"}`,
		"huge":         `{"type": "study", "purpose": "` + strings.Repeat("x", 9000) + `"}`,
	} {
		if w := raw(t, "POST", "/api/me/doc-requests", st, []byte(body)); w.Code != 400 {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	for i := 0; i < PerDay; i++ {
		request(t, st, "study")
	}
	if w := do(t, "POST", "/api/me/doc-requests", st, map[string]any{"type": "study"}); w.Code != 429 {
		t.Fatalf("rate limit: %d", w.Code)
	}
}

func TestTypesPerUniversity(t *testing.T) {
	staffK := newUser(t, "university_staff", kazatu)
	staffE := newUser(t, "university_staff", enu)
	admin := newUser(t, "admin", "")
	st := newUser(t, "student", enu)
	list := []map[string]any{
		{"code": "study", "titleKk": "Оқу анықтамасы", "titleRu": "Справка об обучении", "active": true},
		{"code": "dorm", "titleKk": "Жатақхана анықтамасы", "titleRu": "Справка для общежития", "active": true},
		{"code": "military", "titleKk": "Әскери", "titleRu": "Военкомат", "active": false},
	}
	if w := do(t, "PUT", "/api/console/doc-types", staffE, map[string]any{"types": list}); w.Code != 200 || w.json(t)["custom"] != true {
		t.Fatalf("put: %d %s", w.Code, w.Body)
	}
	// another university's staff cannot edit ENU's list; the admin must name the university
	if w := do(t, "PUT", "/api/console/doc-types", staffK, map[string]any{"university": enu, "types": list}); w.Code != 403 {
		t.Fatalf("KazATU staff edits ENU: %d", w.Code)
	}
	if w := do(t, "GET", "/api/console/doc-types", admin, nil); w.Code != 400 {
		t.Fatalf("admin without university: %d", w.Code)
	}
	if w := do(t, "GET", "/api/console/doc-types?university="+url.QueryEscape(enu), admin, nil); w.Code != 200 || len(w.json(t)["types"].([]any)) != 3 {
		t.Fatalf("admin get: %d %s", w.Code, w.Body)
	}
	// the student sees only active types; an inactive or unknown one cannot be requested
	w := do(t, "GET", "/api/me/doc-requests", st, nil)
	if types := w.json(t)["types"].([]any); len(types) != 2 || types[1].(map[string]any)["code"] != "dorm" {
		t.Fatalf("student types: %s", w.Body)
	}
	if w := do(t, "POST", "/api/me/doc-requests", st, map[string]any{"type": "military"}); w.Code != 400 {
		t.Fatalf("inactive type: %d", w.Code)
	}
	if w := do(t, "POST", "/api/me/doc-requests", st, map[string]any{"type": "dorm"}); w.Code != 201 || w.json(t)["item"].(map[string]any)["titleRu"] != "Справка для общежития" {
		t.Fatalf("custom type: %d %s", w.Code, w.Body)
	}
	// KazATU still has the built-in list
	if w := do(t, "GET", "/api/console/doc-types", staffK, nil); w.json(t)["custom"] != false || len(w.json(t)["types"].([]any)) != len(Defaults) {
		t.Fatalf("defaults: %s", w.Body)
	}
	for name, body := range map[string]any{
		"bad code":  []map[string]any{{"code": "Bad Code", "titleKk": "a", "titleRu": "b"}},
		"dup code":  []map[string]any{{"code": "aa", "titleKk": "a", "titleRu": "b"}, {"code": "aa", "titleKk": "a", "titleRu": "b"}},
		"no title":  []map[string]any{{"code": "aa", "titleKk": "", "titleRu": "b"}},
		"too long":  []map[string]any{{"code": "aa", "titleKk": strings.Repeat("a", 121), "titleRu": "b"}},
		"too many":  make([]map[string]any, MaxTypes+1),
		"not array": "x",
	} {
		if w := do(t, "PUT", "/api/console/doc-types", staffE, map[string]any{"types": body}); w.Code != 400 {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	// an empty list goes back to the built-in one
	if w := do(t, "PUT", "/api/console/doc-types", staffE, map[string]any{"types": []any{}}); w.Code != 200 || w.json(t)["custom"] != false {
		t.Fatalf("reset: %d %s", w.Code, w.Body)
	}
}

func TestSwitchedOff(t *testing.T) {
	st := newUser(t, "student", kazatu)
	t.Setenv("FEATURE_DOCREQ", "")
	if w := do(t, "GET", "/api/me/doc-requests", st, nil); w.Code != 404 {
		t.Fatalf("off: %d", w.Code)
	}
}
