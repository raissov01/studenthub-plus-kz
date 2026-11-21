package exam

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// Admin routes run as the admin under RLS (app_is_site_admin) on top of auth.NeedRole("admin"); errata runs in the
// owner tx because it enqueues a job (exam_jobs has no app_user policy).

// adminForms: GET /api/admin/exam/forms?exam=&status= — every form with its review counts.
func adminForms(w http.ResponseWriter, r *http.Request, u *auth.User) {
	if httpx.HasNUL(r) {
		bad(w, r)
		return
	}
	exam, status := r.URL.Query().Get("exam"), r.URL.Query().Get("status")
	type row struct {
		ID          int64      `json:"id"`
		Exam        string     `json:"exam"`
		Slug        string     `json:"slug"`
		Version     int        `json:"version"`
		Title       string     `json:"title"`
		Kind        string     `json:"kind"`
		Status      string     `json:"status"`
		Source      string     `json:"source"`
		RightsNote  string     `json:"rights_note"`
		Items       int        `json:"items"`
		Draft       int        `json:"draft"`
		Flagged     int        `json:"flagged"`
		Approved    int        `json:"approved"`
		PublishedAt *time.Time `json:"published_at"`
		CreatedAt   time.Time  `json:"created_at"`
	}
	out := []row{}
	err := db.WithUser(r.Context(), u.ID, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `select f.id, e.code, f.slug, f.version, f.title, f.kind, f.status, f.source, f.rights_note,
				count(i.id), count(i.id) filter (where i.review_status = 'draft'), count(i.id) filter (where i.review_status = 'flagged'),
				count(i.id) filter (where i.review_status = 'approved'), f.published_at, f.created_at
			from exam_forms f join exams e on e.id = f.exam_id left join exam_items i on i.form_id = f.id
			where ($1 = '' or e.code = $1) and ($2 = '' or f.status = $2)
			group by f.id, e.code order by f.created_at desc, f.id desc limit 500`, exam, status)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var x row
			if err := rows.Scan(&x.ID, &x.Exam, &x.Slug, &x.Version, &x.Title, &x.Kind, &x.Status, &x.Source, &x.RightsNote,
				&x.Items, &x.Draft, &x.Flagged, &x.Approved, &x.PublishedAt, &x.CreatedAt); err != nil {
				return err
			}
			out = append(out, x)
		}
		return rows.Err()
	})
	if err != nil {
		internal(w, r, "admin forms", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"forms": out})
}

// importBatch: GET /api/admin/exam/imports/{id}.
func importBatch(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := pathID(r, "id")
	if !ok {
		httpx.Error(w, r, http.StatusNotFound, "not_found", httpx.MsgNotFound)
		return
	}
	var out map[string]any
	err := db.WithUser(r.Context(), u.ID, func(tx pgx.Tx) error {
		var formID *int64
		var kind, status string
		var stats json.RawMessage
		var e *string
		var created time.Time
		if err := tx.QueryRow(r.Context(), `select form_id, source_kind, status, stats, error, created_at from exam_import_batches
			where id = $1`, id).Scan(&formID, &kind, &status, &stats, &e, &created); err != nil {
			return err
		}
		out = map[string]any{"batch": map[string]any{"id": id, "form_id": formID, "source_kind": kind, "status": status,
			"stats": stats, "error": e, "created_at": created}}
		return nil
	})
	if isNoRows(err) {
		httpx.Error(w, r, http.StatusNotFound, "not_found", httpx.MsgNotFound)
		return
	}
	if err != nil {
		internal(w, r, "import batch", err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// AdminItem is an item with everything the key-check screen needs.
type AdminItem struct {
	ID           int64           `json:"id"`
	ModuleID     int64           `json:"module_id"`
	GroupID      int64           `json:"group_id"`
	Position     int             `json:"position"`
	Number       int             `json:"number"`
	Type         string          `json:"type"`
	Stem         string          `json:"stem"`
	Data         json.RawMessage `json:"data"`
	Key          json.RawMessage `json:"key"`
	Explanation  json.RawMessage `json:"explanation"`
	Domain       string          `json:"domain"`
	Difficulty   *int            `json:"difficulty"`
	SourceRef    string          `json:"source_ref"`
	ReviewStatus string          `json:"review_status"`
	Flags        []string        `json:"flags"`
	FlagNote     *string         `json:"flag_note"`
	CheckedAt    *time.Time      `json:"key_checked_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
	Section      string          `json:"section"`
}

const adminItemCols = `i.id, i.module_id, i.group_id, i.position, i.number, i.type, i.stem, i.data, k.key, k.explanation, i.domain,
	i.difficulty, i.source_ref, i.review_status, i.qa_flags,
	(select v.note from exam_item_reviews v where v.item_id = i.id and v.action = 'flag' order by v.id desc limit 1),
	i.key_checked_at, i.updated_at, s.kind`

const adminItemFrom = ` from exam_items i join exam_item_keys k on k.item_id = i.id join exam_modules m on m.id = i.module_id
	join exam_sections s on s.id = m.section_id `

func scanAdminItem(row pgx.Row) (*AdminItem, error) {
	var x AdminItem
	err := row.Scan(&x.ID, &x.ModuleID, &x.GroupID, &x.Position, &x.Number, &x.Type, &x.Stem, &x.Data, &x.Key, &x.Explanation,
		&x.Domain, &x.Difficulty, &x.SourceRef, &x.ReviewStatus, &x.Flags, &x.FlagNote, &x.CheckedAt, &x.UpdatedAt, &x.Section)
	return &x, err
}

func adminItemByID(ctx context.Context, tx pgx.Tx, id int64) (*AdminItem, error) {
	return scanAdminItem(tx.QueryRow(ctx, "select "+adminItemCols+adminItemFrom+"where i.id = $1", id))
}

// adminFormTree: GET /api/admin/exam/forms/{id} — the full draft tree with keys and explanations.
func adminFormTree(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := pathID(r, "id")
	if !ok {
		fail(w, r, "form_not_found", http.StatusNotFound)
		return
	}
	var out map[string]any
	err := db.WithUser(r.Context(), u.ID, func(tx pgx.Tx) error {
		var f struct {
			Slug, Title, Kind, Status, Source, Rights, Exam string
			Version                                         int
			Config                                          json.RawMessage
		}
		if err := tx.QueryRow(r.Context(), `select f.slug, f.title, f.kind, f.status, f.source, f.rights_note, e.code, f.version, f.config
			from exam_forms f join exams e on e.id = f.exam_id where f.id = $1`, id).Scan(&f.Slug, &f.Title, &f.Kind, &f.Status,
			&f.Source, &f.Rights, &f.Exam, &f.Version, &f.Config); err != nil {
			return err
		}
		secs, err := sectionsOf(r.Context(), tx, id, true)
		if err != nil {
			return err
		}
		items := []*AdminItem{}
		rows, err := tx.Query(r.Context(), "select "+adminItemCols+adminItemFrom+"where i.form_id = $1 order by s.position, m.stage, i.position", id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			x, err := scanAdminItem(rows)
			if err != nil {
				return err
			}
			items = append(items, x)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		groups := []GroupView{}
		grows, err := tx.Query(r.Context(), `select id, position, part_no, stimulus_id, layout, instructions, template_html, shared_options,
			options_reuse from exam_groups where form_id = $1 order by module_id, position`, id)
		if err != nil {
			return err
		}
		defer grows.Close()
		for grows.Next() {
			var g GroupView
			if err := grows.Scan(&g.ID, &g.Position, &g.PartNo, &g.StimulusID, &g.Layout, &g.Instructions, &g.TemplateHTML,
				&g.SharedOptions, &g.OptionsReuse); err != nil {
				return err
			}
			groups = append(groups, g)
		}
		out = map[string]any{"form": map[string]any{"id": id, "exam": f.Exam, "slug": f.Slug, "version": f.Version,
			"title": f.Title, "kind": f.Kind, "status": f.Status, "source": f.Source, "rights_note": f.Rights, "config": f.Config},
			"sections": secs, "groups": groups, "items": items}
		return grows.Err()
	})
	if isNoRows(err) {
		fail(w, r, "form_not_found", http.StatusNotFound)
		return
	}
	if err != nil {
		internal(w, r, "form tree", err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// adminItems: GET /api/admin/exam/forms/{id}/items?status=&flag=&cursor= — the key-check queue (50 per page).
func adminItems(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := pathID(r, "id")
	if !ok || httpx.HasNUL(r) {
		fail(w, r, "form_not_found", http.StatusNotFound)
		return
	}
	q := r.URL.Query()
	status, flag := q.Get("status"), q.Get("flag")
	cursor, _ := strconv.Atoi(q.Get("cursor"))
	items := []*AdminItem{}
	err := db.WithUser(r.Context(), u.ID, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), "select "+adminItemCols+adminItemFrom+`where i.form_id = $1
			and ($2 = '' or i.review_status = $2) and ($3 = '' or $3 = any(i.qa_flags))
			order by s.position, m.stage, i.position offset $4 limit 51`, id, status, flag, cursor)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			x, err := scanAdminItem(rows)
			if err != nil {
				return err
			}
			items = append(items, x)
		}
		return rows.Err()
	})
	if err != nil {
		internal(w, r, "admin items", err)
		return
	}
	var next *int
	if len(items) > 50 {
		items = items[:50]
		n := cursor + 50
		next = &n
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items, "next": next})
}

type editIn struct {
	Stem        *string           `json:"stem"`
	Data        json.RawMessage   `json:"data"`
	Key         json.RawMessage   `json:"key"`
	Explanation map[string]string `json:"explanation"`
	Domain      *string           `json:"domain"`
	Difficulty  *int              `json:"difficulty"`
	UpdatedAt   *time.Time        `json:"updated_at"`
	Note        string            `json:"note"`
}

// adminEditItem: PATCH /api/admin/exam/items/{id} — fix a draft item (stem/data/key/explanation/tags) with an
// optimistic updated_at. A changed stem, data or key needs a fresh key check (back to draft).
func adminEditItem(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := pathID(r, "id")
	if !ok {
		fail(w, r, "item_not_found", http.StatusNotFound)
		return
	}
	var in editIn
	if err := httpx.Decode(r, &in, 128<<10); err != nil || in.UpdatedAt == nil || len([]rune(in.Note)) > 1000 {
		bad(w, r)
		return
	}
	var item *AdminItem
	err := db.WithUser(r.Context(), u.ID, func(tx pgx.Tx) error {
		cur, err := adminItemByID(r.Context(), tx, id)
		if isNoRows(err) {
			return apiErr("item_not_found", http.StatusNotFound)
		}
		if err != nil {
			return err
		}
		if !cur.UpdatedAt.Equal(*in.UpdatedAt) {
			return apiErr("version_conflict", http.StatusConflict)
		}
		var shared []Option
		var sharedRaw []byte
		if err := tx.QueryRow(r.Context(), "select shared_options from exam_groups where id = $1", cur.GroupID).Scan(&sharedRaw); err != nil {
			return err
		}
		_ = json.Unmarshal(sharedRaw, &shared)
		next := BundleItem{Number: cur.Number, Type: cur.Type, Stem: cur.Stem, Data: cur.Data, Key: cur.Key, Domain: cur.Domain,
			Difficulty: cur.Difficulty}
		var ex map[string]string
		_ = json.Unmarshal(cur.Explanation, &ex)
		next.Explanation = ex
		contentChanged := false
		if in.Stem != nil && *in.Stem != cur.Stem {
			next.Stem, contentChanged = *in.Stem, true
		}
		if len(in.Data) > 0 && !jsonEqual(in.Data, cur.Data) {
			next.Data, contentChanged = in.Data, true
		}
		keyChanged := len(in.Key) > 0 && !jsonEqual(canonicalKey(in.Key), cur.Key)
		if keyChanged {
			next.Key = in.Key
		}
		if in.Explanation != nil {
			next.Explanation = in.Explanation
		}
		if in.Domain != nil {
			next.Domain = *in.Domain
		}
		if in.Difficulty != nil {
			next.Difficulty = in.Difficulty
		}
		if errs := validateItem("item", next, BundleGroup{SharedOptions: shared}); len(errs) > 0 {
			return &apiError{code: "bad_bundle", status: http.StatusUnprocessableEntity, extra: map[string]any{"errors": errs}}
		}
		data := []byte(playerData(next.Data))
		status := cur.ReviewStatus
		if (contentChanged || keyChanged) && status == "approved" {
			status = "draft"
		}
		if _, err := tx.Exec(r.Context(), `update exam_items set stem = $2, data = $3, domain = $4, difficulty = $5, review_status = $6,
				key_checked_at = case when $6 = 'approved' then key_checked_at end,
				key_checked_by = case when $6 = 'approved' then key_checked_by end
			where id = $1`, id, next.Stem, string(data), next.Domain, next.Difficulty, status); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), "update exam_item_keys set key = $2, explanation = $3 where item_id = $1",
			id, string(canonicalKey(next.Key)), jsonOr(next.Explanation, "{}")); err != nil {
			return err
		}
		action := "content_edit"
		if keyChanged {
			action = "key_changed"
		}
		before, _ := json.Marshal(map[string]any{"stem": cur.Stem, "data": cur.Data, "key": cur.Key})
		after, _ := json.Marshal(map[string]any{"stem": next.Stem, "data": json.RawMessage(data), "key": json.RawMessage(canonicalKey(next.Key))})
		if _, err := tx.Exec(r.Context(), `insert into exam_item_reviews (item_id, actor_id, action, before, after, note)
			values ($1, $2, $3, $4, $5, $6)`, id, u.ID, action, string(before), string(after), in.Note); err != nil {
			return err
		}
		item, err = adminItemByID(r.Context(), tx, id)
		return err
	})
	if err != nil {
		respond(w, r, "edit item", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"item": item})
}

func jsonEqual(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	ja, _ := json.Marshal(x)
	jb, _ := json.Marshal(y)
	return string(ja) == string(jb)
}

type keyCheckIn struct {
	Note      string     `json:"note"`
	UpdatedAt *time.Time `json:"updated_at"` // the item's updated_at as the reviewer saw it (required)
}

// keyCheck: POST /api/admin/exam/items/{id}/key-check — a human confirms the key: approved, flags cleared, audited.
func keyCheck(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := pathID(r, "id")
	if !ok {
		fail(w, r, "item_not_found", http.StatusNotFound)
		return
	}
	var in keyCheckIn
	if err := httpx.Decode(r, &in, 8<<10); err != nil || len([]rune(in.Note)) > 1000 || in.UpdatedAt == nil {
		bad(w, r)
		return
	}
	var item *AdminItem
	err := db.WithUser(r.Context(), u.ID, func(tx pgx.Tx) error {
		var key json.RawMessage
		var flags []string
		var updated time.Time
		err := tx.QueryRow(r.Context(), `select k.key, i.qa_flags, i.updated_at from exam_items i join exam_item_keys k on k.item_id = i.id
			where i.id = $1 for update of i`, id).Scan(&key, &flags, &updated)
		if isNoRows(err) {
			return apiErr("item_not_found", http.StatusNotFound)
		}
		if err != nil {
			return err
		}
		// the reviewer approves the version they saw: an edit in between (another tab, another admin) → 409
		if !updated.Equal(*in.UpdatedAt) {
			return apiErr("version_conflict", http.StatusConflict)
		}
		if _, err := tx.Exec(r.Context(), `update exam_items set review_status = 'approved', qa_flags = '{}', key_checked_by = $2,
			key_checked_at = now() where id = $1`, id, u.ID); err != nil {
			return err
		}
		after, _ := json.Marshal(map[string]any{"key": key, "cleared_flags": flags})
		if _, err := tx.Exec(r.Context(), `insert into exam_item_reviews (item_id, actor_id, action, after, note)
			values ($1, $2, 'key_ok', $3, $4)`, id, u.ID, string(after), in.Note); err != nil {
			return err
		}
		item, err = adminItemByID(r.Context(), tx, id)
		return err
	})
	if err != nil {
		respond(w, r, "key check", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"item": item})
}

type flagIn struct {
	Flag string `json:"flag"`
	On   bool   `json:"on"`
	Note string `json:"note"`
}

// flagItem: POST /api/admin/exam/items/{id}/flag — add or remove one QA flag.
func flagItem(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := pathID(r, "id")
	if !ok {
		fail(w, r, "item_not_found", http.StatusNotFound)
		return
	}
	var in flagIn
	if err := httpx.Decode(r, &in, 8<<10); err != nil || len([]rune(in.Note)) > 1000 {
		bad(w, r)
		return
	}
	if !slices.Contains(QAFlagCodes, in.Flag) {
		fail(w, r, "bad_flag", http.StatusBadRequest)
		return
	}
	var item *AdminItem
	err := db.WithUser(r.Context(), u.ID, func(tx pgx.Tx) error {
		var flags []string
		var status string
		err := tx.QueryRow(r.Context(), "select qa_flags, review_status from exam_items where id = $1", id).Scan(&flags, &status)
		if isNoRows(err) {
			return apiErr("item_not_found", http.StatusNotFound)
		}
		if err != nil {
			return err
		}
		action := "flag"
		if in.On {
			if !slices.Contains(flags, in.Flag) {
				flags = append(flags, in.Flag)
			}
			status = "flagged"
		} else {
			action = "unflag"
			flags = slices.DeleteFunc(flags, func(s string) bool { return s == in.Flag })
			if len(flags) == 0 && status == "flagged" {
				status = "draft"
			}
		}
		if _, err := tx.Exec(r.Context(), `update exam_items set qa_flags = $2, review_status = $3,
				key_checked_at = case when $3 = 'approved' then key_checked_at end,
				key_checked_by = case when $3 = 'approved' then key_checked_by end where id = $1`, id, flags, status); err != nil {
			return err
		}
		after, _ := json.Marshal(map[string]any{"flags": flags})
		note := in.Note
		if note == "" {
			note = in.Flag
		}
		if _, err := tx.Exec(r.Context(), `insert into exam_item_reviews (item_id, actor_id, action, after, note)
			values ($1, $2, $3, $4, $5)`, id, u.ID, action, string(after), note); err != nil {
			return err
		}
		item, err = adminItemByID(r.Context(), tx, id)
		return err
	})
	if err != nil {
		respond(w, r, "flag item", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"item": item})
}

// moduleSpec is the expected question count per module of a linear section (validate warns otherwise).
// (SAT: per stage module, RW 27 / Math 22; IELTS: per section)
var moduleSpec = map[string]int{"rw": 27, "math": 22, "listening": 40, "reading": 40}

type problem struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

// formProblems is the dry-run publish check.
func formProblems(ctx context.Context, tx pgx.Tx, id int64) ([]problem, error) {
	probs := []problem{}
	var kind string
	if err := tx.QueryRow(ctx, "select kind from exam_forms where id = $1", id).Scan(&kind); err != nil {
		return nil, err
	}
	secs, err := sectionsOf(ctx, tx, id, true)
	if err != nil {
		return nil, err
	}
	if len(secs) == 0 {
		probs = append(probs, problem{"no_sections", ""})
	}
	for _, s := range secs {
		for _, m := range s.Modules {
			if want, ok := moduleSpec[s.Kind]; ok && kind == "full" && m.Questions != want {
				probs = append(probs, problem{"question_count", s.Kind + ": " + strconv.Itoa(m.Questions) + " (spec " + strconv.Itoa(want) + ")"})
			}
			if m.DurationSec == nil && kind != "preview" {
				probs = append(probs, problem{"untimed_module", s.Kind})
			}
		}
	}
	rows, err := tx.Query(ctx, "select review_status, count(*) from exam_items where form_id = $1 and review_status <> 'approved' group by 1", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			return nil, err
		}
		probs = append(probs, problem{"unapproved_items", st + ": " + strconv.Itoa(n)})
	}
	return probs, rows.Err()
}

// validateForm: POST /api/admin/exam/forms/{id}/validate — dry-run publish.
func validateForm(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := pathID(r, "id")
	if !ok {
		fail(w, r, "form_not_found", http.StatusNotFound)
		return
	}
	var probs []problem
	err := db.WithUser(r.Context(), u.ID, func(tx pgx.Tx) error {
		var err error
		probs, err = formProblems(r.Context(), tx, id)
		return err
	})
	if isNoRows(err) {
		fail(w, r, "form_not_found", http.StatusNotFound)
		return
	}
	if err != nil {
		internal(w, r, "validate form", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": len(probs) == 0, "problems": probs})
}

func setFormStatus(w http.ResponseWriter, r *http.Request, u *auth.User, to string, from ...string) {
	id, ok := pathID(r, "id")
	if !ok {
		fail(w, r, "form_not_found", http.StatusNotFound)
		return
	}
	var form map[string]any
	err := db.WithUser(r.Context(), u.ID, func(tx pgx.Tx) error {
		var cur string
		if err := tx.QueryRow(r.Context(), "select status from exam_forms where id = $1 for update", id).Scan(&cur); err != nil {
			if isNoRows(err) {
				return apiErr("form_not_found", http.StatusNotFound)
			}
			return err
		}
		if !slices.Contains(from, cur) {
			return apiErr("form_not_draft", http.StatusConflict)
		}
		var pub *time.Time
		if err := tx.QueryRow(r.Context(), "update exam_forms set status = $2 where id = $1 returning published_at", id, to).Scan(&pub); err != nil {
			return err
		}
		form = map[string]any{"id": id, "status": to, "published_at": pub}
		return nil
	})
	if err != nil {
		respond(w, r, "form status", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"form": form})
}

// publishForm: POST /api/admin/exam/forms/{id}/publish — the DB trigger refuses a form with any unapproved item.
func publishForm(w http.ResponseWriter, r *http.Request, u *auth.User) {
	setFormStatus(w, r, u, "published", "draft", "review")
}

// archiveForm: POST /api/admin/exam/forms/{id}/archive — hidden from the catalogue; open attempts keep working.
func archiveForm(w http.ResponseWriter, r *http.Request, u *auth.User) {
	setFormStatus(w, r, u, "archived", "published")
}

type errataIn struct {
	Key         json.RawMessage   `json:"key"`
	Explanation map[string]string `json:"explanation"`
	Note        string            `json:"note"`
}

// errata: POST /api/admin/exam/items/{id}/errata — change the key of a published item; every past response is
// regraded by the rescore_item job (GET /api/cron/exam).
func errata(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := pathID(r, "id")
	if !ok {
		fail(w, r, "item_not_found", http.StatusNotFound)
		return
	}
	var in errataIn
	if err := httpx.Decode(r, &in, 64<<10); err != nil || len(in.Key) == 0 || len([]rune(in.Note)) > 1000 {
		bad(w, r)
		return
	}
	var item *AdminItem
	var n int
	err := db.Tx(r.Context(), func(tx pgx.Tx) error {
		cur, err := adminItemByID(r.Context(), tx, id)
		if isNoRows(err) {
			return apiErr("item_not_found", http.StatusNotFound)
		}
		if err != nil {
			return err
		}
		var status string
		var sharedRaw []byte
		if err := tx.QueryRow(r.Context(), `select f.status, g.shared_options from exam_items i join exam_forms f on f.id = i.form_id
			join exam_groups g on g.id = i.group_id where i.id = $1`, id).Scan(&status, &sharedRaw); err != nil {
			return err
		}
		if status != "published" && status != "archived" {
			return apiErr("form_not_draft", http.StatusConflict) // drafts are edited with PATCH
		}
		var shared []Option
		_ = json.Unmarshal(sharedRaw, &shared)
		ex := cur.Explanation
		if in.Explanation != nil {
			ex = json.RawMessage(jsonOr(in.Explanation, "{}"))
		}
		var exMap map[string]string
		_ = json.Unmarshal(ex, &exMap)
		next := BundleItem{Number: cur.Number, Type: cur.Type, Stem: cur.Stem, Data: cur.Data, Key: in.Key, Explanation: exMap}
		if errs := validateItem("item", next, BundleGroup{SharedOptions: shared}); len(errs) > 0 {
			return &apiError{code: "bad_bundle", status: http.StatusUnprocessableEntity, extra: map[string]any{"errors": errs}}
		}
		if _, err := tx.Exec(r.Context(), "update exam_item_keys set key = $2, explanation = $3 where item_id = $1",
			id, string(canonicalKey(in.Key)), string(ex)); err != nil {
			return err
		}
		before, _ := json.Marshal(map[string]any{"key": cur.Key})
		after, _ := json.Marshal(map[string]any{"key": json.RawMessage(canonicalKey(in.Key))})
		if _, err := tx.Exec(r.Context(), `insert into exam_item_reviews (item_id, actor_id, action, before, after, note)
			values ($1, $2, 'errata', $3, $4, $5)`, id, u.ID, string(before), string(after), in.Note); err != nil {
			return err
		}
		if err := enqueue(r.Context(), tx, "rescore_item", id); err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), "select count(*) from exam_responses where item_id = $1", id).Scan(&n); err != nil {
			return err
		}
		item, err = adminItemByID(r.Context(), tx, id)
		return err
	})
	if err != nil {
		respond(w, r, "errata", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"item": item, "rescoring": n})
}

type examPatch struct {
	IsLive *bool           `json:"is_live"`
	Tools  json.RawMessage `json:"tools"`
}

// patchExam: PATCH /api/admin/exams/{code} — per-exam rollout (is_live) and tool defaults.
func patchExam(w http.ResponseWriter, r *http.Request, u *auth.User) {
	code := r.PathValue("code")
	var in examPatch
	if err := httpx.Decode(r, &in, 8<<10); err != nil {
		bad(w, r)
		return
	}
	if len(in.Tools) > 0 {
		var m map[string]any
		if json.Unmarshal(in.Tools, &m) != nil {
			bad(w, r)
			return
		}
	}
	var out map[string]any
	err := db.WithUser(r.Context(), u.ID, func(tx pgx.Tx) error {
		var live bool
		var tools json.RawMessage
		var toolsArg any
		if len(in.Tools) > 0 {
			toolsArg = string(in.Tools)
		}
		err := tx.QueryRow(r.Context(), `update exams set is_live = coalesce($2, is_live), tools = coalesce($3::jsonb, tools)
			where code = $1 returning is_live, tools`, code, in.IsLive, toolsArg).Scan(&live, &tools)
		if err != nil {
			return err
		}
		out = map[string]any{"exam": map[string]any{"code": code, "is_live": live, "tools": tools}}
		return nil
	})
	if isNoRows(err) {
		httpx.Error(w, r, http.StatusNotFound, "not_found", httpx.MsgNotFound)
		return
	}
	if err != nil {
		internal(w, r, "patch exam", err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}
