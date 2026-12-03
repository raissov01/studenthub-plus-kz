package social

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// Poll limits (docs/api/social.md): 2–4 options of 1..80 characters, open 1, 3 or 7 days (3 by default).
const (
	pollMinOptions, pollMaxOptions = 2, 4
	pollOptionMax                  = 80
	pollDefaultDays                = 3
)

var pollDays = map[int]bool{1: true, 3: true, 7: true}

// PollOption is one answer of a poll; Votes is null while the viewer may not see the results.
type PollOption struct {
	ID    int64  `json:"id"`
	Text  string `json:"text"`
	Votes *int   `json:"votes"`
}

// Poll is the poll of a post. Results (votes, total) are shown once the viewer voted, to the post's author, and
// to everyone after the poll closed; otherwise they are null.
type Poll struct {
	Options  []PollOption `json:"options"`
	Total    *int         `json:"total"`
	ClosesAt string       `json:"closes_at"`
	Closed   bool         `json:"closed"`
	MyChoice *int64       `json:"my_choice"`
}

type pollInput struct {
	Options []string `json:"options"`
	Days    int      `json:"days"`
}

// clean checks a poll of a new post: the trimmed options (single line, no duplicates ignoring case) and the days.
func (in *pollInput) clean() ([]string, int, bool) {
	if len(in.Options) < pollMinOptions || len(in.Options) > pollMaxOptions {
		return nil, 0, false
	}
	days := in.Days
	if days == 0 {
		days = pollDefaultDays
	}
	if !pollDays[days] {
		return nil, 0, false
	}
	out := make([]string, 0, len(in.Options))
	seen := map[string]bool{}
	for _, o := range in.Options {
		o = strings.Join(strings.Fields(strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(o)), " ")
		text, ok := cleanText(o, 1, pollOptionMax)
		key := strings.ToLower(text)
		if !ok || seen[key] {
			return nil, 0, false
		}
		seen[key] = true
		out = append(out, text)
	}
	return out, days, true
}

// insertPoll stores the poll of a post created in the same transaction.
func insertPoll(ctx context.Context, tx pgx.Tx, postID string, options []string, days int) error {
	if _, err := tx.Exec(ctx, `insert into social_polls (post_id, closes_at) values ($1::uuid, now() + make_interval(days => $2))`, postID, days); err != nil {
		return err
	}
	for i, o := range options {
		if _, err := tx.Exec(ctx, `insert into social_poll_options (post_id, position, text) values ($1::uuid, $2, $3)`, postID, i, o); err != nil {
			return err
		}
	}
	return nil
}

// attachPolls fills Poll of the posts that have one (two queries for the page); viewer 0 is a visitor.
func attachPolls(ctx context.Context, tx pgx.Tx, posts []Post, viewer int64) error {
	if len(posts) == 0 {
		return nil
	}
	ids := make([]string, len(posts))
	at := map[string]int{}
	for i, p := range posts {
		ids[i] = p.ID
		at[p.ID] = i
	}
	rows, err := tx.Query(ctx, `select pl.post_id::text, pl.closes_at, pl.closes_at <= now(), pl.total,
			(select v.option_id from social_poll_votes v where v.post_id = pl.post_id and v.user_id = $2)
		from social_polls pl where pl.post_id = any($1::uuid[])`, ids, viewer)
	if err != nil {
		return err
	}
	show := map[string]bool{}
	for rows.Next() {
		var pid string
		var closes time.Time
		var total int
		pl := &Poll{Options: []PollOption{}}
		if err := rows.Scan(&pid, &closes, &pl.Closed, &total, &pl.MyChoice); err != nil {
			rows.Close()
			return err
		}
		pl.ClosesAt = closes.UTC().Format(time.RFC3339)
		p := &posts[at[pid]]
		show[pid] = pl.Closed || pl.MyChoice != nil || p.My.IsAuthor
		if show[pid] {
			pl.Total = &total
		}
		p.Poll = pl
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(show) == 0 {
		return err
	}
	rows, err = tx.Query(ctx, `select post_id::text, id, text, votes from social_poll_options
		where post_id = any($1::uuid[]) order by post_id, position`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var pid string
		var o PollOption
		var votes int
		if err := rows.Scan(&pid, &o.ID, &o.Text, &votes); err != nil {
			return err
		}
		if show[pid] {
			o.Votes = &votes
		}
		pl := posts[at[pid]].Poll
		pl.Options = append(pl.Options, o)
	}
	return rows.Err()
}

// votePoll: POST /api/social/posts/{id}/poll {option_id} → {poll}. One vote per student, final; a closed poll
// takes none (409 poll_closed), a second vote is 409 already_voted.
func votePoll(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := pathUUID(r, "id")
	var in struct {
		OptionID *int64 `json:"option_id"`
	}
	if err := httpx.Decode(r, &in, 1<<10); err != nil || in.OptionID == nil || *in.OptionID <= 0 {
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
		var closed bool
		if err := tx.QueryRow(ctx, `select p.status, pl.closes_at <= now() from social_posts p
			join social_polls pl on pl.post_id = p.id where p.id = $1::uuid for update of pl`, id).Scan(&status, &closed); err != nil {
			return err
		}
		if status != StatusPublished {
			return pgx.ErrNoRows
		}
		if closed {
			return refuse("poll_closed", http.StatusConflict)
		}
		tag, err := tx.Exec(ctx, `insert into social_poll_votes (post_id, user_id, option_id)
			select o.post_id, $2, o.id from social_poll_options o where o.post_id = $1::uuid and o.id = $3
			on conflict (post_id, user_id) do nothing`, id, u.ID, *in.OptionID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			var voted bool
			if err := tx.QueryRow(ctx, `select exists (select 1 from social_poll_votes where post_id = $1::uuid and user_id = $2)`, id, u.ID).Scan(&voted); err != nil {
				return err
			}
			if voted {
				return refuse("already_voted", http.StatusConflict)
			}
			return refuse("bad_option", http.StatusBadRequest)
		}
		p, err = loadPost(ctx, tx, id, u.ID)
		return err
	})
	if respond(w, r, "poll vote", err) {
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"poll": p.Poll})
}
