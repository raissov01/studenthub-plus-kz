package live

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/legacy"
)

func init() {
	me.RegisterExport("platonusGradeHistory", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, `select year,term,subject,group_code,column_name,old_value,new_value,observed_at from platonus_grade_changes where user_id=app_user_id() order by observed_at`)
	})
}

// observeGradebook records only changed entered marks. Its own baseline is locked so repeated reads do not
// duplicate changes or consume the separate daily notification baseline. The first import is never "all new".
func observeGradebook(ctx context.Context, uid int64, next Gradebook) error {
	return db.Tx(ctx, func(tx pgx.Tx) error {
		return observeGradebookTx(ctx, tx, uid, next)
	})
}

func observeGradebookTx(ctx context.Context, tx pgx.Tx, uid int64, next Gradebook) error {
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	now := Now().UTC()
	_, err = tx.Exec(ctx, `insert into platonus_grade_observations(user_id,year,term,data,tracking_since,observed_at) values($1,$2,$3,$4::jsonb,$5,$5) on conflict do nothing`, uid, next.Year, next.Term, string(raw), now)
	if err != nil {
		return err
	}
	var oldRaw []byte
	var observed time.Time
	if err := tx.QueryRow(ctx, `select data,observed_at from platonus_grade_observations where user_id=$1 and year=$2 and term=$3 for update`, uid, next.Year, next.Term).Scan(&oldRaw, &observed); err != nil {
		return err
	}
	if now.Before(observed) {
		return nil
	}
	var old Gradebook
	if err := json.Unmarshal(oldRaw, &old); err != nil {
		return err
	}
	for _, c := range legacy.DiffGradebook(old.toLegacy(), next.toLegacy()) {
		if c.Derived || !markOf(c.New).Set() {
			continue
		}
		if _, err := tx.Exec(ctx, `insert into platonus_grade_changes(user_id,year,term,subject,group_code,column_name,old_value,new_value,observed_at) values($1,$2,$3,$4,$5,$6,$7,$8,$9)`, uid, next.Year, next.Term, c.Subject, c.Group, c.Column, c.Old, c.New, now); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `update platonus_grade_observations set data=$4::jsonb,observed_at=$5 where user_id=$1 and year=$2 and term=$3`, uid, next.Year, next.Term, string(raw), now)
	return err
}

type GradeChange struct {
	Subject, Group, Column, Old, New string
	ObservedAt                       time.Time
}

// WAGradeHistory reads one linked student's own changes in a half-open local-day interval. No model, notification
// or official application is involved. The timestamp is observation time; Platonus does not provide assignment dates.
func WAGradeHistory(ctx context.Context, uid int64, year, term int, from, to time.Time) ([]GradeChange, time.Time, error) {
	if !On() {
		return nil, time.Time{}, ErrOff
	}
	var changes []GradeChange
	var since time.Time
	err := db.WithUser(ctx, uid, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `select tracking_since from platonus_grade_observations where user_id=app_user_id() and year=$1 and term=$2`, year, term).Scan(&since)
		if err == pgx.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `select subject,group_code,column_name,old_value,new_value,observed_at from platonus_grade_changes where user_id=app_user_id() and year=$1 and term=$2 and observed_at >= $3 and observed_at < $4 order by observed_at desc,id desc`, year, term, from, to)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c GradeChange
			if err := rows.Scan(&c.Subject, &c.Group, &c.Column, &c.Old, &c.New, &c.ObservedAt); err != nil {
				return err
			}
			changes = append(changes, c)
		}
		return rows.Err()
	})
	return changes, since, err
}
