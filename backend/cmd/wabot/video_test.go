package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

func videoBody(t *testing.T) string {
	t.Helper()
	data, _ := json.Marshal([]byte("ftypmp4"))
	thumb, _ := json.Marshal([]byte("\xff\xd8jpg"))
	return fmt.Sprintf(`{"replies":[{"text":"Топ ақпаратында «Қатысушы қосу» арқылы қосыңыз.","video":{"key":"add_to_group","caption":"Сиваны топқа қосу — қысқа нұсқаулық.","mime":"video/mp4","data":%s,"seconds":33,"width":1920,"height":1080,"thumb":%s},"quote":true}]}`, data, thumb)
}

func TestAPIDecodesVideoReplyAndOldAPIStillWorks(t *testing.T) {
	reps, err := apiReplying(t, 0, videoBody(t)).Message(context.Background(), Incoming{})
	if err != nil || len(reps) != 1 || reps[0].Video == nil {
		t.Fatalf("video reply was not decoded: %+v %v", reps, err)
	}
	v := reps[0].Video
	if v.Key != "add_to_group" || string(v.Data) != "ftypmp4" || v.Seconds != 33 || v.Width != 1920 || v.Height != 1080 || string(v.Thumb) != "\xff\xd8jpg" || v.Caption == "" || !strings.Contains(reps[0].Text, "Қатысушы") {
		t.Fatalf("video fields: %+v", reps[0])
	}
	// an old API never sends the field
	reps, err = apiReplying(t, 0, `{"replies":[{"text":"x"}]}`).Message(context.Background(), Incoming{})
	if err != nil || len(reps) != 1 || reps[0].Video != nil {
		t.Fatal("text reply decoded with a video")
	}
}

func TestHandleSendsVideoReplyAsOneQuotedMessage(t *testing.T) {
	withOpts(t, transportOpts{Split: true})
	for _, in := range []Incoming{
		{ID: "V1", Chat: "g@g.us", Sender: "1@s.whatsapp.net", Group: true, Mentioned: true, Text: "Сива, сені топқа қалай қосады?"},
		{ID: "V2", Chat: "1@s.whatsapp.net", Sender: "1@s.whatsapp.net", Text: "топқа қалай қосамын?"},
	} {
		tr := &uxTransport{}
		handle(context.Background(), quietLog, apiReplying(t, 0, videoBody(t)), tr, in)
		if len(tr.sent) != 1 || tr.sent[0].Video == nil || tr.sent[0].Video.Key != "add_to_group" || tr.sent[0].QuoteID != in.ID {
			t.Fatalf("video send: %+v", tr.sent)
		}
	}
}

// videoTransport sends videos through videoMessage with the given upload; text messages are recorded.
type videoTransport struct {
	uxTransport
	upload uploadFunc
}

func (v *videoTransport) Send(ctx context.Context, chat string, m Outgoing) error {
	if m.Video != nil {
		if _, err := videoMessage(ctx, v.upload, m.Video, nil); err != nil {
			return err
		}
	}
	return v.uxTransport.Send(ctx, chat, m)
}

func TestFailedVideoUploadSendsTheTextAnswer(t *testing.T) {
	failing := func(context.Context, []byte, whatsmeow.MediaType) (whatsmeow.UploadResponse, error) {
		return whatsmeow.UploadResponse{}, errors.New("media conn refused")
	}
	for _, in := range []Incoming{
		{ID: "F1", Chat: "g@g.us", Sender: "1@s.whatsapp.net", Group: true, Mentioned: true, Text: "Сива, сені топқа қалай қосады?"},
		{ID: "F2", Chat: "1@s.whatsapp.net", Sender: "1@s.whatsapp.net", Text: "топқа қалай қосамын?"},
	} {
		tr := &videoTransport{upload: failing}
		handle(context.Background(), quietLog, apiReplying(t, 0, videoBody(t)), tr, in)
		if len(tr.sent) != 1 || tr.sent[0].Video != nil || !strings.Contains(tr.sent[0].Text, "Қатысушы қосу") {
			t.Fatalf("fallback: %+v", tr.sent)
		}
		if in.Group && tr.sent[0].QuoteID != in.ID {
			t.Fatal("group fallback does not quote the question")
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
	in := &Video{Key: "make_quiz", Caption: "Сайтта квиз жасау — қысқа нұсқаулық.", Mime: "video/mp4", Data: []byte("ftypmp4"), Seconds: 33, Width: 1920, Height: 1080, Thumb: []byte("\xff\xd8jpg")}
	msg, err := videoMessage(context.Background(), upload, in, ci)
	if err != nil || gotType != whatsmeow.MediaVideo || gotLen != 7 {
		t.Fatalf("upload: type=%q len=%d err=%v", gotType, gotLen, err)
	}
	v := msg.GetVideoMessage()
	if v == nil || v.GetCaption() != in.Caption || v.GetMimetype() != "video/mp4" || v.GetSeconds() != 33 || v.GetWidth() != 1920 || v.GetHeight() != 1080 || string(v.GetJPEGThumbnail()) != "\xff\xd8jpg" || v.GetDirectPath() != "/d" || v.GetFileLength() != 7 || v.GetContextInfo().GetStanzaID() != "Q1" {
		t.Fatalf("video message: %+v", msg)
	}
	// an oversized thumbnail is dropped, the video still goes
	in.Thumb = make([]byte, outgoingThumbLimit+1)
	if msg, err = videoMessage(context.Background(), upload, in, nil); err != nil || msg.GetVideoMessage().GetJPEGThumbnail() != nil {
		t.Fatal("oversized thumbnail was sent or refused the video")
	}
}

func TestTransportRejectsInvalidVideoWithoutNetwork(t *testing.T) {
	calls := 0
	upload := func(context.Context, []byte, whatsmeow.MediaType) (whatsmeow.UploadResponse, error) {
		calls++
		return whatsmeow.UploadResponse{}, nil
	}
	if outgoingVideoLimit != 8<<20 {
		t.Fatal("the video cap is not 8 MB")
	}
	for _, v := range []*Video{{Mime: "video/mp4"}, {Mime: "video/webm", Data: []byte("x")}, {Mime: "video/mp4", Data: make([]byte, outgoingVideoLimit+1)}} {
		if _, err := videoMessage(context.Background(), upload, v, nil); !errors.Is(err, errVideoInvalid) {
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
