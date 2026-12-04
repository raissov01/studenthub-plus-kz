package social

// «Сен үшін», the 5-minute rollup (GET /api/cron/social-rec, studenthub-social-rec.timer): turns the logged signals
// into what the ranking reads — the «engaged» mark of an impression, per-post and per-cohort aggregates, and the
// student's topic and author affinity. Every pass is one transaction that continues where the last one stopped
// (social_rec_state), so an event is counted once however often the job runs.

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/cronrun"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// Affinity deltas of one signal (feed-study/03, section 3.3). A negative signal weighs more than a positive one.
const (
	affOpen       = 0.5
	affDwell      = 0.15
	affScrollPast = -0.05
	affLike       = 1.0
	affSave       = 2.0
	affComment    = 2.0
	affHideTopic  = -4.0
	affHideAuthor = -2.0
	affLimit      = 12.0 // |affinity| never grows past this (a like toggled a hundred times is still one student)

	// an impression is «settled» (its dwell will not grow any more) this long after its last batch
	settleAfter = 10 * time.Minute
	// rows the pass looks at again: everything touched since the last pass, and a little before it for settling
	rollupLookback = 20 * time.Minute
	impressionKeep = 90 * 24 * time.Hour
)

// dwellEnough is the SQL of «stayed long enough to have read it»: 3 s, or 25 ms a character for a long text.
const dwellEnough = `i.dwell_ms >= greatest(3000, least(25 * char_length(p.body), 60000))`

// RollupReport is what one pass did.
type RollupReport struct {
	Engaged   int64 `json:"engaged"`   // impressions newly marked engaged
	Posts     int64 `json:"posts"`     // posts whose aggregates were recomputed
	Cohorts   int64 `json:"cohorts"`   // cohort rows written
	TopicAff  int64 `json:"topic_aff"` // affinity rows written
	AuthorAff int64 `json:"author_aff"`
	Sessions  int64 `json:"sessions"` // expired feed sessions deleted
}

// Rollup runs one pass as of now.
func Rollup(ctx context.Context, tx pgx.Tx, now time.Time) (RollupReport, error) {
	var rep RollupReport
	w := Weights()
	var since time.Time
	if err := tx.QueryRow(ctx, `select rolled_at from social_rec_state for update`).Scan(&since); err != nil {
		return rep, err
	}
	// rows written by a transaction still open carry an earlier now(): stop a little short of the present, and
	// before the start of the oldest writing transaction still open in this database (a long one would otherwise
	// commit rows behind the mark, and the next pass would never see them). pg_stat_activity shows the sessions of
	// the app's own role; one it cannot see leaves the 2 s margin.
	until := now.Add(-2 * time.Second)
	var oldest *time.Time
	if err := tx.QueryRow(ctx, `select min(xact_start) from pg_stat_activity
		where datname = current_database() and backend_xid is not null and pid <> pg_backend_pid()`).Scan(&oldest); err != nil {
		return rep, err
	}
	if oldest != nil && !oldest.After(until) {
		until = oldest.Add(-time.Microsecond) // its rows carry now() = its start: strictly after the mark
	}
	if !until.After(since) {
		return rep, nil
	}
	look := since.Add(-rollupLookback)
	exec := func(n *int64, sql string, args ...any) error {
		tag, err := tx.Exec(ctx, sql, args...)
		if err == nil && n != nil {
			*n += tag.RowsAffected()
		}
		return err
	}

	// 1. engaged: opened, read, or the student reacted (like, save, ▲), commented or voted in the post's poll. Two
	// passes over an index each: impressions touched lately, and earlier impressions of a post the student has just
	// reacted to. A poll vote only marks the impression engaged; it is not an affinity signal (step 2).
	const isEngaged = `(i.opened or ` + dwellEnough + `
		or exists (select 1 from social_reactions r where r.user_id = i.user_id and r.post_id = i.post_id and r.value = 1)
		or exists (select 1 from social_comments c where c.user_id = i.user_id and c.post_id = i.post_id)
		or exists (select 1 from social_poll_votes v where v.post_id = i.post_id and v.user_id = i.user_id))`
	if err := exec(&rep.Engaged, `update social_impressions i set engaged = true from social_posts p
		where p.id = i.post_id and not i.engaged and i.updated_at > $1 and `+isEngaged, look); err != nil {
		return rep, err
	}
	if err := exec(&rep.Engaged, `update social_impressions i set engaged = true
		from social_posts p,
		     (select user_id, post_id from social_reactions where post_id is not null and value = 1 and created_at > $1
		      union select user_id, post_id from social_comments where user_id is not null and created_at > $1
		      union select user_id, post_id from social_poll_votes where created_at > $1) x
		where p.id = i.post_id and i.user_id = x.user_id and i.post_id = x.post_id and not i.engaged
		  and i.seen_at > $2::timestamptz - interval '14 days'`, look, now); err != nil {
		return rep, err
	}

	// 2. the signals of this pass as affinity deltas (dt for the topic, da for the author), in the pass's scratch
	// table (the lock on social_rec_state lets one pass at a time use it)
	if err := exec(nil, `delete from social_rec_events`); err != nil {
		return rep, err
	}
	if err := exec(nil, `insert into social_rec_events (user_id, post_id, dt, da)
		select r.user_id, r.post_id, d.v, d.v from social_reactions r,
		       lateral (select (case r.kind when 'save' then $3::real when 'like' then $4::real else r.value * $4::real end)::real as v) d
		 where r.post_id is not null and r.created_at > $1 and r.created_at <= $2
		union all
		select c.user_id, c.post_id, $5::real, $5::real from social_comments c
		 where c.user_id is not null and c.created_at > $1 and c.created_at <= $2
		union all
		select f.user_id, f.post_id, $6::real, $7::real from social_feedback f
		 where f.kind = 'not_interested' and f.created_at > $1 and f.created_at <= $2`,
		since, until, affSave, affLike, affComment, affHideTopic, affHideAuthor); err != nil {
		return rep, err
	}
	// impressions: what the row is worth now, less what an earlier pass already added for it
	if err := exec(nil, `with t as (
			select i.id, i.user_id, i.post_id, i.aff_applied as was,
			       ((case when i.opened then $3::real else 0 end) + (case when `+dwellEnough+` then $4::real else 0 end)
			        + (case when not i.engaged and i.dwell_ms < 1000 and i.updated_at <= $2::timestamptz - $6::interval then $5::real else 0 end))::real as target
			  from social_impressions i join social_posts p on p.id = i.post_id
			 where i.updated_at > $1 and i.updated_at <= $2),
		u as (update social_impressions i set aff_applied = t.target from t where i.id = t.id and t.was <> t.target
		      returning t.user_id, t.post_id, (t.target - t.was)::real as d)
		insert into social_rec_events (user_id, post_id, dt, da) select user_id, post_id, d, d from u`,
		look, until, affOpen, affDwell, affScrollPast, settleAfter); err != nil {
		return rep, err
	}
	half := float64(w.HalfLifeDays) * 86400
	// own posts teach nothing; a student who switched personalization off is not learned about
	const evFrom = ` from social_rec_events e join social_posts p on p.id = e.post_id join users u on u.id = e.user_id and u.social_personalize
		where p.user_id is distinct from e.user_id `
	if err := exec(&rep.TopicAff, `insert into social_user_topic_aff as a (user_id, topic_id, score, updated_at)
		select e.user_id, p.topic_id, greatest(-$3::real, least($3::real, sum(e.dt)::real)), $1`+evFrom+`
		group by 1, 2 having sum(e.dt) <> 0
		on conflict (user_id, topic_id) do update set
			score = greatest(-$3::real, least($3::real, (a.score * power(2, -extract(epoch from (excluded.updated_at - a.updated_at)) / $2::float8) + excluded.score)::real)),
			updated_at = excluded.updated_at`, until, half, affLimit); err != nil {
		return rep, err
	}
	if err := exec(&rep.AuthorAff, `insert into social_user_author_aff as a (user_id, target, score, updated_at)
		select e.user_id, case when p.kind = 'channel' then 'ch:' || p.channel_id else 'u:' || p.user_id end,
		       greatest(-$3::real, least($3::real, sum(e.da)::real)), $1`+evFrom+`
		group by 1, 2 having sum(e.da) <> 0
		on conflict (user_id, target) do update set
			score = greatest(-$3::real, least($3::real, (a.score * power(2, -extract(epoch from (excluded.updated_at - a.updated_at)) / $2::float8) + excluded.score)::real)),
			updated_at = excluded.updated_at`, until, half, affLimit); err != nil {
		return rep, err
	}

	// 3. aggregates of every post something happened to: one student counts once
	const touched = `with rec_touched as (
		select post_id from social_impressions where updated_at > $1
		union select post_id from social_feedback where created_at > $1
		union select post_id from social_rec_events) `
	if err := exec(&rep.Posts, touched+`insert into social_post_stats as s (post_id, viewers, engaged, scroll_past, hides, updated_at)
		select t.post_id,
		       count(distinct i.user_id), count(distinct i.user_id) filter (where i.engaged),
		       count(*) filter (where i.id is not null and not i.engaged and i.dwell_ms < 1000),
		       (select count(*) from social_feedback f where f.post_id = t.post_id and f.kind = 'not_interested'), $2
		  from rec_touched t join social_posts p on p.id = t.post_id left join social_impressions i on i.post_id = t.post_id
		 group by t.post_id
		on conflict (post_id) do update set viewers = excluded.viewers, engaged = excluded.engaged,
			scroll_past = excluded.scroll_past, hides = excluded.hides, updated_at = excluded.updated_at`, look, until); err != nil {
		return rep, err
	}
	// cohorts by the public profile fields only; a cohort below MinCohort viewers is not kept at all
	if err := exec(nil, touched+`delete from social_post_cohort_stats where post_id in (select post_id from rec_touched)`, look); err != nil {
		return rep, err
	}
	if err := exec(&rep.Cohorts, touched+`insert into social_post_cohort_stats (post_id, cohort, viewers, engaged)
		select i.post_id, c.cohort, count(distinct i.user_id), count(distinct i.user_id) filter (where i.engaged)
		  from social_impressions i
		  join rec_touched t on t.post_id = i.post_id
		  join users u on u.id = i.user_id,
		  lateral (select lower(btrim(u.university)) as uni, lower(btrim(u.faculty)) as fac) n,
		  lateral (values ('uni:' || n.uni, true),
		                  ('fac:' || n.uni || '/' || n.fac, coalesce(n.fac, '') <> ''),
		                  ('course:' || n.uni || '/' || u.course, u.course is not null)) as c(cohort, ok)
		 where coalesce(n.uni, '') <> '' and c.ok
		 group by 1, 2 having count(distinct i.user_id) >= $2`, look, MinCohort); err != nil {
		return rep, err
	}

	// 4. housekeeping: sessions nobody can page any more
	if err := exec(&rep.Sessions, `delete from social_feed_sessions where created_at < $1::timestamptz - $2::interval`, now, 2*sessionTTL); err != nil {
		return rep, err
	}
	if err := exec(nil, `delete from social_rec_events`); err != nil {
		return rep, err
	}
	return rep, exec(nil, `update social_rec_state set rolled_at = $1`, until)
}

// pruneRec is the daily retention: impressions older than 90 days.
func pruneRec(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `delete from social_impressions where seen_at < now() - $1::interval`, impressionKeep)
	return err
}

// rollupCron: GET /api/cron/social-rec with "Authorization: Bearer $CRON_SECRET", every 5 minutes
// (docker/systemd/studenthub-social-rec.timer). 404 while FEATURE_SOCIAL_REC is off.
func rollupCron(w http.ResponseWriter, r *http.Request) {
	if !recOn() {
		notFound(w, r)
		return
	}
	secret := config.Str("CRON_SECRET", "")
	tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if secret == "" || !ok || subtle.ConstantTimeCompare([]byte(tok), []byte(secret)) != 1 {
		httpx.Error(w, r, http.StatusUnauthorized, "unauthorized", httpx.MsgAuth)
		return
	}
	ctx := r.Context()
	var rep RollupReport
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if rep, err = Rollup(ctx, tx, time.Now()); err != nil {
			return err
		}
		return cronrun.SuccessTx(ctx, tx, "/api/cron/social-rec")
	})
	if respond(w, r, "rec rollup", err) {
		return
	}
	httpx.JSON(w, http.StatusOK, rep)
}
