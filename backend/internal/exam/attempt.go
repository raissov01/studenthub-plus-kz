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
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/ratelimit"
)

type createIn struct {
	Mode       string  `json:"mode"`
	SectionIDs []int64 `json:"section_ids"`
	Agreed     bool    `json:"agreed"`
	SessionID  string  `json:"session_id"`
}

type planRun struct {
	RunID       int64  `json:"run_id"`
	SectionKind string `json:"section_kind"`
	SectionID   int64  `json:"section_id"`
	Stage       int    `json:"stage"`
	Minutes     int    `json:"minutes"`
	Questions   int    `json:"questions"`
	Status      string `json:"status"`
}

// createAttempt: POST /api/exam/forms/{id}/attempts — the attempt plus one pending run per stage-1 module of the
// plan; one open attempt per form (409 attempt_in_progress with its id).
func createAttempt(w http.ResponseWriter, r *http.Request, u *auth.User) {
	formID, ok := pathID(r, "id")
	if !ok {
		fail(w, r, "form_not_found", http.StatusNotFound)
		return
	}
	if u.NeedsConsent() {
		fail(w, r, "consent_required", http.StatusForbidden)
		return
	}
	var in createIn
	if err := httpx.Decode(r, &in, 16<<10); err != nil || !in.Agreed || len(in.SectionIDs) > 10 {
		bad(w, r)
		return
	}
	session := sessionOf(r, in.SessionID)
	if !reUUID.MatchString(session) {
		bad(w, r)
		return
	}
	if in.Mode == "" {
		in.Mode = "full"
	}
	if !slices.Contains([]string{"full", "section", "preview"}, in.Mode) || (in.Mode == "section") != (len(in.SectionIDs) > 0) {
		bad(w, r)
		return
	}
	var attemptID int64
	var plan []planRun
	err := db.Tx(r.Context(), func(tx pgx.Tx) error {
		var examID int64
		var status, kind string
		var live bool
		err := tx.QueryRow(r.Context(), `select f.exam_id, f.status, f.kind, e.is_live from exam_forms f join exams e on e.id = f.exam_id
			where f.id = $1`, formID).Scan(&examID, &status, &kind, &live)
		if isNoRows(err) || (err == nil && status != "published") {
			return apiErr("form_not_found", http.StatusNotFound)
		}
		if err != nil {
			return err
		}
		if !live && u.Role != "admin" {
			return apiErr("exam_not_live", http.StatusNotFound)
		}
		if (in.Mode == "preview") != (kind == "preview") {
			return apiErr("bad_request", http.StatusBadRequest)
		}
		var open int64
		err = tx.QueryRow(r.Context(), "select id from exam_attempts where user_id = $1 and form_id = $2 and status = 'in_progress'",
			u.ID, formID).Scan(&open)
		if err == nil {
			return &apiError{code: "attempt_in_progress", status: http.StatusConflict, extra: map[string]any{"attempt_id": open}}
		}
		if !isNoRows(err) {
			return err
		}
		secs, err := sectionsOf(r.Context(), tx, formID, true)
		if err != nil {
			return err
		}
		var picked []sectionOverview
		for _, s := range secs {
			if in.Mode != "section" || slices.Contains(in.SectionIDs, s.ID) {
				picked = append(picked, s)
			}
		}
		if len(picked) == 0 || (in.Mode == "section" && len(picked) != len(in.SectionIDs)) {
			return apiErr("bad_request", http.StatusBadRequest)
		}
		// the daily budget counts only starts that would succeed (form valid, no open attempt)
		if ok, _ := ratelimit.Allow(r.Context(), "exam:att:"+strconv.FormatInt(u.ID, 10), config.Int("EXAM_ATTEMPTS_PER_DAY", 10), 24*time.Hour); !ok {
			return apiErr("too_many_attempts", http.StatusTooManyRequests)
		}
		err = tx.QueryRow(r.Context(), `insert into exam_attempts (user_id, form_id, exam_id, mode, active_session, scale_version)
			values ($1, $2, $3, $4, $5::uuid, 1) returning id`, u.ID, formID, examID, in.Mode, session).Scan(&attemptID)
		if code, _ := pgCode(err); code == "23505" {
			return apiErr("attempt_in_progress", http.StatusConflict)
		}
		if err != nil {
			return err
		}
		pos := 0
		for _, s := range picked {
			for _, m := range s.Modules {
				if m.Stage != 1 {
					continue
				}
				pos++
				var runID int64
				if err := tx.QueryRow(r.Context(), `insert into exam_module_runs (attempt_id, module_id, section_id, position)
					values ($1, $2, $3, $4) returning id`, attemptID, m.ID, s.ID, pos).Scan(&runID); err != nil {
					return err
				}
				min := 0
				if m.DurationSec != nil {
					min = *m.DurationSec / 60
				}
				plan = append(plan, planRun{runID, s.Kind, s.ID, m.Stage, min, m.Questions, "pending"})
			}
		}
		return nil
	})
	if err != nil {
		respond(w, r, "create attempt", err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"attempt_id": attemptID, "plan": plan, "server_now": serverNow()})
}

type responseView struct {
	ItemID     int64           `json:"item_id"`
	RunID      int64           `json:"run_id"`
	Value      json.RawMessage `json:"value"`
	Marked     bool            `json:"marked"`
	Eliminated []string        `json:"eliminated"`
	TimeMS     int             `json:"time_spent_ms"`
}

// stateOf builds the resumable state (S20). Content of the current run is read under RLS as the student.
func stateOf(ctx context.Context, tx pgx.Tx, a *attemptRow) (map[string]any, *runRow, error) {
	runs, err := runsOf(ctx, tx, a.ID)
	if err != nil {
		return nil, nil, err
	}
	var current *runRow
	for _, x := range runs {
		if x.Status == "active" {
			current = x
			break
		}
	}
	resp := []responseView{}
	rows, err := tx.Query(ctx, `select item_id, run_id, value, marked, eliminated, time_spent_ms from exam_responses
		where attempt_id = $1 order by item_id`, a.ID)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var x responseView
		if err := rows.Scan(&x.ItemID, &x.RunID, &x.Value, &x.Marked, &x.Eliminated, &x.TimeMS); err != nil {
			rows.Close()
			return nil, nil, err
		}
		resp = append(resp, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	if runs == nil {
		runs = []*runRow{}
	}
	return map[string]any{
		"attempt": map[string]any{"id": a.ID, "form_id": a.FormID, "form_title": a.FormTitle, "exam": a.ExamCode,
			"mode": a.Mode, "status": a.Status, "started_at": a.StartedAt, "finished_at": a.FinishedAt,
			"break_ends_at": a.BreakEndsAt},
		"runs":        runs,
		"responses":   resp,
		"annotations": []any{},
		"settings":    a.Settings,
		"last_seq":    a.LastSeq,
	}, current, nil
}

// attemptState: GET /api/exam/attempts/{id} — everything a reloaded tab needs; runs the lazy expiry first.
func attemptState(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := pathID(r, "id")
	if !ok {
		fail(w, r, "attempt_not_found", http.StatusNotFound)
		return
	}
	var out map[string]any
	var current *runRow
	var serverAt time.Time
	err := db.Tx(r.Context(), func(tx pgx.Tx) error {
		var err error
		if serverAt, err = dbNow(r.Context(), tx); err != nil {
			return err
		}
		a, err := ownAttempt(r.Context(), tx, id, u.ID, true)
		if err != nil {
			return err
		}
		if err := expireDue(r.Context(), tx, a); err != nil {
			return err
		}
		out, current, err = stateOf(r.Context(), tx, a)
		if err == nil {
			out["session_ok"] = sessionOf(r, "") == a.ActiveSession
		}
		return err
	})
	if err != nil {
		respond(w, r, "attempt state", err)
		return
	}
	if current != nil {
		c, err := contentAsUser(r.Context(), u.ID, current.ModuleID)
		if err != nil {
			internal(w, r, "attempt content", err)
			return
		}
		out["current"] = map[string]any{"run": current, "content": c}
	}
	out["server_now"] = fmtNow(serverAt)
	httpx.JSON(w, http.StatusOK, out)
}

func contentAsUser(ctx context.Context, uid, moduleID int64) (*Content, error) {
	var c *Content
	err := db.WithUser(ctx, uid, func(tx pgx.Tx) error {
		var err error
		c, err = loadContent(ctx, tx, moduleID)
		return err
	})
	return c, err
}

type sessionIn struct {
	SessionID string `json:"session_id"`
}

// takeover: POST /api/exam/attempts/{id}/takeover — this tab becomes the writer; the other one gets 409s.
func takeover(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := pathID(r, "id")
	if !ok {
		fail(w, r, "attempt_not_found", http.StatusNotFound)
		return
	}
	var in sessionIn
	if err := httpx.Decode(r, &in, 4<<10); err != nil {
		bad(w, r)
		return
	}
	session := sessionOf(r, in.SessionID)
	if !reUUID.MatchString(session) {
		bad(w, r)
		return
	}
	err := db.Tx(r.Context(), func(tx pgx.Tx) error {
		a, err := ownAttempt(r.Context(), tx, id, u.ID, true)
		if err != nil {
			return err
		}
		if a.Status != "in_progress" {
			return apiErr("attempt_closed", http.StatusConflict)
		}
		if session == a.ActiveSession {
			return nil
		}
		if _, err := tx.Exec(r.Context(), "update exam_attempts set active_session = $2::uuid, session_seen_at = now() where id = $1",
			a.ID, session); err != nil {
			return err
		}
		_, err = tx.Exec(r.Context(), "insert into exam_events (attempt_id, kind, data) values ($1, 'takeover', '{}')", a.ID)
		return err
	})
	if err != nil {
		respond(w, r, "takeover", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true, "server_now": serverNow()})
}

type settingsIn struct {
	TextSize *string `json:"text_size"`
	Contrast *string `json:"contrast"`
}

// settings: PATCH /api/exam/attempts/{id}/settings — text size / contrast (S27).
func settings(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := pathID(r, "id")
	if !ok {
		fail(w, r, "attempt_not_found", http.StatusNotFound)
		return
	}
	var in settingsIn
	if err := httpx.Decode(r, &in, 4<<10); err != nil ||
		(in.TextSize != nil && !slices.Contains([]string{"regular", "large", "xlarge"}, *in.TextSize)) ||
		(in.Contrast != nil && !slices.Contains([]string{"bw", "wb", "yb"}, *in.Contrast)) {
		bad(w, r)
		return
	}
	var out json.RawMessage
	err := db.Tx(r.Context(), func(tx pgx.Tx) error {
		a, err := ownAttempt(r.Context(), tx, id, u.ID, true)
		if err != nil {
			return err
		}
		if err := checkWriter(a, sessionOf(r, "")); err != nil {
			return err
		}
		patch := map[string]string{}
		if in.TextSize != nil {
			patch["text_size"] = *in.TextSize
		}
		if in.Contrast != nil {
			patch["contrast"] = *in.Contrast
		}
		b, _ := json.Marshal(patch)
		return tx.QueryRow(r.Context(), "update exam_attempts set settings = settings || $2::jsonb where id = $1 returning settings",
			a.ID, string(b)).Scan(&out)
	})
	if err != nil {
		respond(w, r, "settings", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"settings": out, "server_now": serverNow()})
}

// abandon: POST /api/exam/attempts/{id}/abandon — give up; the rest is skipped and a partial score kept.
func abandon(w http.ResponseWriter, r *http.Request, u *auth.User) {
	closeAttempt(w, r, u, "abandoned")
}

// finish: POST /api/exam/attempts/{id}/finish — after the last run (or "finish test" in section mode).
func finish(w http.ResponseWriter, r *http.Request, u *auth.User) {
	closeAttempt(w, r, u, "scored")
}

func closeAttempt(w http.ResponseWriter, r *http.Request, u *auth.User, status string) {
	id, ok := pathID(r, "id")
	if !ok {
		fail(w, r, "attempt_not_found", http.StatusNotFound)
		return
	}
	var final string
	err := db.Tx(r.Context(), func(tx pgx.Tx) error {
		a, err := ownAttempt(r.Context(), tx, id, u.ID, true)
		if err != nil {
			return err
		}
		if err := expireDue(r.Context(), tx, a); err != nil {
			return err
		}
		if a.Status != "in_progress" { // idempotent: already closed
			final = a.Status
			return nil
		}
		if err := checkWriter(a, sessionOf(r, "")); err != nil {
			return err
		}
		if err := finalize(r.Context(), tx, a, status); err != nil {
			return err
		}
		final = a.Status
		return nil
	})
	if err != nil {
		respond(w, r, "close attempt", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"status": final, "result_url": "/sim/a/" + strconv.FormatInt(id, 10) + "/result",
		"server_now": serverNow()})
}

// history: GET /api/exam/attempts?exam=&cursor= — my attempts newest first, unfinished included.
func history(w http.ResponseWriter, r *http.Request, u *auth.User) {
	if httpx.HasNUL(r) {
		bad(w, r)
		return
	}
	exam := r.URL.Query().Get("exam")
	cursor, _ := strconv.ParseInt(r.URL.Query().Get("cursor"), 10, 64)
	type row struct {
		ID        int64      `json:"id"`
		FormID    int64      `json:"form_id"`
		FormTitle string     `json:"form_title"`
		Exam      string     `json:"exam"`
		Mode      string     `json:"mode"`
		Status    string     `json:"status"`
		StartedAt time.Time  `json:"started_at"`
		Finished  *time.Time `json:"finished_at"`
		Headline  *float64   `json:"headline_score"`
	}
	items := []row{}
	// owner tx with an explicit user filter: an archived form or a paused exam must not hide past attempts
	err := db.Tx(r.Context(), func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `select a.id, a.form_id, f.title, e.code, a.mode, a.status, a.started_at, a.finished_at,
				(select s.scaled::float8 from exam_scores s where s.attempt_id = a.id and s.section_kind = 'overall' and s.source = 'auto')
			from exam_attempts a join exam_forms f on f.id = a.form_id join exams e on e.id = a.exam_id
			where a.user_id = $3 and ($1 = '' or e.code = $1) and ($2 = 0 or a.id < $2)
			order by a.id desc limit 21`, exam, cursor, u.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var x row
			if err := rows.Scan(&x.ID, &x.FormID, &x.FormTitle, &x.Exam, &x.Mode, &x.Status, &x.StartedAt, &x.Finished, &x.Headline); err != nil {
				return err
			}
			items = append(items, x)
		}
		return rows.Err()
	})
	if err != nil {
		internal(w, r, "history", err)
		return
	}
	var next *int64
	if len(items) > 20 {
		items = items[:20]
		n := items[19].ID
		next = &n
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items, "next": next})
}
