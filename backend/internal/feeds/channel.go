package feeds

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/notify"
)

const (
	channelMaxAge      = 48 * time.Hour
	channelMaxAttempts = 5
	channelRetryDelay  = 30 * time.Minute
	channelSendTimeout = 10 * time.Second
	channelStaleClaim  = 2 * time.Minute
)

type channelClaim struct {
	id          int64
	data        []byte
	sourceName  string
	publishedAt time.Time
	attempt     int
}

func claimChannel(ctx context.Context, now time.Time) (channelClaim, error) {
	var claim channelClaim
	// Commit just one claim before sending. A stopped worker leaves only its current send ambiguous.
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `with candidate as (
			select i.id, s.name from feed_items i join feed_sources s on s.id = i.source_id
			where i.status = 'published' and i.published_at > $1 and i.channel_posted_at is null
				and i.channel_delivery_state in ('ready', 'retry')
				and (i.channel_next_attempt_at is null or i.channel_next_attempt_at <= $2)
			order by i.published_at, i.id limit 1 for update of i skip locked
		)
		update feed_items i set channel_delivery_state = 'sending', channel_attempts = channel_attempts + 1,
			channel_attempted_at = $2, channel_next_attempt_at = null
		from candidate where i.id = candidate.id
		returning i.id, i.data, candidate.name, i.published_at, i.channel_attempts`, now.Add(-channelMaxAge), now).
			Scan(&claim.id, &claim.data, &claim.sourceName, &claim.publishedAt, &claim.attempt)
	})
	return claim, err
}

func recoverChannelClaims(ctx context.Context, now time.Time, rep *Report) error {
	var uncertain, dropped int64
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		stale, err := tx.Exec(ctx, `update feed_items set channel_delivery_state = 'uncertain',
			channel_last_error = 'send interrupted before its outcome was recorded'
			where channel_delivery_state = 'sending' and channel_attempted_at <= $1`, now.Add(-channelStaleClaim))
		if err != nil {
			return err
		}
		uncertain = stale.RowsAffected()
		expired, err := tx.Exec(ctx, `update feed_items set channel_delivery_state = 'dropped',
			channel_next_attempt_at = null,
			channel_last_error = case when status <> 'published' then 'item is no longer published' else 'announcement expired' end
			where channel_delivery_state = 'retry' and (status <> 'published' or published_at <= $1)`, now.Add(-channelMaxAge))
		dropped = expired.RowsAffected()
		return err
	})
	if err == nil {
		rep.ChannelUncertain += int(uncertain)
		rep.ChannelDropped += int(dropped)
	}
	return err
}

type channelOutcome struct {
	state     string
	next      *time.Time
	reason    string
	rateLimit bool
}

func (c *Collector) sendChannel(ctx context.Context, claim channelClaim) channelOutcome {
	var result Result
	if err := json.Unmarshal(claim.data, &result); err != nil {
		return channelOutcome{state: "dropped", reason: "invalid feed item data"}
	}
	sendCtx, cancel := context.WithTimeout(ctx, channelSendTimeout)
	defer cancel()
	err := c.PostChannel(sendCtx, c.Channel, ChannelText(result, claim.sourceName, config.SiteURL(), claim.id))
	if err == nil {
		return channelOutcome{state: "sent"}
	}
	var rejection *notify.TelegramRejection
	if !errors.As(err, &rejection) {
		return channelOutcome{state: "uncertain", reason: "Telegram delivery outcome is unknown"}
	}
	outcome := channelOutcome{state: "dropped", reason: rejection.Error(), rateLimit: rejection.Code == http.StatusTooManyRequests}
	next := c.now().Add(max(channelRetryDelay, rejection.RetryAfter))
	switch {
	case claim.attempt >= channelMaxAttempts:
		outcome.reason += " and the attempt limit was reached"
	case !next.Before(claim.publishedAt.Add(channelMaxAge)):
		outcome.reason += " and the delay exceeds the announcement window"
	default:
		outcome.state, outcome.next = "retry", &next
	}
	return outcome
}

func finishChannel(ctx context.Context, claim channelClaim, outcome channelOutcome, now time.Time) error {
	// Persist a response even when the parent context was cancelled during the send.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), channelSendTimeout)
	defer cancel()
	pool, err := db.Pool(ctx)
	if err != nil {
		return err
	}
	tag, err := pool.Exec(ctx, `update feed_items set channel_delivery_state = $2,
		channel_posted_at = case when $2 = 'sent' then $3::timestamptz end,
		channel_next_attempt_at = $4, channel_last_error = nullif($5, '')
		where id = $1 and channel_delivery_state = 'sending' and channel_attempts = $6 and channel_posted_at is null`,
		claim.id, outcome.state, now, outcome.next, outcome.reason, claim.attempt)
	if err == nil && tag.RowsAffected() == 0 {
		return fmt.Errorf("item %d: channel send claim is no longer active", claim.id)
	}
	return err
}

func (c *Collector) postChannel(ctx context.Context, rep *Report) error {
	if err := recoverChannelClaims(ctx, c.now(), rep); err != nil {
		return err
	}
	if c.PostChannel == nil {
		return nil
	}
	for range max(c.ChannelBatch, 1) {
		claim, err := claimChannel(ctx, c.now())
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		outcome := c.sendChannel(ctx, claim)
		if err := finishChannel(ctx, claim, outcome, c.now()); err != nil {
			return err
		}
		switch outcome.state {
		case "sent":
			rep.Channel++
		case "retry":
			rep.ChannelRetries++
		case "dropped":
			rep.ChannelDropped++
		case "uncertain":
			rep.ChannelUncertain++
		}
		if outcome.reason != "" {
			rep.Errors = append(rep.Errors, fmt.Sprintf("channel item %d: %s (%s)", claim.id, outcome.reason, outcome.state))
		}
		if outcome.rateLimit || outcome.state == "uncertain" {
			return nil
		}
	}
	return nil
}
