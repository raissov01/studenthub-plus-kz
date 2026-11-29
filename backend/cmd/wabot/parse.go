package main

import (
	"crypto/sha256"
	"encoding/hex"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

// shortHash is the only form in which a chat id may appear in logs.
func shortHash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:4])
}

func sameUser(a, b types.JID) bool {
	a, b = a.ToNonAD(), b.ToNonAD()
	return a.User != "" && a.User == b.User && a.Server == b.Server
}

func isSelf(j types.JID, self []types.JID) bool {
	for _, s := range self {
		if sameUser(j, s) {
			return true
		}
	}
	return false
}

// extractText returns the text of a message and its ContextInfo (nil when absent).
func extractText(m *waE2E.Message) (string, *waE2E.ContextInfo) {
	switch {
	case m == nil:
		return "", nil
	case m.GetConversation() != "":
		return m.GetConversation(), nil
	case m.GetExtendedTextMessage() != nil:
		x := m.GetExtendedTextMessage()
		return x.GetText(), x.GetContextInfo()
	case m.GetImageMessage() != nil:
		x := m.GetImageMessage()
		return x.GetCaption(), x.GetContextInfo()
	case m.GetVideoMessage() != nil:
		x := m.GetVideoMessage()
		return x.GetCaption(), x.GetContextInfo()
	case m.GetDocumentMessage() != nil:
		x := m.GetDocumentMessage()
		return x.GetCaption(), x.GetContextInfo()
	}
	return "", nil
}

// parseMessage maps a whatsmeow event to Incoming. ok=false means "skip". pn resolves a LID to a phone JID (may be nil).
func parseMessage(e *events.Message, self []types.JID, pn func(types.JID) (types.JID, bool)) (Incoming, bool) {
	if e == nil || e.Message == nil {
		return Incoming{}, false
	}
	chat := e.Info.Chat
	if chat.IsEmpty() || chat.User == "status" || chat.Server == types.BroadcastServer ||
		chat.Server == types.NewsletterServer || chat.Server == "bot" {
		return Incoming{}, false
	}
	m := e.Message
	if e.IsEdit || m.GetProtocolMessage() != nil || m.GetReactionMessage() != nil || m.GetEncReactionMessage() != nil {
		return Incoming{}, false
	}
	text, ci := extractText(m)
	if text == "" {
		return Incoming{}, false
	}
	group := e.Info.IsGroup || chat.Server == types.GroupServer
	resolve := func(j types.JID, alts ...types.JID) types.JID {
		j = j.ToNonAD()
		if j.Server != types.HiddenUserServer {
			return j
		}
		for _, a := range alts {
			if a.Server == types.DefaultUserServer {
				return a.ToNonAD()
			}
		}
		if pn != nil {
			if p, ok := pn(j); ok && !p.IsEmpty() {
				return p.ToNonAD()
			}
		}
		return j
	}
	in := Incoming{
		ID:     e.Info.ID,
		Group:  group,
		Text:   text,
		FromMe: e.Info.IsFromMe,
	}
	if group {
		in.Chat = chat.ToNonAD().String()
		in.Sender = resolve(e.Info.Sender, e.Info.SenderAlt).String()
	} else {
		c := resolve(chat, e.Info.SenderAlt, e.Info.RecipientAlt)
		in.Chat = c.String()
		in.Sender = in.Chat
		if e.Info.IsFromMe {
			in.Sender = resolve(e.Info.Sender, e.Info.SenderAlt).String()
		}
	}
	if ci != nil {
		for _, s := range ci.GetMentionedJID() {
			if j, err := types.ParseJID(s); err == nil && isSelf(j, self) {
				in.Mentioned = true
				break
			}
		}
		if p := ci.GetParticipant(); p != "" {
			if j, err := types.ParseJID(p); err == nil && isSelf(j, self) {
				in.ReplyToBot = true
			}
		}
		in.Forwarded = ci.GetIsForwarded() || ci.GetForwardingScore() > 0
	}
	return in, true
}
