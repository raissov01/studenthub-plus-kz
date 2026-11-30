package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/wabot"
)

// Hold the actual job table until the handler commits its encrypted intent,
// then disconnect the inbound request before it can insert a job. Nothing
// replays the incoming message before the background worker produces a result.
func interruptWAQueueInsert(t *testing.T, ctx context.Context, key string, send func(context.Context) string) {
	t.Helper()
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "lock table wa_agent_jobs in access exclusive mode"); err != nil {
			return err
		}
		inbound, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		returned := make(chan string, 1)
		go func() { returned <- send(inbound) }()
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case r := <-returned:
				return fmt.Errorf("request returned before recording intent: %q", r)
			case <-inbound.Done():
				return inbound.Err()
			case <-tick.C:
				var saved bool
				err := db.QueryRow(inbound, `select exists(select 1 from wa_agent_threads
					where chat_hash=$1 and queue_recover_at is not null)`, key).Scan(&saved)
				if err != nil {
					return err
				}
				if saved {
					cancel()
					<-returned
					return nil
				}
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	var jobs int
	if err := db.QueryRow(ctx, "select count(*) from wa_agent_jobs where chat_hash=$1", key).Scan(&jobs); err != nil || jobs != 0 {
		t.Fatal("interrupted request unexpectedly inserted a job", jobs, err)
	}
	if err := db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "update wa_agent_threads set queue_recover_at=now() where chat_hash=$1", key)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// Exercise the registered server adapter and the real poller. The worker loses
// its in-memory result immediately after each quiz commit. Both the private
// draft and the split playable quiz must still have one charge and one delivery.
func TestWAAgentCommittedQuizSurvivesWorkerRestart(t *testing.T) {
	testdb.Need(t)
	for k, v := range map[string]string{
		"FEATURE_WHATSAPP": "true", "FEATURE_WHATSAPP_PRIVATE": "true", "FEATURE_QUIZ": "true",
		"WA_AGENT_ENABLED": "true", "WA_CONTENT_FILTER": "false", "WA_QUIZ_VERIFY_KEYS": "true",
		"WA_BOT_SECRET": strings.Repeat("T", 40), "WA_DATA_KEY": strings.Repeat("1f", 32),
		"OPENAI_API_KEY": "local-test-key", "OPENAI_MODEL": "fixture", "QUIZ_AI_PER_MIN": "100",
		"QUIZ_AI_DAILY_UNITS": "12", "SITE_URL": "https://studenthub.studywithraissov.com",
	} {
		t.Setenv(k, v)
	}
	var generated, verified atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var body struct{ Messages []struct{ Content string } }
		if json.NewDecoder(req.Body).Decode(&body) != nil || len(body.Messages) != 2 || req.Header.Get("Authorization") != "Bearer local-test-key" {
			http.Error(w, "invalid provider request", 400)
			return
		}
		var review struct {
			Questions []struct {
				ID      int
				Prompt  string
				Options []string
			}
		}
		var response any
		if json.Unmarshal([]byte(body.Messages[1].Content), &review) == nil && len(review.Questions) > 0 {
			verified.Add(1)
			var answers []map[string]any
			for _, q := range review.Questions {
				var n int
				if _, err := fmt.Sscanf(q.Prompt, "What is %d plus one?", &n); err != nil {
					http.Error(w, "unexpected question", 400)
					return
				}
				answers = append(answers, map[string]any{"id": q.ID, "verdict": "valid", "confidence": "high",
					"choice": slices.Index(q.Options, strconv.Itoa(n+1)), "explanation": "Add one to the given number."})
			}
			response = map[string]any{"answers": answers}
		} else {
			base := int(generated.Add(1)) * 20
			var questions []map[string]any
			for n := base; n < base+20; n++ {
				questions = append(questions, map[string]any{"type": "mcq", "prompt": fmt.Sprintf("What is %d plus one?", n),
					"options": []string{strconv.Itoa(n), strconv.Itoa(n + 1), strconv.Itoa(n + 2), strconv.Itoa(n + 3)}, "correctIndex": 0})
			}
			response = map[string]any{"title": "Arithmetic", "questions": questions}
		}
		output, _ := json.Marshal(response)
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": string(output)}}}})
	}))
	defer model.Close()
	t.Setenv("OPENAI_BASE_URL", model.URL)
	ctx := context.Background()
	var uid int64
	err := db.QueryRow(ctx, `insert into users(telegram_id,name,role,lang,consent_at,is_adult,bot_inactive)
		values((select coalesce(max(telegram_id),50000)+1 from users),'WA quiz materialization','student','ru',now(),true,true) returning id`).Scan(&uid)
	if err != nil {
		t.Fatal(err)
	}
	address := fmt.Sprintf("7700%07d@s.whatsapp.net", uid)
	s := wabot.Load()
	key := s.HashHex("chat", address)
	code, _, err := wabot.IssueCode(ctx, s, uid)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wabot.Redeem(ctx, s, code, address); err != nil {
		t.Fatal(err)
	}
	planner, create := wabot.PlanAgent, wabot.CreateQuiz
	t.Cleanup(func() { wabot.PlanAgent, wabot.CreateQuiz = planner, create })
	wabot.PlanAgent = func(_ context.Context, in chat.WAAgentInput) (chat.WAAgentPlan, error) {
		a := chat.WAAction{Kind: "quiz", Topic: "Арифметика", Source: "topic", Lang: "ru", Total: 40}
		if strings.Contains(in.Text, "две") {
			a.Parts, a.Split = 2, true
		}
		if strings.Contains(strings.ToLower(in.Text), "отмени") {
			a = chat.WAAction{Kind: "cancel", Lang: "ru"}
		}
		return chat.WAAgentPlan{Lang: "ru", Actions: []chat.WAAction{a}}, nil
	}
	turn := func(run context.Context, id, q string) string {
		r := wabot.Handle(run, s, wabot.Incoming{ID: id, Chat: address, Sender: address, Text: q})
		var all []string
		for _, v := range r {
			all = append(all, v.Text)
		}
		return strings.Join(all, "\n")
	}
	results := make(chan wabot.QuizResult, 2)
	wabot.CreateQuiz = func(run context.Context, u *auth.User, request wabot.QuizRequest) wabot.QuizResult {
		actual := create(run, u, request)
		results <- actual
		panic("simulated process loss after quiz persistence")
	}
	for i, q := range []string{"Сделай квиз из 40 вопросов по арифметике", "Создай новый квиз из 40 вопросов по арифметике, раздели на две части"} {
		id := fmt.Sprintf("atomic-%d", i)
		var ack string
		if i == 0 {
			interruptWAQueueInsert(t, ctx, key, func(inbound context.Context) string { return turn(inbound, id, q) })
		} else {
			ack = turn(ctx, id, q)
			if !strings.Contains(ack, "40") {
				t.Fatalf("turn %d did not queue the requested count: %q", i+1, ack)
			}
		}
		worker, stop := context.WithCancel(ctx)
		wabot.StartAgentJobs(worker)
		var result wabot.QuizResult
		select {
		case result = <-results:
			stop()
		case <-time.After(20 * time.Second):
			stop()
			t.Fatal("worker did not finish")
		}
		if result.Error != "" || result.Count != 40 || result.URL == "" {
			t.Fatal("real quiz adapter failed", result.Error, result.Count)
		}
		if again := turn(ctx, id, q); !strings.Contains(again, "40") || (ack != "" && again != ack) {
			t.Fatal("worker restart changed the inbound receipt")
		}
		var jobs, outbox, drafts, artifacts, units int
		err = db.QueryRow(ctx, `select
			(select count(*) from wa_agent_jobs where chat_hash=$1 and status='completed' and attempts=1),
			(select count(*) from wa_outbox o join wa_agent_jobs j on j.id=o.agent_job_id where j.chat_hash=$1),
			(select count(*) from quizzes where user_id=$2 and is_draft and question_count=40),
			(select count(*) from wa_agent_artifacts where owner_hash=$1),
			(select coalesce(sum(units),0) from quiz_ai_usage where user_id=$2)`, key, uid).Scan(&jobs, &outbox, &drafts, &artifacts, &units)
		if err != nil || jobs != i+1 || outbox != i+1 || drafts != 1 || artifacts != i || units != (i+1)*2 {
			t.Fatalf("turn %d jobs/outbox/drafts/artifacts/units %d/%d/%d/%d/%d; err %v", i+1, jobs, outbox, drafts, artifacts, units, err)
		}
	}
	messages := wabot.Outbox(ctx, s)
	var ids []string
	var split string
	for _, m := range messages {
		if m.Chat != address {
			continue
		}
		ids = append(ids, m.ID)
		if strings.Contains(m.Text, "/quiz/guest/") {
			split = m.Text
		}
	}
	if len(ids) != 2 || !strings.Contains(split, "1–20") || !strings.Contains(split, "21–40") || generated.Load() != 4 || verified.Load() != 4 {
		t.Fatal("missing draft/partitioned delivery or repeated provider work", len(ids), generated.Load(), verified.Load())
	}
	wabot.Ack(ctx, ids)
	if got := turn(ctx, "inactive-cancel", "Отмени последний квиз, пожалуйста"); got != split {
		t.Fatalf("completed result after ack/cancel did not match the delivered quiz: %q", got)
	}
}
