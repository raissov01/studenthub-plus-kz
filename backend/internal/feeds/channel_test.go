package feeds

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/notify"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

func channelTestNow() time.Time {
	// Isolate eligible items from fixtures in other feed tests.
	return time.Now().UTC().Truncate(time.Second).Add(7 * 24 * time.Hour)
}

func newChannelItem(t *testing.T, key string, publishedAt time.Time) int64 {
	t.Helper()
	source := t.Name() + "/" + key
	exec(t, `insert into feed_sources (id, kind, name) values ($1, 'rss', 'Test channel source')`, source)
	t.Cleanup(func() { exec(t, `delete from feed_sources where id = $1`, source) })
	return q1[int64](t, `with post as (
		insert into feed_posts (source_id, external_id, url, text, status)
		values ($1, 'post', 'https://example.test/post', 'Test', 'processed') returning id
	)
	insert into feed_items (post_id, source_id, status, category, data, title_norm, published_at)
	select id, $1, 'published', 'grant', '{"title_kk":"Test & post"}', 'test', $2 from post returning id`, source, publishedAt)
}

type channelRecord struct {
	state    string
	attempts int
	postedAt *time.Time
	next     *time.Time
	reason   *string
}

func readChannelRecord(t *testing.T, id int64) channelRecord {
	t.Helper()
	var r channelRecord
	err := db.Tx(t.Context(), func(tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), `select channel_delivery_state, channel_attempts, channel_posted_at,
			channel_next_attempt_at, channel_last_error from feed_items where id = $1`, id).
			Scan(&r.state, &r.attempts, &r.postedAt, &r.next, &r.reason)
	})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func runChannelCollector(t *testing.T, c *Collector) Report {
	t.Helper()
	rep, err := c.Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func TestChannelRetriesExplicitRejectionAfterTelegramBackoff(t *testing.T) {
	testdb.Need(t)
	now := channelTestNow()
	id := newChannelItem(t, "first", now.Add(-time.Hour))
	const reset = 90 * time.Minute
	calls := 0
	c := &Collector{Channel: "@test", ChannelBatch: 2, Now: func() time.Time { return now }}
	c.PostChannel = func(_ context.Context, chat, body string) error {
		calls++
		if chat != "@test" || !strings.Contains(body, "Test &amp; post") {
			t.Fatalf("announcement to %q: %s", chat, body)
		}
		if r := readChannelRecord(t, id); r.state != "sending" || r.postedAt != nil || r.attempts != calls {
			t.Fatalf("record during send: %+v", r)
		}
		if calls == 1 {
			return &notify.TelegramRejection{Code: http.StatusTooManyRequests, RetryAfter: reset}
		}
		return nil
	}
	if r := runChannelCollector(t, c); r.Channel != 0 || r.ChannelRetries != 1 || r.ChannelUncertain != 0 {
		t.Fatalf("rejection report: %+v", r)
	}
	if r := readChannelRecord(t, id); r.state != "retry" || r.postedAt != nil || r.next == nil || !r.next.Equal(now.Add(reset)) {
		t.Fatalf("rejection record: %+v", r)
	}
	now = now.Add(reset - time.Second)
	if r := runChannelCollector(t, c); r.Channel != 0 || calls != 1 {
		t.Fatalf("retried before Telegram allowed it: %+v, calls=%d", r, calls)
	}
	now = now.Add(time.Second)
	if r := runChannelCollector(t, c); r.Channel != 1 || r.ChannelRetries != 0 || len(r.Errors) != 0 {
		t.Fatalf("acceptance report: %+v", r)
	}
	if r := readChannelRecord(t, id); r.state != "sent" || r.postedAt == nil || !r.postedAt.Equal(now) || r.attempts != 2 || r.reason != nil {
		t.Fatalf("record after acceptance: %+v", r)
	}
	if r := runChannelCollector(t, c); r.Channel != 0 || calls != 2 {
		t.Fatalf("already confirmed announcement replayed: %+v, calls=%d", r, calls)
	}
}

func TestChannelConcurrentCollectorsSendOnce(t *testing.T) {
	testdb.Need(t)
	now := channelTestNow()
	id := newChannelItem(t, "shared", now.Add(-time.Hour))
	started := make(chan struct{})
	release := make(chan struct{}, 1)
	t.Cleanup(func() { close(release) })
	var calls atomic.Int32
	c := &Collector{Channel: "@test", Now: func() time.Time { return now }}
	c.PostChannel = func(ctx context.Context, _, _ string) error {
		if calls.Add(1) == 1 {
			close(started)
			select {
			case <-release:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	}
	type runResult struct {
		rep Report
		err error
	}
	first := make(chan runResult, 1)
	go func() {
		rep, err := c.Run(t.Context())
		first <- runResult{rep, err}
	}()
	select {
	case <-started:
	case r := <-first:
		t.Fatalf("collector never began sending: %+v, err=%v", r.rep, r.err)
	case <-time.After(5 * time.Second):
		t.Fatal("collector never began sending")
	}
	if r := runChannelCollector(t, c); r.Channel != 0 || len(r.Errors) != 0 || calls.Load() != 1 {
		t.Fatalf("competing collector: %+v, calls=%d", r, calls.Load())
	}
	if r := readChannelRecord(t, id); r.state != "sending" || r.postedAt != nil {
		t.Fatalf("record before acknowledgement: %+v", r)
	}
	release <- struct{}{}
	if r := <-first; r.err != nil || r.rep.Channel != 1 || len(r.rep.Errors) != 0 || calls.Load() != 1 {
		t.Fatalf("first collector: %+v, err=%v, calls=%d", r.rep, r.err, calls.Load())
	}
}

func TestChannelUncertainOutcomesAreNeverRetried(t *testing.T) {
	testdb.Need(t)
	for _, crash := range []bool{false, true} {
		name := "ambiguous response"
		if crash {
			name = "interrupted send"
		}
		t.Run(name, func(t *testing.T) {
			now := channelTestNow()
			id := newChannelItem(t, "uncertain", now.Add(-time.Hour))
			calls := 0
			c := &Collector{Channel: "@test", Now: func() time.Time { return now }, PostChannel: func(context.Context, string, string) error {
				calls++
				return errors.New("transport disconnected")
			}}
			var claim channelClaim
			if crash {
				var err error
				claim, err = claimChannel(t.Context(), now)
				if err != nil || claim.id != id {
					t.Fatalf("claim: %+v, err=%v", claim, err)
				}
				now = now.Add(channelStaleClaim)
			}
			if r := runChannelCollector(t, c); r.Channel != 0 || r.ChannelUncertain != 1 || r.ChannelRetries != 0 {
				t.Fatalf("uncertain report: %+v", r)
			}
			if crash {
				// A late response cannot change the reservation already retired by recovery.
				if err := finishChannel(t.Context(), claim, channelOutcome{state: "sent"}, now); err == nil {
					t.Fatal("retired claim accepted a completion")
				}
			}
			now = now.Add(channelRetryDelay)
			wantCalls := 1
			if crash {
				wantCalls = 0
			}
			if r := runChannelCollector(t, c); r.Channel != 0 || r.ChannelUncertain != 0 || calls != wantCalls {
				t.Fatalf("uncertain announcement replayed: %+v, calls=%d", r, calls)
			}
			if r := readChannelRecord(t, id); r.state != "uncertain" || r.postedAt != nil || r.attempts != 1 || r.next != nil || r.reason == nil {
				t.Fatalf("uncertain record: %+v", r)
			}
		})
	}
}

func TestChannelRetryBounds(t *testing.T) {
	testdb.Need(t)
	for _, tc := range []struct {
		name     string
		wait     time.Duration
		advance  time.Duration
		attempts int
	}{
		{name: "attempt limit", advance: channelRetryDelay, attempts: channelMaxAttempts},
		{name: "backoff past expiry", wait: channelMaxAge, attempts: 1},
		{name: "expiry between attempts", advance: channelMaxAge, attempts: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := channelTestNow()
			id := newChannelItem(t, "bounded", now.Add(-time.Hour))
			calls := 0
			c := &Collector{Channel: "@test", Now: func() time.Time { return now }, PostChannel: func(context.Context, string, string) error {
				calls++
				return &notify.TelegramRejection{Code: http.StatusTooManyRequests, RetryAfter: tc.wait}
			}}
			dropped := 0
			for range channelMaxAttempts + 1 {
				r := runChannelCollector(t, c)
				dropped += r.ChannelDropped
				if r.Channel != 0 || r.ChannelUncertain != 0 {
					t.Fatalf("rejection reported as accepted or uncertain: %+v", r)
				}
				now = now.Add(tc.advance)
			}
			if r := readChannelRecord(t, id); r.state != "dropped" || r.postedAt != nil || r.next != nil || r.attempts != tc.attempts || dropped != 1 || calls != tc.attempts {
				t.Fatalf("bounded attempts: %+v, calls=%d, dropped=%d", r, calls, dropped)
			}
		})
	}
}

func TestChannelKeepsLegacyReplayFence(t *testing.T) {
	testdb.Need(t)
	now := channelTestNow()
	id := newChannelItem(t, "legacy", now.Add(-time.Hour))
	exec(t, `update feed_items set channel_delivery_state = 'legacy', channel_posted_at = $2 where id = $1`, id, now)
	c := &Collector{Channel: "@test", Now: func() time.Time { return now }, PostChannel: func(context.Context, string, string) error {
		t.Fatal("legacy announcement replayed")
		return nil
	}}
	if r := runChannelCollector(t, c); r.Channel != 0 || len(r.Errors) != 0 {
		t.Fatalf("legacy marker reported as delivered: %+v", r)
	}
}
