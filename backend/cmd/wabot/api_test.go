package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const testSecret = "0123456789abcdef0123456789abcdef"

func TestAPIMessage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/internal/wa/message" || r.Method != "POST" || r.Header.Get("X-WA-Bot-Secret") != testSecret {
			http.Error(w, "no", 404)
			return
		}
		var in map[string]any
		json.NewDecoder(r.Body).Decode(&in)
		for _, k := range []string{"id", "chat", "sender", "group", "text", "mentioned", "replyToBot", "fromMe", "forwarded", "senderAdmin"} {
			if _, ok := in[k]; !ok {
				t.Errorf("missing field %s", k)
			}
		}
		w.Write([]byte(`{"replies":[{"text":"ok","quote":true},{"document":{"fileName":"a.pdf","mime":"application/pdf","data":"aGVsbG8="}}]}`))
	}))
	defer srv.Close()
	reps, err := NewAPI(srv.URL+"/", testSecret).Message(context.Background(), Incoming{ID: "1", Chat: "c", Text: "t"})
	if err != nil || len(reps) != 2 {
		t.Fatal(err, reps)
	}
	if reps[0].Text != "ok" || !reps[0].Quote {
		t.Fatalf("%+v", reps[0])
	}
	if d := reps[1].Document; d == nil || d.FileName != "a.pdf" || d.Mime != "application/pdf" || string(d.Data) != "hello" {
		t.Fatalf("%+v", reps[1])
	}
}

func TestAPIOutbox(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := new(strings.Builder)
		buf := make([]byte, 16)
		n, _ := r.Body.Read(buf)
		b.Write(buf[:n])
		if r.URL.Path != "/api/internal/wa/outbox" || r.Header.Get("X-WA-Bot-Secret") != testSecret || strings.TrimSpace(b.String()) != "{}" {
			http.Error(w, "no", 404)
			return
		}
		w.Write([]byte(`{"messages":[{"chat":"1@s.whatsapp.net","text":"remind"}]}`))
	}))
	defer srv.Close()
	ms, err := NewAPI(srv.URL, testSecret).Outbox(context.Background())
	if err != nil || len(ms) != 1 || ms[0].Chat != "1@s.whatsapp.net" || ms[0].Text != "remind" {
		t.Fatal(err, ms)
	}
}

func TestAPIErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "secret body", 500) }))
	defer srv.Close()
	_, err := NewAPI(srv.URL, testSecret).Message(context.Background(), Incoming{})
	if err == nil || !strings.Contains(err.Error(), "500") || strings.Contains(err.Error(), "secret body") {
		t.Fatal(err)
	}
}

func TestAPIGone(t *testing.T) {
	var got map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/internal/wa/gone" || r.Method != "POST" || r.Header.Get("X-WA-Bot-Secret") != testSecret {
			http.Error(w, "no", 404)
			return
		}
		json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(200)
	}))
	defer srv.Close()
	if err := NewAPI(srv.URL, testSecret).Gone(context.Background(), "123@g.us"); err != nil {
		t.Fatal(err)
	}
	if got["chat"] != "123@g.us" || len(got) != 1 {
		t.Fatalf("%v", got)
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "x", 500) }))
	defer bad.Close()
	if err := NewAPI(bad.URL, testSecret).Gone(context.Background(), "1@g.us"); err == nil {
		t.Fatal("expected status error")
	}
}

func TestAPIAck(t *testing.T) {
	var got struct{ IDs []string }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/internal/wa/outbox/ack" || r.Method != "POST" || r.Header.Get("X-WA-Bot-Secret") != testSecret {
			http.Error(w, "no", 404)
			return
		}
		json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(200)
	}))
	defer srv.Close()
	if err := NewAPI(srv.URL, testSecret).Ack(context.Background(), []string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	if len(got.IDs) != 2 || got.IDs[0] != "a" || got.IDs[1] != "b" {
		t.Fatalf("%+v", got)
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "x", 500) }))
	defer bad.Close()
	if err := NewAPI(bad.URL, testSecret).Ack(context.Background(), []string{"a"}); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatal(err)
	}
}

func TestOutMsgID(t *testing.T) {
	var m OutMsg
	if err := json.Unmarshal([]byte(`{"id":"x1","chat":"c","text":"t"}`), &m); err != nil || m.ID != "x1" {
		t.Fatal(err, m)
	}
}
