package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// scratchDB creates an empty database for one test (TEST_DATABASE_URL, the local default otherwise) and returns its URL.
func scratchDB(t *testing.T) string {
	t.Helper()
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		base = "postgres://postgres:dev@localhost:54329/studenthub"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Skipf("postgres not reachable: %v", err)
	}
	defer admin.Close(ctx)
	name := fmt.Sprintf("studenthub_migrate_test_%d_%d", os.Getpid(), time.Now().UnixNano()%1e6)
	if _, err := admin.Exec(ctx, "create database "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c, err := pgx.Connect(context.Background(), base)
		if err == nil {
			_, _ = c.Exec(context.Background(), "drop database if exists "+name+" with (force)")
			c.Close(context.Background())
		}
	})
	u, _ := url.Parse(base)
	u.Path = "/" + name
	return u.String()
}

func connect(t *testing.T, dsn string) *pgx.Conn {
	t.Helper()
	c, err := pgx.Connect(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close(context.Background()) })
	return c
}

func writeMigrations(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, sql := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(sql), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func quiet() options {
	return options{lockTimeout: 200 * time.Millisecond, retries: 1, retryWait: 50 * time.Millisecond, logf: func(string, ...any) {}}
}

// Audit 2026-12-04 M10: two migrators at once — one waits for the other's advisory lock and finds the file applied
// (a non-idempotent file would otherwise fail the second run).
func TestConcurrentRunsApplyOnce(t *testing.T) {
	dsn := scratchDB(t)
	dir := writeMigrations(t, map[string]string{
		"001_a.sql": `create table a (id int); select pg_sleep(0.3);`,
		"002_b.sql": `create table b (id int);`,
	})
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		c := connect(t, dsn)
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = apply(context.Background(), c, dir, quiet())
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
	}
	var n int
	if err := connect(t, dsn).QueryRow(context.Background(), `select count(*) from schema_migrations`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("schema_migrations rows = %d (%v)", n, err)
	}
}

// A DDL file that cannot get its lock gives up after lock_timeout (and its retries) instead of queueing behind a long
// transaction — and with it every API query on the table; once the lock is free it applies.
func TestLockTimeoutGivesUpThenApplies(t *testing.T) {
	dsn := scratchDB(t)
	setup := connect(t, dsn)
	if _, err := setup.Exec(context.Background(), `create table users_t (id int)`); err != nil {
		t.Fatal(err)
	}
	dir := writeMigrations(t, map[string]string{"001_alter.sql": `alter table users_t add column x int;`})
	holder := connect(t, dsn)
	tx, err := holder.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(context.Background(), `select * from users_t`); err != nil { // ACCESS SHARE, as a reading API
		t.Fatal(err)
	}
	start := time.Now()
	err = apply(context.Background(), connect(t, dsn), dir, quiet())
	if err == nil || !lockTimedOut(err) || !strings.Contains(err.Error(), "001_alter.sql") {
		t.Fatalf("expected a lock timeout, got %v", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatalf("waited %s for the lock", time.Since(start))
	}
	_ = tx.Rollback(context.Background())
	if err := apply(context.Background(), connect(t, dsn), dir, quiet()); err != nil {
		t.Fatalf("after the lock is free: %v", err)
	}
}

// A failing «already applied?» read stops the run (it used to be ignored and the file re-run).
func TestAppliedCheckErrorStops(t *testing.T) {
	dsn := scratchDB(t)
	dir := writeMigrations(t, map[string]string{"001_a.sql": `create table a (id int);`})
	c := connect(t, dsn)
	// schema_migrations exists (create … if not exists skips it) but every read of it fails at run time
	if _, err := c.Exec(context.Background(), `create view schema_migrations as
		select (1 / (select count(*) from pg_class where false))::text as name, now() as applied_at`); err != nil {
		t.Fatal(err)
	}
	err := apply(context.Background(), c, dir, quiet())
	if err == nil || !strings.Contains(err.Error(), "applied?") {
		t.Fatalf("a failed applied-check did not stop the run: %v", err)
	}
	var exists bool
	if err := c.QueryRow(context.Background(), `select to_regclass('a') is not null`).Scan(&exists); err != nil || exists {
		t.Fatalf("the file ran anyway: %v %v", exists, err)
	}
}
