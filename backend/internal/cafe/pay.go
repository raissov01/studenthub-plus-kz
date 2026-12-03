package cafe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/cafe/payments"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/safego"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/shopkit"
)

// ---------- the café's cashier session ----------

// sessions is the cafés' cashier session store (cafe_kaspi_sessions).
var sessions = shopkit.Sessions{Table: "cafe_kaspi_sessions", Key: "cafe_id", Name: "cafe"}

var errNoMerchant = shopkit.ErrNoMerchant

// merchant loads and decrypts a café's cashier session. A broken or undecryptable session is errNoMerchant:
// the café logs in again (admin → Кофейнялар → Kaspi).
func merchant(ctx context.Context, cafeID int64) (payments.Merchant, error) {
	return sessions.Merchant(ctx, cafeID)
}

// markBroken: Kaspi rejected the session (logged in elsewhere, expired). Kaspi payments stop offering until
// an admin logs the cashier in again; managers are told to switch the café to pay-at-pickup meanwhile.
func markBroken(ctx context.Context, cafeID int64, cause error) {
	if sessions.MarkBroken(ctx, cafeID, cause) {
		bg := context.WithoutCancel(ctx)
		safego.Go("cafe: notify managers", func() { notifyManagers(bg, cafeID, "session_broken", 0) })
	}
}

// ---------- POST /api/cafe/orders/{id}/pay ----------

// payOrder creates (or returns) the Kaspi QR of an unpaid Kaspi order. Idempotent: a live QR is returned
// again, a request already in flight answers 409 pay_in_progress, a paid order just answers the order.
// {"method":"pickup"} instead moves an unpaid Kaspi order to pay-at-pickup (Kaspi down, the student changed
// their mind) when the café takes it.
func payOrder(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := pathID(r, "id")
	if !ok {
		httpx.Error(w, r, http.StatusNotFound, "not_found", httpx.MsgNotFound)
		return
	}
	var body struct {
		Method string `json:"method"`
	}
	if err := httpx.Decode(r, &body, 1<<10); err != nil && !errors.Is(err, io.EOF) {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	if body.Method == "pickup" {
		switchToPickup(w, r, u, id)
		return
	}
	if body.Method != "" && body.Method != "kaspi" {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	ctx := r.Context()
	now := Now()
	var o *Order
	var cafeID, total int64
	var previous *string
	claimed := false
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var method, status, pay string
		var expires, started, claim *time.Time
		var url *string
		err := tx.QueryRow(ctx, `select cafe_id, total, payment_method, status, payment_status, kaspi_expires_at, pay_started_at, pay_claimed_at, kaspi_pay_url, kaspi_operation_id
			from cafe_orders where id = $1 and user_id = $2 for update`, id, u.ID).Scan(&cafeID, &total, &method, &status, &pay, &expires, &started, &claim, &url, &previous)
		if errors.Is(err, pgx.ErrNoRows) {
			return refuse(http.StatusNotFound, "not_found", httpx.MsgNotFound)
		}
		if err != nil {
			return err
		}
		if method != "kaspi" {
			return refuse(http.StatusConflict, "payment_method", MsgPayMethod)
		}
		live := pay == "pending" && url != nil &&
			((expires != nil && expires.After(now.Add(20*time.Second))) || (expires == nil && started != nil && started.After(now.Add(-3*time.Minute))))
		if pay == "paid" || pay == "refunded" || live {
			o, err = loadOrder(ctx, tx, id)
			return err
		}
		if status != "new" {
			return refuse(http.StatusConflict, "bad_state", MsgState)
		}
		if claim != nil && claim.After(now.Add(-30*time.Second)) {
			return refuse(http.StatusConflict, "pay_in_progress", MsgPayBusy)
		}
		claimed = true
		_, err = tx.Exec(ctx, `update cafe_orders set pay_claimed_at = $2 where id = $1`, id, now)
		return err
	})
	var oe *orderErr
	if errors.As(err, &oe) {
		httpx.Error(w, r, oe.status, oe.code, oe.msg)
		return
	}
	if err != nil {
		fail(w, r, "pay", err)
		return
	}
	if !claimed {
		httpx.JSON(w, http.StatusOK, map[string]any{"order": o})
		return
	}
	release := func() {
		_ = db.Tx(context.WithoutCancel(ctx), func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `update cafe_orders set pay_claimed_at = null where id = $1`, id)
			return err
		})
	}
	p := Provider()
	m, merr := merchant(ctx, cafeID)
	if p == nil || merr != nil {
		release()
		httpx.Error(w, r, http.StatusServiceUnavailable, "kaspi_unavailable", MsgKaspiDown)
		return
	}
	inv, err := p.CreateInvoice(ctx, m, id, total)
	if err != nil {
		release()
		if errors.Is(err, payments.ErrSessionExpired) {
			markBroken(ctx, cafeID, err)
		}
		log.Printf("cafe: create invoice order %d: %v", id, err)
		httpx.Error(w, r, http.StatusServiceUnavailable, "kaspi_unavailable", MsgKaspiDown)
		return
	}
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `update cafe_orders set kaspi_operation_id = $2, kaspi_pay_url = $3, kaspi_qr = $4, kaspi_expires_at = $5,
			payment_status = 'pending', pay_started_at = $6, pay_claimed_at = null, updated_at = now()
			where id = $1 and payment_status in ('unpaid', 'pending', 'failed') and status = 'new'`,
			id, inv.OperationID, inv.PayURL, inv.QR, inv.ExpiresAt, now)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return refuse(http.StatusConflict, "bad_state", MsgState)
		}
		if err := event(ctx, tx, id, uid(u), "student", "pay_started", map[string]any{"operationId": inv.OperationID, "previous": previous, "amount": total}); err != nil {
			return err
		}
		o, err = loadOrder(ctx, tx, id)
		return err
	})
	if errors.As(err, &oe) {
		httpx.Error(w, r, oe.status, oe.code, oe.msg)
		return
	}
	if err != nil {
		fail(w, r, "pay save", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"order": o})
}

func switchToPickup(w http.ResponseWriter, r *http.Request, u *auth.User, id int64) {
	ctx := r.Context()
	now := Now()
	var o *Order
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var cafeID int64
		var method, status, pay string
		var expires *time.Time
		err := tx.QueryRow(ctx, `select cafe_id, payment_method, status, payment_status, kaspi_expires_at from cafe_orders where id = $1 and user_id = $2 for update`,
			id, u.ID).Scan(&cafeID, &method, &status, &pay, &expires)
		if errors.Is(err, pgx.ErrNoRows) {
			return refuse(http.StatusNotFound, "not_found", httpx.MsgNotFound)
		}
		if err != nil {
			return err
		}
		if method == "pickup" {
			o, err = loadOrder(ctx, tx, id)
			return err
		}
		// a QR that may still be paid stays: otherwise the money could arrive for a pay-at-pickup order
		if status != "new" || pay == "paid" || pay == "refunded" || (pay == "pending" && (expires == nil || expires.After(now))) {
			return refuse(http.StatusConflict, "bad_state", MsgState)
		}
		c, err := scanCafe(tx.QueryRow(ctx, `select `+cafeCols+` from cafes c where c.id = $1`, cafeID))
		if err != nil {
			return err
		}
		if !c.accepts("pickup") {
			return refuse(http.StatusConflict, "payment_method", MsgPayMethod)
		}
		var noShows int
		if err := tx.QueryRow(ctx, `select count(*) from cafe_orders where user_id = $1 and status = 'no_show' and pickup_at >= $2`,
			u.ID, now.AddDate(0, 0, -noShowWindow())).Scan(&noShows); err != nil {
			return err
		}
		if noShows >= noShowLimit() {
			return refuse(http.StatusForbidden, "pay_ahead_required", MsgPayAhead)
		}
		if _, err := tx.Exec(ctx, `update cafe_orders set payment_method = 'pickup', payment_status = 'unpaid', kaspi_pay_url = null, kaspi_qr = null,
			kaspi_expires_at = null, kaspi_operation_id = null, updated_at = now() where id = $1`, id); err != nil {
			return err
		}
		if err := event(ctx, tx, id, uid(u), "student", "payment_switched", map[string]any{"to": "pickup"}); err != nil {
			return err
		}
		o, err = loadOrder(ctx, tx, id)
		return err
	})
	var oe *orderErr
	if errors.As(err, &oe) {
		httpx.Error(w, r, oe.status, oe.code, oe.msg)
		return
	}
	if err != nil {
		fail(w, r, "switch to pickup", err)
		return
	}
	bg := context.WithoutCancel(ctx)
	safego.Go("cafe: notify staff", func() { notifyStaffNew(bg, id) })
	httpx.JSON(w, http.StatusOK, map[string]any{"order": o})
}

// ---------- reconciliation (webhook, poller, status reads) ----------

// effect is what to do after the reconciling transaction committed.
type effect struct {
	orderID   int64
	cafeID    int64
	newOrder  bool   // tell the counter about a freshly paid order
	refundOp  string // money arrived for a cancelled order or twice: return it
	refundAmt int64
	alert     string
}

// applyTx reconciles one provider status with its order, under the order's row lock. A payment is marked
// paid exactly once: the second webhook, poll or read finds payment_status already 'paid'.
func applyTx(ctx context.Context, tx pgx.Tx, op string, st payments.State, raw string, amount int64, actor string) (string, effect, error) {
	var eff effect
	var id, cafeID, total int64
	var status, pay string
	var cur *string
	err := tx.QueryRow(ctx, `select id, cafe_id, total, status, payment_status, kaspi_operation_id from cafe_orders where kaspi_operation_id = $1 for update`, op).
		Scan(&id, &cafeID, &total, &status, &pay, &cur)
	superseded := false
	if errors.Is(err, pgx.ErrNoRows) {
		// an earlier QR of the same order (replaced after it expired) can still report
		err = tx.QueryRow(ctx, `select o.id, o.cafe_id, o.total, o.status, o.payment_status, o.kaspi_operation_id from cafe_orders o
			where o.id = (select e.order_id from cafe_order_events e where e.kind = 'pay_started' and e.detail->>'operationId' = $1 order by e.id desc limit 1)
			for update`, op).Scan(&id, &cafeID, &total, &status, &pay, &cur)
		superseded = true
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return "unknown_operation", eff, nil // the webhook asks the other shop kinds, then logs
	}
	if err != nil {
		return "", eff, err
	}
	eff.orderID, eff.cafeID = id, cafeID
	detail := map[string]any{"operationId": op, "status": raw}
	switch st {
	case payments.StatePaid:
		if amount > 0 && amount != total {
			eff.alert = "amount_mismatch"
			detail["amount"] = amount
			return "amount_mismatch", eff, event(ctx, tx, id, nil, actor, "amount_mismatch", detail)
		}
		if pay == "paid" || pay == "refunded" {
			if cur != nil && *cur == op {
				return "already_paid", eff, nil
			}
			// paid twice (an old QR and a new one): the second money goes back
			eff.refundOp, eff.refundAmt = op, total
			return "double_payment", eff, event(ctx, tx, id, nil, actor, "double_payment", detail)
		}
		// payment_method: an old QR paid after the student switched to pay-at-pickup is still Kaspi money
		if _, err := tx.Exec(ctx, `update cafe_orders set payment_status = 'paid', payment_method = 'kaspi', paid_at = now(), paid_amount = $2,
			kaspi_operation_id = $3, pay_claimed_at = null, updated_at = now() where id = $1`, id, total, op); err != nil {
			return "", eff, err
		}
		if err := event(ctx, tx, id, nil, actor, "paid", detail); err != nil {
			return "", eff, err
		}
		if status == "cancelled" {
			eff.refundOp, eff.refundAmt = op, total
			return "paid_after_cancel", eff, nil
		}
		eff.newOrder = status == "new"
		return "paid", eff, nil
	case payments.StateFailed, payments.StateExpired:
		if superseded {
			return "superseded", eff, nil
		}
		if pay != "pending" {
			return "ignored", eff, nil
		}
		if _, err := tx.Exec(ctx, `update cafe_orders set payment_status = 'failed', updated_at = now() where id = $1`, id); err != nil {
			return "", eff, err
		}
		return string(st), eff, event(ctx, tx, id, nil, actor, "pay_failed", detail)
	}
	return "pending", eff, nil
}

func runEffect(ctx context.Context, eff effect) {
	ctx = context.WithoutCancel(ctx)
	if eff.newOrder {
		notifyStaffNew(ctx, eff.orderID)
	}
	if eff.refundOp != "" {
		refundOperation(ctx, eff.orderID, eff.cafeID, eff.refundOp, eff.refundAmt, nil, "system")
	}
	if eff.alert != "" {
		notifyManagers(ctx, eff.cafeID, eff.alert, eff.orderID)
	}
}

// checkPayment asks the provider about one operation and reconciles it. Reports whether anything changed.
func checkPayment(ctx context.Context, orderID, cafeID int64, op, source string) bool {
	p := Provider()
	if p == nil {
		return false
	}
	m, err := merchant(ctx, cafeID)
	if err != nil {
		return false
	}
	st, err := p.Status(ctx, m, op)
	if err != nil {
		if errors.Is(err, payments.ErrSessionExpired) {
			markBroken(ctx, cafeID, err)
		}
		log.Printf("cafe: status of order %d: %v", orderID, err)
		return false
	}
	var outcome string
	var eff effect
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		outcome, eff, err = applyTx(ctx, tx, op, st.State, st.Raw, st.Amount, "kaspi")
		return err
	})
	if err != nil {
		log.Printf("cafe: reconcile order %d (%s): %v", orderID, source, err)
		return false
	}
	runEffect(ctx, eff)
	return outcome != "pending" && outcome != "already_paid" && outcome != "ignored"
}

// status reads re-check a pending payment at most every few seconds per order
var (
	refreshMu   sync.Mutex
	lastRefresh = map[int64]time.Time{}
)

func refreshDue(id int64) bool {
	refreshMu.Lock()
	defer refreshMu.Unlock()
	now := time.Now()
	if len(lastRefresh) > 2000 {
		lastRefresh = map[int64]time.Time{}
	}
	if t, ok := lastRefresh[id]; ok && now.Sub(t) < 4*time.Second {
		return false
	}
	lastRefresh[id] = now
	return true
}

// ---------- refunds ----------

// refund returns the money of a paid, cancelled order (all of it).
func refund(ctx context.Context, orderID int64, actor *int64, by string) {
	ctx = context.WithoutCancel(ctx)
	var cafeID, total int64
	var op *string
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select cafe_id, total, kaspi_operation_id from cafe_orders where id = $1 and payment_status = 'paid' and payment_method = 'kaspi'`, orderID).
			Scan(&cafeID, &total, &op)
	})
	if err != nil || op == nil {
		return
	}
	refundOperation(ctx, orderID, cafeID, *op, total, actor, by)
}

// refundOperation asks Kaspi to return one operation. An uncertain result stays in the audit trail for review.
func refundOperation(ctx context.Context, orderID, cafeID int64, op string, amount int64, actor *int64, by string) {
	ctx = context.WithoutCancel(ctx)
	kind := "staff"
	if by == "student" || by == "system" || by == "admin" {
		kind = by
	}
	var claimed bool
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		claimed, err = shopkit.ClaimRefund(ctx, tx, "cafe_orders", "cafe_order_events", "order_id", orderID, actor, kind, op, amount)
		return err
	})
	if err != nil {
		log.Printf("cafe: claim refund order %d operation %s: %v", orderID, op, err)
		return
	}
	if !claimed {
		return
	}
	var rerr error
	var unknown bool
	if p := Provider(); p == nil {
		rerr = payments.ErrNotConfigured
	} else if m, err := merchant(ctx, cafeID); err != nil {
		rerr = err
	} else {
		rerr = p.Refund(ctx, m, op, amount)
		unknown = rerr != nil && !payments.RefundRejected(rerr)
		if !unknown && errors.Is(rerr, payments.ErrSessionExpired) {
			markBroken(ctx, cafeID, rerr)
		}
	}
	var currentPaidOp bool
	var manualOp string
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		detail := map[string]any{"operationId": op, "amount": amount}
		if unknown {
			return event(ctx, tx, orderID, actor, kind, "refund_outcome_unknown", detail)
		}
		var cur *string
		var paidAmount *int64
		var paidStatus string
		if err := tx.QueryRow(ctx, `select kaspi_operation_id, paid_amount, payment_status from cafe_orders where id = $1 for update`, orderID).Scan(&cur, &paidAmount, &paidStatus); err != nil {
			return err
		}
		currentPaidOp = cur != nil && *cur == op && paidStatus == "paid" && paidAmount != nil && *paidAmount == amount
		outcome := "refunded"
		if rerr != nil {
			outcome = "refund_manual"
			detail["reason"] = trim(rerr.Error(), 200)
			detail["knownFailure"] = true
		}
		if err := event(ctx, tx, orderID, actor, kind, outcome, detail); err != nil {
			return err
		}
		if currentPaidOp && rerr == nil {
			_, err := tx.Exec(ctx, `update cafe_orders set payment_status = 'refunded', refund_manual = false, updated_at = now() where id = $1`, orderID)
			return err
		}
		if cur == nil || paidAmount == nil || paidStatus != "paid" {
			return nil
		}
		allowed, err := shopkit.CanConfirmManualRefund(ctx, tx, "cafe_order_events", "order_id", orderID, *cur, *paidAmount)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `update cafe_orders set refund_manual = $2, updated_at = now() where id = $1 and refund_manual <> $2`, orderID, allowed)
		if err == nil && allowed && tag.RowsAffected() == 1 {
			manualOp = *cur
		}
		return err
	})
	if err != nil {
		log.Printf("cafe: refund bookkeeping order %d operation %s: %v", orderID, op, err)
		return
	}
	if unknown {
		log.Printf("cafe: refund outcome unknown for order %d operation %s", orderID, op)
		notifyManagersForOperation(ctx, cafeID, "refund_outcome_unknown", orderID, op)
		return
	}
	if rerr != nil {
		log.Printf("cafe: refund order %d operation %s requires merchant review: %v", orderID, op, rerr)
		if manualOp != op {
			notifyManagersForOperation(ctx, cafeID, "refund_review", orderID, op)
		}
	} else if currentPaidOp {
		notifyStudent(ctx, orderID, "refunded")
	}
	if manualOp != "" {
		notifyManagersForOperation(ctx, cafeID, "refund_manual", orderID, manualOp)
		notifyStudent(ctx, orderID, "refund_manual")
	}
}

func trim(s string, n int) string { return shopkit.Trim(s, n) }

// ---------- POST /api/cafe/kaspi/webhook ----------

// VerifySignature checks the sidecar's "sha256=<hex HMAC of the raw body>" in constant time.
func VerifySignature(raw []byte, header, secret string) bool {
	return shopkit.VerifySignature(raw, header, secret)
}

var webhookStates = map[string]payments.State{
	"payment.success": payments.StatePaid,
	"payment.failed":  payments.StateFailed,
	"payment.expired": payments.StateExpired,
}

// webhook: the sidecar reports a final status of a QR it tracks. Only the shared secret authenticates it
// (no session, no browser origin). Redelivery can reconcile an operation recorded after the first receipt.
func webhook(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil || !VerifySignature(raw, r.Header.Get("X-Webhook-Signature"), config.Str("CAFE_KASPI_WEBHOOK_SECRET", "")) {
		httpx.Error(w, r, http.StatusUnauthorized, "invalid_signature", httpx.MsgForbid)
		return
	}
	var p struct {
		Event     string          `json:"event"`
		PaymentID json.RawMessage `json:"paymentId"`
		Status    string          `json:"status"`
		Amount    json.Number     `json:"amount"`
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	if err := dec.Decode(&p); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	op := strings.Trim(string(p.PaymentID), `"`)
	if !reOp.MatchString(op) || len(p.Event) > 40 || len(p.Status) > 60 {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	var amount int64
	if f, err := p.Amount.Float64(); err == nil && f > 0 {
		amount = int64(f*100 + 0.5)
	}
	ctx := r.Context()
	outcome := "duplicate"
	var previousOutcome string
	var eff effect
	var after func(context.Context)
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		var hookID int64
		err := tx.QueryRow(ctx, `insert into cafe_kaspi_webhooks (operation_id, event, status, amount, outcome) values ($1, $2, $3, $4, 'pending')
			on conflict (operation_id, event) do update set outcome = 'pending'
			where cafe_kaspi_webhooks.outcome = 'unknown_operation'
			returning id, coalesce(status, ''), coalesce(amount, 0)`, op, p.Event, p.Status, amount).Scan(&hookID, &p.Status, &amount)
		if errors.Is(err, pgx.ErrNoRows) {
			return tx.QueryRow(ctx, `select outcome from cafe_kaspi_webhooks where operation_id = $1 and event = $2`,
				op, p.Event).Scan(&previousOutcome)
		}
		if err != nil {
			return err
		}
		st, known := webhookStates[p.Event]
		switch {
		case p.Status == "SessionExpired":
			// polling lost the session: the payment's real result is unknown, the poller asks again later
			outcome = "session_expired"
			var cafeID int64
			if err := tx.QueryRow(ctx, `select cafe_id from cafe_orders where kaspi_operation_id = $1`, op).Scan(&cafeID); err == nil {
				eff.cafeID = cafeID
			}
		case !known:
			outcome = "ignored"
		default:
			outcome, eff, err = applyTx(ctx, tx, op, st, p.Status, amount, "kaspi")
			if err != nil {
				return err
			}
			if outcome == "unknown_operation" {
				// the same sidecar serves the other shop kinds (the print shop): their operations come here too
				o, fn, handled, err := shopkit.ReconcileOther(ctx, tx, op, st, p.Status, amount)
				if err != nil {
					return err
				}
				if handled {
					outcome, after = o, fn
				} else if st == payments.StatePaid {
					log.Printf("cafe: Kaspi payment for an unknown operation %s (%d tiyn)", op, amount)
				}
			}
		}
		_, err = tx.Exec(ctx, `update cafe_kaspi_webhooks set outcome = $2, order_id = nullif($3, 0) where id = $1`, hookID, outcome, eff.orderID)
		return err
	})
	if err != nil {
		fail(w, r, "webhook", err)
		return
	}
	if outcome == "unknown_operation" {
		httpx.JSON(w, http.StatusConflict, map[string]any{"ok": false, "outcome": outcome})
		return
	}
	if outcome == "session_expired" && eff.cafeID != 0 {
		markBroken(ctx, eff.cafeID, payments.ErrSessionExpired)
		eff = effect{}
	}
	runEffect(ctx, eff)
	if after != nil {
		after(context.WithoutCancel(ctx))
	}
	receipt := map[string]any{"ok": true, "outcome": outcome}
	if outcome == "duplicate" {
		receipt["previousOutcome"] = previousOutcome
	}
	httpx.JSON(w, http.StatusOK, receipt)
}

var reOp = payments.ReOperation

// ---------- background poller ----------

// StartPoller checks pending Kaspi payments every interval, fails the ones past CAFE_PAY_TIMEOUT_MIN and
// cancels Kaspi orders left unpaid. It is the backstop for a lost webhook; cmd/server starts it.
func StartPoller(ctx context.Context, every time.Duration) {
	safego.Go("cafe: poller", func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if !features.Enabled(Feature) {
					continue
				}
				safego.Do("cafe: sweep", func() {
					if _, err := Sweep(ctx); err != nil && !errors.Is(err, db.ErrNoDB) {
						log.Printf("cafe: poller: %v", err)
					}
				})
			}
		}
	})
}

type SweepResult struct {
	Checked   int `json:"checked"`
	TimedOut  int `json:"timedOut"`
	Cancelled int `json:"cancelled"`
}

// Sweep runs one poller pass.
func Sweep(ctx context.Context) (SweepResult, error) {
	var res SweepResult
	now := Now()
	type pending struct {
		id, cafe int64
		op       string
		started  *time.Time
	}
	var list []pending
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select id, cafe_id, kaspi_operation_id, pay_started_at from cafe_orders
			where payment_status = 'pending' and kaspi_operation_id is not null order by pay_started_at limit 50`)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (pending, error) {
			var p pending
			return p, row.Scan(&p.id, &p.cafe, &p.op, &p.started)
		})
		return err
	})
	if err != nil {
		return res, err
	}
	for _, p := range list {
		res.Checked++
		checkPayment(ctx, p.id, p.cafe, p.op, "poller")
		if p.started == nil || p.started.After(now.Add(-time.Duration(payTimeout())*time.Minute)) {
			continue
		}
		err := db.Tx(ctx, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `update cafe_orders set payment_status = 'failed', updated_at = now() where id = $1 and payment_status = 'pending' and kaspi_operation_id = $2`, p.id, p.op)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			res.TimedOut++
			return event(ctx, tx, p.id, nil, "system", "pay_timeout", map[string]any{"operationId": p.op})
		})
		if err != nil {
			return res, err
		}
	}
	// Kaspi orders nobody paid free the slot and the student's active-order place
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `update cafe_orders set status = 'cancelled', cancel_reason = 'unpaid', closed_at = now(), updated_at = now()
			where payment_method = 'kaspi' and status = 'new' and payment_status in ('unpaid', 'failed')
			  and (created_at < $1 or pickup_at < $2) returning id`, now.Add(-time.Duration(unpaidCancelMin())*time.Minute), now)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := event(ctx, tx, id, nil, "system", "cancelled", map[string]any{"reason": "unpaid"}); err != nil {
				return err
			}
		}
		res.Cancelled = len(ids)
		return nil
	})
	return res, err
}

func (r SweepResult) String() string {
	return fmt.Sprintf("checked=%d timedOut=%d cancelled=%d", r.Checked, r.TimedOut, r.Cancelled)
}
