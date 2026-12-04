package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

func webp(n int) []byte {
	b := make([]byte, max(n, 16))
	copy(b, "RIFF\x00\x00\x00\x00WEBPVP8 ")
	return b
}

func stickerBody(t *testing.T, text, reaction string) string {
	t.Helper()
	data, _ := json.Marshal(webp(64))
	r := map[string]any{"sticker": json.RawMessage(fmt.Sprintf(`{"key":"luck","mime":"image/webp","data":%s}`, data)), "quote": true}
	if text != "" {
		r["text"] = text
	}
	if reaction != "" {
		r["reaction"] = reaction
	}
	b, _ := json.Marshal(map[string]any{"replies": []any{r}})
	return string(b)
}

// stickerTransport sends stickers through stickerMessage with the given upload; everything is recorded in order.
type stickerTransport struct {
	uxTransport
	upload uploadFunc
}

func (s *stickerTransport) Send(ctx context.Context, chat string, m Outgoing) error {
	if m.Sticker != nil {
		if _, err := stickerMessage(ctx, s.upload, m.Sticker, nil); err != nil {
			return err
		}
	}
	return s.uxTransport.Send(ctx, chat, m)
}

func okUpload(context.Context, []byte, whatsmeow.MediaType) (whatsmeow.UploadResponse, error) {
	return whatsmeow.UploadResponse{URL: "u", DirectPath: "/d"}, nil
}

func TestStickerReplyOrderTextStickerReaction(t *testing.T) {
	o := fastOpts()
	o.AckAfter = time.Minute
	withOpts(t, o)
	in := Incoming{ID: "S1", Chat: "g@g.us", Sender: "1@s.whatsapp.net", Group: true, Mentioned: true, Text: "Сива, ертең емтихан"}
	tr := &stickerTransport{upload: okUpload}
	handle(context.Background(), quietLog, apiReplying(t, 0, stickerBody(t, "Сәттілік!", "🔥")), tr, in)
	c := tr.snapshot()
	if len(tr.sent) != 2 || tr.sent[0].Text != "Сәттілік!" || tr.sent[0].Sticker != nil || tr.sent[1].Sticker == nil || tr.sent[1].Sticker.Key != "luck" || tr.sent[1].Text != "" {
		t.Fatalf("sends: %+v", tr.sent)
	}
	// text first, then sticker, then reaction
	var order []string
	for _, x := range c {
		if x == "send" || strings.HasPrefix(x, "react:") {
			order = append(order, x)
		}
	}
	if strings.Join(order, " ") != "send send react:🔥" {
		t.Fatalf("order: %v", c)
	}
	if tr.sent[0].QuoteID != "S1" {
		t.Fatal("the text does not quote the question")
	}
}

func TestStickerOnlyReplyIsQuotedInGroup(t *testing.T) {
	withOpts(t, transportOpts{Split: true})
	for _, in := range []Incoming{
		{ID: "S2", Chat: "g@g.us", Sender: "1@s.whatsapp.net", Group: true, Mentioned: true, Text: "Сива, рахмет"},
		{ID: "S3", Chat: "1@s.whatsapp.net", Sender: "1@s.whatsapp.net", Text: "рахмет"},
	} {
		tr := &stickerTransport{upload: okUpload}
		body := stickerBody(t, "", "")
		if !in.Group {
			body = strings.Replace(body, `"quote":true`, `"quote":false`, 1)
		}
		handle(context.Background(), quietLog, apiReplying(t, 0, body), tr, in)
		if len(tr.sent) != 1 || tr.sent[0].Sticker == nil || tr.sent[0].Text != "" {
			t.Fatalf("%s: %+v", in.ID, tr.sent)
		}
		if in.Group && tr.sent[0].QuoteID != "S2" || !in.Group && tr.sent[0].QuoteID != "" {
			t.Fatalf("%s quote: %+v", in.ID, tr.sent[0])
		}
	}
}

func TestStickerUploadFailureKeepsTextAndLogsKindOnly(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	withOpts(t, transportOpts{})
	uploads := 0
	failing := func(context.Context, []byte, whatsmeow.MediaType) (whatsmeow.UploadResponse, error) {
		uploads++
		return whatsmeow.UploadResponse{}, errors.New("media conn refused 1.2.3.4")
	}
	tr := &stickerTransport{upload: failing}
	handle(context.Background(), log, apiReplying(t, 0, stickerBody(t, "Жарайсың, құпия!", "🎉")), tr,
		Incoming{ID: "S4", Chat: "1@s.whatsapp.net", Sender: "1@s.whatsapp.net", Text: "мен жеңдім"})
	if len(tr.sent) != 1 || tr.sent[0].Text != "Жарайсың, құпия!" || tr.sent[0].Sticker != nil {
		t.Fatalf("text lost: %+v", tr.sent)
	}
	if uploads != 1 {
		t.Fatalf("sticker retried: %d uploads", uploads)
	}
	if count(tr.snapshot(), "react:🎉") != 1 {
		t.Fatalf("the reaction did not follow a failed sticker: %v", tr.snapshot())
	}
	out := buf.String()
	if !strings.Contains(out, "sticker send failed") || !strings.Contains(out, "kind=upload") || !strings.Contains(out, "key=luck") {
		t.Fatalf("log: %s", out)
	}
	for _, leak := range []string{"құпия", "жеңдім", "1.2.3.4", "RIFF", "1@s.whatsapp.net"} {
		if strings.Contains(out, leak) {
			t.Fatalf("log leaks %q: %s", leak, out)
		}
	}
}

func TestStickerMessageFields(t *testing.T) {
	var gotType whatsmeow.MediaType
	upload := func(_ context.Context, b []byte, mt whatsmeow.MediaType) (whatsmeow.UploadResponse, error) {
		gotType = mt
		return whatsmeow.UploadResponse{URL: "u", DirectPath: "/d", MediaKey: []byte("k"), FileEncSHA256: []byte("e"), FileSHA256: []byte("s"), FileLength: uint64(len(b))}, nil
	}
	ci := &waE2E.ContextInfo{StanzaID: proto.String("Q1")}
	msg, err := stickerMessage(context.Background(), upload, &Sticker{Key: "hello", Mime: "image/webp", Data: webp(64)}, ci)
	if err != nil || gotType != whatsmeow.MediaImage {
		t.Fatalf("upload: %q %v", gotType, err)
	}
	s := msg.GetStickerMessage()
	if s == nil || s.GetURL() != "u" || s.GetDirectPath() != "/d" || string(s.GetMediaKey()) != "k" || string(s.GetFileEncSHA256()) != "e" || string(s.GetFileSHA256()) != "s" || s.GetFileLength() != 64 ||
		s.GetMimetype() != "image/webp" || s.GetWidth() != 512 || s.GetHeight() != 512 || s.GetContextInfo().GetStanzaID() != "Q1" {
		t.Fatalf("sticker message: %+v", msg)
	}
}

func TestTransportRejectsInvalidStickerWithoutNetwork(t *testing.T) {
	calls := 0
	upload := func(context.Context, []byte, whatsmeow.MediaType) (whatsmeow.UploadResponse, error) {
		calls++
		return whatsmeow.UploadResponse{}, nil
	}
	if outgoingStickerLimit != 500<<10 {
		t.Fatal("the sticker cap is not 500 KB")
	}
	for _, s := range []*Sticker{{Mime: "image/webp"}, {Mime: "image/png", Data: webp(64)}, {Mime: "image/webp", Data: []byte("GIF89a-not-webp")}, {Mime: "image/webp", Data: webp(outgoingStickerLimit + 1)}} {
		if _, err := stickerMessage(context.Background(), upload, s, nil); !errors.Is(err, errStickerInvalid) {
			t.Fatal("invalid sticker accepted")
		}
		w := &WA{last: map[string]time.Time{}}
		if err := w.Send(context.Background(), "123456@s.whatsapp.net", Outgoing{Sticker: s}); err == nil {
			t.Fatal("invalid sticker accepted by Send")
		}
	}
	if calls != 0 {
		t.Fatal("an invalid sticker was uploaded")
	}
	// a full-size sticker is fine
	if _, err := stickerMessage(context.Background(), upload, &Sticker{Mime: "image/webp", Data: webp(outgoingStickerLimit)}, nil); err != nil {
		t.Fatalf("500 KB sticker refused: %v", err)
	}
}

func TestStickerJSONAndOldAPI(t *testing.T) {
	reps, err := apiReplying(t, 0, stickerBody(t, "x", "")).Message(context.Background(), Incoming{})
	if err != nil || len(reps) != 1 || reps[0].Sticker == nil || reps[0].Sticker.Key != "luck" || !bytes.Equal(reps[0].Sticker.Data, webp(64)) || reps[0].Text != "x" {
		t.Fatalf("decode: %+v %v", reps, err)
	}
	reps, err = apiReplying(t, 0, `{"replies":[{"text":"x"}]}`).Message(context.Background(), Incoming{})
	if err != nil || reps[0].Sticker != nil {
		t.Fatal("old API reply decoded with a sticker")
	}
	raw, _ := json.Marshal(Reply{Sticker: &Sticker{Key: "hello", Mime: "image/webp", Data: []byte("RIFF")}})
	var back Reply
	if json.Unmarshal(raw, &back) != nil || back.Sticker == nil || string(back.Sticker.Data) != "RIFF" {
		t.Fatalf("round trip: %s", raw)
	}
}
