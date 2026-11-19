package feeds

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// SetCategory is a moderator's correction of a published item's category («Хакатон», «Байқау», …).
// The item keeps it for good: Reclassify never touches it again. pgx.ErrNoRows when there is no
// such published item.
func SetCategory(ctx context.Context, tx pgx.Tx, id int64, category string, actor int64) error {
	tag, err := tx.Exec(ctx, `update feed_items set category = $2,
			data = data || jsonb_build_object('category', $2::text, 'category_by', $3::text)
		where id = $1 and status = 'published'`, id, category, CategoryByModerator)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	_, err = tx.Exec(ctx, `insert into audit_log (actor_id, action, meta) values ($1, 'feed_category',
		jsonb_build_object('feed_item', $2::bigint, 'category', $3::text))`, actor, id, category)
	return err
}

// ReclassifyResult counts what one backfill run changed.
type ReclassifyResult struct {
	Checked int            `json:"checked"`
	Changed int            `json:"changed"`
	To      map[string]int `json:"to"` // new category -> how many items moved there
	// Reviewed: moderator-approved published items were included (?reviewed=1)
	Reviewed bool `json:"reviewed"`
}

// Reclassify is the one-off backfill of Classify over the items stored before it existed:
// pending and published items whose title names a hackathon, a contest, a summer school, Work & Travel,
// a vacancy, an internship or a scholarship get that category
// (and a pending item's queue payload too, so approving it does not bring the old one back).
// Items a moderator categorised by hand are skipped. Running it again changes nothing.
//
// By default a published item a moderator approved (auto = false) is left alone too: before
// category_by existed (2026-11-14) a category changed in the queue left no mark. reviewed=true
// takes those items in as well (in prod nearly every item was bulk-approved, so without it the
// backfill reaches almost nothing); items marked category_by = moderator stay skipped either way.
func Reclassify(ctx context.Context, tx pgx.Tx, actor int64, reviewed bool) (ReclassifyResult, error) {
	res := ReclassifyResult{To: map[string]int{}, Reviewed: reviewed}
	rows, err := tx.Query(ctx, `select id, status, category, coalesce(data->>'title_kk', ''), coalesce(data->>'title_ru', ''), submission_id
		from feed_items where status in ('pending', 'published') and (status = 'pending' or auto or $2) and coalesce(data->>'category_by', '') <> $1
		order by id for update`, CategoryByModerator, reviewed)
	if err != nil {
		return res, err
	}
	type change struct {
		id     int64
		status string
		to     string
		sub    *int64
	}
	var todo []change
	for rows.Next() {
		var c change
		var from, kk, ru string
		if err := rows.Scan(&c.id, &c.status, &from, &kk, &ru, &c.sub); err != nil {
			rows.Close()
			return res, err
		}
		res.Checked++
		if c.to = Classify(from, kk, ru); c.to != from {
			todo = append(todo, c)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return res, err
	}
	for _, c := range todo {
		if _, err := tx.Exec(ctx, `update feed_items set category = $2, data = data || jsonb_build_object('category', $2::text) where id = $1`, c.id, c.to); err != nil {
			return res, err
		}
		if c.status == StatusPending && c.sub != nil {
			if _, err := tx.Exec(ctx, `update submissions set payload = payload || jsonb_build_object('category', $2::text)
				where id = $1 and status = 'pending'`, *c.sub, c.to); err != nil {
				return res, err
			}
		}
		res.Changed++
		res.To[c.to]++
	}
	meta, _ := json.Marshal(res)
	_, err = tx.Exec(ctx, `insert into audit_log (actor_id, action, meta) values ($1, 'feed_reclassify', $2::jsonb)`, actor, string(meta))
	return res, err
}

var msgBadCategory = httpx.Msg{KK: "Санат тізімде жоқ.", RU: "Такой категории нет в списке."}

// setCategory: POST /api/admin/feeds/items/{id}/category {"category": "hackathon"} (moderator).
func setCategory(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	var body struct {
		Category string `json:"category"`
	}
	if err := httpx.Decode(r, &body, 1<<10); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	c := strings.TrimSpace(body.Category)
	if !slices.Contains(Categories, c) {
		httpx.Error(w, r, http.StatusBadRequest, "bad_category", msgBadCategory)
		return
	}
	err = db.Tx(r.Context(), func(tx pgx.Tx) error { return SetCategory(r.Context(), tx, id, c, u.ID) })
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		httpx.Error(w, r, http.StatusNotFound, "not_found", httpx.MsgNotFound)
	case err != nil:
		fail(w, r, "category", err)
	default:
		httpx.JSON(w, http.StatusOK, map[string]any{"id": id, "category": c})
	}
}

// reclassify: POST /api/admin/feeds/reclassify[?reviewed=1] (admin): the keyword backfill, see Reclassify.
func reclassify(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var res ReclassifyResult
	reviewed := r.URL.Query().Get("reviewed") == "1"
	err := db.Tx(r.Context(), func(tx pgx.Tx) error {
		var err error
		res, err = Reclassify(r.Context(), tx, u.ID, reviewed)
		return err
	})
	if err != nil {
		fail(w, r, "reclassify", err)
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}
