package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

// logKey keys shortHash; set once at startup from WA_BOT_SECRET (setLogKey). Unset = empty key.
var logKey atomic.Pointer[[]byte]

// deriveLogKey derives the log-hash key from the shared secret.
func deriveLogKey(secret string) []byte {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte("siva-wa-log"))
	return m.Sum(nil)
}

func setLogKey(k []byte) { logKey.Store(&k) }

// shortHash is the only form in which a chat id may appear in logs: keyed HMAC-SHA256 (a bare hash of a phone number
// is brute-forceable), first 12 bytes in hex.
func shortHash(s string) string {
	var key []byte
	if k := logKey.Load(); k != nil {
		key = *k
	}
	m := hmac.New(sha256.New, key)
	m.Write([]byte(s))
	return hex.EncodeToString(m.Sum(nil)[:12])
}

// maxMessageAge: older messages (the offline backlog after a restart) are not answered.
const maxMessageAge = 5 * time.Minute

// isStale reports whether a message sent at ts is too old to answer. A zero ts is treated as fresh.
func isStale(ts, now time.Time) bool {
	return !ts.IsZero() && now.Sub(ts) > maxMessageAge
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
	audio := m.GetAudioMessage() // voice notes: transcribed later by Enrich when addressed (voice.go)
	if audio != nil && ci == nil {
		ci = audio.GetContextInfo()
	}
	if text == "" && m.GetDocumentMessage() == nil && m.GetImageMessage() == nil && (audio == nil || !topts.VoiceIn) {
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
		ID:            e.Info.ID,
		Group:         group,
		Text:          text,
		FromMe:        e.Info.IsFromMe,
		HasAttachment: group && (m.GetImageMessage() != nil || m.GetVideoMessage() != nil || m.GetDocumentMessage() != nil),
	}
	if !group && m.GetDocumentMessage() != nil {
		doc := m.GetDocumentMessage()
		in.Document = &Document{FileName: doc.GetFileName(), Mime: doc.GetMimetype()}
		in.documentMessage = doc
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
		// the text of someone else's message; a reply to the bot's own message needs no quote (the bot has it in its history)
		if q := ci.GetQuotedMessage(); q != nil && !in.ReplyToBot {
			qt, _ := extractText(q)
			in.QuotedText = clipQuoted(qt)
		}
	}
	addressed := in.Mentioned || in.ReplyToBot || imageCaptionAddressed(text)
	if image := m.GetImageMessage(); image != nil && (!group || (addressed && !in.Forwarded && !in.FromMe)) {
		in.imageMessage = image
		in.Document = &Document{FileName: "photo.jpg", Mime: image.GetMimetype()}
	}
	// a voice note has no text to carry the name, so in a group only a mention or a reply to the bot addresses it
	if audio != nil && topts.VoiceIn && !in.FromMe && (!group || ((in.Mentioned || in.ReplyToBot) && !in.Forwarded)) {
		in.audioMessage = audio
	}
	if text == "" && in.Document == nil && in.audioMessage == nil {
		return Incoming{}, false
	}
	return in, true
}

// Keep the transport gate narrow; the API repeats the authoritative addressing check.
var imageCaptionTrigger = regexp.MustCompile(`(?i)^[^\p{L}\p{N}]*[сsc]{1,2}[иіiı]{1,2}[вvb]{1,2}[аaα]{1,2}(?:[ \n\t,:;!.?\-–—…»"')]|$)`)

func imageCaptionAddressed(text string) bool {
	for _, r := range text {
		if unicode.IsControl(r) && r != '\t' && r != '\n' && r != '\r' {
			return false // reject malformed captions before an unrequested media download
		}
	}
	return imageCaptionTrigger.MatchString(strings.ReplaceAll(text, "\r\n", "\n"))
}

// clipQuoted keeps at most 500 characters of the quoted text, without control characters.
func clipQuoted(s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' {
			return -1
		}
		return r
	}, s))
	if r := []rune(s); len(r) > 500 {
		s = string(r[:500])
	}
	return s
}
