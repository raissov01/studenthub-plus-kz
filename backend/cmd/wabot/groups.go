package main

import (
	"context"
	"errors"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
)

const (
	groupCacheTTL = 10 * time.Minute
	groupCacheMax = 2000
)

// matchesParticipant reports whether the sender (any of its known JIDs) is this participant.
func matchesParticipant(p types.GroupParticipant, ids []types.JID) bool {
	for _, id := range ids {
		if id.IsEmpty() {
			continue
		}
		if sameUser(p.JID, id) || sameUser(p.LID, id) || sameUser(p.PhoneNumber, id) {
			return true
		}
	}
	return false
}

// isGroupAdmin is true when one of the sender JIDs (phone and/or LID) is an admin or super-admin in parts.
func isGroupAdmin(parts []types.GroupParticipant, ids ...types.JID) bool {
	for _, p := range parts {
		if (p.IsAdmin || p.IsSuperAdmin) && matchesParticipant(p, ids) {
			return true
		}
	}
	return false
}

// isGoneErr reports whether a group send/info error means the bot is no longer in the group
// (403 forbidden / not in group, 404 not found, 410 gone). Transient and network errors are not.
func isGoneErr(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, whatsmeow.ErrNotInGroup) || errors.Is(err, whatsmeow.ErrGroupNotFound) ||
		errors.Is(err, whatsmeow.ErrIQForbidden) || errors.Is(err, whatsmeow.ErrIQNotFound) ||
		errors.Is(err, whatsmeow.ErrIQGone)
}

type groupEntry struct {
	parts []types.GroupParticipant
	at    time.Time
}

// groupCache caches group participants per group JID (bounded, TTL).
type groupCache struct {
	mu  sync.Mutex
	m   map[string]groupEntry
	now func() time.Time
}

func newGroupCache() *groupCache {
	return &groupCache{m: map[string]groupEntry{}, now: time.Now}
}

func (c *groupCache) get(key string) ([]types.GroupParticipant, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[key]
	if !ok || c.now().Sub(e.at) > groupCacheTTL {
		delete(c.m, key)
		return nil, false
	}
	return e.parts, true
}

func (c *groupCache) put(key string, parts []types.GroupParticipant) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.m[key]; !ok && len(c.m) >= groupCacheMax {
		var oldK string
		var oldT time.Time
		first := true
		for k, e := range c.m {
			if first || e.at.Before(oldT) {
				oldK, oldT, first = k, e.at, false
			}
		}
		delete(c.m, oldK)
	}
	c.m[key] = groupEntry{parts: parts, at: c.now()}
}

func (c *groupCache) drop(key string) {
	c.mu.Lock()
	delete(c.m, key)
	c.mu.Unlock()
}

// senderAdmin looks up the group (cached) and checks whether the sender is an admin. Failure means false.
func (w *WA) senderAdmin(group types.JID, ids ...types.JID) bool {
	key := group.ToNonAD().String()
	parts, ok := w.groups.get(key)
	if !ok {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		info, err := w.cli.GetGroupInfo(ctx, group.ToNonAD())
		if err != nil {
			w.log.Warn("group info failed", "chat", shortHash(key), "err", err)
			if isGoneErr(err) && w.onGone != nil {
				w.onGone(key)
			}
			return false
		}
		parts = info.Participants
		w.groups.put(key, parts)
	}
	return isGroupAdmin(parts, ids...)
}
