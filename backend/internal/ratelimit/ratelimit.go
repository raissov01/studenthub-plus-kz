// Package ratelimit counts requests per key in fixed windows stored in Postgres, so the
// limit holds across all serverless instances. Without a database it falls back to
// an in-memory counter per instance.
package ratelimit

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

// Allow reports whether one more hit for key fits into limit per window.
func Allow(ctx context.Context, key string, limit int, window time.Duration) (bool, time.Duration) {
	now := time.Now()
	start := now.Truncate(window)
	retry := start.Add(window).Sub(now)
	p, err := db.Pool(ctx)
	if err != nil {
		return memAllow(key, start, limit, window), retry
	}
	var hits int
	err = p.QueryRow(ctx, `insert into rate_limits (key, window_start, hits) values ($1, $2, 1)
		on conflict (key, window_start) do update set hits = rate_limits.hits + 1 returning hits`, key, start).Scan(&hits)
	if err != nil {
		return memAllow(key, start, limit, window), retry
	}
	return hits <= limit, retry
}

// Used is how many hits key has in the current window, without counting one.
func Used(ctx context.Context, key string, window time.Duration) int {
	start := time.Now().Truncate(window)
	if p, err := db.Pool(ctx); err == nil {
		var hits int
		err = p.QueryRow(ctx, `select coalesce(sum(hits), 0)::int from rate_limits where key = $1 and window_start = $2`, key, start).Scan(&hits)
		if err == nil {
			return hits
		}
	}
	mu.Lock()
	defer mu.Unlock()
	return mem[key+"|"+start.Format(time.RFC3339)]
}

var (
	mu  sync.Mutex
	mem = map[string]int{}
)

func memAllow(key string, start time.Time, limit int, window time.Duration) bool {
	mu.Lock()
	defer mu.Unlock()
	if len(mem) > 10000 {
		mem = map[string]int{}
	}
	k := key + "|" + start.Format(time.RFC3339)
	mem[k]++
	return mem[k] <= limit
}

// Reset forgets the counters of key (a successful login clears the per-account counter, so a student who
// mistyped twice and then got in is not locked out of the next attempt).
func Reset(ctx context.Context, key string) {
	mu.Lock()
	for k := range mem {
		if strings.HasPrefix(k, key+"|") {
			delete(mem, k)
		}
	}
	mu.Unlock()
	if p, err := db.Pool(ctx); err == nil {
		_, _ = p.Exec(ctx, `delete from rate_limits where key = $1`, key)
	}
}

// Prune deletes counters whose window ended more than olderThan ago. Windows are at most a day long, so a
// two-day margin never removes a live counter. Rows are never read again after their window, they only pile up
// (every login, chat and upload throttle writes one per key and window). Returns the number of rows removed.
func Prune(ctx context.Context, olderThan time.Duration) (int64, error) {
	p, err := db.Pool(ctx)
	if err != nil {
		return 0, err
	}
	tag, err := p.Exec(ctx, `delete from rate_limits where window_start < $1`, time.Now().Add(-olderThan))
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
