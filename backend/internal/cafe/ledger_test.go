package cafe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/cafe/payments"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/shopkit"
)

// Audit 2026-12-04 M5: a payment Kaspi could not be asked about is neither failed nor cancelled; the ledger
// (kaspi_payments) keeps every QR, and a late «paid» reaches the order exactly once.

type ledgerRow struct {
	Status, Source, Outcome string
	Amount                  int64
	OrderID                 int64
}

func ledgerOf(t *testing.T, op string) ledgerRow {
	t.Helper()
	var l ledgerRow
	err := db.Tx(bg(), func(tx pgx.Tx) error {
		return tx.QueryRow(bg(), `select status, status_source, coalesce(outcome, ''), amount, order_id from kaspi_payments where operation_id = $1`, op).
			Scan(&l.Status, &l.Source, &l.Outcome, &l.Amount, &l.OrderID)
	})
	if err != nil {
		t.Fatalf("ledger row of %s: %v", op, err)
	}
	return l
}

func orderState(t *testing.T, id int64) string {
	t.Helper()
	return scalar[string](t, `select status || '/' || payment_status || '/' || (pay_unverified_at is not null)::text from cafe_orders where id = $1`, id)
}

func events(t *testing.T, id int64, kind string) int {
	t.Helper()
	return scalar[int](t, `select count(*) from cafe_order_events where order_id = $1 and kind = $2`, id, kind)
}

// openQR places a Kaspi order and opens its QR; returns the order and the operation id.
func openQR(t *testing.T, f fixture, student int64) (Order, string) {
	t.Helper()
	o := place(t, f, student, "kaspi")
	if w := do(t, "POST", fmt.Sprintf("/api/cafe/orders/%d/pay", o.ID), student, nil); w.Code != 200 {
		t.Fatalf("pay: %d %s", w.Code, w.Body)
	}
	return o, scalar[string](t, `select kaspi_operation_id from cafe_orders where id = $1`, o.ID)
}

// pastTimeout: the QR was opened an hour ago and the order is old enough for the «unpaid» cancellation.
func pastTimeout(t *testing.T, id int64) {
	t.Helper()
	exec(t, `update cafe_orders set pay_started_at = $2, created_at = $2 where id = $1`, id, Now().Add(-time.Hour))
}

func sweep(t *testing.T) SweepResult {
	t.Helper()
	res, err := Sweep(bg())
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestBrokenSessionKeepsThePaymentUnverifiedThenPaidOnce(t *testing.T) {
	fk := useFakes(t)
	f := newCafe(t, "kaspi")
	student := newUser(t, "student")
	o, op := openQR(t, f, student)
	if l := ledgerOf(t, op); l.Status != "pending" || l.Source != "created" || l.Amount != o.Total || l.OrderID != o.ID {
		t.Fatalf("ledger after the QR: %+v", l)
	}
	// the cashier session breaks while the student pays; an hour passes
	markBroken(bg(), f.cafe, errors.New("evicted"))
	pastTimeout(t, o.ID)
	sweep(t)
	sweep(t)
	if st := orderState(t, o.ID); st != "new/pending/true" {
		t.Fatalf("order with a broken session after the timeout: %s (want it kept, unverified)", st)
	}
	if n := events(t, o.ID, "pay_timeout") + events(t, o.ID, "cancelled"); n != 0 {
		t.Fatalf("timed out or cancelled %d times", n)
	}
	if n := events(t, o.ID, "pay_unverified"); n != 1 {
		t.Fatalf("pay_unverified events: %d", n)
	}
	if l := ledgerOf(t, op); l.Status != "unverified" {
		t.Fatalf("ledger: %+v", l)
	}
	// the student sees «being verified» and no QR, and cannot open a second one
	got := decode[orderReply](t, do(t, "GET", fmt.Sprintf("/api/cafe/orders/%d", o.ID), student, nil)).Order
	if !got.PaymentUnverified || got.Pay != nil || got.PaymentStatus != "pending" {
		t.Fatalf("student view: %+v", got)
	}
	before, _ := fk.count()
	w := do(t, "POST", fmt.Sprintf("/api/cafe/orders/%d/pay", o.ID), student, nil)
	if after, _ := fk.count(); w.Code != 200 || after != before || !decode[orderReply](t, w).Order.PaymentUnverified {
		t.Fatalf("a second QR for an unverified payment: %d %s", w.Code, w.Body)
	}
	// the counter sees it as awaiting verification, not as paid, and cannot start it
	board := decode[struct {
		Orders []Order `json:"orders"`
	}](t, do(t, "GET", fmt.Sprintf("/api/cafe/staff/orders?cafeId=%d", f.cafe), f.staff, nil))
	seen := false
	for _, b := range board.Orders {
		if b.ID == o.ID {
			seen = b.PaymentUnverified && b.PaymentStatus == "pending"
		}
	}
	if !seen {
		t.Fatalf("board does not show the unverified order: %+v", board.Orders)
	}
	if w := do(t, "POST", fmt.Sprintf("/api/cafe/staff/orders/%d/accept", o.ID), f.staff, nil); w.Code != 409 {
		t.Fatalf("accepting an unverified order: %d %s", w.Code, w.Body)
	}

	// the cashier logs in again and Kaspi says the money arrived
	exec(t, `update cafe_kaspi_sessions set broken = false where cafe_id = $1`, f.cafe)
	fk.set(func(f *fakeKaspi) { f.state = payments.StatePaid })
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); Recover(bg(), f.cafe) }()
	}
	wg.Wait()
	sweep(t)
	if st := orderState(t, o.ID); st != "new/paid/false" {
		t.Fatalf("after recovery: %s", st)
	}
	if n := events(t, o.ID, "paid"); n != 1 {
		t.Fatalf("paid %d times", n)
	}
	if l := ledgerOf(t, op); l.Status != "paid" || l.Outcome != "paid" {
		t.Fatalf("ledger after recovery: %+v", l)
	}
	if _, refunds := fk.count(); refunds != 0 {
		t.Fatalf("%d refunds", refunds)
	}
	eventually(t, "the counter hears about the paid order once", func() bool { return sentTo(f.staff, fmt.Sprintf("cafe:new:%d", o.ID)) == 1 })
}

func TestUnreadableOrUnknownStatusIsNotAFailure(t *testing.T) {
	fk := useFakes(t)
	f := newCafe(t, "kaspi")
	student := newUser(t, "student")
	// 1. the sidecar does not answer
	o, op := openQR(t, f, student)
	fk.set(func(f *fakeKaspi) { f.statusErr = payments.ErrTimeout })
	pastTimeout(t, o.ID)
	sweep(t)
	if st := orderState(t, o.ID); st != "new/pending/true" {
		t.Fatalf("sidecar down: %s", st)
	}
	// 2. Kaspi answers with a status nobody knows
	fk.set(func(f *fakeKaspi) { f.statusErr, f.state = nil, payments.StateUnknown })
	o2, op2 := openQR(t, f, student)
	pastTimeout(t, o2.ID)
	sweep(t)
	if st := orderState(t, o2.ID); st != "new/pending/true" {
		t.Fatalf("unknown status: %s", st)
	}
	if l := ledgerOf(t, op2); l.Status != "unverified" {
		t.Fatalf("ledger: %+v", l)
	}
	// 3. an older sidecar reports the unknown status as payment.failed
	w := webhookCall(t, map[string]any{"event": "payment.failed", "paymentId": op, "status": "SomethingKaspiAdded"})
	if out := decode[map[string]any](t, w); w.Code != 200 || out["outcome"] != "unknown_status" {
		t.Fatalf("webhook: %d %s", w.Code, w.Body)
	}
	if st := orderState(t, o.ID); st != "new/pending/true" {
		t.Fatalf("after the unknown «failed» webhook: %s", st)
	}
	// Kaspi finally answers «expired»: now it is a failure, and the order leaves as unpaid
	fk.set(func(f *fakeKaspi) { f.state = payments.StateExpired })
	sweep(t)
	if st := orderState(t, o.ID); st != "cancelled/failed/false" {
		t.Fatalf("after an explicit answer: %s", st)
	}
	if l := ledgerOf(t, op); l.Status != "expired" {
		t.Fatalf("ledger: %+v", l)
	}
}

func TestExplicitKaspiFailureFailsAsBefore(t *testing.T) {
	fk := useFakes(t)
	f := newCafe(t, "kaspi")
	student := newUser(t, "student")
	o, op := openQR(t, f, student)
	fk.set(func(f *fakeKaspi) { f.state = payments.StateFailed })
	sweep(t) // well before the timeout
	if st := orderState(t, o.ID); st != "new/failed/false" {
		t.Fatalf("poller: %s", st)
	}
	if l := ledgerOf(t, op); l.Status != "failed" || l.Source != "poller" {
		t.Fatalf("ledger: %+v", l)
	}
	// the student may try again; the webhook's refusal fails that one too
	o2, op2 := openQR(t, f, student)
	fk.set(func(f *fakeKaspi) { f.state = payments.StatePending })
	w := webhookCall(t, map[string]any{"event": "payment.failed", "paymentId": op2, "status": "CancelledByUser"})
	if out := decode[map[string]any](t, w); w.Code != 200 || out["outcome"] != "failed" {
		t.Fatalf("webhook: %d %s", w.Code, w.Body)
	}
	if st := orderState(t, o2.ID); st != "new/failed/false" {
		t.Fatalf("webhook: %s", st)
	}
	if l := ledgerOf(t, op2); l.Status != "failed" || l.Source != "webhook" {
		t.Fatalf("ledger: %+v", l)
	}
	// Kaspi still says «waiting» after the timeout: timed out and cancelled as before, the ledger keeps it for the re-check
	o3, op3 := openQR(t, f, newUser(t, "student"))
	pastTimeout(t, o3.ID)
	sweep(t)
	if st := orderState(t, o3.ID); st != "cancelled/failed/false" {
		t.Fatalf("timeout: %s", st)
	}
	if l := ledgerOf(t, op3); l.Status != "timed_out" {
		t.Fatalf("ledger: %+v", l)
	}
}

func TestHappyPathFillsTheLedger(t *testing.T) {
	useFakes(t)
	f := newCafe(t, "kaspi")
	student := newUser(t, "student")
	o, op := openQR(t, f, student)
	summary := scalar[string](t, `select summary::text from kaspi_payments where operation_id = $1`, op)
	var snap struct {
		Items      []Line `json:"items"`
		PickupCode string `json:"pickupCode"`
	}
	if err := json.Unmarshal([]byte(summary), &snap); err != nil || len(snap.Items) != 2 || snap.PickupCode != o.PickupCode {
		t.Fatalf("snapshot: %s (%v)", summary, err)
	}
	w := webhookCall(t, map[string]any{"event": "payment.success", "paymentId": op, "status": "Processed", "amount": float64(o.Total) / 100})
	if out := decode[map[string]any](t, w); w.Code != 200 || out["outcome"] != "paid" {
		t.Fatalf("webhook: %d %s", w.Code, w.Body)
	}
	if st := orderState(t, o.ID); st != "new/paid/false" {
		t.Fatal(st)
	}
	if l := ledgerOf(t, op); l.Status != "paid" || l.Source != "webhook" || l.Outcome != "paid" {
		t.Fatalf("ledger: %+v", l)
	}
	if n := scalar[int](t, `select count(*) from kaspi_payments where operation_id = $1 and paid_at is not null and user_id = $2 and shop_kind = 'cafe' and shop_id = $3`, op, student, f.cafe); n != 1 {
		t.Fatal("ledger row incomplete")
	}
	// the student's export carries the payment attempt
	if n := scalar[int](t, `select count(*) from kaspi_payments where user_id = $1`, student); n != 1 {
		t.Fatalf("%d ledger rows", n)
	}
}

// Timed out as failed while the student had in fact paid (Kaspi answered «waiting» for too long, or the order
// was closed before this fix): the re-check and a late webhook race, the order is paid once.
func TestRecheckAndWebhookRaceMarkPaidOnce(t *testing.T) {
	fk := useFakes(t)
	f := newCafe(t, "kaspi")
	student := newUser(t, "student")
	o, op := openQR(t, f, student)
	exec(t, `update cafe_orders set pay_started_at = $2, created_at = $3 where id = $1`, o.ID, Now().Add(-time.Hour), Now())
	sweep(t)
	if st := orderState(t, o.ID); st != "new/failed/false" {
		t.Fatalf("timed out: %s", st)
	}
	fk.set(func(f *fakeKaspi) { f.state = payments.StatePaid })
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(2)
		go func() { defer wg.Done(); Recheck(bg(), f.cafe, true) }()
		go func() {
			defer wg.Done()
			webhookCall(t, map[string]any{"event": "payment.success", "paymentId": op, "status": "Processed", "amount": float64(o.Total) / 100})
		}()
	}
	wg.Wait()
	if st := orderState(t, o.ID); st != "new/paid/false" {
		t.Fatalf("after the race: %s", st)
	}
	if n := events(t, o.ID, "paid"); n != 1 {
		t.Fatalf("paid %d times", n)
	}
	if l := ledgerOf(t, op); l.Status != "paid" || l.Outcome != "paid" {
		t.Fatalf("ledger: %+v", l)
	}
	if _, refunds := fk.count(); refunds != 0 {
		t.Fatalf("%d refunds", refunds)
	}
	eventually(t, "one notification to the counter", func() bool { return sentTo(f.staff, fmt.Sprintf("cafe:new:%d", o.ID)) == 1 })
	if n := Recheck(bg(), f.cafe, true); n != 0 {
		t.Fatalf("a paid operation is re-checked again: %d", n)
	}
}

func TestRecheckRestoresAnOrderCancelledAsUnpaid(t *testing.T) {
	fk := useFakes(t)
	f := newCafe(t, "both")
	student := newUser(t, "student")
	o, op := openQR(t, f, student)
	pastTimeout(t, o.ID)
	sweep(t)
	if st := orderState(t, o.ID); st != "cancelled/failed/false" {
		t.Fatalf("before: %s", st)
	}
	// another order took the same pickup code meanwhile
	other := place(t, f, newUser(t, "student"), "pickup")
	exec(t, `update cafe_orders set pickup_code = $2 where id = $1`, other.ID, o.PickupCode)

	// the periodic pass does not hammer Kaspi: the operation was just asked about
	if due, err := ledger.Due(bg(), f.cafe, false); err != nil || len(due) != 0 {
		t.Fatalf("periodic re-check right after a check: %v %v", due, err)
	}
	if due, err := ledger.Due(bg(), f.cafe, true); err != nil || len(due) != 1 || due[0].Op != op {
		t.Fatalf("forced re-check: %v %v", due, err)
	}
	fk.set(func(f *fakeKaspi) { f.state = payments.StatePaid })
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); Recheck(bg(), f.cafe, true) }()
	}
	wg.Wait()
	if st := orderState(t, o.ID); st != "new/paid/false" {
		t.Fatalf("restored: %s", st)
	}
	if events(t, o.ID, "paid") != 1 || events(t, o.ID, "restored") != 1 {
		t.Fatalf("paid %d, restored %d", events(t, o.ID, "paid"), events(t, o.ID, "restored"))
	}
	if code := scalar[string](t, `select pickup_code from cafe_orders where id = $1`, o.ID); code == o.PickupCode {
		t.Fatal("the restored order shares its pickup code with an open order")
	}
	if n := scalar[int](t, `select count(*) from cafe_orders where id = $1 and cancel_reason is null and closed_at is null and paid_amount = total`, o.ID); n != 1 {
		t.Fatal("restored order still carries its cancellation")
	}
	if l := ledgerOf(t, op); l.Status != "paid" || l.Outcome != "restored" || l.Source != "recheck" {
		t.Fatalf("ledger: %+v", l)
	}
	if _, refunds := fk.count(); refunds != 0 {
		t.Fatalf("%d refunds", refunds)
	}
	eventually(t, "the counter and the student are told once", func() bool {
		return sentTo(f.staff, fmt.Sprintf("cafe:new:%d", o.ID)) == 1 && sentTo(student, fmt.Sprintf("cafe:restored:%d", o.ID)) == 1
	})
	// it is an ordinary paid order now
	if w := do(t, "POST", fmt.Sprintf("/api/cafe/staff/orders/%d/accept", o.ID), f.staff, nil); w.Code != 200 {
		t.Fatalf("accept the restored order: %d %s", w.Code, w.Body)
	}
}

// A payment found late for an order a person cancelled is not refunded by the re-check: it goes to the admin list.
func TestRecheckNeverRefunds(t *testing.T) {
	fk := useFakes(t)
	f := newCafe(t, "kaspi")
	student := newUser(t, "student")
	o, op := openQR(t, f, student)
	exec(t, `update cafe_orders set pay_started_at = $2, created_at = $3 where id = $1`, o.ID, Now().Add(-time.Hour), Now())
	sweep(t) // timed out, still «new»
	if w := do(t, "POST", fmt.Sprintf("/api/cafe/orders/%d/cancel", o.ID), student, nil); w.Code != 200 {
		t.Fatalf("cancel: %d %s", w.Code, w.Body)
	}
	fk.set(func(f *fakeKaspi) { f.state = payments.StatePaid })
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); Recheck(bg(), f.cafe, true) }()
	}
	wg.Wait()
	Recheck(bg(), f.cafe, true)
	if st := orderState(t, o.ID); st != "cancelled/failed/false" {
		t.Fatalf("order: %s", st)
	}
	if l := ledgerOf(t, op); l.Status != "paid" || l.Outcome != "paid_no_order" {
		t.Fatalf("ledger: %+v", l)
	}
	if n := events(t, o.ID, "paid_unmatched"); n != 1 {
		t.Fatalf("paid_unmatched events: %d", n)
	}
	time.Sleep(50 * time.Millisecond)
	if _, refunds := fk.count(); refunds != 0 {
		t.Fatalf("the re-check refunded %d payments", refunds)
	}
}

func TestLedgerRowSurvivesItsOrder(t *testing.T) {
	fk := useFakes(t)
	f := newCafe(t, "kaspi")
	student := newUser(t, "student")
	o, op := openQR(t, f, student)
	pastTimeout(t, o.ID)
	sweep(t)
	// the order row disappears by some path (nothing in the app deletes orders; a manual cleanup could)
	err := db.Tx(bg(), func(tx pgx.Tx) error {
		for _, q := range []string{`set local session_replication_role = replica`,
			`delete from cafe_order_events where order_id = $1`, `delete from cafe_orders where id = $1`} {
			args := []any{o.ID}
			if q[:3] == "set" {
				args = nil
			}
			if _, err := tx.Exec(bg(), q, args...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if l := ledgerOf(t, op); l.Status != "timed_out" || l.OrderID != o.ID || l.Amount != o.Total {
		t.Fatalf("ledger after the order is gone: %+v", l)
	}
	if n := scalar[int](t, `select jsonb_array_length(summary->'items') from kaspi_payments where operation_id = $1`, op); n != 2 {
		t.Fatalf("snapshot lost: %d items", n)
	}
	// rows cannot be deleted, and the student's deletion only anonymizes
	if err := db.Tx(bg(), func(tx pgx.Tx) error {
		_, err := tx.Exec(bg(), `delete from kaspi_payments where operation_id = $1`, op)
		return err
	}); err == nil {
		t.Fatal("a ledger row was deleted")
	}
	exec(t, `delete from users where id = $1`, student)
	if n := scalar[int](t, `select count(*) from kaspi_payments where operation_id = $1 and user_id is null`, op); n != 1 {
		t.Fatal("ledger row not anonymized on account deletion")
	}
	// Kaspi says it was paid: «paid, no order» for the admin
	fk.set(func(f *fakeKaspi) { f.state = payments.StatePaid })
	Recheck(bg(), f.cafe, true)
	if l := ledgerOf(t, op); l.Status != "paid" || l.Outcome != "paid_no_order" {
		t.Fatalf("ledger: %+v", l)
	}
	admin := newUser(t, "admin")
	list := decode[struct {
		Payments []shopkit.LedgerRow `json:"payments"`
		Open     int                 `json:"open"`
	}](t, do(t, "GET", "/api/admin/kaspi/payments", admin, nil))
	found := false
	for _, p := range list.Payments {
		if p.OperationID == op {
			found = p.OrderStatus == nil && p.Outcome != nil && *p.Outcome == "paid_no_order" && p.Amount == o.Total && p.ShopKind == "cafe"
		}
	}
	if !found || list.Open < 1 {
		t.Fatalf("admin list: %+v", list)
	}
}

func TestAdminLedgerListAndResolve(t *testing.T) {
	fk := useFakes(t)
	f := newCafe(t, "kaspi")
	student := newUser(t, "student")
	o, op := openQR(t, f, student)
	markBroken(bg(), f.cafe, errors.New("evicted"))
	pastTimeout(t, o.ID)
	sweep(t)
	id := scalar[int64](t, `select id from kaspi_payments where operation_id = $1`, op)
	resolve := fmt.Sprintf("/api/admin/kaspi/payments/%d/resolve", id)
	// only an admin: not a visitor, not the student, not the café's own manager
	for _, uid := range []int64{0, student, f.staff} {
		want := 403
		if uid == 0 {
			want = 401
		}
		if w := do(t, "GET", "/api/admin/kaspi/payments", uid, nil); w.Code != want {
			t.Fatalf("list as %d: %d %s", uid, w.Code, w.Body)
		}
		if w := do(t, "POST", resolve, uid, map[string]any{"note": "тексерілді"}); w.Code != want {
			t.Fatalf("resolve as %d: %d %s", uid, w.Code, w.Body)
		}
	}
	admin := newUser(t, "admin")
	type listReply struct {
		Payments []shopkit.LedgerRow `json:"payments"`
	}
	has := func(path string) *shopkit.LedgerRow {
		for _, p := range decode[listReply](t, do(t, "GET", path, admin, nil)).Payments {
			if p.ID == id {
				return &p
			}
		}
		return nil
	}
	row := has("/api/admin/kaspi/payments")
	if row == nil || row.Status != "unverified" || row.OrderStatus == nil || *row.OrderStatus != "new" || row.UserName == "" {
		t.Fatalf("unverified payment missing from the admin list: %+v", row)
	}
	// each shop kind has its own tab
	if has("/api/admin/kaspi/payments?kind=cafe") == nil || has("/api/admin/kaspi/payments?kind=print") != nil {
		t.Fatal("the kind filter does not separate cafés from print shops")
	}
	if w := do(t, "GET", "/api/admin/kaspi/payments?kind=other", admin, nil); w.Code != 400 {
		t.Fatalf("unknown kind: %d", w.Code)
	}
	if w := do(t, "POST", resolve, admin, map[string]any{"note": " "}); w.Code != 400 {
		t.Fatalf("resolve without a note: %d %s", w.Code, w.Body)
	}
	if w := do(t, "POST", "/api/admin/kaspi/payments/999999999/resolve", admin, map[string]any{"note": "тексерілді"}); w.Code != 404 {
		t.Fatalf("resolve a missing row: %d", w.Code)
	}
	// while the payment is still being verified the row is shown but cannot be closed by hand
	if w := do(t, "POST", resolve, admin, map[string]any{"note": "тексерілді"}); w.Code != 409 || row.Resolvable {
		t.Fatalf("resolve a payment still being verified: %d %s", w.Code, w.Body)
	}
	// a day without an answer: the order is closed, the row is final
	exec(t, `update cafe_orders set pay_unverified_at = $2 where id = $1`, o.ID, Now().Add(-25*time.Hour))
	sweep(t)
	if row := has("/api/admin/kaspi/payments"); row == nil || !row.Resolvable || row.Outcome == nil || *row.Outcome != shopkit.OutcomeGivenUp {
		t.Fatalf("row after a day: %+v", row)
	}
	if w := do(t, "POST", resolve, admin, map[string]any{"note": "Кассирмен сөйлестім: төлем түскен, тапсырыс берілді."}); w.Code != 200 {
		t.Fatalf("resolve: %d %s", w.Code, w.Body)
	}
	if w := do(t, "POST", resolve, admin, map[string]any{"note": "екінші рет"}); w.Code != 409 {
		t.Fatalf("resolve twice: %d %s", w.Code, w.Body)
	}
	if has("/api/admin/kaspi/payments") != nil {
		t.Fatal("a resolved row is still in the open list")
	}
	done := has("/api/admin/kaspi/payments?resolved=1")
	if done == nil || done.ResolvedBy == nil || *done.ResolvedBy != admin || done.ResolveNote == nil {
		t.Fatalf("resolved list: %+v", done)
	}
	// resolving is bookkeeping: the order and the money are untouched
	if st := orderState(t, o.ID); st != "cancelled/pending/true" {
		t.Fatalf("resolve changed the order: %s", st)
	}
	if _, refunds := fk.count(); refunds != 0 {
		t.Fatalf("%d refunds", refunds)
	}
	// a payment that needs nobody cannot be «resolved»
	_, paidOp := openQR(t, newCafe(t, "kaspi"), newUser(t, "student"))
	paidID := scalar[int64](t, `select id from kaspi_payments where operation_id = $1`, paidOp)
	if w := do(t, "POST", fmt.Sprintf("/api/admin/kaspi/payments/%d/resolve", paidID), admin, map[string]any{"note": "тексерілді"}); w.Code != 409 {
		t.Fatalf("resolve a pending payment: %d %s", w.Code, w.Body)
	}
}

type fakeCashier struct{ err error }

func (fakeCashier) LoginStart(context.Context, string) (string, error) { return "p", nil }
func (fakeCashier) LoginVerify(context.Context, string, string) (*payments.Login, error) {
	return &payments.Login{Session: payments.Session{TokenSN: "T2", VtokenSecret: "V2", ProfileID: "1"}, Phone: "7011234567", OrgName: "Тест"}, nil
}
func (fakeCashier) OrgContext(context.Context, payments.Session, int64) (string, string, error) {
	return "1", "Тест", nil
}
func (c fakeCashier) Check(context.Context, payments.Session) error { return c.err }

// The cashier logs in again in the admin panel: the payments nobody could verify are asked about at once.
func TestCashierLoginRechecksUnverifiedPayments(t *testing.T) {
	fk := useFakes(t)
	old := Cashier
	Cashier = func() CashierLogin { return fakeCashier{} }
	t.Cleanup(func() { Cashier = old })
	f := newCafe(t, "kaspi")
	student := newUser(t, "student")
	o, _ := openQR(t, f, student)
	markBroken(bg(), f.cafe, errors.New("evicted"))
	pastTimeout(t, o.ID)
	sweep(t)
	if st := orderState(t, o.ID); st != "new/pending/true" {
		t.Fatal(st)
	}
	fk.set(func(f *fakeKaspi) { f.state = payments.StatePaid })
	admin := newUser(t, "admin")
	if w := do(t, "POST", fmt.Sprintf("/api/admin/cafes/%d/kaspi/login/verify", f.cafe), admin, map[string]any{"processId": "p", "otp": "1234"}); w.Code != 200 {
		t.Fatalf("login: %d %s", w.Code, w.Body)
	}
	eventually(t, "the unverified order is paid after the login", func() bool { return orderState(t, o.ID) == "new/paid/false" })
	if n := events(t, o.ID, "paid"); n != 1 {
		t.Fatalf("paid %d times", n)
	}
}
