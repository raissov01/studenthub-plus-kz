package social

// «Сен үшін», the server side: the live pool, the student's state, the feed session behind the cursor and the
// endpoints (the foryou page of GET /api/social/feed, impressions, «Қызық емес», the personalization switch).

import (
	"context"
	crand "crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"math/rand"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// TopicForYou is the topic value of the personalized tab.
const TopicForYou = "foryou"

const (
	recAlgo       = "rec_v1"
	sessionTTL    = time.Hour // a cursor older than this starts a new ranking
	seenWindow    = 14 * 24 * time.Hour
	maxImpression = 50 // items of one batch
	maxDwellMS    = 60_000
)

// recPoolTTL: how long the live pool is reused between requests (tests set 0).
var recPoolTTL = 60 * time.Second

// recSeed gives the random source of a new session; tests replace it.
var recSeed = func() int64 {
	var b [8]byte
	if _, err := crand.Read(b[:]); err != nil {
		return time.Now().UnixNano()
	}
	return int64(binary.LittleEndian.Uint64(b[:]))
}

// ---------- the live pool ----------

// recDupColumn is the SQL of recPost.DupOf: a merged duplicate channel post (dupes.go) points at the post shown in
// its place, and isDuplicate (rec_rank.go) filters it.
const recDupColumn = `coalesce(p.dup_of::text, '')`

var poolCache struct {
	sync.Mutex
	at    time.Time
	posts []*recPost
}

// Letters only Kazakh has; a Cyrillic text without them is taken for Russian.
const reKazakh = `[әғқңөұүһіӘҒҚҢӨҰҮҺІ]`

// livePool is every post that may be recommended now, with its aggregates: published student posts of the last
// StudentMaxAgeDays, channel posts with a deadline that has not passed, and other channel posts of the last
// ChannelMaxAgeDays. One query a minute; the posts are shared and read-only.
func livePool(ctx context.Context, tx pgx.Tx, w RecWeights, now time.Time) ([]*recPost, error) {
	poolCache.Lock()
	defer poolCache.Unlock()
	if poolCache.posts != nil && recPoolTTL > 0 && now.Sub(poolCache.at) < recPoolTTL && now.Sub(poolCache.at) >= 0 {
		return poolCache.posts, nil
	}
	// the Beta prior: the mean engaged rate of a topic × kind over the last 30 days, pulled towards DefaultRate
	means := map[string]float64{}
	rows, err := tx.Query(ctx, `select t.slug, p.kind, sum(s.engaged)::float8, sum(s.viewers)::float8
		from social_post_stats s join social_posts p on p.id = s.post_id join social_topics t on t.id = p.topic_id
		where p.created_at > $1::timestamptz - interval '30 days' group by 1, 2`, now)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var slug, kind string
		var e, v float64
		if err := rows.Scan(&slug, &kind, &e, &v); err != nil {
			rows.Close()
			return nil, err
		}
		const pull = 50
		means[slug+"/"+kind] = clamp((e+w.DefaultRate*pull)/(v+pull), 0.02, 0.9)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = tx.Query(ctx, `select p.id::text, p.kind, coalesce(p.user_id, 0), coalesce(p.channel_id, 0), t.slug, t.title_kk, t.title_ru,
			p.created_at, coalesce(p.deadline::text, ''),
			(select count(*) from social_comments c where c.post_id = p.id and c.status = 'published' and c.user_id is distinct from p.user_id)::int,
			p.body ~ $5, p.body ~ '[а-яА-ЯёЁ]',
			coalesce(lower(btrim(u.university)), ''), coalesce(lower(btrim(u.faculty)), ''), coalesce(u.course, 0)::int,
			p.audience, coalesce(s.viewers, 0), coalesce(s.engaged, 0), coalesce(s.hides, 0), `+recDupColumn+`
		from social_posts p
		join social_topics t on t.id = p.topic_id
		left join users u on u.id = p.user_id
		left join social_post_stats s on s.post_id = p.id
		where p.status = 'published' and (
			(p.kind = 'student' and p.created_at > $1::timestamptz - make_interval(days => $2::int))
			or (p.kind = 'channel' and p.deadline >= $3::date)
			or (p.kind = 'channel' and p.deadline is null and p.created_at > $1::timestamptz - make_interval(days => $4::int)))`,
		now, w.StudentMaxAgeDays, almatyDate(now), w.ChannelMaxAgeDays, reKazakh)
	if err != nil {
		return nil, err
	}
	posts := []*recPost{}
	byID := map[string]*recPost{}
	for rows.Next() {
		p := &recPost{}
		var uid, chID int64
		var kk, cyr bool
		var aud []byte
		if err := rows.Scan(&p.ID, &p.Kind, &uid, &chID, &p.Topic, &p.TitleKK, &p.TitleRU, &p.Created, &p.Deadline, &p.OtherComments,
			&kk, &cyr, &p.AuthorUni, &p.AuthorFaculty, &p.AuthorCourse, &aud, &p.Viewers, &p.Engaged, &p.Hides, &p.DupOf); err != nil {
			rows.Close()
			return nil, err
		}
		if p.Kind == "channel" {
			p.AuthorKey = "ch:" + strconv.FormatInt(chID, 10)
		} else {
			p.AuthorKey, p.AuthorID = "u:"+strconv.FormatInt(uid, 10), uid
		}
		switch {
		case kk:
			p.Lang = "kk"
		case cyr:
			p.Lang = "ru"
		}
		_ = json.Unmarshal(aud, &p.Audience) // a malformed audience is «for everyone»
		p.TopicMean = means[p.Topic+"/"+p.Kind]
		posts = append(posts, p)
		byID[p.ID] = p
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = tx.Query(ctx, `select post_id::text, cohort, viewers, engaged from social_post_cohort_stats where viewers >= $1`, MinCohort)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, cohort string
		var s cohortStat
		if err := rows.Scan(&id, &cohort, &s.Viewers, &s.Engaged); err != nil {
			return nil, err
		}
		if p := byID[id]; p != nil {
			if p.Cohorts == nil {
				p.Cohorts = map[string]cohortStat{}
			}
			p.Cohorts[cohort] = s
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	poolCache.at, poolCache.posts = now, posts
	return posts, nil
}

// ---------- the student's state ----------

// loadMuteKeys: the channels and students the student muted (social_mutes, mutes.go), as author keys
// ("u:<id>", "ch:<id>"); isMuted (rec_rank.go) drops their posts from «Сен үшін».
func loadMuteKeys(ctx context.Context, tx pgx.Tx, userID int64) (map[string]bool, error) {
	return textSet(ctx, tx, `select case when channel_id is not null then 'ch:' || channel_id else 'u:' || muted_user_id end
		from social_mutes where user_id = $1`, userID)
}

func textSet(ctx context.Context, tx pgx.Tx, sql string, args ...any) (map[string]bool, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(list))
	for _, s := range list {
		out[s] = true
	}
	return out, nil
}

func scoreMap(ctx context.Context, tx pgx.Tx, sql string, args ...any) (map[string]float64, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]float64{}
	for rows.Next() {
		var k string
		var v float64
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// personalized reads the student's switch (users.social_personalize).
func personalized(ctx context.Context, tx pgx.Tx, userID int64) (bool, error) {
	var on bool
	err := tx.QueryRow(ctx, `select social_personalize from users where id = $1`, userID).Scan(&on)
	return on, err
}

// loadRecUser reads everything a ranking needs about the student. Only public profile fields: university, faculty,
// course and language (never the study group, Platonus data or grades).
func loadRecUser(ctx context.Context, tx pgx.Tx, userID int64, w RecWeights, now time.Time) (*recUser, error) {
	u := &recUser{ID: userID, Seen: map[string]seenInfo{}}
	err := tx.QueryRow(ctx, `select social_personalize, lang, coalesce(lower(btrim(university)), ''), coalesce(lower(btrim(faculty)), ''),
		coalesce(course, 0)::int from users where id = $1`, userID).Scan(&u.Personalize, &u.Lang, &u.Uni, &u.Faculty, &u.Course)
	if err != nil || !u.Personalize {
		return u, err
	}
	if u.Follows, err = textSet(ctx, tx, `select t.slug from social_topic_follows f join social_topics t on t.id = f.topic_id where f.user_id = $1`, userID); err != nil {
		return nil, err
	}
	half := float64(w.HalfLifeDays) * 86400
	if u.TopicAff, err = scoreMap(ctx, tx, `select t.slug, (a.score * power(2, -extract(epoch from ($2::timestamptz - a.updated_at)) / $3::float8))::float8
		from social_user_topic_aff a join social_topics t on t.id = a.topic_id where a.user_id = $1`, userID, now, half); err != nil {
		return nil, err
	}
	if u.AuthorAff, err = scoreMap(ctx, tx, `select a.target, (a.score * power(2, -extract(epoch from ($2::timestamptz - a.updated_at)) / $3::float8))::float8
		from social_user_author_aff a where a.user_id = $1`, userID, now, half); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `select post_id::text, count(*)::int, bool_or(opened or engaged), max(updated_at)
		from social_impressions where user_id = $1 and seen_at > $2::timestamptz - $3::interval group by post_id`, userID, now, seenWindow)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		var s seenInfo
		if err := rows.Scan(&id, &s.Views, &s.Acted, &s.Last); err != nil {
			rows.Close()
			return nil, err
		}
		u.Seen[id] = s
		u.Impressions += s.Views
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// a reaction, a save or a comment is «dealt with», whether or not an impression was logged
	acted, err := textSet(ctx, tx, `select post_id::text from social_reactions where user_id = $1 and post_id is not null
		union select post_id::text from social_comments where user_id = $1`, userID)
	if err != nil {
		return nil, err
	}
	for id := range acted {
		s := u.Seen[id]
		s.Acted = true
		u.Seen[id] = s
	}
	if u.Hidden, err = textSet(ctx, tx, `select post_id::text from social_feedback where user_id = $1 and kind = 'not_interested'
		union select post_id::text from social_reports where reporter_id = $1 and post_id is not null`, userID); err != nil {
		return nil, err
	}
	if u.Served, err = textSet(ctx, tx, `select distinct x::text from social_feed_sessions s, unnest(s.ids[1:s.served]) x
		where s.user_id = $1 and s.served > 0 and s.created_at > $2::timestamptz - $3::interval`, userID, now, sessionTTL); err != nil {
		return nil, err
	}
	if u.Muted, err = loadMuteKeys(ctx, tx, userID); err != nil {
		return nil, err
	}
	return u, nil
}

// ---------- the feed session and its cursor ----------

type recCursor struct {
	Sort string `json:"s"` // always TopicForYou
	SID  string `json:"sid"`
	Off  int    `json:"o"`
}

func encodeRecCursor(sid string, off int) string {
	raw, _ := json.Marshal(recCursor{TopicForYou, sid, off})
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeRecCursor(s string) (*recCursor, bool) {
	if s == "" {
		return nil, true
	}
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(raw) > 200 {
		return nil, false
	}
	var c recCursor
	if json.Unmarshal(raw, &c) != nil || c.Sort != TopicForYou || !reUUID.MatchString(c.SID) || c.Off < 0 || c.Off > 1000 {
		return nil, false
	}
	return &c, true
}

type feedSession struct {
	ID      string
	IDs     []string
	Reasons []string // the Why of each position as JSON ("" = none)
}

func newUUID() string {
	var b [16]byte
	_, _ = crand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	h := hex.EncodeToString(b[:])
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

func saveSession(ctx context.Context, tx pgx.Tx, userID int64, items []rankedPost) (*feedSession, error) {
	s := &feedSession{ID: newUUID(), IDs: make([]string, len(items)), Reasons: make([]string, len(items))}
	sources, prop := make([]string, len(items)), make([]float32, len(items))
	for i, it := range items {
		s.IDs[i], sources[i], prop[i] = it.P.ID, it.Source, float32(it.Propensity)
		if it.Why != nil {
			raw, _ := json.Marshal(it.Why)
			s.Reasons[i] = string(raw)
		}
	}
	_, err := tx.Exec(ctx, `insert into social_feed_sessions (id, user_id, algo, ids, sources, reasons, propensity)
		values ($1::uuid, $2, $3, $4::uuid[], $5, $6, $7)`, s.ID, userID, recAlgo, s.IDs, sources, s.Reasons, prop)
	return s, err
}

// loadSession: the student's own session while it is fresh; nil otherwise.
func loadSession(ctx context.Context, tx pgx.Tx, userID int64, id string, now time.Time) (*feedSession, error) {
	s := &feedSession{ID: id}
	err := tx.QueryRow(ctx, `select ids::text[], reasons from social_feed_sessions
		where id = $1::uuid and user_id = $2 and created_at > $3::timestamptz - $4::interval`, id, userID, now, sessionTTL).Scan(&s.IDs, &s.Reasons)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return s, err
}

// forYouPage serves one page of the student's «Сен үшін». handled is false when the student switched
// personalization off: the caller then answers with the plain hot feed.
func forYouPage(ctx context.Context, userID int64, rawCursor string, limit int) (posts []Post, next *string, sid string, handled bool, err error) {
	cur, ok := decodeRecCursor(rawCursor)
	if !ok {
		// a cursor of the common feed (the tab was switched, or personalization came on between pages): start the
		// ranking from the top. Anything else is a tampered cursor.
		if _, isHot := decodeCursor(rawCursor, "hot"); !isHot {
			return nil, nil, "", true, refuse("bad_request", http.StatusBadRequest)
		}
		cur = nil
	}
	now := time.Now().Truncate(time.Microsecond)
	w := Weights()
	posts = []Post{}
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		var sess *feedSession
		off := 0
		if cur != nil {
			if on, err := personalized(ctx, tx, userID); err != nil || !on {
				return err
			}
			var err error
			if sess, err = loadSession(ctx, tx, userID, cur.SID, now); err != nil {
				return err
			}
			if sess != nil {
				off = cur.Off
			}
		}
		if sess == nil { // the first page, or a cursor whose session is gone: rank again
			u, err := loadRecUser(ctx, tx, userID, w, now)
			if err != nil || !u.Personalize {
				return err
			}
			pool, err := livePool(ctx, tx, w, now)
			if err != nil {
				return err
			}
			items := rankForYou(w, u, pool, now, rand.New(rand.NewSource(recSeed())), limit)
			if sess, err = saveSession(ctx, tx, userID, items); err != nil {
				return err
			}
		}
		handled, sid = true, sess.ID
		end := min(off+limit, len(sess.IDs))
		if off >= end {
			return nil
		}
		ids := sess.IDs[off:end]
		// hydrate: only what is still published (a post removed since the ranking just drops out of its page), and not
		// by an author the student muted since the ranking was made (mutedClause: $1 is the student)
		args := []any{userID, now, almatyDate(now), ids}
		rows, err := tx.Query(ctx, `select `+postColumns+postFrom+` where p.id = any($4::uuid[]) and p.status = 'published' and `+mutedClause, args...)
		if err != nil {
			return err
		}
		byID := map[string]Post{}
		for rows.Next() {
			p, err := scanPost(rows, userID)
			if err != nil {
				rows.Close()
				return err
			}
			byID[p.ID] = p
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for i, id := range ids {
			p, ok := byID[id]
			if !ok {
				continue
			}
			if r := sess.Reasons[off+i]; r != "" {
				var y Why
				if json.Unmarshal([]byte(r), &y) == nil {
					p.Why = &y
				}
			}
			posts = append(posts, p)
		}
		if _, err := tx.Exec(ctx, `update social_feed_sessions set served = greatest(served, $2) where id = $1::uuid`, sess.ID, end); err != nil {
			return err
		}
		if end < len(sess.IDs) {
			c := encodeRecCursor(sess.ID, end)
			next = &c
		}
		// the same attachments as the common feed: images, the channels a merged duplicate also ran in, the poll
		if err := attachImages(ctx, tx, posts); err != nil {
			return err
		}
		if err := attachAlso(ctx, tx, posts); err != nil {
			return err
		}
		return attachPolls(ctx, tx, posts, userID)
	})
	return posts, next, sid, handled, err
}

// ---------- impressions ----------

type impressionsInput struct {
	SessionID string `json:"session_id"`
	Surface   string `json:"surface"` // "post" from the post page; otherwise the server decides
	Items     []struct {
		PostID  string `json:"post_id"`
		DwellMS int64  `json:"dwell_ms"`
		Opened  bool   `json:"opened"`
	} `json:"items"`
}

// logImpressions: POST /api/social/impressions {session_id, surface?, items:[{post_id, dwell_ms, opened}]} → 204. The client
// sends a batch every few seconds and on pagehide (sendBeacon): each post that was half visible for a second, with
// the time it stayed visible since the last batch. Position, source, reason and propensity come from the student's
// feed session on the server; a session id the server does not know is an impression of the common feed.
// Nothing is stored for a student who switched personalization off.
func logImpressions(w http.ResponseWriter, r *http.Request, u *auth.User) {
	if !recOn() {
		notFound(w, r)
		return
	}
	var in impressionsInput
	if err := httpx.Decode(r, &in, 16<<10); err != nil || !reUUID.MatchString(in.SessionID) || len(in.Items) == 0 || len(in.Items) > maxImpression {
		bad(w, r)
		return
	}
	type item struct {
		dwell  int
		opened bool
	}
	items := map[string]item{}
	for _, it := range in.Items {
		if !reUUID.MatchString(it.PostID) || it.DwellMS < 0 {
			bad(w, r)
			return
		}
		cur := items[it.PostID]
		items[it.PostID] = item{min(cur.dwell+int(min(it.DwellMS, maxDwellMS)), maxDwellMS), cur.opened || it.Opened}
	}
	ctx := r.Context()
	now := time.Now()
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		if on, err := personalized(ctx, tx, u.ID); err != nil || !on {
			return err
		}
		// the session: a server ranking must be this student's own (another student's session id is refused); an
		// id the server does not know is the client's id for a list it did not rank (the common feed, a topic, the
		// post page)
		pos := map[string]int{}
		var owner int64
		var ids, sources, reasons []string
		var prop []float32
		err := tx.QueryRow(ctx, `select user_id, ids::text[], sources, reasons, propensity from social_feed_sessions where id = $1::uuid`,
			in.SessionID).Scan(&owner, &ids, &sources, &reasons, &prop)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err == nil && owner != u.ID {
			return refuse("bad_request", http.StatusBadRequest)
		}
		// at most SOCIAL_IMPRESSIONS_PER_DAY (5000) rows a day per student: past it a batch is refused
		var today int
		if err := tx.QueryRow(ctx, `select count(*) from social_impressions where user_id = $1 and seen_at > $2::timestamptz - interval '1 day'`,
			u.ID, now).Scan(&today); err != nil {
			return err
		}
		if today >= config.Int("SOCIAL_IMPRESSIONS_PER_DAY", 5000) {
			return refuse("daily_limit", http.StatusTooManyRequests)
		}
		for i, id := range ids {
			pos[id] = i
		}
		// in id order: two batches of one student touching the same rows lock them in the same order (no deadlock)
		order := make([]string, 0, len(items))
		for id := range items {
			order = append(order, id)
		}
		slices.Sort(order)
		for _, id := range order {
			it := items[id]
			surface := "feed"
			var position *int16
			var source, reason *string
			var propensity *float32
			if i, ok := pos[id]; ok {
				surface = "foryou"
				p16 := int16(min(i, math.MaxInt16))
				position, source, propensity = &p16, &sources[i], &prop[i]
				var y Why
				if reasons[i] != "" && json.Unmarshal([]byte(reasons[i]), &y) == nil {
					reason = &y.Code
				}
			} else if len(ids) > 0 {
				continue // the session is a ranking and this post was not in it: not something the server showed
			} else if in.Surface == "post" {
				surface = "post"
			}
			// own posts and posts that are not public are not signals
			if _, err := tx.Exec(ctx, `insert into social_impressions (user_id, post_id, session_id, surface, position, source, reason, propensity, dwell_ms, opened, seen_at, updated_at)
				select $1, p.id, $3::uuid, $4, $5, $6, $7, $8, $9, $10, $11, $11 from social_posts p
				 where p.id = $2::uuid and p.status = 'published' and p.user_id is distinct from $1
				on conflict (user_id, post_id, session_id) do update set
					dwell_ms = least(social_impressions.dwell_ms + excluded.dwell_ms, $12),
					opened = social_impressions.opened or excluded.opened, updated_at = excluded.updated_at`,
				u.ID, id, in.SessionID, surface, position, source, reason, propensity, it.dwell, it.opened, now, maxDwellMS); err != nil {
				return err
			}
		}
		return nil
	})
	if respond(w, r, "impressions", err) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- «Қызық емес» ----------

// hidePost: POST (hide) / DELETE (undo) /api/social/posts/{id}/hide → {hidden}. The post leaves the student's
// «Сен үшін» at once; the rollup lowers the affinity to its topic and author.
func hidePost(hide bool) auth.Handler {
	return func(w http.ResponseWriter, r *http.Request, u *auth.User) {
		id, ok := pathUUID(r, "id")
		if !ok || !recOn() {
			notFound(w, r)
			return
		}
		ctx := r.Context()
		err := db.Tx(ctx, func(tx pgx.Tx) error {
			if !hide {
				_, err := tx.Exec(ctx, `delete from social_feedback where user_id = $1 and kind = 'not_interested' and post_id = $2::uuid`, u.ID, id)
				return err
			}
			tag, err := tx.Exec(ctx, `insert into social_feedback (user_id, kind, post_id)
				select $1, 'not_interested', p.id from social_posts p where p.id = $2::uuid and p.status = 'published'
				on conflict do nothing`, u.ID, id)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				var exists bool
				if err := tx.QueryRow(ctx, `select exists (select 1 from social_posts where id = $1::uuid and status = 'published')`, id).Scan(&exists); err != nil {
					return err
				}
				if !exists {
					return pgx.ErrNoRows
				}
			}
			return nil
		})
		if respond(w, r, "hide", err) {
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"hidden": hide})
	}
}

// ---------- the switch ----------

// getRecSettings: GET /api/social/settings → {personalize}.
func getRecSettings(w http.ResponseWriter, r *http.Request, u *auth.User) {
	if !recOn() {
		notFound(w, r)
		return
	}
	ctx := r.Context()
	var on bool
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		on, err = personalized(ctx, tx, u.ID)
		return err
	})
	if respond(w, r, "rec settings", err) {
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"personalize": on})
}

// putRecSettings: PUT /api/social/settings {personalize} → {personalize}. Switching off also deletes what was
// learned about the student for it: impressions, affinities and feed sessions («Қызық емес» marks stay — they are
// the student's own explicit choices and come back into force when the switch is on again).
func putRecSettings(w http.ResponseWriter, r *http.Request, u *auth.User) {
	if !recOn() {
		notFound(w, r)
		return
	}
	var in struct {
		Personalize *bool `json:"personalize"`
	}
	if err := httpx.Decode(r, &in, 1<<10); err != nil || in.Personalize == nil {
		bad(w, r)
		return
	}
	ctx := r.Context()
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `update users set social_personalize = $2 where id = $1`, u.ID, *in.Personalize); err != nil {
			return err
		}
		if *in.Personalize {
			return nil
		}
		for _, t := range []string{"social_impressions", "social_user_topic_aff", "social_user_author_aff", "social_feed_sessions"} {
			if _, err := tx.Exec(ctx, `delete from `+t+` where user_id = $1`, u.ID); err != nil {
				return err
			}
		}
		return nil
	})
	if respond(w, r, "rec settings", err) {
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"personalize": *in.Personalize})
}
