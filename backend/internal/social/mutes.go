package social

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// Muting: a student hides a channel or another student. Their posts leave every feed of that student and their
// comments come marked «muted» (the client collapses them). The muted student is never told, and no user id
// leaves the server: a mute is created from a post or a comment, and listed by its own id.

// maxMutes is the most mutes one student keeps.
const maxMutes = 500

// Mute is one hidden author in GET /api/social/mutes.
type Mute struct {
	ID        string  `json:"id"`
	Type      string  `json:"type"` // channel | user
	Name      string  `json:"name"`
	Handle    *string `json:"handle"`
	AvatarURL *string `json:"avatar_url"`
	CreatedAt string  `json:"created_at"`
}

// mutedClause is the feed condition «the viewer ($1) has not muted the author of p».
const mutedClause = `not exists (select 1 from social_mutes m where m.user_id = $1
	and (m.channel_id = p.channel_id or m.muted_user_id = p.user_id))`

const muteColumns = `m.id, m.channel_id is not null, coalesce(c.name, u.name, ''), c.handle, c.avatar_url, m.created_at`

func scanMute(row pgx.Row) (Mute, error) {
	var m Mute
	var id int64
	var channel bool
	var at time.Time
	if err := row.Scan(&id, &channel, &m.Name, &m.Handle, &m.AvatarURL, &at); err != nil {
		return m, err
	}
	m.ID, m.CreatedAt = strconv.FormatInt(id, 10), at.UTC().Format(time.RFC3339)
	m.Type = "channel"
	if !channel {
		m.Type, m.Handle, m.AvatarURL = "user", nil, nil
		// a muted student is shown as everywhere else: the short name (studentAuthor)
		m.Name = studentAuthor(m.Name, false, 1).Name
	}
	return m, nil
}

func loadMutes(ctx context.Context, tx pgx.Tx, userID int64) ([]Mute, error) {
	rows, err := tx.Query(ctx, `select `+muteColumns+` from social_mutes m
		left join social_channels c on c.id = m.channel_id left join users u on u.id = m.muted_user_id
		where m.user_id = $1 order by m.created_at desc, m.id desc`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Mute{}
	for rows.Next() {
		m, err := scanMute(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// listMutes: GET /api/social/mutes → {mutes: [Mute]} (signed in), newest first.
func listMutes(w http.ResponseWriter, r *http.Request, u *auth.User) {
	if u == nil {
		httpx.Error(w, r, http.StatusUnauthorized, "unauthorized", httpx.MsgAuth)
		return
	}
	ctx := r.Context()
	var mutes []Mute
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		mutes, err = loadMutes(ctx, tx, u.ID)
		return err
	})
	if respond(w, r, "mutes", err) {
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"mutes": mutes})
}

type muteInput struct {
	PostID    string `json:"post_id"`
	CommentID string `json:"comment_id"`
	ID        string `json:"id"`
}

// mute: POST /api/social/mutes {post_id | comment_id} → 201 {mute}: hides the author of that post or comment.
// Muting again answers the existing mute. Your own item is 400 own_item; an item you cannot see is 404.
func mute(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var in muteInput
	if err := httpx.Decode(r, &in, 1<<10); err != nil || (in.PostID == "") == (in.CommentID == "") {
		bad(w, r)
		return
	}
	id := strings.ToLower(in.PostID + in.CommentID)
	if !reUUID.MatchString(id) {
		notFound(w, r)
		return
	}
	ctx := r.Context()
	var m Mute
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var channel, owner *int64
		var status string
		var err error
		if in.PostID != "" {
			err = tx.QueryRow(ctx, `select channel_id, user_id, status from social_posts where id = $1::uuid`, id).Scan(&channel, &owner, &status)
		} else {
			err = tx.QueryRow(ctx, `select null::bigint, user_id, status from social_comments where id = $1::uuid`, id).Scan(&channel, &owner, &status)
		}
		if err != nil {
			return err
		}
		mine := owner != nil && *owner == u.ID
		if mine {
			return refuse("own_item", http.StatusBadRequest)
		}
		if status != StatusPublished || (channel == nil && owner == nil) {
			return pgx.ErrNoRows // hidden, removed, or a «[deleted]» comment without an author
		}
		// one student at a time: the count and the insert must not race past the cap
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtext('social_mutes'), $1::int)`, int32(u.ID)); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `select count(*) from social_mutes where user_id = $1`, u.ID).Scan(&n); err != nil {
			return err
		}
		if channel != nil {
			if _, err := tx.Exec(ctx, `insert into social_mutes (user_id, channel_id) select $1, $2 where $3
				on conflict (user_id, channel_id) where channel_id is not null do nothing`, u.ID, *channel, n < maxMutes); err != nil {
				return err
			}
		} else {
			if _, err := tx.Exec(ctx, `insert into social_mutes (user_id, muted_user_id) select $1, $2 where $3
				on conflict (user_id, muted_user_id) where muted_user_id is not null do nothing`, u.ID, *owner, n < maxMutes); err != nil {
				return err
			}
		}
		m, err = scanMute(tx.QueryRow(ctx, `select `+muteColumns+` from social_mutes m
			left join social_channels c on c.id = m.channel_id left join users u on u.id = m.muted_user_id
			where m.user_id = $1 and (m.channel_id = $2 or m.muted_user_id = $3)`, u.ID, channel, owner))
		if errors.Is(err, pgx.ErrNoRows) {
			return refuse("mute_limit", http.StatusBadRequest)
		}
		return err
	})
	if respond(w, r, "mute", err) {
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"mute": m})
}

// unmute: DELETE /api/social/mutes {id} → 204 (also when the mute is already gone).
func unmute(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var in muteInput
	if err := httpx.Decode(r, &in, 1<<10); err != nil {
		bad(w, r)
		return
	}
	id, err := strconv.ParseInt(in.ID, 10, 64)
	if err != nil || id <= 0 {
		bad(w, r)
		return
	}
	ctx := r.Context()
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `delete from social_mutes where id = $1 and user_id = $2`, id, u.ID)
		return err
	})
	if respond(w, r, "unmute", err) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
