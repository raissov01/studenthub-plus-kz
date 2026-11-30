// Package quizjob connects quiz persistence to the transaction owned by a durable
// WhatsApp generation job. Synchronous quiz requests carry no Commit callback.
package quizjob

import (
	"context"

	"github.com/jackc/pgx/v5"
)

type Result struct {
	URL   string
	Count int
}

// Write persists the quiz and its account charge using the supplied transaction.
type Write func(context.Context, pgx.Tx) (Result, error)

// Commit fences the lease and commits Write together with the completed job and its delivery.
type Commit func(context.Context, Write) (Result, error)

type commitKey struct{}

func WithCommit(ctx context.Context, commit Commit) context.Context {
	return context.WithValue(ctx, commitKey{}, commit)
}

func From(ctx context.Context) (Commit, bool) {
	commit, ok := ctx.Value(commitKey{}).(Commit)
	return commit, ok && commit != nil
}
