package wabot

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/quizjob"
)

func lockAgentJob(ctx context.Context, tx pgx.Tx, j claimedAgentJob) error {
	var locked bool
	err := tx.QueryRow(ctx, `update wa_agent_jobs set lease_until=least(expires_at,clock_timestamp()+$3::interval)
		where id=$1::uuid and `+activeLease+` returning true`, j.ID, j.Token, agentLease).Scan(&locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return errAgentLease
	}
	return err
}

func durableQuizURL(path string, userID int64) bool {
	if code, guest := strings.CutPrefix(path, "/quiz/guest/"); guest {
		return agentCapability.MatchString(code)
	}
	id, prefix := strings.CutPrefix(path, "/quiz/")
	id, suffix := strings.CutSuffix(id, "/edit")
	n, err := strconv.ParseInt(id, 10, 64)
	return userID > 0 && prefix && suffix && err == nil && n > 0 && strconv.FormatInt(n, 10) == id
}

// The job row lock is acquired before charge or quiz persistence. A cancelled,
// expired or already completed claim never reaches Write. A failed result
// validation or outbox insert rolls back the charge and the quiz together.
func commitAgentQuiz(ctx context.Context, s Settings, j claimedAgentJob, job agentQuizJob, write quizjob.Write) (quizjob.Result, error) {
	// An owned 300-question draft can insert 600 question/key rows. Allow the
	// existing persistence path most of one renewed lease to finish.
	ctx, cancel := context.WithTimeout(ctx, 75*time.Second)
	defer cancel()
	var result quizjob.Result
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		if err := lockAgentJob(ctx, tx, j); err != nil {
			return err
		}
		// A long generation can outlive the consent/account check at claim time.
		if j.UserID != 0 {
			if !privateOn() {
				return errors.New("private quiz feature unavailable")
			}
			var authorized bool
			err := tx.QueryRow(ctx, `select exists(select 1 from users u
				where u.id=$1 and u.deleted_at is null and u.consent_at is not null
				and not exists(select 1 from user_blocks b where b.user_id=u.id))`, j.UserID).Scan(&authorized)
			if err != nil {
				return err
			}
			if !authorized {
				return errors.New("quiz account unavailable")
			}
		}
		var err error
		result, err = write(ctx, tx)
		if err != nil {
			return err
		}
		if result.Count != job.Request.Count || !durableQuizURL(result.URL, j.UserID) {
			return errors.New("invalid durable quiz result")
		}
		message := formatAgentQuiz(QuizResult{URL: result.URL, Count: result.Count}, job.Action)
		replies := agentQuizReplies(message)
		if len(replies) == 0 {
			return errors.New("empty durable quiz result")
		}
		return finishAgentJobTx(ctx, tx, s, j, replies, "completed")
	})
	if err != nil {
		return quizjob.Result{}, err
	}
	return result, nil
}

func finishAgentJob(ctx context.Context, s Settings, j claimedAgentJob, replies []Reply, status string) error {
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		if err := lockAgentJob(ctx, tx, j); err != nil {
			return err
		}
		return finishAgentJobTx(ctx, tx, s, j, replies, status)
	})
	if errors.Is(err, errAgentLease) {
		return nil
	}
	return err
}

// The caller holds the active job's row lock in tx.
func finishAgentJobTx(ctx context.Context, tx pgx.Tx, s Settings, j claimedAgentJob, replies []Reply, status string) error {
	var result string
	var first *string
	if len(replies) > 0 {
		var err error
		result, err = sealAgentData(s, "result/"+j.ID, j.ChatHash, replies, 256<<10)
		if err != nil {
			return err
		}
	}
	for _, r := range replies {
		if r.Text == "" || utf8.RuneCountInString(r.Text) > 4000 {
			return errors.New("invalid agent delivery length")
		}
		enc, err := sealAgentData(s, "delivery/"+j.ID, j.ChatHash, r.Text, 16<<10)
		if err != nil {
			return err
		}
		var id string
		err = tx.QueryRow(ctx, `insert into wa_outbox(chat_enc,agent_job_id,agent_body_enc)
			values($1,$2::uuid,$3) returning id::text`, j.ChatEnc, j.ID, enc).Scan(&id)
		if err != nil {
			return err
		}
		if first == nil {
			first = &id
		}
	}
	tag, err := tx.Exec(ctx, `update wa_agent_jobs set status=$3,result_enc=$4,outbox_id=$5::uuid,
		request_enc='',checkpoint_enc='',lease_token=null,lease_until=null,updated_at=now()
		where id=$1::uuid and `+activeLease, j.ID, j.Token, status, result, first)
	if err == nil && tag.RowsAffected() != 1 {
		return errAgentLease
	}
	return err
}
