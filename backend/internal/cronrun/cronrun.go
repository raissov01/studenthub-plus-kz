// Package cronrun records successful scheduled jobs. Failed jobs leave the previous timestamp intact.
package cronrun

import (
	"context"
	"log"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// Success also performs the daily retention and housekeeping in the main bot cron.
// Retention and the timestamp commit together; neither succeeds if storage fails.
func Success(ctx context.Context, endpoint string) error {
	return db.Tx(ctx, func(tx pgx.Tx) error { return SuccessTx(ctx, tx, endpoint) })
}

// Record writes a successful run or sends a 500 response when the record could not be saved.
// Call only after the worker reports success.
func Record(ctx context.Context, w http.ResponseWriter, r *http.Request, endpoint string) bool {
	if err := Success(ctx, endpoint); err != nil {
		log.Printf("cron %s: record successful run: %v", endpoint, err)
		httpx.Error(w, r, http.StatusInternalServerError, "cron_record_failed", httpx.MsgInternal)
		return false
	}
	return true
}

// SuccessTx records a run using the caller's transaction (including a Bot's own pool).
func SuccessTx(ctx context.Context, tx pgx.Tx, endpoint string) error {
	if endpoint == "/api/cron" {
		if _, err := tx.Exec(ctx, `delete from client_errors where created_at < now() - interval '30 days'`); err != nil {
			return err
		}
		for _, fn := range daily {
			if err := fn(ctx, tx); err != nil {
				return err
			}
		}
	}
	_, err := tx.Exec(ctx, `insert into cron_runs (endpoint, last_success_at) values ($1, $2)
   on conflict (endpoint) do update set last_success_at = greatest(cron_runs.last_success_at, excluded.last_success_at)`, endpoint, time.Now().UTC())
	return err
}

var daily []func(context.Context, pgx.Tx) error

// OnDaily adds housekeeping to the main daily cron (/api/cron), in the same transaction as its
// success record (e.g. community: archive 30-day-old posts). Register from init only.
func OnDaily(fn func(context.Context, pgx.Tx) error) { daily = append(daily, fn) }
