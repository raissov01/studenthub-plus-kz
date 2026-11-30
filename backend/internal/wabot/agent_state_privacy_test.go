package wabot

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

func agentFixtureExec(t *testing.T, query string, args ...any) {
	t.Helper()
	ctx := context.Background()
	if err := db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, query, args...)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAgentThreadConcurrentCASAndExpiredIncarnation(t *testing.T) {
	testdb.Need(t)
	s := agentEnv(t)
	ctx := context.Background()
	key := s.HashHex("chat", nextChat(false))
	race := func(base agentThread) agentThread {
		t.Helper()
		type result struct {
			err    error
			thread agentThread
		}
		start := make(chan struct{})
		done := make(chan result, 2)
		for i := range 2 {
			go func() {
				copy := base
				copy.Source = fmt.Sprint("fixture-", i)
				<-start
				err := saveAgentThread(ctx, s, key, &copy)
				done <- result{err, copy}
			}()
		}
		close(start)
		var winner, loser result
		winner, loser = <-done, <-done
		if winner.err != nil {
			winner, loser = loser, winner
		}
		if winner.err != nil || !errors.Is(loser.err, errAgentConflict) || loser.thread.Revision != base.Revision {
			t.Fatalf("CAS results %v / %v", winner.err, loser.err)
		}
		stored, err := loadAgentThread(ctx, s, key)
		if err != nil || stored.Revision != winner.thread.Revision || stored.Source != winner.thread.Source {
			t.Fatal("winner was not persisted", err)
		}
		return stored
	}
	first := race(agentThread{})
	second := race(first)
	agentFixtureExec(t, `update wa_agent_threads set expires_at = now() - interval '1 second' where chat_hash = $1`, key)
	if err := saveAgentThread(ctx, s, key, &second); !errors.Is(err, errAgentConflict) {
		t.Fatal("expired checkpoint resurrected", err)
	}
	empty, err := loadAgentThread(ctx, s, key)
	if err != nil || empty.Revision != "" || empty.Source != "" {
		t.Fatal("expired checkpoint was visible", err)
	}
	fresh := race(empty)
	if fresh.Revision == first.Revision || fresh.Revision == second.Revision {
		t.Fatal("new incarnation reused an earlier revision")
	}
	for _, stale := range []agentThread{first, second} {
		if err := saveAgentThread(ctx, s, key, &stale); !errors.Is(err, errAgentConflict) {
			t.Fatal("stale reader replaced a new incarnation", err)
		}
	}
	agentFixtureExec(t, `delete from wa_agent_threads where chat_hash=$1`, key)
	if err := saveAgentThread(ctx, s, key, &fresh); !errors.Is(err, errAgentConflict) {
		t.Fatal("stale update inserted a missing row", err)
	}
}

func TestAgentCheckpointCipherBindsChatRevisionAndKey(t *testing.T) {
	testdb.Need(t)
	ctx := context.Background()
	s := agentEnv(t)
	a, b := s.HashHex("chat", nextChat(false)), s.HashHex("chat", nextChat(false))
	ta, tb := agentThread{Source: "fixture-a"}, agentThread{Source: "fixture-b"}
	if err := saveAgentThread(ctx, s, a, &ta); err != nil {
		t.Fatal(err)
	}
	if err := saveAgentThread(ctx, s, b, &tb); err != nil {
		t.Fatal(err)
	}
	for key, source := range map[string]string{a: ta.Source, b: tb.Source} {
		stored, err := loadAgentThread(ctx, s, key)
		if err != nil || stored.Source != source {
			t.Fatal("chat scope mismatch", err)
		}
	}
	var oldCipher string
	if err := db.QueryRow(ctx, `select payload_enc from wa_agent_threads where chat_hash=$1`, a).Scan(&oldCipher); err != nil {
		t.Fatal(err)
	}
	// Move the entire ciphertext/revision pair across chat keys.
	agentFixtureExec(t, `update wa_agent_threads set payload_enc=$1,revision=$2 where chat_hash=$3`, oldCipher, ta.Revision, b)
	if got, err := loadAgentThread(ctx, s, b); !errors.Is(err, errCipher) || got.Source != "" {
		t.Fatal("accepted wrong chat cipher", err)
	}
	if got, err := loadAgentThread(ctx, Settings{Key: []byte(strings.Repeat("k", 32))}, a); !errors.Is(err, errCipher) || got.Source != "" {
		t.Fatal("accepted wrong key", err)
	}
	if err := saveAgentThread(ctx, s, a, &ta); err != nil {
		t.Fatal(err)
	}
	agentFixtureExec(t, `update wa_agent_threads set payload_enc=$1 where chat_hash=$2`, oldCipher, a)
	if got, err := loadAgentThread(ctx, s, a); !errors.Is(err, errCipher) || got.Source != "" {
		t.Fatal("accepted obsolete ciphertext", err)
	}
}

func agentFixtureJob(t *testing.T, s Settings, address string, uid int64) string {
	t.Helper()
	var user *auth.User
	if uid != 0 {
		user = &auth.User{ID: uid}
	}
	key := s.HashHex("chat", address)
	id, err := queueAgentQuiz(context.Background(), s, Incoming{ID: rand.Text(), Chat: address}, 0, user, chat.WAAction{Kind: "quiz", Total: 50, Lang: "en"}, QuizRequest{OwnerKey: key, Count: 50, Lang: "en"})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func agentFixtureOutbox(t *testing.T, s Settings, jobID, encryptedFor, addressedTo string) string {
	t.Helper()
	enc, err := sealAgentData(s, "delivery/"+jobID, s.HashHex("chat", encryptedFor), "fixture-delivery", 16<<10)
	if err != nil {
		t.Fatal(err)
	}
	dest, err := s.Seal(0, addressedTo)
	if err != nil {
		t.Fatal(err)
	}
	var id string
	if err := db.QueryRow(context.Background(), `insert into wa_outbox(agent_job_id,agent_body_enc,chat_enc)
		values ($1::uuid,$2,$3) returning id::text`, jobID, enc, dest).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestAgentAccountBindingCascadesJobsThreadAndDeliveries(t *testing.T) {
	testdb.Need(t)
	ctx := context.Background()
	s := agentEnv(t)
	uid, other := newUser(t, "kk"), newUser(t, "kk")
	for _, change := range []string{"replace", "unlink", "delete"} {
		address := nextChat(false)
		linkChat(t, s, uid, address)
		key := s.HashHex("chat", address)
		state, err := loadAgentThread(ctx, s, key, uid)
		if err != nil || state.UserID != uid {
			t.Fatal("linked thread scope missing", err)
		}
		state.Source = "linked fixture"
		if err := saveAgentThread(ctx, s, key, &state); err != nil {
			t.Fatal(err)
		}
		for _, wrongOwner := range []int64{0, other} {
			foreign, err := loadAgentThread(ctx, s, key, wrongOwner)
			if err != nil || foreign.Source != "" || foreign.Revision != "" {
				t.Fatal("linked history exposed", err)
			}
		}
		job := agentFixtureJob(t, s, address, uid)
		first := agentFixtureOutbox(t, s, job, address, address)
		second := agentFixtureOutbox(t, s, job, address, address)
		agentFixtureExec(t, `update wa_agent_jobs set outbox_id=$1::uuid where id=$2::uuid`, first, job)
		switch change {
		case "replace":
			linkChat(t, s, uid, nextChat(false))
		case "unlink":
			if err := Unlink(ctx, uid); err != nil {
				t.Fatal(err)
			}
		case "delete":
			agentFixtureExec(t, `delete from users where id=$1`, uid)
		}
		var remains bool
		if err := db.QueryRow(ctx, `select exists(select 1 from wa_agent_threads where user_id=$1)
			or exists(select 1 from wa_agent_jobs where id=$2::uuid)
			or exists(select 1 from wa_outbox where id in ($3::uuid,$4::uuid))`, uid, job, first, second).Scan(&remains); err != nil || remains {
			t.Fatal(change, "retained account data", err)
		}
		old := agentThread{UserID: uid, Source: "stale fixture"}
		if err := saveAgentThread(ctx, s, key, &old); err == nil {
			t.Fatal(change, "accepted an obsolete linked writer")
		}
	}
}

func TestAgentStateRLSAndRestrictedRole(t *testing.T) {
	testdb.Need(t)
	ctx := context.Background()
	for _, name := range []string{"wa_agent_threads", "wa_agent_jobs", "wa_agent_artifacts", "wa_outbox"} {
		var secure bool
		if err := db.QueryRow(ctx, `select relrowsecurity and
			not has_table_privilege('app_user', oid, 'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER') and
			not has_any_column_privilege('app_user', oid, 'SELECT,INSERT,UPDATE,REFERENCES')
			from pg_class where oid=$1::regclass`, name).Scan(&secure); err != nil || !secure {
			t.Fatal(name, "server-only privileges missing", err)
		}
		err := db.WithUser(ctx, 1, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "select 1 from "+pgx.Identifier{name}.Sanitize()+" limit 1")
			return err
		})
		var denied *pgconn.PgError
		if !errors.As(err, &denied) || denied.Code != "42501" {
			t.Fatal(name, "restricted read did not fail closed", err)
		}
	}
}

func TestAgentArtifactsBoundedAndExpire(t *testing.T) {
	testdb.Need(t)
	ctx := context.Background()
	s := agentEnv(t)
	owner := s.HashHex("chat", nextChat(false))
	code := func() string { return rand.Text()[:16] + rand.Text()[:16] }
	data := []byte(`{"fixture":"study material"}`)
	var a, b string
	for i := range maxOwnerArtifacts {
		token := code()
		if err := SaveQuizArtifact(owner, token, data, time.Now().Add(48*time.Hour)); err != nil {
			t.Fatal(i, err)
		}
		if i == 0 {
			a = token
		}
		if i == 1 {
			b = token
		}
	}
	if err := SaveQuizArtifact(owner, code(), data, time.Now().Add(time.Hour)); !errors.Is(err, errAgentLimit) {
		t.Fatal("owner quota", err)
	}
	if err := SaveQuizArtifact(owner, code(), data, time.Now().Add(-time.Hour)); !errors.Is(err, errAgentLimit) {
		t.Fatal("expired insert", err)
	}
	ha, hb := s.Hash("agent-artifact", a), s.Hash("agent-artifact", b)
	var validTTL bool
	if err := db.QueryRow(ctx, `select expires_at = created_at + interval '24 hours' from wa_agent_artifacts where code_hash=$1`, ha).Scan(&validTTL); err != nil || !validTTL {
		t.Fatal("24h clamp", err)
	}
	agentFixtureExec(t, `update wa_agent_artifacts set payload_enc=(select payload_enc from wa_agent_artifacts where code_hash=$1) where code_hash=$2`, ha, hb)
	if got, err := LoadQuizArtifact(b); !errors.Is(err, errCipher) || got != nil {
		t.Fatal("accepted swapped artifact", err)
	}
	got, err := LoadQuizArtifact(a)
	if err != nil || string(got) != string(data) {
		t.Fatal("valid artifact unavailable", err)
	}
	agentFixtureExec(t, `update wa_agent_artifacts set expires_at=now() - interval '1 second' where owner_hash=$1`, owner)
	if _, err := LoadQuizArtifact(a); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("expired capability remained readable", err)
	}
	if err := sweepAgentState(ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRow(ctx, `select count(*) from wa_agent_artifacts where owner_hash=$1`, owner).Scan(&n); err != nil || n != 0 {
		t.Fatal("expired artifact retained", err, n)
	}
}

func TestAgentOutboxDropsExpiredAndMisaddressedCipher(t *testing.T) {
	testdb.Need(t)
	ctx := context.Background()
	s := agentEnv(t)
	address, other := nextChat(false), nextChat(false)
	job, exp := agentFixtureJob(t, s, address, 0), agentFixtureJob(t, s, other, 0)
	misaddressed := agentFixtureJob(t, s, address, 0)
	t.Cleanup(func() {
		agentFixtureExec(t, `delete from wa_agent_jobs where id in ($1::uuid,$2::uuid,$3::uuid)`, job, exp, misaddressed)
	})
	ok := agentFixtureOutbox(t, s, job, address, address)
	bad := agentFixtureOutbox(t, s, misaddressed, address, other)
	late := agentFixtureOutbox(t, s, exp, other, other)
	agentFixtureExec(t, `update wa_agent_jobs set status='completed' where id in ($1::uuid,$2::uuid,$3::uuid)`, job, exp, misaddressed)
	agentFixtureExec(t, `update wa_agent_jobs set expires_at=now()-interval '1 second' where id=$1::uuid`, exp)
	found := false
	for _, out := range deliverable(ctx, s) {
		switch out.ID {
		case ok:
			found = out.Chat == address && out.Text == "fixture-delivery"
		case bad, late:
			t.Fatal("unauthorized or expired delivery released")
		}
	}
	if !found {
		t.Fatal("valid encrypted delivery unavailable")
	}
}

func TestAgentCheckpointRetainsBoundedTextOnly(t *testing.T) {
	state := agentThread{Source: strings.Repeat("я", 9000), LastReplies: []Reply{
		{Audio: &Audio{}, Text: "fixture audio"}, {Document: &Document{}, Text: "fixture document"}, {Text: "allowed"},
	}, Task: chat.WAAction{Kind: "grades", Request: "fixture personal request"}}
	for range 20 {
		state.add(strings.Repeat("x", 2000), strings.Repeat("y", 1000))
	}
	state.History = append(state.History, chat.Msg{Role: "system", Content: "fixture system"}, chat.Msg{Role: "assistant", Content: map[string]any{"type": "image_url"}})
	if err := state.bound(); err != nil {
		t.Fatal(err)
	}
	if len(state.History) != 8 || len(state.LastReplies) != 1 || state.LastReplies[0].Text != "allowed" || len([]rune(state.Source)) != 8000 || state.Task.Kind != "" {
		t.Fatal("checkpoint leaked unsupported metadata or exceeded its limits")
	}
	state.Attachment = &Document{Data: make([]byte, 4<<20+1)}
	if err := state.bound(); !errors.Is(err, errAgentLimit) {
		t.Fatal("accepted oversized attachment", err)
	}
	state = agentThread{History: []chat.Msg{{Role: "assistant", Content: strings.Repeat("x", 15000)}}}
	if err := state.bound(); err != nil || len(state.History) != 0 {
		t.Fatal("malformed singleton history retained", err)
	}
}

func TestAgentActiveThreadDeadlineAndBoundedSweep(t *testing.T) {
	testdb.Need(t)
	ctx := context.Background()
	s := agentEnv(t)
	key := s.HashHex("chat", nextChat(false))
	state := agentThread{}
	if err := saveAgentThread(ctx, s, key, &state); err != nil {
		t.Fatal(err)
	}
	var deadline, after time.Time
	if err := db.QueryRow(ctx, `select expires_at from wa_agent_threads where chat_hash=$1`, key).Scan(&deadline); err != nil {
		t.Fatal(err)
	}
	state.Source = "fixture edit"
	if err := saveAgentThread(ctx, s, key, &state); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `select expires_at from wa_agent_threads where chat_hash=$1`, key).Scan(&after); err != nil || !deadline.Equal(after) {
		t.Fatal("active conversation extended its original retention", err)
	}
	keyPrefix := key[:12]
	agentFixtureExec(t, `insert into wa_agent_threads(chat_hash,revision,payload_enc,expires_at)
		select $1 || lpad(g::text,12,'0'),$2,'expired fixture',now()-interval '1 hour' from generate_series(1,260) g`, keyPrefix, rand.Text())
	if err := sweepAgentState(ctx); err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err := db.QueryRow(ctx, `select count(*) from wa_agent_threads where left(chat_hash,12)=$1 and expires_at<=now()`, keyPrefix).Scan(&remaining); err != nil || remaining < 4 || remaining >= 260 {
		t.Fatal("sweep ignored its per-pass limit", remaining, err)
	}
	if err := sweepAgentState(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `select count(*) from wa_agent_threads where left(chat_hash,12)=$1 and expires_at<=now()`, keyPrefix).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatal("later sweep left expired rows", remaining, err)
	}
}

func TestAgentStateRequiresConfiguredKey(t *testing.T) {
	t.Setenv("WA_DATA_KEY", "")
	owner, token := strings.Repeat("a", 24), strings.Repeat("B", 32)
	if err := SaveQuizArtifact(owner, token, []byte(`{}`), time.Now().Add(time.Hour)); !errors.Is(err, errCipher) {
		t.Fatal("missing key allowed artifact write", err)
	}
	if _, err := LoadQuizArtifact(token); !errors.Is(err, errCipher) {
		t.Fatal("missing key allowed artifact read", err)
	}
	if err := saveAgentThread(context.Background(), Settings{}, owner, &agentThread{}); !errors.Is(err, errCipher) {
		t.Fatal("missing key allowed thread write", err)
	}
}

func TestAgentArtifactGlobalByteBudgetProtectsExistingLinks(t *testing.T) {
	testdb.Need(t)
	s := agentEnv(t)
	owner := s.HashHex("chat", nextChat(false))
	t.Cleanup(func() { agentFixtureExec(t, `delete from wa_agent_artifacts where owner_hash=$1`, owner) })
	code := rand.Text()[:16] + rand.Text()[:16]
	payload := []byte(`{"fixture":"keep"}`)
	if err := SaveQuizArtifact(owner, code, payload, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	// Compressible placeholders exercise the aggregate SQL length check cheaply.
	// Every placeholder is smaller than the ciphertext's per-row limit.
	agentFixtureExec(t, `insert into wa_agent_artifacts(code_hash,owner_hash,payload_enc,expires_at)
		select sha256(convert_to($1 || g::text,'UTF8')),$1,repeat('x', $2),now() + interval '1 hour'
		from generate_series(1,8) g`, owner, maxArtifactBytes/8)
	second := rand.Text()[:16] + rand.Text()[:16]
	if err := SaveQuizArtifact(owner, second, payload, time.Now().Add(time.Hour)); !errors.Is(err, errAgentLimit) {
		t.Fatal("global byte limit was ignored", err)
	}
	if got, err := LoadQuizArtifact(code); err != nil || string(got) != string(payload) {
		t.Fatal("storage pressure invalidated an issued link", err)
	}
}

func TestAgentLegacyCertificateSessionCannotCrossBinding(t *testing.T) {
	testdb.Need(t)
	ctx := context.Background()
	s := env(t, true)
	first, second := newUser(t, "kk"), newUser(t, "ru")
	oldChat, newChat := nextChat(false), nextChat(false)
	oldHash := s.Hash("chat", oldChat)
	linkChat(t, s, first, oldChat)
	if err := saveSession(ctx, s, oldChat, first, confirmSession(1)); err != nil {
		t.Fatal(err)
	}
	// Reissuing a code for the same owner and same chat keeps their own dialog.
	linkChat(t, s, first, oldChat)
	var count int
	if err := db.QueryRow(ctx, `select count(*) from wa_sessions where user_id=$1 and chat_hash=$2`, first, oldHash).Scan(&count); err != nil || count != 1 {
		t.Fatal("same binding lost its dialog", err)
	}
	linkChat(t, s, first, newChat)
	linkChat(t, s, second, oldChat)
	if err := db.QueryRow(ctx, `select count(*) from wa_sessions where chat_hash=$1`, oldHash).Scan(&count); err != nil || count != 0 {
		t.Fatal("new chat owner inherited a pending confirmation", err)
	}
	if err := saveSession(ctx, s, oldChat, second, confirmSession(2)); err != nil {
		t.Fatal(err)
	}
	// Even the previous binary's upsert must fail if an old request finishes late.
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `insert into wa_sessions(chat_hash,user_id,state,expires_at)
			values ($1,$2,'{"flow":"cert","step":"stale"}',now()+interval '1 minute')
			on conflict(chat_hash) do update set user_id=excluded.user_id,state=excluded.state`, oldHash, first)
		return err
	})
	var mismatch *pgconn.PgError
	if !errors.As(err, &mismatch) || mismatch.Code != "23503" {
		t.Fatal("stale dialog writer bypassed the current binding", err)
	}
	if err := db.QueryRow(ctx, `select count(*) from wa_sessions where chat_hash=$1 and user_id=$2 and state->>'step'<>'stale'`, oldHash, second).Scan(&count); err != nil || count != 1 {
		t.Fatal("stale writer replaced the current owner's dialog", err)
	}
	agentFixtureExec(t, `delete from wa_links where user_id=$1`, second)
	if err := db.QueryRow(ctx, `select count(*) from wa_sessions where chat_hash=$1`, oldHash).Scan(&count); err != nil || count != 0 {
		t.Fatal("unlink retained the certificate session", err)
	}
	if err := saveSession(ctx, s, newChat, first, confirmSession(1)); err != nil {
		t.Fatal(err)
	}
	agentFixtureExec(t, `update wa_sessions set expires_at=now()-interval '1 second' where user_id=$1`, first)
	if err := sweepAgentState(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `select count(*) from wa_sessions where user_id=$1`, first).Scan(&count); err != nil || count != 0 {
		t.Fatal("expired private dialog retained after idle sweep", err)
	}
}

func TestAgentPrivateCertificateAndReminderDeliveryBindings(t *testing.T) {
	testdb.Need(t)
	ctx := context.Background()
	s := env(t, true)
	uid, successor := newUser(t, "kk"), newUser(t, "ru")
	address := nextChat(false)
	linkChat(t, s, uid, address)
	if _, err := SetRemindLessons(ctx, uid, true); err != nil {
		t.Fatal(err)
	}
	f := useTools(t)
	f.pdfStatus = 200
	f.pdfGeneration = certDeliveryLink(t, uid)
	if queued, err := addPending(ctx, uid, 17, "", testCertificateTrackingRef, s.Hash("chat", address), Now()); err != nil || !queued {
		t.Fatalf("queue certificate: %v", err)
	}
	agentFixtureExec(t, `update wa_cert_pending set next_at=now()-interval '1 second' where user_id=$1 and application_id=17`, uid)
	var messages []OutMsg
	for _, m := range pendingCerts(ctx, s) {
		if m.Chat == address {
			messages = append(messages, m)
		}
	}
	if len(messages) != 2 || messages[1].Document == nil {
		t.Fatal("missing certificate producer fixtures")
	}
	orig := DueLessons
	t.Cleanup(func() { DueLessons = orig })
	DueLessons = func(_ context.Context, id int64, now time.Time) ([]Lesson, error) {
		if id != uid {
			return nil, nil
		}
		return []Lesson{{Date: now.Format("2006-01-02"), Starts: "09:00", Subject: "fixture lesson", Left: 5}}, nil
	}
	for _, m := range lessonReminders(ctx, s) {
		if m.Chat == address {
			messages = append(messages, m)
		}
	}
	if len(messages) != 3 {
		t.Fatal("missing reminder producer fixture")
	}
	if err := enqueue(ctx, s, messages); err != nil {
		t.Fatal(err)
	}
	privateCount := func(id int64) int {
		t.Helper()
		var n int
		if err := db.QueryRow(ctx, `select count(*) from wa_outbox where private_user_id=$1 and private_chat_hash=$2`, id, s.Hash("chat", address)).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	delivered := func(want string) []OutMsg {
		var result []OutMsg
		for _, m := range deliverable(ctx, s) {
			if m.Chat == want {
				result = append(result, m)
			}
		}
		return result
	}
	if privateCount(uid) != 3 || len(delivered(address)) != 3 {
		t.Fatal("linked recipient did not receive the complete set")
	}
	var original string
	if err := db.QueryRow(ctx, `select chat_enc from wa_outbox where private_user_id=$1 and delivery_kind='reminder'`, uid).Scan(&original); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Open(0, original); !errors.Is(err, errCipher) {
		t.Fatal("private destination opened as a generic chat", err)
	}
	wrong := nextChat(false)
	moved, err := s.Seal(uid, wrong)
	if err != nil {
		t.Fatal(err)
	}
	agentFixtureExec(t, `update wa_outbox set chat_enc=$2,next_at=now()-interval '1 second' where private_user_id=$1 and delivery_kind='reminder'`, uid, moved)
	if len(delivered(wrong)) != 0 {
		t.Fatal("authenticated address did not match the binding's HMAC")
	}
	agentFixtureExec(t, `update wa_outbox set chat_enc=$2 where private_user_id=$1 and delivery_kind='reminder'`, uid, original)
	agentFixtureExec(t, `update wa_outbox set next_at=now()-interval '1 second' where private_user_id=$1`, uid)
	t.Setenv("FEATURE_WHATSAPP_PRIVATE", "false")
	if len(delivered(address)) != 0 {
		t.Fatal("private feature switch released linked mail")
	}
	t.Setenv("FEATURE_WHATSAPP_PRIVATE", "true")
	agentFixtureExec(t, `update users set consent_at=null where id=$1`, uid)
	if len(delivered(address)) != 0 {
		t.Fatal("delivery released after consent withdrawal")
	}
	agentFixtureExec(t, `update users set consent_at=now() where id=$1`, uid)
	agentFixtureExec(t, `insert into user_blocks(user_id,reason) values ($1,'fixture restriction')`, uid)
	if len(delivered(address)) != 0 {
		t.Fatal("restricted account released a queued private delivery")
	}
	agentFixtureExec(t, `delete from user_blocks where user_id=$1`, uid)
	if _, err := SetRemindLessons(ctx, uid, false); err != nil {
		t.Fatal(err)
	}
	if _, err := SetRemindLessons(ctx, uid, true); err != nil {
		t.Fatal(err)
	}
	if privateCount(uid) != 2 {
		t.Fatal("re-enrollment retained a reminder from the old subscription")
	}
	active := delivered(address)
	if len(active) != 2 {
		t.Fatal("unexpected deliveries after reminder opt-out", len(active))
	}
	for _, m := range active {
		if strings.Contains(m.Text, "fixture lesson") {
			t.Fatal("opted-out reminder released")
		}
	}
	linkChat(t, s, uid, nextChat(false))
	linkChat(t, s, successor, address)
	// Stale provider results are dropped individually; an unrelated general reply still enqueues.
	messages = append(messages, OutMsg{Chat: address, Text: "general fixture"})
	if err := enqueue(ctx, s, messages); err != nil {
		t.Fatal(err)
	}
	got := delivered(address)
	if privateCount(uid) != 0 || len(got) != 1 || got[0].Text != "general fixture" {
		t.Fatal("private data crossed chat replacement, or general delivery was lost")
	}
	if err := Ack(ctx, []string{got[0].ID}); err != nil {
		t.Fatal(err)
	}
	if err := enqueue(ctx, s, []OutMsg{{privateUserID: successor, privateKind: "certificate", certificateLinkGeneration: certDeliveryLink(t, successor),
		Chat: address, Document: messages[1].Document}}); err != nil {
		t.Fatal(err)
	}
	if privateCount(successor) != 1 {
		t.Fatal("new recipient could not enqueue their own fixture")
	}
	agentFixtureExec(t, `delete from users where id=$1`, successor)
	if privateCount(successor) != 0 || len(delivered(address)) != 0 {
		t.Fatal("deleted account retained a pending private delivery")
	}
}

func TestAgentPreMigrationPrivateOutboxQuarantineKeepsGroups(t *testing.T) {
	testdb.Need(t)
	ctx := context.Background()
	s := env(t, true)
	private, group := nextChat(false), nextChat(true)
	seed := func(address, body string, document bool) string {
		t.Helper()
		enc, err := s.Seal(0, address)
		if err != nil {
			t.Fatal(err)
		}
		name := ""
		var data []byte
		if document {
			name = "fixture.pdf"
			data = []byte("fixture")
		}
		var id string
		if err := db.QueryRow(ctx, `insert into wa_outbox(chat_enc,body,doc_name,doc_data)
			values ($1,$2,$3,$4) returning id::text`, enc, body, name, data).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	oldPDF := seed(private, "", true)
	oldText := seed(private, "Class in 5 min: fixture subject", false)
	groupPost := seed(group, "Class in 5 min: public group post", false)
	general := seed(private, "General study notice.", false)
	expired := seed(private, "", true)
	agentFixtureExec(t, `update wa_outbox set created_at=now()-interval '25 hours' where id=$1::uuid`, expired)
	if err := sweepAgentState(ctx); err != nil {
		t.Fatal(err)
	}
	found, foundGeneral := false, false
	for _, m := range deliverable(ctx, s) {
		switch m.ID {
		case oldPDF, oldText:
			t.Fatal("ownerless old private delivery released")
		case groupPost:
			found = m.Chat == group
		case general:
			foundGeneral = m.Chat == private
		}
	}
	if !found || !foundGeneral {
		t.Fatal("existing group announcement or general reply dropped")
	}
	var n int
	if err := db.QueryRow(ctx, `select count(*) from wa_outbox where id in ($1::uuid,$2::uuid,$3::uuid)`, oldPDF, oldText, expired).Scan(&n); err != nil || n != 0 {
		t.Fatal("quarantined legacy private payload retained after poll", n, err)
	}
	if err := Ack(ctx, []string{groupPost, general}); err != nil {
		t.Fatal(err)
	}
}

func TestAgentRecoveryAddressStaysInItsEncryptedScope(t *testing.T) {
	testdb.Need(t)
	ctx := context.Background()
	s := agentEnv(t)
	address := nextChat(false)
	key := s.HashHex("chat", address)
	state := agentThread{PendingQueue: &agentQueueIntent{Address: address, EventID: "fixture-event", Action: chat.WAAction{Kind: "quiz", Total: 50}, Request: QuizRequest{OwnerKey: key, Count: 50}}}
	if err := saveAgentThread(ctx, s, key, &state); err != nil {
		t.Fatal(err)
	}
	var scheduled bool
	var enc string
	if err := db.QueryRow(ctx, `select payload_enc,queue_recover_at>now() and queue_recoveries=0 from wa_agent_threads where chat_hash=$1`, key).Scan(&enc, &scheduled); err != nil || !scheduled || strings.Contains(enc, address) {
		t.Fatal("pending checkpoint exposed its address or lacked recovery metadata", err)
	}
	stored, err := loadAgentThread(ctx, s, key)
	if err != nil || stored.PendingQueue == nil || stored.PendingQueue.Address != address {
		t.Fatal("recovery lost its authorized destination", err)
	}
	stored.PendingQueue.BindingOwnerID = -1
	if err := saveAgentThread(ctx, s, key, &stored); !errors.Is(err, errCipher) {
		t.Fatal("negative binding owner accepted", err)
	}
	linked := newUser(t, "kk")
	linkChat(t, s, linked, address)
	stored.PendingQueue.BindingOwnerID, stored.UserID = linked+1, linked
	if err := saveAgentThread(ctx, s, key, &stored); !errors.Is(err, errCipher) {
		t.Fatal("linked checkpoint accepted a different binding owner", err)
	}
	stored.UserID, stored.PendingQueue.BindingOwnerID = 0, linked
	if err := saveAgentThread(ctx, s, key, &stored); err != nil {
		t.Fatal("guest task lost its actual chat binding", err)
	}
	state.Revision = stored.Revision
	for _, invalid := range []string{nextChat(false), nextChat(true)} {
		stored.PendingQueue.Address = invalid
		if err := saveAgentThread(ctx, s, key, &stored); !errors.Is(err, errCipher) {
			t.Fatal("accepted a different recovery recipient", err)
		}
	}
	agentFixtureExec(t, `update wa_agent_threads set queue_recoveries=2 where chat_hash=$1`, key)
	state.PendingQueue = nil
	if err := saveAgentThread(ctx, s, key, &state); err != nil {
		t.Fatal(err)
	}
	var cleared bool
	if err := db.QueryRow(ctx, `select queue_recover_at is null and queue_recoveries=0 from wa_agent_threads where chat_hash=$1`, key).Scan(&cleared); err != nil || !cleared {
		t.Fatal("finished checkpoint retained recovery work", err)
	}
}
