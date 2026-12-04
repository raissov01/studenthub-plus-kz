package shopkit

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/cafe/payments"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
)

// ---------- the Kaspi payment ledger (kaspi_payments, audit 2026-12-04 M5) ----------
//
// One row per Kaspi QR a student opened, whatever happens to the order afterwards. The order tables stay the
// source of truth for «is this order paid»; the ledger answers «what do we know about this operation» and is
// what the re-check and the admin list read. Money never moves because of it: nothing here refunds.

// Re-check: operations whose timeout passed without a final answer from Kaspi are asked about again for a day,
// with a growing pause (three times every 5 minutes, five times every 30 minutes, then every 2 hours: about
// twenty requests per operation instead of 288). A session that just came back asks at once.
//
// An «expired» that came by webhook is asked about twice more, about 15 minutes and about 2 hours later: a
// sidecar older than this release reports an expiry it worked out from its own clock exactly like one Kaspi
// reported, and a payment that settled after it would otherwise never be found.
const (
	recheckWindow = "24 hours"
	recheckBatch  = 50
	recheckPause  = `case when l.status = 'expired' then case when l.recheck_count = 0 then interval '15 minutes' else interval '105 minutes' end
		when l.recheck_count < 3 then interval '5 minutes' when l.recheck_count < 8 then interval '30 minutes' else interval '2 hours' end`
	// kept in step with the kaspi_payments_recheck index
	recheckStatus = `(l.status in ('unverified', 'timed_out') or (l.status = 'expired' and l.status_source = 'webhook' and l.recheck_count < 2))`
)

// OutcomeGivenUp: nobody could ask Kaspi about the operation for the whole waiting time (24 hours): its order
// was closed without a refund and the row waits for a person.
const OutcomeGivenUp = "unverified_closed"

// followed is true for an order row «o» whose current QR the poller still asks about. An order closed while its
// payment was unverified is not followed: the re-check asks about it, with its pauses.
const followed = `o.payment_status = 'pending' and not (o.status = 'cancelled' and o.pay_unverified_at is not null)`

// Followed is the same filter for the poller's own query over its order table (no alias).
const Followed = `payment_status = 'pending' and kaspi_operation_id is not null and not (status = 'cancelled' and pay_unverified_at is not null)`

// Ledger is one shop kind's view of kaspi_payments. Every field is a constant of the calling package.
type Ledger struct {
	Kind     string   // "cafe", "print" (kaspi_payments.shop_kind)
	Orders   string   // cafe_orders, print_jobs
	ShopKey  string   // cafe_id, shop_id
	Summary  string   // a jsonb expression over the order row «o»: what was ordered
	Sessions Sessions // the kind's cashier sessions
}

// Open records a freshly created QR inside the transaction that stores it on the order.
func (l Ledger) Open(ctx context.Context, tx pgx.Tx, orderID int64, op string) error {
	_, err := tx.Exec(ctx, `insert into kaspi_payments (shop_kind, shop_id, order_id, user_id, operation_id, amount, summary)
		select $1, o.`+l.ShopKey+`, o.id, o.user_id, $3, o.total, `+l.Summary+` from `+l.Orders+` o where o.id = $2`, l.Kind, orderID, op)
	return err
}

// paidEffects are the outcomes that changed the order or started a refund. Only they may replace the outcome of a
// row that is already paid: «already_paid», «already_recorded» or a late «paid_no_order» say nothing new.
var paidEffects = map[string]bool{"paid": true, "restored": true, "paid_after_cancel": true, "double_payment": true, "paid_during_price_change": true}

// LedgerRecord notes what Kaspi said about an operation, inside the transaction that reconciled the order (so
// the order's row lock orders concurrent reports). outcome is what the answer did to the order.
//
// A paid row stays paid; its outcome still follows the order (a webhook that marks the order paid or starts the
// refund of a payment the re-check had filed as «paid, no order»). A row an admin had resolved is opened again
// the moment it turns out paid, and the earlier note moves to history. A waiting or unreadable answer only
// moves last_checked_at.
func LedgerRecord(ctx context.Context, tx pgx.Tx, op string, st payments.State, raw, source, outcome string) error {
	switch st {
	case payments.StatePaid:
		tag, err := tx.Exec(ctx, `update kaspi_payments set status = 'paid', status_raw = nullif(left($2, 60), ''), status_source = $3, outcome = left($4, 40),
			paid_at = now(), last_checked_at = now(), updated_at = now(),
			history = case when resolved_at is null then history else history || jsonb_build_object('resolvedAt', resolved_at, 'resolvedBy', resolved_by,
				'note', resolve_note, 'status', status, 'outcome', outcome, 'reopenedAt', now(), 'reopenedAs', left($4, 40)) end,
			resolved_at = null, resolved_by = null, resolve_note = null
			where operation_id = $1 and status <> 'paid'`, op, raw, source, outcome)
		if err != nil || tag.RowsAffected() > 0 {
			return err
		}
		if paidEffects[outcome] {
			_, err := tx.Exec(ctx, `update kaspi_payments set outcome = $2, last_checked_at = now(), updated_at = now()
				where operation_id = $1 and status = 'paid' and outcome is distinct from $2`, op, outcome)
			return err
		}
	case payments.StateFailed, payments.StateExpired:
		// the same answer read from Kaspi itself after a webhook said it: the row is settled, no more re-checks
		tag, err := tx.Exec(ctx, `update kaspi_payments set outcome = case when status = $2 then outcome else left($5, 40) end,
			status = $2, status_raw = nullif(left($3, 60), ''), status_source = $4, last_checked_at = now(), updated_at = now()
			where operation_id = $1 and (status not in ('paid', $2) or (status = $2 and status_source = 'webhook' and $4 <> 'webhook'))`,
			op, string(st), raw, source, outcome)
		if err != nil || tag.RowsAffected() > 0 {
			return err
		}
	case payments.StateTimedOut:
		if err := LedgerMark(ctx, tx, op, "timed_out", source); err != nil {
			return err
		}
	case payments.StatePending:
		// Kaspi still waits for an operation a webhook called expired: that expiry was not Kaspi's, keep asking
		if _, err := tx.Exec(ctx, `update kaspi_payments set status = 'timed_out', status_source = $2, outcome = null, updated_at = now()
			where operation_id = $1 and status = 'expired' and status_source = 'webhook'`, op, source); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `update kaspi_payments set last_checked_at = now() where operation_id = $1`, op)
	return err
}

// LedgerStatus is the ledger's status of an operation ("" when the ledger does not know it), under the row's lock.
func LedgerStatus(ctx context.Context, tx pgx.Tx, op string) (string, error) {
	var status string
	err := tx.QueryRow(ctx, `select status from kaspi_payments where operation_id = $1 for update`, op).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return status, err
}

// LedgerMark moves a waiting operation to «unverified» (Kaspi could not be read after the payment timeout) or
// «timed_out» (Kaspi still said «waiting» after it). A final status is never overwritten.
func LedgerMark(ctx context.Context, tx pgx.Tx, op, status, source string) error {
	from := []string{"pending"}
	if status == "timed_out" {
		from = append(from, "unverified")
	}
	_, err := tx.Exec(ctx, `update kaspi_payments set status = $2, status_source = $3, outcome = null, updated_at = now() where operation_id = $1 and status = any($4)`,
		op, status, source, from)
	return err
}

// LedgerTouch notes an attempt that got no usable answer, so the periodic re-check does not ask again at once.
func LedgerTouch(ctx context.Context, op string) {
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update kaspi_payments set last_checked_at = now() where operation_id = $1`, op)
		return err
	})
	if err != nil && !errors.Is(err, db.ErrNoDB) {
		log.Printf("shopkit: ledger touch %s: %v", op, err)
	}
}

// LedgerOp is one operation to ask Kaspi about again.
type LedgerOp struct {
	ShopID, OrderID int64
	Op              string
}

// LedgerGiveUp marks an operation nobody could ask Kaspi about for the whole waiting time: its order is being
// closed in this transaction. The row stays «unverified» and in the admin list; an admin may now resolve it.
func LedgerGiveUp(ctx context.Context, tx pgx.Tx, op string) error {
	_, err := tx.Exec(ctx, `update kaspi_payments set outcome = $2, updated_at = now() where operation_id = $1 and status = 'unverified' and outcome is null`,
		op, OutcomeGivenUp)
	return err
}

// GiveUp does the same for the kind's unverified operations older than the waiting time that no open order waits
// on any more (the student or the counter closed it, the student moved to pay-at-the-counter).
func (l Ledger) GiveUp(ctx context.Context, hours int) error {
	return db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update kaspi_payments l set outcome = $2, updated_at = now()
			where l.shop_kind = $1 and l.status = 'unverified' and l.outcome is null and l.created_at < now() - make_interval(hours => $3)
			  and not exists (select 1 from `+l.Orders+` o where o.id = l.order_id and o.kaspi_operation_id = l.operation_id and o.status = 'new' and o.payment_status = 'pending')`,
			l.Kind, OutcomeGivenUp, hours)
		return err
	})
}

// Due claims the kind's operations of the last day that a re-check should ask about now: unverified and timed-out
// ones (and, twice, an expiry that came by webhook), each after its pause; only shops whose session works, and not
// the operations the poller already follows. Claiming counts the attempt (the pause grows with it) and moves
// last_checked_at, so two passes do not ask about the same operation at once. shopID 0 means every shop; force
// ignores the pause (a session just came back).
func (l Ledger) Due(ctx context.Context, shopID int64, force bool) ([]LedgerOp, error) {
	var out []LedgerOp
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `update kaspi_payments u set recheck_count = u.recheck_count + 1, last_checked_at = now()
			where u.id in (select l.id from kaspi_payments l
				where l.shop_kind = $1 and `+recheckStatus+` and l.created_at >= now() - interval '`+recheckWindow+`'
				  and ($2::bigint = 0 or l.shop_id = $2)
				  and ($3 or l.last_checked_at is null or l.last_checked_at <= now() - (`+recheckPause+`))
				  and exists (select 1 from `+l.Sessions.Table+` k where k.`+l.Sessions.Key+` = l.shop_id and not k.broken)
				  and not exists (select 1 from `+l.Orders+` o where o.id = l.order_id and o.kaspi_operation_id = l.operation_id and `+followed+`)
				order by l.last_checked_at nulls first, l.id limit $4 for update of l skip locked)
			returning u.shop_id, u.order_id, u.operation_id`, l.Kind, shopID, force, recheckBatch)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (LedgerOp, error) {
			var o LedgerOp
			return o, row.Scan(&o.ShopID, &o.OrderID, &o.Op)
		})
		return err
	})
	return out, err
}

func init() {
	// the student's own payment attempts in GET /api/me/export (RLS: own rows); the admin's note is not theirs
	me.RegisterExport("kaspiPayments", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, `select id, shop_kind, shop_id, order_id, operation_id, amount, summary, status, paid_at, created_at
			from kaspi_payments where user_id = app_user_id() order by id`)
	})
}

// ---------- admin: payments that need a person (GET/POST /api/admin/kaspi/payments…) ----------

// ledgerAttention is what the admin list shows: an operation Kaspi could not be asked about, money that
// arrived for an order that is gone or could not take it, an amount that does not match. Kept in step with
// the kaspi_payments_attention index.
const ledgerAttention = `(l.status = 'unverified' or l.outcome in ('paid_no_order', 'amount_mismatch'))`

// ledgerResolvable: only a row in a final state may be marked resolved. A payment that is still being verified
// (the re-check keeps asking, its order may still be open) is shown but cannot be closed by hand; after 24
// hours without an answer it becomes «unverified_closed» and can.
const ledgerResolvable = `(l.outcome is not null and l.outcome in ('paid_no_order', 'amount_mismatch', '` + OutcomeGivenUp + `'))`

// ledgerRefund is the latest refund event of the operation in its order's audit trail (null: no refund was ever
// started for it): refund_started, refund_outcome_unknown, refund_manual, refunded, refunded_manually.
const ledgerRefund = `coalesce(
	(select e.kind from cafe_order_events e where l.shop_kind = 'cafe' and e.order_id = l.order_id and e.detail->>'operationId' = l.operation_id
		and e.kind in ('refund_started', 'refund_outcome_unknown', 'refund_manual', 'refunded', 'refunded_manually') order by e.id desc limit 1),
	(select e.kind from print_job_events e where l.shop_kind = 'print' and e.job_id = l.order_id and e.detail->>'operationId' = l.operation_id
		and e.kind in ('refund_started', 'refund_outcome_unknown', 'refund_manual', 'refunded', 'refunded_manually') order by e.id desc limit 1))`

// LedgerRow is a ledger row as the admin sees it.
type LedgerRow struct {
	ID            int64           `json:"id"`
	ShopKind      string          `json:"shopKind"`
	ShopID        int64           `json:"shopId"`
	ShopNameKK    string          `json:"shopNameKk"`
	ShopNameRU    string          `json:"shopNameRu"`
	OrderID       int64           `json:"orderId"`
	OrderStatus   *string         `json:"orderStatus"`  // null: the order row no longer exists
	OrderPayment  *string         `json:"orderPayment"` // the order's payment_status now
	UserID        *int64          `json:"userId"`
	UserName      string          `json:"userName"`
	OperationID   string          `json:"operationId"`
	Amount        int64           `json:"amount"`
	Summary       json.RawMessage `json:"summary"`
	Status        string          `json:"status"`
	StatusRaw     *string         `json:"statusRaw"`
	StatusSource  string          `json:"statusSource"`
	Outcome       *string         `json:"outcome"`
	LastCheckedAt *time.Time      `json:"lastCheckedAt"`
	PaidAt        *time.Time      `json:"paidAt"`
	CreatedAt     time.Time       `json:"createdAt"`
	ResolvedAt    *time.Time      `json:"resolvedAt"`
	ResolvedBy    *int64          `json:"resolvedBy"`
	ResolveNote   *string         `json:"resolveNote"`
	// Resolvable: the row is in a final state and may be marked resolved (false while it is still being verified)
	Resolvable bool `json:"resolvable"`
	// Refund: the latest refund event of this operation (refunded, refund_manual, …), null when none was started
	Refund *string `json:"refund"`
	// History: earlier «resolved» marks of a row that was opened again because it turned out paid
	History      json.RawMessage `json:"history"`
	RecheckCount int             `json:"recheckCount"`
}

const ledgerCols = `l.id, l.shop_kind, l.shop_id, coalesce(c.name_kk, p.name_kk, ''), coalesce(c.name_ru, p.name_ru, ''), l.order_id,
	coalesce(co.status, pj.status), coalesce(co.payment_status, pj.payment_status), l.user_id, coalesce(u.name, ''), l.operation_id, l.amount, l.summary,
	l.status, l.status_raw, l.status_source, l.outcome, l.last_checked_at, l.paid_at, l.created_at, l.resolved_at, l.resolved_by, l.resolve_note,
	` + ledgerResolvable + `, ` + ledgerRefund + `, l.history, l.recheck_count`

const ledgerFrom = ` from kaspi_payments l
	left join cafes c on l.shop_kind = 'cafe' and c.id = l.shop_id
	left join print_shops p on l.shop_kind = 'print' and p.id = l.shop_id
	left join cafe_orders co on l.shop_kind = 'cafe' and co.id = l.order_id
	left join print_jobs pj on l.shop_kind = 'print' and pj.id = l.order_id
	left join users u on u.id = l.user_id `

func scanLedger(row pgx.Row) (*LedgerRow, error) {
	var l LedgerRow
	var summary, history []byte
	err := row.Scan(&l.ID, &l.ShopKind, &l.ShopID, &l.ShopNameKK, &l.ShopNameRU, &l.OrderID, &l.OrderStatus, &l.OrderPayment, &l.UserID, &l.UserName,
		&l.OperationID, &l.Amount, &summary, &l.Status, &l.StatusRaw, &l.StatusSource, &l.Outcome, &l.LastCheckedAt, &l.PaidAt, &l.CreatedAt,
		&l.ResolvedAt, &l.ResolvedBy, &l.ResolveNote, &l.Resolvable, &l.Refund, &history, &l.RecheckCount)
	l.Summary, l.History = summary, history
	return &l, err
}

var (
	MsgLedgerNote     = httpx.Msg{KK: "Не істелгенін қысқаша жазыңыз (3–500 таңба).", RU: "Коротко напишите, что сделано (3–500 символов)."}
	MsgLedgerResolved = httpx.Msg{KK: "Бұл жазба шешілген не назар аударуды қажет етпейді. Бетті жаңартыңыз.", RU: "Эта запись уже решена или не требует внимания. Обновите страницу."}
	MsgLedgerWaiting  = httpx.Msg{KK: "Бұл төлем әлі тексерілуде. Kaspi жауабы келгенде не 24 сағат өткенде шешілді деп белгілей аласыз.", RU: "Этот платёж ещё проверяется. Отметить его решённым можно после ответа Kaspi или через 24 часа."}
)

// LedgerRoutes wires the admin list. The caller wraps patterns with its feature switch.
func LedgerRoutes(h func(pattern string, fn http.HandlerFunc)) {
	admin := func(fn auth.Handler) http.HandlerFunc { return auth.NeedRole(fn, "admin") }
	h("GET /api/admin/kaspi/payments", admin(ledgerList))
	h("POST /api/admin/kaspi/payments/{id}/resolve", auth.Write(admin(ledgerResolve)))
}

// GET /api/admin/kaspi/payments[?kind=cafe|print][&resolved=1]: the rows that need a person, oldest first; with
// resolved=1 the last hundred already dealt with.
func ledgerList(w http.ResponseWriter, r *http.Request, _ *auth.User) {
	ctx := r.Context()
	where, order := `l.resolved_at is null`, `l.created_at, l.id`
	if r.URL.Query().Get("resolved") == "1" {
		where, order = `l.resolved_at is not null`, `l.resolved_at desc, l.id desc`
	}
	kind := r.URL.Query().Get("kind")
	if kind != "" && kind != "cafe" && kind != "print" {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	out := []*LedgerRow{}
	var open int
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select `+ledgerCols+ledgerFrom+`where `+where+` and `+ledgerAttention+` and ($1 = '' or l.shop_kind = $1)
			order by `+order+` limit 100`, kind)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (*LedgerRow, error) { return scanLedger(row) })
		if err != nil {
			return err
		}
		return tx.QueryRow(ctx, `select count(*) from kaspi_payments l where l.resolved_at is null and `+ledgerAttention+` and ($1 = '' or l.shop_kind = $1)`, kind).Scan(&open)
	})
	if err != nil {
		log.Printf("shopkit: ledger list: %v", err)
		httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"payments": out, "open": open})
}

// POST /api/admin/kaspi/payments/{id}/resolve {"note": "..."}: an admin dealt with the row by hand (talked to
// the shop, the student got the order or the money back at the counter). Bookkeeping only: it moves no money
// and changes no order. Only a row in a final state (ledgerResolvable): a payment still being verified answers
// 409 not_final, so a «resolved» mark cannot hide a payment that is found later.
func ledgerResolve(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := pathID(r)
	var in struct {
		Note string `json:"note"`
	}
	if !ok || httpx.Decode(r, &in, 4<<10) != nil {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	note := strings.TrimSpace(in.Note)
	if n := len([]rune(note)); n < 3 || n > 500 {
		httpx.Error(w, r, http.StatusBadRequest, "bad_note", MsgLedgerNote)
		return
	}
	ctx := r.Context()
	var row *LedgerRow
	var missing, waiting bool
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `update kaspi_payments l set resolved_at = now(), resolved_by = $2, resolve_note = $3, updated_at = now()
			where l.id = $1 and l.resolved_at is null and `+ledgerAttention+` and `+ledgerResolvable, id, u.ID, note)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			err := tx.QueryRow(ctx, `select coalesce(l.resolved_at is null and `+ledgerAttention+`, false) from kaspi_payments l where l.id = $1`, id).Scan(&waiting)
			if errors.Is(err, pgx.ErrNoRows) {
				missing, err = true, nil
			}
			return err
		}
		row, err = scanLedger(tx.QueryRow(ctx, `select `+ledgerCols+ledgerFrom+`where l.id = $1`, id))
		return err
	})
	switch {
	case err != nil:
		log.Printf("shopkit: ledger resolve %d: %v", id, err)
		httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
	case missing:
		httpx.Error(w, r, http.StatusNotFound, "not_found", httpx.MsgNotFound)
	case waiting:
		httpx.Error(w, r, http.StatusConflict, "not_final", MsgLedgerWaiting)
	case row == nil:
		httpx.Error(w, r, http.StatusConflict, "bad_state", MsgLedgerResolved)
	default:
		log.Printf("shopkit: admin %d resolved Kaspi payment %d (%s %d, operation %s)", u.ID, row.ID, row.ShopKind, row.OrderID, row.OperationID)
		httpx.JSON(w, http.StatusOK, map[string]any{"payment": row})
	}
}
