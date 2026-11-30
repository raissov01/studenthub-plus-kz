package printshop

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

const (
	orphanAfter    = 24 * time.Hour
	purgeBatchSize = 100
)

// RetentionResult counts newly expired jobs and files whose removal was acknowledged.
type RetentionResult struct {
	Jobs    int `json:"jobs"`
	Files   int `json:"files"`
	Orphans int `json:"orphans"`
}

// Retain expires closed jobs after the shop's retention period (ten minutes for
// cancelled jobs) and unplaced uploads after a day, then drains pending removals.
func Retain(ctx context.Context) (RetentionResult, error) {
	jobs, expireErr := expireFiles(ctx)
	res, purgeErr := purgeDeletedFiles(ctx, nil)
	res.Jobs = jobs
	return res, errors.Join(expireErr, purgeErr)
}

func expireFiles(ctx context.Context) (int, error) {
	now := Now()
	var jobs []int64
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `update print_jobs j set files_deleted_at = now()
			from print_shops s where s.id = j.shop_id and j.files_deleted_at is null and j.closed_at is not null
			  and (j.closed_at < $1::timestamptz - make_interval(days => s.retention_days::int) or (j.status = 'cancelled' and j.closed_at < $1::timestamptz - interval '10 minutes'))
			returning j.id`, now)
		if err != nil {
			return err
		}
		jobs, err = pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		for _, id := range jobs {
			if err := event(ctx, tx, id, nil, "system", "files_deleted", nil); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `update print_files set deleted_at = now()
			where deleted_at is null and (job_id = any($1) or (job_id is null and created_at < $2))`,
			jobs, now.Add(-orphanAfter))
		return err
	})
	if err != nil {
		return 0, err
	}
	return len(jobs), nil
}

type deletedFile struct {
	ID       int64
	Name     string
	Unplaced bool
}

// purgeDeletedFiles claims committed tombstones in batches. A failed unlink
// stays pending. If acknowledgement rolls back, an absent file can be acknowledged
// in the next pass. Keeping the row reserves its storage name.
func purgeDeletedFiles(ctx context.Context, onlyID *int64) (RetentionResult, error) {
	var res RetentionResult
	var failures []error
	var afterID int64
	for {
		var scanned, files, unplaced int
		err := db.Tx(ctx, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `select id, file_name, job_id is null from print_files
				where deleted_at is not null and removed_at is null and id > $1
				  and ($2::bigint is null or id = $2)
				order by id limit $3 for update skip locked`, afterID, onlyID, purgeBatchSize)
			if err != nil {
				return err
			}
			pending, err := pgx.CollectRows(rows, pgx.RowToStructByPos[deletedFile])
			if err != nil {
				return err
			}
			scanned = len(pending)
			removed := make([]int64, 0, scanned)
			for _, f := range pending {
				afterID = f.ID
				if err := removeFile(f.Name); err != nil {
					failures = append(failures, fmt.Errorf("remove print file %d: %w", f.ID, err))
					continue
				}
				removed = append(removed, f.ID)
				if f.Unplaced {
					unplaced++
				}
			}
			files = len(removed) - unplaced
			if len(removed) == 0 {
				return nil
			}
			_, err = tx.Exec(ctx, `update print_files set removed_at = clock_timestamp() where id = any($1)`, removed)
			return err
		})
		if err != nil {
			return res, errors.Join(append(failures, err)...)
		}
		res.Files += files
		res.Orphans += unplaced
		if scanned < purgeBatchSize {
			return res, errors.Join(failures...)
		}
	}
}
