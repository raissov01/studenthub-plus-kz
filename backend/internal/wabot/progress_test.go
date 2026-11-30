package wabot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
)

func TestQuizProgressIsFlushedBeforeDraftAndOnlyForAcceptedRequest(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	who := nextChat(false)
	linkChat(t, s, newUser(t, "kk"), who)
	old := CreateQuiz
	t.Cleanup(func() { CreateQuiz = old })
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	calls := 0
	CreateQuiz = func(ctx context.Context, _ *auth.User, q QuizRequest) QuizResult {
		calls++
		if q.Progress != nil {
			q.Progress()
		}
		select {
		case <-release:
		case <-ctx.Done():
			return QuizResult{Error: "cancelled"}
		}
		return QuizResult{URL: "/quiz/42/edit", Count: q.Count}
	}
	mux := http.NewServeMux()
	Routes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	defer unblock()
	client := &http.Client{Timeout: 5 * time.Second}
	send := func(id, text string) *http.Response {
		t.Helper()
		raw, _ := json.Marshal(Incoming{ID: id, Chat: who, Sender: who, Text: text})
		req, _ := http.NewRequest("POST", srv.URL+"/api/internal/wa/message", strings.NewReader(string(raw)))
		req.Header.Set(SecretHeader, s.Secret)
		req.Header.Set("Accept", "application/x-ndjson")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	resp := send("progress1", "Философиядан 3 сұрақтық квиз жаса")
	defer resp.Body.Close()
	dec := json.NewDecoder(resp.Body)
	var frame struct {
		Progress *Reply  `json:"progress"`
		Replies  []Reply `json:"replies"`
	}
	if err := dec.Decode(&frame); err != nil || frame.Progress == nil || !strings.Contains(frame.Progress.Text, "жасалып жатыр") {
		t.Fatal("no immediate progress", frame, err)
	}
	unblock()
	frame.Progress = nil
	if err := dec.Decode(&frame); err != nil || frame.Progress != nil || len(frame.Replies) != 1 || !strings.Contains(frame.Replies[0].Text, "/quiz/42/edit") {
		t.Fatal("missing final draft", frame, err)
	}
	for _, tc := range []struct{ id, text string }{{"progress1", "Философиядан 3 сұрақтық квиз жаса"}, {"invalid", "Философиядан 50 сұрақтық квиз жаса"}, {"ask-topic", "Квиз жаса"}} {
		r := send(tc.id, tc.text)
		var f struct {
			Progress *Reply  `json:"progress"`
			Replies  []Reply `json:"replies"`
		}
		err := json.NewDecoder(r.Body).Decode(&f)
		r.Body.Close()
		if err != nil || f.Progress != nil {
			t.Fatal("progress on rejected or repeated request", tc.id, f, err)
		}
	}
	if calls != 1 {
		t.Fatal("unexpected generation", calls)
	}
}
