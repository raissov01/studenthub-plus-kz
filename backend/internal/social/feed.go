package social

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// ---------- JSON shapes (docs/api/social.md) ----------

type Topic struct {
	Slug      string `json:"slug"`
	TitleKK   string `json:"title_kk"`
	TitleRU   string `json:"title_ru"`
	Icon      string `json:"icon"`
	Followed  bool   `json:"followed"`
	PostCount int    `json:"post_count"`
}

type TopicRef struct {
	Slug    string `json:"slug"`
	TitleKK string `json:"title_kk"`
	TitleRU string `json:"title_ru"`
}

type Author struct {
	Type      string  `json:"type"` // channel | user
	Name      string  `json:"name"`
	Handle    *string `json:"handle"`
	AvatarURL *string `json:"avatar_url"`
	Verified  bool    `json:"verified"`
}

type Image struct {
	URL string `json:"url"`
	W   int    `json:"w"`
	H   int    `json:"h"`
}

type Link struct {
	URL    string `json:"url"`
	Title  string `json:"title"`
	Domain string `json:"domain"`
}

type Counts struct {
	Up       int `json:"up"`
	Down     int `json:"down"`
	Likes    int `json:"likes"`
	Comments int `json:"comments"`
}

type My struct {
	Vote     int  `json:"vote"`
	Liked    bool `json:"liked"`
	Saved    bool `json:"saved"`
	IsAuthor bool `json:"is_author"`
}

type Post struct {
	ID        string   `json:"id"`
	Kind      string   `json:"kind"`
	Author    Author   `json:"author"`
	Topic     TopicRef `json:"topic"`
	Title     *string  `json:"title"`
	Body      string   `json:"body"`
	Images    []Image  `json:"images"`
	Link      *Link    `json:"link"`
	SourceURL *string  `json:"source_url"`
	Deadline  *string  `json:"deadline"`
	CreatedAt string   `json:"created_at"`
	Counts    Counts   `json:"counts"`
	My        My       `json:"my"`
	Status    string   `json:"status"`

	// sort keys of the row, for the cursor
	hot     float64
	score   int
	created time.Time
	ownerID int64
}

// UserName is shown for an account without a name.
const UserName = "Студент"

// ---------- reading posts ----------

// postColumns selects one feed row; $1 is the viewer (0 = visitor), $2 the snapshot time of the hot rank and $3
// the Almaty date of that moment. hot = (score + 1 + deadline boost) / (age in hours + 2)^1.6: the "+1" keeps
// posts nobody reacted to in order of age instead of all at zero; a channel post whose deadline is within 14 days
// gets +3.
const postColumns = `p.id::text, p.kind, p.user_id, p.title, p.body, p.link_url, p.link_title, p.source_url, p.deadline::text,
	p.created_at, p.status, p.up, p.down, p.likes, p.comments, p.score,
	t.slug, t.title_kk, t.title_ru,
	c.name, c.handle, c.avatar_url,
	u.name, coalesce(u.university_verified_at is not null, false),
	coalesce((select r.value from social_reactions r where r.post_id = p.id and r.user_id = $1 and r.kind = 'vote'), 0),
	exists (select 1 from social_reactions r where r.post_id = p.id and r.user_id = $1 and r.kind = 'like'),
	exists (select 1 from social_reactions r where r.post_id = p.id and r.user_id = $1 and r.kind = 'save'),
	(p.score + 1 + case when p.kind = 'channel' and p.deadline between $3::date and $3::date + 14 then 3 else 0 end)::float8
		/ power(greatest(extract(epoch from ($2::timestamptz - p.created_at)) / 3600.0, 0) + 2, 1.6) as hot`

const postFrom = ` from social_posts p
	join social_topics t on t.id = p.topic_id
	left join social_channels c on c.id = p.channel_id
	left join users u on u.id = p.user_id `

func almatyDate(t time.Time) string { return t.UTC().Add(5 * time.Hour).Format(time.DateOnly) }

func scanPost(row pgx.Row, viewer int64) (Post, error) {
	var p Post
	var owner *int64
	var title, linkURL, linkTitle, sourceURL, deadline, chName, chHandle, chAvatar, userName *string
	var verified bool
	err := row.Scan(&p.ID, &p.Kind, &owner, &title, &p.Body, &linkURL, &linkTitle, &sourceURL, &deadline,
		&p.created, &p.Status, &p.Counts.Up, &p.Counts.Down, &p.Counts.Likes, &p.Counts.Comments, &p.score,
		&p.Topic.Slug, &p.Topic.TitleKK, &p.Topic.TitleRU,
		&chName, &chHandle, &chAvatar, &userName, &verified,
		&p.My.Vote, &p.My.Liked, &p.My.Saved, &p.hot)
	if err != nil {
		return p, err
	}
	p.Title, p.SourceURL, p.Deadline = title, sourceURL, deadline
	p.CreatedAt = p.created.UTC().Format(time.RFC3339)
	p.Images = []Image{}
	if p.Kind == "channel" {
		p.Author = Author{Type: "channel", Name: deref(chName), Handle: chHandle, AvatarURL: chAvatar, Verified: true}
	} else {
		name := strings.TrimSpace(deref(userName))
		if name == "" {
			name = UserName
		}
		p.Author = Author{Type: "user", Name: name, Verified: verified}
		if owner != nil {
			p.ownerID = *owner
			p.My.IsAuthor = viewer != 0 && *owner == viewer
		}
	}
	if linkURL != nil && *linkURL != "" {
		l := Link{URL: *linkURL, Domain: domainOf(*linkURL), Title: deref(linkTitle)}
		if l.Title == "" {
			l.Title = l.Domain
		}
		p.Link = &l
	}
	return p, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// attachImages fills Images of the posts (one query for the page).
func attachImages(ctx context.Context, tx pgx.Tx, posts []Post) error {
	if len(posts) == 0 {
		return nil
	}
	ids := make([]string, len(posts))
	at := map[string]int{}
	for i, p := range posts {
		ids[i] = p.ID
		at[p.ID] = i
	}
	rows, err := tx.Query(ctx, `select post_id::text, name, w, h from social_images
		where post_id = any($1::uuid[]) order by post_id, position, created_at`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var pid, name string
		var img Image
		if err := rows.Scan(&pid, &name, &img.W, &img.H); err != nil {
			return err
		}
		img.URL = imageURL(name)
		posts[at[pid]].Images = append(posts[at[pid]].Images, img)
	}
	return rows.Err()
}

// loadPost reads one post as the viewer sees it; pgx.ErrNoRows when it does not exist.
func loadPost(ctx context.Context, tx pgx.Tx, id string, viewer int64) (Post, error) {
	now := time.Now()
	p, err := scanPost(tx.QueryRow(ctx, `select `+postColumns+postFrom+` where p.id = $4::uuid`, viewer, now, almatyDate(now), id), viewer)
	if err != nil {
		return p, err
	}
	one := []Post{p}
	if err := attachImages(ctx, tx, one); err != nil {
		return p, err
	}
	return one[0], nil
}

// visible: a published post is public; a pending one is its author's and the moderators'; a removed one only the
// moderators'.
func visible(p Post, u *auth.User) bool {
	switch p.Status {
	case StatusPublished:
		return true
	case StatusPending:
		return isMod(u) || (u != nil && p.ownerID == u.ID)
	}
	return isMod(u)
}

// ---------- topics ----------

func listTopics(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	topics := []Topic{}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select t.slug, t.title_kk, t.title_ru, t.icon,
				exists (select 1 from social_topic_follows f where f.topic_id = t.id and f.user_id = $1),
				(select count(*) from social_posts p where p.topic_id = t.id and p.status = 'published')
			from social_topics t order by t.position, t.id`, userID(u))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var t Topic
			if err := rows.Scan(&t.Slug, &t.TitleKK, &t.TitleRU, &t.Icon, &t.Followed, &t.PostCount); err != nil {
				return err
			}
			topics = append(topics, t)
		}
		return rows.Err()
	})
	if respond(w, r, "topics", err) {
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"topics": topics})
}

func followTopic(follow bool) auth.Handler {
	return func(w http.ResponseWriter, r *http.Request, u *auth.User) {
		ctx := r.Context()
		err := db.Tx(ctx, func(tx pgx.Tx) error {
			var id int
			if err := tx.QueryRow(ctx, `select id from social_topics where slug = $1`, r.PathValue("slug")).Scan(&id); err != nil {
				return err
			}
			if follow {
				_, err := tx.Exec(ctx, `insert into social_topic_follows (user_id, topic_id) values ($1, $2) on conflict do nothing`, u.ID, id)
				return err
			}
			_, err := tx.Exec(ctx, `delete from social_topic_follows where user_id = $1 and topic_id = $2`, u.ID, id)
			return err
		})
		if respond(w, r, "follow", err) {
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"followed": follow})
	}
}

// ---------- feed ----------

// cursor is the opaque position after the last row of a page. T is the snapshot time of a hot listing: every page
// ranks posts as of that moment, so the order does not shift while the student scrolls.
type cursor struct {
	Sort  string  `json:"s"`
	T     int64   `json:"t,omitempty"` // unix microseconds
	Hot   float64 `json:"h,omitempty"`
	Score int     `json:"v,omitempty"`
	At    int64   `json:"c,omitempty"` // created_at, unix microseconds
	ID    string  `json:"id"`
}

func encodeCursor(c cursor) string {
	raw, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeCursor(s, sort string) (*cursor, bool) {
	if s == "" {
		return nil, true
	}
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(raw) > 300 {
		return nil, false
	}
	var c cursor
	if json.Unmarshal(raw, &c) != nil || c.Sort != sort || !reUUID.MatchString(c.ID) {
		return nil, false
	}
	// a cursor is client input: times outside a sane range would overflow timestamptz (a 500), not page
	lo, hi := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC).UnixMicro(), time.Now().Add(24*time.Hour).UnixMicro()
	for _, v := range []int64{c.T, c.At} {
		if v != 0 && (v < lo || v > hi) {
			return nil, false
		}
	}
	if math.IsNaN(c.Hot) || math.IsInf(c.Hot, 0) {
		return nil, false
	}
	return &c, true
}

var periods = map[string]string{"day": "1 day", "week": "7 days", "month": "30 days", "all": ""}

func feed(w http.ResponseWriter, r *http.Request, u *auth.User) {
	q := r.URL.Query()
	topic, sort, period := q.Get("topic"), q.Get("sort"), q.Get("period")
	if topic == "" {
		topic = "all"
	}
	if sort == "" {
		sort = "hot"
	}
	if period == "" {
		period = "all"
	}
	interval, okPeriod := periods[period]
	limit := 20
	if s := q.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			bad(w, r)
			return
		}
		limit = min(n, 50)
	}
	cur, okCursor := decodeCursor(q.Get("cursor"), sort)
	if (sort != "hot" && sort != "new" && sort != "top") || !okPeriod || !okCursor || len(topic) > 24 {
		bad(w, r)
		return
	}
	ctx := r.Context()
	viewer := userID(u)
	now := time.Now().Truncate(time.Microsecond)
	if cur != nil && sort == "hot" && cur.T > 0 {
		now = time.UnixMicro(cur.T)
	}

	posts := []Post{}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		args := []any{viewer, now, almatyDate(now)}
		arg := func(v any) string { args = append(args, v); return "$" + strconv.Itoa(len(args)) }
		// own pending posts stay in the author's feed, marked by their status
		where := []string{"(p.status = 'published' or (p.status = 'pending' and p.user_id = $1 and $1 <> 0))"}
		switch topic {
		case "all":
		case "following":
			var follows bool
			if viewer != 0 {
				if err := tx.QueryRow(ctx, `select exists (select 1 from social_topic_follows where user_id = $1)`, viewer).Scan(&follows); err != nil {
					return err
				}
			}
			if follows { // no follows (or a visitor): the common feed
				where = append(where, "p.topic_id in (select topic_id from social_topic_follows where user_id = $1)")
			}
		default:
			var id int
			err := tx.QueryRow(ctx, `select id from social_topics where slug = $1`, topic).Scan(&id)
			if errors.Is(err, pgx.ErrNoRows) {
				return refuse("bad_topic", http.StatusBadRequest)
			}
			if err != nil {
				return err
			}
			where = append(where, "p.topic_id = "+arg(id))
		}
		if sort == "top" && interval != "" {
			where = append(where, "p.created_at >= "+arg(now)+"::timestamptz - "+arg(interval)+"::interval")
		}
		inner := `select ` + postColumns + `, p.id as pid` + postFrom + ` where ` + strings.Join(where, " and ")
		var after, order string
		switch sort {
		case "new":
			order = "created_at desc, pid desc"
			if cur != nil {
				after = fmt.Sprintf("(created_at, pid) < (%s::timestamptz, %s::uuid)", arg(time.UnixMicro(cur.At)), arg(cur.ID))
			}
		case "top":
			order = "score desc, created_at desc, pid desc"
			if cur != nil {
				after = fmt.Sprintf("(score, created_at, pid) < (%s::int, %s::timestamptz, %s::uuid)", arg(cur.Score), arg(time.UnixMicro(cur.At)), arg(cur.ID))
			}
		default:
			order = "hot desc, pid desc"
			if cur != nil {
				after = fmt.Sprintf("(hot, pid) < (%s::float8, %s::uuid)", arg(cur.Hot), arg(cur.ID))
			}
		}
		sql := `select * from (` + inner + `) q`
		if after != "" {
			sql += ` where ` + after
		}
		sql += ` order by ` + order + ` limit ` + strconv.Itoa(limit+1)
		rows, err := tx.Query(ctx, sql, args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var pid string
			p, err := scanPost(rowWith{rows, &pid}, viewer)
			if err != nil {
				rows.Close()
				return err
			}
			posts = append(posts, p)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		return attachImages(ctx, tx, posts)
	})
	if respond(w, r, "feed", err) {
		return
	}
	var next *string
	if len(posts) > limit {
		posts = posts[:limit]
		last := posts[limit-1]
		c := cursor{Sort: sort, ID: last.ID, At: last.created.UnixMicro()}
		switch sort {
		case "hot":
			c.T, c.Hot, c.At = now.UnixMicro(), last.hot, 0
		case "top":
			c.Score = last.score
		}
		s := encodeCursor(c)
		next = &s
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"posts": posts, "next_cursor": next, "reaction_variant": variant(w, r, u)})
}

// rowWith scans a row that carries one extra trailing column (the uuid sort key of the feed query).
type rowWith struct {
	rows  pgx.Rows
	extra any
}

func (r rowWith) Scan(dest ...any) error { return r.rows.Scan(append(dest, r.extra)...) }

func getPost(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := pathUUID(r, "id")
	if !ok {
		notFound(w, r)
		return
	}
	ctx := r.Context()
	var p Post
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		p, err = loadPost(ctx, tx, id, userID(u))
		if err == nil && !visible(p, u) {
			return pgx.ErrNoRows
		}
		return err
	})
	if respond(w, r, "post", err) {
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"post": p, "reaction_variant": variant(w, r, u)})
}
