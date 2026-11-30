package quiz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/quizjob"
)

// SaveGuestArtifactTx writes the encrypted quiz with the durable job's transaction.
var SaveGuestArtifactTx func(ctx context.Context, tx pgx.Tx, owner, code string, data []byte, expires time.Time) error

// Durable jobs check the budget before model calls and debit it at final commit.
func waChargeOrFail(w http.ResponseWriter, r *http.Request, u *auth.User, cost int) bool {
	if _, durable := quizjob.From(r.Context()); !durable {
		return chargeOrFail(w, r, u, cost)
	}
	used, err := dailyUsage(r.Context(), u.ID)
	if err == nil && (cost < 0 || cost > dailyUnits()-used) {
		err = errDaily
	}
	return reportCharge(w, r, err)
}

func waRefund(ctx context.Context, uid int64, cost int) {
	if _, durable := quizjob.From(ctx); !durable && cost > 0 {
		refund(uid, cost)
	}
}

func commitWA(ctx context.Context, commit quizjob.Commit, uid int64, cost int, write quizjob.Write) (WAResult, error) {
	saved, err := commit(ctx, func(ctx context.Context, tx pgx.Tx) (quizjob.Result, error) {
		if cost < 0 || (cost > 0 && uid <= 0) {
			return quizjob.Result{}, errors.New("invalid quiz charge")
		}
		if cost > 0 {
			if err := chargeTx(ctx, tx, uid, cost); err != nil {
				return quizjob.Result{}, err
			}
		}
		return write(ctx, tx)
	})
	if err != nil {
		return WAResult{}, err
	}
	return WAResult{URL: saved.URL, Count: saved.Count}, nil
}

func saveWADraft(ctx context.Context, uid int64, o GenOptions, title, source string, qs []Question, cost int) (WAResult, error) {
	commit, durable := quizjob.From(ctx)
	if !durable {
		id, err := saveDraft(ctx, uid, o, title, source, qs)
		if err != nil {
			return WAResult{}, err
		}
		return WAResult{URL: fmt.Sprintf("/quiz/%d/edit", id), Count: len(qs)}, nil
	}
	return commitWA(ctx, commit, uid, cost, func(ctx context.Context, tx pgx.Tx) (quizjob.Result, error) {
		id, err := saveDraftTx(ctx, tx, uid, o, title, source, qs)
		if err != nil {
			return quizjob.Result{}, err
		}
		return quizjob.Result{URL: fmt.Sprintf("/quiz/%d/edit", id), Count: len(qs)}, nil
	})
}

// Quiz and media writes run under the same owner RLS policies as synchronous
// saves. The job needs its original server privileges to record the delivery.
func saveDraftTx(ctx context.Context, tx pgx.Tx, uid int64, o GenOptions, title, source string, qs []Question) (int64, error) {
	in, err := draftInput(o, title, qs)
	if err != nil {
		return 0, err
	}
	var role, user string
	if err := tx.QueryRow(ctx, `select current_setting('role'), coalesce(current_setting('app.user_id',true),'')`).Scan(&role, &user); err != nil {
		return 0, err
	}
	const setIdentity = `select set_config('app.user_id', $1, true), set_config('role', $2, true)`
	if _, err := tx.Exec(ctx, setIdentity, itoa(uid), "app_user"); err != nil {
		return 0, err
	}
	id, err := insertQuiz(ctx, tx, uid, in, source, nil)
	if err != nil {
		return 0, err // the job rolls back
	}
	_, err = tx.Exec(ctx, setIdentity, user, role)
	return id, err
}

func rememberWAGuest(ctx context.Context, owner, title, source string, qs []Question, uid int64, cost int) (WAResult, error) {
	commit, durable := quizjob.From(ctx)
	if !durable {
		return rememberGuest(owner, title, source, qs)
	}
	return commitWA(ctx, commit, uid, cost, func(ctx context.Context, tx pgx.Tx) (quizjob.Result, error) {
		if SaveGuestArtifactTx == nil {
			return quizjob.Result{}, errors.New("durable guest artifact store unavailable")
		}
		stored, _, err := prepareWAGuest(owner, title, source, qs)
		if err != nil {
			return quizjob.Result{}, err
		}
		data, err := json.Marshal(stored)
		if err != nil {
			return quizjob.Result{}, err
		}
		code := randomCode(32, alnum)
		if err := SaveGuestArtifactTx(ctx, tx, owner, code, data, stored.Created.Add(guestTTL)); err != nil {
			return quizjob.Result{}, err
		}
		return quizjob.Result{URL: "/quiz/guest/" + code, Count: len(stored.Questions)}, nil
	})
}

func prepareWAGuest(owner, title, source string, questions []Question) (storedGuestQuiz, int, error) {
	if len(questions) == 0 || len(questions) > MaxQuestions {
		return storedGuestQuiz{}, 0, errType
	}
	qs := make([]Question, 0, len(questions))
	for i, q := range questions {
		n, err := Normalize(q, i+1)
		if err != nil {
			return storedGuestQuiz{}, 0, err
		}
		n.ID = int64(i + 1)
		qs = append(qs, n)
	}
	raw, err := json.Marshal(qs)
	if err != nil {
		return storedGuestQuiz{}, 0, err
	}
	if len(raw) > 8<<20 {
		return storedGuestQuiz{}, 0, errType
	}
	now := time.Now()
	meta := Meta{Title: title, Visibility: "private", Source: source, QuestionCount: len(qs), TimePerQuestion: 30, CreatedAt: now}
	return storedGuestQuiz{Owner: owner, Meta: meta, Questions: qs, Created: now}, len(raw), nil
}
