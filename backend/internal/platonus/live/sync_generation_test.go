package live

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/notify"
)

func TestSyncDiscardsResponsesAfterLinkChanges(t *testing.T) {
	for _, tc := range []struct {
		name         string
		path         string
		relink       bool
		personDown   bool
		sessionEnded bool
	}{
		{name: "disconnect before successful gradebook", path: "/current_progress_gradebook_student"},
		{name: "relink before successful gradebook", path: "/current_progress_gradebook_student", relink: true},
		{name: "relink before provider failure", path: auth.PlatonusHealthPath, relink: true, personDown: true},
		{name: "relink before session rejection", path: auth.PlatonusHealthPath, relink: true, sessionEnded: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("OPENAI_API_KEY", "")
			m := newMini(t)
			uid := student(t, true, "")
			t.Cleanup(func() { exec(t, `delete from users where id = $1`, uid) })
			original := scalar[string](t, `select link_generation::text from platonus_links where user_id = $1`, uid)
			m.personDown.Store(tc.personDown)
			m.expired.Store(tc.sessionEnded)
			gate := &providerGate{path: tc.path, started: make(chan struct{}), release: make(chan struct{})}
			m.gate.Store(gate)
			release := sync.OnceFunc(func() { close(gate.release) })
			defer release()
			cctx, cancel := context.WithTimeout(ctx(), 8*time.Second)
			defer cancel()
			type outcome struct {
				result *Result
				err    error
			}
			done := make(chan outcome, 1)
			go func() {
				res, err := Sync(cctx, uid, ModeDaily)
				done <- outcome{res, err}
			}()
			select {
			case <-gate.started:
			case got := <-done:
				t.Fatalf("sync ended before the provider request: %+v, %v", got.result, got.err)
			case <-cctx.Done():
				t.Fatal("provider request did not reach the barrier")
			}

			// Disconnect must be able to commit while the provider request is still paused.
			writeCtx, writeCancel := context.WithTimeout(cctx, 2*time.Second)
			defer writeCancel()
			if err := db.Tx(writeCtx, func(tx pgx.Tx) error {
				_, err := tx.Exec(writeCtx, `delete from platonus_links where user_id = $1`, uid)
				return err
			}); err != nil {
				t.Fatalf("disconnect while provider was paused: %v", err)
			}
			var replacement syncLink
			var stateBefore string
			if tc.relink {
				exec(t, `insert into platonus_links (user_id, host, login_mask, session_ciphertext)
					values ($1, 'platonus.kazatu.kz', 'r.***nt', 'v1:new:session')`, uid)
				var err error
				replacement, err = claim(cctx, uid)
				if err != nil || replacement.generation == original {
					t.Fatalf("replacement claim: %+v, %v", replacement, err)
				}
				stateBefore = scalar[string](t, `select row_to_json(s)::text from platonus_sync s where user_id = $1`, uid)
			}
			release()
			select {
			case got := <-done:
				if got.result != nil || !errors.Is(got.err, errSyncSuperseded) {
					t.Fatalf("old sync result: %+v, %v", got.result, got.err)
				}
			case <-cctx.Done():
				t.Fatal("old sync did not finish")
			}
			if got := kinds(t, uid); len(got) != 0 {
				t.Fatalf("old provider snapshots survived: %v", got)
			}
			if got := scalar[int](t, `select count(*) from platonus_grade_observations where user_id = $1`, uid); got != 0 {
				t.Fatalf("old provider grade history survived: %d rows", got)
			}
			if got := scalar[bool](t, `select course is null and faculty is null and study_group is null and speciality is null from users where id = $1`, uid); !got {
				t.Fatal("old provider filled the user's profile")
			}
			if len(notesFor(uid)) != 0 {
				t.Fatal("old provider sent grade notifications")
			}
			if !tc.relink {
				if n := scalar[int](t, `select count(*) from platonus_sync where user_id = $1`, uid); n != 0 {
					t.Fatal("sync state survived disconnect")
				}
				return
			}
			if got := scalar[string](t, `select row_to_json(s)::text from platonus_sync s where user_id = $1`, uid); got != stateBefore {
				t.Fatalf("old sync changed the replacement's running claim: %s", got)
			}
			if status := scalar[string](t, `select status from platonus_links where user_id = $1`, uid); status != "active" {
				t.Fatalf("old sync changed the replacement's link status: %s", status)
			}
			if err := replacement.finish(cctx, "ok", nil, false, ""); err != nil {
				t.Fatal(err)
			}

			m.personDown.Store(false)
			m.expired.Store(false)
			m.providerStudentID.Store(98123)
			res, err := Sync(cctx, uid, ModeInitial)
			if err != nil || res.Status != "ok" {
				t.Fatalf("replacement sync failed: %+v, %v", res, err)
			}
			if got := scalar[int](t, `select (data->>'studentId')::int from platonus_snapshots where user_id = $1 and kind = 'card'`, uid); got != 98123 {
				t.Fatalf("replacement card student ID: %d", got)
			}
			if m.count(http.MethodGet+" /current_progress_gradebook_student") == 0 {
				t.Fatal("replacement did not fetch the gradebook")
			}
		})
	}
}

func TestSyncNoticeAcceptanceChecksLinkGeneration(t *testing.T) {
	t.Setenv("FEATURE_WEBPUSH", "false")
	uid := student(t, true, "")
	t.Cleanup(func() { exec(t, `delete from users where id = $1`, uid) })
	exec(t, `update users set bot_inactive = true where id = $1`, uid)
	old := syncLink{userID: uid, generation: scalar[string](t, `select link_generation::text from platonus_links where user_id = $1`, uid)}
	exec(t, `update platonus_links set link_generation = gen_random_uuid() where user_id = $1`, uid)
	current := syncLink{userID: uid, generation: scalar[string](t, `select link_generation::text from platonus_links where user_id = $1`, uid)}
	opts := notify.Opts{Key: "synthetic-sync-notice", AcceptGuard: old.acceptNotice}
	if _, err := notify.Send(ctx(), uid, notify.CatGrades, "Fixture notice", opts); !errors.Is(err, errSyncSuperseded) {
		t.Fatalf("obsolete notice was accepted: %v", err)
	}
	if n := scalar[int](t, `select count(*) from notifications where user_id = $1`, uid); n != 0 {
		t.Fatalf("obsolete notice wrote %d inbox rows", n)
	}
	if n := scalar[int](t, `select count(*) from notify_outbox where user_id = $1`, uid); n != 0 {
		t.Fatalf("obsolete notice wrote %d outbox rows", n)
	}
	opts.AcceptGuard = current.acceptNotice
	if result, err := notify.Send(ctx(), uid, notify.CatGrades, "Fixture notice", opts); err != nil || result != notify.Off {
		t.Fatalf("current notice acceptance: %s, %v", result, err)
	}
	if n := scalar[int](t, `select count(*) from notifications where user_id = $1`, uid); n != 1 {
		t.Fatalf("current notice wrote %d inbox rows", n)
	}
}
