package main

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

func TestAPIDecodesVideoReplyAndOldAPIStillWorks(t *testing.T) {
	data, _ := json.Marshal([]byte("ftypmp4"))
	api := apiReplying(t, 0, fmt.Sprintf(`{"replies":[{"text":"Қысқа видео.","video":{"key":"make_quiz","mime":"video/mp4","data":%s,"seconds":33},"quote":true}]}`, data))
	reps, err := api.Message(context.Background(), Incoming{})
	if err != nil || len(reps) != 1 || reps[0].Video == nil || reps[0].Video.Key != "make_quiz" || string(reps[0].Video.Data) != "ftypmp4" || reps[0].Video.Seconds != 33 || reps[0].Text != "Қысқа видео." {
		t.Fatalf("video reply was not decoded: %+v %v", reps, err)
	}
	// an old API never sends the field
	reps, err = apiReplying(t, 0, `{"replies":[{"text":"x"}]}`).Message(context.Background(), Incoming{})
	if err != nil || len(reps) != 1 || reps[0].Video != nil {
		t.Fatal("text reply decoded with a video")
	}
}

func TestHandleSendsVideoReplyAsOneQuotedMessage(t *testing.T) {
	withOpts(t, transportOpts{Split: true})
	data, _ := json.Marshal([]byte("ftypmp4"))
	body := fmt.Sprintf(`{"replies":[{"text":"Қысқа видео.","video":{"key":"add_to_group","mime":"video/mp4","data":%s,"seconds":33},"quote":true}]}`, data)
	for _, in := range []Incoming{
		{ID: "V1", Chat: "g@g.us", Sender: "1@s.whatsapp.net", Group: true, Mentioned: true, Text: "Сива, сені топқа қалай қосады?"},
		{ID: "V2", Chat: "1@s.whatsapp.net", Sender: "1@s.whatsapp.net", Text: "топқа қалай қосамын?"},
	} {
		tr := &uxTransport{}
		handle(context.Background(), quietLog, apiReplying(t, 0, body), tr, in)
		if len(tr.sent) != 1 || tr.sent[0].Video == nil || tr.sent[0].Video.Key != "add_to_group" || tr.sent[0].Text != "Қысқа видео." || tr.sent[0].QuoteID != in.ID {
			t.Fatalf("video send: %+v", tr.sent)
		}
	}
}

func TestVideoMessageUploadsAsVideo(t *testing.T) {
	var gotType whatsmeow.MediaType
	var gotLen int
	upload := func(_ context.Context, b []byte, mt whatsmeow.MediaType) (whatsmeow.UploadResponse, error) {
		gotType, gotLen = mt, len(b)
		return whatsmeow.UploadResponse{URL: "u", DirectPath: "/d", FileLength: uint64(len(b))}, nil
	}
	ci := &waE2E.ContextInfo{StanzaID: proto.String("Q1")}
	msg, err := videoMessage(context.Background(), upload, &Video{Key: "make_quiz", Mime: "video/mp4", Data: []byte("ftypmp4"), Seconds: 33}, "Қысқа видео.", ci)
	if err != nil || gotType != whatsmeow.MediaVideo || gotLen != 7 {
		t.Fatalf("upload: type=%q len=%d err=%v", gotType, gotLen, err)
	}
	v := msg.GetVideoMessage()
	if v == nil || v.GetCaption() != "Қысқа видео." || v.GetMimetype() != "video/mp4" || v.GetSeconds() != 33 || v.GetDirectPath() != "/d" || v.GetFileLength() != 7 || v.GetContextInfo().GetStanzaID() != "Q1" {
		t.Fatalf("video message: %+v", msg)
	}
}

func TestTransportRejectsInvalidVideoWithoutNetwork(t *testing.T) {
	calls := 0
	upload := func(context.Context, []byte, whatsmeow.MediaType) (whatsmeow.UploadResponse, error) {
		calls++
		return whatsmeow.UploadResponse{}, nil
	}
	for _, v := range []*Video{{Mime: "video/mp4"}, {Mime: "video/webm", Data: []byte("x")}, {Mime: "video/mp4", Data: make([]byte, outgoingVideoLimit+1)}} {
		if _, err := videoMessage(context.Background(), upload, v, "", nil); err == nil {
			t.Fatal("invalid video accepted")
		}
		w := &WA{last: map[string]time.Time{}}
		if err := w.Send(context.Background(), "123456@s.whatsapp.net", Outgoing{Video: v}); err == nil {
			t.Fatal("invalid video accepted by Send")
		}
	}
	if calls != 0 {
		t.Fatal("an invalid video was uploaded")
	}
}
