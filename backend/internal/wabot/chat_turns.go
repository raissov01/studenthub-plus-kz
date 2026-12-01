package wabot

import (
	"context"
	"sync"
	"time"
)

// chatTurns serialises the turns of one private chat. A buffered channel per chat is a FIFO queue: blocked senders are
// served in the order they arrived.
var chatTurns = &turnQueues{slots: map[string]*turnSlot{}}

type turnSlot struct {
	ch   chan struct{}
	refs int
}

type turnQueues struct {
	mu    sync.Mutex
	slots map[string]*turnSlot
}

// lockWait bounds the wait behind an earlier turn (a quiz turn can last two minutes).
const lockWait = 150 * time.Second

// lock waits for the chat's turn and returns the release function. When the wait times out or the request is gone,
// the turn proceeds without the lock rather than being dropped.
func (q *turnQueues) lock(ctx context.Context, key string) func() {
	q.mu.Lock()
	slot := q.slots[key]
	if slot == nil {
		slot = &turnSlot{ch: make(chan struct{}, 1)}
		q.slots[key] = slot
	}
	slot.refs++
	q.mu.Unlock()
	held := false
	timer := time.NewTimer(lockWait)
	select {
	case slot.ch <- struct{}{}:
		held = true
	case <-timer.C:
	case <-ctx.Done():
	}
	timer.Stop()
	return func() {
		if held {
			<-slot.ch
		}
		q.mu.Lock()
		slot.refs--
		if slot.refs == 0 {
			delete(q.slots, key)
		}
		q.mu.Unlock()
	}
}
