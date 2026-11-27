package exam

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// Disclaimer is the code the result screen turns into "Unofficial estimate. SIVA is not affiliated with the test owners."
const Disclaimer = "estimate_unofficial"

// finishedAttempt loads an attempt for the result/review routes: the owner (or a site admin) and only once the
// attempt is finished; keys never leave the server before that (403 not_finished). The row is locked FOR UPDATE
// even on these GETs because expireDue may finalise the attempt first (lazy auto-submit), and it must not race the
// cron or a submit doing the same.
func finishedAttempt(ctx context.Context, tx pgx.Tx, id int64, u *auth.User) (*attemptRow, error) {
	a, err := lockAttempt(ctx, tx, id, true)
	if isNoRows(err) || (err == nil && a.UserID != u.ID && u.Role != "admin") {
		return nil, apiErr("attempt_not_found", http.StatusNotFound)
	}
	if err != nil {
		return nil, err
	}
	if err := expireDue(ctx, tx, a); err != nil {
		return nil, err
	}
	if a.Status == "in_progress" {
		return nil, apiErr("not_finished", http.StatusForbidden)
	}
	return a, nil
}

type scoreView struct {
	Section    string          `json:"section"`
	Source     string          `json:"source"`
	Status     string          `json:"status"`
	Raw        *float64        `json:"raw"`
	RawMax     *float64        `json:"raw_max"`
	Scaled     *float64        `json:"scaled"`
	ScaledLow  *float64        `json:"scaled_low"`
	ScaledHigh *float64        `json:"scaled_high"`
	Criteria   json.RawMessage `json:"criteria"`
	Domains    json.RawMessage `json:"domains"`
	Estimate   bool            `json:"estimate"`
}

// result: GET /api/exam/attempts/{id}/result — score summary; every number is labelled an estimate.
func result(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := pathID(r, "id")
	if !ok {
		fail(w, r, "attempt_not_found", http.StatusNotFound)
		return
	}
	var out map[string]any
	err := db.Tx(r.Context(), func(tx pgx.Tx) error {
		a, err := finishedAttempt(r.Context(), tx, id, u)
		if err != nil {
			return err
		}
		rows, err := tx.Query(r.Context(), `select s.section_kind, s.source, s.status, s.raw::float8, s.raw_max::float8,
				s.scaled::float8, s.scaled_low::float8, s.scaled_high::float8, s.criteria, s.domains
			from exam_scores s left join exam_sections sec on sec.form_id = $2 and sec.kind = s.section_kind
			where s.attempt_id = $1 order by coalesce(sec.position, 99), s.source`, a.ID, a.FormID)
		if err != nil {
			return err
		}
		defer rows.Close()
		scores := []scoreView{}
		var overall *scoreView
		pending := []string{}
		for rows.Next() {
			var s scoreView
			if err := rows.Scan(&s.Section, &s.Source, &s.Status, &s.Raw, &s.RawMax, &s.Scaled, &s.ScaledLow, &s.ScaledHigh,
				&s.Criteria, &s.Domains); err != nil {
				return err
			}
			s.Estimate = true
			if s.Status == "pending" {
				pending = append(pending, s.Section)
			}
			if s.Section == "overall" {
				c := s
				overall = &c
				continue
			}
			scores = append(scores, s)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		// answers accepted after a deadline (offline grace) are flagged on the result, never silently counted
		var lateAccepted int
		if err := tx.QueryRow(r.Context(), "select count(*) from exam_events where attempt_id = $1 and kind = 'late_sync_accepted'",
			a.ID).Scan(&lateAccepted); err != nil {
			return err
		}
		out = map[string]any{
			"attempt": map[string]any{"id": a.ID, "form_id": a.FormID, "form_title": a.FormTitle, "mode": a.Mode,
				"status": a.Status, "started_at": a.StartedAt, "finished_at": a.FinishedAt,
				"late_sync_accepted": lateAccepted},
			"exam": a.ExamCode, "scoring_kind": a.ScoringKind, "scores": scores, "overall": overall,
			"pending": pending, "disclaimer": Disclaimer,
		}
		return nil
	})
	if err != nil {
		respond(w, r, "result", err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

type reviewRow struct {
	ItemID  int64           `json:"item_id"`
	Number  int             `json:"number"`
	Section string          `json:"section"`
	Type    string          `json:"type"`
	Your    json.RawMessage `json:"your"`
	Correct json.RawMessage `json:"correct"`
	OK      *bool           `json:"ok"`
	Credit  *float64        `json:"credit"`
	Marked  bool            `json:"marked"`
	MS      int             `json:"ms"`
	Domain  string          `json:"domain"`
	Skipped bool            `json:"skipped"`
}

// review: GET /api/exam/attempts/{id}/review?filter=wrong|marked|skipped&section=&domain= — the S23 table.
func review(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := pathID(r, "id")
	if !ok || httpx.HasNUL(r) {
		fail(w, r, "attempt_not_found", http.StatusNotFound)
		return
	}
	q := r.URL.Query()
	filter, section, domain := q.Get("filter"), q.Get("section"), q.Get("domain")
	rowsOut := []reviewRow{}
	err := db.Tx(r.Context(), func(tx pgx.Tx) error {
		a, err := finishedAttempt(r.Context(), tx, id, u)
		if err != nil {
			return err
		}
		rows, err := tx.Query(r.Context(), `select i.id, i.number, s.kind, i.type, x.value, k.key, x.is_correct, x.credit::float8,
				coalesce(x.marked, false), coalesce(x.time_spent_ms, 0), i.domain
			from exam_module_runs r
			join exam_sections s on s.id = r.section_id
			join exam_items i on i.module_id = r.module_id
			join exam_item_keys k on k.item_id = i.id
			left join exam_responses x on x.attempt_id = r.attempt_id and x.item_id = i.id
			where r.attempt_id = $1 and r.started_at is not null and ($2 = '' or s.kind = $2) and ($3 = '' or i.domain = $3)
			order by r.position, i.position`, a.ID, section, domain)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var x reviewRow
			var key []byte
			if err := rows.Scan(&x.ItemID, &x.Number, &x.Section, &x.Type, &x.Your, &key, &x.OK, &x.Credit, &x.Marked, &x.MS, &x.Domain); err != nil {
				return err
			}
			x.Correct = keyAnswer(key)
			x.Skipped = len(x.Your) == 0 || string(x.Your) == "null"
			switch filter {
			case "wrong":
				if x.OK == nil || *x.OK {
					continue
				}
			case "marked":
				if !x.Marked {
					continue
				}
			case "skipped":
				if !x.Skipped {
					continue
				}
			}
			rowsOut = append(rowsOut, x)
		}
		return rows.Err()
	})
	if err != nil {
		respond(w, r, "review", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"rows": rowsOut})
}

// keyAnswer turns a stored key into what the review shows as "correct".
func keyAnswer(raw []byte) json.RawMessage {
	var k Key
	_ = json.Unmarshal(raw, &k)
	var v any
	switch {
	case k.Answer != "":
		v = k.Answer
	case len(k.Answers) > 0:
		v = k.Answers
	case len(k.Accept) > 0:
		v = k.Accept
	default:
		return json.RawMessage("null")
	}
	b, _ := json.Marshal(v)
	return b
}

// reviewItem: GET /api/exam/attempts/{id}/review/items/{itemId}?lang= — one item with my response, the key and
// the rationale (lang first, English as well).
func reviewItem(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok1 := pathID(r, "id")
	itemID, ok2 := pathID(r, "itemId")
	if !ok1 || !ok2 {
		fail(w, r, "item_not_found", http.StatusNotFound)
		return
	}
	lang := r.URL.Query().Get("lang")
	if lang != "kk" && lang != "ru" && lang != "en" {
		lang = httpx.Lang(r)
	}
	var out map[string]any
	err := db.Tx(r.Context(), func(tx pgx.Tx) error {
		a, err := finishedAttempt(r.Context(), tx, id, u)
		if err != nil {
			return err
		}
		var it ItemView
		var data, key, expl []byte
		var groupInstr string
		var section string
		err = tx.QueryRow(r.Context(), `select i.id, i.group_id, i.position, i.number, i.number_span, i.type, i.stem, i.data,
				i.stimulus_id, i.points::float8, k.key, k.explanation, g.instructions, s.kind
			from exam_module_runs r
			join exam_sections s on s.id = r.section_id
			join exam_items i on i.module_id = r.module_id
			join exam_groups g on g.id = i.group_id
			join exam_item_keys k on k.item_id = i.id
			where r.attempt_id = $1 and r.started_at is not null and i.id = $2`, a.ID, itemID).Scan(&it.ID, &it.GroupID, &it.Position, &it.Number,
			&it.NumberSpan, &it.Type, &it.Stem, &data, &it.StimulusID, &it.Points, &key, &expl, &groupInstr, &section)
		if isNoRows(err) {
			return apiErr("item_not_found", http.StatusNotFound)
		}
		if err != nil {
			return err
		}
		it.Data = playerData(data)
		var resp map[string]any
		var value json.RawMessage
		var marked bool
		var elim []string
		var ms int
		var credit *float64
		var correct *bool
		err = tx.QueryRow(r.Context(), `select value, marked, eliminated, time_spent_ms, credit::float8, is_correct
			from exam_responses where attempt_id = $1 and item_id = $2`, a.ID, itemID).Scan(&value, &marked, &elim, &ms, &credit, &correct)
		if err != nil && !isNoRows(err) {
			return err
		}
		if err == nil {
			resp = map[string]any{"value": value, "marked": marked, "eliminated": elim, "time_spent_ms": ms,
				"credit": credit, "ok": correct}
		}
		var stim any
		if it.StimulusID != nil {
			var s StimulusView
			if err := tx.QueryRow(r.Context(), "select id, kind, title, body_html, audio_parts from exam_stimuli where id = $1",
				*it.StimulusID).Scan(&s.ID, &s.Kind, &s.Title, &s.BodyHTML, &s.Parts); err == nil {
				stim = s
			}
		}
		var ex map[string]json.RawMessage
		_ = json.Unmarshal(expl, &ex)
		text := func(l string) string {
			var s string
			_ = json.Unmarshal(ex[l], &s)
			return s
		}
		explanation := map[string]any{"lang": lang, "text": text(lang), "en": text("en")}
		if explanation["text"] == "" {
			explanation["text"], explanation["lang"] = text("en"), "en"
		}
		if opts, ok := ex["options"]; ok {
			explanation["options"] = opts
		}
		out = map[string]any{"item": it, "section": section, "instructions": groupInstr, "stimulus": stim,
			"response": resp, "key": keyAnswer(key), "explanation": explanation, "location": ex["location"],
			"annotations": []any{}}
		return nil
	})
	if err != nil {
		respond(w, r, "review item", err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}
