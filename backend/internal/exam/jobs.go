package exam

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/cronrun"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// enqueue adds (or re-arms) a job; unique on (kind, ref_id).
func enqueue(ctx context.Context, tx pgx.Tx, kind string, ref int64) error {
	// re-arming bumps generation, so a run that claimed the previous generation cannot mark this one done
	_, err := tx.Exec(ctx, `insert into exam_jobs (kind, ref_id) values ($1, $2)
		on conflict (kind, ref_id) do update set status = 'queued', tries = 0, run_after = now(), locked_until = null,
			last_error = null, generation = exam_jobs.generation + 1`,
		kind, ref)
	return err
}

// CronStats is what GET /api/cron/exam reports.
type CronStats struct {
	Expired   int  `json:"expired"`
	Finalized int  `json:"finalized"`
	Jobs      int  `json:"jobs"`
	JobErrors int  `json:"job_errors"`
	Abandoned int  `json:"abandoned"`
	Errors    int  `json:"errors"`            // attempts that failed this sweep (logged; the next sweep retries them)
	Stopped   bool `json:"stopped,omitempty"` // the time budget elapsed during the sweep
}

// IdleAbandon is how long an untouched in-progress attempt waits before it is closed with a partial score.
const IdleAbandon = 7 * 24 * time.Hour

// RunCron does one sweep: expire overdue runs and finalise attempts with nothing left to sit, run due jobs, close
// idle attempts. Each attempt is handled in its own transaction under its row lock (shared with the handlers).
func RunCron(ctx context.Context) (CronStats, error) {
	var st CronStats
	deadline := time.Now().Add(45 * time.Second)
	var ids []int64
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select distinct r.attempt_id from exam_module_runs r join exam_attempts a on a.id = r.attempt_id
			where r.status = 'active' and r.writable_until < now() and a.status = 'in_progress' limit 500`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return rows.Err()
	})
	if err != nil {
		return st, err
	}
	for _, id := range ids {
		if time.Now().After(deadline) {
			break
		}
		var n int
		var finalized bool
		err := db.Tx(ctx, func(tx pgx.Tx) error {
			a, err := lockAttempt(ctx, tx, id, true)
			if err != nil {
				return err
			}
			before := a.Status
			if n, err = expireDueN(ctx, tx, a); err != nil {
				return err
			}
			finalized = before == "in_progress" && a.Status != "in_progress"
			return nil
		})
		if err != nil { // one broken attempt must not stop the sweep
			st.Errors++
			log.Printf("exam: cron: expire attempt %d: %v", id, err)
			continue
		}
		st.Expired += n
		if finalized {
			st.Finalized++
		}
	}
	// jobs: claim one at a time with skip locked (rescore_item, finalize_attempt in slice 1)
	for time.Now().Before(deadline) {
		done, err := runOneJob(ctx)
		if err != nil {
			st.JobErrors++
			log.Printf("exam: job: %v", err)
		}
		if !done {
			break
		}
		st.Jobs++
	}
	// idle attempts: abandoned with a partial score
	var idle []int64
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select id from exam_attempts where status = 'in_progress'
			and session_seen_at < now() - make_interval(secs => $1) limit 200`, IdleAbandon.Seconds())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				return err
			}
			idle = append(idle, id)
		}
		return rows.Err()
	})
	if err != nil {
		return st, err
	}
	for _, id := range idle {
		if time.Now().After(deadline) {
			break
		}
		abandoned := false
		err := db.Tx(ctx, func(tx pgx.Tx) error {
			a, err := lockAttempt(ctx, tx, id, true)
			if err != nil || a.Status != "in_progress" {
				return err
			}
			if err := expireDue(ctx, tx, a); err != nil {
				return err
			}
			if a.Status != "in_progress" {
				return nil
			}
			abandoned = true
			return finalize(ctx, tx, a, "abandoned")
		})
		if err != nil {
			st.Errors++
			log.Printf("exam: cron: abandon attempt %d: %v", id, err)
			continue
		}
		if abandoned {
			st.Abandoned++
		}
	}
	st.Stopped = !time.Now().Before(deadline)
	return st, nil
}

// claimedJob is one claimed exam_jobs row and the generation it was claimed at.
type claimedJob struct {
	id, ref    int64
	kind       string
	tries, gen int
}

// claimJob claims one due job with skip locked; ok=false when the queue is empty.
func claimJob(ctx context.Context) (claimedJob, bool, error) {
	var j claimedJob
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `select id, kind, ref_id, tries, generation from exam_jobs
			where status in ('queued', 'running') and run_after <= now() and (locked_until is null or locked_until < now())
			order by run_after, id limit 1 for update skip locked`).Scan(&j.id, &j.kind, &j.ref, &j.tries, &j.gen)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `update exam_jobs set status = 'running', tries = tries + 1, locked_until = now() + interval '2 minutes'
			where id = $1`, j.id)
		return err
	})
	if isNoRows(err) {
		return j, false, nil
	}
	return j, err == nil, err
}

// finishJob records a run's outcome only if nobody re-armed the job meanwhile (same generation); otherwise the
// newer request stays queued and runs again with the newest key.
func finishJob(ctx context.Context, j claimedJob, jobErr error) error {
	return db.Tx(ctx, func(tx pgx.Tx) error {
		if jobErr == nil {
			_, err := tx.Exec(ctx, `update exam_jobs set status = 'done', locked_until = null, last_error = null
				where id = $1 and generation = $2`, j.id, j.gen)
			return err
		}
		status := "queued"
		if j.tries+1 >= 3 {
			status = "failed"
		}
		_, err := tx.Exec(ctx, `update exam_jobs set status = $2, locked_until = null, last_error = $3,
			run_after = now() + make_interval(mins => power(2, $4)::int) where id = $1 and generation = $5`,
			j.id, status, clip(jobErr.Error(), 500), j.tries+1, j.gen)
		return err
	})
}

func runJob(ctx context.Context, j claimedJob) error {
	return db.Tx(ctx, func(tx pgx.Tx) error {
		switch j.kind {
		case "rescore_item":
			return rescoreItem(ctx, tx, j.ref)
		case "finalize_attempt":
			a, err := lockAttempt(ctx, tx, j.ref, true)
			if err != nil {
				return err
			}
			if err := expireDue(ctx, tx, a); err != nil {
				return err
			}
			return finalize(ctx, tx, a, "scored")
		}
		return fmt.Errorf("job kind %s is not handled yet", j.kind)
	})
}

// runOneJob claims and runs one due job. done=false when the queue is empty.
func runOneJob(ctx context.Context) (bool, error) {
	j, ok, err := claimJob(ctx)
	if err != nil || !ok {
		return false, err
	}
	jobErr := runJob(ctx, j)
	if err := finishJob(ctx, j, jobErr); err != nil {
		return true, err
	}
	return true, jobErr
}

// rescoreItem regrades every response to an item (after errata) and recomputes the affected finished attempts.
func rescoreItem(ctx context.Context, tx pgx.Tx, itemID int64) error {
	rows, err := tx.Query(ctx, `select distinct x.attempt_id, x.run_id from exam_responses x join exam_module_runs r on r.id = x.run_id
		where x.item_id = $1 and r.status in ('submitted', 'expired') order by 1`, itemID)
	if err != nil {
		return err
	}
	type pair struct{ attempt, run int64 }
	var pairs []pair
	for rows.Next() {
		var p pair
		if err := rows.Scan(&p.attempt, &p.run); err != nil {
			rows.Close()
			return err
		}
		pairs = append(pairs, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, p := range pairs {
		a, err := lockAttempt(ctx, tx, p.attempt, true)
		if err != nil {
			return err
		}
		if _, err := gradeRun(ctx, tx, p.attempt, p.run); err != nil {
			return err
		}
		if a.Status == "scored" || a.Status == "abandoned" {
			if err := computeScores(ctx, tx, a); err != nil {
				return err
			}
		}
	}
	return nil
}

// cron: GET /api/cron/exam with "Authorization: Bearer $CRON_SECRET" (every 2 minutes, studenthub-exam.timer).
func cron(w http.ResponseWriter, r *http.Request) {
	secret := config.Str("CRON_SECRET", "")
	tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if secret == "" || !ok || subtle.ConstantTimeCompare([]byte(tok), []byte(secret)) != 1 {
		httpx.Error(w, r, http.StatusUnauthorized, "unauthorized", httpx.MsgAuth)
		return
	}
	st, err := RunCron(r.Context())
	if err != nil && !errors.Is(err, context.Canceled) {
		internal(w, r, "cron", err)
		return
	}
	if err == nil && r.Context().Err() == nil && !st.Stopped && st.Errors == 0 && st.JobErrors == 0 &&
		!cronrun.Record(r.Context(), w, r, "/api/cron/exam") {
		return
	}
	httpx.JSON(w, http.StatusOK, st)
}
