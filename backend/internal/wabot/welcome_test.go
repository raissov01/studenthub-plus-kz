package wabot

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

func welcomeState(t *testing.T, s Settings, group string) (int, string) {
	t.Helper()
	var count int
	var id string
	err := db.Tx(context.Background(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `select count(*),coalesce(max(outbox_id::text),'') from wa_group_welcomes where group_hash=$1`, s.HashHex("chat", group)).Scan(&count, &id)
	})
	if err != nil {
		t.Fatal(err)
	}
	return count, id
}

func TestWelcomeIsOnceAcrossConcurrentEventsAndAcknowledgement(t *testing.T) {
	s := env(t, false)
	testdb.Need(t)
	ctx := context.Background()
	group := nextChat(true)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); errs <- WelcomeGroup(ctx, s, group) }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	n, id := welcomeState(t, s, group)
	if n != 1 || id == "" {
		t.Fatalf("welcome missing: %d %q", n, id)
	}
	var encrypted, body string
	if err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select chat_enc,body from wa_outbox where id=$1::uuid`, id).Scan(&encrypted, &body)
	}); err != nil {
		t.Fatal(err)
	}
	plain, err := s.Open(0, encrypted)
	if err != nil || plain != group {
		t.Fatal("wrong encrypted destination")
	}
	for _, want := range []string{"SIVA", "кесте", "Сива, көмек", "Жай әңгімеге араласпаймын"} {
		if !strings.Contains(body, want) {
			t.Errorf("introduction lacks %q", want)
		}
	}
	if reLiteralTechnicalOutput.MatchString(body) {
		t.Fatal("technical details leaked")
	}
	if err := Ack(ctx, []string{id}); err != nil {
		t.Fatal(err)
	}
	if err := WelcomeGroup(ctx, Load(), group); err != nil {
		t.Fatal(err)
	}
	n, id = welcomeState(t, s, group)
	if n != 1 || id != "" {
		t.Fatal("replayed join requeued a delivered welcome")
	}
}

func TestWelcomeRespectsPauseBlocksAndRemoval(t *testing.T) {
	s := env(t, false)
	testdb.Need(t)
	ctx := context.Background()
	for _, kind := range []string{"paused", "allowlist", "blocked"} {
		group := nextChat(true)
		settings := s
		switch kind {
		case "paused":
			settings.Paused = true
		case "allowlist":
			settings.GroupAllow = []string{nextChat(true)}
		case "blocked":
			settings.GroupBlock = []string{group}
		}
		if err := WelcomeGroup(ctx, settings, group); err != nil {
			t.Fatal(err)
		}
		if n, _ := welcomeState(t, s, group); n != 0 {
			t.Errorf("%s queued introduction", kind)
		}
	}
	group := nextChat(true)
	if err := WelcomeGroup(ctx, s, group); err != nil {
		t.Fatal(err)
	}
	_, id := welcomeState(t, s, group)
	if err := GroupGone(ctx, s, group); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select count(*) from wa_outbox where id=$1::uuid`, id).Scan(&count)
	}); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatal("introduction remained queued after removal")
	}
	if err := WelcomeGroup(ctx, s, nextChat(false)); err != errWelcomeGroup {
		t.Fatal("private chat accepted as join")
	}
}
