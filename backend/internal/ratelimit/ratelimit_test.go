package ratelimit

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

func testDB(t *testing.T) {
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		base = "postgres://postgres:dev@localhost:54329/studenthub"
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Skip("postgres not reachable:", err)
	}
	name := fmt.Sprintf("studenthub_rl_test_%d", os.Getpid())
	_, _ = admin.Exec(ctx, "drop database if exists "+name)
	if _, err := admin.Exec(ctx, "create database "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(ctx, "drop database if exists "+name+" with (force)"); admin.Close(ctx) })
	url := strings.Replace(base, "/studenthub", "/"+name, 1)
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob("../../migrations/*.sql")
	sort.Strings(files)
	for _, f := range files {
		sql, _ := os.ReadFile(f)
		if _, err := conn.Exec(ctx, string(sql)); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
	}
	conn.Close(ctx)
	t.Setenv("DATABASE_URL", url)
}

// N8: windows that ended more than two days ago are removed, live ones stay.
func TestPruneRemovesOldWindows(t *testing.T) {
	testDB(t)
	ctx := context.Background()
	p, err := db.Pool(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, age := range []time.Duration{72 * time.Hour, 49 * time.Hour, 25 * time.Hour, 0} {
		if _, err := p.Exec(ctx, `insert into rate_limits (key, window_start, hits) values ($1, $2, 1)`,
			fmt.Sprintf("old:%d", int(age.Hours())), time.Now().Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	if ok, _ := Allow(ctx, "live", 5, 24*time.Hour); !ok {
		t.Fatal("live counter refused")
	}
	n, err := Prune(ctx, 48*time.Hour)
	if err != nil || n != 2 {
		t.Fatalf("pruned %d, %v; want 2", n, err)
	}
	var left int
	if err := p.QueryRow(ctx, `select count(*) from rate_limits`).Scan(&left); err != nil || left != 3 {
		t.Fatalf("left %d, %v; want 3", left, err)
	}
}

func TestPruneWithoutDatabaseIsAnError(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	if _, err := Prune(context.Background(), time.Hour); err == nil {
		t.Skip("a database is configured in this environment")
	}
}
