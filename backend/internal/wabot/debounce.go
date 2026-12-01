package wabot

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
)

// Messages one person sends in a quick row («сәлем» · «ертең кесте» · «қанша?») are one request: they are merged into a
// single turn when the person has been quiet for WA_DEBOUNCE_MS (default 0 = off; the transport worker feeds a chat one message at a time, so the API cannot see a quick row. The transport agent owns debouncing). Every new message
// restarts the wait; only the last one proceeds, carrying the earlier texts. In a group only messages addressed to the bot
// are held. Attachments, forwarded messages and exact menu commands are never delayed.

type debounceEntry struct {
	texts []string
	gen   uint64
}

var debouncer = struct {
	sync.Mutex
	items map[string]*debounceEntry
	next  uint64
}{items: map[string]*debounceEntry{}}

func debounceWindow() time.Duration {
	return time.Duration(max(0, config.Int("WA_DEBOUNCE_MS", 0))) * time.Millisecond
}

// debounceMessages returns the message to process; ok false means this message was merged into a later one.
func debounceMessages(ctx context.Context, s Settings, in Incoming) (Incoming, bool) {
	win := debounceWindow()
	if win == 0 || in.Document != nil || in.Forwarded || in.FromMe {
		return in, true
	}
	text := strings.TrimSpace(in.Text)
	if text == "" || exactAgentCommand(Normalize(text)) || (isLiteralVoice(text)) {
		return in, true
	}
	if in.Group {
		if _, addressed := Addressed(in.Text, in.Mentioned, in.ReplyToBot); !addressed {
			return in, true
		}
	}
	key := in.Chat + "|" + in.Sender
	debouncer.Lock()
	e := debouncer.items[key]
	if e == nil {
		e = &debounceEntry{}
		debouncer.items[key] = e
	}
	debouncer.next++
	e.gen = debouncer.next
	mine := e.gen
	e.texts = append(e.texts, in.Text)
	debouncer.Unlock()
	select {
	case <-time.After(win):
	case <-ctx.Done():
	}
	debouncer.Lock()
	defer debouncer.Unlock()
	if e.gen != mine {
		return in, false
	}
	texts := e.texts
	delete(debouncer.items, key)
	if len(texts) > 1 {
		merged := strings.Join(texts, "\n")
		if len([]rune(merged)) > 8000 {
			merged = string([]rune(merged)[:8000])
		}
		in.Text = merged
	}
	return in, true
}
