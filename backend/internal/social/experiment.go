package social

import (
	"math"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// VariantStats is one arm of the reaction experiment, from the anonymous product events (analytics_events:
// social_* with a "variant" property; a "user" is a device id).
type VariantStats struct {
	Users           int     `json:"users"`
	Reactions       int     `json:"reactions"`
	Comments        int     `json:"comments"`
	Posts           int     `json:"posts"`
	ReactionsPerUsr float64 `json:"reactions_per_user"`
	CommentsPerUsr  float64 `json:"comments_per_user"`
	PostsPerUsr     float64 `json:"posts_per_user"`
	D1Eligible      int     `json:"d1_eligible"`
	D1Returned      int     `json:"d1_returned"`
	D1Rate          float64 `json:"d1_rate"`
	D7Eligible      int     `json:"d7_eligible"`
	D7Returned      int     `json:"d7_returned"`
	D7Rate          float64 `json:"d7_rate"`
	AvgDwellMs      float64 `json:"avg_dwell_ms"`
}

func ratio(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return math.Round(float64(a)/float64(b)*1000) / 1000
}

// experiment: GET /api/admin/social/experiment?days=30 → {mode, days, variants: {votes, likes}}. The cohort is
// the devices whose first social event falls in the window (Almaty days); D1 / D7 = came back to the feed exactly
// 1 / 7 days after that first day, among the devices old enough to have had the chance.
func experiment(w http.ResponseWriter, r *http.Request, _ *auth.User) {
	days := 30
	if s := r.URL.Query().Get("days"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > 365 {
			bad(w, r)
			return
		}
		days = n
	}
	ctx := r.Context()
	out := map[string]*VariantStats{VariantVotes: {}, VariantLikes: {}}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
with today as (select (now() at time zone 'Asia/Almaty')::date as d),
ev as (select anon_id, name, day, props->>'variant' as variant, props from analytics_events
        where name like 'social\_%' and props->>'variant' in ('votes', 'likes')),
cohort as (select variant, anon_id, min(day) as first_day from ev group by variant, anon_id
           having min(day) > (select d from today) - $1::int)
select c.variant,
  count(*),
  coalesce(sum((select count(*) from ev e where e.variant = c.variant and e.anon_id = c.anon_id and e.name = 'social_react')), 0),
  coalesce(sum((select count(*) from ev e where e.variant = c.variant and e.anon_id = c.anon_id and e.name = 'social_comment')), 0),
  coalesce(sum((select count(*) from ev e where e.variant = c.variant and e.anon_id = c.anon_id and e.name = 'social_post_create')), 0),
  count(*) filter (where c.first_day + 1 <= (select d from today)),
  count(*) filter (where exists (select 1 from ev e where e.variant = c.variant and e.anon_id = c.anon_id and e.day = c.first_day + 1)),
  count(*) filter (where c.first_day + 7 <= (select d from today)),
  count(*) filter (where exists (select 1 from ev e where e.variant = c.variant and e.anon_id = c.anon_id and e.day = c.first_day + 7)),
  coalesce((select avg((e.props->>'ms')::numeric) from ev e join cohort k on k.variant = e.variant and k.anon_id = e.anon_id
             where e.variant = c.variant and e.name = 'social_dwell' and e.props ? 'ms'), 0)::float8
from cohort c group by c.variant`, days)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v string
			var s VariantStats
			if err := rows.Scan(&v, &s.Users, &s.Reactions, &s.Comments, &s.Posts, &s.D1Eligible, &s.D1Returned, &s.D7Eligible, &s.D7Returned, &s.AvgDwellMs); err != nil {
				return err
			}
			s.ReactionsPerUsr, s.CommentsPerUsr, s.PostsPerUsr = ratio(s.Reactions, s.Users), ratio(s.Comments, s.Users), ratio(s.Posts, s.Users)
			s.D1Rate, s.D7Rate = ratio(s.D1Returned, s.D1Eligible), ratio(s.D7Returned, s.D7Eligible)
			s.AvgDwellMs = math.Round(s.AvgDwellMs)
			if out[v] != nil {
				*out[v] = s
			}
		}
		return rows.Err()
	})
	if respond(w, r, "experiment", err) {
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"mode": variantMode(), "days": days, "variants": out})
}
