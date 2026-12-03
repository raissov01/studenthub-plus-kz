package social

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/feeds"
)

// topicOfCategory maps a category of the opportunity pipeline (feeds.Categories) to a topic slug; anything not
// listed goes to "general".
var topicOfCategory = map[string]string{
	"grant": "grants", "scholarship": "grants", "mobility": "grants", "exchange": "grants", "research": "grants",
	"internship": "internships", "job": "internships", "practice": "internships",
	"hackathon": "events", "competition": "events", "olympiad": "events", "conference": "events", "summit": "events",
	"event": "events", "volunteer": "events", "camp": "events", "summer": "events",
	"course": "materials",
}

// TopicOf is the topic slug of a pipeline category.
func TopicOf(category string) string {
	if t, ok := topicOfCategory[strings.ToLower(strings.TrimSpace(category))]; ok {
		return t
	}
	return "general"
}

// channelKey is the identity of a channel: one row per Telegram handle, whoever brought it (pipeline or seed).
func channelKey(handle, sourceID string) string {
	if h := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(handle), "@")); h != "" {
		return "tg:" + h
	}
	return "src:" + sourceID
}

// ensureChannel returns the channel's id, creating the row on first use. An existing row keeps its name and
// avatar unless the caller brings new ones (the seed is curated; the pipeline only fills gaps).
func ensureChannel(ctx context.Context, tx pgx.Tx, key, handle, name string, avatar *string, sourceID string, overwrite bool) (int64, error) {
	handle = strings.TrimPrefix(strings.TrimSpace(handle), "@")
	name = clip(strings.TrimSpace(name), 120)
	if name == "" {
		name = handle
	}
	var id int64
	err := tx.QueryRow(ctx, `insert into social_channels (key, handle, name, avatar_url, source_id)
		values ($1, nullif($2, ''), $3, $4, nullif($5, ''))
		on conflict (key) do update set
			name = case when $6 then excluded.name else social_channels.name end,
			avatar_url = case when $6 then excluded.avatar_url else social_channels.avatar_url end,
			source_id = coalesce(social_channels.source_id, excluded.source_id)
		returning id`, key, handle, name, avatar, sourceID, overwrite).Scan(&id)
	return id, err
}

func topicIDs(ctx context.Context, tx pgx.Tx) (map[string]int, error) {
	rows, err := tx.Query(ctx, `select slug, id from social_topics`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var slug string
		var id int
		if err := rows.Scan(&slug, &id); err != nil {
			return nil, err
		}
		out[slug] = id
	}
	return out, rows.Err()
}

// MirrorReport counts one bridge pass.
type MirrorReport struct {
	Added   int // new channel posts
	Removed int // posts whose item was taken down
	Skipped int // items whose original post was already in the feed (remembered in social_bridge_skips)
}

// MirrorFeed copies every published item of the opportunity pipeline (feed_items) that has no post yet into the
// feed as a kind=channel post, and removes the posts of items an admin or moderator took down (status rejected;
// an expired item keeps its post, as a channel's history does). Idempotent: the post's source_key is
// "feed:<item id>", and an item whose original link already has a post (the curated seed) is skipped.
func MirrorFeed(ctx context.Context, tx pgx.Tx) (MirrorReport, error) {
	var rep MirrorReport
	topics, err := topicIDs(ctx, tx)
	if err != nil {
		return rep, err
	}
	rows, err := tx.Query(ctx, `select i.id, i.data, i.source_id, coalesce(i.published_at, i.created_at), s.handle, s.name
		from feed_items i join feed_sources s on s.id = i.source_id
		where i.status = 'published'
		  and not exists (select 1 from social_posts p where p.source_key = 'feed:' || i.id::text)
		  and not exists (select 1 from social_bridge_skips k where k.feed_item_id = i.id)
		order by i.id desc limit 500`)
	if err != nil {
		return rep, err
	}
	type item struct {
		id           int64
		data         []byte
		source       string
		at           time.Time
		handle, name string
	}
	var items []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.id, &it.data, &it.source, &it.at, &it.handle, &it.name); err != nil {
			rows.Close()
			return rep, err
		}
		items = append(items, it)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return rep, err
	}
	// skip remembers an item that will not be mirrored, so the next pass does not select it again
	skip := func(id int64, reason string) error {
		_, err := tx.Exec(ctx, `insert into social_bridge_skips (feed_item_id, reason) values ($1, $2) on conflict do nothing`, id, reason)
		return err
	}
	for _, it := range items {
		var r feeds.Result
		if err := json.Unmarshal(it.data, &r); err != nil {
			log.Printf("social: feed item %d: %v", it.id, err)
			if err := skip(it.id, "bad data"); err != nil {
				return rep, err
			}
			continue
		}
		title := clip(strings.TrimSpace(firstNonEmpty(r.TitleKK, r.TitleRU)), titleMax)
		body := clip(strings.TrimSpace(firstNonEmpty(r.SummaryKK, r.SummaryRU, title)), bodyMax)
		if body == "" {
			if err := skip(it.id, "no text"); err != nil {
				return rep, err
			}
			continue
		}
		source, _ := cleanLink(r.SourceURL)
		link, _ := cleanLink(r.ApplyURL)
		if link == source {
			link = ""
		}
		if source != "" {
			var dup bool
			if err := tx.QueryRow(ctx, `select exists (select 1 from social_posts where source_url = $1 and kind = 'channel')`, source).Scan(&dup); err != nil {
				return rep, err
			}
			if dup {
				if err := skip(it.id, "original post already in the feed"); err != nil {
					return rep, err
				}
				rep.Skipped++
				continue
			}
		}
		ch, err := ensureChannel(ctx, tx, channelKey(it.handle, it.source), it.handle, it.name, nil, it.source, false)
		if err != nil {
			return rep, err
		}
		deadline := ""
		if _, err := time.Parse(time.DateOnly, r.Deadline); err == nil {
			deadline = r.Deadline
		}
		var id string
		err = tx.QueryRow(ctx, `insert into social_posts (kind, channel_id, topic_id, title, body, link_url, link_title, source_url, source_key, deadline, created_at)
			values ('channel', $1, $2, nullif($3, ''), $4, nullif($5, ''), nullif($6, ''), nullif($7, ''), $8, nullif($9, '')::date, $10)
			on conflict (source_key) do nothing returning id::text`,
			ch, topics[TopicOf(r.Category)], title, body, link, clip(strings.TrimSpace(r.Organizer), 200), source,
			"feed:"+strconv.FormatInt(it.id, 10), deadline, it.at).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return rep, err
		}
		// the same opportunity from another channel is merged into the first post (dupes.go)
		if err := linkDup(ctx, tx, id); err != nil {
			return rep, err
		}
		rep.Added++
	}
	tag, err := tx.Exec(ctx, `update social_posts p set status = 'removed', hold_reason = null
		from feed_items i where p.source_key = 'feed:' || i.id::text and i.status = 'rejected' and p.status <> 'removed'`)
	if err != nil {
		return rep, err
	}
	rep.Removed = int(tag.RowsAffected())
	return rep, nil
}

func firstNonEmpty(a ...string) string {
	for _, s := range a {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}
