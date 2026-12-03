package social

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// HideAfter is the report weight (one per student, two for a TL2 member) that hides an item until a moderator decides (SOCIAL_REPORTS_HIDE, 3).
func HideAfter() int { return max(config.Int("SOCIAL_REPORTS_HIDE", 3), 1) }

var reasons = map[string]bool{"spam": true, "abuse": true, "wrong": true, "other": true}

// tables maps a report / decision target to its table and the column of reports and reactions.
var tables = map[string][2]string{"post": {"social_posts", "post_id"}, "comment": {"social_comments", "comment_id"}}

type reportInput struct {
	Target string `json:"target"`
	ID     string `json:"id"`
	Reason string `json:"reason"`
	Note   string `json:"note"`
}

// report: POST /api/social/report → 204. One report per student and item; the third distinct open report hides
// the item (status pending, hold_reason reports) until a moderator's decision.
func report(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var in reportInput
	if err := httpx.Decode(r, &in, 4<<10); err != nil {
		bad(w, r)
		return
	}
	t, ok := tables[in.Target]
	note, okNote := cleanText(in.Note, 0, 500)
	if !ok || !reasons[in.Reason] || !okNote {
		bad(w, r)
		return
	}
	in.ID = strings.ToLower(in.ID)
	if !reUUID.MatchString(in.ID) {
		notFound(w, r)
		return
	}
	ctx := r.Context()
	if !dailyAllowed(ctx, "report", u.ID, config.Int("SOCIAL_REPORTS_PER_DAY", 20)) {
		fail(w, r, "daily_limit", http.StatusTooManyRequests)
		return
	}
	table, column := t[0], t[1]
	trust, err := trustOf(ctx, u)
	if respond(w, r, "trust", err) {
		return
	}
	weight := reportWeight(trust)
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		var owner *int64
		var status string
		if err := tx.QueryRow(ctx, `select user_id, status from `+table+` where id = $1::uuid for update`, in.ID).Scan(&owner, &status); err != nil {
			return err
		}
		if status == StatusRemoved {
			return pgx.ErrNoRows
		}
		if owner != nil && *owner == u.ID {
			return refuse("own_item", http.StatusBadRequest)
		}
		if status != StatusPublished { // already waiting for a moderator
			return nil
		}
		if _, err := tx.Exec(ctx, `insert into social_reports (reporter_id, `+column+`, reason, note, weight) values ($1, $2::uuid, $3, nullif($4, ''), $5)
			on conflict (reporter_id, `+column+`) where `+column+` is not null do nothing`, u.ID, in.ID, in.Reason, note, weight); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `select coalesce(sum(weight), 0)::int from social_reports where `+column+` = $1::uuid and resolved_at is null`, in.ID).Scan(&n); err != nil {
			return err
		}
		if n >= HideAfter() {
			_, err := tx.Exec(ctx, `update `+table+` set status = 'pending', hold_reason = 'reports' where id = $1::uuid`, in.ID)
			return err
		}
		return nil
	})
	if respond(w, r, "report", err) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setStatus is a moderator's decision: the new status, the open reports closed, one audit_log row.
func setStatus(ctx context.Context, tx pgx.Tx, target, id, status string, actor int64) error {
	t := tables[target]
	tag, err := tx.Exec(ctx, `update `+t[0]+` set status = $2::text, hold_reason = null,
		removed_at = case when $2::text = 'removed' then now() end where id = $1::uuid`, id, status)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	if _, err := tx.Exec(ctx, `update social_reports set resolved_at = now() where `+t[1]+` = $1::uuid and resolved_at is null`, id); err != nil {
		return err
	}
	action := "publish"
	if status == StatusRemoved {
		action = "remove"
	}
	_, err = tx.Exec(ctx, `insert into audit_log (actor_id, action, meta) values ($1, 'social_decision',
		jsonb_build_object('target', $2::text, 'id', $3::text, 'action', $4::text))`, actor, target, id, action)
	return err
}

// QueueItem is one held post or comment in the moderators' queue.
type QueueItem struct {
	Target     string         `json:"target"` // post | comment
	ID         string         `json:"id"`
	PostID     string         `json:"post_id"`
	Title      *string        `json:"title"`
	Body       string         `json:"body"`
	Author     Author         `json:"author"`
	AuthorID   *int64         `json:"author_user_id"`
	HoldReason *string        `json:"hold_reason"` // filter | reports
	Reports    int            `json:"reports"`
	Reasons    map[string]int `json:"reasons"`
	Notes      []string       `json:"notes"`
	CreatedAt  string         `json:"created_at"`
	// the options of a held post's poll (they pass the text filter too); omitted when the post has none
	PollOptions []string `json:"poll_options,omitempty"`
}

// queue: GET /api/admin/social/queue → {items}: every pending post and comment, oldest first, with its open reports.
func queue(w http.ResponseWriter, r *http.Request, _ *auth.User) {
	ctx := r.Context()
	items := []QueueItem{}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			select 'post', p.id::text, p.id::text, p.title, p.body, p.user_id, coalesce(u.name, c.name, ''), p.kind, p.hold_reason, p.created_at
			  from social_posts p left join users u on u.id = p.user_id left join social_channels c on c.id = p.channel_id
			 where p.status = 'pending'
			union all
			select 'comment', k.id::text, k.post_id::text, null, k.body, k.user_id, coalesce(u.name, ''), 'student', k.hold_reason, k.created_at
			  from social_comments k left join users u on u.id = k.user_id
			 where k.status = 'pending'
			 order by 10 limit 200`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var it QueueItem
			var name, kind string
			var at time.Time
			if err := rows.Scan(&it.Target, &it.ID, &it.PostID, &it.Title, &it.Body, &it.AuthorID, &name, &kind, &it.HoldReason, &at); err != nil {
				rows.Close()
				return err
			}
			it.CreatedAt = at.UTC().Format(time.RFC3339)
			it.Author = Author{Type: "user", Name: name}
			if kind == "channel" {
				it.Author = Author{Type: "channel", Name: name, Verified: true}
			} else if name == "" {
				it.Author.Name = UserName
			}
			it.Reasons, it.Notes = map[string]int{}, []string{}
			items = append(items, it)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for i := range items {
			it := &items[i]
			rr, err := tx.Query(ctx, `select reason, coalesce(note, '') from social_reports
				where `+tables[it.Target][1]+` = $1::uuid and resolved_at is null order by id`, it.ID)
			if err != nil {
				return err
			}
			for rr.Next() {
				var reason, note string
				if err := rr.Scan(&reason, &note); err != nil {
					rr.Close()
					return err
				}
				it.Reports++
				it.Reasons[reason]++
				if note != "" {
					it.Notes = append(it.Notes, note)
				}
			}
			rr.Close()
			if err := rr.Err(); err != nil {
				return err
			}
			if it.Target == "post" {
				po, err := tx.Query(ctx, `select text from social_poll_options where post_id = $1::uuid order by position`, it.ID)
				if err != nil {
					return err
				}
				if it.PollOptions, err = pgx.CollectRows(po, pgx.RowTo[string]); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if respond(w, r, "queue", err) {
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

// decide: POST /api/admin/social/{target}/{id}/decision {action: publish | remove} → {status}.
func decide(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var in struct {
		Action string `json:"action"`
	}
	target := r.PathValue("target")
	if err := httpx.Decode(r, &in, 1<<10); err != nil || tables[target][0] == "" || (in.Action != "publish" && in.Action != "remove") {
		bad(w, r)
		return
	}
	id, ok := pathUUID(r, "id")
	if !ok {
		notFound(w, r)
		return
	}
	status := StatusPublished
	if in.Action == "remove" {
		status = StatusRemoved
	}
	ctx := r.Context()
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		if target == "comment" && status == StatusPublished {
			// a deleted comment kept only as the «[deleted]» placeholder of its thread has no text to publish
			var body string
			if err := tx.QueryRow(ctx, `select body from social_comments where id = $1::uuid for update`, id).Scan(&body); err != nil {
				return err
			}
			if body == Deleted {
				return refuse("deleted", http.StatusConflict)
			}
		}
		return setStatus(ctx, tx, target, id, status, u.ID)
	})
	if respond(w, r, "decision", err) {
		return
	}
	if target == "comment" && status == StatusPublished {
		afterPublish(ctx, id) // once per comment (notified_at): a comment held by reports and published again is quiet
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"status": status})
}
