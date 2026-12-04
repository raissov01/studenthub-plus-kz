package printshop

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/cafe/payments"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/shopkit"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

// Audit 2026-12-04 M5, the print shop's side: the same rules as the café (internal/cafe/ledger_test.go).

func (f *fakeKaspi) set(fn func(f *fakeKaspi)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

func (f *fakeKaspi) refundCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.refunds)
}

func ledgerOf(t *testing.T, op string) (status, outcome string) {
	t.Helper()
	err := db.Tx(bg(), func(tx pgx.Tx) error {
		return tx.QueryRow(bg(), `select status, coalesce(outcome, '') from kaspi_payments where operation_id = $1 and shop_kind = 'print'`, op).Scan(&status, &outcome)
	})
	if err != nil {
		t.Fatalf("ledger row of %s: %v", op, err)
	}
	return
}

func jobState(t *testing.T, id int64) string {
	t.Helper()
	return scalar[string](t, `select status || '/' || payment_status || '/' || (pay_unverified_at is not null)::text from print_jobs where id = $1`, id)
}

func jobEvents(t *testing.T, id int64, kind string) int {
	t.Helper()
	return scalar[int](t, `select count(*) from print_job_events where job_id = $1 and kind = $2`, id, kind)
}

func openJobQR(t *testing.T, f fixture, student int64) (Job, string) {
	t.Helper()
	up := uploaded(t, student, "a.pdf", makePDF(3))
	j := place(t, f, student, "kaspi", map[string]any{"fileId": up.ID, "serviceId": f.print, "size": "A4", "copies": 1})
	if w := do(t, "POST", fmt.Sprintf("/api/print/jobs/%d/pay", j.ID), student, nil); w.Code != 200 {
		t.Fatalf("pay: %d %s", w.Code, w.Body)
	}
	return j, scalar[string](t, `select kaspi_operation_id from print_jobs where id = $1`, j.ID)
}

// aged: the QR was opened two hours ago and the job has not changed since (old enough for the «unpaid» cancellation).
func aged(t *testing.T, id int64) {
	t.Helper()
	exec(t, `update print_jobs set pay_started_at = $2, updated_at = $2 where id = $1`, id, Now().Add(-2*time.Hour))
}

func sweepTwice(t *testing.T, id int64) {
	t.Helper()
	for i := 0; i < 2; i++ {
		if _, err := Sweep(bg()); err != nil {
			t.Fatal(err)
		}
		exec(t, `update print_jobs set updated_at = $2 where id = $1`, id, Now().Add(-2*time.Hour))
	}
	if _, err := Sweep(bg()); err != nil {
		t.Fatal(err)
	}
}

func TestPrintBrokenSessionKeepsThePaymentUnverifiedThenPaidOnce(t *testing.T) {
	testdb.Need(t)
	fk := useFakes()
	f := newShop(t, "kaspi")
	student := newUser(t)
	j, op := openJobQR(t, f, student)
	if st, _ := ledgerOf(t, op); st != "pending" {
		t.Fatalf("ledger after the QR: %s", st)
	}
	markBroken(bg(), f.shop, errors.New("evicted"))
	aged(t, j.ID)
	sweepTwice(t, j.ID)
	if st := jobState(t, j.ID); st != "new/pending/true" {
		t.Fatalf("job with a broken session after the timeout: %s (want it kept, unverified)", st)
	}
	if n := jobEvents(t, j.ID, "pay_timeout") + jobEvents(t, j.ID, "cancelled"); n != 0 || jobEvents(t, j.ID, "pay_unverified") != 1 {
		t.Fatalf("timed out or cancelled %d times, pay_unverified %d", n, jobEvents(t, j.ID, "pay_unverified"))
	}
	if st, _ := ledgerOf(t, op); st != "unverified" {
		t.Fatalf("ledger: %s", st)
	}
	got := decode[jobReply](t, do(t, "GET", fmt.Sprintf("/api/print/jobs/%d", j.ID), student, nil)).Job
	if !got.PaymentUnverified || got.Pay != nil {
		t.Fatalf("student view: unverified=%v pay=%v", got.PaymentUnverified, got.Pay)
	}
	invoices := func() int { fk.mu.Lock(); defer fk.mu.Unlock(); return fk.invoices }
	before := invoices()
	if w := do(t, "POST", fmt.Sprintf("/api/print/jobs/%d/pay", j.ID), student, nil); w.Code != 200 || invoices() != before {
		t.Fatalf("a second QR for an unverified payment: %d %s", w.Code, w.Body)
	}
	// the operator cannot print it as if it were paid
	if w := do(t, "POST", fmt.Sprintf("/api/print/staff/jobs/%d/printing", j.ID), f.operator, nil); w.Code == 200 {
		t.Fatalf("printing an unverified job: %d %s", w.Code, w.Body)
	}

	exec(t, `update print_kaspi_sessions set broken = false where shop_id = $1`, f.shop)
	fk.set(func(f *fakeKaspi) { f.state = payments.StatePaid })
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); Recover(bg(), f.shop) }()
	}
	wg.Wait()
	if _, err := Sweep(bg()); err != nil {
		t.Fatal(err)
	}
	if st := jobState(t, j.ID); st != "new/paid/false" {
		t.Fatalf("after recovery: %s", st)
	}
	if n := jobEvents(t, j.ID, "paid"); n != 1 {
		t.Fatalf("paid %d times", n)
	}
	if st, out := ledgerOf(t, op); st != "paid" || out != "paid" {
		t.Fatalf("ledger after recovery: %s %s", st, out)
	}
	if n := fk.refundCount(); n != 0 {
		t.Fatalf("%d refunds", n)
	}
}

func TestPrintUnknownStatusWaitsAndExplicitFailureFails(t *testing.T) {
	testdb.Need(t)
	fk := useFakes()
	f := newShop(t, "kaspi")
	student := newUser(t)
	j, op := openJobQR(t, f, student)
	fk.set(func(f *fakeKaspi) { f.state = payments.StateUnknown })
	aged(t, j.ID)
	sweepTwice(t, j.ID)
	if st := jobState(t, j.ID); st != "new/pending/true" {
		t.Fatalf("unknown status: %s", st)
	}
	w := webhookCall(t, map[string]any{"event": "payment.failed", "paymentId": op, "status": "SomethingKaspiAdded"})
	if w.Code != 200 || jobState(t, j.ID) != "new/pending/true" {
		t.Fatalf("unknown «failed» webhook: %d %s → %s", w.Code, w.Body, jobState(t, j.ID))
	}
	// the sidecar stops answering: still not a failure
	fk.set(func(f *fakeKaspi) { f.statusErr = payments.ErrUpstream })
	sweepTwice(t, j.ID)
	if st := jobState(t, j.ID); st != "new/pending/true" {
		t.Fatalf("sidecar down: %s", st)
	}
	// an explicit refusal fails the payment, and the unpaid job is cancelled as before
	fk.set(func(f *fakeKaspi) { f.statusErr, f.state = nil, payments.StateFailed })
	sweepTwice(t, j.ID)
	if st := jobState(t, j.ID); st != "cancelled/failed/false" {
		t.Fatalf("explicit failure: %s", st)
	}
	if st, _ := ledgerOf(t, op); st != "failed" {
		t.Fatalf("ledger: %s", st)
	}
}

func TestPrintRecheckRestoresWhileFilesExistAndNeverRefunds(t *testing.T) {
	testdb.Need(t)
	fk := useFakes()
	f := newShop(t, "kaspi")
	// 1. timed out (Kaspi kept saying «waiting»), cancelled as unpaid, files still there: the job comes back paid
	student := newUser(t)
	j, op := openJobQR(t, f, student)
	aged(t, j.ID)
	sweepTwice(t, j.ID)
	if st := jobState(t, j.ID); st != "cancelled/failed/false" {
		t.Fatalf("before: %s", st)
	}
	if st, _ := ledgerOf(t, op); st != "timed_out" {
		t.Fatalf("ledger: %s", st)
	}
	// 2. the same, but retention already removed the files
	student2 := newUser(t)
	j2, op2 := openJobQR(t, f, student2)
	aged(t, j2.ID)
	sweepTwice(t, j2.ID)
	exec(t, `update print_jobs set files_deleted_at = now() where id = $1`, j2.ID)

	fk.set(func(f *fakeKaspi) { f.state = payments.StatePaid })
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); Recheck(bg(), f.shop, true) }()
	}
	wg.Wait()
	if st := jobState(t, j.ID); st != "new/paid/false" {
		t.Fatalf("restored: %s", st)
	}
	if jobEvents(t, j.ID, "paid") != 1 || jobEvents(t, j.ID, "restored") != 1 {
		t.Fatalf("paid %d, restored %d", jobEvents(t, j.ID, "paid"), jobEvents(t, j.ID, "restored"))
	}
	if st, out := ledgerOf(t, op); st != "paid" || out != "restored" {
		t.Fatalf("ledger: %s %s", st, out)
	}
	eventually(t, "the student hears about the restored job once", func() bool { return sentTo(student, fmt.Sprintf("print:restored:%d", j.ID)) == 1 })
	if w := do(t, "POST", fmt.Sprintf("/api/print/staff/jobs/%d/printing", j.ID), f.operator, nil); w.Code != 200 {
		t.Fatalf("print the restored job: %d %s", w.Code, w.Body)
	}

	if st := jobState(t, j2.ID); st != "cancelled/failed/false" {
		t.Fatalf("a job without files was restored: %s", st)
	}
	if st, out := ledgerOf(t, op2); st != "paid" || out != "paid_no_order" {
		t.Fatalf("ledger of the unrestorable job: %s %s", st, out)
	}
	if n := jobEvents(t, j2.ID, "paid_unmatched"); n != 1 {
		t.Fatalf("paid_unmatched events: %d", n)
	}
	time.Sleep(50 * time.Millisecond)
	if n := fk.refundCount(); n != 0 {
		t.Fatalf("the re-check refunded %d payments", n)
	}
	// the admin list shows it, with what was ordered
	admin := scalar[int64](t, `insert into users (telegram_id, name, role, consent_at, bot_inactive) values ($1, 'Әкімші', 'admin', now(), true) returning id`, time.Now().UnixNano())
	list := decode[struct {
		Payments []shopkit.LedgerRow `json:"payments"`
	}](t, do(t, "GET", "/api/admin/kaspi/payments", admin, nil))
	found := false
	for _, p := range list.Payments {
		if p.OperationID == op2 {
			found = p.ShopKind == "print" && p.ShopID == f.shop && p.Amount == j2.Total && p.OrderStatus != nil && *p.OrderStatus == "cancelled" && len(p.Summary) > 2
		}
	}
	if !found {
		t.Fatalf("admin list misses the paid print job without an order: %+v", list.Payments)
	}
	if w := do(t, "GET", "/api/admin/kaspi/payments", student, nil); w.Code != 403 {
		t.Fatalf("student reads the admin list: %d", w.Code)
	}
}
