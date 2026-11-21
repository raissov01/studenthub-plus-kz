package exam

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// attemptRow is exam_attempts plus what the engine needs from the form.
type attemptRow struct {
	ID            int64
	UserID        int64
	FormID        int64
	ExamID        int64
	ExamCode      string
	ScoringKind   string
	Mode          string
	Status        string
	ActiveSession string
	LastSeq       int64
	BreakEndsAt   *time.Time
	Settings      json.RawMessage
	ScaleVersion  int
	StartedAt     time.Time
	FinishedAt    *time.Time
	Grace         int
	FormTitle     string
}

// lockAttempt reads (and row-locks with forUpdate) an attempt in the owner tx. Submit, sync, start and the cron all
// lock the attempt row first, so they serialise per attempt.
func lockAttempt(ctx context.Context, tx pgx.Tx, id int64, forUpdate bool) (*attemptRow, error) {
	q := `select a.id, a.user_id, a.form_id, a.exam_id, e.code, e.scoring_kind, a.mode, a.status, a.active_session::text,
			a.last_seq, a.break_ends_at, a.settings, a.scale_version, a.started_at, a.finished_at, f.config, f.title
		from exam_attempts a join exam_forms f on f.id = a.form_id join exams e on e.id = a.exam_id where a.id = $1`
	if forUpdate {
		q += " for update of a"
	}
	var a attemptRow
	var cfg []byte
	err := tx.QueryRow(ctx, q, id).Scan(&a.ID, &a.UserID, &a.FormID, &a.ExamID, &a.ExamCode, &a.ScoringKind, &a.Mode,
		&a.Status, &a.ActiveSession, &a.LastSeq, &a.BreakEndsAt, &a.Settings, &a.ScaleVersion, &a.StartedAt,
		&a.FinishedAt, &cfg, &a.FormTitle)
	if err != nil {
		return nil, err
	}
	a.Grace = graceOf(cfg)
	return &a, nil
}

// ownAttempt locks the caller's attempt: 404 for someone else's (no existence oracle).
func ownAttempt(ctx context.Context, tx pgx.Tx, id, uid int64, forUpdate bool) (*attemptRow, error) {
	a, err := lockAttempt(ctx, tx, id, forUpdate)
	if isNoRows(err) || (err == nil && a.UserID != uid) {
		return nil, apiErr("attempt_not_found", http.StatusNotFound)
	}
	return a, err
}

var reUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// sessionOf reads the tab session id: the X-Exam-Session header, else the body's session_id.
func sessionOf(r *http.Request, body string) string {
	s := strings.TrimSpace(r.Header.Get(SessionHeader))
	if s == "" {
		s = strings.TrimSpace(body)
	}
	return strings.ToLower(s)
}

// checkWriter refuses a write from a tab that is not the attempt's active session (409 session_taken) and a write
// into a finished attempt (409 attempt_closed).
func checkWriter(a *attemptRow, session string) error {
	if a.Status != "in_progress" {
		return apiErr("attempt_closed", http.StatusConflict)
	}
	if !reUUID.MatchString(session) || !strings.EqualFold(session, a.ActiveSession) {
		return apiErr("session_taken", http.StatusConflict)
	}
	return nil
}

// runRow is one exam_module_runs row with its section.
type runRow struct {
	ID            int64      `json:"id"`
	Position      int        `json:"position"`
	ModuleID      int64      `json:"module_id"`
	SectionID     int64      `json:"section_id"`
	SectionKind   string     `json:"section_kind"`
	SectionTitle  string     `json:"section_title"`
	SectionPos    int        `json:"-"`
	BreakAfterSec int        `json:"-"`
	Stage         int        `json:"stage"`
	Variant       string     `json:"-"`
	Status        string     `json:"status"`
	DurationSec   *int       `json:"duration_sec"`
	ReviewSec     int        `json:"review_sec"`
	Questions     int        `json:"questions"`
	StartedAt     *time.Time `json:"started_at"`
	DeadlineAt    *time.Time `json:"deadline_at"`
	WritableUntil *time.Time `json:"writable_until"`
	SubmittedAt   *time.Time `json:"submitted_at"`
	AttemptID     int64      `json:"-"`
	LastContactAt *time.Time `json:"-"`
	LastElapsedMS int64      `json:"-"`
}

const runCols = `r.id, r.position, r.module_id, r.section_id, s.kind, s.title, s.position, s.break_after_sec, m.stage, m.variant,
	r.status, m.duration_sec, m.review_sec, m.question_count, r.started_at, r.deadline_at, r.writable_until, r.submitted_at,
	r.attempt_id, r.last_contact_at, r.last_elapsed_ms`

const runFrom = ` from exam_module_runs r join exam_modules m on m.id = r.module_id join exam_sections s on s.id = r.section_id `

func scanRun(row pgx.Row) (*runRow, error) {
	var x runRow
	err := row.Scan(&x.ID, &x.Position, &x.ModuleID, &x.SectionID, &x.SectionKind, &x.SectionTitle, &x.SectionPos,
		&x.BreakAfterSec, &x.Stage, &x.Variant, &x.Status, &x.DurationSec, &x.ReviewSec, &x.Questions, &x.StartedAt,
		&x.DeadlineAt, &x.WritableUntil, &x.SubmittedAt, &x.AttemptID, &x.LastContactAt, &x.LastElapsedMS)
	return &x, err
}

func runsOf(ctx context.Context, tx pgx.Tx, attemptID int64) ([]*runRow, error) {
	rows, err := tx.Query(ctx, "select "+runCols+runFrom+"where r.attempt_id = $1 order by r.position", attemptID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*runRow
	for rows.Next() {
		x, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func runByID(ctx context.Context, tx pgx.Tx, runID int64) (*runRow, error) {
	return scanRun(tx.QueryRow(ctx, "select "+runCols+runFrom+"where r.id = $1", runID))
}

func terminal(status string) bool {
	return status == "submitted" || status == "expired" || status == "skipped"
}

// expireDue is the lazy auto-submit: active runs past writable_until become 'expired' and are graded; when nothing
// is left to sit, the attempt is finalised. The caller holds the attempt row lock.
func expireDue(ctx context.Context, tx pgx.Tx, a *attemptRow) error {
	_, err := expireDueN(ctx, tx, a)
	return err
}

// expireDueN is expireDue that also reports how many runs it expired (the cron counts runs, not attempts).
func expireDueN(ctx context.Context, tx pgx.Tx, a *attemptRow) (int, error) {
	if a.Status != "in_progress" {
		return 0, nil
	}
	rows, err := tx.Query(ctx, `update exam_module_runs set status = 'expired', submitted_at = coalesce(deadline_at, now())
		where attempt_id = $1 and status = 'active' and writable_until < now() returning id`, a.ID)
	if err != nil {
		return 0, err
	}
	var expired []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		expired = append(expired, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, id := range expired {
		if _, err := gradeRun(ctx, tx, a.ID, id); err != nil {
			return 0, err
		}
		if _, err := tx.Exec(ctx, `insert into exam_events (attempt_id, run_id, kind, data) values ($1, $2, 'time_up', '{"by":"server"}')`,
			a.ID, id); err != nil {
			return 0, err
		}
	}
	if len(expired) == 0 {
		return 0, nil
	}
	var open bool
	if err := tx.QueryRow(ctx, `select exists (select 1 from exam_module_runs where attempt_id = $1 and status in ('pending', 'active'))`,
		a.ID).Scan(&open); err != nil {
		return 0, err
	}
	if !open {
		return len(expired), finalize(ctx, tx, a, "scored")
	}
	return len(expired), nil
}

// finalize closes an attempt: pending runs → skipped, an active run is graded and submitted, scores are computed.
// status is 'scored' (finish, last run done) or 'abandoned' (give up, idle).
func finalize(ctx context.Context, tx pgx.Tx, a *attemptRow, status string) error {
	if a.Status != "in_progress" {
		return nil
	}
	if _, err := tx.Exec(ctx, "update exam_module_runs set status = 'skipped' where attempt_id = $1 and status = 'pending'", a.ID); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `update exam_module_runs set status = 'submitted', submitted_at = now()
		where attempt_id = $1 and status = 'active' returning id`, a.ID)
	if err != nil {
		return err
	}
	var active []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		active = append(active, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range active {
		if _, err := gradeRun(ctx, tx, a.ID, id); err != nil {
			return err
		}
	}
	if err := computeScores(ctx, tx, a); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "update exam_attempts set status = $2, finished_at = now() where id = $1", a.ID, status); err != nil {
		return err
	}
	a.Status = status
	return nil
}
