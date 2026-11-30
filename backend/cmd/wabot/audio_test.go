package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAPIDecodesVoiceReply(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"replies": []map[string]any{{"text": "Бес."}, {"audio": Audio{Mime: "audio/ogg; codecs=opus", Data: []byte("OggSdata"), Seconds: 2}, "quote": true}}})
	}))
	defer srv.Close()
	reps, err := NewAPI(srv.URL, testSecret).Message(context.Background(), Incoming{})
	if err != nil || len(reps) != 2 || reps[1].Audio == nil || string(reps[1].Audio.Data) != "OggSdata" || reps[1].Audio.Seconds != 2 {
		t.Fatal("voice response was not decoded")
	}
}

func TestTransportRejectsInvalidVoiceWithoutNetwork(t *testing.T) {
	for _, a := range []*Audio{{Mime: "audio/mp3", Data: []byte("x"), Seconds: 1}, {Mime: "audio/ogg; codecs=opus", Seconds: 1}, {Mime: "audio/ogg; codecs=opus", Data: []byte("x"), Seconds: 0}, {Mime: "audio/ogg; codecs=opus", Data: []byte("x"), Seconds: 100}} {
		w := &WA{last: map[string]time.Time{}}
		if err := w.Send(context.Background(), "123456@s.whatsapp.net", Outgoing{Audio: a}); err == nil {
			t.Fatal("invalid voice accepted")
		}
	}
}
