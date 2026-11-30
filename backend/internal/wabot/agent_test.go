package wabot

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"strings"
	"testing"
	"time"
)

func agentEnv(t *testing.T) Settings {
	s := env(t, true)
	t.Setenv("WA_AGENT_ENABLED", "true")
	memLimits(t)
	old := PlanAgent
	t.Cleanup(func() { PlanAgent = old })
	return s
}
func TestAgentPreserves200AndResolvesPartitionAcrossRestart(t *testing.T) {
	s := agentEnv(t)
	who := nextChat(false)
	key := s.HashHex("chat", who)
	ctx := context.Background()
	state := agentThread{Source: "1. Кинематика\n2. Динамика\n3. Термодинамика"}
	if err := saveAgentThread(ctx, s, key, &state); err != nil {
		t.Fatal(err)
	}
	calls := 0
	PlanAgent = func(_ context.Context, in chat.WAAgentInput) (chat.WAAgentPlan, error) {
		calls++
		if in.Source == "" {
			t.Fatal("source lost")
		}
		return chat.WAAgentPlan{Lang: "kk", Actions: []chat.WAAction{{Kind: "quiz", Source: "previous", Total: 200, Split: true, Lang: "kk"}}}, nil
	}
	r := Handle(ctx, s, Incoming{ID: "two-hundred", Chat: who, Text: "Сол тақырыптар бойынша200 сұрақ әрқайсын бөл, жалпы200 сұрақ жаса"})
	if len(r) != 1 || !strings.Contains(r[0].Text, "200") || !strings.Contains(r[0].Text, "қанша бөлік") {
		t.Fatalf("partition clarification missing: %+v", r)
	}
	// Load a new value from PostgreSQL: the numeric slot survives loss of every RAM quiz map.
	saved, err := loadAgentThread(ctx, s, key)
	if err != nil || saved.Task.Total != 200 || saved.Waiting != "parts" {
		t.Fatal("persistent task slots lost", saved.Task, err)
	}
	quizClear(key)
	forgetAttachment(key)
	r = Handle(ctx, s, Incoming{ID: "five-parts", Chat: who, Text: "5"})
	if len(r) != 1 || !strings.Contains(r[0].Text, "200") || !strings.Contains(r[0].Text, "40 сұрақтан") || calls != 1 {
		t.Fatal("5 became total5 instead of five parts", r, calls)
	}
	saved, err = loadAgentThread(ctx, s, key)
	if err != nil || saved.Task.Total != 200 || saved.Task.Parts != 5 || saved.Task.PerPart != 40 || saved.JobID == "" {
		t.Fatal("queued slots wrong", saved.Task, err)
	}
	// The same incoming ID returns the same acknowledgement, with one durable job.
	again := Handle(ctx, s, Incoming{ID: "five-parts", Chat: who, Text: "5"})
	if len(again) != 1 || again[0].Text != r[0].Text {
		t.Fatal("retry response changed")
	}
	var n int
	if err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select count(*) from wa_agent_jobs where chat_hash=$1`, key).Scan(&n)
	}); err != nil || n != 1 {
		t.Fatal("duplicate queued job", n, err)
	}
	var ciphertext string
	_ = db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select payload_enc from wa_agent_threads where chat_hash=$1`, key).Scan(&ciphertext)
	})
	if strings.Contains(ciphertext, "Кинематика") || strings.Contains(ciphertext, who) {
		t.Fatal("thread plaintext persisted")
	}
}
func TestAgentBy50QueuesFourPartsWithoutGeneratingFive(t *testing.T) {
	s := agentEnv(t)
	who := nextChat(false)
	ctx := context.Background()
	state := agentThread{Source: "1. Topic one\n2. Topic two\n3. Topic three"}
	_ = saveAgentThread(ctx, s, s.HashHex("chat", who), &state)
	PlanAgent = func(context.Context, chat.WAAgentInput) (chat.WAAgentPlan, error) {
		return chat.WAAgentPlan{Lang: "kk", Actions: []chat.WAAction{{Kind: "quiz", Source: "previous", Total: 200, PerPart: 50, Split: true, Lang: "kk"}}}, nil
	}
	got := Handle(ctx, s, Incoming{ID: "by50", Chat: who, Text: "200 сұрақ50денбөліпжібер"})
	if len(got) != 1 || !strings.Contains(got[0].Text, "50 сұрақтан 4 бөлік") {
		t.Fatal("partition slots collapsed", got)
	}
	saved, _ := loadAgentThread(ctx, s, s.HashHex("chat", who))
	if saved.Task.Total != 200 || saved.Task.PerPart != 50 || saved.Task.Parts != 4 {
		t.Fatal("wrong partition", saved.Task)
	}
}
func TestAgentNaturalIntentPrecedesBroadCommandWords(t *testing.T) {
	s := agentEnv(t)
	who := nextChat(false)
	PlanAgent = func(_ context.Context, in chat.WAAgentInput) (chat.WAAgentPlan, error) {
		if !strings.Contains(in.Text, "балл") {
			t.Fatal("wrong input")
		}
		return chat.WAAgentPlan{Lang: "kk", Reply: "Рұқсат рейтингі екі кезең рейтингінің орташасынан есептеледі."}, nil
	}
	r := Handle(context.Background(), s, Incoming{ID: "formula", Chat: who, Text: "емтиханға жіберу баллы қалай есептелінеді"})
	if len(r) != 1 || strings.Contains(r[0].Text, "WhatsApp қосу") || !strings.Contains(r[0].Text, "орташасынан") {
		t.Fatal("command gate intercepted general intent", r)
	}
}
func TestAgentWorkerCheckpointsRetryAndOneOutbox(t *testing.T) {
	s := agentEnv(t)
	who := nextChat(false)
	ctx := context.Background()
	request := QuizRequest{OwnerKey: s.HashHex("chat", who), Source: "1. Source one\n2. Source two", Count: 50, Lang: "kk"}
	a := chat.WAAction{Kind: "quiz", Total: 50, PerPart: 25, Parts: 2, Lang: "kk"}
	id, err := queueAgentQuiz(ctx, s, Incoming{ID: "worker-retry", Chat: who}, 0, nil, a, request)
	if err != nil {
		t.Fatal(err)
	}
	// Isolate this test's claim from earlier queued fixture tasks.
	_ = db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update wa_agent_jobs set next_at=now()+interval '1 hour' where id<>$1::uuid and status='queued'`, id)
		return err
	})
	old := CreateQuiz
	t.Cleanup(func() { CreateQuiz = old })
	calls := 0
	CreateQuiz = func(c context.Context, u *auth.User, r QuizRequest) QuizResult {
		calls++
		if u != nil || !r.BudgetReserved {
			t.Fatal("worker identity/budget invalid")
		}
		if calls == 1 {
			if err := r.Checkpoint(0, json.RawMessage(`{"saved":true}`)); err != nil {
				t.Fatal(err)
			}
			return QuizResult{Error: "temporary"}
		}
		if string(r.Resume[0]) != "{\"saved\":true}" {
			t.Fatal("checkpoint lost after retry")
		}
		return commitFixtureQuiz(c, QuizResult{URL: "/quiz/guest/ABCDEFGHJKLMNPQRSTUVWXYZabcdefgh", Count: 50})
	}
	j, err := claimAgentJob(ctx)
	if err != nil || j.ID != id {
		t.Fatal("claim failed", j.ID, err)
	}
	if err := processAgentJob(ctx, s, j); err != nil {
		t.Fatal(err)
	}
	_ = db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update wa_agent_jobs set next_at=now()-interval '1 second' where id=$1::uuid`, id)
		return err
	})
	j, err = claimAgentJob(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := processAgentJob(ctx, s, j); err != nil {
		t.Fatal(err)
	}
	if err := processAgentJob(ctx, s, j); err != nil {
		t.Fatal(err)
	} // stale lease cannot enqueue a second delivery
	var status, body, enc string
	var count int
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select j.status,o.body,o.agent_body_enc,(select count(*) from wa_outbox where agent_job_id=j.id) from wa_agent_jobs j join wa_outbox o on o.id=j.outbox_id where j.id=$1::uuid`, id).Scan(&status, &body, &enc, &count)
	})
	if err != nil || status != "completed" || calls != 2 || count != 1 || body != "" {
		t.Fatal("worker result/outbox invalid", status, count, calls, err)
	}
	body, err = openAgentOutboxText(s, id, who, enc)
	if err != nil || !strings.Contains(body, "1–25") || !strings.Contains(body, "26–50") {
		t.Fatal("range links missing from saved delivery", err)
	}
}
func TestAgentPlanRejectsConflictingCountsBeforeSideEffects(t *testing.T) {
	for _, a := range []chat.WAAction{{Kind: "quiz", Total: 200, Parts: 5, PerPart: 50}, {Kind: "quiz", Total: 301}, {Kind: "quiz", Total: 5, Parts: 10}} {
		if validateAgentActions([]chat.WAAction{a}) == nil {
			t.Fatal("invalid action accepted", a)
		}
	}
	if validateAgentActions([]chat.WAAction{{Kind: "certificate"}, {Kind: "quiz", Total: 5}}) == nil {
		t.Fatal("certificate combined with another task")
	}
}
func TestAgentArtifactEncryptedAndBoundToCapability(t *testing.T) {
	s := agentEnv(t)
	code := "ABCDEFGHJKLMNPQRSTUVWXYZabcdefgh"
	owner := s.HashHex("chat", nextChat(false))
	payload := []byte(`{"questions":[{"prompt":"Private study text"}]}`)
	if err := SaveQuizArtifact(owner, code, payload, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	got, err := LoadQuizArtifact(code)
	if err != nil || string(got) != string(payload) {
		t.Fatal("artifact lost", err)
	}
	var raw string
	if err := db.Tx(context.Background(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `select payload_enc from wa_agent_artifacts where code_hash=$1`, s.Hash("agent-artifact", code)).Scan(&raw)
	}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, "Private study text") || strings.Contains(raw, code) {
		t.Fatal("artifact not encrypted")
	}
	if _, err := LoadQuizArtifact(fmt.Sprintf("%032d", 1)); err == nil {
		t.Fatal("other capability read artifact")
	}
}
