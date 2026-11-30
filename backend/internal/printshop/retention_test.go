package printshop

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
)

func printFilePath(t *testing.T, id int64) string {
	t.Helper()
	return filepath.Join(Dir(), scalar[string](t, `select file_name from print_files where id = $1`, id))
}

func pendingRemoval(t *testing.T, id int64) bool {
	t.Helper()
	return scalar[bool](t, `select deleted_at is not null and removed_at is null from print_files where id = $1`, id)
}

func requireRemoval(t *testing.T, id int64, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("file survived: %v", err)
	}
	if !scalar[bool](t, `select removed_at is not null from print_files where id = $1`, id) {
		t.Fatal("removal was not acknowledged")
	}
}

func blockRemoval(t *testing.T, path string) func() {
	t.Helper()
	// A nonempty directory at the storage path makes unlink fail even under root.
	saved := path + ".fixture"
	if err := os.Rename(path, saved); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(path, "blocked")
	if err := os.WriteFile(marker, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		for _, p := range []string{marker, path} {
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Rename(saved, path); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPrintRetentionRetriesUnlinkAndDeniesDownloads(t *testing.T) {
	realClock(t)
	student := newUser(t)
	failed := uploaded(t, student, "blocked.pdf", makePDF(1))
	other := uploaded(t, student, "removable.pdf", makePDF(1))
	live := uploaded(t, student, "live.pdf", makePDF(1))
	path, otherPath := printFilePath(t, failed.ID), printFilePath(t, other.ID)
	unblock := blockRemoval(t, path)
	exec(t, `update print_files set created_at = now() - interval '2 days' where id in ($1, $2)`, failed.ID, other.ID)

	if res, err := Retain(bg()); err == nil || res.Orphans != 1 || strings.Contains(err.Error(), filepath.Base(path)) {
		t.Fatalf("first retention pass: %+v %v", res, err)
	}
	if !pendingRemoval(t, failed.ID) {
		t.Fatal("failed unlink lost its pending removal")
	}
	requireRemoval(t, other.ID, otherPath)
	if w := getRaw(t, failed.URL); w.Code != http.StatusGone {
		t.Fatalf("download with pending removal: %d %s", w.Code, w.Body)
	}
	unblock()
	if res, err := Retain(bg()); err != nil || res.Orphans != 1 {
		t.Fatalf("retry retention pass: %+v %v", res, err)
	}
	requireRemoval(t, failed.ID, path)
	if w := getRaw(t, live.URL); w.Code != http.StatusOK {
		t.Fatalf("live download: %d %s", w.Code, w.Body)
	}
}

func TestPrintDeleteUploadRetriesOnPollerWithFeatureDisabled(t *testing.T) {
	student := newUser(t)
	up := uploaded(t, student, "retry.pdf", makePDF(1))
	path := printFilePath(t, up.ID)
	unblock := blockRemoval(t, path)
	if w := do(t, "DELETE", fmt.Sprintf("/api/print/uploads/%d", up.ID), student, nil); w.Code != http.StatusOK {
		t.Fatalf("delete upload: %d %s", w.Code, w.Body)
	}
	if !pendingRemoval(t, up.ID) {
		t.Fatal("failed manual unlink lost its pending removal")
	}
	if w := getRaw(t, up.URL); w.Code != http.StatusGone {
		t.Fatalf("download after manual delete: %d %s", w.Code, w.Body)
	}
	unblock()
	t.Setenv("FEATURE_PRINT", "false")
	ctx, cancel := context.WithCancel(bg())
	defer cancel()
	StartPoller(ctx, time.Millisecond)
	eventually(t, "pending print removal with feature disabled", func() bool { return !pendingRemoval(t, up.ID) })
	requireRemoval(t, up.ID, path)
}

func TestAccountDeletionTombstonesPrintFilesOnlyOnCommit(t *testing.T) {
	student := newUser(t)
	up := uploaded(t, student, "account.pdf", makePDF(1))
	f := newShop(t, "pickup")
	jobID := scalar[int64](t, `insert into print_jobs (shop_id,user_id,lines,total,pickup_code,payment_method,idem_key)
		values ($1,$2,'[{"kind":"goods"}]',30000,'123','pickup',$3) returning id`, f.shop, student, key())
	exec(t, `update print_files set job_id = $1 where id = $2`, jobID, up.ID)
	staffLink, _ := SignedURL(up.ID, f.operator, Now())
	path := printFilePath(t, up.ID)
	rollback := errors.New("test account transaction rollback")
	ctx, cancel := context.WithTimeout(bg(), 5*time.Second)
	defer cancel()
	err := db.WithUser(ctx, student, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `delete from users where id = app_user_id()`); err != nil {
			return err
		}
		if _, err := purgeDeletedFiles(ctx, &up.ID); err != nil {
			return err
		}
		if _, err := os.Stat(path); err != nil {
			return fmt.Errorf("file removed before account commit: %w", err)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	if w := getRaw(t, up.URL); w.Code != http.StatusOK {
		t.Fatalf("download after account rollback: %d %s", w.Code, w.Body)
	}

	if err := me.Delete(ctx, student); err != nil {
		t.Fatal(err)
	}
	if !pendingRemoval(t, up.ID) || !scalar[bool](t, `select user_id is null from print_files where id = $1`, up.ID) {
		t.Fatal("account commit should anonymize the file and schedule removal")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if w := getRaw(t, staffLink); w.Code != http.StatusGone {
		t.Fatalf("staff download before physical removal: %d %s", w.Code, w.Body)
	}
	if w := getRaw(t, up.URL); w.Code != http.StatusNotFound {
		t.Fatalf("former owner download: %d %s", w.Code, w.Body)
	}
	if _, err := Retain(ctx); err != nil {
		t.Fatal(err)
	}
	requireRemoval(t, up.ID, path)
}

func TestPrintRemovalRetriesAfterAcknowledgementRollback(t *testing.T) {
	up := uploaded(t, newUser(t), "ack.pdf", makePDF(1))
	path := printFilePath(t, up.ID)
	// A pre-existing tombstone is work even though this pass did not expire it.
	exec(t, `update print_files set deleted_at = now() where id = $1`, up.ID)
	exec(t, `create function fail_print_removal_ack() returns trigger language plpgsql as $$
		begin raise exception 'test removal acknowledgement rollback'; end $$`)
	exec(t, fmt.Sprintf(`create trigger fail_print_removal_ack before update of removed_at on print_files
		for each row when (new.id = %d) execute function fail_print_removal_ack()`, up.ID))
	t.Cleanup(func() { exec(t, `drop function fail_print_removal_ack() cascade`) })
	if res, err := Retain(bg()); err == nil || res.Orphans != 0 || !strings.Contains(err.Error(), "test removal acknowledgement rollback") {
		t.Fatalf("retention with failing acknowledgement: %+v %v", res, err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("file should be absent after unlink: %v", err)
	}
	if !pendingRemoval(t, up.ID) {
		t.Fatal("removal acknowledgement persisted despite transaction rollback")
	}
	if w := getRaw(t, up.URL); w.Code != http.StatusGone {
		t.Fatalf("download after acknowledgement rollback: %d %s", w.Code, w.Body)
	}
	exec(t, `drop trigger fail_print_removal_ack on print_files`)
	if res, err := Retain(bg()); err != nil || res.Orphans != 1 {
		t.Fatalf("retention after lost acknowledgement: %+v %v", res, err)
	}
	requireRemoval(t, up.ID, path)
}

func TestPrintRemovalSkipsAnotherWorkersClaim(t *testing.T) {
	student := newUser(t)
	first := uploaded(t, student, "first.pdf", makePDF(1))
	next := uploaded(t, student, "next.pdf", makePDF(1))
	firstPath, nextPath := printFilePath(t, first.ID), printFilePath(t, next.ID)
	exec(t, `update print_files set deleted_at = now() where id in ($1, $2)`, first.ID, next.ID)
	ctx, cancel := context.WithTimeout(bg(), 5*time.Second)
	defer cancel()
	if err := db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select id from print_files where id = $1 for update`, first.ID); err != nil {
			return err
		}
		if res, err := purgeDeletedFiles(ctx, nil); err != nil || res.Orphans != 1 {
			return fmt.Errorf("competing retention pass: %+v %v", res, err)
		}
		_, err := os.Stat(firstPath)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	requireRemoval(t, next.ID, nextPath)
	if res, err := purgeDeletedFiles(ctx, nil); err != nil || res.Orphans != 1 {
		t.Fatalf("retry after release: %+v %v", res, err)
	}
	requireRemoval(t, first.ID, firstPath)
}

func TestAccountDeletionCatchesConcurrentPrintUpload(t *testing.T) {
	student := newUser(t)
	ctx, cancel := context.WithTimeout(bg(), 5*time.Second)
	defer cancel()
	pool, err := db.Pool(ctx)
	if err != nil {
		t.Fatal(err)
	}
	upload, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer upload.Rollback(bg())
	name, err := randomName("pdf")
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := upload.QueryRow(ctx, `insert into print_files (user_id,file_name,display_name,kind,bytes,sha256)
		values ($1,$2,'race.pdf','pdf',1,repeat('a',64)) returning id`, student, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if err := saveFile(name, []byte("fixture")); err != nil {
		t.Fatal(err)
	}
	deleted := make(chan error, 1)
	go func() { deleted <- me.Delete(ctx, student) }()
	waitForLockWaiter(t, upload)
	if err := upload.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-deleted; err != nil {
		t.Fatal(err)
	}
	if !pendingRemoval(t, id) {
		t.Fatal("concurrent upload escaped the account deletion tombstone")
	}
	if _, err := Retain(ctx); err != nil {
		t.Fatal(err)
	}
	requireRemoval(t, id, filepath.Join(Dir(), name))
}

func waitForLockWaiter(t *testing.T, tx pgx.Tx) {
	t.Helper()
	pid := int32(tx.Conn().PgConn().PID())
	eventually(t, "another transaction waiting on a fixture lock", func() bool {
		return scalar[bool](t, `select exists (select from pg_stat_activity where datname = current_database()
			and $1 = any(pg_blocking_pids(pid)))`, pid)
	})
}

func TestAccountDeletionAndPrintJobLockOwnerBeforeFiles(t *testing.T) {
	student := newUser(t)
	up := uploaded(t, student, "order.pdf", makePDF(1))
	f := newShop(t, "pickup")
	ctx, cancel := context.WithTimeout(bg(), 5*time.Second)
	defer cancel()
	input := fmt.Sprintf(`{"shopId":%d,"payment":"pickup","key":%q,"files":[{"fileId":%d,"serviceId":%d,"size":"A4","copies":1}]}`,
		f.shop, key(), up.ID, f.print)
	req := httptest.NewRequestWithContext(ctx, "POST", "/api/print/jobs", strings.NewReader(input))
	authed(t, req, student)
	w := httptest.NewRecorder()
	done := make(chan struct{})
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select id from users where id = $1 for update`, student); err != nil {
			return err
		}
		go func() {
			defer close(done)
			handler().ServeHTTP(w, req)
		}()
		waitForLockWaiter(t, tx)
		if _, err := tx.Exec(ctx, `select id from print_files where id = $1 for update nowait`, up.ID); err != nil {
			return fmt.Errorf("job submission locked the file while waiting for the owner: %w", err)
		}
		_, err := tx.Exec(ctx, `delete from users where id = $1`, student)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	<-done
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("job submitted while deleting the owner: %d %s", w.Code, w.Body)
	}
	path := printFilePath(t, up.ID)
	if _, err := Retain(ctx); err != nil {
		t.Fatal(err)
	}
	requireRemoval(t, up.ID, path)
}
