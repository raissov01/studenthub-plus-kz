package main

import (
	"context"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
)

// Incoming is the JSON body sent to the API (mirrors backend/internal/wabot.Incoming).
type Incoming struct {
	Document        *Document              `json:"document,omitempty"`
	documentMessage *waE2E.DocumentMessage `json:"-"`
	imageMessage    *waE2E.ImageMessage    `json:"-"`
	audioMessage    *waE2E.AudioMessage    `json:"-"` // a voice note awaiting transcription (Enrich)
	quoted          bool                   `json:"-"` // the message quotes another one (never merged by the debounce)
	voiceErr        string                 `json:"-"` // set by Enrich when the voice note could not be used
	// rawChat/rawSender are the unresolved event JIDs (may be LIDs): receipts, presence and reactions need them.
	rawChat, rawSender types.JID `json:"-"`
	Joined             bool      `json:"joined,omitempty"` // transport-only: the bot itself was added to this group
	ID                 string    `json:"id"`
	Chat               string    `json:"chat"`
	Sender             string    `json:"sender"`
	Group              bool      `json:"group"`
	Text               string    `json:"text"`
	Mentioned          bool      `json:"mentioned"`
	ReplyToBot         bool      `json:"replyToBot"`
	FromMe             bool      `json:"fromMe"`
	Forwarded          bool      `json:"forwarded"`
	HasAttachment      bool      `json:"hasAttachment,omitempty"`
	// QuotedText is the text of the message this one replies to (at most 500 characters); the API treats it as data.
	QuotedText string `json:"quotedText,omitempty"`
	// senderIDs are the sender JIDs (phone/LID) used by Enrich; never serialized.
	senderIDs   []types.JID `json:"-"`
	SenderAdmin bool        `json:"senderAdmin"`
}

// Document is a file to send; Data is base64 in JSON (Go []byte).
type Document struct {
	Error    string `json:"error,omitempty"`
	FileName string `json:"fileName"`
	Mime     string `json:"mime"`
	Data     []byte `json:"data"`
}

type Audio struct {
	Mime    string `json:"mime"`
	Data    []byte `json:"data"`
	Seconds uint32 `json:"seconds"`
}

// Video is a how-to clip (mirrors backend/internal/wabot.Video); only Key and the size are logged. The reply's Text is
// the plain answer, sent alone when the video cannot be.
type Video struct {
	Key     string `json:"key"`
	Caption string `json:"caption,omitempty"`
	Mime    string `json:"mime"`
	Data    []byte `json:"data"`
	Seconds uint32 `json:"seconds,omitempty"`
	Width   uint32 `json:"width,omitempty"`
	Height  uint32 `json:"height,omitempty"`
	Thumb   []byte `json:"thumb,omitempty"`
}

// Sticker is a WebP sticker (mirrors backend/internal/wabot.Sticker); only Key is logged.
type Sticker struct {
	Key  string `json:"key"`
	Mime string `json:"mime"`
	Data []byte `json:"data"`
}

// Outgoing is one message to send to a chat.
type Outgoing struct {
	Audio       *Audio
	Sticker     *Sticker // sent alone, without Text
	Video       *Video   // sent with Video.Caption; Text is not sent with it
	ID          string   // stable outbox delivery id across retries
	Text        string
	Document    *Document
	QuoteID     string
	QuoteSender string
	QuoteText   string
}

// Transport hides the messaging backend (whatsmeow today, maybe the Cloud API later).
type Transport interface {
	Start(ctx context.Context) error
	Send(ctx context.Context, chat string, m Outgoing) error
	OnMessage(func(Incoming))
	// OnGone registers a callback for groups the bot can no longer post to.
	OnGone(func(chat string))
	OnJoined(func(chat string))
	// Enrich fills fields that need network lookups (senderAdmin); called from workers, never from the event handler.
	Enrich(in Incoming) Incoming
	SelfIDs() []string
	Connected() bool
	Close()
}
