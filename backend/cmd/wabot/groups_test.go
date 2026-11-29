package main

import (
	"testing"
	"time"

	"go.mau.fi/whatsmeow/types"
)

func jid(user, server string) types.JID { return types.JID{User: user, Server: server} }

func TestIsGroupAdmin(t *testing.T) {
	parts := []types.GroupParticipant{
		{JID: jid("111", types.HiddenUserServer), LID: jid("111", types.HiddenUserServer), PhoneNumber: jid("7700", types.DefaultUserServer), IsAdmin: true},
		{JID: jid("222", types.DefaultUserServer), PhoneNumber: jid("222", types.DefaultUserServer), IsSuperAdmin: true},
		{JID: jid("333", types.DefaultUserServer), PhoneNumber: jid("333", types.DefaultUserServer)},
	}
	cases := []struct {
		name string
		ids  []types.JID
		want bool
	}{
		{"admin by lid", []types.JID{jid("111", types.HiddenUserServer)}, true},
		{"admin lid sender, phone alt", []types.JID{jid("999", types.HiddenUserServer), jid("7700", types.DefaultUserServer)}, true},
		{"admin by phone via PhoneNumber field", []types.JID{jid("7700", types.DefaultUserServer)}, true},
		{"super admin", []types.JID{{User: "222", Server: types.DefaultUserServer, Device: 3}}, true},
		{"plain member", []types.JID{jid("333", types.DefaultUserServer)}, false},
		{"unknown", []types.JID{jid("444", types.DefaultUserServer)}, false},
		{"same user other server", []types.JID{jid("222", types.HiddenUserServer)}, false},
		{"empty", []types.JID{{}}, false},
	}
	for _, c := range cases {
		if got := isGroupAdmin(parts, c.ids...); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestGroupCache(t *testing.T) {
	c := newGroupCache()
	now := time.Now()
	c.now = func() time.Time { return now }
	c.put("a", nil)
	if _, ok := c.get("a"); !ok {
		t.Fatal("expected hit")
	}
	now = now.Add(groupCacheTTL + time.Second)
	if _, ok := c.get("a"); ok {
		t.Fatal("expected expiry")
	}
	for i := 0; i < groupCacheMax+10; i++ {
		now = now.Add(time.Millisecond)
		c.put(string(rune('a'))+time.Duration(i).String(), nil)
	}
	if len(c.m) > groupCacheMax {
		t.Fatalf("cache not bounded: %d", len(c.m))
	}
}
