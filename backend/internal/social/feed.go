package social

import (
	"context"
	"encoding/base64"
	"encoding/hex"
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
	"github.com/raissov01/studenthub-plus-kz/backend/internal/community"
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
	// other channels that posted the same opportunity (their posts are merged into this one, dupes.go)
	AlsoIn []AlsoIn `json:"also_in"`
	Poll   *Poll    `json:"poll"`
	// Why: «Неге көрсетілді», only on a post of the personalized tab (topic=foryou; rec.go)
	Why *Why `json:"why,omitempty"`
	// Moderation: only for the author of a held or removed post (why, and the appeal; safety.go)
	Moderation *Moderation `json:"moderation,omitempty"`

	// sort keys of the row, for the cursor
	hot       float64
	score     int
	created   time.Time
	ownerID   int64
	channelID int64
}

// authorKey identifies the author of a post for the per-page diversity rule ("" = unknown, never limited).
func (p Post) authorKey() string {
	switch {
	case p.channelID != 0:
		return "c" + strconv.FormatInt(p.channelID, 10)
	case p.ownerID != 0:
		return "u" + strconv.FormatInt(p.ownerID, 10)
	}
	return ""
}

// UserName is shown for an account without a name, and for every student to a visitor who is not signed in.
const UserName = "Студент"

// studentAuthor is how a student is shown (audit M19.1): signed-in readers see the short name («Аружан Т.», the
// campus rule of community.ShortName) and the verified mark; a visitor (viewer 0) sees only «Студент», without a
// name, an avatar or the mark. The full name never leaves the server (the moderators' queue aside).
func studentAuthor(name string, verified bool, viewer int64) Author {
	if viewer == 0 {
		return Author{Type: "user", Name: UserName}
	}
	n := community.ShortName(strings.TrimSpace(name))
	if n == "" {
		n = UserName
	}
	return Author{Type: "user", Name: n, Verified: verified}
}

// ---------- reading posts ----------

// postColumns selects one feed row; $1 is the viewer (0 = visitor), $2 the snapshot time of the hot rank and $3
// the Almaty date of that moment. hot = (score + 1 + deadline boost) / (age in hours + 2)^1.6: the "+1" keeps
// posts nobody reacted to in order of age instead of all at zero; a channel post whose deadline is within 14 days
// gets +3. A poll vote is a light engagement: +0.5 each, for at most pollHotCap votes (+10); the bonus is part
// of hotRank, so it also counts inside the scaled rank of the common feed.
var postColumns = postBase + hotRank + ` as hot`

// postColumnsScaled is postColumns with the hot rank of the common feed: divided by how active the post's author
// and topic were in the 30 days before the snapshot (Lemmy's «Scaled» sort: rank / log(1 + monthly activity)),
// so one very active channel or topic does not crowd the others. Needs the activity joins of scaledFrom.
var postColumnsScaled = postBase + `(` + hotRank + `) / (ln(1 + greatest(coalesce(act_c.n, act_u.n, 0), 1)::float8) / ln(2.0)
		* ln(1 + greatest(coalesce(act_t.n, 0), 1)::float8) / ln(2.0)) as hot`

// scaledWith counts the published, shown posts of the 30 days up to the snapshot ($2) per channel, student and
// topic; scaledFrom joins them to the post.
const scaledWith = `with act as (select channel_id, user_id, topic_id from social_posts
		where status = 'published' and dup_of is null
		  and created_at > $2::timestamptz - interval '30 days' and created_at <= $2::timestamptz),
	act_c as (select channel_id, count(*) as n from act where channel_id is not null group by 1),
	act_u as (select user_id, count(*) as n from act where user_id is not null group by 1),
	act_t as (select topic_id, count(*) as n from act group by 1) `

const scaledFrom = ` left join act_c on act_c.channel_id = p.channel_id left join act_u on act_u.user_id = p.user_id
	left join act_t on act_t.topic_id = p.topic_id `

const hotRank = `(p.score + 1 + case when p.kind = 'channel' and p.deadline between $3::date and $3::date + 14 then 3 else 0 end
		+ least(coalesce(pl.total, 0), ` + pollHotCap + `) * 0.5)::float8
		/ power(greatest(extract(epoch from ($2::timestamptz - p.created_at)) / 3600.0, 0) + 2, 1.6)`

var postBase = `p.id::text, p.kind, p.user_id, p.title, p.body, p.link_url, p.link_title, p.source_url, p.deadline::text,
	p.created_at, p.status, p.up, p.down, p.likes, p.comments, p.score,
	t.slug, t.title_kk, t.title_ru,
	c.name, c.handle, c.avatar_url,
	u.name, coalesce(u.university_verified_at is not null, false),
	coalesce((select r.value from social_reactions r where r.post_id = p.id and r.user_id = $1 and r.kind = 'vote'), 0),
	exists (select 1 from social_reactions r where r.post_id = p.id and r.user_id = $1 and r.kind = 'like'),
	exists (select 1 from social_reactions r where r.post_id = p.id and r.user_id = $1 and r.kind = 'save'),
	coalesce(p.channel_id, 0), ` + postModeration + `, `

// postModeration: the hold, the category, whether a moderator removed it, and the author's appeal (moderationOf).
var postModeration = moderationColumns("p", "post_id")

const postFrom = ` from social_posts p
	join social_topics t on t.id = p.topic_id
	left join social_channels c on c.id = p.channel_id
	left join users u on u.id = p.user_id
	left join social_polls pl on pl.post_id = p.id `

// HotWindow is how far back sort=hot reads (audit M19.5): the rank of an older post is near zero anyway, and the
// window keeps each request to an index range instead of ranking every post ever written.
const HotWindow = "30 days"

// pollHotCap is the number of poll votes that count towards the hot rank (0.5 each).
const pollHotCap = "20"

func almatyDate(t time.Time) string { return t.UTC().Add(5 * time.Hour).Format(time.DateOnly) }

func scanPost(row pgx.Row, viewer int64) (Post, error) {
	var p Post
	var owner *int64
	var title, linkURL, linkTitle, sourceURL, deadline, chName, chHandle, chAvatar, userName *string
	var hold, modReason, appealStatus *string
	var verified, removedByMod bool
	err := row.Scan(&p.ID, &p.Kind, &owner, &title, &p.Body, &linkURL, &linkTitle, &sourceURL, &deadline,
		&p.created, &p.Status, &p.Counts.Up, &p.Counts.Down, &p.Counts.Likes, &p.Counts.Comments, &p.score,
		&p.Topic.Slug, &p.Topic.TitleKK, &p.Topic.TitleRU,
		&chName, &chHandle, &chAvatar, &userName, &verified,
		&p.My.Vote, &p.My.Liked, &p.My.Saved, &p.channelID, &hold, &modReason, &removedByMod, &appealStatus, &p.hot)
	if err != nil {
		return p, err
	}
	p.Title, p.SourceURL, p.Deadline = title, sourceURL, deadline
	p.CreatedAt = p.created.UTC().Format(time.RFC3339)
	p.Images = []Image{}
	if p.Kind == "channel" {
		p.Author = Author{Type: "channel", Name: deref(chName), Handle: chHandle, AvatarURL: chAvatar, Verified: true}
	} else {
		p.Author = studentAuthor(deref(userName), verified, viewer)
		if owner != nil {
			p.ownerID = *owner
			p.My.IsAuthor = viewer != 0 && *owner == viewer
		}
		if p.My.IsAuthor {
			p.Moderation = moderationOf(p.Status, hold, modReason, appealStatus, removedByMod)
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
	if err := attachAlso(ctx, tx, one); err != nil {
		return p, err
	}
	if err := attachPolls(ctx, tx, one, viewer); err != nil {
		return p, err
	}
	return one[0], nil
}

// visible: a published post is public; a pending or removed one is its author's (the receipt links to it: the
// reason and the appeal) and the moderators'. A removed channel post has no author.
func visible(p Post, u *auth.User) bool {
	if p.Status == StatusPublished {
		return true
	}
	return isMod(u) || (u != nil && p.ownerID != 0 && p.ownerID == u.ID)
}

// ---------- topics ----------

func listTopics(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	topics := []Topic{}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select t.slug, t.title_kk, t.title_ru, t.icon,
				exists (select 1 from social_topic_follows f where f.topic_id = t.id and f.user_id = $1),
				(select count(*) from social_posts p where p.topic_id = t.id and p.status = 'published' and p.dup_of is null)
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

// cursorPos is the sort key of the last row a page showed.
type cursorPos struct {
	Hot   float64 `json:"h,omitempty"`
	Score int     `json:"v,omitempty"`
	At    int64   `json:"c,omitempty"` // created_at, unix microseconds
	ID    string  `json:"id"`
}

// cursor is the opaque position after the last row of a page. T is the snapshot time of a hot listing: every page
// ranks posts as of that moment, so the order does not shift while the student scrolls.
//
// The common feed (Mix) reads two streams, the posts of every topic but lifehacks and the lifehacks (L), each
// from its own frontier: the last row up to which every row was shown. A page may take a row from further down a
// stream (the per-page diversity rule passes over a channel that already has two posts in the window); those rows
// are carried as A (others) and B (lifehacks), short ids of rows shown beyond the frontier, so the rows passed
// over come first on the next page and nothing is skipped or repeated. An empty ID (only in Mix) or a nil L means
// «from the start».
type cursor struct {
	Sort string `json:"s"`
	T    int64  `json:"t,omitempty"` // unix microseconds
	cursorPos
	Mix bool       `json:"m,omitempty"`
	L   *cursorPos `json:"l,omitempty"`
	A   []string   `json:"a,omitempty"`
	B   []string   `json:"b,omitempty"`
}

// maxAhead is the most rows of one stream a page may show beyond its frontier (bounds the cursor). Once a stream
// has that many, the diversity rule gives way for it: its next row in order is taken.
const maxAhead = 20

// shortID is the 22-character form of a uuid in the cursor; longID reads it back.
func shortID(id string) string {
	b, err := hex.DecodeString(strings.ReplaceAll(id, "-", ""))
	if err != nil || len(b) != 16 {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func longID(s string) (string, bool) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(b) != 16 {
		return "", false
	}
	h := hex.EncodeToString(b)
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:], true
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
	if err != nil || len(raw) > 2000 {
		return nil, false
	}
	var c cursor
	if json.Unmarshal(raw, &c) != nil || c.Sort != sort {
		return nil, false
	}
	if !(c.ID == "" && c.Mix) && !reUUID.MatchString(c.ID) {
		return nil, false
	}
	if c.L != nil && (!c.Mix || !reUUID.MatchString(c.L.ID)) {
		return nil, false
	}
	if (len(c.A) > 0 || len(c.B) > 0) && !c.Mix || len(c.A) > maxAhead || len(c.B) > maxAhead {
		return nil, false
	}
	for _, list := range [][]string{c.A, c.B} {
		for _, v := range list {
			if _, ok := longID(v); !ok {
				return nil, false
			}
		}
	}
	// a cursor is client input: times outside a sane range would overflow timestamptz (a 500), not page
	lo, hi := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC).UnixMicro(), time.Now().Add(24*time.Hour).UnixMicro()
	times, hots := []int64{c.T, c.At}, []float64{c.Hot}
	if c.L != nil {
		times, hots = append(times, c.L.At), append(hots, c.L.Hot)
	}
	for _, v := range times {
		if v != 0 && (v < lo || v > hi) {
			return nil, false
		}
	}
	// score is bound as ::int (int32): a larger value would fail to encode (a 500)
	scores := []int{c.Score}
	if c.L != nil {
		scores = append(scores, c.L.Score)
	}
	for _, v := range scores {
		if v < math.MinInt32 || v > math.MaxInt32 {
			return nil, false
		}
	}
	for _, v := range hots {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, false
		}
	}
	return &c, true
}

// capTopic is the topic held to at most capShare of each page of the common feed: the seed has more lifehacks than
// everything else together, and the common feed should not read as a lifehack channel. topic=lifehacks is unaffected.
const (
	capTopic = "lifehacks"
	capShare = 4 // at most 1 in 4 posts of a page
)

// Diversity of the common feed: at most diversityMax posts of one author (channel or student) in any diversityWindow
// consecutive posts of a page, while posts of other authors are at hand.
const (
	diversityWindow = 10
	diversityMax    = 2
)

// before reports whether a comes before b in the order of the sort (the ORDER BY of the feed query).
func before(sort string, a, b Post) bool {
	switch sort {
	case "new":
		if !a.created.Equal(b.created) {
			return a.created.After(b.created)
		}
	case "top":
		if a.score != b.score {
			return a.score > b.score
		}
		if !a.created.Equal(b.created) {
			return a.created.After(b.created)
		}
	default:
		if a.hot != b.hot {
			return a.hot > b.hot
		}
	}
	return a.ID > b.ID // uuid order = order of the canonical lower-case text
}

// stream is one ordered listing of the common feed, read from its frontier.
type stream struct {
	rows   []Post          // the rows after the frontier, in order
	shown  map[string]bool // rows shown beyond the frontier on earlier pages (the cursor's A / B)
	capped bool            // the lifehacks: at most limit/capShare of a page while the other stream has rows
	taken  map[string]bool // rows taken by this page
}

func (s *stream) done(id string) bool { return s.shown[id] || s.taken[id] }

// remaining reports whether the stream still has a row nobody saw.
func (s *stream) remaining() bool {
	for _, p := range s.rows {
		if !s.done(p.ID) {
			return true
		}
	}
	return false
}

// ahead counts the seen rows after the first unseen one: the cursor's list once the page ends.
func (s *stream) ahead() int {
	n, open := 0, false
	for _, p := range s.rows {
		switch {
		case !s.done(p.ID):
			open = true
		case open:
			n++
		}
	}
	return n
}

// frontier is the last row up to which every row was seen (nil: none) and the seen rows after it, as short ids.
func (s *stream) frontier() (last *Post, ahead []string) {
	open := false
	for i, p := range s.rows {
		switch {
		case !s.done(p.ID):
			open = true
		case open:
			ahead = append(ahead, shortID(p.ID))
		default:
			last = &s.rows[i]
		}
	}
	return last, ahead
}

// diverse reports whether p may follow the page: fewer than diversityMax posts of its author in the last
// diversityWindow-1 posts.
func diverse(page []Post, p Post) bool {
	k := p.authorKey()
	if k == "" {
		return true
	}
	n := 0
	for _, q := range page[max(0, len(page)-(diversityWindow-1)):] {
		if q.authorKey() == k {
			n++
		}
	}
	return n < diversityMax
}

// mixPage takes up to limit posts from the streams in their common order, under two rules: at most limit/capShare
// posts of a capped stream while another stream still has rows, and the diversity rule, which passes over a post
// for the next one of the same stream (within maxAhead rows beyond the frontier). When no post passes, the
// diversity rule gives way (the next post in order is taken); the cap does not. Each stream should hold
// limit + maxAhead + 1 rows (or all there are), so «a row left unseen» means there is a next page.
func mixPage(sort string, streams []*stream, limit int) (page []Post, more bool) {
	page = []Post{}
	capped := 0
	capMax := max(limit/capShare, 1) // a short page (limit 1–3) still takes one capped post
	for _, s := range streams {
		s.taken = map[string]bool{}
	}
	others := func(self *stream) bool {
		for _, s := range streams {
			if s != self && !s.capped && s.remaining() {
				return true
			}
		}
		return false
	}
	for len(page) < limit {
		var best *Post
		var from *stream
		for strict := true; best == nil; strict = false {
			for _, s := range streams {
				if s.capped && capped >= capMax && others(s) {
					continue
				}
				head, full := true, s.ahead() >= maxAhead
				for i := range s.rows {
					p := &s.rows[i]
					if s.done(p.ID) {
						continue
					}
					if !head && full {
						break
					}
					head = false
					if strict && !diverse(page, *p) {
						continue
					}
					if best == nil || before(sort, *p, *best) {
						best, from = p, s
					}
					break
				}
			}
			if !strict {
				break
			}
		}
		if best == nil {
			break
		}
		from.taken[best.ID] = true
		page = append(page, *best)
		if from.capped {
			capped++
		}
	}
	for _, s := range streams {
		more = more || s.remaining()
	}
	return page, more
}

func posOf(sort string, p Post) cursorPos {
	c := cursorPos{ID: p.ID, At: p.created.UnixMicro()}
	switch sort {
	case "hot":
		c.Hot, c.At = p.hot, 0
	case "top":
		c.Score = p.score
	}
	return c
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
	rawCursor := q.Get("cursor")
	// «Сен үшін» (FEATURE_SOCIAL_REC): a signed-in student's personalized ranking. A visitor, and a student who
	// switched personalization off, get the common hot feed under the same topic value («personalized»: false).
	forYou := topic == TopicForYou
	if forYou {
		if !recOn() {
			notFound(w, r)
			return
		}
		if u != nil {
			posts, next, sid, handled, err := forYouPage(r.Context(), u.ID, rawCursor, limit)
			if respond(w, r, "foryou", err) {
				return
			}
			if handled {
				httpx.JSON(w, http.StatusOK, map[string]any{"posts": posts, "next_cursor": next, "reaction_variant": variant(w, r, u),
					"personalized": true, "session_id": sid})
				return
			}
		}
		topic, sort = "all", "hot"
		// a cursor of the personalized ranking has no place in the hot feed: start from the top
		if c, ok := decodeRecCursor(rawCursor); ok && c != nil {
			rawCursor = ""
		}
	}
	cur, okCursor := decodeCursor(rawCursor, sort)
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
	var next *string
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		args := []any{viewer, now, almatyDate(now)}
		arg := func(v any) string { args = append(args, v); return "$" + strconv.Itoa(len(args)) }
		// own pending posts stay in the author's feed, marked by their status (a second branch of a UNION ALL, so
		// the published branch reads the partial indexes on status = 'published'); a merged duplicate is shown
		// through its first post (also_in); a muted author's posts are not shown to the student who muted them
		where := []string{"p.dup_of is null"}
		if viewer != 0 {
			where = append(where, mutedClause)
		}
		common := false // the common feed: every topic, lifehacks capped, scaled hot rank, diversity
		switch topic {
		case "all":
			common = true
		case "following":
			var follows bool
			if viewer != 0 {
				if err := tx.QueryRow(ctx, `select exists (select 1 from social_topic_follows where user_id = $1)`, viewer).Scan(&follows); err != nil {
					return err
				}
			}
			if follows {
				where = append(where, "p.topic_id in (select topic_id from social_topic_follows where user_id = $1)")
			} else { // no follows (or a visitor): the common feed
				common = true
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
		// a cursor belongs to the kind of listing it came from. «following» changes kind when the student's follows
		// drop to none (or come back) between two pages: that listing starts again from the top
		if cur != nil && cur.Mix != common {
			if topic != "following" {
				return refuse("bad_request", http.StatusBadRequest)
			}
			cur = nil
			now = time.Now().Truncate(time.Microsecond)
			args[1], args[2] = now, almatyDate(now)
		}
		if sort == "top" && interval != "" {
			where = append(where, "p.created_at >= "+arg(now)+"::timestamptz - "+arg(interval)+"::interval")
		}
		base := args

		// fetch reads up to n rows of the listing after pos (nil or an empty id: from the start), with one more condition
		fetch := func(extra string, pos *cursorPos, n int) ([]Post, error) {
			args = append([]any{}, base...)
			w := where
			if extra != "" {
				w = append(append([]string{}, where...), extra)
			}
			cols, with, from := postColumns, "", postFrom
			if common && sort == "hot" {
				cols, with, from = postColumnsScaled, scaledWith, postFrom+scaledFrom
			}
			// the published branch; hot reads only the last HotWindow (older posts stay reachable through new and top)
			pub := append([]string{"p.status = 'published'"}, w...)
			if sort == "hot" {
				pub = append(pub, "p.created_at > $2::timestamptz - interval '"+HotWindow+"'")
			}
			inner := `select ` + cols + `, p.id as pid` + from + ` where ` + strings.Join(pub, " and ")
			if viewer != 0 {
				own := append([]string{"p.status = 'pending'", "p.user_id = $1"}, w...)
				inner += ` union all select ` + cols + `, p.id as pid` + from + ` where ` + strings.Join(own, " and ")
			}
			var after, order string
			switch sort {
			case "new":
				order = "created_at desc, pid desc"
				if pos != nil && pos.ID != "" {
					after = fmt.Sprintf("(created_at, pid) < (%s::timestamptz, %s::uuid)", arg(time.UnixMicro(pos.At)), arg(pos.ID))
				}
			case "top":
				order = "score desc, created_at desc, pid desc"
				if pos != nil && pos.ID != "" {
					after = fmt.Sprintf("(score, created_at, pid) < (%s::int, %s::timestamptz, %s::uuid)", arg(pos.Score), arg(time.UnixMicro(pos.At)), arg(pos.ID))
				}
			default:
				order = "hot desc, pid desc"
				if pos != nil && pos.ID != "" {
					after = fmt.Sprintf("(hot, pid) < (%s::float8, %s::uuid)", arg(pos.Hot), arg(pos.ID))
				}
			}
			sql := with + `select * from (` + inner + `) q`
			if after != "" {
				sql += ` where ` + after
			}
			sql += ` order by ` + order + ` limit ` + strconv.Itoa(n)
			rows, err := tx.Query(ctx, sql, args...)
			if err != nil {
				return nil, err
			}
			defer rows.Close()
			out := []Post{}
			for rows.Next() {
				var pid string
				p, err := scanPost(rowWith{rows, &pid}, viewer)
				if err != nil {
					return nil, err
				}
				out = append(out, p)
			}
			return out, rows.Err()
		}

		var c cursor
		more := false
		if !common {
			var pos *cursorPos
			if cur != nil {
				pos = &cur.cursorPos
			}
			rows, err := fetch("", pos, limit+1)
			if err != nil {
				return err
			}
			if more = len(rows) > limit; more {
				rows = rows[:limit]
				c.cursorPos = posOf(sort, rows[limit-1])
			}
			posts = rows
		} else {
			c.Mix = true
			var posO, posC *cursorPos
			shownO, shownC := map[string]bool{}, map[string]bool{}
			if cur != nil {
				c.cursorPos, c.L = cur.cursorPos, cur.L
				posO, posC = &cur.cursorPos, cur.L
				for _, v := range cur.A {
					id, _ := longID(v)
					shownO[id] = true
				}
				for _, v := range cur.B {
					id, _ := longID(v)
					shownC[id] = true
				}
			}
			n := limit + maxAhead + 1
			rowsO, err := fetch("t.slug <> '"+capTopic+"'", posO, n)
			if err != nil {
				return err
			}
			rowsC, err := fetch("t.slug = '"+capTopic+"'", posC, n)
			if err != nil {
				return err
			}
			o := &stream{rows: rowsO, shown: shownO}
			l := &stream{rows: rowsC, shown: shownC, capped: true}
			posts, more = mixPage(sort, []*stream{o, l}, limit)
			lastO, aheadO := o.frontier()
			if lastO != nil {
				c.cursorPos = posOf(sort, *lastO)
			}
			lastC, aheadC := l.frontier()
			if lastC != nil {
				p := posOf(sort, *lastC)
				c.L = &p
			}
			c.A, c.B = aheadO, aheadC
		}
		if more {
			c.Sort = sort
			if sort == "hot" {
				c.T = now.UnixMicro()
			}
			s := encodeCursor(c)
			next = &s
		}
		if err := attachImages(ctx, tx, posts); err != nil {
			return err
		}
		if err := attachAlso(ctx, tx, posts); err != nil {
			return err
		}
		return attachPolls(ctx, tx, posts, viewer)
	})
	if respond(w, r, "feed", err) {
		return
	}
	out := map[string]any{"posts": posts, "next_cursor": next, "reaction_variant": variant(w, r, u)}
	if forYou {
		out["personalized"] = false
	}
	httpx.JSON(w, http.StatusOK, out)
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
