package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

func TestPrivateDocumentWithoutCaptionKeepsMetadataButNotEncryptionKeys(t *testing.T) {
	doc := &waE2E.DocumentMessage{FileName: proto.String("test.pdf"), Mimetype: proto.String("application/pdf"), FileLength: proto.Uint64(100), MediaKey: []byte("private-media-key")}
	event := group(&waE2E.Message{DocumentMessage: doc})
	event.Info.IsGroup = false
	event.Info.Chat = types.NewJID("77009998877", types.DefaultUserServer)
	event.Info.Sender = event.Info.Chat
	in, ok := parseMessage(event, self, nil)
	if !ok || in.Document == nil || in.documentMessage != doc || len(in.Document.Data) != 0 {
		t.Fatal("private document not forwarded as metadata")
	}
	raw, _ := json.Marshal(in)
	if strings.Contains(string(raw), "private-media-key") || strings.Contains(string(raw), "cHJpdmF0ZS1tZWRpYS1rZXk") {
		t.Fatal("encryption keys sent to API")
	}
	event.Info.IsGroup = true
	event.Info.Chat = types.NewJID("123456", types.GroupServer)
	if _, ok := parseMessage(event, self, nil); ok {
		t.Fatal("unaddressed group document accepted")
	}
}

var (
	botPN  = types.NewJID("77001112233", types.DefaultUserServer)
	botLID = types.NewJID("99887766", types.HiddenUserServer)
	self   = []types.JID{botPN, botLID}
)

func TestPrivatePhotoMetadataAndDownloadBoundary(t *testing.T) {
	photo := &waE2E.ImageMessage{Mimetype: proto.String("image/jpeg"), FileLength: proto.Uint64(100), MediaKey: []byte("private-photo-key")}
	event := group(&waE2E.Message{ImageMessage: photo})
	event.Info.IsGroup = false
	event.Info.Chat = types.NewJID("77009998877", types.DefaultUserServer)
	event.Info.Sender = event.Info.Chat
	in, ok := parseMessage(event, self, nil)
	if !ok || in.Document == nil || in.imageMessage != photo || in.Document.FileName != "photo.jpg" {
		t.Fatal("captionless private photo was lost")
	}
	raw, _ := json.Marshal(in)
	if strings.Contains(string(raw), "private-photo-key") || strings.Contains(string(raw), "cHJpdmF0ZS1waG90by1rZXk") {
		t.Fatal("photo encryption key serialized")
	}
	photo.FileLength = proto.Uint64(incomingDocumentLimit + 1)
	var client WA // rejecting the declared size must not reach the network client
	if got := client.enrichDocument(in); got.Document.Error != "unsupported_or_large" || len(got.Document.Data) != 0 {
		t.Fatal("oversized photo was not rejected before download")
	}
	photo.Caption = proto.String("Осыдан квиз жаса")
	event.Info.IsGroup = true
	event.Info.Chat = types.NewJID("123456", types.GroupServer)
	in, ok = parseMessage(event, self, nil)
	if !ok || in.Document != nil || in.imageMessage != nil {
		t.Fatal("group photo attached to private download flow")
	}
}

func TestOnlyAddressedGroupPhotosAreDownloaded(t *testing.T) {
	for _, kind := range []string{"reply", "mention", "caption", "passive", "forwarded"} {
		t.Run(kind, func(t *testing.T) {
			ci := &waE2E.ContextInfo{}
			photo := &waE2E.ImageMessage{Mimetype: proto.String("image/jpeg"), FileLength: proto.Uint64(incomingDocumentLimit + 1), ContextInfo: ci, MediaKey: []byte("private-key")}
			switch kind {
			case "reply", "forwarded":
				ci.Participant = proto.String(botPN.String())
				ci.IsForwarded = proto.Bool(kind == "forwarded")
			case "mention":
				ci.MentionedJID = []string{botLID.String()}
			case "caption":
				photo.Caption = proto.String("Сива, түсіндір")
			}
			in, ok := parseMessage(group(&waE2E.Message{ImageMessage: photo}), self, nil)
			want := kind == "reply" || kind == "mention" || kind == "caption"
			if ok != want || (in.imageMessage != nil) != want {
				t.Fatalf("ok=%v attached=%v", ok, in.imageMessage != nil)
			}
			if want {
				var client WA
				if got := client.enrichDocument(in); got.Document.Error != "unsupported_or_large" {
					t.Fatal("group size guard bypassed")
				}
				raw, _ := json.Marshal(in)
				if strings.Contains(string(raw), "private-key") {
					t.Fatal("media key serialized")
				}
			}
		})
	}
}

func TestGroupPhotoDoubledCaptionAddressing(t *testing.T) {
	for _, tc := range []struct {
		caption string
		want    bool
	}{
		{"ссива, түсіндір", true}, {"Сиива, түсіндір", true}, {"Sivva, explain", true},
		{"Сиваа, түсіндір", true}, {"😀 Ссіivvаа, түсіндір", true},
		{"Ссива\r\nтүсіндір", true}, {"\t\nСива, түсіндір", true},
		{"сва, түсіндір", false}, {"ссссива, түсіндір", false}, {"сивааа, түсіндір", false},
		{"Ссииваш, кел", false}, {"Ертең ссива түсіндір", false}, {"Сива_бот, түсіндір", false},
		{"\x00Ссива, түсіндір", false}, {"\u0085Сива, түсіндір", false}, {"Сива,\x00түсіндір", false},
	} {
		t.Run(tc.caption, func(t *testing.T) {
			photo := &waE2E.ImageMessage{Caption: proto.String(tc.caption), Mimetype: proto.String("image/jpeg")}
			in, _ := parseMessage(group(&waE2E.Message{ImageMessage: photo}), self, nil)
			if (in.imageMessage != nil) != tc.want || (in.Document != nil) != tc.want {
				t.Fatalf("attached=%v document=%v, want %v", in.imageMessage != nil, in.Document != nil, tc.want)
			}
		})
	}
}

func group(msg *waE2E.Message) *events.Message {
	return &events.Message{Message: msg, Info: types.MessageInfo{
		ID: "G1", MessageSource: types.MessageSource{
			Chat: types.NewJID("120363", types.GroupServer), Sender: types.NewJID("77005550000", types.DefaultUserServer), IsGroup: true}}}
}

func TestPlainGroupText(t *testing.T) {
	in, ok := parseMessage(group(&waE2E.Message{Conversation: proto.String("hi")}), self, nil)
	if !ok || in.Text != "hi" || !in.Group || in.Chat != "120363@g.us" || in.Sender != "77005550000@s.whatsapp.net" || in.Mentioned || in.ReplyToBot || in.HasAttachment {
		t.Fatalf("%+v ok=%v", in, ok)
	}
}

func TestGroupAttachmentCaptionsCarryOnlyTextAndPresence(t *testing.T) {
	const caption = "Siva, how do fractions work?"
	for _, msg := range []*waE2E.Message{
		{DocumentMessage: &waE2E.DocumentMessage{Caption: proto.String(caption), FileName: proto.String("synthetic.pdf"), MediaKey: []byte("synthetic-key")}},
		{VideoMessage: &waE2E.VideoMessage{Caption: proto.String(caption), MediaKey: []byte("synthetic-key")}},
	} {
		in, ok := parseMessage(group(msg), self, nil)
		raw, err := json.Marshal(in)
		if !ok || in.Text != caption || !in.HasAttachment || in.Document != nil || in.documentMessage != nil || err != nil {
			t.Fatal("caption handling lost text or exposed attachment metadata")
		}
		if !strings.Contains(string(raw), `"hasAttachment":true`) || strings.Contains(string(raw), `"document":`) || strings.Contains(string(raw), "synthetic") {
			t.Fatal("transport did not send only the text and attachment presence")
		}
	}
}

func TestMentionAndReplyAndForward(t *testing.T) {
	ci := &waE2E.ContextInfo{
		MentionedJID: []string{"1:5@s.whatsapp.net", "99887766:12@lid"},
		Participant:  proto.String("77001112233:3@s.whatsapp.net"),
		IsForwarded:  proto.Bool(true),
	}
	m := &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("@bot q"), ContextInfo: ci}}
	in, ok := parseMessage(group(m), self, nil)
	if !ok || !in.Mentioned || !in.ReplyToBot || !in.Forwarded {
		t.Fatalf("%+v", in)
	}
	ci2 := &waE2E.ContextInfo{ForwardingScore: proto.Uint32(2), Participant: proto.String("5@s.whatsapp.net")}
	in, _ = parseMessage(group(&waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("x"), ContextInfo: ci2}}), self, nil)
	if !in.Forwarded || in.ReplyToBot || in.Mentioned {
		t.Fatalf("%+v", in)
	}
}

func TestSkips(t *testing.T) {
	txt := &waE2E.Message{Conversation: proto.String("x")}
	st := group(txt)
	st.Info.Chat = types.NewJID("status", types.BroadcastServer)
	nl := group(txt)
	nl.Info.Chat = types.NewJID("1", types.NewsletterServer)
	bot := group(txt)
	bot.Info.Chat = types.NewJID("1", "bot")
	edit := group(txt)
	edit.IsEdit = true
	cases := map[string]*events.Message{
		"status": st, "newsletter": nl, "bot": bot, "edit": edit,
		"empty":    group(&waE2E.Message{Conversation: proto.String("")}),
		"reaction": group(&waE2E.Message{ReactionMessage: &waE2E.ReactionMessage{Text: proto.String("+")}}),
		"protocol": group(&waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{}}),
		"imgnocap": group(&waE2E.Message{ImageMessage: &waE2E.ImageMessage{}}),
		"nil":      {},
	}
	for n, e := range cases {
		if _, ok := parseMessage(e, self, nil); ok {
			t.Errorf("%s not skipped", n)
		}
	}
}

func TestOwnMessageAndImageCaption(t *testing.T) {
	e := group(&waE2E.Message{ImageMessage: &waE2E.ImageMessage{Caption: proto.String("cap")}})
	e.Info.IsFromMe = true
	in, ok := parseMessage(e, self, nil)
	if !ok || in.Text != "cap" || !in.FromMe {
		t.Fatalf("%+v", in)
	}
	d := group(&waE2E.Message{DocumentMessage: &waE2E.DocumentMessage{Caption: proto.String("dc"), FileName: proto.String("secret.pdf")}})
	in, ok = parseMessage(d, self, nil)
	if !ok || in.Text != "dc" {
		t.Fatalf("%+v", in)
	}
}

func lidChat() *events.Message {
	lid := types.NewJID("555", types.HiddenUserServer)
	return &events.Message{Message: &waE2E.Message{Conversation: proto.String("hello")}, Info: types.MessageInfo{
		ID: "P1", MessageSource: types.MessageSource{Chat: lid, Sender: lid}}}
}

func TestLIDPrivateSenderAlt(t *testing.T) {
	e := lidChat()
	e.Info.SenderAlt = types.NewJID("77009998877", types.DefaultUserServer)
	in, ok := parseMessage(e, self, nil)
	if !ok || in.Group || in.Chat != "77009998877@s.whatsapp.net" || in.Sender != in.Chat {
		t.Fatalf("%+v", in)
	}
}

func TestLIDPrivateStoreAndFallback(t *testing.T) {
	pn := func(j types.JID) (types.JID, bool) { return types.NewJID("77001234567", types.DefaultUserServer), true }
	in, _ := parseMessage(lidChat(), self, pn)
	if in.Chat != "77001234567@s.whatsapp.net" {
		t.Fatalf("%+v", in)
	}
	in, _ = parseMessage(lidChat(), self, nil)
	if in.Chat != "555@lid" {
		t.Fatalf("%+v", in)
	}
}

func TestShortHash(t *testing.T) {
	t.Cleanup(func() { logKey.Store(nil) })
	setLogKey(deriveLogKey("secret-one-secret-one-secret-one!"))
	h := shortHash("77001234567@s.whatsapp.net")
	if len(h) != 24 || h == "77001234567@s.whatsapp.net" || h != shortHash("77001234567@s.whatsapp.net") {
		t.Fatal(h)
	}
	setLogKey(deriveLogKey("secret-two-secret-two-secret-two!"))
	if shortHash("77001234567@s.whatsapp.net") == h {
		t.Fatal("hash must depend on the key")
	}
}

func TestIsStale(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		ts   time.Time
		want bool
	}{{now.Add(-4 * time.Minute), false}, {now.Add(-6 * time.Minute), true}, {time.Time{}, false}, {now.Add(time.Minute), false}} {
		if got := isStale(c.ts, now); got != c.want {
			t.Errorf("%v: got %v", c.ts, got)
		}
	}
}

func TestReplyCarriesTheQuotedText(t *testing.T) {
	long := strings.Repeat("а", 700)
	msg := &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("Сива, ответь на это"), ContextInfo: &waE2E.ContextInfo{
		Participant:   proto.String("77009998877@s.whatsapp.net"),
		QuotedMessage: &waE2E.Message{Conversation: proto.String("Кто такой Абай?\x00" + long)},
	}}}
	in, ok := parseMessage(group(msg), self, nil)
	if !ok || !strings.HasPrefix(in.QuotedText, "Кто такой Абай?") || len([]rune(in.QuotedText)) != 500 || strings.ContainsRune(in.QuotedText, 0) {
		t.Fatalf("quoted text: %d %q", len([]rune(in.QuotedText)), in.QuotedText[:20])
	}
	plain, _ := parseMessage(group(&waE2E.Message{Conversation: proto.String("hi")}), self, nil)
	if plain.QuotedText != "" {
		t.Fatal("a plain message has no quote")
	}
}

func TestReplyToTheBotsOwnMessageCarriesNoQuote(t *testing.T) {
	msg := &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("а подробнее?"), ContextInfo: &waE2E.ContextInfo{
		Participant:   proto.String("77001112233@s.whatsapp.net"), // the bot itself
		QuotedMessage: &waE2E.Message{Conversation: proto.String("мой прошлый ответ")},
	}}}
	in, ok := parseMessage(group(msg), self, nil)
	if !ok || !in.ReplyToBot || in.QuotedText != "" {
		t.Fatalf("a reply to the bot's own message: %+v", in)
	}
}
