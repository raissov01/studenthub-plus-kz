package main

import "context"

// Incoming is the JSON body sent to the API (mirrors backend/internal/wabot.Incoming).
type Incoming struct {
	ID         string `json:"id"`
	Chat       string `json:"chat"`
	Sender     string `json:"sender"`
	Group      bool   `json:"group"`
	Text       string `json:"text"`
	Mentioned  bool   `json:"mentioned"`
	ReplyToBot bool   `json:"replyToBot"`
	FromMe     bool   `json:"fromMe"`
	Forwarded  bool   `json:"forwarded"`
}

// Document is a file to send; Data is base64 in JSON (Go []byte).
type Document struct {
	FileName string `json:"fileName"`
	Mime     string `json:"mime"`
	Data     []byte `json:"data"`
}

// Outgoing is one message to send to a chat.
type Outgoing struct {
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
	SelfIDs() []string
	Connected() bool
	Close()
}
