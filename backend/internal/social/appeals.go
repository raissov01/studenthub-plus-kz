package social

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// Appeals («Қайта қарауды сұрау», docs/SOCIAL.md → «Модерация түбіртегі»): the author of an item a moderator
// removed, or that reports hid, asks once for a review with a note; an admin decides and the author hears back.

type appealInput struct {
	Target string `json:"target"`
	ID     string `json:"id"`
	Note   string `json:"note"`
}

// appeal: POST /api/social/appeal {target, id, note?} → 201 {appeal: "open"}. Only the author, only an item that a
// moderator removed or reports hid, once per item (409 appeal_exists). Works while SOCIAL_WRITE_ENABLED is off.
func appeal(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var in appealInput
	if err := httpx.Decode(r, &in, 4<<10); err != nil {
		bad(w, r)
		return
	}
	t, ok := tables[in.Target]
	if !ok {
		bad(w, r)
		return
	}
	note, okNote := cleanText(in.Note, 0, 500)
	if !okNote {
		fail(w, r, "bad_note", http.StatusBadRequest)
		return
	}
	in.ID = strings.ToLower(in.ID)
	if !reUUID.MatchString(in.ID) {
		notFound(w, r)
		return
	}
	ctx := r.Context()
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		it, err := lockItem(ctx, tx, in.Target, in.ID)
		if err != nil {
			return err
		}
		if !it.ownedBy(u.ID) {
			return pgx.ErrNoRows // someone else's item: not disclosed
		}
		byReports := it.status == StatusPending && it.holdReason != nil && *it.holdReason == "reports"
		if !(it.status == StatusRemoved && it.removedAt) && !byReports {
			return refuse("not_appealable", http.StatusConflict)
		}
		_, err = tx.Exec(ctx, `insert into social_appeals (user_id, `+t[1]+`, note) values ($1, $2::uuid, nullif($3, ''))`, u.ID, in.ID, note)
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "23505" {
			return refuse("appeal_exists", http.StatusConflict)
		}
		return err
	})
	if respond(w, r, "appeal", err) {
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"appeal": "open"})
}

// AppealItem is one open appeal in the admins' queue.
type AppealItem struct {
	ID         int64   `json:"id"`
	Target     string  `json:"target"`
	ItemID     string  `json:"item_id"`
	PostID     string  `json:"post_id"`
	Title      *string `json:"title"`
	Body       string  `json:"body"`
	Status     string  `json:"status"` // the item's: pending | removed
	ModReason  *string `json:"mod_reason"`
	ByAdmin    bool    `json:"removed_by_admin"`
	Note       *string `json:"note"`
	AuthorID   int64   `json:"author_user_id"`
	AuthorName string  `json:"author_name"`
	CreatedAt  string  `json:"created_at"`
}

// appeals: GET /api/admin/social/appeals → {items}: the open appeals, oldest first (admin only).
func appeals(w http.ResponseWriter, r *http.Request, _ *auth.User) {
	ctx := r.Context()
	items := []AppealItem{}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			select a.id, case when a.post_id is not null then 'post' else 'comment' end, coalesce(a.post_id, a.comment_id)::text,
				coalesce(p.id, k.post_id)::text, p.title, coalesce(p.body, k.body), coalesce(p.status, k.status),
				coalesce(p.mod_reason, k.mod_reason), coalesce(p.removed_by_admin, k.removed_by_admin), a.note, a.user_id,
				coalesce(u.name, ''), a.created_at
			  from social_appeals a
			  left join social_posts p on p.id = a.post_id
			  left join social_comments k on k.id = a.comment_id
			  join users u on u.id = a.user_id
			 where a.status = 'open'
			 order by a.created_at, a.id limit 200`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var it AppealItem
			var at time.Time
			if err := rows.Scan(&it.ID, &it.Target, &it.ItemID, &it.PostID, &it.Title, &it.Body, &it.Status, &it.ModReason, &it.ByAdmin,
				&it.Note, &it.AuthorID, &it.AuthorName, &at); err != nil {
				return err
			}
			it.CreatedAt = at.UTC().Format(time.RFC3339)
			items = append(items, it)
		}
		return rows.Err()
	})
	if respond(w, r, "appeals", err) {
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

// decideAppeal: POST /api/admin/social/appeals/{id}/decision {action: reverse | uphold} → {status}. reverse publishes
// the item; uphold removes a held item (a removed one stays removed) and marks the removal as the admin's. Not on
// the admin's own item (403 own_submission). The author is told either way; audit_log action social_appeal.
func decideAppeal(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var in struct {
		Action string `json:"action"`
	}
	if err := httpx.Decode(r, &in, 1<<10); err != nil || (in.Action != "reverse" && in.Action != "uphold") {
		bad(w, r)
		return
	}
	appealID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || appealID <= 0 {
		notFound(w, r)
		return
	}
	ctx := r.Context()
	var rcs []receipt
	pubComment := ""
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		var target, id string
		if err := tx.QueryRow(ctx, `select case when post_id is not null then 'post' else 'comment' end, coalesce(post_id, comment_id)::text
			from social_appeals where id = $1 and status = 'open'`, appealID).Scan(&target, &id); err != nil {
			return err
		}
		it, err := lockItem(ctx, tx, target, id)
		if err != nil {
			return err
		}
		if it.ownedBy(u.ID) {
			return refuse("own_submission", http.StatusForbidden)
		}
		// the appeal row under its own lock: two admins deciding at once decide once
		tag, err := tx.Exec(ctx, `update social_appeals set status = $2, decided_by = $3, decided_at = now() where id = $1 and status = 'open'`,
			appealID, map[bool]string{true: "reversed", false: "upheld"}[in.Action == "reverse"], u.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		reason := ""
		if it.modReason != nil {
			reason = *it.modReason
		}
		switch {
		case in.Action == "reverse":
			if target == "comment" && it.body == Deleted {
				return refuse("deleted", http.StatusConflict)
			}
			d, err := setStatus(ctx, tx, it, StatusPublished, u, "")
			if err != nil {
				return err
			}
			// the reports that led to the removal were wrong after all (instantReporter counts them as rejected)
			if _, err := tx.Exec(ctx, `update social_reports set outcome = 'rejected' where `+tables[target][1]+` = $1::uuid and outcome = 'upheld'`, id); err != nil {
				return err
			}
			rcs = append(rcs, d.receipts()...)
			if target == "comment" {
				pubComment = id
			}
		case it.status != StatusRemoved:
			d, err := setStatus(ctx, tx, it, StatusRemoved, u, "")
			if err != nil {
				return err
			}
			reason = d.reason
			for _, rep := range d.reporters { // the author hears the appeal's answer below, not a second removal notice
				rcs = append(rcs, reportReceipt(rep, it, StatusRemoved, "social-report-done:"+it.id+":"+strconv.FormatInt(rep, 10)))
			}
		default:
			if _, err := tx.Exec(ctx, `update `+tables[target][0]+` set removed_by_admin = true where id = $1::uuid`, id); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `insert into audit_log (actor_id, action, meta) values ($1, 'social_appeal',
			jsonb_build_object('appeal', $2::bigint, 'target', $3::text, 'id', $4::text, 'action', $5::text))`, u.ID, appealID, target, id, in.Action); err != nil {
			return err
		}
		rcs = append(rcs, appealReceipt(it, in.Action == "reverse", reason, appealID))
		return nil
	})
	if respond(w, r, "appeal decision", err) {
		return
	}
	sendReceipts(ctx, rcs)
	if pubComment != "" {
		afterPublish(ctx, pubComment) // once per comment (notified_at)
	}
	status := map[bool]string{true: "reversed", false: "upheld"}[in.Action == "reverse"]
	httpx.JSON(w, http.StatusOK, map[string]any{"status": status})
}
