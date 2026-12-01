package live

import (
	"testing"
	"time"
)

// A partial run refreshes only the kinds that succeeded: the failed kind keeps its own (older) fetched_at, so the
// screen can show an honest age per section, and the cron picks the student up again sooner than the daily cadence.
func TestPartialRunKeepsPerKindAgeAndRetriesEarly(t *testing.T) {
	m := newMini(t)
	uid := student(t, true, "")
	if _, err := Sync(ctx(), uid, ModeInitial); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-72 * time.Hour).UTC()
	exec(t, `update platonus_snapshots set fetched_at = $2 where user_id = $1`, uid, old)
	exec(t, `update platonus_sync set daily_at = now() - interval '21 hours' where user_id = $1`, uid)

	m.jspLogin.Store(true) // the gradebook page fails, REST still works
	res, err := Sync(ctx(), uid, ModeDaily)
	if err != nil || res.Status != "partial" {
		t.Fatalf("got %v %+v", err, res)
	}
	if n := scalar[int](t, `select count(*) from platonus_snapshots where user_id = $1 and kind = 'gradebook' and fetched_at = $2`, uid, old); n != 1 {
		t.Fatal("the failed kind's fetched_at moved")
	}
	if n := scalar[int](t, `select count(*) from platonus_snapshots where user_id = $1 and kind = 'transcript' and fetched_at > $2`, uid, old); n != 1 {
		t.Fatal("a kind that succeeded kept its old fetched_at")
	}
	due := func() bool {
		return scalar[bool](t, `select daily_at is null or daily_at < now() - make_interval(secs => $2) from platonus_sync where user_id = $1`, uid, DailyEvery.Seconds())
	}
	if due() {
		t.Fatal("due right after the run")
	}
	exec(t, `update platonus_sync set daily_at = daily_at - make_interval(secs => $2) where user_id = $1`, uid, (PartialRetryEvery + time.Minute).Seconds())
	if !due() {
		t.Fatal("the failed kind is not retried after PartialRetryEvery")
	}

	// the retry is partial again: no loop, the next attempt waits the normal cadence
	if res, err = Sync(ctx(), uid, ModeDaily); err != nil || res.Status != "partial" {
		t.Fatalf("second run %v %+v", err, res)
	}
	if due() {
		t.Fatal("a second partial run in a row did not return to the daily cadence")
	}
	exec(t, `update platonus_sync set daily_at = daily_at - make_interval(secs => $2) where user_id = $1`, uid, (PartialRetryEvery + time.Minute).Seconds())
	if due() {
		t.Fatal("second partial run still retried early")
	}

	// a clean run ends it: the next partial gets its early retry again
	m.jspLogin.Store(false)
	if res, err = Sync(ctx(), uid, ModeDaily); err != nil || res.Status != "ok" {
		t.Fatalf("clean run %v %+v", err, res)
	}
	if n := scalar[int](t, `select count(*) from platonus_snapshots where user_id = $1 and kind = 'gradebook' and fetched_at > $2`, uid, old); n != 1 {
		t.Fatal("the gradebook was not refreshed by the clean run")
	}
}
