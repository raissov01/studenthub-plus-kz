package exam

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

// Permanent probes for the review of b06c61c (P1–P5) and the other fixes (6–10).

func asStudent(t *testing.T, uid int64, sql string, args ...any) error {
	t.Helper()
	return db.WithUser(ctxb(), uid, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctxb(), sql, args...)
		if err != nil {
			return err
		}
		rows.Close()
		return rows.Err()
	})
}

// P1: elapsed_ms is required and monotonic; after the deadline only ops made after the last contact count, and an
// accepted late op is logged and flagged on the result.
func TestP1LateSyncCheat(t *testing.T) {
	formID := publishedForm(t, 3)
	uid := newUser(t, "student")
	s := uuid()
	p := startAttempt(t, uid, formID, s)
	run := p.Plan[0].RunID
	c := startRunT(t, uid, run, s)
	i1, i2, i3 := c.Content.Items[0].ID, c.Content.Items[1].ID, c.Content.Items[2].ID
	r := syncT(t, uid, p.AttemptID, s, answerOp(1, run, i1, "A", 0), answerOp(2, run, i1, "A", -5))
	if len(r.Rejected) != 2 || r.Rejected[0].Code != "bad_elapsed" || r.Rejected[1].Code != "bad_elapsed" {
		t.Fatalf("missing/negative elapsed: %+v", r)
	}
	syncT(t, uid, p.AttemptID, s, answerOp(3, run, i1, "A", 30_000))
	// a newer op whose own clock is older than an applied one
	if r := syncT(t, uid, p.AttemptID, s, answerOp(4, run, i2, "A", 10_000)); len(r.Rejected) != 1 || r.Rejected[0].Code != "bad_elapsed" {
		t.Fatalf("decreasing elapsed: %+v", r)
	}
	// the student was online until 60 s into the module, then the deadline passed (grace still open)
	exec(t, `update exam_module_runs set started_at = now() - interval '200 seconds', deadline_at = now() - interval '110 seconds',
		writable_until = now() + interval '700 seconds', last_contact_at = now() - interval '140 seconds' where id = $1`, run)
	// one reconnect flush: the cheat (an answer stamped before the last contact) is refused, genuine offline work
	// made after it (70 s, within 90 + 2 s) is accepted, logged and flagged
	r = syncT(t, uid, p.AttemptID, s, answerOp(5, run, i2, "B", 40_000), answerOp(6, run, i3, "C", 70_000))
	if r.AppliedSeq != 6 || len(r.Rejected) != 1 || r.Rejected[0].Seq != 5 || r.Rejected[0].Code != "deadline_passed" {
		t.Fatalf("reconnect flush: %+v", r)
	}
	if n := scalar[int](t, "select count(*) from exam_events where attempt_id = $1 and kind = 'late_sync_accepted'", p.AttemptID); n != 1 {
		t.Fatalf("late_sync_accepted events: %d", n)
	}
	// that sync was a contact: a second late batch with older offline work is now refused
	if r := syncT(t, uid, p.AttemptID, s, answerOp(7, run, i2, "D", 75_000)); len(r.Rejected) != 1 || r.Rejected[0].Code != "deadline_passed" {
		t.Fatalf("second late batch: %+v", r)
	}
	if w := do(t, "POST", fmt.Sprintf("/api/exam/attempts/%d/finish", p.AttemptID), uid, s, nil); w.Code != 200 {
		t.Fatalf("finish: %d %s", w.Code, w.Body)
	}
	w := do(t, "GET", fmt.Sprintf("/api/exam/attempts/%d/result", p.AttemptID), uid, "", nil)
	if !strings.Contains(w.Body.String(), `"late_sync_accepted":1`) {
		t.Fatalf("result not flagged: %s", w.Body)
	}
}

// P2: runner writes are budgeted per user, not per IP; origin and block checks stay.
func TestP2RunnerWriteGuard(t *testing.T) {
	formID := publishedForm(t, 3)
	t.Setenv("RATE_WRITE_PER_MIN", "0") // auth.Write's shared budget exhausted: the runner routes must not care
	students := []int64{newUser(t, "student"), newUser(t, "student"), newUser(t, "student")}
	t.Setenv("RATE_WRITE_PER_MIN", "100000")
	var plans []plan
	sessions := []string{uuid(), uuid(), uuid()}
	for i, uid := range students {
		plans = append(plans, startAttempt(t, uid, formID, sessions[i]))
	}
	t.Setenv("RATE_WRITE_PER_MIN", "0")
	send := func(uid int64, path, session, origin string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, strings.NewReader(`{}`))
		r.Header.Set("Origin", origin)
		r.Header.Set("X-Real-Ip", "203.0.113.7") // one NAT for the whole class
		r.Header.Set(SessionHeader, session)
		sign(t, r, uid)
		w := httptest.NewRecorder()
		handler().ServeHTTP(w, r)
		return w
	}
	for i, uid := range students {
		if w := send(uid, fmt.Sprintf("/api/exam/runs/%d/start", plans[i].Plan[0].RunID), sessions[i], "https://studenthub-plus-kz.vercel.app"); w.Code != 200 {
			t.Fatalf("student %d behind the NAT: %d %s", i, w.Code, w.Body)
		}
	}
	if w := send(students[0], fmt.Sprintf("/api/exam/attempts/%d/sync", plans[0].AttemptID), sessions[0], "https://hostile.invalid"); w.Code != 403 || errCode(w) != "bad_origin" {
		t.Fatalf("hostile origin: %d %s", w.Code, w.Body)
	}
	t.Setenv("EXAM_SYNC_PER_MIN", "2")
	codes := []int{}
	for k := 0; k < 3; k++ {
		codes = append(codes, send(students[1], fmt.Sprintf("/api/exam/attempts/%d/sync", plans[1].AttemptID), sessions[1], "http://localhost").Code)
	}
	if codes[2] != 429 {
		t.Fatalf("per-user budget: %v", codes)
	}
	if w := send(students[2], fmt.Sprintf("/api/exam/attempts/%d/sync", plans[2].AttemptID), sessions[2], "http://localhost"); w.Code != 200 {
		t.Fatalf("another user from the same IP: %d %s", w.Code, w.Body)
	}
	t.Setenv("EXAM_SYNC_PER_MIN", "100000")
	exec(t, "insert into user_blocks (user_id, reason, blocked_by) values ($1, 'probe', $1)", students[2])
	if w := send(students[2], fmt.Sprintf("/api/exam/attempts/%d/sync", plans[2].AttemptID), sessions[2], "http://localhost"); w.Code != 403 || errCode(w) != "account_restricted" {
		t.Fatalf("blocked user: %d %s", w.Code, w.Body)
	}
	if w := send(0, fmt.Sprintf("/api/exam/attempts/%d/sync", plans[2].AttemptID), sessions[2], "http://localhost"); w.Code != 401 {
		t.Fatalf("signed out: %d", w.Code)
	}
}

// P3: idempotency per item and field; a reordered delivery lands, a stale one is reported, never dropped silently.
func TestP3PerFieldIdempotency(t *testing.T) {
	formID := publishedForm(t, 3)
	uid := newUser(t, "student")
	s := uuid()
	p := startAttempt(t, uid, formID, s)
	run := p.Plan[0].RunID
	c := startRunT(t, uid, run, s)
	i1, i2 := c.Content.Items[0].ID, c.Content.Items[1].ID
	syncT(t, uid, p.AttemptID, s, answerOp(5, run, i1, "B", 5000))
	// seq 3 (another item) arrives after seq 5: it must land
	if r := syncT(t, uid, p.AttemptID, s, answerOp(3, run, i2, "C", 3000)); len(r.Rejected) != 0 || r.AppliedSeq != 5 {
		t.Fatalf("reordered op: %+v", r)
	}
	if v := scalar[string](t, "select value::text from exam_responses where attempt_id = $1 and item_id = $2", p.AttemptID, i2); v != `"C"` {
		t.Fatalf("reordered answer lost: %s", v)
	}
	// seq 4 for the same item's answer is older than the applied seq 5: reported stale, value kept
	if r := syncT(t, uid, p.AttemptID, s, answerOp(4, run, i1, "D", 4000)); len(r.Rejected) != 1 || r.Rejected[0].Code != "stale" {
		t.Fatalf("stale answer: %+v", r)
	}
	// a late mark (seq 4) on the same item is not blocked by the newer answer seq
	mark := map[string]any{"seq": 4, "run_id": run, "type": "mark", "payload": map[string]any{"item_id": i1, "on": true}, "elapsed_ms": 4000}
	if r := syncT(t, uid, p.AttemptID, s, mark); len(r.Rejected) != 0 {
		t.Fatalf("late mark: %+v", r)
	}
	got := scalar[string](t, "select value::text || ':' || marked from exam_responses where attempt_id = $1 and item_id = $2", p.AttemptID, i1)
	if got != `"B":true` {
		t.Fatalf("item 1: %s", got)
	}
	// time ops are additive: a replay must not count twice
	tm := map[string]any{"seq": 6, "run_id": run, "type": "time", "payload": map[string]any{"item_id": i1, "ms": 1500}, "elapsed_ms": 6000}
	syncT(t, uid, p.AttemptID, s, tm)
	if r := syncT(t, uid, p.AttemptID, s, tm); len(r.Rejected) != 1 || r.Rejected[0].Code != "stale" {
		t.Fatalf("time replay: %+v", r)
	}
	if ms := scalar[int](t, "select time_spent_ms from exam_responses where attempt_id = $1 and item_id = $2", p.AttemptID, i1); ms != 1500 {
		t.Fatalf("time counted twice: %d", ms)
	}
}

// P4: grading columns are not readable by app_user; the export shows credit only once the attempt is finished.
func TestP4GradingColumnsHidden(t *testing.T) {
	formID := publishedForm(t, 3)
	uid := newUser(t, "student")
	s := uuid()
	p := startAttempt(t, uid, formID, s)
	c := startRunT(t, uid, p.Plan[0].RunID, s)
	syncT(t, uid, p.AttemptID, s, answerOp(1, p.Plan[0].RunID, c.Content.Items[0].ID, fixtureKey(0), 1000))
	submitT(t, uid, p.Plan[0].RunID, s, 1)
	for _, q := range []string{
		"select credit from exam_responses where attempt_id = $1",
		"select is_correct from exam_responses where attempt_id = $1",
		"select * from exam_responses where attempt_id = $1",
		"select raw_correct from exam_module_runs where attempt_id = $1",
	} {
		if err := asStudent(t, uid, q, p.AttemptID); err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Fatalf("%s: %v", q, err)
		}
	}
	credits := func() int {
		var n int
		if err := db.WithUser(ctxb(), uid, func(tx pgx.Tx) error {
			return tx.QueryRow(ctxb(), "select count(credit) from app_exam_finished_credits($1)", p.AttemptID).Scan(&n)
		}); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := credits(); n != 0 {
		t.Fatalf("credits while in progress: %d", n)
	}
	// the /api/me/export section query itself, as the student
	export := func() string {
		var out string
		_ = db.WithUser(ctxb(), uid, func(tx pgx.Tx) error {
			return tx.QueryRow(ctxb(), `select coalesce((select jsonb_agg(jsonb_build_object('credit', c.credit)) from exam_responses r
				left join app_exam_finished_credits(r.attempt_id) c on c.item_id = r.item_id where r.attempt_id = $1), '[]')::text`, p.AttemptID).Scan(&out)
		})
		return out
	}
	if e := export(); strings.Contains(e, `"credit": 1`) {
		t.Fatalf("export leaks credit mid-attempt: %s", e)
	}
	do(t, "POST", fmt.Sprintf("/api/exam/attempts/%d/finish", p.AttemptID), uid, s, nil)
	if n := credits(); n != 1 {
		t.Fatalf("credits after finish: %d", n)
	}
	if e := export(); !strings.Contains(e, `"credit": 1`) {
		t.Fatalf("export after finish: %s", e)
	}
	// someone else never gets them
	other := newUser(t, "student")
	var n int
	_ = db.WithUser(ctxb(), other, func(tx pgx.Tx) error {
		return tx.QueryRow(ctxb(), "select count(*) from app_exam_finished_credits($1)", p.AttemptID).Scan(&n)
	})
	if n != 0 {
		t.Fatalf("foreign credits: %d", n)
	}
}

// P5: abandoning before a module starts must not open that module's items, keys or rationales in review.
func TestP5ReviewHidesUnstartedModules(t *testing.T) {
	formID := publishedForm(t, 3)
	uid := newUser(t, "student")
	s := uuid()
	p := startAttempt(t, uid, formID, s)
	startRunT(t, uid, p.Plan[0].RunID, s)
	if w := do(t, "POST", fmt.Sprintf("/api/exam/attempts/%d/abandon", p.AttemptID), uid, s, nil); w.Code != 200 {
		t.Fatalf("abandon: %d %s", w.Code, w.Body)
	}
	w := do(t, "GET", fmt.Sprintf("/api/exam/attempts/%d/review", p.AttemptID), uid, "", nil)
	rows := decode[struct {
		Rows []reviewRow `json:"rows"`
	}](t, w).Rows
	if len(rows) != 3 || strings.Contains(w.Body.String(), `"section":"math"`) {
		t.Fatalf("review of an abandoned attempt: %s", w.Body)
	}
	unseen := scalar[int64](t, `select i.id from exam_items i join exam_module_runs r on r.module_id = i.module_id
		where r.id = $1 order by i.position limit 1`, p.Plan[1].RunID)
	w = do(t, "GET", fmt.Sprintf("/api/exam/attempts/%d/review/items/%d", p.AttemptID, unseen), uid, "", nil)
	if w.Code != 404 || strings.Contains(w.Body.String(), "LEAK-") {
		t.Fatalf("item of a never-started module: %d %s", w.Code, w.Body)
	}
}

// 6: passage and template HTML is allow-listed and numbered at import.
func TestSanitizeHTML(t *testing.T) {
	in := `<p onclick="x()">Hi <a href="javascript:alert(1)">link</a><script>alert(1)</script></p>` +
		`<img src=x onerror=alert(1)><img data-asset="fig-1" src="//evil"><h3 style="x">T</h3><iframe src="//e"></iframe>` +
		`<table><tr><td colspan="2" class="c">1</td></tr></table><svg><script>a()</script></svg>`
	out := SanitizeHTML(in, true)
	for _, bad := range []string{"onclick", "javascript", "script", "onerror", "src=", "style", "iframe", "class", "svg", "<a"} {
		if strings.Contains(out, bad) {
			t.Fatalf("sanitised output keeps %q: %s", bad, out)
		}
	}
	for _, want := range []string{`<p data-p="1">Hi link</p>`, `<img data-asset="fig-1">`, `<h3 data-p="2">T</h3>`, `<td colspan="2" data-p="3">1</td>`} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %s", want, out)
		}
	}
	if got := SanitizeHTML("The museum opens at {{q:12}} &amp; <b>closes</b>", false); got != "The museum opens at {{q:12}} &amp; closes" {
		t.Fatalf("template: %s", got)
	}
	// through the importer
	b := fixture(fmt.Sprintf("xss-%d", time.Now().UnixNano()%1e9), 3)
	b.Sections[0].Modules[0].Stimuli = []BundleStim{{Ref: "p1", Kind: "passage", BodyHTML: `<p>A<script>x</script></p><p onmouseover=y>B</p>`}}
	b.Sections[0].Modules[0].Groups[0].Stimulus = "p1"
	b.Sections[0].Modules[0].Groups[0].TemplateHTML = `<p>x <img src=x onerror=y></p>`
	var formID int64
	if err := db.Tx(ctxb(), func(tx pgx.Tx) error {
		var err error
		formID, _, err = Import(ctxb(), tx, b, nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if body := scalar[string](t, "select body_html from exam_stimuli where form_id = $1", formID); body != `<p data-p="1">A</p><p data-p="2">B</p>` {
		t.Fatalf("stored passage: %s", body)
	}
	if tpl := scalar[string](t, "select template_html from exam_groups where form_id = $1 order by id limit 1", formID); tpl != `<p>x </p>` {
		t.Fatalf("stored template: %s", tpl)
	}
}

// 7: key-check approves only the version the reviewer saw.
func TestKeyCheckVersionConflict(t *testing.T) {
	admin := newUser(t, "admin")
	var formID int64
	if err := db.Tx(ctxb(), func(tx pgx.Tx) error {
		var err error
		formID, _, err = Import(ctxb(), tx, fixture(fmt.Sprintf("kc-%d", time.Now().UnixNano()%1e9), 3), nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	item := scalar[int64](t, "select id from exam_items where form_id = $1 order by id limit 1", formID)
	seen := scalar[time.Time](t, "select updated_at from exam_items where id = $1", item)
	// another admin edits the key meanwhile
	do(t, "PATCH", fmt.Sprintf("/api/admin/exam/items/%d", item), admin, "", map[string]any{"key": map[string]any{"answer": "E"}, "updated_at": seen})
	w := do(t, "POST", fmt.Sprintf("/api/admin/exam/items/%d/key-check", item), admin, "", map[string]any{"updated_at": seen})
	if w.Code != 409 || errCode(w) != "version_conflict" {
		t.Fatalf("stale key-check: %d %s", w.Code, w.Body)
	}
	if w := do(t, "POST", fmt.Sprintf("/api/admin/exam/items/%d/key-check", item), admin, "", map[string]any{}); w.Code != 400 {
		t.Fatalf("key-check without updated_at: %d", w.Code)
	}
	keyCheckT(t, admin, item)
}

// 8: content cannot be moved out of (or into) a published form.
func TestFrozenGuardBothSides(t *testing.T) {
	pub := publishedForm(t, 3)
	var draft int64
	if err := db.Tx(ctxb(), func(tx pgx.Tx) error {
		var err error
		draft, _, err = Import(ctxb(), tx, fixture(fmt.Sprintf("fz-%d", time.Now().UnixNano()%1e9), 3), nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"update exam_sections set form_id = $2 where form_id = $1 and position = 1", // out of the published form
		"update exam_sections set form_id = $1 where form_id = $2 and position = 1", // into it
	} {
		err := db.Tx(ctxb(), func(tx pgx.Tx) error { _, err := tx.Exec(ctxb(), q, pub, draft); return err })
		if _, msg := pgCode(err); msg != "exam_form_frozen" {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

// 9: an errata re-arm while the old rescore runs is not marked done by the old run.
func TestJobGeneration(t *testing.T) {
	testdb.Need(t)
	ref := time.Now().UnixNano() % 1e9
	exec(t, "insert into exam_jobs (kind, ref_id, run_after) values ('explain_item', $1, now() - interval '1 day')", ref)
	var j claimedJob
	for {
		c, ok, err := claimJob(ctxb())
		if err != nil || !ok {
			t.Fatalf("claim: %v %v", ok, err)
		}
		if c.ref == ref {
			j = c
			break
		}
		_ = finishJob(ctxb(), c, nil) // leftovers of other tests
	}
	if err := db.Tx(ctxb(), func(tx pgx.Tx) error { return enqueue(ctxb(), tx, "explain_item", ref) }); err != nil {
		t.Fatal(err)
	}
	if err := finishJob(ctxb(), j, nil); err != nil {
		t.Fatal(err)
	}
	if st := scalar[string](t, "select status from exam_jobs where kind = 'explain_item' and ref_id = $1", ref); st != "queued" {
		t.Fatalf("re-armed job after the old run finished: %s", st)
	}
	if err := finishJob(ctxb(), j, errors.New("boom")); err != nil {
		t.Fatal(err)
	}
	if e := scalar[*string](t, "select last_error from exam_jobs where kind = 'explain_item' and ref_id = $1", ref); e != nil {
		t.Fatalf("old run wrote its error onto the new generation: %v", *e)
	}
	exec(t, "delete from exam_jobs where kind = 'explain_item' and ref_id = $1", ref)
}

// 10: one broken attempt does not stop the sweep.
func TestCronContinuesPastAFailingAttempt(t *testing.T) {
	formID := publishedForm(t, 3)
	var runs []int64
	for k := 0; k < 2; k++ {
		uid := newUser(t, "student")
		s := uuid()
		p := startAttempt(t, uid, formID, s)
		startRunT(t, uid, p.Plan[0].RunID, s)
		runs = append(runs, p.Plan[0].RunID)
	}
	exec(t, `update exam_module_runs set deadline_at = now() - interval '30 minutes', writable_until = now() - interval '10 minutes'
		where id = any($1)`, runs)
	// the first attempt fails while it is graded (a trigger standing in for any per-attempt error)
	bad := scalar[int64](t, "select attempt_id from exam_module_runs where id = $1", runs[0])
	exec(t, fmt.Sprintf(`create or replace function exam_probe_fail() returns trigger language plpgsql as $$
		begin if new.attempt_id = %d then raise exception 'probe failure'; end if; return new; end $$`, bad))
	exec(t, "create trigger exam_probe_fail before update on exam_module_runs for each row execute function exam_probe_fail()")
	defer exec(t, "drop trigger exam_probe_fail on exam_module_runs; drop function exam_probe_fail()")
	lastSuccess := time.Now().Truncate(time.Second).Add(-time.Hour)
	exec(t, `insert into cron_runs (endpoint, last_success_at) values ('/api/cron/exam', $1)
		on conflict (endpoint) do update set last_success_at = excluded.last_success_at`, lastSuccess)
	st := decode[CronStats](t, doCron(t))
	if st.Errors < 1 {
		t.Fatalf("stats: %+v", st)
	}
	if got := scalar[string](t, "select status from exam_module_runs where id = $1", runs[1]); got != "expired" {
		t.Fatalf("second attempt not swept: %s (%+v)", got, st)
	}
	if got := scalar[time.Time](t, "select last_success_at from cron_runs where endpoint = '/api/cron/exam'"); !got.Equal(lastSuccess) {
		t.Fatalf("partial exam sweep advanced last success to %s", got)
	}
}

// nit: an event cannot point at another attempt's run (RLS).
func TestEventRunOwnership(t *testing.T) {
	formID := publishedForm(t, 3)
	a, b := newUser(t, "student"), newUser(t, "student")
	sa, sb := uuid(), uuid()
	pa := startAttempt(t, a, formID, sa)
	pb := startAttempt(t, b, formID, sb)
	err := db.WithUser(ctxb(), a, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctxb(), "insert into exam_events (attempt_id, run_id, kind) values ($1, $2, 'reload')", pa.AttemptID, pb.Plan[0].RunID)
		return err
	})
	if err == nil {
		t.Fatal("event with a foreign run_id accepted")
	}
}

// Re-review of 7656a07.

func syncMore(t *testing.T, uid, attemptID int64, session string, more bool, ops ...map[string]any) syncResp {
	t.Helper()
	w := do(t, "POST", fmt.Sprintf("/api/exam/attempts/%d/sync", attemptID), uid, session, map[string]any{"ops": ops, "more": more})
	if w.Code != 200 {
		t.Fatalf("sync: %d %s", w.Code, w.Body)
	}
	return decode[syncResp](t, w)
}

// lateRun starts a run of an n-item form, then moves it so the deadline passed 100 s ago (grace open) and the last
// contact was 20 s into the module.
func lateRun(t *testing.T, n int) (int64, plan, string, []ItemView) {
	formID := publishedForm(t, n)
	uid := newUser(t, "student")
	s := uuid()
	p := startAttempt(t, uid, formID, s)
	c := startRunT(t, uid, p.Plan[0].RunID, s)
	exec(t, `update exam_module_runs set started_at = now() - interval '190 seconds', deadline_at = now() - interval '100 seconds',
		writable_until = now() + interval '800 seconds', last_contact_at = now() - interval '170 seconds' where id = $1`, p.Plan[0].RunID)
	return uid, p, s, c.Content.Items
}

func splitOps(run int64, items []ItemView) (b1, b2 []map[string]any) {
	for i, it := range items {
		op := answerOp(int64(i+1), run, it.ID, "A", int64(30_000+i*10_000))
		if i < len(items)/2 {
			b1 = append(b1, op)
		} else {
			b2 = append(b2, op)
		}
	}
	return
}

// R1: one reconnect flush split into two batches (more:true) after the deadline: both land.
func TestR1ReconnectInTwoBatches(t *testing.T) {
	uid, p, s, items := lateRun(t, 6)
	run := p.Plan[0].RunID
	b1, b2 := splitOps(run, items)
	if r := syncMore(t, uid, p.AttemptID, s, true, b1...); len(r.Rejected) != 0 {
		t.Fatalf("batch 1: %+v", r)
	}
	if r := syncMore(t, uid, p.AttemptID, s, false, b2...); len(r.Rejected) != 0 {
		t.Fatalf("batch 2: %+v", r)
	}
	if n := scalar[int](t, "select count(*) from exam_responses where attempt_id = $1 and value is not null", p.AttemptID); n != 6 {
		t.Fatalf("answers: %d", n)
	}
	// the last (partial) batch closed the flush: a stray older op afterwards is refused, and reported
	if r := syncT(t, uid, p.AttemptID, s, answerOp(7, run, items[0].ID, "B", 80_500)); len(r.Rejected) != 1 || r.Rejected[0].Code != "deadline_passed" {
		t.Fatalf("after the flush: %+v", r)
	}
}

// R1: two syncs fired at once are serialised by the attempt lock; every op is either applied or reported, none is
// lost silently and nothing fails. (The client protocol is one sync at a time; this is the safety net.)
func TestR1ConcurrentSyncsNeverDropSilently(t *testing.T) {
	uid, p, s, items := lateRun(t, 6)
	run := p.Plan[0].RunID
	b1, b2 := splitOps(run, items)
	type res struct {
		code int
		r    syncResp
	}
	out := make(chan res, 2)
	for k, b := range [][]map[string]any{b1, b2} {
		go func(more bool, b []map[string]any) {
			w := do(t, "POST", fmt.Sprintf("/api/exam/attempts/%d/sync", p.AttemptID), uid, s, map[string]any{"ops": b, "more": more})
			var r syncResp
			_ = json.Unmarshal(w.Body.Bytes(), &r)
			out <- res{w.Code, r}
		}(k == 0, b)
	}
	rejected := 0
	for k := 0; k < 2; k++ {
		x := <-out
		if x.code != 200 {
			t.Fatalf("concurrent sync: %d", x.code)
		}
		rejected += len(x.r.Rejected)
	}
	applied := scalar[int](t, "select count(*) from exam_responses where attempt_id = $1 and value is not null", p.AttemptID)
	if applied+rejected != 6 || applied < 3 {
		t.Fatalf("applied %d + rejected %d != 6", applied, rejected)
	}
}

// R2: 100–500 ms of clock jitter between consecutive ops is not a reason to drop an answer.
func TestR2ElapsedJitter(t *testing.T) {
	formID := publishedForm(t, 5)
	uid := newUser(t, "student")
	s := uuid()
	p := startAttempt(t, uid, formID, s)
	run := p.Plan[0].RunID
	c := startRunT(t, uid, run, s)
	el := []int64{10_000, 9_900, 10_200, 9_700, 10_100} // jitter 100–500 ms backwards
	var ops []map[string]any
	for i, it := range c.Content.Items {
		ops = append(ops, answerOp(int64(i+1), run, it.ID, "A", el[i]))
	}
	if r := syncT(t, uid, p.AttemptID, s, ops...); len(r.Rejected) != 0 {
		t.Fatalf("jitter: %+v", r)
	}
	// a real jump backwards (beyond the slack) is still refused
	if r := syncT(t, uid, p.AttemptID, s, answerOp(6, run, c.Content.Items[0].ID, "B", 4_000)); len(r.Rejected) != 1 || r.Rejected[0].Code != "bad_elapsed" {
		t.Fatalf("large backwards jump: %+v", r)
	}
}

// R3: retrying an op that was already applied, after the deadline, reports stale (not deadline_passed).
func TestR3RetryAfterDeadlineIsStale(t *testing.T) {
	formID := publishedForm(t, 3)
	uid := newUser(t, "student")
	s := uuid()
	p := startAttempt(t, uid, formID, s)
	run := p.Plan[0].RunID
	c := startRunT(t, uid, run, s)
	op := answerOp(1, run, c.Content.Items[0].ID, "C", 20_000)
	syncT(t, uid, p.AttemptID, s, op)
	exec(t, `update exam_module_runs set started_at = now() - interval '190 seconds', deadline_at = now() - interval '100 seconds',
		writable_until = now() + interval '800 seconds', last_contact_at = now() - interval '100 seconds' where id = $1`, run)
	if r := syncT(t, uid, p.AttemptID, s, op); len(r.Rejected) != 1 || r.Rejected[0].Code != "stale" {
		t.Fatalf("retry after the deadline: %+v", r)
	}
	if n := scalar[int](t, "select count(*) from exam_events where attempt_id = $1 and kind = 'late_sync_rejected'", p.AttemptID); n != 0 {
		t.Fatalf("retry logged as late: %d", n)
	}
}

// R5: app_user cannot insert grading columns either.
func TestR5NoInsertOfGradingColumns(t *testing.T) {
	formID := publishedForm(t, 3)
	uid := newUser(t, "student")
	s := uuid()
	p := startAttempt(t, uid, formID, s)
	c := startRunT(t, uid, p.Plan[0].RunID, s)
	mod := scalar[int64](t, "select module_id from exam_module_runs where id = $1", p.Plan[0].RunID)
	for col, val := range map[string]string{"credit": "1", "is_correct": "true", "graded_at": "now()"} {
		err := db.WithUser(ctxb(), uid, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctxb(), `insert into exam_responses (attempt_id, item_id, run_id, module_id, value, `+col+`)
				values ($1, $2, $3, $4, '"A"', `+val+`)`, p.AttemptID, c.Content.Items[0].ID, p.Plan[0].RunID, mod)
			return err
		})
		if err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Fatalf("insert of %s: %v", col, err)
		}
	}
	// the allowed columns still work (the sync path)
	if r := syncT(t, uid, p.AttemptID, s, answerOp(1, p.Plan[0].RunID, c.Content.Items[0].ID, "A", 1000)); len(r.Rejected) != 0 {
		t.Fatalf("sync after the grant change: %+v", r)
	}
}

// Re-review of 6c95b6b.

// R6: a body over MaxSyncBytes is a 413 body_too_large (the client splits), not a generic 400.
func TestR6SyncBodyTooLarge(t *testing.T) {
	formID := publishedForm(t, 3)
	uid := newUser(t, "student")
	s := uuid()
	p := startAttempt(t, uid, formID, s)
	c := startRunT(t, uid, p.Plan[0].RunID, s)
	essay := strings.Repeat("word ", 3000) // ~15 KB, like an IELTS essay autosave
	var ops []map[string]any
	for i := 0; i < 64; i++ {
		ops = append(ops, answerOp(int64(i+1), p.Plan[0].RunID, c.Content.Items[0].ID, essay, int64(1000+i)))
	}
	w := do(t, "POST", fmt.Sprintf("/api/exam/attempts/%d/sync", p.AttemptID), uid, s, map[string]any{"ops": ops})
	if w.Code != 413 || errCode(w) != "body_too_large" {
		t.Fatalf("large body: %d %s", w.Code, w.Body)
	}
}

// R7: an empty or events-only batch with more:true is an ordinary contact (floor = now), so `more` cannot keep an
// old floor for later offline ops.
func TestR7EmptyMoreBatchIsContact(t *testing.T) {
	uid, p, s, items := lateRun(t, 3)
	run := p.Plan[0].RunID
	floorIsNow := func() bool {
		return scalar[bool](t, "select last_contact_at > now() - interval '3 seconds' from exam_module_runs where id = $1", run)
	}
	syncMore(t, uid, p.AttemptID, s, true)
	if !floorIsNow() {
		t.Fatal("empty more:true batch left the floor in the past")
	}
	// an op stamped before that contact is now refused
	if r := syncT(t, uid, p.AttemptID, s, answerOp(1, run, items[0].ID, "A", 40_000)); len(r.Rejected) != 1 || r.Rejected[0].Code != "deadline_passed" {
		t.Fatalf("after the empty more batch: %+v", r)
	}
	exec(t, "update exam_module_runs set last_contact_at = now() - interval '170 seconds' where id = $1", run)
	ev := map[string]any{"seq": 2, "run_id": run, "type": "event", "payload": map[string]any{"kind": "online"}, "elapsed_ms": 1}
	syncMore(t, uid, p.AttemptID, s, true, ev)
	if !floorIsNow() {
		t.Fatal("events-only more:true batch left the floor in the past")
	}
}

// R7: a batch of exactly MaxOps ops without more:true still counts as full: the floor moves only to its newest op.
func TestR7FullBatchWithoutMoreIsPartialFloor(t *testing.T) {
	uid, p, s, items := lateRun(t, MaxOps/4)
	run := p.Plan[0].RunID
	var ops []map[string]any
	seq := int64(0)
	add := func(typ string, payload map[string]any) {
		seq++
		ops = append(ops, map[string]any{"seq": seq, "run_id": run, "type": typ, "payload": payload, "elapsed_ms": 30_000 + seq*100})
	}
	for _, it := range items {
		add("answer", map[string]any{"item_id": it.ID, "value": "A"})
		add("mark", map[string]any{"item_id": it.ID, "on": true})
		add("eliminate", map[string]any{"item_id": it.ID, "ids": []string{"B"}})
		add("time", map[string]any{"item_id": it.ID, "ms": 100})
	}
	if len(ops) != MaxOps {
		t.Fatalf("built %d ops", len(ops))
	}
	if r := syncMore(t, uid, p.AttemptID, s, false, ops...); len(r.Rejected) != 0 {
		t.Fatalf("full batch: %d rejected, first %+v", len(r.Rejected), r.Rejected[0])
	}
	// started 190 s ago, newest op at 80 s → floor at started_at + 80 s, not now
	if !scalar[bool](t, `select last_contact_at between started_at + interval '79 seconds' and started_at + interval '81 seconds'
		from exam_module_runs where id = $1`, run) {
		t.Fatal("a full batch without more closed the flush")
	}
	// so the next batch of the same reconnect (newer offline work) still lands
	if r := syncT(t, uid, p.AttemptID, s, answerOp(seq+1, run, items[0].ID, "C", 85_000)); len(r.Rejected) != 0 {
		t.Fatalf("rest of the reconnect: %+v", r)
	}
}
