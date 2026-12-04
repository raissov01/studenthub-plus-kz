package social

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/moderation"
)

// HideAfter is the report weight (one per student, two for a TL2 member) that hides an item until a moderator decides (SOCIAL_REPORTS_HIDE, 3).
func HideAfter() int { return max(config.Int("SOCIAL_REPORTS_HIDE", 3), 1) }

// tables maps a report / decision target to its table and the column of reports and reactions.
var tables = map[string][2]string{"post": {"social_posts", "post_id"}, "comment": {"social_comments", "comment_id"}}

type reportInput struct {
	Target string `json:"target"`
	ID     string `json:"id"`
	Reason string `json:"reason"`
	Note   string `json:"note"`
}

// report: POST /api/social/report → 204. One report per student and item. Only counted reports hide (the shared
// rule moderation.CountedReporter: an account at least 7 days old), each with its trust weight (TL2 = 2): their sum
// reaching SOCIAL_REPORTS_HIDE, or one counted report of an urgent reason (bullying, personal data, self-harm) from a
// reporter trusted with an instant hide (instantReporter: TL1 or more, and their last three decided reports were not
// all rejected), hides a student's item (status pending, hold_reason reports) until a moderator decides. Any other
// urgent report is an ordinary weighted report, and the item still comes first in the moderators' queue while it
// stays published. A channel post is never hidden: it is flagged for the queue (flagged_at). The reporter gets a
// receipt; the author of a hidden item too. Reports keep working while SOCIAL_WRITE_ENABLED is off.
func report(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var in reportInput
	if err := httpx.Decode(r, &in, 4<<10); err != nil {
		bad(w, r)
		return
	}
	t, ok := tables[in.Target]
	note, okNote := cleanText(in.Note, 0, 500)
	if !ok || !isReason(in.Reason) || !okNote {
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
	column := t[1]
	trust, err := trustOf(ctx, u)
	if respond(w, r, "trust", err) {
		return
	}
	weight := reportWeight(trust)
	var receipts []receipt
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		it, err := lockItem(ctx, tx, in.Target, in.ID)
		if err != nil {
			return err
		}
		if it.status == StatusRemoved {
			return pgx.ErrNoRows
		}
		if it.ownedBy(u.ID) {
			return refuse("own_item", http.StatusBadRequest)
		}
		instant, err := instantReporter(ctx, tx, u.ID, trust)
		if err != nil {
			return err
		}
		var reportID int64
		err = tx.QueryRow(ctx, `insert into social_reports (reporter_id, `+column+`, reason, note, weight, instant) values ($1, $2::uuid, $3, nullif($4, ''), $5, $6)
			on conflict (reporter_id, `+column+`) where `+column+` is not null do nothing returning id`, u.ID, in.ID, in.Reason, note, weight, instant).Scan(&reportID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // reported before: one report per student and item, one receipt
		}
		if err != nil {
			return err
		}
		receipts = append(receipts, reportReceipt(u.ID, it, "", fmt.Sprintf("social-report:%d", reportID)))
		if it.status != StatusPublished { // already waiting for a moderator
			return nil
		}
		hide, reason, err := countedHide(ctx, tx, column, in.ID)
		if err != nil || !hide {
			return err
		}
		if it.kind == "channel" { // an official channel's post is never hidden by reports: a moderator looks first
			_, err := tx.Exec(ctx, `update social_posts set flagged_at = coalesce(flagged_at, now()), mod_reason = $2 where id = $1::uuid`, in.ID, reason)
			return err
		}
		if _, err := tx.Exec(ctx, `update `+t[0]+` set status = 'pending', hold_reason = 'reports', mod_reason = $2 where id = $1::uuid`, in.ID, reason); err != nil {
			return err
		}
		if it.owner != nil {
			receipts = append(receipts, authorReceipt(it, true, reason, "social-hidden:"+in.ID))
		}
		return nil
	})
	if respond(w, r, "report", err) {
		return
	}
	sendReceipts(ctx, receipts)
	w.WriteHeader(http.StatusNoContent)
}

// rejectedStreak: a reporter whose last this many decided reports were all rejected loses the instant hide.
const rejectedStreak = 3

// instantReporter: may one urgent report of this student hide a student's item at once? Trust level 1 or more, and
// not a reporter whose last rejectedStreak decided reports were all rejected (the account-age rule of a counted
// reporter is applied by countedHide). Stored on the report (social_reports.instant).
func instantReporter(ctx context.Context, tx pgx.Tx, userID int64, t Trust) (bool, error) {
	if t.Level < TL1 {
		return false, nil
	}
	var streak bool
	err := tx.QueryRow(ctx, `select count(*) = $2 and bool_and(outcome = 'rejected') from (
			select outcome from social_reports where reporter_id = $1 and resolved_at is not null
			order by resolved_at desc, id desc limit $2) x`, userID, rejectedStreak).Scan(&streak)
	return !streak, err
}

// countedHide applies the hide rule to the open reports of an item: true once the counted weight reaches HideAfter,
// or one counted report of an urgent reason came from a reporter trusted with an instant hide (instant). reason is
// the category the author's receipt names: the urgent one when there is one, else the most reported.
func countedHide(ctx context.Context, tx pgx.Tx, column, id string) (bool, string, error) {
	var weight, urgentN int
	var reason string
	err := tx.QueryRow(ctx, `select coalesce(sum(r.weight), 0)::int,
			count(*) filter (where r.reason in `+urgentSQL+` and r.instant)::int,
			coalesce((select r2.reason from social_reports r2 where r2.`+column+` = $1::uuid and r2.resolved_at is null
				group by r2.reason order by (r2.reason in `+urgentSQL+`) desc, count(*) desc, r2.reason limit 1), 'other')
		from social_reports r join users u on u.id = r.reporter_id
		where r.`+column+` = $1::uuid and r.resolved_at is null and `+moderation.CountedReporter("u"), id).Scan(&weight, &urgentN, &reason)
	return err == nil && (weight >= HideAfter() || urgentN > 0), reason, err
}

// decision is a moderator's change of an item: what to tell whom once it committed.
type decision struct {
	it        item
	status    string
	reason    string
	reporters []int64
}

// receipts: the author of a removed item (the reason, the appeal) and every open reporter (the outcome).
func (d decision) receipts() []receipt {
	var out []receipt
	if d.status == StatusRemoved && d.it.owner != nil && d.it.kind == "student" {
		out = append(out, authorReceipt(d.it, false, d.reason, "social-removed:"+d.it.id))
	}
	for _, rep := range d.reporters {
		out = append(out, reportReceipt(rep, d.it, d.status, "social-report-done:"+d.it.id+":"+strconv.FormatInt(rep, 10)))
	}
	return out
}

// setStatus is a moderator's decision on a locked item: the new status, the flag cleared, the open reports closed
// (their reporters collected for the receipts), one audit_log row. reason is the category of a removal ("": the one
// the reports or the filter gave, else other); an admin's removal is marked so only an admin can undo it.
func setStatus(ctx context.Context, tx pgx.Tx, it item, status string, actor *auth.User, reason string) (decision, error) {
	t := tables[it.target]
	d := decision{it: it, status: status}
	if status == StatusRemoved {
		switch {
		case reason != "":
		case it.modReason != nil:
			reason = *it.modReason
		default:
			if err := tx.QueryRow(ctx, `select coalesce((select reason from social_reports where `+t[1]+` = $1::uuid and resolved_at is null
				group by reason order by count(*) desc, reason limit 1), 'other')`, it.id).Scan(&reason); err != nil {
				return d, err
			}
		}
		d.reason = reason
	}
	flag := ""
	if it.target == "post" {
		flag = ", flagged_at = null"
	}
	tag, err := tx.Exec(ctx, `update `+t[0]+` set status = $2::text, hold_reason = null`+flag+`,
		mod_reason = case when $2::text = 'removed' then $3::text end,
		removed_by_admin = ($2::text = 'removed' and $4::bool),
		removed_at = case when $2::text = 'removed' then now() end where id = $1::uuid`, it.id, status, reason, actor.Role == "admin")
	if err != nil {
		return d, err
	}
	if tag.RowsAffected() == 0 {
		return d, pgx.ErrNoRows
	}
	rows, err := tx.Query(ctx, `update social_reports set resolved_at = now(), notified_at = now(),
			outcome = case when $2::text = 'removed' then 'upheld' else 'rejected' end
		where `+t[1]+` = $1::uuid and resolved_at is null returning reporter_id`, it.id, status)
	if err != nil {
		return d, err
	}
	if d.reporters, err = pgx.CollectRows(rows, pgx.RowTo[int64]); err != nil {
		return d, err
	}
	action := "publish"
	if status == StatusRemoved {
		action = "remove"
	}
	_, err = tx.Exec(ctx, `insert into audit_log (actor_id, action, meta) values ($1, 'social_decision',
		jsonb_build_object('target', $2::text, 'id', $3::text, 'action', $4::text, 'reason', nullif($5::text, '')))`, actor.ID, it.target, it.id, action, reason)
	return d, err
}

// QueueItem is one held post or comment in the moderators' queue.
type QueueItem struct {
	Target     string  `json:"target"` // post | comment
	ID         string  `json:"id"`
	PostID     string  `json:"post_id"`
	Title      *string `json:"title"`
	Body       string  `json:"body"`
	Author     Author  `json:"author"`
	AuthorID   *int64  `json:"author_user_id"`
	HoldReason *string `json:"hold_reason"` // filter | reports | trust; null for a flagged channel post
	// Urgent: an open report of an urgent reason (bullying, personal data, self-harm); these come first
	Urgent bool `json:"urgent"`
	// Flagged: a reported item that is still published: a channel post (never hidden by reports) or a student's item
	// with an urgent report that did not hide it
	Flagged bool `json:"flagged"`
	// ModReason: the category of the hold (the filter's or the reports')
	ModReason *string        `json:"mod_reason"`
	Reports   int            `json:"reports"`
	Reasons   map[string]int `json:"reasons"`
	Notes     []string       `json:"notes"`
	CreatedAt string         `json:"created_at"`
	// the options of a held post's poll (they pass the text filter too); omitted when the post has none
	PollOptions []string `json:"poll_options,omitempty"`
}

// queue: GET /api/admin/social/queue → {items}: every pending post and comment, every flagged channel post and every
// published item with an open urgent report (one that did not hide it), urgent ones first, then oldest first, with
// its open reports.
func queue(w http.ResponseWriter, r *http.Request, _ *auth.User) {
	ctx := r.Context()
	items := []QueueItem{}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			select 'post', p.id::text, p.id::text, p.title, p.body, p.user_id, coalesce(u.name, c.name, ''), p.kind, p.hold_reason, p.created_at,
				exists (select 1 from social_reports r where r.post_id = p.id and r.resolved_at is null and r.reason in `+urgentSQL+`) as urgent,
				p.status = 'published', p.mod_reason
			  from social_posts p left join users u on u.id = p.user_id left join social_channels c on c.id = p.channel_id
			 where p.status = 'pending' or (p.status = 'published' and (p.flagged_at is not null
				or exists (select 1 from social_reports r where r.post_id = p.id and r.resolved_at is null and r.reason in `+urgentSQL+`)))
			union all
			select 'comment', k.id::text, k.post_id::text, null, k.body, k.user_id, coalesce(u.name, ''), 'student', k.hold_reason, k.created_at,
				exists (select 1 from social_reports r where r.comment_id = k.id and r.resolved_at is null and r.reason in `+urgentSQL+`),
				k.status = 'published', k.mod_reason
			  from social_comments k left join users u on u.id = k.user_id
			 where k.status = 'pending' or (k.status = 'published'
				and exists (select 1 from social_reports r where r.comment_id = k.id and r.resolved_at is null and r.reason in `+urgentSQL+`))
			 order by 11 desc, 10 limit 200`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var it QueueItem
			var name, kind string
			var at time.Time
			if err := rows.Scan(&it.Target, &it.ID, &it.PostID, &it.Title, &it.Body, &it.AuthorID, &name, &kind, &it.HoldReason, &at,
				&it.Urgent, &it.Flagged, &it.ModReason); err != nil {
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

// decide: POST /api/admin/social/{target}/{id}/decision {action: publish | remove, reason?} → {status}. Nobody
// decides on their own item (403 own_submission); what an admin removed only an admin publishes (403
// admin_decision). reason (a report category) is named in the author's receipt of a removal.
func decide(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var in struct {
		Action string `json:"action"`
		Reason string `json:"reason"`
	}
	target := r.PathValue("target")
	if err := httpx.Decode(r, &in, 1<<10); err != nil || tables[target][0] == "" || (in.Action != "publish" && in.Action != "remove") ||
		(in.Reason != "" && !isReason(in.Reason)) {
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
	var d decision
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		it, err := lockItem(ctx, tx, target, id)
		if err != nil {
			return err
		}
		if it.ownedBy(u.ID) {
			return refuse("own_submission", http.StatusForbidden)
		}
		if status == StatusPublished && it.removedByAdmin && it.status == StatusRemoved && u.Role != "admin" {
			return refuse("admin_decision", http.StatusForbidden)
		}
		// a deleted comment kept only as the «[deleted]» placeholder of its thread has no text to publish
		if target == "comment" && status == StatusPublished && it.body == Deleted {
			return refuse("deleted", http.StatusConflict)
		}
		d, err = setStatus(ctx, tx, it, status, u, in.Reason)
		return err
	})
	if respond(w, r, "decision", err) {
		return
	}
	sendReceipts(ctx, d.receipts())
	if target == "comment" && status == StatusPublished {
		afterPublish(ctx, id) // once per comment (notified_at): a comment held by reports and published again is quiet
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"status": status})
}
