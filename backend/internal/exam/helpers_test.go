package exam

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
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
	os.Setenv("SESSION_SECRET", strings.Repeat("e", 48))
	os.Setenv("RATE_WRITE_PER_MIN", "100000")
	os.Setenv("EXAM_ATTEMPTS_PER_DAY", "100000")
	os.Setenv("EXAM_SYNC_PER_MIN", "100000")
	os.Setenv("FEATURE_EXAMSIM", "true")
	os.Setenv("CRON_SECRET", "exam-cron-secret")
	os.Exit(testdb.Main(m, "exam"))
}

var seq atomic.Int64

func ctxb() context.Context { return context.Background() }

func newUser(t *testing.T, role string) int64 {
	t.Helper()
	testdb.Need(t)
	var id int64
	n := seq.Add(1)
	err := db.Tx(ctxb(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctxb(), `insert into users (telegram_id, name, consent_at, university, role)
			values ($1, $2, now(), 'TEST', $3::user_role) returning id`, 900000+n, "Сынақшы "+strconv.FormatInt(n, 10), role).Scan(&id)
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if err := db.Tx(ctxb(), func(tx pgx.Tx) error { _, err := tx.Exec(ctxb(), sql, args...); return err }); err != nil {
		t.Fatal(err)
	}
}

func scalar[T any](t *testing.T, sql string, args ...any) T {
	t.Helper()
	var v T
	if err := db.Tx(ctxb(), func(tx pgx.Tx) error { return tx.QueryRow(ctxb(), sql, args...).Scan(&v) }); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func handler() http.Handler {
	m := http.NewServeMux()
	Routes(m)
	return m
}

func sign(t *testing.T, r *http.Request, uid int64) {
	t.Helper()
	if uid == 0 {
		return
	}
	ver := scalar[int](t, "select session_version from users where id = $1", uid)
	tok, err := auth.Sign(auth.Claims{UserID: uid, Version: ver, Exp: time.Now().Add(time.Hour).Unix()})
	if err != nil {
		t.Fatal(err)
	}
	r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: tok})
}

// do sends a request as uid (0 = signed out) with the tab session header when session != "".
func do(t *testing.T, method, path string, uid int64, session string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var rd io.Reader = bytes.NewReader(nil)
	switch b := body.(type) {
	case nil:
	case string:
		rd = strings.NewReader(b)
	case []byte:
		rd = bytes.NewReader(b)
	default:
		raw, _ := json.Marshal(b)
		rd = bytes.NewReader(raw)
	}
	r := httptest.NewRequest(method, path, rd)
	r.Header.Set("Origin", "https://studenthub-plus-kz.vercel.app")
	r.Header.Set("Content-Type", "application/json")
	if session != "" {
		r.Header.Set(SessionHeader, session)
	}
	sign(t, r, uid)
	w := httptest.NewRecorder()
	handler().ServeHTTP(w, r)
	return w
}

func decode[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %s: %v", w.Body, err)
	}
	return v
}

func errCode(w *httptest.ResponseRecorder) string {
	var v struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &v)
	return v.Error.Code
}

func uuid() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

var letters = []string{"A", "B", "C", "D", "E"}

// fixtureKey is the key of item i (0-based) in a fixture section.
func fixtureKey(i int) string { return letters[(i*3+1)%5] }

// fixture builds an ORIGINAL SAT-style linear bundle (sections rw + math, one module each, no adaptivity) with n
// MCQ items per section and 90-second modules. No official content. Every explanation carries a
// marker (LEAK-…) so a test can grep responses for it.
func fixture(slug string, n int) *Bundle {
	d := 90
	b := &Bundle{Format: BundleFormat, Exam: "sat",
		Form: BundleForm{Slug: slug, Title: "Fixture " + slug, Kind: "full", Source: "siva_original", RightsNote: "test fixture, own items"}}
	for si, kind := range []string{"rw", "math"} {
		g := BundleGroup{Layout: "single"}
		for i := 0; i < n; i++ {
			opts := make([]Option, 5)
			for j, l := range letters {
				opts[j] = Option{ID: l, Text: fmt.Sprintf("$%d$", si*1000+i*10+j)}
			}
			data, _ := json.Marshal(ItemData{Options: opts})
			key, _ := json.Marshal(Key{Answer: fixtureKey(i)})
			g.Items = append(g.Items, BundleItem{Number: i + 1, Type: "mcq", Stem: fmt.Sprintf("Question %s %d: $x^%d$", kind, i+1, i),
				Data: data, Key: key, Domain: []string{"algebra", "geometry"}[i%2],
				Explanation: map[string]string{"en": fmt.Sprintf("LEAK-en-%s-%d", kind, i), "kk": fmt.Sprintf("LEAK-kk-%s-%d", kind, i),
					"ru": fmt.Sprintf("LEAK-ru-%s-%d", kind, i)}})
		}
		b.Sections = append(b.Sections, BundleSection{Kind: kind, Title: kind,
			Modules: []BundleModule{{Stage: 1, Variant: "base", DurationSec: &d, Groups: []BundleGroup{g}}}})
	}
	return b
}

// publishedForm imports a fixture as the owner, approves every key, publishes it and makes SAT live.
func publishedForm(t *testing.T, n int) int64 {
	t.Helper()
	testdb.Need(t)
	slug := fmt.Sprintf("fx-%d-%d", time.Now().UnixNano()%1e9, seq.Add(1))
	var formID int64
	err := db.Tx(ctxb(), func(tx pgx.Tx) error {
		var err error
		formID, _, err = Import(ctxb(), tx, fixture(slug, n), nil)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctxb(), `update exam_items set review_status = 'approved', key_checked_at = now() where form_id = $1`, formID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctxb(), `update exam_forms set status = 'published' where id = $1`, formID); err != nil {
			return err
		}
		_, err = tx.Exec(ctxb(), `update exams set is_live = true where code = 'sat'`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return formID
}

type plan struct {
	AttemptID int64 `json:"attempt_id"`
	Plan      []struct {
		RunID       int64  `json:"run_id"`
		SectionKind string `json:"section_kind"`
	} `json:"plan"`
}

func startAttempt(t *testing.T, uid, formID int64, session string) plan {
	t.Helper()
	w := do(t, "POST", fmt.Sprintf("/api/exam/forms/%d/attempts", formID), uid, session,
		map[string]any{"mode": "full", "agreed": true, "session_id": session})
	if w.Code != 201 {
		t.Fatalf("create attempt: %d %s", w.Code, w.Body)
	}
	return decode[plan](t, w)
}

type startResp struct {
	Run struct {
		ID            int64     `json:"id"`
		Status        string    `json:"status"`
		StartedAt     time.Time `json:"started_at"`
		DeadlineAt    time.Time `json:"deadline_at"`
		WritableUntil time.Time `json:"writable_until"`
	} `json:"run"`
	Content Content `json:"content"`
}

func startRunT(t *testing.T, uid, runID int64, session string) startResp {
	t.Helper()
	w := do(t, "POST", fmt.Sprintf("/api/exam/runs/%d/start", runID), uid, session, map[string]any{})
	if w.Code != 200 {
		t.Fatalf("start: %d %s", w.Code, w.Body)
	}
	return decode[startResp](t, w)
}

type syncResp struct {
	AppliedSeq int64 `json:"applied_seq"`
	Rejected   []struct {
		Seq  int64  `json:"seq"`
		Code string `json:"code"`
	} `json:"rejected"`
}

func answerOp(seq, run, item int64, v string, elapsed int64) map[string]any {
	val := any(v)
	if v == "" {
		val = nil
	}
	return map[string]any{"seq": seq, "run_id": run, "type": "answer", "payload": map[string]any{"item_id": item, "value": val},
		"elapsed_ms": elapsed}
}

func syncT(t *testing.T, uid, attemptID int64, session string, ops ...map[string]any) syncResp {
	t.Helper()
	w := do(t, "POST", fmt.Sprintf("/api/exam/attempts/%d/sync", attemptID), uid, session, map[string]any{"session_id": session, "ops": ops})
	if w.Code != 200 {
		t.Fatalf("sync: %d %s", w.Code, w.Body)
	}
	return decode[syncResp](t, w)
}

func submitT(t *testing.T, uid, runID int64, session string, lastSeq int64) map[string]any {
	t.Helper()
	w := do(t, "POST", fmt.Sprintf("/api/exam/runs/%d/submit", runID), uid, session, map[string]any{"last_seq": lastSeq})
	if w.Code != 200 {
		t.Fatalf("submit: %d %s", w.Code, w.Body)
	}
	return decode[map[string]any](t, w)
}

// keyCheckT approves an item with its current updated_at (key-check is optimistic).
func keyCheckT(t *testing.T, admin, itemID int64) {
	t.Helper()
	upd := scalar[time.Time](t, "select updated_at from exam_items where id = $1", itemID)
	if w := do(t, "POST", fmt.Sprintf("/api/admin/exam/items/%d/key-check", itemID), admin, "", map[string]any{"note": "ok vs p.2",
		"updated_at": upd}); w.Code != 200 {
		t.Fatalf("key-check: %d %s", w.Code, w.Body)
	}
}
