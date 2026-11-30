package wabot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/quizjob"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

type agentJobFixture struct {
	s       Settings
	chat    string
	key     string
	id      string
	action  chat.WAAction
	request QuizRequest
}

func newAgentJobFixture(t *testing.T, total, parts int) agentJobFixture {
	t.Helper()
	testdb.Need(t)
	f := agentJobFixture{s: agentEnv(t), chat: nextChat(false)}
	f.key = f.s.HashHex("chat", f.chat)
	f.action = chat.WAAction{Kind: "quiz", Total: total, Parts: parts, Lang: "en"}
	f.request = QuizRequest{OwnerKey: f.key, Count: total, Lang: "en", Topic: "physics"}
	var err error
	f.id, err = f.enqueue("original")
	if err != nil {
		t.Fatal(err)
	}
	// Prefer this fixture over queued jobs created by other tests in this package.
	f.exec(t, `update wa_agent_jobs set created_at=now()-interval '22 hours',expires_at=now()+interval '1 hour' where id=$1::uuid`, f.id)
	t.Cleanup(func() { f.exec(t, `delete from wa_agent_jobs where chat_hash=$1`, f.key) })
	return f
}

func (f agentJobFixture) enqueue(id string) (string, error) {
	return queueAgentQuiz(context.Background(), f.s, Incoming{ID: id, Chat: f.chat}, 0, nil, f.action, f.request)
}

func (f agentJobFixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	ctx := context.Background()
	if err := db.Tx(ctx, func(tx pgx.Tx) error { _, err := tx.Exec(ctx, sql, args...); return err }); err != nil {
		t.Fatal(err)
	}
}

func (f agentJobFixture) claim(t *testing.T) claimedAgentJob {
	t.Helper()
	j, err := claimAgentJob(context.Background())
	if err != nil || j.ID != f.id {
		t.Fatalf("claim returned %q, want %q, err %v", j.ID, f.id, err)
	}
	return j
}

func (f agentJobFixture) checkState(t *testing.T, wantStatus string, wantAttempts, wantOutbox int) {
	t.Helper()
	var status string
	var attempts, n int
	err := db.QueryRow(context.Background(), `select j.status,j.attempts,(select count(*) from wa_outbox where agent_job_id=j.id)
		from wa_agent_jobs j where j.id=$1::uuid`, f.id).Scan(&status, &attempts, &n)
	if err != nil || status != wantStatus || attempts != wantAttempts || n != wantOutbox {
		t.Fatalf("state %s, attempts %d, deliveries %d, err %v; want %s/%d/%d", status, attempts, n, err, wantStatus, wantAttempts, wantOutbox)
	}
}

func setAgentProvider(t *testing.T, fn func(context.Context, *auth.User, QuizRequest) QuizResult) {
	t.Helper()
	orig := CreateQuiz
	CreateQuiz = func(ctx context.Context, u *auth.User, r QuizRequest) QuizResult {
		result := fn(ctx, u, r)
		if result.Error == "" && result.URL != "" {
			return commitFixtureQuiz(ctx, result)
		}
		return result
	}
	t.Cleanup(func() { CreateQuiz = orig })
}

func commitFixtureQuiz(ctx context.Context, result QuizResult) QuizResult {
	commit, ok := quizjob.From(ctx)
	if !ok {
		return QuizResult{Error: "missing job transaction"}
	}
	_, err := commit(ctx, func(context.Context, pgx.Tx) (quizjob.Result, error) {
		return quizjob.Result{URL: result.URL, Count: result.Count}, nil
	})
	if err != nil {
		return QuizResult{Error: "fixture commit failed"}
	}
	return result
}

func TestAgentJobConcurrentAdmissionsAndReplayAtCapacity(t *testing.T) {
	f := newAgentJobFixture(t, 40, 0)
	var wg sync.WaitGroup
	var admitted atomic.Int32
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if i%2 == 0 {
				id, err := f.enqueue("original")
				if err != nil || id != f.id {
					t.Errorf("duplicate at capacity: %s, %v", id, err)
				}
				return
			}
			_, err := f.enqueue(fmt.Sprintf("different-%d", i))
			if err == nil {
				admitted.Add(1)
			} else if !errors.Is(err, errAgentQueueBusy) {
				t.Errorf("unexpected queue error: %v", err)
			}
		}(i)
	}
	wg.Wait()
	if n := admitted.Load(); n != 1 {
		t.Fatalf("%d new jobs admitted with 1 of 2 slots available", n)
	}
}

func TestAgentJobSameChatDifferentAccountScopes(t *testing.T) {
	f := newAgentJobFixture(t, 40, 0)
	ctx := context.Background()
	uid := newUser(t, "ru")
	linkChat(t, f.s, uid, f.chat)
	linked, err := queueAgentQuiz(ctx, f.s, Incoming{ID: "original", Chat: f.chat}, 0, &auth.User{ID: uid}, f.action, f.request)
	if err != nil || linked == f.id {
		t.Fatal("linked turn reused anonymous job", err)
	}
	if state, _ := agentJobStatus(ctx, f.key, linked); state != "" {
		t.Fatal("guest received linked job status")
	}
	if state, _ := agentJobStatus(ctx, f.key, f.id, uid); state != "" {
		t.Fatal("linked account received guest job status")
	}
	if err := cancelAgentJob(ctx, f.key, linked, uid); err != nil {
		t.Fatal(err)
	}
	f.checkState(t, "queued", 0, 0)
	if state, _ := agentJobStatus(ctx, f.key, linked, uid); state != "cancelled" {
		t.Fatal("linked account failed to cancel its own job", state)
	}
}

func TestAgentJobAbandonedLeaseAndResultReplayAfterAck(t *testing.T) {
	f := newAgentJobFixture(t, 50, 0)
	ctx := context.Background()
	stale := f.claim(t)
	f.exec(t, `update wa_agent_jobs set lease_until=now()-interval '1 second' where id=$1::uuid`, f.id)
	calls := 0
	setAgentProvider(t, func(context.Context, *auth.User, QuizRequest) QuizResult {
		calls++
		return QuizResult{Count: 50, URL: "/quiz/guest/ABCDEFGHJKLMNPQRSTUVWXYZabcdefgh"}
	})
	if err := processAgentJob(ctx, f.s, stale); err != nil || calls != 0 {
		t.Fatal("expired lease reached provider", calls, err)
	}
	current := f.claim(t)
	if current.Token == stale.Token || current.Attempts != 2 {
		t.Fatal("reclaimed lease has incorrect token/attempt")
	}
	for _, j := range []claimedAgentJob{stale, current, current} {
		if err := processAgentJob(ctx, f.s, j); err != nil {
			t.Fatal(err)
		}
	}
	f.checkState(t, "completed", 2, 1)
	if calls != 1 {
		t.Fatal("replayed claim regenerated quiz", calls)
	}
	var outID, body, enc string
	if err := db.QueryRow(ctx, `select id::text,body,agent_body_enc from wa_outbox where agent_job_id=$1::uuid`, f.id).Scan(&outID, &body, &enc); err != nil {
		t.Fatal(err)
	}
	if body != "" || strings.Contains(enc, "/quiz") {
		t.Fatal("unencrypted bearer URL in outbox")
	}
	if _, err := openAgentOutboxText(f.s, f.id, nextChat(false), enc); err == nil {
		t.Fatal("delivery accepted for another destination")
	}
	if _, err := openAgentOutboxText(f.s, "another-job", f.chat, enc); err == nil {
		t.Fatal("delivery accepted for another job")
	}
	plain, err := openAgentOutboxText(f.s, f.id, f.chat, enc)
	if err != nil || !strings.Contains(plain, "/quiz/guest/") {
		t.Fatal("invalid delivery")
	}
	for i := 0; i < 2; i++ {
		f.exec(t, `update wa_outbox set next_at=now() where id=$1::uuid`, outID)
		got := false
		for _, m := range deliverable(ctx, f.s) {
			if m.ID == outID && m.Chat == f.chat && m.Text == plain {
				got = true
			}
		}
		if !got {
			t.Fatal("outbox poll lost the stable ID or destination")
		}
	}
	Ack(ctx, []string{outID})
	f.checkState(t, "completed", 2, 0)
	status := agentJobStatusReply(ctx, f.s, f.key, f.id, "en")
	if len(status) != 1 || status[0].Text != plain {
		t.Fatal("status lost the actual completed result after ack")
	}
	if other := joined(agentJobStatusReply(ctx, f.s, f.s.HashHex("chat", nextChat(false)), f.id, "en")); strings.Contains(other, "/quiz") {
		t.Fatal("wrong chat received the stored result")
	}
}

func TestAgentJobConcurrentClaimReplay(t *testing.T) {
	f := newAgentJobFixture(t, 40, 0)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	setAgentProvider(t, func(run context.Context, _ *auth.User, _ QuizRequest) QuizResult {
		if calls.Add(1) == 1 {
			close(started)
			select {
			case <-release:
			case <-run.Done():
			}
		}
		return QuizResult{URL: "/quiz/guest/ABCDEFGHJKLMNPQRSTUVWXYZabcdefgh", Count: 40}
	})
	j := f.claim(t)
	done := make(chan error, 1)
	go func() { done <- processAgentJob(ctx, f.s, j) }()
	select {
	case <-started:
	case err := <-done:
		t.Fatal("first claim returned before generation", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	replayErr := processAgentJob(ctx, f.s, j)
	close(release)
	if firstErr := <-done; firstErr != nil || replayErr != nil || calls.Load() != 1 {
		t.Fatal("concurrent claim ran twice", firstErr, replayErr, calls.Load())
	}
	f.checkState(t, "completed", 1, 1)
}

func TestAgentJobOutboxRollsBackWithResult(t *testing.T) {
	f := newAgentJobFixture(t, 40, 0)
	ctx := context.Background()
	j := f.claim(t)
	if err := startAgentAttempt(ctx, &j); err != nil {
		t.Fatal(err)
	}
	replies := []Reply{{Text: "first part"}, {Text: "second part"}}
	// Reject the final status update after both outbox inserts have executed.
	if err := finishAgentJob(ctx, f.s, j, replies, "unknown"); err == nil {
		t.Fatal("invalid terminal transition committed")
	}
	f.checkState(t, "running", 1, 0)
	for i := 0; i < 2; i++ {
		if err := finishAgentJob(ctx, f.s, j, replies, "completed"); err != nil {
			t.Fatal(err)
		}
	}
	f.checkState(t, "completed", 1, 2)
}

func TestAgentJobCancelledDuringProvider(t *testing.T) {
	for _, checkpointAfterCancel := range []bool{true, false} {
		t.Run(fmt.Sprint("checkpoint-after-cancel=", checkpointAfterCancel), func(t *testing.T) {
			f := newAgentJobFixture(t, 50, 0)
			ctx := context.Background()
			setAgentProvider(t, func(run context.Context, _ *auth.User, r QuizRequest) QuizResult {
				if err := r.Checkpoint(0, json.RawMessage(`{"Questions":[1,2,3]}`)); err != nil {
					t.Fatal(err)
				}
				if err := r.Checkpoint(1, json.RawMessage(`{"Questions":[4,5]}`)); err != nil {
					t.Fatal(err)
				}
				status := joined(agentJobStatusReply(ctx, f.s, f.key, f.id, "en"))
				if !strings.Contains(status, "Questions saved: 5") || strings.Contains(status, "running") {
					t.Fatal("progress must count questions", status)
				}
				if err := cancelAgentJob(ctx, f.key, f.id, 0); err != nil {
					t.Fatal(err)
				}
				if checkpointAfterCancel {
					if err := r.Checkpoint(2, json.RawMessage(`{"Questions":[6]}`)); err == nil || run.Err() == nil {
						t.Fatal("revoked checkpoint accepted")
					}
				}
				return QuizResult{URL: "/quiz/guest/ABCDEFGHJKLMNPQRSTUVWXYZabcdefgh", Count: 50}
			})
			if err := processAgentJob(ctx, f.s, f.claim(t)); err != nil {
				t.Fatal(err)
			}
			f.checkState(t, "cancelled", 1, 0)
		})
	}
}

func TestAgentJobAttemptCap(t *testing.T) {
	for _, mode := range []string{"panic", "corrupt-request", "corrupt-checkpoint", "wrong-address", "wrong-request", "abandoned-final-lease"} {
		t.Run(mode, func(t *testing.T) {
			f := newAgentJobFixture(t, 40, 0)
			ctx := context.Background()
			switch mode {
			case "corrupt-request":
				f.exec(t, `update wa_agent_jobs set request_enc='damaged' where id=$1::uuid`, f.id)
			case "corrupt-checkpoint":
				f.exec(t, `update wa_agent_jobs set checkpoint_enc='damaged' where id=$1::uuid`, f.id)
			case "wrong-address":
				enc, err := f.s.Seal(0, nextChat(false))
				if err != nil {
					t.Fatal(err)
				}
				f.exec(t, `update wa_agent_jobs set chat_enc=$2 where id=$1::uuid`, f.id, enc)
			case "wrong-request":
				other := newAgentJobFixture(t, 40, 0)
				f.exec(t, `update wa_agent_jobs set request_enc=(select request_enc from wa_agent_jobs where id=$2::uuid)
					where id=$1::uuid`, f.id, other.id)
				other.exec(t, `update wa_agent_jobs set next_at=now()+interval '1 hour' where id=$1::uuid`, other.id)
			}
			calls := 0
			setAgentProvider(t, func(context.Context, *auth.User, QuizRequest) QuizResult {
				calls++
				panic("fixture provider")
			})
			for i := 1; i <= 3; i++ {
				j := f.claim(t)
				if mode == "abandoned-final-lease" {
					f.exec(t, `update wa_agent_jobs set lease_until=now()-interval '1 second' where id=$1::uuid`, f.id)
					continue
				}
				if err := processAgentJob(ctx, f.s, j); err != nil {
					t.Fatal(err)
				}
				if i < 3 {
					f.checkState(t, "queued", i, 0)
					f.exec(t, `update wa_agent_jobs set next_at=now() where id=$1::uuid`, f.id)
				}
			}
			if mode == "abandoned-final-lease" {
				j := f.claim(t)
				if !j.Exhausted || j.Attempts != 3 {
					t.Fatal("expired last lease must only finalize")
				}
				if err := processAgentJob(ctx, f.s, j); err != nil {
					t.Fatal(err)
				}
			}
			wantDeliveries := 1
			if mode == "wrong-address" {
				wantDeliveries = 0
			}
			f.checkState(t, "failed", 3, wantDeliveries)
			if (mode == "panic" && calls != 3) || (mode != "panic" && calls != 0) {
				t.Fatal("unexpected generation attempts", calls)
			}
		})
	}
}

func TestAgentJobUnevenPartsAndLongDelivery(t *testing.T) {
	f := newAgentJobFixture(t, 300, 50)
	url := "/quiz/guest/ABCDEFGHJKLMNPQRSTUVWXYZabcdefgh"
	for _, tc := range []struct {
		action chat.WAAction
		ranges []string
	}{
		{chat.WAAction{Lang: "en", Parts: 4}, []string{"1–3", "4–6", "7–8", "9–10"}},
		{chat.WAAction{Lang: "en", PerPart: 3}, []string{"1–3", "4–6", "7–9", "10–10"}},
	} {
		formatted := formatAgentQuiz(QuizResult{URL: url, Count: 10}, tc.action)
		for _, span := range tc.ranges {
			if !strings.Contains(formatted, span+"\n") {
				t.Fatal("missing range", span, formatted)
			}
		}
	}
	setAgentProvider(t, func(context.Context, *auth.User, QuizRequest) QuizResult {
		return QuizResult{URL: url, Count: 300}
	})
	ctx := context.Background()
	j := f.claim(t)
	for i := 0; i < 2; i++ {
		if err := processAgentJob(ctx, f.s, j); err != nil {
			t.Fatal(err)
		}
	}
	result := agentJobStatusReply(ctx, f.s, f.key, f.id, "en")
	f.checkState(t, "completed", 1, len(result))
	if len(result) < 2 || strings.Count(joined(result), "?from=") != 50 {
		t.Fatal("long partition list missing links")
	}
	for _, r := range result {
		if utf8.RuneCountInString(r.Text) > 4000 {
			t.Fatal("oversized delivery")
		}
		var due []OutMsg
		for _, m := range deliverable(ctx, f.s) {
			if m.Chat == f.chat {
				due = append(due, m)
			}
		}
		if len(due) != 1 || due[0].Text != r.Text {
			t.Fatal("multipart outbox handed out the wrong chunk", len(due))
		}
		for _, m := range deliverable(ctx, f.s) {
			if m.Chat == f.chat {
				t.Fatal("next chunk escaped before acknowledgement")
			}
		}
		Ack(ctx, []string{due[0].ID})
	}
}

func TestAgentJobExpiryRetractsDeliveries(t *testing.T) {
	f := newAgentJobFixture(t, 40, 0)
	setAgentProvider(t, func(context.Context, *auth.User, QuizRequest) QuizResult {
		return QuizResult{URL: "/quiz/guest/ABCDEFGHJKLMNPQRSTUVWXYZabcdefgh", Count: 40}
	})
	ctx := context.Background()
	if err := processAgentJob(ctx, f.s, f.claim(t)); err != nil {
		t.Fatal(err)
	}
	f.checkState(t, "completed", 1, 1)
	f.exec(t, `update wa_agent_jobs set expires_at=now()-interval '1 second' where id=$1::uuid`, f.id)
	if status := joined(agentJobStatusReply(ctx, f.s, f.key, f.id, "en")); strings.Contains(status, "/quiz") {
		t.Fatal("expired result visible before cleanup")
	}
	if err := sweepAgentJobs(ctx); err != nil {
		t.Fatal(err)
	}
	var total int
	if err := db.QueryRow(ctx, `select (select count(*) from wa_agent_jobs where id=$1::uuid)+(select count(*) from wa_outbox where agent_job_id=$1::uuid)`, f.id).Scan(&total); err != nil || total != 0 {
		t.Fatal("expired job or pending delivery retained", total, err)
	}
}
