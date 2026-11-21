package exam

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// Op is one client action from the offline outbox.
type Op struct {
	Seq       int64           `json:"seq"`
	RunID     int64           `json:"run_id"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
	ElapsedMS int64           `json:"elapsed_ms"`
	ClientAt  *time.Time      `json:"client_at"`
}

type syncIn struct {
	SessionID string `json:"session_id"`
	Ops       []Op   `json:"ops"`
	// More: the outbox holds more ops than this batch (the client sends the rest right after this response).
	// A full batch (MaxOps ops) counts as More as well.
	More bool `json:"more"`
}

type rejected struct {
	Seq  int64  `json:"seq"`
	Code string `json:"code"`
}

// MaxOps caps one sync batch; ElapsedSlackMS is how far past the module duration an op's own clock may be.
const (
	MaxOps         = 500
	MaxSyncBytes   = 900 << 10 // the client keeps batches at ≤ ~800 KB; above this → 413 body_too_large
	ElapsedSlackMS = 2000
	ContactSlackMS = 5000 // network/clock slack for "made after the last contact"
	MaxEvents      = 2000
)

// clientEvents are the event kinds a client may log (takeover/late_sync_rejected/time_up are server-made).
var clientEvents = []string{"focus_lost", "focus_back", "reload", "offline", "online", "audio_error", "audio_stall",
	"paste", "upload_failed"}

type itemInfo struct {
	moduleID int64
	typ      string
	data     ItemData
}

// syncOps: POST /api/exam/attempts/{id}/sync — applies a batch of ops in seq order. Idempotency is per item and
// field group (value / mark / eliminate / time): an op whose seq is not newer than the last one applied to the same
// field is reported as rejected "stale" (a replay or a reordered delivery), never silently dropped; events use the
// attempt's last_seq. last_seq itself only serves the submit flush check. Response writes run as app_user under RLS (app_exam_run_writable: the database
// enforces the clock); everything else is checked here first so a refused op is reported, not raised.
func syncOps(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := pathID(r, "id")
	if !ok {
		fail(w, r, "attempt_not_found", http.StatusNotFound)
		return
	}
	var in syncIn
	if err := httpx.Decode(r, &in, MaxSyncBytes); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) { // the client splits the outbox and sends the rest with more:true
			fail(w, r, "body_too_large", http.StatusRequestEntityTooLarge)
			return
		}
		bad(w, r)
		return
	}
	if len(in.Ops) > MaxOps {
		fail(w, r, "too_many_ops", http.StatusRequestEntityTooLarge)
		return
	}
	sort.SliceStable(in.Ops, func(i, j int) bool { return in.Ops[i].Seq < in.Ops[j].Seq })
	var out map[string]any
	var serverAt time.Time
	err := db.Tx(r.Context(), func(tx pgx.Tx) error {
		ctx := r.Context()
		a, err := ownAttempt(ctx, tx, id, u.ID, true)
		if err != nil {
			return err
		}
		if err := expireDue(ctx, tx, a); err != nil {
			return err
		}
		if err := checkWriter(a, sessionOf(r, in.SessionID)); err != nil {
			return err
		}
		runs, err := runsOf(ctx, tx, a.ID)
		if err != nil {
			return err
		}
		byID := map[int64]*runRow{}
		var modules []int64
		for _, x := range runs {
			byID[x.ID] = x
			if x.Status == "active" {
				modules = append(modules, x.ModuleID)
			}
		}
		items, err := itemsOf(ctx, tx, modules)
		if err != nil {
			return err
		}
		var events int
		if err := tx.QueryRow(ctx, "select count(*) from exam_events where attempt_id = $1", a.ID).Scan(&events); err != nil {
			return err
		}
		now, err := dbNow(ctx, tx)
		if err != nil {
			return err
		}
		serverAt = now
		rej := []rejected{}
		type lateEv struct {
			run  int64
			kind string
			data []byte
		}
		var late []lateEv
		var accepted []Op
		maxSeq := a.LastSeq
		newElapsed := map[int64]int64{} // per run: highest elapsed_ms of a new (seq > last_seq) accepted op
		batchMax := map[int64]int64{}   // per run: highest elapsed_ms accepted in this batch (flush floor)
		for _, x := range runs {
			newElapsed[x.ID] = x.LastElapsedMS
		}
		// per item and field: the seq already applied, read first so a retry of an applied op is "stale" even
		// after the deadline (never deadline_passed)
		fieldSeq, err := fieldSeqs(ctx, tx, a.ID)
		if err != nil {
			return err
		}
		for _, op := range in.Ops {
			if op.Seq <= 0 {
				rej = append(rej, rejected{op.Seq, "bad_op"})
				continue
			}
			if op.Seq > maxSeq {
				maxSeq = op.Seq
			}
			if op.Type == "event" {
				if op.Seq <= a.LastSeq {
					rej = append(rej, rejected{op.Seq, "stale"}) // events are replay-safe by the attempt counter
					continue
				}
				accepted = append(accepted, op)
				continue
			}
			x := byID[op.RunID]
			if x == nil {
				rej = append(rej, rejected{op.Seq, "run_not_active"})
				continue
			}
			if x.Status != "active" {
				code := "run_not_active"
				if x.Status == "expired" {
					code = "offline_grace_over"
				}
				rej = append(rej, rejected{op.Seq, code})
				continue
			}
			if x.WritableUntil != nil && now.After(*x.WritableUntil) {
				rej = append(rej, rejected{op.Seq, "offline_grace_over"})
				continue
			}
			if fs := fieldKey(op); fs.item != 0 && op.Seq <= fieldSeq[fs] {
				rej = append(rej, rejected{op.Seq, "stale"}) // already applied (retry) or older than what is there
				continue
			}
			// elapsed_ms is required: ms since run.started_at on the server-offset clock (see docs/exam-sim.md)
			if op.ElapsedMS <= 0 {
				rej = append(rej, rejected{op.Seq, "bad_elapsed"})
				continue
			}
			fresh := op.Seq > a.LastSeq
			if fresh && op.ElapsedMS < newElapsed[x.ID]-ElapsedSlackMS {
				// a newer op cannot be much older than an applied one; clock jitter within the slack is fine
				rej = append(rej, rejected{op.Seq, "bad_elapsed"})
				continue
			}
			afterDeadline := x.DeadlineAt != nil && now.After(*x.DeadlineAt)
			tooLate := x.DurationSec != nil && op.ElapsedMS > int64(*x.DurationSec)*1000+ElapsedSlackMS
			if afterDeadline && !tooLate && x.LastContactAt != nil && x.StartedAt != nil {
				// an op made before the last contact would have been flushed then: only offline work after it counts
				contact := x.LastContactAt.Sub(*x.StartedAt).Milliseconds()
				if op.ElapsedMS < contact-ContactSlackMS {
					tooLate = true
				}
			}
			if tooLate {
				rej = append(rej, rejected{op.Seq, "deadline_passed"})
				d, _ := json.Marshal(map[string]any{"seq": op.Seq, "type": op.Type, "elapsed_ms": op.ElapsedMS})
				late = append(late, lateEv{x.ID, "late_sync_rejected", d})
				continue
			}
			if code := validateOp(op, x, items); code != "" {
				rej = append(rej, rejected{op.Seq, code})
				continue
			}
			if fresh && op.ElapsedMS > newElapsed[x.ID] {
				newElapsed[x.ID] = op.ElapsedMS
			}
			if op.ElapsedMS > batchMax[x.ID] {
				batchMax[x.ID] = op.ElapsedMS
			}
			if fs := fieldKey(op); fs.item != 0 {
				fieldSeq[fs] = op.Seq // a duplicate inside the same batch is stale too
			}
			if afterDeadline {
				d, _ := json.Marshal(map[string]any{"seq": op.Seq, "type": op.Type, "elapsed_ms": op.ElapsedMS,
					"late_ms": now.Sub(*x.DeadlineAt).Milliseconds()})
				late = append(late, lateEv{x.ID, "late_sync_accepted", d})
			}
			accepted = append(accepted, op)
		}
		// student phase: response writes under RLS, one savepoint per op
		if _, err := tx.Exec(ctx, "select set_config('app.user_id', $1, true), set_config('role', 'app_user', true)",
			strconv.FormatInt(u.ID, 10)); err != nil {
			return err
		}
		var evOps []Op
		for _, op := range accepted {
			if op.Type == "event" {
				evOps = append(evOps, op)
				continue
			}
			n, err := applyOp(ctx, tx, a.ID, byID[op.RunID], op)
			switch {
			case err != nil: // RLS refused: the clock passed between the check and the write
				rej = append(rej, rejected{op.Seq, "run_not_active"})
			case n == 0: // the same field of this item already holds a newer op
				rej = append(rej, rejected{op.Seq, "stale"})
			}
		}
		if _, err := tx.Exec(ctx, "reset role"); err != nil {
			return err
		}
		for _, op := range evOps {
			var ev struct {
				Kind string          `json:"kind"`
				Data json.RawMessage `json:"data"`
			}
			if json.Unmarshal(op.Payload, &ev) != nil || !slices.Contains(clientEvents, ev.Kind) || len(ev.Data) > 2048 {
				rej = append(rej, rejected{op.Seq, "bad_op"})
				continue
			}
			if events >= MaxEvents {
				continue
			}
			data := []byte(ev.Data)
			if len(data) == 0 || string(data) == "null" {
				data = []byte("{}")
			}
			var runID *int64
			if byID[op.RunID] != nil {
				runID = &op.RunID
			}
			if _, err := tx.Exec(ctx, `insert into exam_events (attempt_id, run_id, kind, data, client_at)
				values ($1, $2, $3, $4, $5)`, a.ID, runID, ev.Kind, string(data), op.ClientAt); err != nil {
				return err
			}
			events++
		}
		for _, l := range late {
			if events >= MaxEvents && l.kind == "late_sync_rejected" {
				continue // the accepted-late trail is kept even past the cap: the result flags it
			}
			if _, err := tx.Exec(ctx, `insert into exam_events (attempt_id, run_id, kind, data) values ($1, $2, $3, $4)`,
				a.ID, l.run, l.kind, string(l.data)); err != nil {
				return err
			}
			events++
		}
		// this sync is a contact. The flush floor says up to where the client's outbox is now delivered: a partial
		// (last) batch flushed everything → now(); a full batch or more:true flushed only up to its newest op →
		// started_at + max elapsed_ms of this batch, so the next batch of the same reconnect still counts.
		more := in.More || len(in.Ops) >= MaxOps
		for _, x := range runs {
			if x.Status != "active" {
				continue
			}
			// more:true moves the floor only to the batch's newest op of this run; a batch with no op of this run
			// (empty, events only) is an ordinary contact (floor = now), so `more` cannot freeze the floor
			if more && batchMax[x.ID] > 0 {
				if _, err := tx.Exec(ctx, `update exam_module_runs set
						last_contact_at = greatest(coalesce(last_contact_at, started_at), started_at + make_interval(secs => $2::float8 / 1000)),
						last_elapsed_ms = greatest(last_elapsed_ms, $3) where id = $1`, x.ID, batchMax[x.ID], newElapsed[x.ID]); err != nil {
					return err
				}
				continue
			}
			if _, err := tx.Exec(ctx, `update exam_module_runs set last_contact_at = now(),
				last_elapsed_ms = greatest(last_elapsed_ms, $2) where id = $1`, x.ID, newElapsed[x.ID]); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, "update exam_attempts set last_seq = greatest(last_seq, $2), session_seen_at = now() where id = $1",
			a.ID, maxSeq); err != nil {
			return err
		}
		sort.Slice(rej, func(i, j int) bool { return rej[i].Seq < rej[j].Seq })
		type runState struct {
			ID         int64      `json:"id"`
			Status     string     `json:"status"`
			DeadlineAt *time.Time `json:"deadline_at"`
		}
		rs := make([]runState, 0, len(runs))
		for _, x := range runs {
			rs = append(rs, runState{x.ID, x.Status, x.DeadlineAt})
		}
		out = map[string]any{"applied_seq": maxSeq, "rejected": rej, "runs": rs}
		return nil
	})
	if err != nil {
		respond(w, r, "sync", err)
		return
	}
	out["server_now"] = fmtNow(serverAt)
	httpx.JSON(w, http.StatusOK, out)
}

type fieldRef struct {
	item  int64
	field string
}

// fieldKey names the response field an item op writes ({0, ""} for anything else).
func fieldKey(op Op) fieldRef {
	f := map[string]string{"answer": "value", "mark": "mark", "eliminate": "elim", "time": "time"}[op.Type]
	if f == "" {
		return fieldRef{}
	}
	var p itemOp
	if json.Unmarshal(op.Payload, &p) != nil || p.ItemID <= 0 {
		return fieldRef{}
	}
	return fieldRef{p.ItemID, f}
}

func fieldSeqs(ctx context.Context, tx pgx.Tx, attemptID int64) (map[fieldRef]int64, error) {
	out := map[fieldRef]int64{}
	rows, err := tx.Query(ctx, `select item_id, value_seq, mark_seq, elim_seq, time_seq from exam_responses where attempt_id = $1`, attemptID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item, v, m, e, t int64
		if err := rows.Scan(&item, &v, &m, &e, &t); err != nil {
			return nil, err
		}
		out[fieldRef{item, "value"}], out[fieldRef{item, "mark"}], out[fieldRef{item, "elim"}], out[fieldRef{item, "time"}] = v, m, e, t
	}
	return out, rows.Err()
}

func itemsOf(ctx context.Context, tx pgx.Tx, modules []int64) (map[int64]itemInfo, error) {
	out := map[int64]itemInfo{}
	if len(modules) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, "select id, module_id, type, data from exam_items where module_id = any($1)", modules)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var it itemInfo
		var data []byte
		if err := rows.Scan(&id, &it.moduleID, &it.typ, &data); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(data, &it.data)
		out[id] = it
	}
	return out, rows.Err()
}

type itemOp struct {
	ItemID int64           `json:"item_id"`
	Value  json.RawMessage `json:"value"`
	On     bool            `json:"on"`
	IDs    []string        `json:"ids"`
	MS     int             `json:"ms"`
}

// validateOp checks an item op's shape against the item; "" = fine.
func validateOp(op Op, x *runRow, items map[int64]itemInfo) string {
	var p itemOp
	if len(op.Payload) == 0 || json.Unmarshal(op.Payload, &p) != nil {
		return "bad_op"
	}
	it, ok := items[p.ItemID]
	if !ok || it.moduleID != x.ModuleID {
		return "bad_item"
	}
	ids := make([]string, len(it.data.Options))
	for i, o := range it.data.Options {
		ids[i] = o.ID
	}
	switch op.Type {
	case "answer":
		if len(p.Value) > 25<<10 {
			return "too_large"
		}
		if len(p.Value) == 0 || string(p.Value) == "null" {
			return ""
		}
		switch it.typ {
		case "mcq":
			var s string
			if json.Unmarshal(p.Value, &s) != nil || !slices.Contains(ids, s) {
				return "bad_value"
			}
		case "mcq_multi":
			var sel []string
			if json.Unmarshal(p.Value, &sel) != nil || len(sel) > len(ids) {
				return "bad_value"
			}
			for _, s := range sel {
				if !slices.Contains(ids, s) {
					return "bad_value"
				}
			}
		case "essay":
			var e struct {
				Text  string `json:"text"`
				Words int    `json:"words"`
			}
			if json.Unmarshal(p.Value, &e) != nil || utf8.RuneCountInString(e.Text) > 20000 {
				return "bad_value"
			}
		default:
			var s string
			if json.Unmarshal(p.Value, &s) != nil || utf8.RuneCountInString(s) > 200 {
				return "bad_value"
			}
		}
	case "mark":
	case "eliminate":
		if len(p.IDs) > 10 {
			return "bad_value"
		}
		for _, s := range p.IDs {
			if !slices.Contains(ids, s) {
				return "bad_value"
			}
		}
	case "time":
		if p.MS < 0 || p.MS > 4*3600*1000 {
			return "bad_value"
		}
	default:
		return "unsupported_op"
	}
	return ""
}

// applyOp upserts one response field inside a savepoint as app_user. Returns rows affected (0 = stale for that field).
func applyOp(ctx context.Context, tx pgx.Tx, attemptID int64, x *runRow, op Op) (int64, error) {
	var p itemOp
	_ = json.Unmarshal(op.Payload, &p)
	var col, set, seqCol string
	var arg any
	switch op.Type {
	case "answer":
		col, seqCol, set = "value", "value_seq", "value = excluded.value"
		if len(p.Value) == 0 || string(p.Value) == "null" {
			arg = nil
		} else {
			arg = string(p.Value)
		}
	case "mark":
		col, seqCol, set, arg = "marked", "mark_seq", "marked = excluded.marked", p.On
	case "eliminate":
		ids := p.IDs
		if ids == nil {
			ids = []string{}
		}
		slices.Sort(ids)
		col, seqCol, set, arg = "eliminated", "elim_seq", "eliminated = excluded.eliminated", slices.Compact(ids)
	case "time":
		col, seqCol, set, arg = "time_spent_ms", "time_seq",
			"time_spent_ms = least(exam_responses.time_spent_ms + excluded.time_spent_ms, 86400000)", p.MS
	}
	sp, err := tx.Begin(ctx)
	if err != nil {
		return 0, err
	}
	tag, err := sp.Exec(ctx, `insert into exam_responses (attempt_id, item_id, run_id, module_id, `+col+`, `+seqCol+`, client_seq)
		values ($1, $2, $3, $4, $5, $6, $6)
		on conflict (attempt_id, item_id) do update set `+set+`, `+seqCol+` = excluded.`+seqCol+`,
			client_seq = greatest(exam_responses.client_seq, excluded.client_seq)
		where exam_responses.`+seqCol+` < excluded.`+seqCol, attemptID, p.ItemID, x.ID, x.ModuleID, arg, op.Seq)
	if err != nil {
		_ = sp.Rollback(ctx)
		return 0, err
	}
	return tag.RowsAffected(), sp.Commit(ctx)
}
