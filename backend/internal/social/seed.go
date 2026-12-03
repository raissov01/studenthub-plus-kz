package social

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

// Seed is backend/data/social_seed.json (docs/api/social.md): curated channels and their posts.
type Seed struct {
	Channels []SeedChannel `json:"channels"`
	Posts    []SeedPost    `json:"posts"`
}

type SeedChannel struct {
	Handle    string  `json:"handle"`
	Name      string  `json:"name"`
	AvatarURL *string `json:"avatar_url"`
}

type SeedPost struct {
	Channel   string  `json:"channel"`
	Topic     string  `json:"topic"`
	Title     string  `json:"title"`
	Body      string  `json:"body"`
	SourceURL *string `json:"source_url"`
	LinkURL   *string `json:"link_url"`
	Deadline  *string `json:"deadline"`
	CreatedAt string  `json:"created_at"`
}

// SeedReport counts one import. Skipped lists the posts that were not imported and why.
type SeedReport struct {
	Channels int
	Added    int
	Updated  int
	Skipped  []string
	// Fingerprinted counts the older channel posts that got their duplicate fingerprints in this run
	Fingerprinted int
}

// seedTime accepts a date (midday Almaty, so the post lands on that day everywhere) or an RFC 3339 time.
func seedTime(s string) (time.Time, bool) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, true
	}
	if t, err := time.Parse(time.DateOnly, s); err == nil {
		return t.Add(7 * time.Hour), true // 12:00 Asia/Almaty
	}
	return time.Time{}, false
}

// seedKey is the idempotency key of a seed post: its original link, else a hash of the channel and the text.
func seedKey(p SeedPost, source string) string {
	if source != "" {
		return "seed:" + source
	}
	sum := sha256.Sum256([]byte(strings.ToLower(p.Channel) + "\x00" + p.Title + "\x00" + p.Body))
	return "seed:h:" + hex.EncodeToString(sum[:12])
}

// ImportSeed loads curated channels and posts. Running it again changes nothing new: a post is found by its key
// and only its text, topic, links and deadline follow the file (reactions, comments and a moderator's removal
// stay). A post that cannot be imported is reported in Skipped and does not stop the rest.
func ImportSeed(ctx context.Context, raw []byte) (SeedReport, error) {
	var rep SeedReport
	var seed Seed
	if err := json.Unmarshal(raw, &seed); err != nil {
		return rep, fmt.Errorf("social seed: %w", err)
	}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		topics, err := topicIDs(ctx, tx)
		if err != nil {
			return err
		}
		channels := map[string]int64{}
		for _, c := range seed.Channels {
			handle := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(c.Handle), "@"))
			if handle == "" || strings.TrimSpace(c.Name) == "" {
				return fmt.Errorf("social seed: a channel needs a handle and a name (%q)", c.Handle)
			}
			var avatar *string // only an http(s) link is kept
			if a, ok := cleanLink(deref(c.AvatarURL)); ok && a != "" {
				avatar = &a
			}
			id, err := ensureChannel(ctx, tx, channelKey(handle, ""), handle, c.Name, avatar, "", true)
			if err != nil {
				return err
			}
			channels[handle] = id
		}
		rep.Channels = len(channels)
		for i, p := range seed.Posts {
			skip := func(why string) { rep.Skipped = append(rep.Skipped, fmt.Sprintf("post %d: %s", i, why)) }
			ch, ok := channels[strings.ToLower(strings.TrimPrefix(strings.TrimSpace(p.Channel), "@"))]
			if !ok {
				skip("unknown channel " + p.Channel)
				continue
			}
			topic, ok := topics[p.Topic]
			if !ok {
				skip("unknown topic " + p.Topic)
				continue
			}
			title, okTitle := cleanText(p.Title, 0, titleMax)
			body, okBody := cleanText(p.Body, 1, bodyMax)
			if !okTitle || !okBody {
				skip("title over 200 or body outside 1..4000 characters")
				continue
			}
			source, okSource := cleanLink(deref(p.SourceURL))
			link, okLink := cleanLink(deref(p.LinkURL))
			if !okSource || !okLink {
				skip("source_url / link_url is not an http(s) link")
				continue
			}
			deadline := strings.TrimSpace(deref(p.Deadline))
			if _, err := time.Parse(time.DateOnly, deadline); deadline != "" && err != nil {
				skip("deadline is not YYYY-MM-DD")
				continue
			}
			at, ok := seedTime(strings.TrimSpace(p.CreatedAt))
			if !ok {
				skip("created_at is not a date")
				continue
			}
			key := seedKey(p, source)
			if source != "" { // the pipeline already mirrored this original post
				var dup bool
				if err := tx.QueryRow(ctx, `select exists (select 1 from social_posts where source_url = $1 and kind = 'channel' and source_key is distinct from $2)`, source, key).Scan(&dup); err != nil {
					return err
				}
				if dup {
					skip("already in the feed: " + source)
					continue
				}
			}
			var inserted bool
			var id string
			err := tx.QueryRow(ctx, `insert into social_posts (kind, channel_id, topic_id, title, body, link_url, source_url, source_key, deadline, created_at)
				values ('channel', $1, $2, nullif($3, ''), $4, nullif($5, ''), nullif($6, ''), $7, nullif($8, '')::date, $9)
				on conflict (source_key) do update set channel_id = excluded.channel_id, topic_id = excluded.topic_id,
					title = excluded.title, body = excluded.body, link_url = excluded.link_url, deadline = excluded.deadline
				returning (xmax = 0), id::text`, ch, topic, title, body, link, source, key, deadline, at).Scan(&inserted, &id)
			if err != nil {
				return err
			}
			// fingerprints follow the text; a new post that another channel already brought is merged into it
			if err := linkDup(ctx, tx, id); err != nil {
				return err
			}
			if inserted {
				rep.Added++
			} else {
				rep.Updated++
			}
		}
		// channel posts from before the fingerprints (the first run after the migration)
		rep.Fingerprinted, err = Dedupe(ctx, tx)
		return err
	})
	return rep, err
}
