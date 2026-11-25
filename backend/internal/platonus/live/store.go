package live

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

// Kinds of snapshots, in the order the data endpoint lists them.
const (
	KindCard         = "card"
	KindTranscript   = "transcript"
	KindExams        = "exams"
	KindGradebook    = "gradebook"
	KindIUP          = "iup"
	KindCalendar     = "calendar"
	KindApplications = "applications"
	// KindNames: subject names in kk/ru/en (Names)
	KindNames = "names"
)

// Kinds lists every snapshot kind.
var Kinds = []string{KindCard, KindTranscript, KindExams, KindGradebook, KindIUP, KindCalendar, KindApplications, KindNames}

// Snapshot is one stored answer.
type Snapshot struct {
	Data        json.RawMessage `json:"data"`
	FetchedAt   time.Time       `json:"fetchedAt"`
	SemesterKey *string         `json:"semesterKey,omitempty"`
}

// saveSnapshot replaces the student's row of that kind. The link row must exist (foreign key): a student who
// disconnected meanwhile simply has nothing written.
func saveSnapshot(ctx context.Context, userID int64, kind string, v any, semesterKey string) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	var sk any
	if semesterKey != "" {
		sk = semesterKey
	}
	return db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `insert into platonus_snapshots (user_id, kind, data, semester_key, fetched_at)
			select $1, $2, $3::jsonb, $4, now() where exists (select 1 from platonus_links where user_id = $1)
			on conflict (user_id, kind) do update set data = excluded.data, semester_key = excluded.semester_key, fetched_at = now()`,
			userID, kind, string(b), sk)
		return err
	})
}

// loadSnapshots reads every stored kind of the student (as the student: RLS).
func loadSnapshots(ctx context.Context, userID int64) (map[string]Snapshot, error) {
	out := map[string]Snapshot{}
	err := db.WithUser(ctx, userID, func(tx pgx.Tx) error {
		// other terms' gradebooks ('gradebook:<year>:<term>') are served by GET /api/me/platonus/gradebook only
		rows, err := tx.Query(ctx, `select kind, data, fetched_at, semester_key from platonus_snapshots where user_id = $1 and kind not like 'gradebook:%'`, userID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var k string
			var s Snapshot
			if err := rows.Scan(&k, &s.Data, &s.FetchedAt, &s.SemesterKey); err != nil {
				return err
			}
			out[k] = s
		}
		return rows.Err()
	})
	return out, err
}

// loadOne decodes one stored kind into v; false when there is none.
func loadOne(ctx context.Context, userID int64, kind string, v any) (bool, error) {
	var b []byte
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select data from platonus_snapshots where user_id = $1 and kind = $2`, userID, kind).Scan(&b)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal(b, v)
}

// syncState is a student's platonus_sync row.
type syncState struct {
	DailyAt     *time.Time `json:"dailyAt"`
	SemesterAt  *time.Time `json:"semesterAt"`
	SemesterKey *string    `json:"semesterKey"`
	Status      *string    `json:"status"`
	Error       *string    `json:"error"`
	Running     bool       `json:"running"`
}

func loadState(ctx context.Context, userID int64) (syncState, error) {
	var s syncState
	var running *time.Time
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select daily_at, semester_at, semester_key, last_status, last_error, running_since
			from platonus_sync where user_id = $1`, userID).Scan(&s.DailyAt, &s.SemesterAt, &s.SemesterKey, &s.Status, &s.Error, &running)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return s, nil
	}
	s.Running = running != nil && time.Since(*running) < claimTTL
	return s, err
}

// claimTTL: a claim older than this belongs to a run that died (process restart); it may be taken over.
const claimTTL = 10 * time.Minute

// errBusy: another sync of this student is running.
var errBusy = errors.New("platonus: sync already running")

// claim marks the student's sync as running; errBusy when a live claim exists, pgx.ErrNoRows when the student has
// no link.
func claim(ctx context.Context, userID int64) error {
	var ok bool
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `insert into platonus_sync (user_id) select $1 where exists (select 1 from platonus_links where user_id = $1)
			on conflict (user_id) do nothing`, userID); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `update platonus_sync set running_since = now(), updated_at = now()
			where user_id = $1 and (running_since is null or running_since < now() - make_interval(secs => $2))
			returning true`, userID, claimTTL.Seconds()).Scan(&ok)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		var linked bool
		_ = db.Tx(ctx, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `select exists (select 1 from platonus_links where user_id = $1)`, userID).Scan(&linked)
		})
		if !linked {
			return pgx.ErrNoRows
		}
		return errBusy
	}
	return err
}

// finish releases the claim and records the outcome (status + short codes) and which cadences ran.
func finish(ctx context.Context, userID int64, status string, codes []string, daily bool, semesterKey string) {
	ctx = context.WithoutCancel(ctx)
	var errText any
	if len(codes) > 0 {
		s := ""
		for i, c := range codes {
			if i > 0 {
				s += ","
			}
			s += c
		}
		errText = s
	}
	var sk any
	if semesterKey != "" {
		sk = semesterKey
	}
	_ = db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update platonus_sync set running_since = null, last_status = $2, last_error = $3, updated_at = now(),
			daily_at = case when $4 then now() else daily_at end,
			semester_at = case when $5::text is not null then now() else semester_at end,
			semester_key = coalesce($5, semester_key)
			where user_id = $1`, userID, status, errText, daily, sk)
		return err
	})
}

// sessionLock takes a session-level advisory lock on a dedicated pooled connection and keeps it until release is
// called (across transactions and Platonus calls). false: someone else holds it (release is a no-op then).
func sessionLock(ctx context.Context, key string) (bool, func(), error) {
	pool, err := db.Pool(ctx)
	if err != nil {
		return false, nil, err
	}
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return false, nil, err
	}
	var ok bool
	if err := conn.QueryRow(ctx, `select pg_try_advisory_lock(hashtextextended($1, 0))`, key).Scan(&ok); err != nil {
		conn.Release()
		return false, nil, err
	}
	if !ok {
		conn.Release()
		return false, func() {}, nil
	}
	return true, func() {
		uctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if _, err := conn.Exec(uctx, `select pg_advisory_unlock(hashtextextended($1, 0))`, key); err != nil {
			_ = conn.Conn().Close(uctx) // a lock that could not be released must not stay on a pooled connection
		}
		conn.Release()
	}, nil
}

// loadSnap reads one stored kind with its time; false when there is none.
func loadSnap(ctx context.Context, userID int64, kind string) (Snapshot, bool, error) {
	var s Snapshot
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select data, fetched_at from platonus_snapshots where user_id = $1 and kind = $2`, userID, kind).Scan(&s.Data, &s.FetchedAt)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return s, false, nil
	}
	return s, err == nil, err
}
