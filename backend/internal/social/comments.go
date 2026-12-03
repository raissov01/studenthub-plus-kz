package social

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// MaxDepth is the deepest level of a comment thread (0 = a comment on the post).
const MaxDepth = 3

const commentMax = 2000

type CommentCounts struct {
	Up    int `json:"up"`
	Down  int `json:"down"`
	Likes int `json:"likes"`
}

type CommentMy struct {
	Vote     int  `json:"vote"`
	Liked    bool `json:"liked"`
	IsAuthor bool `json:"is_author"`
}

type Comment struct {
	ID        string        `json:"id"`
	PostID    string        `json:"post_id"`
	ParentID  *string       `json:"parent_id"`
	Depth     int           `json:"depth"`
	Author    Author        `json:"author"`
	Body      string        `json:"body"`
	CreatedAt string        `json:"created_at"`
	Counts    CommentCounts `json:"counts"`
	My        CommentMy     `json:"my"`
	Status    string        `json:"status"`
	// the viewer muted this student: the client collapses the comment («Жасырылған пайдаланушы»), the text is kept
	Muted bool `json:"muted"`
	// Moderation: only for the author of a held or removed comment (why, and the appeal; safety.go)
	Moderation *Moderation `json:"moderation,omitempty"`
}

// commentColumns: $1 is the viewer (0 = visitor).
var commentColumns = `c.id::text, c.post_id::text, c.parent_id::text, c.depth, c.user_id, c.body, c.created_at, c.status,
	c.up, c.down, c.likes, u.name, coalesce(u.university_verified_at is not null, false),
	coalesce((select r.value from social_reactions r where r.comment_id = c.id and r.user_id = $1 and r.kind = 'vote'), 0),
	exists (select 1 from social_reactions r where r.comment_id = c.id and r.user_id = $1 and r.kind = 'like'),
	exists (select 1 from social_mutes m where m.user_id = $1 and m.muted_user_id = c.user_id), ` + moderationColumns("c", "comment_id")

// scanComment builds the comment as the viewer may see it: the text and the author of a comment that is not
// published are shown only to its author (a moderator's removal too, with the reason and the appeal) and the
// moderators; everyone else gets the «[deleted]» placeholder that keeps the thread's shape. Authors are shown as
// studentAuthor: a short name to signed-in readers, «Студент» to a visitor.
func scanComment(row pgx.Row, viewer int64, mod bool) (Comment, error) {
	var c Comment
	var owner *int64
	var name, hold, modReason, appealStatus *string
	var verified, removedByMod bool
	var at time.Time
	if err := row.Scan(&c.ID, &c.PostID, &c.ParentID, &c.Depth, &owner, &c.Body, &at, &c.Status,
		&c.Counts.Up, &c.Counts.Down, &c.Counts.Likes, &name, &verified, &c.My.Vote, &c.My.Liked, &c.Muted,
		&hold, &modReason, &removedByMod, &appealStatus); err != nil {
		return c, err
	}
	c.CreatedAt = at.UTC().Format(time.RFC3339)
	c.My.IsAuthor = viewer != 0 && owner != nil && *owner == viewer
	c.Author = studentAuthor(deref(name), verified, viewer)
	ownRemoval := c.Status == StatusRemoved && removedByMod && c.My.IsAuthor && c.Body != Deleted
	if c.My.IsAuthor {
		c.Moderation = moderationOf(c.Status, hold, modReason, appealStatus, removedByMod && c.Body != Deleted)
	}
	hidden := (c.Status == StatusRemoved && !ownRemoval) || (c.Status == StatusPending && !c.My.IsAuthor && !mod)
	if owner == nil || hidden {
		c.Author = Author{Type: "user", Name: Deleted}
	}
	if hidden {
		c.Body = Deleted
	}
	c.Muted = c.Muted && !hidden && owner != nil
	return c, nil
}

func loadComment(ctx context.Context, tx pgx.Tx, id string, viewer int64) (Comment, error) {
	return scanComment(tx.QueryRow(ctx, `select `+commentColumns+` from social_comments c left join users u on u.id = c.user_id
		where c.id = $2::uuid`, viewer, id), viewer, false)
}

// wilsonOrder ranks comments by the lower bound of the Wilson score interval (95%, z = 1.96) of the share of
// positive reactions, as Reddit's «Best» does: an ▲/♥ counts as positive, a ▼ as negative. Unlike raw up - down it
// does not let an early comment with 1 like outrank one with 40 up and 10 down. Ties: more reactions, then older.
const wilsonOrder = `(case when (c.up + c.down + c.likes) = 0 then 0 else
		(((c.up + c.likes) + 1.9208) / (c.up + c.down + c.likes)::float8
		 - 1.96 * sqrt(((c.up + c.likes) * c.down)::float8 / (c.up + c.down + c.likes) + 0.9604) / (c.up + c.down + c.likes))
		/ (1 + 3.8416 / (c.up + c.down + c.likes)) end) desc, (c.up + c.down + c.likes) desc, c.created_at, c.id`

// listComments: GET /api/social/posts/{id}/comments?sort=top|new — a flat list; the client builds the tree. A
// comment that is not published is listed only for its author or when it has replies (as a placeholder).
func listComments(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := pathUUID(r, "id")
	if !ok {
		notFound(w, r)
		return
	}
	order := wilsonOrder
	switch r.URL.Query().Get("sort") {
	case "", "top", "best":
	case "new":
		order = "c.created_at desc, c.id"
	default:
		bad(w, r)
		return
	}
	ctx := r.Context()
	viewer := userID(u)
	comments := []Comment{}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		p, err := loadPost(ctx, tx, id, viewer)
		if err != nil {
			return err
		}
		if !visible(p, u) {
			return pgx.ErrNoRows
		}
		rows, err := tx.Query(ctx, `select `+commentColumns+` from social_comments c left join users u on u.id = c.user_id
			where c.post_id = $2::uuid and (c.status = 'published'
				or (c.status = 'pending' and c.user_id = $1 and $1 <> 0)
				or (c.status = 'removed' and c.removed_at is not null and c.user_id = $1 and $1 <> 0)
				or exists (select 1 from social_comments k where k.parent_id = c.id))
			order by `+order+` limit 1000`, viewer, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			c, err := scanComment(rows, viewer, false)
			if err != nil {
				return err
			}
			comments = append(comments, c)
		}
		return rows.Err()
	})
	if respond(w, r, "comments", err) {
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"comments": comments, "reaction_variant": variant(w, r, u)})
}

type commentInput struct {
	Body     string `json:"body"`
	ParentID string `json:"parent_id"`
}

// createComment: POST /api/social/posts/{id}/comments. A reply to a comment at the deepest level becomes its
// sibling (attached to the same parent), so depth never exceeds MaxDepth.
func createComment(w http.ResponseWriter, r *http.Request, u *auth.User) {
	postID, ok := pathUUID(r, "id")
	var in commentInput
	if err := httpx.Decode(r, &in, 16<<10); err != nil {
		bad(w, r)
		return
	}
	if !ok {
		notFound(w, r)
		return
	}
	if u.NeedsConsent() {
		fail(w, r, "consent_required", http.StatusForbidden)
		return
	}
	body, okBody := cleanText(in.Body, 1, commentMax)
	if !okBody {
		fail(w, r, "bad_text", http.StatusBadRequest)
		return
	}
	in.ParentID = strings.ToLower(in.ParentID)
	if in.ParentID != "" && !reUUID.MatchString(in.ParentID) {
		bad(w, r)
		return
	}
	ctx := r.Context()
	trust, err := trustOf(ctx, u)
	if respond(w, r, "trust", err) {
		return
	}
	lim := limitsOf(trust)
	if !lim.Links && hasLink(body) {
		fail(w, r, lockedCode(trust), http.StatusForbidden)
		return
	}
	status := StatusPublished
	hold, modReason := holdFor(body)
	if hold != "" {
		status = StatusPending
	}
	// existence first, so a wrong id does not spend the daily budget (the transaction below checks again, under a
	// lock; the budget is counted outside it, so a request never holds one pooled connection while waiting for another)
	var exists bool
	if err := db.QueryRow(ctx, `select exists (select 1 from social_posts where id = $1::uuid and status = 'published')`, postID).Scan(&exists); err != nil {
		respond(w, r, "comment target", err)
		return
	}
	if !exists {
		notFound(w, r)
		return
	}
	if !dailyAllowed(ctx, "comment", u.ID, lim.CommentsPerDay) {
		fail(w, r, "daily_limit", http.StatusTooManyRequests)
		return
	}
	var c Comment
	// One transaction: the post row is locked, so its status cannot change between the check and the insert and
	// the comment counter (trigger) sees every earlier comment.
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		var parent *string
		depth := 0
		var postStatus string
		if err := tx.QueryRow(ctx, `select status from social_posts where id = $1::uuid for update`, postID).Scan(&postStatus); err != nil {
			return err
		}
		if postStatus != StatusPublished {
			return pgx.ErrNoRows
		}
		if in.ParentID != "" {
			var pDepth int
			var pParent *string
			var pStatus string
			err := tx.QueryRow(ctx, `select depth, parent_id::text, status from social_comments where id = $1::uuid and post_id = $2::uuid`,
				in.ParentID, postID).Scan(&pDepth, &pParent, &pStatus)
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && pStatus != StatusPublished) {
				return pgx.ErrNoRows
			}
			if err != nil {
				return err
			}
			if pDepth >= MaxDepth {
				parent, depth = pParent, MaxDepth
			} else {
				parent, depth = &in.ParentID, pDepth+1
			}
		}
		var id string
		if err := tx.QueryRow(ctx, `insert into social_comments (post_id, parent_id, user_id, depth, body, status, hold_reason, mod_reason)
			values ($1::uuid, $2::uuid, $3, $4, $5, $6, nullif($7, ''), nullif($8, '')) returning id::text`,
			postID, parent, u.ID, depth, body, status, hold, modReason).Scan(&id); err != nil {
			return err
		}
		var err error
		c, err = loadComment(ctx, tx, id, u.ID)
		return err
	})
	if respond(w, r, "create comment", err) {
		return
	}
	if c.Status == StatusPublished {
		afterPublish(ctx, c.ID) // committed; a held comment notifies when a moderator publishes it
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"comment": c})
}

// removeComment deletes a comment, or keeps it as «[deleted]» when it has replies.
func removeComment(ctx context.Context, tx pgx.Tx, id string) error {
	var replies bool
	if err := tx.QueryRow(ctx, `select exists (select 1 from social_comments where parent_id = $1::uuid)`, id).Scan(&replies); err != nil {
		return err
	}
	if replies {
		_, err := tx.Exec(ctx, `update social_comments set body = $2, status = 'removed', hold_reason = null where id = $1::uuid`, id, Deleted)
		return err
	}
	_, err := tx.Exec(ctx, `delete from social_comments where id = $1::uuid`, id)
	return err
}

// deleteComment: DELETE /api/social/comments/{id} (the author or a moderator).
func deleteComment(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := pathUUID(r, "id")
	if !ok {
		notFound(w, r)
		return
	}
	ctx := r.Context()
	var d decision
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		// the post row first, then the comment (lockItem): the order of a reply, so the two never deadlock
		it, err := lockItem(ctx, tx, "comment", id)
		if err != nil {
			return err
		}
		mine := it.ownedBy(u.ID)
		if !mine && !isMod(u) {
			if it.status == StatusPublished {
				return refuse("forbidden", http.StatusForbidden)
			}
			return pgx.ErrNoRows
		}
		if it.status == StatusRemoved {
			return nil
		}
		if !mine { // a moderator's removal keeps the row: it is the record that drops the author's trust level
			d, err = setStatus(ctx, tx, it, StatusRemoved, u, "")
			return err
		}
		return removeComment(ctx, tx, id)
	})
	if respond(w, r, "delete comment", err) {
		return
	}
	sendReceipts(ctx, d.receipts())
	w.WriteHeader(http.StatusNoContent)
}
