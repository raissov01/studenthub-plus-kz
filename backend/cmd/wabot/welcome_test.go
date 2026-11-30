package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

func TestIntroductionOnlyOnBotJoinedGroup(t *testing.T) {
	calls := 0
	chat := "123456@g.us"
	w := &WA{groups: newGroupCache(), log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	w.OnJoined(func(g string) {
		calls++
		if g != chat {
			t.Error("wrong group")
		}
	})
	w.handle(&events.Connected{})
	w.handle(&events.GroupInfo{JID: jid("123456", types.GroupServer), Join: []types.JID{jid("234567", types.DefaultUserServer)}})
	if calls != 0 {
		t.Fatal("reconnect or another member joining introduced bot")
	}
	w.handle(&events.JoinedGroup{GroupInfo: types.GroupInfo{JID: jid("123456", types.GroupServer)}})
	if calls != 1 {
		t.Fatal("bot join missed")
	}
	w.handle(&events.JoinedGroup{GroupInfo: types.GroupInfo{JID: jid("234567", types.DefaultUserServer)}})
	if calls != 1 {
		t.Fatal("private chat handled as group")
	}
}

func TestJoinRequestRetriesTransientAPIFailure(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var in Incoming
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			t.Error(err)
		}
		if !in.Joined || !in.Group || in.Chat != "123456@g.us" || in.Text != "" {
			t.Error("not a pure join event")
		}
		if calls == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"replies":[]}`)
	}))
	defer srv.Close()
	handleJoined(context.Background(), slog.New(slog.NewTextHandler(io.Discard, nil)), NewAPI(srv.URL, testSecret), "123456@g.us")
	if calls != 2 {
		t.Fatalf("requests: %d", calls)
	}
}

func TestOutboxRetriesKeepSameWhatsAppMessageID(t *testing.T) {
	id := "12345678-1234-1234-1234-123456abcdef"
	first := outboxMessageID(id)
	if first != outboxMessageID(id) || len(first) != 32 || first == outboxMessageID("22345678-1234-1234-1234-123456abcdef") {
		t.Fatal("unstable delivery id")
	}
	if outboxMessageID("") != "" {
		t.Fatal("interactive replies must retain automatically generated ids")
	}
}
