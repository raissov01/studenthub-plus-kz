package wabot

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

func trainingFixture() (Incoming, TrainingTurn) {
	address := nextChat(false)
	return Incoming{ID: rand.Text(), Chat: address, Sender: address, Text: "Explain the difference between mass and weight."}, TrainingTurn{
		Reply: "Mass measures matter. Weight is the force due to gravity.", Actions: []string{"chat"}, Lang: "en", Result: "answered", Model: "fixture-model-v1",
	}
}

func optInTraining(t *testing.T, s Settings, in Incoming, uid int64) TrainingConsent {
	t.Helper()
	ctx := context.Background()
	if err := SetTrainingConsent(ctx, s, in.Chat, uid, true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := SetTrainingConsent(ctx, s, in.Chat, uid, false); err != nil {
			t.Fatal(err)
		}
	})
	c, err := GetTrainingConsent(ctx, s, in.Chat, uid)
	if err != nil || !c.Enabled() {
		t.Fatal("explicit consent missing", err)
	}
	return c
}

func TestTrainingOptInRevocationAndBinding(t *testing.T) {
	testdb.Need(t)
	ctx := context.Background()
	s := env(t, true)
	in, turn := trainingFixture()
	if err := SetTrainingConsent(ctx, s, nextChat(true), 0, true); !errors.Is(err, errTrainingScope) {
		t.Fatal("a group obtained a training grant", err)
	}
	off, err := GetTrainingConsent(ctx, s, in.Chat, 0)
	if err != nil || off.Enabled() {
		t.Fatal("capture enabled by default", err)
	}
	if ok, err := RecordTrainingExample(ctx, s, off, in, turn); err != nil || ok {
		t.Fatal("captured before consent", err)
	}
	grant := optInTraining(t, s, in, 0)
	other, _ := trainingFixture()
	if ok, err := RecordTrainingExample(ctx, s, grant, other, turn); err != nil || ok {
		t.Fatal("grant used by another chat", err)
	}
	if ok, err := RecordTrainingExample(ctx, s, grant, in, turn); err != nil || !ok {
		t.Fatal("eligible opt-in turn missing", err)
	}
	if ok, err := RecordTrainingExample(ctx, s, grant, in, turn); err != nil || ok {
		t.Fatal("duplicate delivery stored twice", err)
	}
	if err := SetTrainingConsent(ctx, s, in.Chat, 0, false); err != nil {
		t.Fatal(err)
	}
	fresh := optInTraining(t, s, in, 0)
	if fresh.id == grant.id {
		t.Fatal("reused revoked grant")
	}
	in.ID = rand.Text()
	if ok, err := RecordTrainingExample(ctx, s, grant, in, turn); err != nil || ok {
		t.Fatal("revoked in-flight turn persisted after re-enrollment", err)
	}
	uid := newUser(t, "kk")
	linkChat(t, s, uid, in.Chat)
	guest, err := GetTrainingConsent(ctx, s, in.Chat, 0)
	if err != nil || guest.Enabled() {
		t.Fatal("guest opt-in survived account binding", err)
	}
	if err := SetTrainingConsent(ctx, s, in.Chat, 0, true); !errors.Is(err, errTrainingScope) {
		t.Fatal("guest opt-in allowed on a linked chat", err)
	}
	linked := optInTraining(t, s, in, uid)
	if ok, err := RecordTrainingExample(ctx, s, linked, in, turn); err != nil || !ok {
		t.Fatal("linked example missing", err)
	}
	if err := SetTrainingConsent(ctx, s, other.Chat, uid, true); err == nil {
		t.Fatal("consent accepted a mismatched linked chat")
	}
	agentFixtureExec(t, `delete from users where id=$1`, uid)
	var count int
	if err := db.QueryRow(ctx, `select count(*) from wa_training_examples where consent_id in ($1::uuid,$2::uuid,$3::uuid)`, grant.id, fresh.id, linked.id).Scan(&count); err != nil || count != 0 {
		t.Fatal("revocation or account deletion retained samples", count, err)
	}
}

func TestTrainingLocalFilterAndScope(t *testing.T) {
	in, turn := trainingFixture()
	if _, ok := sanitizeTrainingTurn(in, turn); !ok {
		t.Fatal("ordinary educational answer refused")
	}
	for _, question := range []string{
		"My password is a fixture.", "Send to fake@example.invalid", "My name is a fixture",
		"Мой ИИН указан в справке", "Call +1 (555) 010-0000", "тест １２３４５６", "Read this https://example.invalid/private",
		"Mathematics — 85, physics — 93", "meet at 09:00", "use API_KEY from the example", "do you know Example Person?",
		"look up abcdefghijklmnopqrstuvwxyzABCDEFG", "Аты-жөнім құжатта көрсетілген",
	} {
		copy := in
		copy.Text = question
		if _, ok := sanitizeTrainingTurn(copy, turn); ok {
			t.Fatal("private input accepted")
		}
		badReply := turn
		badReply.Reply = question
		if _, ok := sanitizeTrainingTurn(in, badReply); ok {
			t.Fatal("private reply accepted")
		}
	}
	for _, kind := range []string{"grades", "certificate", "timetable", "exam_schedule", "exam_calc", "voice", "unknown"} {
		c := turn
		c.Actions = []string{"chat", kind}
		if _, ok := sanitizeTrainingTurn(in, c); ok {
			t.Fatal("restricted tool accepted", kind)
		}
	}
	for _, change := range []func(*Incoming){
		func(c *Incoming) { c.Group = true }, func(c *Incoming) { c.FromMe = true }, func(c *Incoming) { c.Forwarded = true },
		func(c *Incoming) { c.Document = &Document{} }, func(c *Incoming) { c.Sender = nextChat(false) },
	} {
		c := in
		change(&c)
		if _, ok := sanitizeTrainingTurn(c, turn); ok {
			t.Fatal("ineligible message accepted")
		}
	}
	in.Text = "Make 20 questions from a physics topic."
	if _, ok := sanitizeTrainingTurn(in, turn); !ok {
		t.Fatal("explicit educational quiz count rejected")
	}
}

func TestTrainingEncryptedPendingReviewAndApprovedExport(t *testing.T) {
	testdb.Need(t)
	ctx := context.Background()
	s := env(t, true)
	in, turn := trainingFixture()
	c := optInTraining(t, s, in, 0)
	var ids []string
	for _, q := range []string{"Explain the difference between mass and weight.", "Explain how gravity acts on objects.", "Explain how springs store energy."} {
		in.ID = rand.Text()
		in.Text = q
		if ok, err := RecordTrainingExample(ctx, s, c, in, turn); err != nil || !ok {
			t.Fatal("missing fixture example", err)
		}
		var id, enc string
		if err := db.QueryRow(ctx, `select id,payload_enc from wa_training_examples where consent_id=$1::uuid and event_hash=$2 and quality='pending'`,
			c.id, s.Hash("training-event", c.id+"\x00"+in.ID)).Scan(&id, &enc); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
		if strings.Contains(enc, q) || strings.Contains(enc, in.Chat) || strings.Contains(enc, in.ID) || strings.Contains(enc, turn.Reply) {
			t.Fatal("sensitive data persisted as plaintext")
		}
		if _, err := s.Open(0, enc); !errors.Is(err, errCipher) {
			t.Fatal("functional key decrypted training data", err)
		}
	}
	var out bytes.Buffer
	if n, err := ExportApprovedTrainingJSONL(ctx, s, &out); err != nil || n != 0 || out.Len() != 0 {
		t.Fatal("automatic approval or export", n, err)
	}
	pending, err := ReviewTrainingExamples(ctx, s, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	seen := false
	for _, item := range pending {
		if item.ID == ids[0] {
			seen = len(item.Sample.Messages) == 2 && item.Sample.Lang == "en" && item.Sample.Model == turn.Model && item.Sample.Version == trainingAgentVersion
		}
	}
	if !seen {
		t.Fatal("review lacks sanitized text or provenance")
	}
	if err := SetTrainingQuality(ctx, ids[0], "approved"); err != nil {
		t.Fatal(err)
	}
	if err := SetTrainingQuality(ctx, ids[1], "rejected"); err != nil {
		t.Fatal(err)
	}
	if n, err := ExportApprovedTrainingJSONL(ctx, s, &out); err != nil || n != 1 {
		t.Fatal("approved export", n, err)
	}
	var sample TrainingSample
	if err := json.Unmarshal(out.Bytes(), &sample); err != nil || sample.Messages[0].Content != "Explain the difference between mass and weight." {
		t.Fatal("unexpected approved JSONL", err)
	}
	for _, internal := range []string{ids[0], c.id, in.Chat, in.ID, "consent_id", "subject_hash", "springs", "gravity acts"} {
		if strings.Contains(out.String(), internal) {
			t.Fatal("export leaked an internal identifier or unapproved sample")
		}
	}
	if err := SetTrainingQuality(ctx, ids[0], "rejected"); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if n, err := ExportApprovedTrainingJSONL(ctx, s, &out); err != nil || n != 0 || out.Len() != 0 {
		t.Fatal("withdrawn approval still exported", n, err)
	}
	if err := SetTrainingQuality(ctx, ids[0], "approved"); err != nil {
		t.Fatal(err)
	}
	agentFixtureExec(t, `update wa_training_examples set payload_enc=(select payload_enc from wa_training_examples where id=$1) where id=$2`, ids[1], ids[0])
	out.Reset()
	if _, err := ExportApprovedTrainingJSONL(ctx, s, &out); !errors.Is(err, errCipher) || out.Len() != 0 {
		t.Fatal("export accepted swapped payload", err)
	}
	if err := SetTrainingConsent(ctx, s, in.Chat, 0, false); err != nil {
		t.Fatal(err)
	}
	if n, err := ExportApprovedTrainingJSONL(ctx, s, &out); err != nil || n != 0 {
		t.Fatal("exported revoked samples", n, err)
	}
}

func TestTrainingQuotaExpiryAndServerOnlyTables(t *testing.T) {
	testdb.Need(t)
	ctx := context.Background()
	s := env(t, true)
	in, turn := trainingFixture()
	c := optInTraining(t, s, in, 0)
	for i := range maxTrainingPerGrant + 1 {
		in.ID = fmt.Sprintf("test-%d", i)
		ok, err := RecordTrainingExample(ctx, s, c, in, turn)
		if err != nil || ok != (i < maxTrainingPerGrant) {
			t.Fatal("per-grant quota", i, ok, err)
		}
	}
	var lifetimeSeconds int64
	if err := db.QueryRow(ctx, `select extract(epoch from (expires_at-created_at))::bigint from wa_training_examples where consent_id=$1::uuid limit 1`, c.id).Scan(&lifetimeSeconds); err != nil || time.Duration(lifetimeSeconds)*time.Second != 90*24*time.Hour {
		t.Fatal("unexpected retention", err)
	}
	agentFixtureExec(t, `update wa_training_examples set quality='approved',expires_at=now()-interval '1 second' where consent_id=$1::uuid`, c.id)
	if n, err := ExportApprovedTrainingJSONL(ctx, s, &bytes.Buffer{}); err != nil || n != 0 {
		t.Fatal("expired samples exported", n, err)
	}
	if err := sweepAgentTraining(ctx); err != nil {
		t.Fatal(err)
	}
	var rows int
	if err := db.QueryRow(ctx, `select count(*) from wa_training_examples where consent_id=$1::uuid`, c.id).Scan(&rows); err != nil || rows != 0 {
		t.Fatal("sweep retained expired samples", err)
	}
	agentFixtureExec(t, `update wa_training_consents set expires_at=now()-interval '1 second' where id=$1::uuid`, c.id)
	if ok, err := RecordTrainingExample(ctx, s, c, in, turn); err != nil || ok {
		t.Fatal("expired grant accepted", err)
	}
	for _, name := range []string{"wa_training_consents", "wa_training_examples"} {
		err := db.WithUser(ctx, 1, func(tx pgx.Tx) error {
			_, e := tx.Exec(ctx, "select 1 from "+pgx.Identifier{name}.Sanitize())
			return e
		})
		var deny *pgconn.PgError
		if !errors.As(err, &deny) || deny.Code != "42501" {
			t.Fatal(name, "student role could read training data", err)
		}
	}
}
