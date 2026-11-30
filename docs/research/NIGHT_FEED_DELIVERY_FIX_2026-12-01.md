# Feed channel announcement delivery

The November 30 community audit found that the feed collector wrote `channel_posted_at` before calling Telegram. A rejected request could therefore suppress an announcement permanently. The collector now commits one `sending` reservation at a time using a row lock that concurrent collectors skip. It writes `channel_posted_at` and increments `channel_posts` after recording confirmed acceptance. [Backend community audit](site-audit-2026-11-30/backend-community.md)

The channel sender checks for a Telegram success response with a message ID. A complete `ok: false` response with a matching HTTP error code permits a retry after at least 30 minutes. The sender requires exact keys and treats duplicate or differently cased outcome, receipt and retry fields as ambiguous. A 429 response ends the current batch and can extend the affected item's delay through `parameters.retry_after`. Other collectors and later runs may claim other items. Each item has up to five attempts within 48 hours of publication. Pending retries are dropped once the item is outside that window or has been unpublished. [Telegram Bot API](https://core.telegram.org/bots/api#sendmessage) [Telegram response parameters](https://core.telegram.org/bots/api#responseparameters)

Transport failures and incomplete or contradictory responses put the reservation into terminal `uncertain` status and end the current batch. A subsequent collector moves a two-minute-old `sending` reservation to `uncertain` and prevents a delayed worker from overwriting that status. Both paths leave the delivery timestamp empty. The JSON report counts retries scheduled, uncertain outcomes and dropped announcements. The database retains the last error for each affected item.

Migration `20261205001500` classifies earlier timestamps as `legacy` and preserves them as replay fences. Those timestamps represent pre-send writes of unknown delivery outcome.

## Rollout

Pause the feed timer and let every old collector exit. Apply migration `20261205001500`, switch the worker binary, then resume the timer. Keep the timer paused during any API rollback that restores the old collector because it can bypass reservations and replay an uncertain item. An empty `FEEDS_PUBLISH_CHANNEL` pauses announcements and stale-claim recovery until the channel is configured again.

## Verification

The feed and notification suites passed on local PostgreSQL, and the collector command compiled. The database tests covered concurrent collectors, rejection followed by acceptance, Telegram backoff, the attempt and age limits, ambiguous responses, stale reservations, and legacy markers. Local HTTP fixtures covered valid Telegram responses, malformed and contradictory receipt fields, and redirect handling.

```sh
flock /tmp/claude-1000/heavy.lock env GOMAXPROCS=3 \
  go test -count=1 -v ./internal/feeds/... ./internal/notify ./cmd/feeds-collect
```
