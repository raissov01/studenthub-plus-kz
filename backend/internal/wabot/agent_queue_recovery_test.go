package wabot

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

func TestAgentJobPendingIntentRecoveryScopesAndRetryCap(t *testing.T) {
	for _, tc := range []struct {
		name                                     string
		linkedAtStart, linkLater, exists, capped bool
		wantJob                                  bool
	}{
		{name: "before job insert", wantJob: true},
		{name: "after job insert before receipt", exists: true, wantJob: true},
		{name: "linked guest stays anonymous with private features off", linkedAtStart: true, wantJob: true},
		{name: "guest request is not inherited by new account", linkLater: true},
		{name: "abandoned third recovery does not start a fourth insert", capped: true},
		{name: "abandoned third recovery still finds its committed job", exists: true, capped: true, wantJob: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testdb.Need(t)
			ctx := context.Background()
			s := agentEnv(t)
			address := nextChat(false)
			key := s.HashHex("chat", address)
			var binding int64
			if tc.linkedAtStart {
				binding = newUser(t, "ru")
				linkChat(t, s, binding, address)
				t.Setenv("FEATURE_WHATSAPP_PRIVATE", "false")
			}
			action := chat.WAAction{Kind: "quiz", Topic: "Mechanics", Source: "topic", Lang: "en", Total: 40}
			req := QuizRequest{Count: 40, OwnerKey: key, Lang: "en", Topic: action.Topic}
			p := &agentQueueIntent{Address: address, BindingOwnerID: binding, EventID: "recover-this-quiz", Action: action, Request: req}
			state := agentThread{Task: action, PendingQueue: p}
			state.reserve(p.EventID)
			if err := saveAgentThread(ctx, s, key, &state); err != nil {
				t.Fatal(err)
			}
			if tc.linkLater {
				linkChat(t, s, newUser(t, "ru"), address)
			}
			var original string
			if tc.exists {
				var err error
				original, err = queueAgentQuiz(ctx, s, Incoming{ID: p.EventID, Chat: address}, p.Index, nil, action, req)
				if err != nil {
					t.Fatal(err)
				}
			}
			t.Cleanup(func() {
				if err := db.Tx(ctx, func(tx pgx.Tx) error {
					_, err := tx.Exec(ctx, "delete from wa_agent_jobs where chat_hash=$1", key)
					return err
				}); err != nil {
					t.Error(err)
				}
			})
			earlierAttempts := 0
			if tc.capped {
				earlierAttempts = maxAgentAttempts
			}
			if err := db.Tx(ctx, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, `update wa_agent_threads set queue_recover_at=now(),queue_recoveries=$2 where chat_hash=$1`, key, earlierAttempts)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := recoverAgentQueueIntents(ctx, s); err != nil {
					t.Fatal(err)
				}
			}
			saved, err := loadAgentThread(ctx, s, key)
			if err != nil || saved.PendingQueue != nil || saved.interrupted(p.EventID) {
				t.Fatal("recovered intent retained pending state", err)
			}
			if r, ok := saved.replay(p.EventID); !ok || len(r) == 0 {
				t.Fatal("missing recovery receipt")
			}
			var jobs, linkedJobs int
			if err := db.QueryRow(ctx, `select count(*),count(user_id) from wa_agent_jobs where chat_hash=$1`, key).Scan(&jobs, &linkedJobs); err != nil {
				t.Fatal(err)
			}
			if tc.wantJob {
				if jobs != 1 || linkedJobs != 0 || saved.JobID == "" || (original != "" && saved.JobID != original) {
					t.Fatal("lost, duplicated or escalated guest job", jobs, linkedJobs, original, saved.JobID)
				}
			} else if jobs != 0 || saved.JobID != "" {
				t.Fatal("unexpected job after scope change or exhausted recovery", jobs, saved.JobID)
			}
		})
	}
}
