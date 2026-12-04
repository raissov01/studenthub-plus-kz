package social

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/ratelimit"
)

// Trust levels (Discourse style, anti-spam). The level is never stored: it is computed from the account and its
// published activity on every request that needs it (docs/SOCIAL.md).
//
//	TL0 new     account younger than 3 days, or no published activity yet, or a moderator removed something in the
//	            last 7 days: 1 post and 10 comments a day, no links, no images, the first 2 posts wait for a moderator
//	TL1 basic   3 days and (3 published comments or 1 published post), or a student the university confirmed
//	TL2 member  14 days, 20 published posts and comments, 10 positive reactions received, nothing removed in 30 days
//
// Admins and moderators are not limited by it.
const (
	TL0, TL1, TL2 = 0, 1, 2

	tl1Age, tl1Comments, tl1Posts = 3 * 24 * time.Hour, 3, 1
	tl2Age, tl2Activity, tl2React = 14 * 24 * time.Hour, 20, 10
	demoteFor                     = 7 * 24 * time.Hour  // a removal by a moderator: TL0 for this long
	tl2Clean                      = 30 * 24 * time.Hour // …and no TL2 for this long
	pendingPosts                  = 2                   // a TL0 author's first posts go to the queue
)

// trustFacts are the numbers the level is computed from (one SQL query).
type trustFacts struct {
	Age        time.Duration
	Verified   bool
	Comments   int            // published
	Posts      int            // published
	AllPosts   int            // in any status
	Reactions  int            // positive reactions (▲ or ♥) other students put on the student's posts and comments
	RemovedAgo *time.Duration // since the latest moderator removal; nil when never
}

// Trust is the computed level of a student.
type Trust struct {
	Level   int
	Staff   bool
	Demoted bool       // a moderator's removal within 7 days holds the level at 0
	Until   *time.Time // the end of that demotion
	Facts   trustFacts
	Pending bool // the next post waits for a moderator
}

// computeTrust is the pure rule set; staff is an admin or moderator.
func computeTrust(f trustFacts, staff bool) Trust {
	t := Trust{Facts: f, Staff: staff}
	if staff {
		t.Level = TL2
		return t
	}
	if f.RemovedAgo != nil && *f.RemovedAgo < demoteFor {
		t.Demoted = true
		until := time.Now().Add(demoteFor - *f.RemovedAgo)
		t.Until = &until
	} else {
		if f.Verified || (f.Age >= tl1Age && (f.Comments >= tl1Comments || f.Posts >= tl1Posts)) {
			t.Level = TL1
		}
		if f.Age >= tl2Age && f.Comments+f.Posts >= tl2Activity && f.Reactions >= tl2React && (f.RemovedAgo == nil || *f.RemovedAgo >= tl2Clean) {
			t.Level = TL2
		}
	}
	t.Pending = t.Level == TL0 && (t.Demoted || f.AllPosts < pendingPosts)
	return t
}

// Limits are what a level may do.
type Limits struct {
	PostsPerDay    int  `json:"posts_per_day"`
	CommentsPerDay int  `json:"comments_per_day"`
	PostsLeft      int  `json:"posts_left"`
	CommentsLeft   int  `json:"comments_left"`
	Links          bool `json:"links"`
	Images         bool `json:"images"`
}

// limitsOf is the daily budget of a level. TL1 (and staff) keep the existing SOCIAL_POSTS_PER_DAY /
// SOCIAL_COMMENTS_PER_DAY; the others have their own variables.
func limitsOf(t Trust) Limits {
	l := Limits{Links: true, Images: true,
		PostsPerDay:    config.Int("SOCIAL_POSTS_PER_DAY", 5),
		CommentsPerDay: config.Int("SOCIAL_COMMENTS_PER_DAY", 60)}
	switch {
	case t.Staff:
	case t.Level == TL0:
		l.PostsPerDay, l.CommentsPerDay = config.Int("SOCIAL_POSTS_PER_DAY_TL0", 1), config.Int("SOCIAL_COMMENTS_PER_DAY_TL0", 10)
		l.Links, l.Images = false, false
	case t.Level == TL2:
		l.PostsPerDay, l.CommentsPerDay = config.Int("SOCIAL_POSTS_PER_DAY_TL2", 10), config.Int("SOCIAL_COMMENTS_PER_DAY_TL2", 120)
	}
	return l
}

// reportWeight is what the student's report counts for toward the auto-hide: a TL2 member's counts 2.
func reportWeight(t Trust) int {
	if t.Level >= TL2 {
		return 2
	}
	return 1
}

// trustSQL: a merged duplicate (dup_of) is never counted as activity: only channel posts are merged today, and the
// guard keeps one opportunity from counting twice should student posts ever be merged. Reactions received are two
// counts that each start from the student's own rows (social_posts_user / social_comments_user) and read the
// reactions through social_reactions_post / social_reactions_comment: never a scan of every reaction.
const trustSQL = `
select extract(epoch from now() - u.created_at)::float8,
       u.university_verified_at is not null,
       (select count(*) from social_comments where user_id = u.id and status = 'published'),
       (select count(*) from social_posts where user_id = u.id and kind = 'student' and status = 'published' and dup_of is null),
       (select count(*) from social_posts where user_id = u.id and kind = 'student'),
       (select count(*) from social_posts p join social_reactions r on r.post_id = p.id
         where p.user_id = u.id and r.user_id <> u.id and (r.kind = 'like' or (r.kind = 'vote' and r.value = 1)))
       + (select count(*) from social_comments c join social_reactions r on r.comment_id = c.id
         where c.user_id = u.id and r.user_id <> u.id and (r.kind = 'like' or (r.kind = 'vote' and r.value = 1))),
       (select extract(epoch from now() - max(t)) from (
          select max(removed_at) t from social_posts where user_id = u.id
          union all select max(removed_at) from social_comments where user_id = u.id) x)::float8
  from users u where u.id = $1`

// trustOf computes the level of user u. One query; the callers hold the result for the rest of the request.
func trustOf(ctx context.Context, u *auth.User) (Trust, error) {
	if isMod(u) {
		return computeTrust(trustFacts{}, true), nil
	}
	var f trustFacts
	var age float64
	var removed *float64
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, trustSQL, u.ID).Scan(&age, &f.Verified, &f.Comments, &f.Posts, &f.AllPosts, &f.Reactions, &removed)
	})
	if err != nil {
		return Trust{}, err
	}
	f.Age = time.Duration(age * float64(time.Second))
	if removed != nil {
		d := time.Duration(*removed * float64(time.Second))
		f.RemovedAgo = &d
	}
	return computeTrust(f, false), nil
}

// linkRe finds what makes a post look like an advertisement: a URL, www., a Telegram link or a bare domain.
var linkRe = regexp.MustCompile(`(?i)(https?://|www\.|\bt\.me/|\b[a-z0-9][a-z0-9-]*\.(com|ru|kz|org|net|io|me|info|xyz|ly|co|by|ua|su|app|dev|biz|site|online|link|top|club|shop|store|tk|cc)\b)`)

// hasLink reports a link in any of the texts.
func hasLink(texts ...string) bool {
	for _, s := range texts {
		if linkRe.MatchString(s) {
			return true
		}
	}
	return false
}

// lockedCode is the refusal for a link or an image a TL0 account may not post yet.
func lockedCode(t Trust) string {
	if t.Demoted {
		return "trust_demoted"
	}
	return "trust_locked"
}

// left is how many actions of a kind remain today (never negative).
func left(ctx context.Context, what string, userID int64, limit int) int {
	used := ratelimit.Used(ctx, "soc:"+what+":u:"+strconv.FormatInt(userID, 10), 24*time.Hour)
	return max(limit-used, 0)
}

// hint: what the student is missing for the next level, as numbers the client words in its own language.
type hint struct {
	Level     int `json:"level"`
	DaysLeft  int `json:"days_left"`
	Comments  int `json:"comments_left"`   // published comments still needed (TL1: or one published post)
	Activity  int `json:"activity_left"`   // published posts and comments still needed (TL2)
	Reactions int `json:"reactions_left"`  // positive reactions still needed (TL2)
	Cleanly   int `json:"clean_days_left"` // days until a removal stops counting (TL2)
}

func daysUp(d time.Duration) int {
	if d <= 0 {
		return 0
	}
	return int((d + 24*time.Hour - 1) / (24 * time.Hour))
}

// nextHint is nil for TL2 and for staff; during a demotion it points back to TL1.
func nextHint(t Trust) *hint {
	f := t.Facts
	switch {
	case t.Staff || (t.Level == TL2):
		return nil
	case t.Level == TL0:
		h := &hint{Level: TL1, DaysLeft: daysUp(tl1Age - f.Age)}
		if f.Verified {
			h.DaysLeft = 0
		}
		if f.Posts < tl1Posts {
			h.Comments = max(tl1Comments-f.Comments, 0)
		}
		if t.Demoted {
			h.DaysLeft = max(h.DaysLeft, daysUp(demoteFor-*f.RemovedAgo))
		}
		return h
	}
	h := &hint{Level: TL2, DaysLeft: daysUp(tl2Age - f.Age), Activity: max(tl2Activity-f.Comments-f.Posts, 0), Reactions: max(tl2React-f.Reactions, 0)}
	if f.RemovedAgo != nil {
		h.Cleanly = daysUp(tl2Clean - *f.RemovedAgo)
	}
	return h
}

// myTrust: GET /api/social/me → {trust_level, limits, next_level_hint, demoted_until, first_posts_held}.
func myTrust(w http.ResponseWriter, r *http.Request, u *auth.User) {
	if u == nil {
		httpx.Error(w, r, http.StatusUnauthorized, "unauthorized", httpx.MsgAuth)
		return
	}
	ctx := r.Context()
	t, err := trustOf(ctx, u)
	if respond(w, r, "trust", err) {
		return
	}
	l := limitsOf(t)
	l.PostsLeft, l.CommentsLeft = left(ctx, "post", u.ID, l.PostsPerDay), left(ctx, "comment", u.ID, l.CommentsPerDay)
	out := map[string]any{"trust_level": t.Level, "limits": l, "next_level_hint": nextHint(t), "demoted_until": nil, "posts_held": t.Pending}
	if t.Until != nil {
		out["demoted_until"] = t.Until.UTC().Format(time.RFC3339)
	}
	httpx.JSON(w, http.StatusOK, out)
}
