package exam

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// MaxImportBytes caps POST /api/admin/exam/imports (the proxy in front needs the same limit: docs/exam-sim.md).
const MaxImportBytes = 64 << 20

// ImportStats is what an import reports and stores on the batch.
type ImportStats struct {
	Items    int      `json:"items"`
	Flagged  int      `json:"flagged"`
	Sections int      `json:"sections"`
	Warnings []string `json:"warnings"`
}

// ParseBundle decodes a bundle strictly (unknown fields are errors: a typo must not silently drop a key).
func ParseBundle(raw []byte) (*Bundle, error) {
	if bytes.Contains(raw, []byte(`\u0000`)) {
		return nil, httpx.ErrNUL
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var b Bundle
	if err := dec.Decode(&b); err != nil {
		return nil, err
	}
	return &b, nil
}

// Import writes a validated bundle as a new draft form inside tx (runs as the admin under RLS, or as the owner in
// tools/tests). Items with qa_flags start as 'flagged' with one exam_item_reviews 'flag' row carrying the reasons;
// all others start as 'draft'. Nothing in the bundle can mark a key as checked.
func Import(ctx context.Context, tx pgx.Tx, b *Bundle, actor *int64) (int64, ImportStats, error) {
	st := ImportStats{Warnings: []string{}}
	var examID int64
	if err := tx.QueryRow(ctx, "select id from exams where code = $1", b.Exam).Scan(&examID); err != nil {
		return 0, st, err
	}
	var version int
	if err := tx.QueryRow(ctx, "select coalesce(max(version), 0) + 1 from exam_forms where slug = $1", b.Form.Slug).Scan(&version); err != nil {
		return 0, st, err
	}
	if version > 1 {
		st.Warnings = append(st.Warnings, "slug exists: imported as a new version")
	}
	access := b.Form.Access
	if access == "" {
		access = "free"
	}
	cfg := []byte(b.Form.Config)
	if len(cfg) == 0 {
		cfg = []byte("{}")
	}
	var formID int64
	err := tx.QueryRow(ctx, `insert into exam_forms (exam_id, slug, version, title, kind, source, rights_note, access,
			description, config, created_by)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) returning id`,
		examID, b.Form.Slug, version, strings.TrimSpace(b.Form.Title), b.Form.Kind, b.Form.Source,
		strings.TrimSpace(b.Form.RightsNote), access, jsonOr(b.Form.Description, "{}"), string(cfg), actor).Scan(&formID)
	if err != nil {
		return 0, st, err
	}
	total := 0
	for si, s := range b.Sections {
		var secID int64
		tools := []byte(s.Tools)
		if len(tools) == 0 {
			tools = []byte("{}")
		}
		if err := tx.QueryRow(ctx, `insert into exam_sections (form_id, position, kind, title, directions, adaptive,
				break_after_sec, tools) values ($1, $2, $3, $4, $5, $6, $7, $8) returning id`,
			formID, si+1, s.Kind, strings.TrimSpace(s.Title), jsonOr(s.Directions, "{}"), s.Adaptive, s.BreakAfterSec,
			string(tools)).Scan(&secID); err != nil {
			return 0, st, err
		}
		st.Sections++
		for _, m := range s.Modules {
			count := 0
			for _, g := range m.Groups {
				count += len(g.Items)
			}
			var modID int64
			if err := tx.QueryRow(ctx, `insert into exam_modules (section_id, form_id, stage, variant, duration_sec,
					review_sec, question_count) values ($1, $2, $3, $4, $5, $6, $7) returning id`,
				secID, formID, m.Stage, m.Variant, m.DurationSec, m.ReviewSec, count).Scan(&modID); err != nil {
				return 0, st, err
			}
			stims := map[string]int64{}
			for _, sm := range m.Stimuli {
				var id int64
				if err := tx.QueryRow(ctx, `insert into exam_stimuli (form_id, module_id, kind, title, body_html)
					values ($1, $2, $3, $4, $5) returning id`, formID, modID, sm.Kind, sm.Title, sm.BodyHTML).Scan(&id); err != nil {
					return 0, st, err
				}
				stims[sm.Ref] = id
			}
			pos := 0
			for gi, g := range m.Groups {
				var stim *int64
				if id, ok := stims[g.Stimulus]; ok {
					stim = &id
				}
				part := g.PartNo
				if part == 0 {
					part = 1
				}
				shared, _ := json.Marshal(nonNil(g.SharedOptions))
				var groupID int64
				if err := tx.QueryRow(ctx, `insert into exam_groups (module_id, form_id, position, part_no, stimulus_id,
						layout, instructions, template_html, shared_options, options_reuse)
					values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) returning id`,
					modID, formID, gi+1, part, stim, g.Layout, g.Instructions, g.TemplateHTML, string(shared), g.OptionsReuse).Scan(&groupID); err != nil {
					return 0, st, err
				}
				for _, it := range g.Items {
					pos++
					total++
					if err := insertItem(ctx, tx, formID, modID, groupID, stim, pos, it, actor); err != nil {
						return 0, st, err
					}
					if len(it.QAFlags) > 0 {
						st.Flagged++
					}
				}
			}
		}
	}
	st.Items = total
	if _, err := tx.Exec(ctx, "update exam_forms set item_count = $2 where id = $1", formID, total); err != nil {
		return 0, st, err
	}
	return formID, st, nil
}

func insertItem(ctx context.Context, tx pgx.Tx, formID, modID, groupID int64, stim *int64, pos int, it BundleItem, actor *int64) error {
	span := it.NumberSpan
	if span == 0 {
		span = 1
	}
	points := float64(1)
	if it.Type == "mcq_multi" {
		points = float64(span)
	}
	if it.Points != nil {
		points = *it.Points
	}
	scored := true
	if it.Scored != nil {
		scored = *it.Scored
	}
	data := []byte("{}")
	if len(it.Data) > 0 && string(it.Data) != "null" {
		var d ItemData // re-marshal through the allow-list struct: only player fields are stored
		_ = json.Unmarshal(it.Data, &d)
		data, _ = json.Marshal(d)
	}
	flags := it.QAFlags
	if flags == nil {
		flags = []string{}
	}
	slices.Sort(flags)
	flags = slices.Compact(flags)
	status := "draft"
	if len(flags) > 0 {
		status = "flagged"
	}
	var itemID int64
	if err := tx.QueryRow(ctx, `insert into exam_items (form_id, module_id, group_id, position, number, number_span, type,
			stem, data, stimulus_id, points, scored, domain, skill, difficulty, source_ref, review_status, qa_flags)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18) returning id`,
		formID, modID, groupID, pos, it.Number, span, it.Type, it.Stem, string(data), stim, points, scored, it.Domain, it.Skill,
		it.Difficulty, it.SourceRef, status, flags).Scan(&itemID); err != nil {
		return err
	}
	key := string(canonicalKey(it.Key))
	if _, err := tx.Exec(ctx, "insert into exam_item_keys (item_id, form_id, key, explanation) values ($1, $2, $3, $4)",
		itemID, formID, key, jsonOr(it.Explanation, "{}")); err != nil {
		return err
	}
	if len(flags) > 0 && actor != nil {
		reasons := make([]string, 0, len(flags))
		for _, f := range flags {
			if r := it.QAReasons[f]; r != "" {
				reasons = append(reasons, f+": "+r)
			} else {
				reasons = append(reasons, f)
			}
		}
		note := strings.Join(reasons, "; ")
		if len([]rune(note)) > 1000 {
			note = string([]rune(note)[:1000])
		}
		after, _ := json.Marshal(map[string]any{"flags": flags})
		if _, err := tx.Exec(ctx, `insert into exam_item_reviews (item_id, actor_id, action, after, note)
			values ($1, $2, 'flag', $3, $4)`, itemID, *actor, string(after), note); err != nil {
			return err
		}
	}
	return nil
}

// canonicalKey keeps only the known key fields.
func canonicalKey(raw json.RawMessage) []byte {
	var k Key
	_ = json.Unmarshal(raw, &k)
	out, _ := json.Marshal(k)
	return out
}

func jsonOr(v map[string]string, empty string) string {
	if len(v) == 0 {
		return empty
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// importBundle: POST /api/admin/exam/imports. Body = bundle.json (application/json) or multipart field "file".
// Validates everything first (422 bad_bundle with the full error list), then creates the draft form in one tx.
func importBundle(w http.ResponseWriter, r *http.Request, u *auth.User) {
	raw, err := readBundleBody(r)
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			fail(w, r, "bundle_too_large", http.StatusRequestEntityTooLarge)
			return
		}
		bad(w, r)
		return
	}
	b, err := ParseBundle(raw)
	if err != nil {
		writeBundleErrors(w, r, []BundleError{{Path: "", Code: "bad_json: " + clip(err.Error(), 200)}})
		return
	}
	if errs := ValidateBundle(b); len(errs) > 0 {
		writeBundleErrors(w, r, errs)
		return
	}
	var batchID, formID int64
	var st ImportStats
	uid := u.ID
	err = db.WithUser(r.Context(), u.ID, func(tx pgx.Tx) error {
		var e error
		formID, st, e = Import(r.Context(), tx, b, &uid)
		if e != nil {
			return e
		}
		stats, _ := json.Marshal(st)
		return tx.QueryRow(r.Context(), `insert into exam_import_batches (exam_id, form_id, source_kind, status, stats, created_by)
			select id, $2, $3, 'committed', $4, $5 from exams where code = $1 returning id`,
			b.Exam, formID, sourceKind(b), string(stats), u.ID).Scan(&batchID)
	})
	if err != nil {
		if code, _ := pgCode(err); code == "23505" {
			fail(w, r, "form_exists", http.StatusConflict)
			return
		}
		respond(w, r, "import", err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"batch_id": batchID, "form_id": formID, "stats": st})
}

func sourceKind(b *Bundle) string {
	if b.Form.Source == "mynew_port" && b.Exam == "nuet" {
		return "mynew_nuet"
	}
	if b.Form.Source == "mynew_port" {
		return "mynew_ielts"
	}
	return "bundle_json"
}

func readBundleBody(r *http.Request) ([]byte, error) {
	body := http.MaxBytesReader(nil, r.Body, MaxImportBytes)
	ct, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if ct == "multipart/form-data" && params["boundary"] != "" {
		r.Body = body
		mr, err := r.MultipartReader()
		if err != nil {
			return nil, err
		}
		for {
			p, err := mr.NextPart()
			if err != nil {
				return nil, err
			}
			if p.FormName() == "file" {
				return io.ReadAll(p)
			}
		}
	}
	return io.ReadAll(body)
}

func writeBundleErrors(w http.ResponseWriter, r *http.Request, errs []BundleError) {
	if len(errs) > 200 {
		errs = errs[:200]
	}
	m := msgs["bad_bundle"]
	text := m.KK
	if httpx.Lang(r) == "ru" {
		text = m.RU
	}
	httpx.JSON(w, http.StatusUnprocessableEntity, map[string]any{
		"error":  map[string]string{"code": "bad_bundle", "message": text},
		"errors": errs,
	})
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
