package wabot

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

type pendingAgentClaim struct {
	key, revision string
	owner         int64
	exhausted     bool
}

// An intent can survive a crash before the job insert or after it but before
// the receipt update. Its original event/action index supplies the same idem
// key in either case. Claim only the indexed metadata and decrypt one row at a time.
func claimPendingAgentIntent(ctx context.Context) (pendingAgentClaim, error) {
	var claim pendingAgentClaim
	err := db.QueryRow(ctx, `with candidate as (
		select chat_hash,scope_id,queue_recoveries from wa_agent_threads
		where queue_recover_at<=clock_timestamp() and expires_at>clock_timestamp() and (scope_id=0 or $2)
		order by queue_recover_at limit 1 for update skip locked
	) update wa_agent_threads t set queue_recoveries=least($1,c.queue_recoveries+1),
		queue_recover_at=clock_timestamp()+least($1,c.queue_recoveries+1)*interval '15 seconds'
		from candidate c where t.chat_hash=c.chat_hash and t.scope_id=c.scope_id
		returning t.chat_hash,t.scope_id,t.revision,c.queue_recoveries >= $1`, maxAgentAttempts, privateOn()).Scan(&claim.key, &claim.owner, &claim.revision, &claim.exhausted)
	return claim, err
}

func quarantineAgentIntent(ctx context.Context, claim pendingAgentClaim) error {
	return db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update wa_agent_threads set queue_recover_at=null
			where chat_hash=$1 and scope_id=$2 and revision=$3`, claim.key, claim.owner, claim.revision)
		return err
	})
}

func reconcileAgentIntent(ctx context.Context, s Settings, claim pendingAgentClaim) error {
	t, err := loadAgentThread(ctx, s, claim.key, claim.owner)
	if errors.Is(err, errCipher) {
		return quarantineAgentIntent(ctx, claim)
	}
	if err != nil || t.Revision != claim.revision {
		return err
	}
	p := t.PendingQueue
	if p == nil || p.Address == "" || s.HashHex("chat", p.Address) != claim.key || p.Request.OwnerKey != claim.key || !t.interrupted(p.EventID) {
		// An old checkpoint without a bound destination can only be resumed by
		// a fresh turn in that chat. Do not route or repeatedly claim it.
		return quarantineAgentIntent(ctx, claim)
	}
	stop := func() error {
		t.PendingQueue = nil
		t.record(p.EventID, text(agentUnavailable(p.Action.Lang)))
		return saveAgentThread(ctx, s, claim.key, &t)
	}
	uid, err := LinkedUser(ctx, s, p.Address)
	if err != nil {
		return err
	}
	if uid != p.BindingOwnerID || (claim.owner != 0 && claim.owner != uid) {
		return stop()
	}
	var u *auth.User
	if claim.owner != 0 {
		var blocked bool
		u, blocked, err = loadUser(ctx, uid)
		if err != nil {
			return err
		}
		if u == nil || blocked || u.NeedsConsent() {
			return stop()
		}
	}
	if claim.exhausted {
		// A prior attempt might have committed the unique job before losing the
		// receipt. It is safe to finish that receipt; never start a fourth enqueue.
		var id string
		err := db.QueryRow(ctx, `select id::text from wa_agent_jobs
			where idem=$1 and chat_hash=$2 and coalesce(user_id,0)=$3 and expires_at>clock_timestamp()`,
			agentQuizIdem(claim.key, claim.owner, p.EventID, p.Index), claim.key, claim.owner).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return stop()
		}
		if err != nil {
			return err
		}
		t.PendingQueue, t.JobID, t.Waiting, t.LastAsked = nil, id, "", ""
		t.record(p.EventID, agentJobStatusReply(ctx, s, claim.key, id, p.Action.Lang, claim.owner))
		return saveAgentThread(ctx, s, claim.key, &t)
	}
	_, _, err = finishAgentQueueIntent(ctx, s, p.Address, u, &t)
	if errors.Is(err, errAgentConflict) {
		// A newer thread revision owns its own scheduled recovery.
		return nil
	}
	return err
}

// Run before the ordinary job claim, including when a restarted worker has
// no jobs to claim yet. A bounded pass cannot monopolize the generation queue.
func recoverAgentQueueIntents(ctx context.Context, s Settings) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for range 4 {
		claim, err := claimPendingAgentIntent(ctx)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := reconcileAgentIntent(ctx, s, claim); err != nil {
			return err
		}
	}
	return nil
}
