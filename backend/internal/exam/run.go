package exam

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// runForUser locks the run's attempt (owner check) and returns both. 404 for someone else's run.
func runForUser(ctx context.Context, tx pgx.Tx, runID, uid int64) (*attemptRow, *runRow, error) {
	var attemptID int64
	err := tx.QueryRow(ctx, "select attempt_id from exam_module_runs where id = $1", runID).Scan(&attemptID)
	if isNoRows(err) {
		return nil, nil, apiErr("run_not_active", http.StatusNotFound)
	}
	if err != nil {
		return nil, nil, err
	}
	a, err := ownAttempt(ctx, tx, attemptID, uid, true)
	if err != nil {
		return nil, nil, err
	}
	if err := expireDue(ctx, tx, a); err != nil {
		return nil, nil, err
	}
	run, err := runByID(ctx, tx, runID)
	return a, run, err
}

// startRun: POST /api/exam/runs/{runId}/start — starts the module clock (idempotent: a second call returns the same
// deadline) and returns the module content. 409 run_locked while an earlier run is open, break_running during a break.
func startRun(w http.ResponseWriter, r *http.Request, u *auth.User) {
	runID, ok := pathID(r, "runId")
	if !ok {
		fail(w, r, "run_not_active", http.StatusNotFound)
		return
	}
	var run *runRow
	var serverAt time.Time
	err := db.Tx(r.Context(), func(tx pgx.Tx) error {
		var err error
		if serverAt, err = dbNow(r.Context(), tx); err != nil {
			return err
		}
		a, x, err := runForUser(r.Context(), tx, runID, u.ID)
		if err != nil {
			return err
		}
		if err := checkWriter(a, sessionOf(r, "")); err != nil {
			return err
		}
		run = x
		switch x.Status {
		case "active":
			return nil
		case "pending":
		default:
			return apiErr("run_not_active", http.StatusConflict)
		}
		var earlier bool
		if err := tx.QueryRow(r.Context(), `select exists (select 1 from exam_module_runs where attempt_id = $1 and position < $2
			and status in ('pending', 'active'))`, a.ID, x.Position).Scan(&earlier); err != nil {
			return err
		}
		if earlier {
			return apiErr("run_locked", http.StatusConflict)
		}
		if a.BreakEndsAt != nil && a.BreakEndsAt.After(serverAt) {
			return &apiError{code: "break_running", status: http.StatusConflict, extra: map[string]any{"break_ends_at": a.BreakEndsAt}}
		}
		// the clock starts now: content is served in this response
		if _, err := tx.Exec(r.Context(), `update exam_module_runs r set status = 'active', started_at = now(), last_contact_at = now(),
				deadline_at = now() + make_interval(secs => m.duration_sec),
				writable_until = now() + make_interval(secs => m.duration_sec + $2)
			from exam_modules m where m.id = r.module_id and r.id = $1`, x.ID, a.Grace); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), "update exam_attempts set session_seen_at = now(), break_ends_at = null where id = $1", a.ID); err != nil {
			return err
		}
		run, err = runByID(r.Context(), tx, runID)
		return err
	})
	if err != nil {
		respond(w, r, "start run", err)
		return
	}
	c, err := contentAsUser(r.Context(), u.ID, run.ModuleID)
	if err != nil {
		internal(w, r, "start content", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"run": run, "content": c, "server_now": fmtNow(serverAt)})
}

// runContent: GET /api/exam/runs/{runId}/content — the started module's content again (reload).
func runContent(w http.ResponseWriter, r *http.Request, u *auth.User) {
	runID, ok := pathID(r, "runId")
	if !ok {
		fail(w, r, "run_not_active", http.StatusNotFound)
		return
	}
	var run *runRow
	var serverAt time.Time
	err := db.Tx(r.Context(), func(tx pgx.Tx) error {
		var err error
		if serverAt, err = dbNow(r.Context(), tx); err != nil {
			return err
		}
		_, x, err := runForUser(r.Context(), tx, runID, u.ID)
		if err != nil {
			return err
		}
		if x.StartedAt == nil {
			return apiErr("run_not_active", http.StatusConflict)
		}
		run = x
		return nil
	})
	if err != nil {
		respond(w, r, "run content", err)
		return
	}
	c, err := contentAsUser(r.Context(), u.ID, run.ModuleID)
	if err != nil {
		internal(w, r, "run content", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"run": run, "content": c, "server_now": fmtNow(serverAt)})
}

type submitIn struct {
	SessionID string `json:"session_id"`
	LastSeq   int64  `json:"last_seq"`
}

// submitRun: POST /api/exam/runs/{runId}/submit — grade the run and say what comes next. Idempotent: an already
// submitted or expired run returns the same body.
func submitRun(w http.ResponseWriter, r *http.Request, u *auth.User) {
	runID, ok := pathID(r, "runId")
	if !ok {
		fail(w, r, "run_not_active", http.StatusNotFound)
		return
	}
	var in submitIn
	if err := httpx.Decode(r, &in, 4<<10); err != nil {
		bad(w, r)
		return
	}
	var out map[string]any
	var serverAt time.Time
	err := db.Tx(r.Context(), func(tx pgx.Tx) error {
		var err error
		if serverAt, err = dbNow(r.Context(), tx); err != nil {
			return err
		}
		a, x, err := runForUser(r.Context(), tx, runID, u.ID)
		if err != nil {
			return err
		}
		if x.Status == "active" {
			if err := checkWriter(a, sessionOf(r, in.SessionID)); err != nil {
				return err
			}
			// flush check: the client may not submit while ops it already made are still unsynced
			if in.LastSeq > a.LastSeq {
				return &apiError{code: "sync_pending", status: http.StatusConflict, extra: map[string]any{"last_seq": a.LastSeq}}
			}
			if _, err := tx.Exec(r.Context(), "update exam_module_runs set status = 'submitted', submitted_at = now() where id = $1", x.ID); err != nil {
				return err
			}
			if _, err := gradeRun(r.Context(), tx, a.ID, x.ID); err != nil {
				return err
			}
			// a section break starts after the last module of a section that has one
			var nextSection *int64
			_ = tx.QueryRow(r.Context(), `select section_id from exam_module_runs where attempt_id = $1 and position > $2
				and status = 'pending' order by position limit 1`, a.ID, x.Position).Scan(&nextSection)
			if x.BreakAfterSec > 0 && nextSection != nil && *nextSection != x.SectionID {
				if err := tx.QueryRow(r.Context(), `update exam_attempts set break_ends_at = now() + make_interval(secs => $2)
					where id = $1 returning break_ends_at`, a.ID, x.BreakAfterSec).Scan(&a.BreakEndsAt); err != nil {
					return err
				}
			}
			var open bool
			if err := tx.QueryRow(r.Context(), `select exists (select 1 from exam_module_runs where attempt_id = $1
				and status in ('pending', 'active'))`, a.ID).Scan(&open); err != nil {
				return err
			}
			if !open {
				if err := finalize(r.Context(), tx, a, "scored"); err != nil {
					return err
				}
			}
			if x, err = runByID(r.Context(), tx, runID); err != nil {
				return err
			}
		} else if x.Status == "pending" {
			return apiErr("run_not_active", http.StatusConflict)
		}
		next, err := nextStep(r.Context(), tx, a, x)
		if err != nil {
			return err
		}
		// raw_correct stays server-side until the attempt is finished: no correctness leak mid-test
		out = map[string]any{"run": map[string]any{"id": x.ID, "status": x.Status, "submitted_at": x.SubmittedAt}, "next": next}
		return nil
	})
	if err != nil {
		respond(w, r, "submit run", err)
		return
	}
	out["server_now"] = fmtNow(serverAt)
	httpx.JSON(w, http.StatusOK, out)
}

// nextStep says where the runner goes after run x: the next module, a section intro, a break or the end.
func nextStep(ctx context.Context, tx pgx.Tx, a *attemptRow, x *runRow) (map[string]any, error) {
	var nextID, nextSection int64
	err := tx.QueryRow(ctx, `select id, section_id from exam_module_runs where attempt_id = $1 and status in ('pending', 'active')
		order by position limit 1`, a.ID).Scan(&nextID, &nextSection)
	if isNoRows(err) {
		var status string
		if err := tx.QueryRow(ctx, "select status from exam_attempts where id = $1", a.ID).Scan(&status); err != nil {
			return nil, err
		}
		return map[string]any{"kind": "finished", "attempt_status": status}, nil
	}
	if err != nil {
		return nil, err
	}
	var breakEnds *time.Time
	var inBreak bool
	if err := tx.QueryRow(ctx, "select break_ends_at, coalesce(break_ends_at > now(), false) from exam_attempts where id = $1",
		a.ID).Scan(&breakEnds, &inBreak); err != nil {
		return nil, err
	}
	if inBreak {
		return map[string]any{"kind": "break", "run_id": nextID, "break_ends_at": breakEnds}, nil
	}
	if nextSection != x.SectionID {
		return map[string]any{"kind": "section_intro", "run_id": nextID}, nil
	}
	return map[string]any{"kind": "module", "run_id": nextID}, nil
}
