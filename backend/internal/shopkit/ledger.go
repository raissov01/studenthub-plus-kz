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
// each at most once per recheckEvery in the periodic pass (at once when the shop's session comes back).
const (
	recheckWindow = "24 hours"
	recheckEvery  = 5 * time.Minute
	recheckBatch  = 50
)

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

// LedgerRecord notes what Kaspi said about an operation, inside the transaction that reconciled the order (so
// the order's row lock orders concurrent reports). A paid row never changes again; a waiting or unreadable
// answer only moves last_checked_at. outcome is what the answer did to the order.
func LedgerRecord(ctx context.Context, tx pgx.Tx, op string, st payments.State, raw, source, outcome string) error {
	if st == payments.StatePaid || st == payments.StateFailed || st == payments.StateExpired {
		tag, err := tx.Exec(ctx, `update kaspi_payments set status = $2, status_raw = nullif(left($3, 60), ''), status_source = $4, outcome = left($5, 40),
			paid_at = case when $2 = 'paid' then now() else paid_at end, last_checked_at = now(), updated_at = now()
			where operation_id = $1 and status not in ('paid', $2)`, op, string(st), raw, source, outcome)
		if err != nil || tag.RowsAffected() > 0 {
			return err
		}
	}
	_, err := tx.Exec(ctx, `update kaspi_payments set last_checked_at = now() where operation_id = $1`, op)
	return err
}

// LedgerPaid reports whether the ledger already knows the operation as paid.
func LedgerPaid(ctx context.Context, tx pgx.Tx, op string) (bool, error) {
	var paid bool
	err := tx.QueryRow(ctx, `select status = 'paid' from kaspi_payments where operation_id = $1 for update`, op).Scan(&paid)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return paid, err
}

// LedgerMark moves a waiting operation to «unverified» (Kaspi could not be read after the payment timeout) or
// «timed_out» (Kaspi still said «waiting» after it). A final status is never overwritten.
func LedgerMark(ctx context.Context, tx pgx.Tx, op, status, source string) error {
	from := []string{"pending"}
	if status == "timed_out" {
		from = append(from, "unverified")
	}
	_, err := tx.Exec(ctx, `update kaspi_payments set status = $2, status_source = $3, updated_at = now() where operation_id = $1 and status = any($4)`,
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

// Due lists the kind's unverified and timed-out operations of the last day that a re-check should ask about:
// only shops whose session works, and not the operations the poller already follows (the order still waits on
// exactly this QR). shopID 0 means every shop; force ignores the per-operation pause (a session just came back).
func (l Ledger) Due(ctx context.Context, shopID int64, force bool) ([]LedgerOp, error) {
	pause := recheckEvery.Seconds()
	if force {
		pause = 0
	}
	var out []LedgerOp
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select l.shop_id, l.order_id, l.operation_id from kaspi_payments l
			where l.shop_kind = $1 and l.status in ('unverified', 'timed_out') and l.created_at >= now() - interval '`+recheckWindow+`'
			  and ($2::bigint = 0 or l.shop_id = $2)
			  and (l.last_checked_at is null or l.last_checked_at <= now() - make_interval(secs => $3::double precision))
			  and exists (select 1 from `+l.Sessions.Table+` k where k.`+l.Sessions.Key+` = l.shop_id and not k.broken)
			  and not exists (select 1 from `+l.Orders+` o where o.id = l.order_id and o.payment_status = 'pending' and o.kaspi_operation_id = l.operation_id)
			order by l.last_checked_at nulls first, l.id limit $4`, l.Kind, shopID, pause, recheckBatch)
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
}

const ledgerCols = `l.id, l.shop_kind, l.shop_id, coalesce(c.name_kk, p.name_kk, ''), coalesce(c.name_ru, p.name_ru, ''), l.order_id,
	coalesce(co.status, pj.status), coalesce(co.payment_status, pj.payment_status), l.user_id, coalesce(u.name, ''), l.operation_id, l.amount, l.summary,
	l.status, l.status_raw, l.status_source, l.outcome, l.last_checked_at, l.paid_at, l.created_at, l.resolved_at, l.resolved_by, l.resolve_note`

const ledgerFrom = ` from kaspi_payments l
	left join cafes c on l.shop_kind = 'cafe' and c.id = l.shop_id
	left join print_shops p on l.shop_kind = 'print' and p.id = l.shop_id
	left join cafe_orders co on l.shop_kind = 'cafe' and co.id = l.order_id
	left join print_jobs pj on l.shop_kind = 'print' and pj.id = l.order_id
	left join users u on u.id = l.user_id `

func scanLedger(row pgx.Row) (*LedgerRow, error) {
	var l LedgerRow
	var summary []byte
	err := row.Scan(&l.ID, &l.ShopKind, &l.ShopID, &l.ShopNameKK, &l.ShopNameRU, &l.OrderID, &l.OrderStatus, &l.OrderPayment, &l.UserID, &l.UserName,
		&l.OperationID, &l.Amount, &summary, &l.Status, &l.StatusRaw, &l.StatusSource, &l.Outcome, &l.LastCheckedAt, &l.PaidAt, &l.CreatedAt,
		&l.ResolvedAt, &l.ResolvedBy, &l.ResolveNote)
	l.Summary = summary
	return &l, err
}

var (
	MsgLedgerNote     = httpx.Msg{KK: "Не істелгенін қысқаша жазыңыз (3–500 таңба).", RU: "Коротко напишите, что сделано (3–500 символов)."}
	MsgLedgerResolved = httpx.Msg{KK: "Бұл жазба шешілген не назар аударуды қажет етпейді. Бетті жаңартыңыз.", RU: "Эта запись уже решена или не требует внимания. Обновите страницу."}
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
// and changes no order.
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
	var missing bool
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `update kaspi_payments l set resolved_at = now(), resolved_by = $2, resolve_note = $3, updated_at = now()
			where l.id = $1 and l.resolved_at is null and `+ledgerAttention, id, u.ID, note)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			var exists bool
			if err := tx.QueryRow(ctx, `select exists (select 1 from kaspi_payments where id = $1)`, id).Scan(&exists); err != nil {
				return err
			}
			missing = !exists
			return nil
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
	case row == nil:
		httpx.Error(w, r, http.StatusConflict, "bad_state", MsgLedgerResolved)
	default:
		log.Printf("shopkit: admin %d resolved Kaspi payment %d (%s %d, operation %s)", u.ID, row.ID, row.ShopKind, row.OrderID, row.OperationID)
		httpx.JSON(w, http.StatusOK, map[string]any{"payment": row})
	}
}
