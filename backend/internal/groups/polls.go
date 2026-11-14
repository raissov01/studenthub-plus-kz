package groups

// Polls in starosta announcements: one question, 2–6 options, single choice, closes at the end of a chosen Almaty
// day (today … +60 days). A member votes once (final); the per-option totals show to a member after voting, to the
// starosta always and to everyone in the group once the poll closed. Who voted for what is never shown.
// Own tables (group_broadcast_polls, group_poll_options, group_poll_votes): the campus polls hang off campus_posts.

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

// PollMaxDays is how far ahead a poll may close.
var PollMaxDays = 60

var (
	MsgPoll       = httpx.Msg{KK: "Сауалнама: сұрақ (200 таңбаға дейін), 2–6 әртүрлі нұсқа (80 таңбаға дейін), жабылу күні — бүгіннен 60 күнге дейін.", RU: "Опрос: вопрос (до 200 символов), 2–6 разных вариантов (до 80 символов), дата закрытия — от сегодня до 60 дней."}
	MsgPollClosed = httpx.Msg{KK: "Сауалнама жабылған.", RU: "Опрос закрыт."}
	MsgVoted      = httpx.Msg{KK: "Сіз дауыс беріп қойғансыз.", RU: "Вы уже проголосовали."}
	MsgNoPoll     = httpx.Msg{KK: "Сауалнама табылмады.", RU: "Опрос не найден."}
)

// PollIn is the poll part of a new announcement.
type PollIn struct {
	Question string   `json:"question"`
	Options  []string `json:"options"`
	ClosesOn string   `json:"closes_on"` // YYYY-MM-DD, Almaty; the poll closes at the end of that day
}

// Poll is the API shape. Votes and Total are null while the viewer may not see results.
type Poll struct {
	Question string       `json:"question"`
	Options  []PollOption `json:"options"`
	ClosesAt time.Time    `json:"closes_at"`
	Closed   bool         `json:"closed"`
	MyVote   *int         `json:"my_vote"`
	Total    *int         `json:"total"`
}

// PollOption is one choice.
type PollOption struct {
	Idx   int    `json:"idx"`
	Label string `json:"label"`
	Votes *int   `json:"votes"`
}

type cleanPoll struct {
	question string
	options  []string
	closes   time.Time
}

// clean validates the poll; ok is false for any bad field.
func (in PollIn) clean() (cleanPoll, bool) {
	var out cleanPoll
	q, ok := cleanLine(in.Question, 1, 200)
	if !ok || len(in.Options) < 2 || len(in.Options) > 6 {
		return out, false
	}
	seen := map[string]bool{}
	for _, o := range in.Options {
		l, ok := cleanLine(o, 1, 80)
		if !ok || seen[strings.ToLower(l)] {
			return out, false
		}
		seen[strings.ToLower(l)] = true
		out.options = append(out.options, l)
	}
	d, ok := ParseDate(in.ClosesOn)
	t := today()
	if !ok || d.Before(t) || d.After(t.AddDate(0, 0, PollMaxDays)) {
		return out, false
	}
	out.question = q
	// the end of that Almaty day = the next day's 00:00 Almaty
	out.closes = time.Date(d.Year(), d.Month(), d.Day()+1, 0, 0, 0, 0, Almaty)
	return out, true
}

// insertPoll stores the poll of broadcast bid (as the starosta, under RLS).
func insertPoll(ctx context.Context, tx pgx.Tx, gid, bid int64, p cleanPoll) error {
	if _, err := tx.Exec(ctx, `insert into group_broadcast_polls (broadcast_id, group_id, question, closes_at) values ($1, $2, $3, $4)`,
		bid, gid, p.question, p.closes); err != nil {
		return err
	}
	for i, o := range p.options {
		if _, err := tx.Exec(ctx, `insert into group_poll_options (broadcast_id, idx, label) values ($1, $2, $3)`, bid, i, o); err != nil {
			return err
		}
	}
	return nil
}

// attachPolls fills Poll on the broadcasts that have one (tx runs as the viewer under RLS).
func attachPolls(ctx context.Context, tx pgx.Tx, bs []Broadcast) error {
	if len(bs) == 0 {
		return nil
	}
	ids := make([]int64, len(bs))
	byID := map[int64]*Broadcast{}
	for i := range bs {
		ids[i] = bs[i].ID
		byID[bs[i].ID] = &bs[i]
	}
	now := Now()
	rows, err := tx.Query(ctx, `select broadcast_id, question, closes_at from group_broadcast_polls where broadcast_id = any($1)`, ids)
	if err != nil {
		return err
	}
	var pollIDs []int64
	for rows.Next() {
		var bid int64
		p := &Poll{Options: []PollOption{}}
		if err := rows.Scan(&bid, &p.Question, &p.ClosesAt); err != nil {
			rows.Close()
			return err
		}
		p.Closed = !now.Before(p.ClosesAt)
		byID[bid].Poll = p
		pollIDs = append(pollIDs, bid)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(pollIDs) == 0 {
		return err
	}
	rows, err = tx.Query(ctx, `select broadcast_id, idx, label from group_poll_options where broadcast_id = any($1) order by broadcast_id, idx`, pollIDs)
	if err != nil {
		return err
	}
	for rows.Next() {
		var bid int64
		var o PollOption
		if err := rows.Scan(&bid, &o.Idx, &o.Label); err != nil {
			rows.Close()
			return err
		}
		byID[bid].Poll.Options = append(byID[bid].Poll.Options, o)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = tx.Query(ctx, `select broadcast_id, idx from group_poll_votes where user_id = app_user_id() and broadcast_id = any($1)`, pollIDs)
	if err != nil {
		return err
	}
	for rows.Next() {
		var bid int64
		var idx int
		if err := rows.Scan(&bid, &idx); err != nil {
			rows.Close()
			return err
		}
		byID[bid].Poll.MyVote = &idx
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	// totals only where the database function allows them (voted, starosta, closed)
	rows, err = tx.Query(ctx, `select broadcast_id, idx, votes from app_group_poll_counts($1, $2)`, pollIDs, now)
	if err != nil {
		return err
	}
	counts := map[int64]map[int]int{}
	for rows.Next() {
		var bid, n int64
		var idx int
		if err := rows.Scan(&bid, &idx, &n); err != nil {
			rows.Close()
			return err
		}
		if counts[bid] == nil {
			counts[bid] = map[int]int{}
		}
		counts[bid][idx] = int(n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	starosta := map[int64]bool{}
	for _, b := range bs {
		if b.Poll == nil {
			continue
		}
		if _, ok := starosta[b.GroupID]; !ok {
			ro, err := role(ctx, tx, b.GroupID)
			if err != nil {
				return err
			}
			starosta[b.GroupID] = ro == "starosta"
		}
	}
	for _, bid := range pollIDs {
		b := byID[bid]
		p := b.Poll
		if p.MyVote == nil && !p.Closed && !starosta[b.GroupID] {
			continue
		}
		total := 0
		for i := range p.Options {
			n := counts[bid][p.Options[i].Idx]
			p.Options[i].Votes = &n
			total += n
		}
		p.Total = &total
	}
	return nil
}

// vote: POST /api/groups/{id}/broadcasts/{bid}/vote {option} — a member, once, before the poll closes.
func vote(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	gid, ok1 := pathInt(r, "id")
	bid, ok2 := pathInt(r, "bid")
	if !ok1 || !ok2 {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoGroup)
		return
	}
	var in struct {
		Option *int `json:"option"`
	}
	if err := httpx.Decode(r, &in, 1<<10); err != nil || in.Option == nil || *in.Option < 0 || *in.Option > 5 {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_vote", httpx.MsgBad)
		return
	}
	errNoGroup, errNoPoll, errClosed, errVoted, errOption := errors.New("group"), errors.New("poll"), errors.New("closed"), errors.New("voted"), errors.New("option")
	var out Broadcast
	err := db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
		ro, err := role(ctx, tx, gid)
		if err != nil {
			return err
		}
		if ro == "" {
			return errNoGroup
		}
		var closes time.Time
		err = tx.QueryRow(ctx, `select closes_at from group_broadcast_polls where broadcast_id = $1 and group_id = $2`, bid, gid).Scan(&closes)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoPoll
		}
		if err != nil {
			return err
		}
		if !Now().Before(closes) {
			return errClosed
		}
		var exists bool
		if err := tx.QueryRow(ctx, `select exists (select 1 from group_poll_options where broadcast_id = $1 and idx = $2)`, bid, *in.Option).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return errOption
		}
		tag, err := tx.Exec(ctx, `insert into group_poll_votes (broadcast_id, group_id, user_id, idx, created_at) values ($1, $2, app_user_id(), $3, $4)
			on conflict (broadcast_id, user_id) do nothing`, bid, gid, *in.Option, Now())
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errVoted
		}
		if err := tx.QueryRow(ctx, `select id, group_id, body, to_char(due_date, 'YYYY-MM-DD'), link_url, created_at from group_broadcasts where id = $1`, bid).
			Scan(&out.ID, &out.GroupID, &out.Body, &out.DueDate, &out.LinkURL, &out.CreatedAt); err != nil {
			return err
		}
		bs := []Broadcast{out}
		if err := attachPolls(ctx, tx, bs); err != nil {
			return err
		}
		out = bs[0]
		return nil
	})
	switch {
	case errors.Is(err, errNoGroup):
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoGroup)
	case errors.Is(err, errNoPoll):
		httpx.Error(w, r, http.StatusNotFound, "no_poll", MsgNoPoll)
	case errors.Is(err, errClosed):
		httpx.Error(w, r, http.StatusConflict, "poll_closed", MsgPollClosed)
	case errors.Is(err, errVoted):
		httpx.Error(w, r, http.StatusConflict, "already_voted", MsgVoted)
	case errors.Is(err, errOption):
		httpx.Error(w, r, http.StatusBadRequest, "invalid_vote", httpx.MsgBad)
	case err != nil:
		fail(w, r, "vote", err)
	default:
		httpx.JSON(w, http.StatusOK, map[string]any{"broadcast": out})
	}
}
