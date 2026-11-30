package auth

import (
	"context"
	"errors"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

func TestSyncSessionOpensOnlyItsClaimedLinkGeneration(t *testing.T) {
	testdb.Need(t)
	f := newPlatonus(t)
	f.use(t)
	_, uid, _ := connected(t, f)
	ctx := context.Background()
	old, err := OpenPlatonusConn(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, `update platonus_links set link_generation = gen_random_uuid(), status = 'expired' where user_id = $1`, uid)
	var generation string
	if err := db.QueryRow(ctx, `select link_generation::text from platonus_links where user_id = $1`, uid).Scan(&generation); err != nil {
		t.Fatal(err)
	}
	logins := f.logins.Load()
	if _, err := OpenPlatonusConnForGeneration(ctx, uid, old.generation); !errors.Is(err, ErrPlatonusNotConnected) || f.logins.Load() != logins {
		t.Fatalf("obsolete claim attempted to open the replacement session: %v", err)
	}
	conn, err := OpenPlatonusConnForGeneration(ctx, uid, generation)
	if err != nil || conn.generation != generation || f.logins.Load() != logins+1 {
		t.Fatalf("current claim could not refresh its own session: %v", err)
	}
}
