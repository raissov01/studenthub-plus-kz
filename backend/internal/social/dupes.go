package social

import (
	"context"
	"errors"
	"hash/fnv"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
)

// Duplicate channel posts: the same opportunity posted by several channels (the bridge and the curated seed) is
// shown once. Every channel post gets three fingerprints when it is inserted; a later post that matches one of
// them points at the first post (dup_of) and leaves the feeds, and the first post lists the other channels
// (AlsoIn). Two posts with different deadlines are never merged.

// trackingParams are dropped from a link before it is compared (utm_* is dropped by prefix).
var trackingParams = map[string]bool{
	"fbclid": true, "gclid": true, "yclid": true, "dclid": true, "msclkid": true, "igshid": true, "igsh": true,
	"mc_cid": true, "mc_eid": true, "_ga": true, "_gl": true, "ref": true, "ref_src": true, "ref_url": true,
	"si": true, "source": true, "from": true, "share": true, "spm": true, "trk": true, "s": true,
}

// canonicalLink is the comparable form of a link: host without «www.» and the scheme, the path without a trailing
// slash, the query without tracking parameters, sorted; no fragment. A site's front page, a Telegram link and a
// link shortener say nothing about the opportunity, so they give "" (no fingerprint).
func canonicalLink(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return ""
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	switch host {
	case "t.me", "telegram.me", "bit.ly", "tinyurl.com", "clck.ru", "goo.gl", "forms.gle", "linktr.ee", "taplink.cc":
		return ""
	}
	path := strings.TrimRight(u.EscapedPath(), "/")
	q := u.Query()
	keys := make([]string, 0, len(q))
	for k := range q {
		lk := strings.ToLower(k)
		if strings.HasPrefix(lk, "utm_") || trackingParams[lk] {
			continue
		}
		keys = append(keys, k)
	}
	if path == "" && len(keys) == 0 {
		return ""
	}
	sort.Strings(keys)
	parts := []string{}
	for _, k := range keys {
		vals := q[k]
		sort.Strings(vals)
		for _, v := range vals {
			parts = append(parts, url.QueryEscape(k)+"="+url.QueryEscape(v))
		}
	}
	out := host + path
	if len(parts) > 0 {
		out += "?" + strings.Join(parts, "&")
	}
	return clip(out, 600)
}

// words are the lower-case letter/digit runs of a text.
func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
}

// titleKey is the comparable form of a title with its deadline. A title alone is too generic to merge on («Грант»):
// without a deadline it needs at least 5 words.
func titleKey(title, deadline string) string {
	w := words(title)
	if len(w) < 3 || (deadline == "" && len(w) < 5) {
		return ""
	}
	return clip(strings.Join(w, " ")+"|"+deadline, 300)
}

// simhash of the body over three-word shingles (64 bits); ok is false for a text too short to compare.
func simhash(body string) (int64, bool) {
	w := words(body)
	if len([]rune(body)) < 120 || len(w) < 12 {
		return 0, false
	}
	var v [64]int
	for i := 0; i+3 <= len(w); i++ {
		h := fnv.New64a()
		h.Write([]byte(w[i] + " " + w[i+1] + " " + w[i+2]))
		x := h.Sum64()
		for b := 0; b < 64; b++ {
			if x&(1<<b) != 0 {
				v[b]++
			} else {
				v[b]--
			}
		}
	}
	var out uint64
	for b := 0; b < 64; b++ {
		if v[b] > 0 {
			out |= 1 << b
		}
	}
	return int64(out), true
}

// simhashBits is how many of the 64 bits two bodies may differ in and still be the same post.
const simhashBits = 3

// linkDup computes the fingerprints of a channel post and, unless it already points at another post, attaches it
// to the first visible channel post that matches (and moves the posts that pointed at it along). A student post
// gets empty fingerprints: a student who shares a channel's link is not a duplicate.
func linkDup(ctx context.Context, tx pgx.Tx, id string) error {
	var kind, body string
	var title, link, deadline, dupOf *string
	var at time.Time
	if err := tx.QueryRow(ctx, `select kind, title, body, link_url, deadline::text, created_at, dup_of::text
		from social_posts where id = $1::uuid`, id).Scan(&kind, &title, &body, &link, &deadline, &at, &dupOf); err != nil {
		return err
	}
	if kind != "channel" {
		_, err := tx.Exec(ctx, `update social_posts set fp_link = '', fp_title = '', simhash = null where id = $1::uuid`, id)
		return err
	}
	fl := canonicalLink(deref(link))
	ft := titleKey(deref(title), deref(deadline))
	var sh *int64
	if h, ok := simhash(body); ok {
		sh = &h
	}
	if _, err := tx.Exec(ctx, `update social_posts set fp_link = $2, fp_title = $3, simhash = $4 where id = $1::uuid`, id, fl, ft, sh); err != nil {
		return err
	}
	if dupOf != nil || (fl == "" && ft == "" && sh == nil) {
		return nil
	}
	var first string
	err := tx.QueryRow(ctx, `select o.id::text from social_posts o
		where o.id <> $1::uuid and o.kind = 'channel' and o.dup_of is null and o.status <> 'removed'
		  and (o.deadline is null or $5::date is null or o.deadline = $5::date)
		  and (($2 <> '' and o.fp_link = $2) or ($3 <> '' and o.fp_title = $3)
		    or ($4::bigint is not null and o.simhash is not null
		        and o.created_at between $6::timestamptz - interval '45 days' and $6::timestamptz + interval '45 days'
		        and bit_count((o.simhash # $4::bigint)::bit(64)) <= $7))
		order by o.created_at, o.id limit 1`, id, fl, ft, sh, deadline, at, simhashBits).Scan(&first)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `update social_posts set dup_of = $2::uuid where id = $1::uuid`, id, first); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `update social_posts set dup_of = $2::uuid where dup_of = $1::uuid`, id, first)
	return err
}

// Dedupe fingerprints the channel posts that have none yet (rows from before the fingerprints, oldest first, so
// the first post of a group stays the one shown). Runs from the daily cron and cmd/social-seed; returns how many
// posts it looked at.
func Dedupe(ctx context.Context, tx pgx.Tx) (int, error) {
	n := 0
	for {
		rows, err := tx.Query(ctx, `select id::text from social_posts where kind = 'channel' and fp_link is null
			order by created_at, id limit 500`)
		if err != nil {
			return n, err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return n, err
		}
		if len(ids) == 0 {
			return n, nil
		}
		for _, id := range ids {
			if err := linkDup(ctx, tx, id); err != nil {
				return n, err
			}
		}
		n += len(ids)
	}
}

// AlsoIn is another channel that posted the same opportunity.
type AlsoIn struct {
	Name   string  `json:"name"`
	Handle *string `json:"handle"`
	URL    *string `json:"url"`
}

// attachAlso fills AlsoIn of the posts: the published duplicates of each from other channels (one per channel).
func attachAlso(ctx context.Context, tx pgx.Tx, posts []Post) error {
	ids := []string{}
	at := map[string]int{}
	for i, p := range posts {
		posts[i].AlsoIn = []AlsoIn{}
		if p.Kind == "channel" {
			ids = append(ids, p.ID)
			at[p.ID] = i
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `select distinct on (d.dup_of, d.channel_id) d.dup_of::text, c.name, c.handle,
			coalesce(d.source_url, d.link_url)
		from social_posts d join social_channels c on c.id = d.channel_id join social_posts o on o.id = d.dup_of
		where d.dup_of = any($1::uuid[]) and d.status = 'published' and d.channel_id <> o.channel_id
		order by d.dup_of, d.channel_id, d.created_at, d.id`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var pid string
		var a AlsoIn
		if err := rows.Scan(&pid, &a.Name, &a.Handle, &a.URL); err != nil {
			return err
		}
		posts[at[pid]].AlsoIn = append(posts[at[pid]].AlsoIn, a)
	}
	return rows.Err()
}
