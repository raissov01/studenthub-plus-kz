package wabot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/quizjob"
)

func TestAgentJobUncommittedResultCannotPublish(t *testing.T) {
	f := newAgentJobFixture(t, 40, 0)
	orig := CreateQuiz
	t.Cleanup(func() { CreateQuiz = orig })
	CreateQuiz = func(context.Context, *auth.User, QuizRequest) QuizResult {
		return QuizResult{URL: "/quiz/guest/ABCDEFGHJKLMNPQRSTUVWXYZabcdefgh", Count: 40}
	}
	if err := processAgentJob(context.Background(), f.s, f.claim(t)); err != nil {
		t.Fatal(err)
	}
	f.checkState(t, "queued", 1, 0)
}

func TestAgentJobCrashDuringAndAfterMaterialization(t *testing.T) {
	f := newAgentJobFixture(t, 40, 0)
	ctx := context.Background()
	f.exec(t, `delete from wa_agent_jobs where id=$1::uuid`, f.id)
	uid := newUser(t, "ru")
	linkChat(t, f.s, uid, f.chat)
	var err error
	f.id, err = queueAgentQuiz(ctx, f.s, Incoming{ID: "durable-physics", Chat: f.chat}, 0, &auth.User{ID: uid}, f.action, f.request)
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `update wa_agent_jobs set created_at=now()-interval '22 hours',expires_at=now()+interval '1 hour' where id=$1::uuid`, f.id)
	code := fmt.Sprintf("%x", f.s.Hash("test-artifact", f.id)[:16])
	questions := make([]map[string]any, 40)
	for i := range questions {
		questions[i] = map[string]any{"id": i + 1, "type": "mcq", "prompt": fmt.Sprintf("What is %d + 1?", i),
			"options": []string{fmt.Sprint(i + 1), fmt.Sprint(i + 2), fmt.Sprint(i + 3), fmt.Sprint(i + 4)}, "correctIndex": 0}
	}
	payload, err := json.Marshal(map[string]any{"owner": f.key, "created": time.Now(), "questions": questions})
	if err != nil {
		t.Fatal(err)
	}
	persisted := func(wantUnits, wantArtifacts int) {
		t.Helper()
		var units, artifacts int
		if err := db.QueryRow(ctx, `select coalesce((select sum(units) from quiz_ai_usage where user_id=$1),0),
			(select count(*) from wa_agent_artifacts where code_hash=$2)`, uid, f.s.Hash("agent-artifact", code)).Scan(&units, &artifacts); err != nil || units != wantUnits || artifacts != wantArtifacts {
			t.Fatalf("materialized units/artifacts %d/%d want %d/%d; err %v", units, artifacts, wantUnits, wantArtifacts, err)
		}
	}
	orig := CreateQuiz
	t.Cleanup(func() { CreateQuiz = orig })
	calls := 0
	CreateQuiz = func(run context.Context, u *auth.User, _ QuizRequest) QuizResult {
		calls++
		commit, ok := quizjob.From(run)
		if !ok || u == nil || u.ID != uid {
			t.Fatal("missing durable account or transaction")
		}
		result, err := commit(run, func(writeCtx context.Context, tx pgx.Tx) (quizjob.Result, error) {
			_, err := tx.Exec(writeCtx, `insert into quiz_ai_usage(user_id,day,units) values($1,current_date,2)
				on conflict(user_id,day) do update set units=quiz_ai_usage.units+2`, uid)
			if err != nil {
				return quizjob.Result{}, err
			}
			if calls == 1 {
				panic("worker lost after quota charge")
			}
			if err := SaveQuizArtifactTx(writeCtx, tx, f.key, code, payload, time.Now().Add(time.Hour)); err != nil {
				return quizjob.Result{}, err
			}
			if calls == 2 {
				panic("worker lost after artifact insert")
			}
			return quizjob.Result{URL: "/quiz/guest/" + code, Count: 40}, nil
		})
		if err != nil || result.Count != 40 {
			t.Fatalf("durable publication failed: %v", err)
		}
		panic("worker lost after database commit, before adapter return")
	}
	var last claimedAgentJob
	for attempt := 1; attempt <= 3; attempt++ {
		last = f.claim(t)
		if err := processAgentJob(ctx, f.s, last); err != nil {
			t.Fatal(err)
		}
		if attempt < 3 {
			persisted(0, 0)
			f.checkState(t, "queued", attempt, 0)
			f.exec(t, `update wa_agent_jobs set next_at=now() where id=$1::uuid`, f.id)
		}
	}
	persisted(2, 1)
	f.checkState(t, "completed", 3, 1)
	if got, err := LoadQuizArtifact(code); err != nil || !bytes.Equal(got, payload) {
		t.Fatal("committed quiz lost its durable contents", err)
	}
	// A new worker has no local cache. Replaying the final claim cannot call the adapter.
	CreateQuiz = func(context.Context, *auth.User, QuizRequest) QuizResult {
		t.Fatal("committed materialization was generated twice")
		return QuizResult{}
	}
	if err := processAgentJob(ctx, f.s, last); err != nil || calls != 3 {
		t.Fatal("committed restart failed", err, calls)
	}
	persisted(2, 1)
	f.checkState(t, "completed", 3, 1)
}

func TestAgentJobCancelFencesWritesAndKeepsOtherTask(t *testing.T) {
	f := newAgentJobFixture(t, 40, 0)
	ctx := context.Background()
	other, err := f.enqueue("unrelated")
	if err != nil {
		t.Fatal(err)
	}
	orig := CreateQuiz
	t.Cleanup(func() { CreateQuiz = orig })
	CreateQuiz = func(run context.Context, _ *auth.User, _ QuizRequest) QuizResult {
		if err := cancelAgentJob(ctx, f.key, f.id, 0); err != nil {
			t.Fatal(err)
		}
		commit, ok := quizjob.From(run)
		if !ok {
			t.Fatal("missing transaction")
		}
		if _, err := commit(run, func(context.Context, pgx.Tx) (quizjob.Result, error) {
			t.Fatal("cancelled job reached its persistence callback")
			return quizjob.Result{}, nil
		}); !errors.Is(err, errAgentLease) {
			t.Fatal("expected rejected lease", err)
		}
		return QuizResult{}
	}
	if err := processAgentJob(ctx, f.s, f.claim(t)); err != nil {
		t.Fatal(err)
	}
	f.checkState(t, "cancelled", 1, 0)
	if status, _ := agentJobStatus(ctx, f.key, other); status != "queued" {
		t.Fatal("cancellation reached an unrelated job", status)
	}
	if err := cancelAgentJob(ctx, f.key, f.id, 0); !errors.Is(err, errAgentJobInactive) {
		t.Fatal("repeated cancellation falsely reported success", err)
	}
}

func TestAgentJobPrivateFeatureGateAtClaimAndCommit(t *testing.T) {
	f := newAgentJobFixture(t, 40, 0)
	ctx := context.Background()
	uid := newUser(t, "ru")
	linkChat(t, f.s, uid, f.chat)
	linked, err := queueAgentQuiz(ctx, f.s, Incoming{ID: "private-task", Chat: f.chat}, 0, &auth.User{ID: uid}, f.action, f.request)
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `update wa_agent_jobs set created_at=now()-interval '23 hours',expires_at=now()+interval '30 minutes' where id=$1::uuid`, linked)
	t.Setenv("FEATURE_WHATSAPP_PRIVATE", "false")
	f.claim(t) // the older linked job waits while the ordinary guest job is claimable
	t.Setenv("FEATURE_WHATSAPP_PRIVATE", "true")
	f.id = linked
	orig := CreateQuiz
	t.Cleanup(func() { CreateQuiz = orig })
	CreateQuiz = func(run context.Context, _ *auth.User, _ QuizRequest) QuizResult {
		t.Setenv("FEATURE_WHATSAPP_PRIVATE", "false")
		commit, ok := quizjob.From(run)
		if !ok {
			t.Fatal("missing durable commit")
		}
		if _, err := commit(run, func(context.Context, pgx.Tx) (quizjob.Result, error) {
			t.Fatal("disabled private generation reached its charge or draft write")
			return quizjob.Result{}, nil
		}); err == nil {
			t.Fatal("private switch did not stop publication")
		}
		return QuizResult{}
	}
	if err := processAgentJob(ctx, f.s, f.claim(t)); err != nil {
		t.Fatal(err)
	}
	f.checkState(t, "queued", 1, 0)
}
