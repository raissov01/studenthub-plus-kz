package launch

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	CronEnabled       = "enabled"
	CronDisabled      = "disabled"
	CronMisconfigured = "misconfigured"
	CronUnknown       = "unknown"
)

// CronJob describes a registered cron route. A zero MaxAge means the expected cadence is unknown.
type CronJob struct {
	Endpoint     string
	MaxAge       time.Duration
	Availability func() string
	// History overrides cron_runs when the worker already maintains its own run ledger.
	History func(context.Context, pgx.Tx) (CronHistory, error)
}

type CronHistory struct {
	LastSuccessAt *time.Time   `json:"lastSuccessAt"`
	LastAttempt   *CronAttempt `json:"lastAttempt,omitempty"`
}

type CronAttempt struct {
	State string    `json:"state"`
	At    time.Time `json:"at"`
}

type cronStatus struct {
	Endpoint string `json:"endpoint"`
	State    string `json:"state"`
	CronHistory
	enabled bool
}

func cronStatuses(jobs []CronJob) []cronStatus {
	out := make([]cronStatus, 0, len(jobs))
	for _, job := range jobs {
		state := job.Availability()
		enabled := state == CronEnabled
		if enabled {
			state = CronUnknown // wait until the history query succeeds
		}
		out = append(out, cronStatus{Endpoint: job.Endpoint, State: state, enabled: enabled})
	}
	return out
}

func readCronHistory(ctx context.Context, tx pgx.Tx, jobs []CronJob, out []cronStatus, now time.Time) error {
	endpoints := make([]string, 0, len(jobs))
	for _, job := range jobs {
		if job.History == nil {
			endpoints = append(endpoints, job.Endpoint)
		}
	}
	rows, err := tx.Query(ctx, `select endpoint, last_success_at from cron_runs where endpoint = any($1)`, endpoints)
	if err != nil {
		return err
	}
	defer rows.Close()
	successes := make(map[string]*time.Time, len(endpoints))
	for rows.Next() {
		var endpoint string
		var at time.Time
		if err := rows.Scan(&endpoint, &at); err != nil {
			return err
		}
		successes[endpoint] = &at
	}
	if err := rows.Err(); err != nil {
		return err
	}
	var sourceErr error
	for i, job := range jobs {
		history := CronHistory{LastSuccessAt: successes[job.Endpoint]}
		if job.History != nil {
			history, err = job.History(ctx, tx)
			if err != nil {
				sourceErr = err
				continue
			}
		}
		out[i].CronHistory = history
		if out[i].enabled {
			out[i].State = cronHistoryState(history.LastSuccessAt, now, job.MaxAge)
		}
	}
	return sourceErr
}

func cronHistoryState(lastSuccess *time.Time, now time.Time, maxAge time.Duration) string {
	switch {
	case lastSuccess == nil:
		return "no_success"
	case maxAge == 0:
		return "recorded"
	case now.Sub(*lastSuccess) > maxAge:
		return "stale"
	default:
		return "recent"
	}
}
