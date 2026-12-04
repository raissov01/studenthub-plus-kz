// Command migrate applies migrations/*.sql in name order, once each.
// Usage (from backend/): DATABASE_URL=postgres://... go run ./cmd/migrate
// MIGRATIONS_DIR overrides the directory (the API image runs it from /app with /app/migrations).
//
// Safe to start while the old API serves traffic and twice at once (audit 2026-12-04 M10):
//   - a session advisory lock lets one migrator run at a time; a second one waits, then finds everything applied;
//   - every file runs with lock_timeout (MIGRATE_LOCK_TIMEOUT, 5s): a DDL statement that cannot get its lock gives up
//     instead of queueing every API query on that table behind it, and the file is retried (MIGRATE_LOCK_RETRIES, 5);
//   - a failed «already applied?» read stops the run instead of re-running the file.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// advisoryKey identifies the migrator's session lock (any constant no other code uses).
const advisoryKey = 7243110001

type options struct {
	lockTimeout time.Duration
	retries     int
	retryWait   time.Duration
	logf        func(string, ...any)
}

func main() {
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close(ctx)
	dir := os.Getenv("MIGRATIONS_DIR")
	if dir == "" {
		dir = "migrations"
	}
	o := options{lockTimeout: 5 * time.Second, retries: 5, retryWait: 3 * time.Second, logf: log.Printf}
	if v := os.Getenv("MIGRATE_LOCK_TIMEOUT"); v != "" {
		if o.lockTimeout, err = time.ParseDuration(v); err != nil || o.lockTimeout <= 0 {
			log.Fatalf("MIGRATE_LOCK_TIMEOUT: %q", v)
		}
	}
	if v := os.Getenv("MIGRATE_LOCK_RETRIES"); v != "" {
		if _, err := fmt.Sscan(v, &o.retries); err != nil || o.retries < 0 {
			log.Fatalf("MIGRATE_LOCK_RETRIES: %q", v)
		}
	}
	if err := apply(ctx, conn, dir, o); err != nil {
		log.Fatal(err)
	}
}

// apply runs the pending files of dir under the advisory lock.
func apply(ctx context.Context, conn *pgx.Conn, dir string, o options) error {
	files, err := filepath.Glob(filepath.Join(dir, "*.sql"))
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("no migrations in %s", dir)
	}
	sort.Strings(files)
	if _, err := conn.Exec(ctx, `select pg_advisory_lock($1)`, int64(advisoryKey)); err != nil {
		return fmt.Errorf("advisory lock: %w", err)
	}
	defer func() {
		_, _ = conn.Exec(context.WithoutCancel(ctx), `select pg_advisory_unlock($1)`, int64(advisoryKey))
	}()
	if _, err := conn.Exec(ctx, `create table if not exists schema_migrations (name text primary key, applied_at timestamptz not null default now())`); err != nil {
		return err
	}
	for _, f := range files {
		name := filepath.Base(f)
		var done bool
		if err := conn.QueryRow(ctx, `select exists(select 1 from schema_migrations where name = $1)`, name).Scan(&done); err != nil {
			return fmt.Errorf("%s: applied?: %w", name, err)
		}
		if done {
			continue
		}
		sql, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		for try := 0; ; try++ {
			err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, fmt.Sprintf(`set local lock_timeout = '%dms'`, o.lockTimeout.Milliseconds())); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, string(sql)); err != nil {
					return err
				}
				_, err := tx.Exec(ctx, `insert into schema_migrations (name) values ($1)`, name)
				return err
			})
			if err == nil || !lockTimedOut(err) || try >= o.retries {
				break
			}
			o.logf("%s: lock not available within %s, retry %d/%d", name, o.lockTimeout, try+1, o.retries)
			select {
			case <-time.After(o.retryWait):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		o.logf("applied %s", name)
	}
	return nil
}

// lockTimedOut: SQLSTATE 55P03 lock_not_available (lock_timeout expired).
func lockTimedOut(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "55P03"
}
