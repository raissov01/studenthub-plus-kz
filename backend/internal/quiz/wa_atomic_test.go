package quiz

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/quizjob"
)

// Run the quiz writer in a real server transaction. finishErr models a failure
// between creating the result and recording its delivery in the job tables.
func atomicQuizContext(finishErr error) context.Context {
	return quizjob.WithCommit(ctxb(), func(ctx context.Context, write quizjob.Write) (quizjob.Result, error) {
		var result quizjob.Result
		err := db.Tx(ctx, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `select set_config('app.user_id','9001',true)`); err != nil {
				return err
			}
			var role string
			if err := tx.QueryRow(ctx, `select current_user`).Scan(&role); err != nil {
				return err
			}
			var err error
			result, err = write(ctx, tx)
			if err != nil {
				return err
			}
			var restored bool
			if err := tx.QueryRow(ctx, `select current_user::text = $1 and current_setting('app.user_id') = '9001'`, role).Scan(&restored); err != nil {
				return err
			}
			if !restored {
				return errors.New("quiz writer did not restore job identity")
			}
			return finishErr
		})
		return result, err
	})
}

func TestWAAtomicDraftRollbackRetryAndQuota(t *testing.T) {
	uid := newUser(t)
	t.Setenv("QUIZ_AI_DAILY_UNITS", "3")
	const cost = 3
	key := 1
	qs := []Question{{Type: TMCQ, Prompt: "  Which answer?  ", Options: []string{"A", "B"}, CorrectIndex: &key}}
	opts := GenOptions{Title: "Owner's draft", Lang: "en"}
	save := func(ctx context.Context) (WAResult, error) {
		return saveWADraft(ctx, uid, opts, "Generated", "ai_topic", qs, cost)
	}
	usage := func() int {
		return count(t, "select coalesce(sum(units),0) from quiz_ai_usage where user_id = $1", uid)
	}
	drafts := func() int { return count(t, "select count(*) from quizzes where user_id = $1", uid) }
	jobCtx := atomicQuizContext(nil)
	checkBudget := func(ctx context.Context) (bool, *httptest.ResponseRecorder) {
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/quiz", nil)
		w := httptest.NewRecorder()
		return waChargeOrFail(w, req, &auth.User{ID: uid}, cost), w
	}
	if ok, _ := checkBudget(jobCtx); !ok || usage() != 0 {
		t.Fatal("durable budget check should allow generation without charging")
	}
	canceled, cancel := context.WithCancel(jobCtx)
	cancel()
	if ok, w := checkBudget(canceled); ok || w.Code != http.StatusInternalServerError {
		t.Fatalf("unavailable budget read allowed generation: %d", w.Code)
	}
	lost := errors.New("delivery failed after draft insert")
	if result, err := save(atomicQuizContext(lost)); !errors.Is(err, lost) || result.URL != "" || usage() != 0 || drafts() != 0 {
		t.Fatalf("failed write left a result, draft, or charge: %+v %v", result, err)
	}
	result, err := save(jobCtx)
	if err != nil || result.Count != len(qs) || usage() != cost || drafts() != 1 {
		t.Fatalf("retry did not create one draft and charge: %+v %v", result, err)
	}
	var id int64
	if _, err := fmt.Sscanf(result.URL, "/quiz/%d/edit", &id); err != nil {
		t.Fatal(err)
	}
	meta, err := loadMeta(ctxb(), id, uid)
	if err != nil || !meta.IsMine || !meta.IsDraft || meta.Visibility != "private" || meta.Title != opts.Title || meta.Source != "ai_topic" {
		t.Fatalf("wrong durable draft: %+v %v", meta, err)
	}
	if n := count(t, `select count(*) from quiz_questions q join quiz_answer_keys k on k.question_id=q.id where q.quiz_id=$1 and q.prompt='Which answer?'`, id); n != 1 {
		t.Fatal("normalized question or answer key missing")
	}
	waRefund(jobCtx, uid, cost)
	if ok, w := checkBudget(jobCtx); ok || w.Code != 429 || errCode(w) != "ai_daily" {
		t.Fatalf("exhausted budget allowed generation: %d", w.Code)
	}
	// The same quota holds if another request consumed the balance after preflight.
	if _, err := save(jobCtx); !errors.Is(err, errDaily) || usage() != cost || drafts() != 1 {
		t.Fatalf("final budget check left excess charge or draft: %v", err)
	}
}

func TestWAAtomicGuestRollbackRetryAndReload(t *testing.T) {
	uid := newUser(t)
	t.Setenv("QUIZ_AI_DAILY_UNITS", "5")
	ctx := ctxb()
	if err := db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `create table quiz_test_guest_artifacts(code text primary key, owner text, data bytea, expires timestamptz)`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	oldSave, oldLoad := SaveGuestArtifactTx, LoadGuestArtifact
	t.Cleanup(func() {
		SaveGuestArtifactTx, LoadGuestArtifact = oldSave, oldLoad
		if err := db.Tx(ctx, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `drop table quiz_test_guest_artifacts`)
			return err
		}); err != nil {
			t.Error(err)
		}
	})
	var code string
	SaveGuestArtifactTx = func(ctx context.Context, tx pgx.Tx, owner, key string, data []byte, expires time.Time) error {
		code = key
		_, err := tx.Exec(ctx, `insert into quiz_test_guest_artifacts values ($1,$2,$3,$4)`, key, owner, data, expires)
		return err
	}
	LoadGuestArtifact = func(code string) ([]byte, error) {
		var data []byte
		err := db.QueryRow(ctx, `select data from quiz_test_guest_artifacts where code=$1 and expires>now()`, code).Scan(&data)
		return data, err
	}
	cached := func(code string) bool {
		guestQuizzes.Lock()
		defer guestQuizzes.Unlock()
		_, ok := guestQuizzes.items[code]
		return ok
	}
	const cost = 2
	owner := strings.Repeat("a", 24)
	key := 0
	qs := []Question{{ID: 4321, Type: TMCQ, Prompt: "  First? ", Options: []string{"A", "B"}, CorrectIndex: &key}}
	save := func(ctx context.Context, qs []Question) (WAResult, error) {
		return rememberWAGuest(ctx, owner, "Topic", "ai_topic", qs, uid, cost)
	}
	artifacts := func() int { return count(t, `select count(*) from quiz_test_guest_artifacts`) }
	lost := errors.New("delivery failed after guest insert")
	if result, err := save(atomicQuizContext(lost), qs); !errors.Is(err, lost) || result.URL != "" || len(code) != 32 {
		t.Fatalf("expected rolled-back guest insert: %+v %v", result, err)
	}
	if _, ok := getGuest(code); ok || cached(code) || artifacts() != 0 || usedToday(ctx, uid) != 0 {
		t.Fatal("rolled-back guest capability or charge survived")
	}
	if _, err := save(atomicQuizContext(nil), []Question{{Type: TMCQ}}); err == nil || artifacts() != 0 || usedToday(ctx, uid) != 0 {
		t.Fatal("invalid guest quiz was materialized or charged")
	}
	result, err := save(atomicQuizContext(nil), qs)
	if err != nil || result.URL != "/quiz/guest/"+code || result.Count != 1 || cached(code) || artifacts() != 1 || usedToday(ctx, uid) != cost {
		t.Fatalf("retry should create one persistent guest capability and charge: %+v %v", result, err)
	}
	guest, ok := getGuest(code)
	if !ok || guest.owner != owner || guest.meta.Title != "Topic" || len(guest.questions) != 1 || guest.questions[0].ID != 1 ||
		guest.questions[0].Prompt != "First?" || guest.questions[0].CorrectIndex == nil || *guest.questions[0].CorrectIndex != key {
		t.Fatalf("guest reload lost normalized questions or answer key: %+v", guest)
	}
	anonymous, err := rememberWAGuest(atomicQuizContext(nil), owner, "Import", "document", qs, 0, 0)
	if err != nil || anonymous.Count != 1 || anonymous.URL == result.URL || cached(code) || artifacts() != 2 || usedToday(ctx, uid) != cost {
		t.Fatalf("anonymous job should persist a separate guest link without an account charge: %+v %v", anonymous, err)
	}
}
