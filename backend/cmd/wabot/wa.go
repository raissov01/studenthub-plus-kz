package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/skip2/go-qrcode"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
	"google.golang.org/protobuf/proto"
)

const sendGap = 700 * time.Millisecond

// WA is the whatsmeow Transport.
type WA struct {
	cli        *whatsmeow.Client
	dataDir    string
	botName    string
	logQR      bool
	log        *slog.Logger
	onMsg      func(Incoming)
	onGone     func(chat string)
	onJoined   func(chat string)
	groups     *groupCache
	stt        *STT
	voiceQuota *voiceQuota
	dl         func(context.Context, whatsmeow.DownloadableMessage) ([]byte, error) // test hook for media download
	fatal      func(code int)                                                       // called on LoggedOut

	mu   sync.Mutex
	last map[string]time.Time // per-chat last send, for the throttle
}

func NewWA(ctx context.Context, dataDir, botName string, logQR bool, log *slog.Logger, fatal func(int)) (*WA, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(dataDir, 0o700); err != nil {
		return nil, err
	}
	store.SetOSInfo("SIVA", [3]uint32{1, 0, 0})
	container, err := sqlstore.New(ctx, "sqlite",
		"file:"+filepath.Join(dataDir, "wa.db")+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)",
		waLog.Noop)
	if err != nil {
		return nil, fmt.Errorf("wa store: %w", err)
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		p := filepath.Join(dataDir, "wa.db"+suffix)
		if err := os.Chmod(p, 0o600); err != nil && !os.IsNotExist(err) {
			return nil, err
		}
	}
	dev, err := container.GetFirstDevice(ctx)
	if err != nil {
		return nil, err
	}
	w := &WA{
		cli: whatsmeow.NewClient(dev, waLog.Stdout("WA", "ERROR", true)), dataDir: dataDir, logQR: logQR, botName: strings.TrimSpace(botName),
		log: log, fatal: fatal, last: map[string]time.Time{}, groups: newGroupCache(),
	}
	w.cli.SetMediaHTTPClient(boundedMediaClient())
	w.cli.EnableAutoReconnect = true
	w.cli.AddEventHandler(w.handle)
	return w, nil
}

// SetVoice enables incoming voice notes (see voice.go).
func (w *WA) SetVoice(stt *STT, q *voiceQuota) { w.stt, w.voiceQuota = stt, q }

func (w *WA) OnMessage(f func(Incoming)) { w.onMsg = f }

// Enrich computes senderAdmin (may call GetGroupInfo, so only from worker goroutines).
func (w *WA) Enrich(in Incoming) Incoming {
	if in.Group && !in.FromMe {
		if gj, err := types.ParseJID(in.Chat); err == nil {
			in.SenderAdmin = w.senderAdmin(gj, in.senderIDs...)
		}
	}
	if !in.Group && !in.FromMe && in.documentMessage != nil {
		in = w.enrichDocument(in)
	}
	if in.audioMessage != nil && !in.FromMe {
		in = w.enrichVoice(in)
	}
	return in
}
func (w *WA) OnGone(f func(string))   { w.onGone = f }
func (w *WA) OnJoined(f func(string)) { w.onJoined = f }
func (w *WA) Connected() bool         { return w.cli.IsConnected() && w.cli.IsLoggedIn() }
func (w *WA) Close()                  { w.cli.Disconnect() }

func (w *WA) selfJIDs() []types.JID {
	var out []types.JID
	if id := w.cli.Store.ID; id != nil {
		out = append(out, id.ToNonAD())
	}
	if l := w.cli.Store.LID; !l.IsEmpty() {
		out = append(out, l.ToNonAD())
	}
	return out
}

func (w *WA) SelfIDs() []string {
	var out []string
	for _, j := range w.selfJIDs() {
		out = append(out, j.String())
	}
	return out
}

// Start connects; without a session it runs the QR login (blocks until paired, retrying on QR timeout).
func (w *WA) Start(ctx context.Context) error {
	if w.cli.Store.ID != nil {
		return w.cli.Connect()
	}
	w.log.Info("no WhatsApp session: QR login", "qr_png", filepath.Join(w.dataDir, "qr.png"))
	for ctx.Err() == nil {
		qrCh, err := w.cli.GetQRChannel(ctx)
		if err != nil {
			return err
		}
		if err := w.cli.Connect(); err != nil {
			return err
		}
		for item := range qrCh {
			switch item.Event {
			case whatsmeow.QRChannelEventCode:
				w.showQR(item.Code)
			case "success":
				os.Remove(filepath.Join(w.dataDir, "qr.png"))
				w.log.Info("WhatsApp paired")
				return nil
			case "timeout":
				w.log.Warn("QR timed out, requesting a new one")
			default:
				w.log.Warn("QR channel event", "event", item.Event)
			}
		}
		w.cli.Disconnect()
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
	}
	return ctx.Err()
}

func (w *WA) showQR(code string) {
	if png, err := qrcode.Encode(code, qrcode.Medium, 256); err == nil {
		p := filepath.Join(w.dataDir, "qr.png")
		if err := os.WriteFile(p, png, 0o600); err != nil {
			w.log.Error("qr.png write failed", "err", err)
		}
	}
	if w.logQR {
		if q, err := qrcode.New(code, qrcode.Medium); err == nil {
			fmt.Println(q.ToSmallString(false))
		}
	}
}

func (w *WA) handle(evt any) {
	switch e := evt.(type) {
	case *events.Message:
		if isStale(e.Info.Timestamp, time.Now()) {
			return
		}
		in, ok := parseMessage(e, w.selfJIDs(), w.pnForLID)
		if ok {
			in.senderIDs = []types.JID{e.Info.Sender, e.Info.SenderAlt}
			in.rawChat, in.rawSender = e.Info.Chat, e.Info.Sender
			in.quoted = e.Message.GetExtendedTextMessage().GetContextInfo().GetStanzaID() != ""
		}
		if ok && w.onMsg != nil {
			w.onMsg(in)
		}
	case *events.JoinedGroup:
		if e.JID.Server == types.GroupServer && w.onJoined != nil {
			w.onJoined(e.JID.ToNonAD().String())
		}
	case *events.GroupInfo:
		key := e.JID.ToNonAD().String()
		w.groups.drop(key) // participants may have changed; next message refetches
		for _, j := range e.Leave {
			if isSelf(j, w.selfJIDs()) {
				w.log.Info("WhatsApp group membership ended", "chat", shortHash(key))
				if w.onGone != nil {
					w.onGone(key)
				}
				break
			}
		}
	case *events.Connected:
		w.log.Info("WhatsApp connected")
		w.applyName(context.Background())
	case *events.LoggedOut:
		w.log.Error("WhatsApp session logged out; exiting so the container restarts into QR mode", "reason", e.Reason.String())
		if w.fatal != nil {
			w.fatal(3)
		}
	case *events.StreamReplaced:
		w.log.Warn("WhatsApp stream replaced: the session was opened elsewhere")
	case *events.Disconnected:
		w.log.Warn("WhatsApp disconnected")
	}
}

func (w *WA) pnForLID(j types.JID) (types.JID, bool) {
	pn, err := w.cli.Store.LIDs.GetPNForLID(context.Background(), j)
	if err != nil || pn.IsEmpty() {
		return types.JID{}, false
	}
	return pn, true
}

// throttle waits so that one chat gets at most one message per sendGap.
func (w *WA) throttle(ctx context.Context, chat string) error {
	w.mu.Lock()
	now := time.Now()
	for k, t := range w.last { // bound the map: entries older than a minute no longer throttle anything
		if now.Sub(t) > time.Minute {
			delete(w.last, k)
		}
	}
	at := w.last[chat].Add(sendGap)
	if at.Before(now) {
		at = now
	}
	w.last[chat] = at
	w.mu.Unlock()
	if d := time.Until(at); d > 0 {
		select {
		case <-time.After(d):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

func (w *WA) Send(ctx context.Context, chat string, m Outgoing) error {
	jid, err := types.ParseJID(chat)
	if err != nil {
		return fmt.Errorf("bad chat id: %w", err)
	}
	if err := w.throttle(ctx, chat); err != nil {
		return err
	}
	var ci *waE2E.ContextInfo
	if m.QuoteID != "" {
		ci = &waE2E.ContextInfo{StanzaID: proto.String(m.QuoteID)}
		if m.QuoteSender != "" {
			ci.Participant = proto.String(m.QuoteSender)
		}
		ci.QuotedMessage = &waE2E.Message{Conversation: proto.String(m.QuoteText)}
	}
	var msg *waE2E.Message
	if m.Audio != nil {
		if m.Audio.Mime != "audio/ogg; codecs=opus" || len(m.Audio.Data) == 0 || len(m.Audio.Data) > 2<<20 || m.Audio.Seconds == 0 || m.Audio.Seconds > 60 {
			return fmt.Errorf("invalid voice message")
		}
		up, err := w.cli.Upload(ctx, m.Audio.Data, whatsmeow.MediaAudio)
		if err != nil {
			return fmt.Errorf("audio upload failed")
		}
		msg = &waE2E.Message{AudioMessage: &waE2E.AudioMessage{
			URL: proto.String(up.URL), DirectPath: proto.String(up.DirectPath), MediaKey: up.MediaKey,
			FileEncSHA256: up.FileEncSHA256, FileSHA256: up.FileSHA256, FileLength: proto.Uint64(up.FileLength),
			Mimetype: proto.String(m.Audio.Mime), Seconds: proto.Uint32(m.Audio.Seconds), PTT: proto.Bool(true), ContextInfo: ci,
		}}
	} else if m.Video != nil {
		if msg, err = videoMessage(ctx, w.cli.Upload, m.Video, ci); err != nil {
			return err
		}
	} else if m.Sticker != nil {
		if msg, err = stickerMessage(ctx, w.cli.Upload, m.Sticker, ci); err != nil {
			return err
		}
	} else if m.Document != nil {
		up, err := w.cli.Upload(ctx, m.Document.Data, whatsmeow.MediaDocument)
		if err != nil {
			return fmt.Errorf("upload: %w", err)
		}
		msg = &waE2E.Message{DocumentMessage: &waE2E.DocumentMessage{
			URL: proto.String(up.URL), DirectPath: proto.String(up.DirectPath), MediaKey: up.MediaKey,
			FileEncSHA256: up.FileEncSHA256, FileSHA256: up.FileSHA256, FileLength: proto.Uint64(up.FileLength),
			Mimetype: proto.String(m.Document.Mime), FileName: proto.String(m.Document.FileName),
			Title: proto.String(m.Document.FileName), ContextInfo: ci,
		}}
		if m.Text != "" {
			msg.DocumentMessage.Caption = proto.String(m.Text)
		}
	} else {
		msg = &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String(m.Text), ContextInfo: ci}}
	}
	_, err = w.cli.SendMessage(ctx, jid, msg, whatsmeow.SendRequestExtra{ID: outboxMessageID(m.ID)})
	w.reportGone(jid, err)
	return err
}

// applyName best-effort sets the bot's push name to WA_BOT_NAME. For a LINKED (companion) device this sets the name
// the device advertises with its presence and outgoing messages (what a recipient who has not saved the number sees);
// it also syncs the setting to the primary phone via an app-state patch. Note: the primary phone's own WhatsApp
// profile name can still override what others see, so the reliable way to show «SIVA» is to name the account on the
// primary phone. A no-op when the name already matches or none is set.
func (w *WA) applyName(ctx context.Context) {
	if w.botName == "" || w.cli.Store == nil {
		return
	}
	if w.cli.Store.PushName == w.botName {
		return
	}
	w.cli.Store.PushName = w.botName
	if err := w.cli.Store.Save(ctx); err != nil {
		w.log.Warn("persist push name", "err", err)
	}
	if err := w.cli.SendAppState(ctx, appstate.BuildSettingPushName(w.botName)); err != nil {
		w.log.Warn("sync push name to the primary device (best effort)", "err", err)
	} else {
		w.log.Info("push name set", "name", w.botName)
	}
}

// A delivery keeps its WhatsApp message ID if the acknowledgement is lost and the outbox offers it again.
func outboxMessageID(id string) types.MessageID {
	return types.MessageID(strings.ToUpper(strings.ReplaceAll(id, "-", "")))
}

// presenceJID is the chat as WhatsApp addressed it (a LID chat stays a LID chat); falls back to the normalized id.
func presenceJID(in Incoming) (types.JID, error) {
	if !in.rawChat.IsEmpty() {
		return in.rawChat.ToNonAD(), nil
	}
	return types.ParseJID(in.Chat)
}

// Typing shows or clears «typing…» in the chat. Only called for messages that are really being processed.
func (w *WA) Typing(ctx context.Context, in Incoming, on bool) error {
	jid, err := presenceJID(in)
	if err != nil {
		return err
	}
	state := types.ChatPresencePaused
	if on {
		state = types.ChatPresenceComposing
	}
	return w.cli.SendChatPresence(ctx, jid, state, types.ChatPresenceMediaText)
}

// MarkRead sends the read receipt for one incoming message.
func (w *WA) MarkRead(ctx context.Context, in Incoming) error {
	jid, err := presenceJID(in)
	if err != nil {
		return err
	}
	sender := in.rawSender
	if sender.IsEmpty() {
		sender = jid
	}
	return w.cli.MarkRead(ctx, []types.MessageID{types.MessageID(in.ID)}, time.Now(), jid, sender.ToNonAD())
}

// React puts an emoji reaction on the incoming message ("" removes the bot's reaction).
func (w *WA) React(ctx context.Context, in Incoming, emoji string) error {
	jid, err := presenceJID(in)
	if err != nil {
		return err
	}
	sender := in.rawSender
	if sender.IsEmpty() {
		sender = jid
	}
	_, err = w.cli.SendMessage(ctx, jid, w.cli.BuildReaction(jid, sender.ToNonAD(), types.MessageID(in.ID), emoji))
	return err
}

const (
	outgoingVideoLimit = 8 << 20
	outgoingThumbLimit = 100 << 10
)

var (
	errVideoInvalid = errors.New("invalid video message")
	errVideoUpload  = errors.New("video upload failed")
)

type uploadFunc func(context.Context, []byte, whatsmeow.MediaType) (whatsmeow.UploadResponse, error)

// videoMessage uploads a how-to clip and builds its WhatsApp video message. An oversized thumbnail is left out.
func videoMessage(ctx context.Context, upload uploadFunc, v *Video, ci *waE2E.ContextInfo) (*waE2E.Message, error) {
	if v.Mime != "video/mp4" || len(v.Data) == 0 || len(v.Data) > outgoingVideoLimit {
		return nil, errVideoInvalid
	}
	up, err := upload(ctx, v.Data, whatsmeow.MediaVideo)
	if err != nil {
		return nil, errVideoUpload
	}
	vm := &waE2E.VideoMessage{
		URL: proto.String(up.URL), DirectPath: proto.String(up.DirectPath), MediaKey: up.MediaKey,
		FileEncSHA256: up.FileEncSHA256, FileSHA256: up.FileSHA256, FileLength: proto.Uint64(up.FileLength),
		Mimetype: proto.String(v.Mime), ContextInfo: ci,
	}
	if v.Seconds > 0 {
		vm.Seconds = proto.Uint32(v.Seconds)
	}
	if v.Width > 0 && v.Height > 0 {
		vm.Width, vm.Height = proto.Uint32(v.Width), proto.Uint32(v.Height)
	}
	if len(v.Thumb) > 0 && len(v.Thumb) <= outgoingThumbLimit {
		vm.JPEGThumbnail = v.Thumb
	}
	if v.Caption != "" {
		vm.Caption = proto.String(v.Caption)
	}
	return &waE2E.Message{VideoMessage: vm}, nil
}

const (
	outgoingStickerLimit = 500 << 10
	stickerSide          = 512
)

var (
	errStickerInvalid = errors.New("invalid sticker message")
	errStickerUpload  = errors.New("sticker upload failed")
)

// stickerMessage uploads a WebP sticker (as image media, the way WhatsApp keys stickers) and builds its message.
func stickerMessage(ctx context.Context, upload uploadFunc, s *Sticker, ci *waE2E.ContextInfo) (*waE2E.Message, error) {
	d := s.Data
	if s.Mime != "image/webp" || len(d) < 12 || len(d) > outgoingStickerLimit || string(d[:4]) != "RIFF" || string(d[8:12]) != "WEBP" {
		return nil, errStickerInvalid
	}
	up, err := upload(ctx, d, whatsmeow.MediaImage)
	if err != nil {
		return nil, errStickerUpload
	}
	return &waE2E.Message{StickerMessage: &waE2E.StickerMessage{
		URL: proto.String(up.URL), DirectPath: proto.String(up.DirectPath), MediaKey: up.MediaKey,
		FileEncSHA256: up.FileEncSHA256, FileSHA256: up.FileSHA256, FileLength: proto.Uint64(up.FileLength),
		Mimetype: proto.String(s.Mime), Width: proto.Uint32(stickerSide), Height: proto.Uint32(stickerSide), ContextInfo: ci,
	}}, nil
}
