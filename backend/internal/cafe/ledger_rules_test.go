package cafe

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/cafe/payments"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/shopkit"
)

// Review of the ledger (2026-12-04): no new automatic refund, a «resolved» mark never hides a payment, the
// ledger's outcome follows the order, an expiry the sidecar made up is asked about again, an unverified order
// ends after a day, the re-check backs off.

func refundsOf(fk *fakeKaspi) int {
	_, r := fk.count()
	return r
}

// noRefund waits a moment for a refund that must not come (refunds run after the reconciling transaction).
func noRefund(t *testing.T, fk *fakeKaspi, when string) {
	t.Helper()
	time.Sleep(120 * time.Millisecond)
	if n := refundsOf(fk); n != 0 {
		t.Fatalf("%s: %d automatic refunds", when, n)
	}
}

// unverifiedOrder: a Kaspi order whose payment timeout passed while the café's session was broken.
func unverifiedOrder(t *testing.T, f fixture, student int64) (Order, string) {
	t.Helper()
	o, op := openQR(t, f, student)
	markBroken(bg(), f.cafe, errors.New("evicted"))
	pastTimeout(t, o.ID)
	sweep(t)
	if st := orderState(t, o.ID); st != "new/pending/true" {
		t.Fatalf("unverified order: %s", st)
	}
	return o, op
}

func sessionBack(t *testing.T, f fixture) {
	t.Helper()
	exec(t, `update cafe_kaspi_sessions set broken = false where cafe_id = $1`, f.cafe)
}

type adminList struct {
	Payments []shopkit.LedgerRow `json:"payments"`
	Open     int                 `json:"open"`
}

func listed(t *testing.T, admin int64, path, op string) *shopkit.LedgerRow {
	t.Helper()
	w := do(t, "GET", path, admin, nil)
	if w.Code != 200 {
		t.Fatalf("%s: %d %s", path, w.Code, w.Body)
	}
	for _, p := range decode[adminList](t, w).Payments {
		if p.OperationID == op {
			return &p
		}
	}
	return nil
}

func outcomeOf(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	out, _ := decode[map[string]any](t, w)["outcome"].(string)
	return out
}

func successHook(t *testing.T, op string, total int64) string {
	t.Helper()
	w := webhookCall(t, map[string]any{"event": "payment.success", "paymentId": op, "status": "Processed", "amount": float64(total) / 100})
	if w.Code != 200 {
		t.Fatalf("webhook: %d %s", w.Code, w.Body)
	}
	return outcomeOf(t, w)
}

// Fix 1. The session breaks, the order waits unverified, a person closes it, the session comes back and Kaspi
// says «paid»: whoever reports the payment, nothing is refunded; the admin list gets the row.
func TestPaymentOfAnOrderClosedWhileUnverifiedIsNeverRefunded(t *testing.T) {
	closers := map[string]func(t *testing.T, f fixture, student int64, o Order){
		"cancelled by the student": func(t *testing.T, f fixture, student int64, o Order) {
			if w := do(t, "POST", fmt.Sprintf("/api/cafe/orders/%d/cancel", o.ID), student, nil); w.Code != 200 {
				t.Fatalf("cancel: %d %s", w.Code, w.Body)
			}
		},
		"declined by the counter": func(t *testing.T, f fixture, _ int64, o Order) {
			if w := do(t, "POST", fmt.Sprintf("/api/cafe/staff/orders/%d/decline", o.ID), f.staff, map[string]any{"reason": "сүт бітті"}); w.Code != 200 {
				t.Fatalf("decline: %d %s", w.Code, w.Body)
			}
		},
	}
	reports := map[string]func(t *testing.T, f fixture, student int64, o Order, op string){
		"session recovery": func(t *testing.T, f fixture, _ int64, _ Order, _ string) { Recover(bg(), f.cafe) },
		"poller":           func(t *testing.T, _ fixture, _ int64, _ Order, _ string) { sweep(t) },
		"webhook": func(t *testing.T, _ fixture, _ int64, o Order, op string) {
			if out := successHook(t, op, o.Total); out != "paid_no_order" {
				t.Fatalf("webhook outcome: %s", out)
			}
		},
		"status read": func(t *testing.T, _ fixture, student int64, o Order, _ string) {
			refreshMu.Lock()
			lastRefresh = map[int64]time.Time{}
			refreshMu.Unlock()
			if w := do(t, "GET", fmt.Sprintf("/api/cafe/orders/%d", o.ID), student, nil); w.Code != 200 {
				t.Fatalf("read: %d %s", w.Code, w.Body)
			}
		},
	}
	for closer, closeIt := range closers {
		for report, reportIt := range reports {
			t.Run(closer+", "+report, func(t *testing.T) {
				fk := useFakes(t)
				f := newCafe(t, "kaspi")
				student := newUser(t, "student")
				o, op := unverifiedOrder(t, f, student)
				closeIt(t, f, student, o)
				if st := orderState(t, o.ID); st != "cancelled/pending/true" {
					t.Fatalf("closed while unverified: %s", st)
				}
				sessionBack(t, f)
				fk.set(func(f *fakeKaspi) { f.state = payments.StatePaid })
				reportIt(t, f, student, o, op)
				// and every other channel afterwards
				Recover(bg(), f.cafe)
				sweep(t)
				successHook(t, op, o.Total)
				noRefund(t, fk, closer+", "+report)
				if st := orderState(t, o.ID); st != "cancelled/pending/true" {
					t.Fatalf("order after the late payment: %s", st)
				}
				if l := ledgerOf(t, op); l.Status != "paid" || l.Outcome != "paid_no_order" {
					t.Fatalf("ledger: %+v", l)
				}
				if n := events(t, o.ID, "paid_unmatched"); n != 1 {
					t.Fatalf("paid_unmatched events: %d", n)
				}
				if n := events(t, o.ID, "refund_started") + events(t, o.ID, "paid"); n != 0 {
					t.Fatalf("refund_started or paid events: %d", n)
				}
				row := listed(t, newUser(t, "admin"), "/api/admin/kaspi/payments?kind=cafe", op)
				if row == nil || !row.Resolvable || row.Refund != nil {
					t.Fatalf("admin list: %+v", row)
				}
			})
		}
	}
}

// The poller no longer follows an order closed while unverified (it would ask Kaspi every pass for ever); the
// re-check does, with its pauses.
func TestClosedUnverifiedOrderIsLeftToTheRecheck(t *testing.T) {
	fk := useFakes(t)
	f := newCafe(t, "kaspi")
	student := newUser(t, "student")
	o, op := unverifiedOrder(t, f, student)
	if w := do(t, "POST", fmt.Sprintf("/api/cafe/orders/%d/cancel", o.ID), student, nil); w.Code != 200 {
		t.Fatalf("cancel: %d %s", w.Code, w.Body)
	}
	sessionBack(t, f)
	exec(t, `update kaspi_payments set last_checked_at = now() where operation_id = $1`, op)
	asked := func() int { fk.mu.Lock(); defer fk.mu.Unlock(); return fk.statuses }
	n := asked()
	sweep(t)
	sweep(t)
	if got := asked(); got != n {
		t.Fatalf("the poller asked Kaspi %d times about a closed unverified order", got-n)
	}
	// Kaspi finally says the QR expired unpaid: the order's payment fails, nothing else happens
	fk.set(func(f *fakeKaspi) { f.state = payments.StateExpired })
	if got := Recheck(bg(), f.cafe, true); got != 1 {
		t.Fatalf("re-checked %d operations", got)
	}
	if st := orderState(t, o.ID); st != "cancelled/failed/false" {
		t.Fatalf("after Kaspi's answer: %s", st)
	}
	if l := ledgerOf(t, op); l.Status != "expired" {
		t.Fatalf("ledger: %+v", l)
	}
}

// The automatic refund that existed before the ledger stays exactly as it was: Kaspi was readable, the payment
// timed out, the order was cancelled as unpaid (or by the student), and a late webhook reports the money.
func TestLateWebhookForAnOrderClosedByTheOldFlowStillRefunds(t *testing.T) {
	fk := useFakes(t)
	f := newCafe(t, "both")
	student := newUser(t, "student")
	o, op := openQR(t, f, student)
	pastTimeout(t, o.ID)
	sweep(t)
	if st := orderState(t, o.ID); st != "cancelled/failed/false" {
		t.Fatalf("before: %s", st)
	}
	fk.set(func(f *fakeKaspi) { f.state = payments.StatePaid })
	if out := successHook(t, op, o.Total); out != "paid_after_cancel" {
		t.Fatalf("webhook outcome: %s", out)
	}
	eventually(t, "the pre-existing refund", func() bool { return refundsOf(fk) == 1 })
	// the re-check that follows changes nothing: no restore, no second refund
	Recheck(bg(), f.cafe, true)
	sweep(t)
	time.Sleep(100 * time.Millisecond)
	if st := orderState(t, o.ID); st != "cancelled/refunded/false" {
		t.Fatalf("after: %s", st)
	}
	if l := ledgerOf(t, op); l.Status != "paid" || l.Outcome != "paid_after_cancel" {
		t.Fatalf("ledger: %+v", l)
	}
	if refundsOf(fk) != 1 || events(t, o.ID, "restored") != 0 || events(t, o.ID, "paid") != 1 {
		t.Fatalf("refunds %d, restored %d, paid %d", refundsOf(fk), events(t, o.ID, "restored"), events(t, o.ID, "paid"))
	}
}

// The other order of the same two reports: the re-check restores first, the webhook then finds the order paid.
func TestRecheckThenWebhookRestoresOnceAndNeverRefunds(t *testing.T) {
	fk := useFakes(t)
	f := newCafe(t, "both")
	student := newUser(t, "student")
	o, op := openQR(t, f, student)
	pastTimeout(t, o.ID)
	sweep(t)
	fk.set(func(f *fakeKaspi) { f.state = payments.StatePaid })
	Recheck(bg(), f.cafe, true)
	if out := successHook(t, op, o.Total); out != "already_paid" {
		t.Fatalf("webhook outcome: %s", out)
	}
	noRefund(t, fk, "re-check then webhook")
	if st := orderState(t, o.ID); st != "new/paid/false" {
		t.Fatalf("after: %s", st)
	}
	if l := ledgerOf(t, op); l.Outcome != "restored" || events(t, o.ID, "paid") != 1 || events(t, o.ID, "restored") != 1 {
		t.Fatalf("ledger %+v, paid %d, restored %d", l, events(t, o.ID, "paid"), events(t, o.ID, "restored"))
	}
}

// Fix 2. A payment that is still being verified cannot be marked resolved; a row resolved after the waiting time
// is opened again, with its earlier note kept, the moment the payment turns out to exist.
func TestResolvedMarkNeverHidesALaterPayment(t *testing.T) {
	fk := useFakes(t)
	f := newCafe(t, "both")
	student := newUser(t, "student")
	admin := newUser(t, "admin")
	o, op := unverifiedOrder(t, f, student)
	exec(t, `update cafe_orders set kaspi_expires_at = $2 where id = $1`, o.ID, Now().Add(-50*time.Minute))
	id := scalar[int64](t, `select id from kaspi_payments where operation_id = $1`, op)
	resolve := fmt.Sprintf("/api/admin/kaspi/payments/%d/resolve", id)

	// (a) still being verified: shown, not resolvable
	if row := listed(t, admin, "/api/admin/kaspi/payments", op); row == nil || row.Resolvable {
		t.Fatalf("unverified row in the list: %+v", row)
	}
	w := do(t, "POST", resolve, admin, map[string]any{"note": "студентке күтуді айттым"})
	if w.Code != 409 || !strings.Contains(w.Body.String(), "not_final") {
		t.Fatalf("resolving an unverified payment: %d %s", w.Code, w.Body)
	}
	// the student pays at the counter instead and takes the order
	if w := do(t, "POST", fmt.Sprintf("/api/cafe/orders/%d/pay", o.ID), student, map[string]any{"method": "pickup"}); w.Code != 200 {
		t.Fatalf("switch to pickup: %d %s", w.Code, w.Body)
	}
	if w := do(t, "POST", resolve, admin, map[string]any{"note": "студентке күтуді айттым"}); w.Code != 409 {
		t.Fatalf("resolving after the switch: %d %s", w.Code, w.Body)
	}
	for _, a := range []string{"accept", "ready", "picked-up"} {
		if w := do(t, "POST", fmt.Sprintf("/api/cafe/staff/orders/%d/%s", o.ID, a), f.staff, nil); w.Code != 200 {
			t.Fatalf("%s: %d %s", a, w.Code, w.Body)
		}
	}
	// a day passes without an answer: the row is final now and an admin resolves it
	exec(t, `update kaspi_payments set created_at = now() - interval '25 hours' where id = $1`, id)
	sweep(t)
	if l := ledgerOf(t, op); l.Status != "unverified" || l.Outcome != shopkit.OutcomeGivenUp {
		t.Fatalf("ledger after a day: %+v", l)
	}
	if w := do(t, "POST", resolve, admin, map[string]any{"note": "кассирмен тексердім: Kaspi-де төлем жоқ"}); w.Code != 200 {
		t.Fatalf("resolve: %d %s", w.Code, w.Body)
	}
	if listed(t, admin, "/api/admin/kaspi/payments", op) != nil || listed(t, admin, "/api/admin/kaspi/payments?resolved=1", op) == nil {
		t.Fatal("the resolved row is not in the resolved list only")
	}
	// (b) the money did arrive: the student paid twice (Kaspi and cash)
	sessionBack(t, f)
	fk.set(func(f *fakeKaspi) { f.state = payments.StatePaid })
	if out := successHook(t, op, o.Total); out != "paid_no_order" {
		t.Fatalf("webhook outcome: %s", out)
	}
	noRefund(t, fk, "a second payment of a held operation")
	row := listed(t, admin, "/api/admin/kaspi/payments", op)
	if row == nil || row.ResolvedAt != nil || row.ResolveNote != nil || row.Status != "paid" || row.Outcome == nil || *row.Outcome != "paid_no_order" || !row.Resolvable {
		t.Fatalf("the paid row did not come back to the open list: %+v", row)
	}
	var history []struct {
		Note       string `json:"note"`
		ResolvedBy int64  `json:"resolvedBy"`
		ReopenedAs string `json:"reopenedAs"`
	}
	if err := json.Unmarshal(row.History, &history); err != nil || len(history) != 1 || history[0].ResolvedBy != admin ||
		!strings.Contains(history[0].Note, "кассирмен") || history[0].ReopenedAs != "paid_no_order" {
		t.Fatalf("history: %s (%v)", row.History, err)
	}
	if listed(t, admin, "/api/admin/kaspi/payments?resolved=1", op) != nil {
		t.Fatal("the reopened row is still in the resolved list")
	}
	if n := scalar[int](t, `select count(*) from kaspi_payments where shop_kind = 'cafe' and resolved_at is null and (status = 'unverified' or outcome in ('paid_no_order', 'amount_mismatch')) and operation_id = $1`, op); n != 1 {
		t.Fatal("the dashboard counter would not count the reopened row")
	}
	// the order itself was paid at the counter and stays as it is
	if st := scalar[string](t, `select status || '/' || payment_method || '/' || payment_status from cafe_orders where id = $1`, o.ID); st != "picked_up/pickup/paid" {
		t.Fatalf("order: %s", st)
	}
	// resolving again works and is final: a repeated report of the same payment does not reopen it
	if w := do(t, "POST", resolve, admin, map[string]any{"note": "ақша студентке кассада қайтарылды"}); w.Code != 200 {
		t.Fatalf("second resolve: %d %s", w.Code, w.Body)
	}
	successHook(t, op, o.Total)
	Recheck(bg(), f.cafe, true)
	if listed(t, admin, "/api/admin/kaspi/payments", op) != nil {
		t.Fatal("a repeated report reopened a resolved paid row")
	}
}

// Fix 3. The re-check files a payment as «paid, no order»; a redelivered webhook then runs the pre-existing
// refund. The ledger follows: the row leaves the manual list, so nobody refunds the same money by hand.
func TestLedgerOutcomeFollowsALaterRefund(t *testing.T) {
	fk := useFakes(t)
	f := newCafe(t, "kaspi")
	student := newUser(t, "student")
	admin := newUser(t, "admin")
	o, op := openQR(t, f, student)
	exec(t, `update cafe_orders set pay_started_at = $2, created_at = $3 where id = $1`, o.ID, Now().Add(-time.Hour), Now())
	sweep(t) // timed out with Kaspi readable: the old flow
	if w := do(t, "POST", fmt.Sprintf("/api/cafe/orders/%d/cancel", o.ID), student, nil); w.Code != 200 {
		t.Fatalf("cancel: %d %s", w.Code, w.Body)
	}
	fk.set(func(f *fakeKaspi) { f.state = payments.StatePaid })
	Recheck(bg(), f.cafe, true)
	if l := ledgerOf(t, op); l.Outcome != "paid_no_order" {
		t.Fatalf("after the re-check: %+v", l)
	}
	row := listed(t, admin, "/api/admin/kaspi/payments", op)
	if row == nil || row.Refund != nil {
		t.Fatalf("open list before the webhook: %+v", row)
	}
	if out := successHook(t, op, o.Total); out != "paid_after_cancel" {
		t.Fatalf("webhook outcome: %s", out)
	}
	eventually(t, "the pre-existing refund", func() bool { return orderState(t, o.ID) == "cancelled/refunded/false" })
	if l := ledgerOf(t, op); l.Status != "paid" || l.Outcome != "paid_after_cancel" {
		t.Fatalf("ledger after the refund: %+v", l)
	}
	if listed(t, admin, "/api/admin/kaspi/payments", op) != nil {
		t.Fatal("a refunded payment is still in the manual list")
	}
	if refundsOf(fk) != 1 {
		t.Fatalf("%d refunds", refundsOf(fk))
	}
	// a repeated «paid, no order» (the order row gone, a redelivery) never downgrades the outcome again
	if err := db.Tx(bg(), func(tx pgx.Tx) error {
		return shopkit.LedgerRecord(bg(), tx, op, payments.StatePaid, "Processed", "webhook", "paid_no_order")
	}); err != nil {
		t.Fatal(err)
	}
	if l := ledgerOf(t, op); l.Outcome != "paid_after_cancel" {
		t.Fatalf("outcome downgraded: %+v", l)
	}

	// every row of the list says whether a refund was already started for its operation
	o2, op2 := openQR(t, f, newUser(t, "student"))
	exec(t, `update kaspi_payments set status = 'paid', outcome = 'paid_no_order', paid_at = now() where operation_id = $1`, op2)
	exec(t, `insert into cafe_order_events (order_id, actor_kind, kind, detail) values ($1, 'system', 'refund_started', jsonb_build_object('operationId', $2::text)),
		($1, 'system', 'refund_manual', jsonb_build_object('operationId', $2::text))`, o2.ID, op2)
	if row := listed(t, admin, "/api/admin/kaspi/payments", op2); row == nil || row.Refund == nil || *row.Refund != "refund_manual" {
		t.Fatalf("refund state in the list: %+v", row)
	}
}

func due(t *testing.T, cafeID int64, force bool) int {
	t.Helper()
	ops, err := ledger.Due(bg(), cafeID, force)
	if err != nil {
		t.Fatal(err)
	}
	return len(ops)
}

func checkedAgo(t *testing.T, op string, d time.Duration) {
	t.Helper()
	exec(t, `update kaspi_payments set last_checked_at = now() - make_interval(secs => $2) where operation_id = $1`, op, d.Seconds())
}

// Fix 4, the API's side. An expiry the sidecar worked out from its own clock stops the order's waiting but is
// recorded as timed_out and asked about again; an expiry from a sidecar that cannot say so is asked about twice.
func TestSyntheticExpiryIsRecheckedNotFinal(t *testing.T) {
	fk := useFakes(t)
	f := newCafe(t, "kaspi")
	student := newUser(t, "student")
	o, op := openQR(t, f, student)
	w := webhookCall(t, map[string]any{"event": "payment.expired", "paymentId": op, "status": "Expired", "synthetic": true})
	if out := outcomeOf(t, w); w.Code != 200 || out != "timed_out" {
		t.Fatalf("synthetic expiry: %d %s", w.Code, w.Body)
	}
	if st := orderState(t, o.ID); st != "new/failed/false" {
		t.Fatalf("order: %s", st)
	}
	if l := ledgerOf(t, op); l.Status != "timed_out" || l.Source != "webhook" {
		t.Fatalf("ledger: %+v", l)
	}
	if events(t, o.ID, "pay_timeout") != 1 || events(t, o.ID, "pay_failed") != 0 {
		t.Fatalf("pay_timeout %d, pay_failed %d", events(t, o.ID, "pay_timeout"), events(t, o.ID, "pay_failed"))
	}
	// the student had paid in the last second: the re-check finds it, the order is paid once, nothing is refunded
	fk.set(func(f *fakeKaspi) { f.state = payments.StatePaid })
	if n := Recheck(bg(), f.cafe, true); n != 1 {
		t.Fatalf("re-checked %d", n)
	}
	noRefund(t, fk, "synthetic expiry then paid")
	if st := orderState(t, o.ID); st != "new/paid/false" || events(t, o.ID, "paid") != 1 {
		t.Fatalf("after the re-check: %s, paid %d", st, events(t, o.ID, "paid"))
	}
}

func TestWebhookExpiryFromAnOldSidecarIsAskedAboutTwice(t *testing.T) {
	fk := useFakes(t)
	f := newCafe(t, "both")
	student := newUser(t, "student")
	o, op := openQR(t, f, student)
	w := webhookCall(t, map[string]any{"event": "payment.expired", "paymentId": op, "status": "Expired"})
	if out := outcomeOf(t, w); w.Code != 200 || out != "expired" {
		t.Fatalf("expiry: %d %s", w.Code, w.Body)
	}
	if l := ledgerOf(t, op); l.Status != "expired" || l.Source != "webhook" {
		t.Fatalf("ledger: %+v", l)
	}
	// first after about 15 minutes, then after about 2 hours, then never
	if n := due(t, f.cafe, false); n != 0 {
		t.Fatalf("asked at once: %d", n)
	}
	checkedAgo(t, op, 14*time.Minute)
	if n := due(t, f.cafe, false); n != 0 {
		t.Fatalf("asked after 14 minutes: %d", n)
	}
	checkedAgo(t, op, 16*time.Minute)
	if n := due(t, f.cafe, false); n != 1 {
		t.Fatalf("not asked after 16 minutes: %d", n)
	}
	checkedAgo(t, op, 60*time.Minute)
	if n := due(t, f.cafe, false); n != 0 {
		t.Fatalf("second question after an hour: %d", n)
	}
	checkedAgo(t, op, 106*time.Minute)
	if n := due(t, f.cafe, false); n != 1 {
		t.Fatalf("no second question after 106 minutes: %d", n)
	}
	checkedAgo(t, op, 10*time.Hour)
	if n := due(t, f.cafe, false) + due(t, f.cafe, true); n != 0 {
		t.Fatalf("a third question: %d", n)
	}

	// Kaspi still waits for an operation the webhook called expired: it becomes timed_out and is followed for the day
	_, op2 := openQR(t, f, newUser(t, "student"))
	webhookCall(t, map[string]any{"event": "payment.expired", "paymentId": op2, "status": "Expired"})
	if n := Recheck(bg(), f.cafe, true); n != 1 {
		t.Fatalf("re-checked %d", n)
	}
	if l := ledgerOf(t, op2); l.Status != "timed_out" || l.Source != "recheck" {
		t.Fatalf("ledger after «still waiting»: %+v", l)
	}
	// Kaspi confirms the expiry itself: settled, not asked again
	_, op3 := openQR(t, f, newUser(t, "student"))
	webhookCall(t, map[string]any{"event": "payment.expired", "paymentId": op3, "status": "Expired"})
	fk.set(func(f *fakeKaspi) { f.state = payments.StateExpired })
	Recheck(bg(), f.cafe, true)
	if l := ledgerOf(t, op3); l.Status != "expired" || l.Source != "recheck" {
		t.Fatalf("ledger after Kaspi's own «expired»: %+v", l)
	}
	checkedAgo(t, op3, 10*time.Hour)
	checkedAgo(t, op2, 0)
	if n := due(t, f.cafe, false); n != 0 {
		t.Fatalf("a confirmed expiry is asked about again: %d", n)
	}

	// the whole path: the made-up expiry, the unpaid cancellation, then the money is found and the order comes back
	exec(t, `update cafe_orders set created_at = $2 where id = $1`, o.ID, Now().Add(-time.Hour))
	fk.set(func(f *fakeKaspi) { f.state = payments.StatePending })
	sweep(t)
	if st := orderState(t, o.ID); st != "cancelled/failed/false" {
		t.Fatalf("cancelled as unpaid: %s", st)
	}
	exec(t, `update kaspi_payments set status = 'expired', status_source = 'webhook', recheck_count = 0, last_checked_at = now() - interval '16 minutes' where operation_id = $1`, op)
	fk.set(func(f *fakeKaspi) { f.state = payments.StatePaid })
	sweep(t)
	noRefund(t, fk, "expiry from an old sidecar, then paid")
	if st := orderState(t, o.ID); st != "new/paid/false" {
		t.Fatalf("restored: %s", st)
	}
	if l := ledgerOf(t, op); l.Status != "paid" || l.Outcome != "restored" {
		t.Fatalf("ledger: %+v", l)
	}
}

// Fix 5. A café whose session never comes back: after CAFE_UNVERIFIED_CLOSE_HOURS the order is closed without a
// refund and without calling the payment failed; the manager is told once; the admin list keeps the payment.
func TestUnverifiedOrderIsClosedAfterADay(t *testing.T) {
	fk := useFakes(t)
	f := newCafe(t, "kaspi")
	student := newUser(t, "student")
	admin := newUser(t, "admin")
	o, op := unverifiedOrder(t, f, student)
	exec(t, `update cafe_orders set pay_unverified_at = $2 where id = $1`, o.ID, Now().Add(-23*time.Hour))
	if res := sweep(t); res.UnverifiedClosed != 0 || orderState(t, o.ID) != "new/pending/true" {
		t.Fatalf("closed before 24 hours: %+v %s", res, orderState(t, o.ID))
	}
	exec(t, `update cafe_orders set pay_unverified_at = $2 where id = $1`, o.ID, Now().Add(-25*time.Hour))
	t.Setenv("CAFE_UNVERIFIED_CLOSE_HOURS", "48")
	if res := sweep(t); res.UnverifiedClosed != 0 {
		t.Fatalf("CAFE_UNVERIFIED_CLOSE_HOURS ignored: %+v", res)
	}
	t.Setenv("CAFE_UNVERIFIED_CLOSE_HOURS", "")
	if res := sweep(t); res.UnverifiedClosed != 1 {
		t.Fatalf("not closed after 25 hours: %+v", res)
	}
	sweep(t)
	if st := orderState(t, o.ID); st != "cancelled/pending/true" {
		t.Fatalf("closed order: %s", st)
	}
	if r := scalar[string](t, `select cancel_reason from cafe_orders where id = $1 and closed_at is not null`, o.ID); r != "unverified" {
		t.Fatalf("cancel reason: %s", r)
	}
	if events(t, o.ID, "cancelled") != 1 || events(t, o.ID, "pay_failed")+events(t, o.ID, "pay_timeout")+events(t, o.ID, "refund_started") != 0 {
		t.Fatalf("events: cancelled %d, failed/timeout/refund %d", events(t, o.ID, "cancelled"),
			events(t, o.ID, "pay_failed")+events(t, o.ID, "pay_timeout")+events(t, o.ID, "refund_started"))
	}
	if l := ledgerOf(t, op); l.Status != "unverified" || l.Outcome != shopkit.OutcomeGivenUp {
		t.Fatalf("ledger: %+v", l)
	}
	if n := sentTo(f.staff, fmt.Sprintf("cafe:unverified_closed:%d:%d", f.cafe, o.ID)); n != 1 {
		t.Fatalf("the manager was told %d times", n)
	}
	noRefund(t, fk, "closing an unverified order")
	// the student's active-order place is free again
	if n := scalar[int](t, `select count(*) from cafe_orders where user_id = $1 and status in ('new', 'accepted', 'ready')`, student); n != 0 {
		t.Fatalf("%d open orders", n)
	}
	// the admin sees it and may resolve it now
	row := listed(t, admin, "/api/admin/kaspi/payments", op)
	if row == nil || !row.Resolvable || row.OrderStatus == nil || *row.OrderStatus != "cancelled" {
		t.Fatalf("admin list: %+v", row)
	}
	// the money turns up after all (fix 1): no refund, «paid, no order»
	sessionBack(t, f)
	fk.set(func(f *fakeKaspi) { f.state = payments.StatePaid })
	if out := successHook(t, op, o.Total); out != "paid_no_order" {
		t.Fatalf("late webhook: %s", out)
	}
	sweep(t)
	Recover(bg(), f.cafe)
	noRefund(t, fk, "a payment for an order closed after a day")
	if st := orderState(t, o.ID); st != "cancelled/pending/true" {
		t.Fatalf("order after the late payment: %s", st)
	}
	if l := ledgerOf(t, op); l.Status != "paid" || l.Outcome != "paid_no_order" {
		t.Fatalf("ledger: %+v", l)
	}
}

// Fix 6a. Three questions five minutes apart, five thirty minutes apart, then every two hours.
func TestRecheckBacksOff(t *testing.T) {
	useFakes(t)
	f := newCafe(t, "both")
	_, op := openQR(t, f, newUser(t, "student"))
	o := scalar[int64](t, `select order_id from kaspi_payments where operation_id = $1`, op)
	exec(t, `update cafe_orders set pay_started_at = $2 where id = $1`, o, Now().Add(-time.Hour))
	sweep(t)
	if l := ledgerOf(t, op); l.Status != "timed_out" {
		t.Fatalf("ledger: %+v", l)
	}
	step := func(n int, tooSoon, enough time.Duration) {
		t.Helper()
		if c := scalar[int](t, `select recheck_count from kaspi_payments where operation_id = $1`, op); c != n {
			t.Fatalf("recheck_count %d, want %d", c, n)
		}
		checkedAgo(t, op, tooSoon)
		if due(t, f.cafe, false) != 0 {
			t.Fatalf("question %d asked after only %s", n+1, tooSoon)
		}
		checkedAgo(t, op, enough)
		if due(t, f.cafe, false) != 1 {
			t.Fatalf("question %d not asked after %s", n+1, enough)
		}
	}
	for n := 0; n < 3; n++ {
		step(n, 4*time.Minute, 6*time.Minute)
	}
	for n := 3; n < 8; n++ {
		step(n, 29*time.Minute, 31*time.Minute)
	}
	for n := 8; n < 11; n++ {
		step(n, 119*time.Minute, 121*time.Minute)
	}
	// a session that just came back asks at once; nothing is asked about after the day
	if due(t, f.cafe, true) != 1 {
		t.Fatal("a forced re-check did not ask")
	}
	exec(t, `update kaspi_payments set created_at = now() - interval '25 hours', last_checked_at = now() - interval '3 hours' where operation_id = $1`, op)
	if n := due(t, f.cafe, false) + due(t, f.cafe, true); n != 0 {
		t.Fatalf("asked after the day: %d", n)
	}
}

// Fix 6b. A late payment does not bring back an order whose pickup time is long past.
func TestStaleOrderIsNotRestored(t *testing.T) {
	fk := useFakes(t)
	f := newCafe(t, "both")
	student := newUser(t, "student")
	o, op := openQR(t, f, student)
	pastTimeout(t, o.ID)
	sweep(t)
	if st := orderState(t, o.ID); st != "cancelled/failed/false" {
		t.Fatalf("before: %s", st)
	}
	exec(t, `update cafe_orders set pickup_at = $2 where id = $1`, o.ID, Now().Add(-121*time.Minute))
	fk.set(func(f *fakeKaspi) { f.state = payments.StatePaid })
	Recheck(bg(), f.cafe, true)
	noRefund(t, fk, "a late payment of a stale order")
	if st := orderState(t, o.ID); st != "cancelled/failed/false" || events(t, o.ID, "restored") != 0 {
		t.Fatalf("a stale order was restored: %s", st)
	}
	if l := ledgerOf(t, op); l.Status != "paid" || l.Outcome != "paid_no_order" {
		t.Fatalf("ledger: %+v", l)
	}
	if n := scalar[int](t, `select count(*) from cafe_order_events where order_id = $1 and kind = 'paid_unmatched' and detail->>'reason' = 'pickup_passed'`, o.ID); n != 1 {
		t.Fatalf("paid_unmatched (pickup_passed) events: %d", n)
	}
	if sentTo(f.staff, fmt.Sprintf("cafe:new:%d", o.ID)) != 0 {
		t.Fatal("the counter was told about a stale order")
	}
	// just inside the two hours it still comes back
	o2, op2 := openQR(t, f, newUser(t, "student"))
	fk.set(func(f *fakeKaspi) { f.state = payments.StatePending })
	pastTimeout(t, o2.ID)
	sweep(t)
	exec(t, `update cafe_orders set pickup_at = $2 where id = $1`, o2.ID, Now().Add(-110*time.Minute))
	fk.set(func(f *fakeKaspi) { f.state = payments.StatePaid })
	Recheck(bg(), f.cafe, true)
	if st := orderState(t, o2.ID); st != "new/paid/false" {
		t.Fatalf("an order 110 minutes late was not restored: %s (%+v)", st, ledgerOf(t, op2))
	}
}

// Fix 6d. GET /api/me/export really carries the student's own payment attempts, and nobody else's, and never the
// admin's note.
func TestExportCarriesOwnKaspiPaymentsOnly(t *testing.T) {
	useFakes(t)
	f := newCafe(t, "kaspi")
	mine, other := newUser(t, "student"), newUser(t, "student")
	o, op := openQR(t, f, mine)
	_, theirs := openQR(t, f, other)
	exec(t, `update kaspi_payments set status = 'paid', outcome = 'paid_no_order', paid_at = now(), resolved_at = now(), resolve_note = 'құпия ескертпе' where operation_id = $1`, op)
	r := httptest.NewRequest("GET", "/api/me/export", nil)
	tok, err := auth.Sign(auth.Claims{UserID: mine, Version: 1, Exp: time.Now().Add(time.Hour).Unix()})
	if err != nil {
		t.Fatal(err)
	}
	r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: tok})
	m := http.NewServeMux()
	me.Routes(m)
	w := httptest.NewRecorder()
	m.ServeHTTP(w, r)
	var out struct {
		KaspiPayments []struct {
			OperationID string `json:"operation_id"`
			OrderID     int64  `json:"order_id"`
			ShopKind    string `json:"shop_kind"`
			Amount      int64  `json:"amount"`
			Status      string `json:"status"`
		} `json:"kaspiPayments"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 {
		t.Fatalf("export: %d %v", w.Code, err)
	}
	if len(out.KaspiPayments) != 1 {
		t.Fatalf("export has %d Kaspi payments: %s", len(out.KaspiPayments), w.Body)
	}
	if p := out.KaspiPayments[0]; p.OperationID != op || p.OrderID != o.ID || p.ShopKind != "cafe" || p.Amount != o.Total || p.Status != "paid" {
		t.Fatalf("exported payment: %+v", p)
	}
	if body := w.Body.String(); strings.Contains(body, theirs) || strings.Contains(body, "құпия") || strings.Contains(body, "resolve_note") {
		t.Fatal("the export leaks another student's payment or the admin's note")
	}
}
