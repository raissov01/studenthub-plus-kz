package exam

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

func TestStartDeadlineIdempotentAndLocked(t *testing.T) {
	formID := publishedForm(t, 3)
	uid := newUser(t, "student")
	s := uuid()
	p := startAttempt(t, uid, formID, s)
	if len(p.Plan) != 2 || p.Plan[0].SectionKind != "rw" || p.Plan[1].SectionKind != "math" {
		t.Fatalf("plan: %+v", p.Plan)
	}
	// second open attempt on the same form → 409 with the id
	w := do(t, "POST", fmt.Sprintf("/api/exam/forms/%d/attempts", formID), uid, s, map[string]any{"agreed": true, "session_id": s})
	if w.Code != 409 || errCode(w) != "attempt_in_progress" || !strings.Contains(w.Body.String(), fmt.Sprint(p.AttemptID)) {
		t.Fatalf("second attempt: %d %s", w.Code, w.Body)
	}
	// section 2 cannot start before section 1
	w = do(t, "POST", fmt.Sprintf("/api/exam/runs/%d/start", p.Plan[1].RunID), uid, s, map[string]any{})
	if w.Code != 409 || errCode(w) != "run_locked" {
		t.Fatalf("locked: %d %s", w.Code, w.Body)
	}
	a := startRunT(t, uid, p.Plan[0].RunID, s)
	if got := a.Run.DeadlineAt.Sub(a.Run.StartedAt); got != 90*time.Second {
		t.Fatalf("deadline - start = %v", got)
	}
	if got := a.Run.WritableUntil.Sub(a.Run.DeadlineAt); got != DefaultGraceSec*time.Second {
		t.Fatalf("grace = %v", got)
	}
	if len(a.Content.Items) != 3 {
		t.Fatalf("content items: %d", len(a.Content.Items))
	}
	time.Sleep(20 * time.Millisecond)
	b := startRunT(t, uid, p.Plan[0].RunID, s)
	if !b.Run.DeadlineAt.Equal(a.Run.DeadlineAt) || !b.Run.StartedAt.Equal(a.Run.StartedAt) {
		t.Fatalf("restart moved the clock: %v vs %v", b.Run.DeadlineAt, a.Run.DeadlineAt)
	}
	// while run 1 is active, run 2 is still locked
	if w := do(t, "POST", fmt.Sprintf("/api/exam/runs/%d/start", p.Plan[1].RunID), uid, s, map[string]any{}); errCode(w) != "run_locked" {
		t.Fatalf("locked while active: %d %s", w.Code, w.Body)
	}
	// someone else's run: 404
	other := newUser(t, "student")
	if w := do(t, "POST", fmt.Sprintf("/api/exam/runs/%d/start", p.Plan[0].RunID), other, s, map[string]any{}); w.Code != 404 {
		t.Fatalf("foreign run: %d", w.Code)
	}
}

func TestSyncIdempotentAndOrdered(t *testing.T) {
	formID := publishedForm(t, 3)
	uid := newUser(t, "student")
	s := uuid()
	p := startAttempt(t, uid, formID, s)
	run := p.Plan[0].RunID
	c := startRunT(t, uid, run, s)
	i1, i2 := c.Content.Items[0].ID, c.Content.Items[1].ID
	batch := []map[string]any{
		answerOp(1, run, i1, "A", 1000),
		{"seq": 2, "run_id": run, "type": "mark", "payload": map[string]any{"item_id": i1, "on": true}, "elapsed_ms": 1100},
		{"seq": 3, "run_id": run, "type": "eliminate", "payload": map[string]any{"item_id": i2, "ids": []string{"C", "A"}}, "elapsed_ms": 1200},
		answerOp(4, run, i1, "B", 2000),
		{"seq": 5, "run_id": run, "type": "time", "payload": map[string]any{"item_id": i1, "ms": 4000}, "elapsed_ms": 2100},
		{"seq": 6, "run_id": run, "type": "event", "payload": map[string]any{"kind": "focus_lost", "data": map[string]any{}}, "elapsed_ms": 2200},
	}
	r1 := syncT(t, uid, p.AttemptID, s, batch...)
	if r1.AppliedSeq != 6 || len(r1.Rejected) != 0 {
		t.Fatalf("first sync: %+v", r1)
	}
	state := func() string {
		return scalar[string](t, `select coalesce(string_agg(item_id || ':' || coalesce(value::text, 'null') || ':' || marked || ':' ||
			array_to_string(eliminated, ',') || ':' || time_spent_ms || ':' || client_seq, ' ' order by item_id), '') from exam_responses where attempt_id = $1`, p.AttemptID)
	}
	before := state()
	if !strings.Contains(before, `"B":true::4000:5`) || !strings.Contains(before, "A,C") {
		t.Fatalf("state after sync: %s", before)
	}
	// replaying the same batch changes nothing
	r2 := syncT(t, uid, p.AttemptID, s, batch...)
	if r2.AppliedSeq != 6 || state() != before {
		t.Fatalf("replay changed state: %+v %s", r2, state())
	}
	if n := scalar[int](t, "select count(*) from exam_events where attempt_id = $1 and kind = 'focus_lost'", p.AttemptID); n != 1 {
		t.Fatalf("event replayed: %d", n)
	}
	// an older op (lower seq) that arrives late does not overwrite the newer answer
	syncT(t, uid, p.AttemptID, s, answerOp(3, run, i1, "C", 900))
	if state() != before {
		t.Fatalf("stale op applied: %s", state())
	}
	// bad shapes are rejected per op, the batch goes on
	r3 := syncT(t, uid, p.AttemptID, s, answerOp(7, run, i1, "Z", 3000), answerOp(8, run, c.Content.Items[2].ID, "D", 3000),
		answerOp(9, p.Plan[1].RunID, i1, "A", 3000))
	if r3.AppliedSeq != 9 || len(r3.Rejected) != 2 || r3.Rejected[0].Code != "bad_value" || r3.Rejected[1].Code != "run_not_active" {
		t.Fatalf("mixed batch: %+v", r3)
	}
	// submit with unsynced ops → 409 sync_pending; after that the run is submitted once
	if w := do(t, "POST", fmt.Sprintf("/api/exam/runs/%d/submit", run), uid, s, map[string]any{"last_seq": 12}); errCode(w) != "sync_pending" {
		t.Fatalf("flush check: %d %s", w.Code, w.Body)
	}
	out := submitT(t, uid, run, s, 9)
	next := out["next"].(map[string]any)
	if next["kind"] != "section_intro" || int64(next["run_id"].(float64)) != p.Plan[1].RunID {
		t.Fatalf("next: %v", out)
	}
	if strings.Contains(fmt.Sprint(out), "raw_correct") {
		t.Fatal("submit leaks correctness")
	}
	again := submitT(t, uid, run, s, 9)
	if fmt.Sprint(again["next"]) != fmt.Sprint(out["next"]) {
		t.Fatalf("submit not idempotent: %v vs %v", again, out)
	}
	// writes into a submitted run are refused
	if r := syncT(t, uid, p.AttemptID, s, answerOp(10, run, i2, "A", 4000)); len(r.Rejected) != 1 || r.Rejected[0].Code != "run_not_active" {
		t.Fatalf("write after submit: %+v", r)
	}
}

func TestDeadlineGraceAndLateOps(t *testing.T) {
	formID := publishedForm(t, 3)
	uid := newUser(t, "student")
	s := uuid()
	p := startAttempt(t, uid, formID, s)
	run := p.Plan[0].RunID
	c := startRunT(t, uid, run, s)
	i1, i2, i3 := c.Content.Items[0].ID, c.Content.Items[1].ID, c.Content.Items[2].ID

	// the deadline passed 5 minutes ago, but the offline grace (15 min) is still open: queued answers made in time land
	// the tab went offline 70 s into the module (last contact), the deadline passed 5 minutes ago
	exec(t, `update exam_module_runs set started_at = now() - interval '390 seconds', deadline_at = now() - interval '300 seconds',
		writable_until = now() + interval '600 seconds', last_contact_at = now() - interval '320 seconds' where id = $1`, run)
	r := syncT(t, uid, p.AttemptID, s, answerOp(1, run, i1, "A", 80_000), answerOp(2, run, i2, "B", 95_000))
	if r.AppliedSeq != 2 || len(r.Rejected) != 1 || r.Rejected[0].Seq != 2 || r.Rejected[0].Code != "deadline_passed" {
		t.Fatalf("grace sync: %+v", r)
	}
	if n := scalar[int](t, "select count(*) from exam_responses where attempt_id = $1", p.AttemptID); n != 1 {
		t.Fatalf("responses: %d", n)
	}
	if n := scalar[int](t, "select count(*) from exam_events where attempt_id = $1 and kind = 'late_sync_rejected'", p.AttemptID); n != 1 {
		t.Fatalf("late event: %d", n)
	}

	// the database enforces the clock: past writable_until an app_user update affects 0 rows (no error)
	exec(t, "update exam_module_runs set writable_until = now() - interval '1 second' where id = $1", run)
	err := db.WithUser(ctxb(), uid, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctxb(), `update exam_responses set value = '"E"' where attempt_id = $1 and item_id = $2`, p.AttemptID, i1)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 0 {
			t.Fatalf("RLS let a late write through: %d rows", tag.RowsAffected())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// through the API the lazy expiry closes the run first: the op is refused, the value unchanged
	r = syncT(t, uid, p.AttemptID, s, answerOp(3, run, i3, "C", 1000), answerOp(4, run, i1, "E", 1000))
	if len(r.Rejected) != 2 || r.Rejected[0].Code != "offline_grace_over" {
		t.Fatalf("after grace: %+v", r)
	}
	if v := scalar[string](t, "select value::text from exam_responses where attempt_id = $1 and item_id = $2", p.AttemptID, i1); v != `"A"` {
		t.Fatalf("value changed after grace: %s", v)
	}
	// the run is expired and graded; a time_up event is logged; section 2 can start now
	st := scalar[string](t, "select status from exam_module_runs where id = $1", run)
	graded := scalar[int](t, "select count(*) from exam_responses where run_id = $1 and graded_at is not null", run)
	if st != "expired" || graded != 1 {
		t.Fatalf("expired run: %s graded=%d", st, graded)
	}
	startRunT(t, uid, p.Plan[1].RunID, s)
}

func TestLazyExpiryOnGetAndCronFinalize(t *testing.T) {
	formID := publishedForm(t, 3)
	uid := newUser(t, "student")
	s := uuid()
	p := startAttempt(t, uid, formID, s)
	c := startRunT(t, uid, p.Plan[0].RunID, s)
	syncT(t, uid, p.AttemptID, s, answerOp(1, p.Plan[0].RunID, c.Content.Items[0].ID, fixtureKey(0), 1000))
	exec(t, `update exam_module_runs set deadline_at = now() - interval '20 minutes', writable_until = now() - interval '5 minutes'
		where id = $1`, p.Plan[0].RunID)
	// any GET runs the expiry: the state shows the run expired and graded
	w := do(t, "GET", fmt.Sprintf("/api/exam/attempts/%d", p.AttemptID), uid, "", nil)
	if w.Code != 200 {
		t.Fatalf("state: %d %s", w.Code, w.Body)
	}
	v := decode[struct {
		Runs []struct {
			Status string `json:"status"`
		} `json:"runs"`
		Attempt struct {
			Status string `json:"status"`
		} `json:"attempt"`
		ServerNow string `json:"server_now"`
	}](t, w)
	if v.Runs[0].Status != "expired" || v.Runs[1].Status != "pending" || v.Attempt.Status != "in_progress" || v.ServerNow == "" {
		t.Fatalf("after lazy expiry: %+v", v)
	}
	if raw := scalar[float64](t, "select raw_correct::float8 from exam_module_runs where id = $1", p.Plan[0].RunID); raw != 1 {
		t.Fatalf("raw_correct %v", raw)
	}

	// nobody opens the attempt again: section 2 expires too and the cron finalises it
	startRunT(t, uid, p.Plan[1].RunID, s)
	exec(t, `update exam_module_runs set deadline_at = now() - interval '20 minutes', writable_until = now() - interval '5 minutes'
		where id = $1`, p.Plan[1].RunID)
	if w := do(t, "GET", "/api/cron/exam", 0, "", nil); w.Code != 401 {
		t.Fatalf("cron without secret: %d", w.Code)
	}
	w = doCron(t)
	st := decode[CronStats](t, w)
	if st.Expired < 1 || st.Finalized < 1 {
		t.Fatalf("cron stats: %+v", st)
	}
	if got := scalar[string](t, "select status from exam_attempts where id = $1", p.AttemptID); got != "scored" {
		t.Fatalf("attempt after cron: %s", got)
	}
	if n := scalar[int](t, "select count(*) from exam_scores where attempt_id = $1", p.AttemptID); n != 3 {
		t.Fatalf("scores: %d", n)
	}
}

func doCron(t *testing.T) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("GET", "/api/cron/exam", nil)
	r.Header.Set("Authorization", "Bearer exam-cron-secret")
	w := httptest.NewRecorder()
	handler().ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("cron: %d %s", w.Code, w.Body)
	}
	return w
}

func TestSessionTakenAndTakeover(t *testing.T) {
	formID := publishedForm(t, 3)
	uid := newUser(t, "student")
	tab1, tab2 := uuid(), uuid()
	p := startAttempt(t, uid, formID, tab1)
	c := startRunT(t, uid, p.Plan[0].RunID, tab1)
	op := answerOp(1, p.Plan[0].RunID, c.Content.Items[0].ID, "A", 500)
	w := do(t, "POST", fmt.Sprintf("/api/exam/attempts/%d/sync", p.AttemptID), uid, tab2, map[string]any{"ops": []any{op}})
	if w.Code != 409 || errCode(w) != "session_taken" {
		t.Fatalf("second tab write: %d %s", w.Code, w.Body)
	}
	if w := do(t, "POST", fmt.Sprintf("/api/exam/attempts/%d/takeover", p.AttemptID), uid, "", map[string]any{"session_id": tab2}); w.Code != 200 {
		t.Fatalf("takeover: %d %s", w.Code, w.Body)
	}
	if w := do(t, "POST", fmt.Sprintf("/api/exam/attempts/%d/sync", p.AttemptID), uid, tab1, map[string]any{"ops": []any{op}}); errCode(w) != "session_taken" {
		t.Fatalf("old tab after takeover: %d %s", w.Code, w.Body)
	}
	if w := do(t, "POST", fmt.Sprintf("/api/exam/runs/%d/submit", p.Plan[0].RunID), uid, tab1, map[string]any{}); errCode(w) != "session_taken" {
		t.Fatalf("old tab submit: %d %s", w.Code, w.Body)
	}
	if r := syncT(t, uid, p.AttemptID, tab2, op); r.AppliedSeq != 1 {
		t.Fatalf("new tab: %+v", r)
	}
	if n := scalar[int](t, "select count(*) from exam_events where attempt_id = $1 and kind = 'takeover'", p.AttemptID); n != 1 {
		t.Fatalf("takeover event: %d", n)
	}
	// a reload in the new tab resumes the same content, answers and deadline
	w = do(t, "GET", fmt.Sprintf("/api/exam/attempts/%d", p.AttemptID), uid, tab2, nil)
	v := decode[struct {
		SessionOK bool `json:"session_ok"`
		Current   struct {
			Run struct {
				DeadlineAt time.Time `json:"deadline_at"`
			} `json:"run"`
			Content Content `json:"content"`
		} `json:"current"`
		Responses []responseView `json:"responses"`
		LastSeq   int64          `json:"last_seq"`
	}](t, w)
	if !v.SessionOK || !v.Current.Run.DeadlineAt.Equal(c.Run.DeadlineAt) || len(v.Current.Content.Items) != 3 || len(v.Responses) != 1 || v.LastSeq != 1 {
		t.Fatalf("resume: %s", w.Body)
	}
}

// keyMarkers are strings that would only appear if a key or rationale leaked.
var keyMarkers = []string{"LEAK-", `"answer"`, `"answers"`, `"accept"`, "is_correct", "credit", "raw_correct", "explanation",
	"qa_flags", "review_status"}

func TestNoKeyLeakBeforeFinish(t *testing.T) {
	formID := publishedForm(t, 3)
	uid := newUser(t, "student")
	s := uuid()
	p := startAttempt(t, uid, formID, s)
	// before start: no item of either module is visible, through RLS or the API
	mod1 := scalar[int64](t, "select module_id from exam_module_runs where id = $1", p.Plan[0].RunID)
	mod2 := scalar[int64](t, "select module_id from exam_module_runs where id = $1", p.Plan[1].RunID)
	count := func(sql string, args ...any) int {
		var n int
		if err := db.WithUser(ctxb(), uid, func(tx pgx.Tx) error { return tx.QueryRow(ctxb(), sql, args...).Scan(&n) }); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count("select count(*) from exam_items where module_id = $1", mod1); n != 0 {
		t.Fatalf("items of an unstarted module: %d", n)
	}
	if w := do(t, "GET", fmt.Sprintf("/api/exam/runs/%d/content", p.Plan[0].RunID), uid, "", nil); w.Code != 409 {
		t.Fatalf("content before start: %d", w.Code)
	}
	c := startRunT(t, uid, p.Plan[0].RunID, s)
	if n := count("select count(*) from exam_items where module_id = $1", mod1); n != 3 {
		t.Fatalf("items after start: %d", n)
	}
	if n := count("select count(*) from exam_items where module_id = $1", mod2); n != 0 {
		t.Fatalf("items of section 2 leaked: %d", n)
	}
	// keys are never readable by a student (RLS: admins only)
	if n := count("select count(*) from exam_item_keys where form_id = $1", formID); n != 0 {
		t.Fatalf("student reads keys: %d", n)
	}
	syncT(t, uid, p.AttemptID, s, answerOp(1, p.Plan[0].RunID, c.Content.Items[0].ID, "A", 100))
	bodies := map[string]string{}
	bodies["start"] = do(t, "POST", fmt.Sprintf("/api/exam/runs/%d/start", p.Plan[0].RunID), uid, s, map[string]any{}).Body.String()
	bodies["content"] = do(t, "GET", fmt.Sprintf("/api/exam/runs/%d/content", p.Plan[0].RunID), uid, "", nil).Body.String()
	bodies["state"] = do(t, "GET", fmt.Sprintf("/api/exam/attempts/%d", p.AttemptID), uid, "", nil).Body.String()
	bodies["submit"] = do(t, "POST", fmt.Sprintf("/api/exam/runs/%d/submit", p.Plan[0].RunID), uid, s, map[string]any{"last_seq": 1}).Body.String()
	bodies["state2"] = do(t, "GET", fmt.Sprintf("/api/exam/attempts/%d", p.AttemptID), uid, "", nil).Body.String()
	for name, body := range bodies {
		for _, m := range keyMarkers {
			if strings.Contains(body, m) {
				t.Fatalf("%s leaks %q: %s", name, m, body)
			}
		}
		// the stored key objects themselves
		var keys []string
		_ = db.Tx(ctxb(), func(tx pgx.Tx) error {
			rows, _ := tx.Query(ctxb(), "select key::text from exam_item_keys where form_id = $1", formID)
			defer rows.Close()
			for rows.Next() {
				var k string
				_ = rows.Scan(&k)
				keys = append(keys, k)
			}
			return nil
		})
		for _, k := range keys {
			if strings.Contains(body, k) {
				t.Fatalf("%s contains key %s", name, k)
			}
		}
	}
	// review and result stay closed until the attempt is finished
	for _, path := range []string{"review", "result", fmt.Sprintf("review/items/%d", c.Content.Items[0].ID)} {
		if w := do(t, "GET", fmt.Sprintf("/api/exam/attempts/%d/%s", p.AttemptID, path), uid, "", nil); w.Code != 403 || errCode(w) != "not_finished" {
			t.Fatalf("%s before finish: %d %s", path, w.Code, w.Body)
		}
	}
}

func TestRLSIsolation(t *testing.T) {
	formID := publishedForm(t, 3)
	a, b := newUser(t, "student"), newUser(t, "student")
	s := uuid()
	p := startAttempt(t, a, formID, s)
	c := startRunT(t, a, p.Plan[0].RunID, s)
	syncT(t, a, p.AttemptID, s, answerOp(1, p.Plan[0].RunID, c.Content.Items[0].ID, "A", 100))
	exec(t, `insert into exam_annotations (attempt_id, user_id, client_id, item_id, kind, anchor)
		values ($1, $2, $3::uuid, $4, 'highlight', '{"p1":0,"o1":0,"p2":0,"o2":3,"quote":"Que"}')`, p.AttemptID, a, uuid(), c.Content.Items[0].ID)
	for _, q := range []string{
		"select count(*) from exam_attempts where id = $1",
		"select count(*) from exam_responses where attempt_id = $1",
		"select count(*) from exam_annotations where attempt_id = $1",
		"select count(*) from exam_module_runs where attempt_id = $1",
	} {
		var mine, theirs int
		_ = db.WithUser(ctxb(), a, func(tx pgx.Tx) error { return tx.QueryRow(ctxb(), q, p.AttemptID).Scan(&mine) })
		_ = db.WithUser(ctxb(), b, func(tx pgx.Tx) error { return tx.QueryRow(ctxb(), q, p.AttemptID).Scan(&theirs) })
		if mine == 0 || theirs != 0 {
			t.Fatalf("%s: owner %d, other %d", q, mine, theirs)
		}
	}
	// B cannot write into A's run even with the right ids (RLS insert check)
	mod := scalar[int64](t, "select module_id from exam_module_runs where id = $1", p.Plan[0].RunID)
	err := db.WithUser(ctxb(), b, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctxb(), `insert into exam_responses (attempt_id, item_id, run_id, module_id, value)
			values ($1, $2, $3, $4, '"B"')`, p.AttemptID, c.Content.Items[1].ID, p.Plan[0].RunID, mod)
		return err
	})
	if err == nil {
		t.Fatal("foreign insert accepted")
	}
	// and the student cannot rewrite grading columns of their own rows (column grants)
	err = db.WithUser(ctxb(), a, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctxb(), "update exam_responses set credit = 1 where attempt_id = $1", p.AttemptID)
		return err
	})
	if err == nil {
		t.Fatal("student updated credit")
	}
	for _, path := range []string{"", "/review", "/result"} {
		if w := do(t, "GET", fmt.Sprintf("/api/exam/attempts/%d%s", p.AttemptID, path), b, "", nil); w.Code != 404 {
			t.Fatalf("B reads A's attempt%s: %d", path, w.Code)
		}
	}
	if w := do(t, "POST", fmt.Sprintf("/api/exam/attempts/%d/takeover", p.AttemptID), b, "", map[string]any{"session_id": uuid()}); w.Code != 404 {
		t.Fatalf("B takes over A's attempt: %d", w.Code)
	}
}

// TestLinearFullFlow: a two-module linear SAT-style form scored with a test scale table (200 + 20 × raw):
// 13/30 RW + 17/30 Math → 460 + 540 = 1000; review opens after finish; errata changes a past score via the job.
func TestLinearFullFlowScaleReviewErrata(t *testing.T) {
	formID := publishedForm(t, 30)
	exec(t, `insert into exam_scale_tables (exam_id, section_kind, route, version, raw, scaled, source)
		select e.id, k, '-', 1, r, 200 + 20 * r, 'test curve' from exams e, unnest(array['rw', 'math']) k, generate_series(0, 30) r
		where e.code = 'sat' on conflict do nothing`)
	uid := newUser(t, "student")
	s := uuid()
	p := startAttempt(t, uid, formID, s)
	var seqN int64
	answer := func(run int64, items []ItemView, correct int) {
		var ops []map[string]any
		for i, it := range items {
			v := fixtureKey(i)
			if i >= correct {
				v = fixtureKey(i + 1) // a different letter: wrong
			}
			seqN++
			ops = append(ops, answerOp(seqN, run, it.ID, v, 1000))
		}
		if r := syncT(t, uid, p.AttemptID, s, ops...); len(r.Rejected) != 0 {
			t.Fatalf("sync: %+v", r)
		}
	}
	c1 := startRunT(t, uid, p.Plan[0].RunID, s)
	answer(p.Plan[0].RunID, c1.Content.Items, 13)
	submitT(t, uid, p.Plan[0].RunID, s, seqN)
	c2 := startRunT(t, uid, p.Plan[1].RunID, s)
	answer(p.Plan[1].RunID, c2.Content.Items[:29], 17) // the last one left blank
	out := submitT(t, uid, p.Plan[1].RunID, s, seqN)
	if next := out["next"].(map[string]any); next["kind"] != "finished" || next["attempt_status"] != "scored" {
		t.Fatalf("after last submit: %v", out)
	}
	w := do(t, "GET", fmt.Sprintf("/api/exam/attempts/%d/result", p.AttemptID), uid, "", nil)
	if w.Code != 200 {
		t.Fatalf("result: %d %s", w.Code, w.Body)
	}
	res := decode[struct {
		Scores  []scoreView `json:"scores"`
		Overall scoreView   `json:"overall"`
		Disc    string      `json:"disclaimer"`
	}](t, w)
	if len(res.Scores) != 2 || *res.Scores[0].Scaled != 460 || *res.Scores[1].Scaled != 540 || *res.Overall.Scaled != 1000 ||
		*res.Scores[0].RawMax != 30 || !res.Overall.Estimate || res.Disc != Disclaimer {
		t.Fatalf("result: %s", w.Body)
	}
	// review table: keys visible now, filter wrong / skipped
	w = do(t, "GET", fmt.Sprintf("/api/exam/attempts/%d/review?filter=wrong&section=rw", p.AttemptID), uid, "", nil)
	rows := decode[struct {
		Rows []reviewRow `json:"rows"`
	}](t, w).Rows
	if len(rows) != 17 || string(rows[0].Correct) != fmt.Sprintf("%q", fixtureKey(13)) {
		t.Fatalf("review wrong: %d %s", len(rows), w.Body)
	}
	w = do(t, "GET", fmt.Sprintf("/api/exam/attempts/%d/review?filter=skipped", p.AttemptID), uid, "", nil)
	if n := len(decode[struct {
		Rows []reviewRow `json:"rows"`
	}](t, w).Rows); n != 1 {
		t.Fatalf("skipped: %d", n)
	}
	w = do(t, "GET", fmt.Sprintf("/api/exam/attempts/%d/review/items/%d?lang=kk", p.AttemptID, c1.Content.Items[0].ID), uid, "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "LEAK-kk-rw-0") || !strings.Contains(w.Body.String(), "LEAK-en-rw-0") {
		t.Fatalf("review item: %d %s", w.Code, w.Body)
	}
	// errata: item 14 of RW (answered with fixtureKey(14)) now has that letter as its key → +1 raw, 480 scaled
	admin := newUser(t, "admin")
	target := c1.Content.Items[13].ID
	w = do(t, "POST", fmt.Sprintf("/api/admin/exam/items/%d/errata", target), admin, "", map[string]any{
		"key": map[string]any{"answer": fixtureKey(14)}, "note": "book errata p.3"})
	if w.Code != 200 {
		t.Fatalf("errata: %d %s", w.Code, w.Body)
	}
	doCron(t)
	if got := scalar[float64](t, "select scaled::float8 from exam_scores where attempt_id = $1 and section_kind = 'rw'", p.AttemptID); got != 480 {
		t.Fatalf("after errata: %v", got)
	}
	if got := scalar[float64](t, "select scaled::float8 from exam_scores where attempt_id = $1 and section_kind = 'overall'", p.AttemptID); got != 1020 {
		t.Fatalf("overall after errata: %v", got)
	}
	// history lists the attempt with its headline score
	w = do(t, "GET", "/api/exam/attempts", uid, "", nil)
	if !strings.Contains(w.Body.String(), `"headline_score":1020`) {
		t.Fatalf("history: %s", w.Body)
	}
}

func TestFeatureOffAndCatalog(t *testing.T) {
	formID := publishedForm(t, 3)
	uid := newUser(t, "student")
	w := do(t, "GET", "/api/exam/catalog?exam=sat", uid, "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), fmt.Sprintf(`"id":%d`, formID)) {
		t.Fatalf("catalog: %d %s", w.Code, w.Body)
	}
	if w := do(t, "GET", fmt.Sprintf("/api/exam/forms/%d", formID), 0, "", nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"minutes":1`) {
		t.Fatalf("overview: %d %s", w.Code, w.Body)
	}
	t.Setenv("FEATURE_EXAMSIM", "false")
	for _, path := range []string{"/api/exam/catalog", "/api/admin/exam/forms", "/api/cron/exam"} {
		if w := do(t, "GET", path, uid, "", nil); w.Code != 404 {
			t.Fatalf("%s with the flag off: %d", path, w.Code)
		}
	}
}
