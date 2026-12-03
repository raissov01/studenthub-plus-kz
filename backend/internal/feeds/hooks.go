package feeds

import (
	"context"
	"log"

	"github.com/jackc/pgx/v5"
)

// ChangeHook follows the published set: it runs after an item is published or taken down (a moderator's approval,
// an admin's unpublish) and at the end of every collector run. It reads feed_items itself, so one hook serves every
// path and a missed call is caught by the next one.
type ChangeHook func(ctx context.Context, tx pgx.Tx) error

var changeHooks []ChangeHook

// OnChange registers a hook (from init only). internal/social mirrors published items as channel posts.
func OnChange(h ChangeHook) { changeHooks = append(changeHooks, h) }

// runChangeHooks runs every hook inside a savepoint: a failing follower is logged and rolled back alone, the
// caller's transaction (the approval, the run) goes on.
func runChangeHooks(ctx context.Context, tx pgx.Tx) {
	for _, h := range changeHooks {
		if err := pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error { return h(ctx, sp) }); err != nil {
			log.Printf("feeds: change hook: %v", err)
		}
	}
}
