package printshop

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/cafe/payments"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/shopkit"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

// The print shop's side of the ledger review (internal/cafe/ledger_rules_test.go has the full set; the shared
// rules live in shopkit and are exercised there through the café).

func noRefund(t *testing.T, fk *fakeKaspi, when string) {
	t.Helper()
	time.Sleep(120 * time.Millisecond)
	if n := fk.refundCount(); n != 0 {
		t.Fatalf("%s: %d automatic refunds", when, n)
	}
}

// unverifiedJob: a Kaspi job whose payment timeout passed while the shop's session was broken.
func unverifiedJob(t *testing.T, f fixture, student int64) (Job, string) {
	t.Helper()
	j, op := openJobQR(t, f, student)
	markBroken(bg(), f.shop, errors.New("evicted"))
	exec(t, `update print_jobs set pay_started_at = $2 where id = $1`, j.ID, Now().Add(-2*time.Hour))
	if _, err := Sweep(bg()); err != nil {
		t.Fatal(err)
	}
	if st := jobState(t, j.ID); st != "new/pending/true" {
		t.Fatalf("unverified job: %s", st)
	}
	return j, op
}

func printHook(t *testing.T, payload map[string]any) string {
	t.Helper()
	w := webhookCall(t, payload)
	if w.Code != 200 {
		t.Fatalf("webhook: %d %s", w.Code, w.Body)
	}
	out, _ := decode[map[string]any](t, w)["outcome"].(string)
	return out
}

func TestPrintPaymentOfAJobClosedWhileUnverifiedIsNeverRefunded(t *testing.T) {
	testdb.Need(t)
	closers := map[string]func(t *testing.T, f fixture, student int64, j Job){
		"cancelled by the student": func(t *testing.T, _ fixture, student int64, j Job) {
			if w := do(t, "POST", fmt.Sprintf("/api/print/jobs/%d/cancel", j.ID), student, nil); w.Code != 200 {
				t.Fatalf("cancel: %d %s", w.Code, w.Body)
			}
		},
		"declined by the operator": func(t *testing.T, f fixture, _ int64, j Job) {
			if w := do(t, "POST", fmt.Sprintf("/api/print/staff/jobs/%d/decline", j.ID), f.operator, map[string]any{"reason": "қағаз бітті"}); w.Code != 200 {
				t.Fatalf("decline: %d %s", w.Code, w.Body)
			}
		},
	}
	reports := map[string]func(t *testing.T, f fixture, j Job, op string){
		"session recovery": func(_ *testing.T, f fixture, _ Job, _ string) { Recover(bg(), f.shop) },
		"poller": func(t *testing.T, _ fixture, _ Job, _ string) {
			if _, err := Sweep(bg()); err != nil {
				t.Fatal(err)
			}
		},
		"webhook": func(t *testing.T, _ fixture, j Job, op string) {
			if out := printHook(t, map[string]any{"event": "payment.success", "paymentId": op, "status": "Processed", "amount": float64(j.Total) / 100}); out != "print:paid_no_order" {
				t.Fatalf("webhook outcome: %s", out)
			}
		},
	}
	for closer, closeIt := range closers {
		for report, reportIt := range reports {
			t.Run(closer+", "+report, func(t *testing.T) {
				fk := useFakes()
				f := newShop(t, "kaspi")
				student := newUser(t)
				j, op := unverifiedJob(t, f, student)
				closeIt(t, f, student, j)
				if st := jobState(t, j.ID); st != "cancelled/pending/true" {
					t.Fatalf("closed while unverified: %s", st)
				}
				exec(t, `update print_kaspi_sessions set broken = false where shop_id = $1`, f.shop)
				fk.set(func(f *fakeKaspi) { f.state = payments.StatePaid })
				reportIt(t, f, j, op)
				// and every other channel afterwards
				Recover(bg(), f.shop)
				if _, err := Sweep(bg()); err != nil {
					t.Fatal(err)
				}
				printHook(t, map[string]any{"event": "payment.success", "paymentId": op, "status": "Processed", "amount": float64(j.Total) / 100})
				noRefund(t, fk, closer+", "+report)
				if st := jobState(t, j.ID); st != "cancelled/pending/true" {
					t.Fatalf("job after the late payment: %s", st)
				}
				if st, out := ledgerOf(t, op); st != "paid" || out != "paid_no_order" {
					t.Fatalf("ledger: %s %s", st, out)
				}
				if jobEvents(t, j.ID, "paid_unmatched") != 1 || jobEvents(t, j.ID, "refund_started")+jobEvents(t, j.ID, "paid") != 0 {
					t.Fatalf("paid_unmatched %d, refund_started or paid %d", jobEvents(t, j.ID, "paid_unmatched"), jobEvents(t, j.ID, "refund_started")+jobEvents(t, j.ID, "paid"))
				}
			})
		}
	}
}

// The refund that existed before the ledger is untouched: Kaspi was readable, the job was cancelled as unpaid,
// a late webhook reports the money.
func TestPrintLateWebhookForAJobClosedByTheOldFlowStillRefunds(t *testing.T) {
	testdb.Need(t)
	fk := useFakes()
	f := newShop(t, "kaspi")
	j, op := openJobQR(t, f, newUser(t))
	aged(t, j.ID)
	sweepTwice(t, j.ID)
	if st := jobState(t, j.ID); st != "cancelled/failed/false" {
		t.Fatalf("before: %s", st)
	}
	fk.set(func(f *fakeKaspi) { f.state = payments.StatePaid })
	if out := printHook(t, map[string]any{"event": "payment.success", "paymentId": op, "status": "Processed", "amount": float64(j.Total) / 100}); out != "print:paid_after_cancel" {
		t.Fatalf("webhook outcome: %s", out)
	}
	eventually(t, "the pre-existing refund", func() bool { return fk.refundCount() == 1 && jobState(t, j.ID) == "cancelled/refunded/false" })
	Recheck(bg(), f.shop, true)
	if st, out := ledgerOf(t, op); st != "paid" || out != "paid_after_cancel" || fk.refundCount() != 1 {
		t.Fatalf("ledger %s %s, refunds %d", st, out, fk.refundCount())
	}
}

func TestPrintUnverifiedJobIsClosedAfterADay(t *testing.T) {
	testdb.Need(t)
	fk := useFakes()
	f := newShop(t, "kaspi")
	student := newUser(t)
	j, op := unverifiedJob(t, f, student)
	exec(t, `update print_jobs set pay_unverified_at = $2 where id = $1`, j.ID, Now().Add(-23*time.Hour))
	if res, err := Sweep(bg()); err != nil || res.UnverifiedClosed != 0 {
		t.Fatalf("closed before 24 hours: %+v %v", res, err)
	}
	exec(t, `update print_jobs set pay_unverified_at = $2 where id = $1`, j.ID, Now().Add(-25*time.Hour))
	t.Setenv("PRINT_UNVERIFIED_CLOSE_HOURS", "48")
	if res, err := Sweep(bg()); err != nil || res.UnverifiedClosed != 0 {
		t.Fatalf("PRINT_UNVERIFIED_CLOSE_HOURS ignored: %+v %v", res, err)
	}
	t.Setenv("PRINT_UNVERIFIED_CLOSE_HOURS", "")
	if res, err := Sweep(bg()); err != nil || res.UnverifiedClosed != 1 {
		t.Fatalf("not closed after 25 hours: %+v %v", res, err)
	}
	if _, err := Sweep(bg()); err != nil {
		t.Fatal(err)
	}
	if st := jobState(t, j.ID); st != "cancelled/pending/true" {
		t.Fatalf("closed job: %s", st)
	}
	if r := scalar[string](t, `select cancel_reason from print_jobs where id = $1 and closed_at is not null`, j.ID); r != "unverified" {
		t.Fatalf("cancel reason: %s", r)
	}
	if jobEvents(t, j.ID, "cancelled") != 1 || jobEvents(t, j.ID, "pay_failed")+jobEvents(t, j.ID, "pay_timeout")+jobEvents(t, j.ID, "refund_started") != 0 {
		t.Fatalf("events: cancelled %d", jobEvents(t, j.ID, "cancelled"))
	}
	if st, out := ledgerOf(t, op); st != "unverified" || out != shopkit.OutcomeGivenUp {
		t.Fatalf("ledger: %s %s", st, out)
	}
	key := fmt.Sprintf("print:unverified_closed:%d:%d", f.shop, j.ID)
	if sentTo(f.manager, key) != 1 || sentTo(f.operator, key) != 0 {
		t.Fatalf("manager told %d times, operator %d", sentTo(f.manager, key), sentTo(f.operator, key))
	}
	noRefund(t, fk, "closing an unverified job")
	// the money turns up after all: no refund, «paid, no order»
	exec(t, `update print_kaspi_sessions set broken = false where shop_id = $1`, f.shop)
	fk.set(func(f *fakeKaspi) { f.state = payments.StatePaid })
	if out := printHook(t, map[string]any{"event": "payment.success", "paymentId": op, "status": "Processed", "amount": float64(j.Total) / 100}); out != "print:paid_no_order" {
		t.Fatalf("late webhook: %s", out)
	}
	Recover(bg(), f.shop)
	noRefund(t, fk, "a payment for a job closed after a day")
	if st, out := ledgerOf(t, op); st != "paid" || out != "paid_no_order" || jobState(t, j.ID) != "cancelled/pending/true" {
		t.Fatalf("ledger %s %s, job %s", st, out, jobState(t, j.ID))
	}
}

// The sidecar's own-clock expiry of a print QR reaches the job through the café's webhook endpoint.
func TestPrintSyntheticExpiryIsRecheckedNotFinal(t *testing.T) {
	testdb.Need(t)
	fk := useFakes()
	f := newShop(t, "kaspi")
	j, op := openJobQR(t, f, newUser(t))
	if out := printHook(t, map[string]any{"event": "payment.expired", "paymentId": op, "status": "Expired", "synthetic": true}); out != "print:timed_out" {
		t.Fatalf("synthetic expiry: %s", out)
	}
	if st, _ := ledgerOf(t, op); st != "timed_out" || jobState(t, j.ID) != "new/failed/false" || jobEvents(t, j.ID, "pay_timeout") != 1 {
		t.Fatalf("ledger %s, job %s, pay_timeout %d", st, jobState(t, j.ID), jobEvents(t, j.ID, "pay_timeout"))
	}
	fk.set(func(f *fakeKaspi) { f.state = payments.StatePaid })
	if n := Recheck(bg(), f.shop, true); n != 1 {
		t.Fatalf("re-checked %d", n)
	}
	noRefund(t, fk, "synthetic expiry then paid")
	if st := jobState(t, j.ID); st != "new/paid/false" || jobEvents(t, j.ID, "paid") != 1 {
		t.Fatalf("after the re-check: %s", st)
	}
}

// A late payment does not bring back a job whose chosen pickup time is long past; a job without a pickup time
// («as soon as possible») is restored as before.
func TestPrintStaleJobIsNotRestored(t *testing.T) {
	testdb.Need(t)
	fk := useFakes()
	f := newShop(t, "kaspi")
	stale, opStale := openJobQR(t, f, newUser(t))
	asap, opAsap := openJobQR(t, f, newUser(t))
	for _, id := range []int64{stale.ID, asap.ID} {
		aged(t, id)
		sweepTwice(t, id)
		if st := jobState(t, id); st != "cancelled/failed/false" {
			t.Fatalf("before: %s", st)
		}
	}
	exec(t, `update print_jobs set pickup_at = $2 where id = $1`, stale.ID, Now().Add(-121*time.Minute))
	exec(t, `update print_jobs set pickup_at = null where id = $1`, asap.ID)
	fk.set(func(f *fakeKaspi) { f.state = payments.StatePaid })
	Recheck(bg(), f.shop, true)
	noRefund(t, fk, "a late payment of a stale job")
	if st, out := ledgerOf(t, opStale); jobState(t, stale.ID) != "cancelled/failed/false" || st != "paid" || out != "paid_no_order" {
		t.Fatalf("stale job %s, ledger %s %s", jobState(t, stale.ID), st, out)
	}
	if n := scalar[int](t, `select count(*) from print_job_events where job_id = $1 and kind = 'paid_unmatched' and detail->>'reason' = 'pickup_passed'`, stale.ID); n != 1 {
		t.Fatalf("paid_unmatched (pickup_passed) events: %d", n)
	}
	if st, out := ledgerOf(t, opAsap); jobState(t, asap.ID) != "new/paid/false" || out != "restored" {
		t.Fatalf("job without a pickup time %s, ledger %s %s", jobState(t, asap.ID), st, out)
	}
}
