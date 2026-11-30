package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

func TestPlatonusImportStorageFailurePreservesIdentity(t *testing.T) {
	testdb.Need(t)
	newPlatonus(t).use(t)
	linkSession := platonusUser(t)
	linkUser := mustAtoi(whoami(linkSession))
	signInLogin := fmt.Sprintf("failedimport%d", tgSeq.Add(1))
	code, out, _ := signIn(t, signInLogin, testPlatonusPass)
	if code != http.StatusOK {
		t.Fatalf("initial sign-in: %d %v", code, out)
	}
	signInUser := userIDOf(t, out)
	exec(t, `update users set consent_at = now() where id = $1`, signInUser)

	// A PostgreSQL statement error aborts the savepoint, which the identity transaction must survive.
	exec(t, fmt.Sprintf(`alter table platonus_links add constraint reject_test_import
		check (user_id not in (%d, %d)) not valid`, linkUser, signInUser))
	t.Cleanup(func() { exec(t, `alter table platonus_links drop constraint reject_test_import`) })
	oldHook := OnPlatonusSessionStored
	t.Cleanup(func() { OnPlatonusSessionStored = oldHook })
	syncs := 0
	OnPlatonusSessionStored = func(int64) { syncs++ }

	linkLogin := fmt.Sprintf("failedlink%d", tgSeq.Add(1))
	code, out = platonusCall(t, "POST", "/api/me/platonus", connBody(linkLogin, testPlatonusPass), linkSession)
	if result, _ := out["platonusImport"].(map[string]any); code != http.StatusOK || result["status"] != "error" {
		t.Fatalf("link with refused import: %d %v", code, out)
	}
	if count(t, `select count(*) from audit_log where target_id = $1 and action = 'platonus_link'`, linkUser) != 1 {
		t.Fatal("the identity link did not commit")
	}
	code, out, cookie := signIn(t, signInLogin, testPlatonusPass, "session")
	if result, _ := out["platonusImport"].(map[string]any); code != http.StatusOK || result["status"] != "error" || whoami(cookie) != fmt.Sprint(signInUser) {
		t.Fatalf("sign-in with refused import: %d %v", code, out)
	}
	if count(t, `select count(*) from users where id in ($1, $2) and platonus_subject is not null
		and university_verified_at is not null`, linkUser, signInUser) != 2 {
		t.Fatal("the verified identities did not survive the failed storage")
	}
	if count(t, `select count(*) from platonus_links where user_id in ($1, $2)`, linkUser, signInUser) != 0 || syncs != 0 {
		t.Fatal("failed storage kept a connection or started sync")
	}
}

func TestPlatonusExplicitImportReleasesPreviousSyncClaim(t *testing.T) {
	testdb.Need(t)
	f := newPlatonus(t)
	f.use(t)
	cookie, userID, login := connected(t, f)
	exec(t, `insert into platonus_sync (user_id, daily_at, semester_at, semester_key, last_status, last_error, running_since, updated_at)
		values ($1, '2026-10-01T00:00:00Z', '2026-09-01T00:00:00Z', '2026-1', 'partial', 'transcript', now(), '2026-10-01T01:00:00Z')`, userID)
	exec(t, `insert into platonus_snapshots (user_id, kind, data, semester_key, fetched_at)
		values ($1, 'transcript', '{"fixture":true}', '2026-1', '2026-10-01T00:00:00Z')`, userID)
	ctx := context.Background()
	type state struct {
		generation, ciphertext, password, cadence, snapshot, running string
	}
	read := func() state {
		t.Helper()
		var s state
		err := db.QueryRow(ctx, `select l.link_generation::text, l.session_ciphertext, coalesce(l.password_ciphertext, ''),
			(to_jsonb(s) - 'running_since')::text, to_jsonb(p)::text, coalesce(s.running_since::text, '')
			from platonus_links l join platonus_sync s on s.user_id = l.user_id
			join platonus_snapshots p on p.user_id = l.user_id and p.kind = 'transcript' where l.user_id = $1`, userID).
			Scan(&s.generation, &s.ciphertext, &s.password, &s.cadence, &s.snapshot, &s.running)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	original := read()
	conn, err := OpenPlatonusConn(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Refresh(ctx); err != nil {
		t.Fatalf("routine refresh: %v", err)
	}
	refreshed := read()
	if refreshed.generation != original.generation || refreshed.ciphertext == original.ciphertext ||
		refreshed.cadence != original.cadence || refreshed.snapshot != original.snapshot || refreshed.running != original.running {
		t.Fatal("routine refresh disturbed the generation, sync claim, or cache")
	}

	// Fail the claim reset after the credential upsert to exercise rollback of the entire savepoint.
	exec(t, fmt.Sprintf(`alter table platonus_sync add constraint require_test_sync_claim
		check (user_id <> %d or running_since is not null) not valid`, userID))
	t.Cleanup(func() { exec(t, `alter table platonus_sync drop constraint if exists require_test_sync_claim`) })
	oldHook := OnPlatonusSessionStored
	t.Cleanup(func() { OnPlatonusSessionStored = oldHook })
	syncs := 0
	OnPlatonusSessionStored = func(int64) { syncs++ }
	code, out := platonusCall(t, "POST", "/api/me/platonus", connBody(login, testPlatonusPass), cookie)
	if result, _ := out["platonusImport"].(map[string]any); code != http.StatusOK || result["status"] != "error" || syncs != 0 {
		t.Fatalf("optional storage rollback: %d %v, sync calls %d", code, out, syncs)
	}
	if after := read(); after != refreshed {
		t.Fatal("failed claim reset changed the previous credentials, claim, or cache")
	}

	exec(t, `alter table platonus_sync drop constraint require_test_sync_claim`)
	code, out = platonusCall(t, "POST", "/api/me/platonus", connBody(login, testPlatonusPass), cookie)
	if result, _ := out["platonusImport"].(map[string]any); code != http.StatusOK || result["status"] != "active" || syncs != 1 {
		t.Fatalf("explicit import: %d %v, sync calls %d", code, out, syncs)
	}
	current := read()
	if current.generation == refreshed.generation || current.running != "" ||
		current.cadence != refreshed.cadence || current.snapshot != refreshed.snapshot {
		t.Fatal("explicit import did not rotate the generation and clear only the previous sync claim")
	}
}

// blockedPlatonusQuery identifies a request waiting on a known transaction, rather than relying on sleep ordering.
func blockedPlatonusQuery(t *testing.T, ctx context.Context, tx pgx.Tx, pattern string, blocker uint32) uint32 {
	t.Helper()
	for {
		if _, err := tx.Exec(ctx, `select pg_stat_clear_snapshot()`); err != nil {
			t.Fatal(err)
		}
		var pid uint32
		err := tx.QueryRow(ctx, `select pid from pg_stat_activity where datname = current_database()
			and query like $1 and $2 = any(pg_blocking_pids(pid))`, pattern, blocker).Scan(&pid)
		if err == nil {
			return pid
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			t.Fatal(err)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("no blocked query matching %q", pattern)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func TestPlatonusImportAndDisconnectSerialize(t *testing.T) {
	testdb.Need(t)
	f := newPlatonus(t)
	uni := f.use(t)
	for _, fromSignIn := range []bool{false, true} {
		name := "settings link"
		if fromSignIn {
			name = "sign-in"
		}
		t.Run(name, func(t *testing.T) {
			cookie, userID, login := connected(t, f)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			pool, err := db.Pool(ctx)
			if err != nil {
				t.Fatal(err)
			}
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			resumeOldHook := make(chan struct{})
			releaseHook := sync.OnceFunc(func() { close(resumeOldHook) })
			var requests sync.WaitGroup
			defer func() {
				releaseHook()
				_ = tx.Rollback(context.Background())
				requests.Wait()
			}()
			var originalGeneration string
			if err := tx.QueryRow(ctx, `select link_generation::text from platonus_links where user_id = $1 for update`, userID).Scan(&originalGeneration); err != nil {
				t.Fatal(err)
			}
			oldHook := OnPlatonusSessionStored
			t.Cleanup(func() { OnPlatonusSessionStored = oldHook })
			hookStarted := make(chan int64, 1)
			var syncs atomic.Int64
			OnPlatonusSessionStored = func(id int64) {
				if syncs.Add(1) == 1 {
					hookStarted <- id
					<-resumeOldHook
				}
			}

			type response struct {
				code int
				body map[string]any
			}
			importDone := make(chan response, 1)
			requests.Add(1)
			go func() {
				defer requests.Done()
				if fromSignIn {
					code, body, _ := signIn(t, login, testPlatonusPass, "session")
					importDone <- response{code, body}
					return
				}
				code, body := platonusCall(t, "POST", "/api/me/platonus", connBody(login, testPlatonusPass), cookie)
				importDone <- response{code, body}
			}()
			importPID := blockedPlatonusQuery(t, ctx, tx, "insert into platonus_links %", tx.Conn().PgConn().PID())

			unlinkDone := make(chan response, 1)
			requests.Add(1)
			go func() {
				defer requests.Done()
				code, body := platonusCall(t, "DELETE", "/api/me/platonus", nil, cookie)
				unlinkDone <- response{code, body}
			}()
			// Disconnect must wait on the user row locked by the importer, even though the link row is also locked.
			blockedPlatonusQuery(t, ctx, tx, "select session_version from users %", importPID)
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			select {
			case id := <-hookStarted:
				if id != userID {
					t.Fatalf("initial sync started for %d, want %d", id, userID)
				}
			case <-ctx.Done():
				t.Fatal("post-commit sync did not start")
			}
			select {
			case out := <-unlinkDone:
				if out.code != http.StatusOK || out.body["signInKept"] != false {
					t.Fatalf("disconnect: %d %v", out.code, out.body)
				}
			case <-ctx.Done():
				t.Fatal("disconnect could not finish while the sync callback was paused")
			}
			if count(t, `select count(*) from platonus_links where user_id = $1`, userID) != 0 ||
				count(t, `select count(*) from users where id = $1 and platonus_subject is null`, userID) != 1 {
				t.Fatal("the import survived the subsequent disconnect")
			}

			newLogin := fmt.Sprintf("replacement%d", tgSeq.Add(1))
			code, body := platonusCall(t, "POST", "/api/me/platonus", connBody(newLogin, testPlatonusPass), cookie)
			if result, _ := body["platonusImport"].(map[string]any); code != http.StatusOK || result["status"] != "active" {
				t.Fatalf("relink: %d %v", code, body)
			}
			newSubject, err := PlatonusSubject(uni.Host(), newLogin)
			if err != nil {
				t.Fatal(err)
			}
			var replacement string
			if err := db.QueryRow(ctx, `select link_generation::text from platonus_links where user_id = $1`, userID).Scan(&replacement); err != nil || replacement == originalGeneration {
				t.Fatalf("relink did not start a new generation: %v", err)
			}
			releaseHook()
			select {
			case out := <-importDone:
				if result, _ := out.body["platonusImport"].(map[string]any); out.code != http.StatusOK || result["status"] != "active" {
					t.Fatalf("original import: %d %v", out.code, out.body)
				}
			case <-ctx.Done():
				t.Fatal("original request did not finish")
			}
			if syncs.Load() != 2 || count(t, `select count(*) from platonus_links l join users u on u.id = l.user_id
				where u.id = $1 and u.platonus_subject = $2 and l.link_generation = $3::uuid and l.login_mask = $4`,
				userID, newSubject, replacement, maskPlatonusLogin(newLogin)) != 1 {
				t.Fatal("the older request replaced the newer connection")
			}
		})
	}
}

func TestPlatonusPendingSettingsImportRejectsChangedConnection(t *testing.T) {
	testdb.Need(t)
	for _, tc := range []struct {
		name       string
		initial    string
		foreground string
	}{
		{"disconnect without a link", "none", "disconnect"},
		{"disconnect without stored credentials", "identity", "disconnect"},
		{"disconnect with stored credentials", "connected", "disconnect"},
		{"newer settings connection", "connected", "settings"},
		{"newer provider sign-in import", "connected", "sign-in"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			login := fmt.Sprintf("held%d", tgSeq.Add(1))
			providerStarted := make(chan struct{}, 1)
			resumeProvider := make(chan struct{})
			release := sync.OnceFunc(func() { close(resumeProvider) })
			var holdNext atomic.Bool
			newPlatonusWithLoginHook(t, func(received string) {
				if received == login && holdNext.Swap(false) {
					providerStarted <- struct{}{}
					<-resumeProvider
				}
			}).use(t)
			cookie := platonusUser(t)
			id := mustAtoi(whoami(cookie))
			payload := connBody(login, testPlatonusPass)
			if tc.initial != "none" {
				initial := connBody(login, testPlatonusPass)
				if tc.initial == "identity" {
					delete(initial, "import")
				}
				if code, out := platonusCall(t, "POST", "/api/me/platonus", initial, cookie); code != http.StatusOK {
					t.Fatalf("setup link: %d %v", code, out)
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			var originalRevision int64
			if err := db.QueryRow(ctx, `select platonus_connection_revision from users where id = $1`, id).Scan(&originalRevision); err != nil {
				t.Fatal(err)
			}
			oldHook := OnPlatonusSessionStored
			t.Cleanup(func() { OnPlatonusSessionStored = oldHook })
			var syncs atomic.Int64
			OnPlatonusSessionStored = func(int64) { syncs.Add(1) }

			type response struct {
				code int
				out  map[string]any
			}
			done := make(chan response, 1)
			var pending sync.WaitGroup
			defer func() { release(); pending.Wait() }()
			holdNext.Store(true)
			pending.Add(1)
			go func() {
				defer pending.Done()
				code, out := platonusCall(t, "POST", "/api/me/platonus", payload, cookie)
				done <- response{code, out}
			}()
			select {
			case <-providerStarted:
			case <-ctx.Done():
				t.Fatal("settings request did not reach the provider")
			}

			var newGeneration string
			if tc.foreground == "disconnect" {
				code, out := platonusCall(t, "DELETE", "/api/me/platonus", nil, cookie)
				if code != http.StatusOK || out["signInKept"] != false {
					t.Fatalf("disconnect: %d %v", code, out)
				}
			} else {
				var code int
				var out map[string]any
				if tc.foreground == "settings" {
					code, out = platonusCall(t, "POST", "/api/me/platonus", payload, cookie)
				} else {
					var fresh *http.Cookie
					code, out, fresh = signIn(t, login, testPlatonusPass, "session")
					if whoami(fresh) != fmt.Sprint(id) {
						t.Fatalf("provider sign-in did not authenticate the account: %d %v", code, out)
					}
				}
				if result, _ := out["platonusImport"].(map[string]any); code != http.StatusOK || result["status"] != "active" {
					t.Fatalf("new import: %d %v", code, out)
				}
				if err := db.QueryRow(ctx, `select link_generation::text from platonus_links where user_id = $1`, id).Scan(&newGeneration); err != nil {
					t.Fatal(err)
				}
			}

			release()
			select {
			case stale := <-done:
				if stale.code != http.StatusConflict || pErrCode(stale.out) != "platonus_connection_changed" || stale.out["platonusImport"] != nil {
					t.Fatalf("pending settings request: %d %v", stale.code, stale.out)
				}
			case <-ctx.Done():
				t.Fatal("pending settings request did not finish")
			}
			if count(t, `select count(*) from users where id = $1 and platonus_connection_revision = $2`, id, originalRevision+1) != 1 {
				t.Fatal("expected one committed connection revision change")
			}
			if tc.foreground == "disconnect" {
				if syncs.Load() != 0 || count(t, `select count(*) from platonus_links where user_id = $1`, id) != 0 ||
					count(t, `select count(*) from users where id = $1 and platonus_subject is null`, id) != 1 {
					t.Fatal("the stale request reattached the disconnected account")
				}
			} else if syncs.Load() != 1 || count(t, `select count(*) from platonus_links where user_id = $1 and link_generation = $2::uuid`, id, newGeneration) != 1 {
				t.Fatal("the stale request replaced the newer generation")
			}
		})
	}
}
