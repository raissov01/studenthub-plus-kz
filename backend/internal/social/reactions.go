package social

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// Reaction kinds (social_reactions.kind).
const (
	kindVote = "vote"
	kindLike = "like"
	kindSave = "save"
)

type reactInput struct {
	Value *int  `json:"value"`
	Liked *bool `json:"liked"`
	Saved *bool `json:"saved"`
}

// want reads the body of a reaction request: the value to store (1 / -1) or 0 to clear it.
func (in reactInput) want(kind string) (int, bool) {
	switch kind {
	case kindVote:
		if in.Value == nil || *in.Value < -1 || *in.Value > 1 {
			return 0, false
		}
		return *in.Value, true
	case kindLike:
		if in.Liked == nil {
			return 0, false
		}
		return b2i(*in.Liked), true
	}
	if in.Saved == nil {
		return 0, false
	}
	return b2i(*in.Saved), true
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// setReaction stores or clears the user's reaction of one kind on a post or a comment (column is post_id or
// comment_id). The counters follow through the table's trigger, in the same transaction.
func setReaction(ctx context.Context, tx pgx.Tx, column, id string, userID int64, kind string, value int) error {
	if value == 0 {
		_, err := tx.Exec(ctx, `delete from social_reactions where user_id = $1 and kind = $2 and `+column+` = $3::uuid`, userID, kind, id)
		return err
	}
	_, err := tx.Exec(ctx, `insert into social_reactions (user_id, kind, `+column+`, value) values ($1, $2, $3::uuid, $4)
		on conflict (user_id, kind, `+column+`) where `+column+` is not null do update set value = excluded.value`, userID, kind, id, value)
	return err
}

// reactPost: POST /api/social/posts/{id}/vote | like | save → {counts, my}.
func reactPost(kind string) auth.Handler {
	return func(w http.ResponseWriter, r *http.Request, u *auth.User) {
		id, ok := pathUUID(r, "id")
		var in reactInput
		if err := httpx.Decode(r, &in, 1<<10); err != nil {
			bad(w, r)
			return
		}
		value, valid := in.want(kind)
		if !valid {
			bad(w, r)
			return
		}
		if !ok {
			notFound(w, r)
			return
		}
		ctx := r.Context()
		var p Post
		err := db.Tx(ctx, func(tx pgx.Tx) error {
			var status string
			if err := tx.QueryRow(ctx, `select status from social_posts where id = $1::uuid for update`, id).Scan(&status); err != nil {
				return err
			}
			if status != StatusPublished {
				return pgx.ErrNoRows
			}
			if err := setReaction(ctx, tx, "post_id", id, u.ID, kind, value); err != nil {
				return err
			}
			var err error
			p, err = loadPost(ctx, tx, id, u.ID)
			return err
		})
		if respond(w, r, "react post", err) {
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"counts": p.Counts, "my": p.My})
	}
}

// reactComment: POST /api/social/comments/{id}/vote | like → {counts, my}.
func reactComment(kind string) auth.Handler {
	return func(w http.ResponseWriter, r *http.Request, u *auth.User) {
		id, ok := pathUUID(r, "id")
		var in reactInput
		if err := httpx.Decode(r, &in, 1<<10); err != nil {
			bad(w, r)
			return
		}
		value, valid := in.want(kind)
		if !valid {
			bad(w, r)
			return
		}
		if !ok {
			notFound(w, r)
			return
		}
		ctx := r.Context()
		var c Comment
		err := db.Tx(ctx, func(tx pgx.Tx) error {
			var status, postStatus string
			if err := tx.QueryRow(ctx, `select c.status, p.status from social_comments c join social_posts p on p.id = c.post_id
				where c.id = $1::uuid for update of c`, id).Scan(&status, &postStatus); err != nil {
				return err
			}
			if status != StatusPublished || postStatus != StatusPublished {
				return pgx.ErrNoRows
			}
			if err := setReaction(ctx, tx, "comment_id", id, u.ID, kind, value); err != nil {
				return err
			}
			var err error
			c, err = loadComment(ctx, tx, id, u.ID)
			return err
		})
		if respond(w, r, "react comment", err) {
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"counts": c.Counts, "my": c.My})
	}
}
