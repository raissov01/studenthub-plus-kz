package main

import (
	"strings"
	"sync"
	"time"
)

// Transport-side debounce. A student often sends one thought as several short messages. The API is called once per
// message and the transport waits for each reply, so merging has to happen here, before the per-chat queue.
//
// The window is adaptive so urgent single messages are barely delayed: the first message waits ~initial (1.2 s);
// every further message from the same sender in the same chat extends the wait to now+initial, but never beyond
// hard (2.5 s) after the first message. Only plain text merges. Media, voice, documents, quotes, forwards and (in
// groups) anything not addressed to the bot close the window and go through on their own, in arrival order.
//
// A message sitting in the window was already acknowledged to WhatsApp, which will not redeliver it: on a graceful
// shutdown FlushAll hands every pending window to the workers; a hard kill can lose at most one window (<= hard).

const (
	debounceMaxParts = 8
	debounceMaxRunes = 3000
)

// mergeable: plain text addressed to the bot that stands on its own.
func mergeable(in Incoming) bool {
	if in.Text == "" || in.Document != nil || in.audioMessage != nil || in.HasAttachment || in.quoted ||
		in.Forwarded || in.FromMe || in.Joined || in.ReplyToBot || in.voiceErr != "" {
		return false
	}
	return !in.Group || in.Mentioned || imageCaptionAddressed(in.Text)
}

type pendingWindow struct {
	ins   []Incoming
	wk    *work
	first time.Time
	timer *time.Timer
	runes int
}

type debouncer struct {
	initial, hard time.Duration
	enqueue       func(in Incoming, wk *work) // hands one (possibly merged) message to the chat's worker
	start         func(in Incoming) *work     // presence for the first message of a window (typing at once)
	more          func(wk *work, in Incoming) // read receipt for the following messages of a window

	mu   sync.Mutex
	pend map[string]*pendingWindow
}

func newDebouncer(hard time.Duration, enqueue func(Incoming, *work), start func(Incoming) *work, more func(*work, Incoming)) *debouncer {
	initial := hard * 12 / 25 // 2.5 s -> 1.2 s
	return &debouncer{initial: initial, hard: hard, enqueue: enqueue, start: start, more: more, pend: map[string]*pendingWindow{}}
}

func debounceKey(in Incoming) string { return in.Chat + "|" + in.Sender }

// Add is called from the transport event handler in arrival order; it never blocks.
func (d *debouncer) Add(in Incoming) {
	key := debounceKey(in)
	if d.hard <= 0 || !mergeable(in) {
		// an unaddressed group message is not part of any conversation with the bot: it must not close a window
		if !(in.Group && !in.Mentioned && !in.ReplyToBot && !imageCaptionAddressed(in.Text)) {
			d.mu.Lock()
			d.flushLocked(key)
			d.mu.Unlock()
		}
		d.enqueue(in, nil)
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	p := d.pend[key]
	if p == nil {
		p = &pendingWindow{first: time.Now(), wk: d.start(in)}
		d.pend[key] = p
		p.timer = time.AfterFunc(d.initial, func() { d.fire(key, p) })
	} else {
		p.timer.Stop()
		if d.more != nil {
			d.more(p.wk, in)
		}
		wait := min(d.initial, max(time.Until(p.first.Add(d.hard)), 0))
		p.timer = time.AfterFunc(wait, func() { d.fire(key, p) })
	}
	p.ins = append(p.ins, in)
	p.runes += len([]rune(in.Text))
	if len(p.ins) >= debounceMaxParts || p.runes >= debounceMaxRunes {
		d.flushLocked(key)
	}
}

func (d *debouncer) fire(key string, p *pendingWindow) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.pend[key] == p { // a stale timer (the window was extended or already flushed) does nothing
		d.flushLocked(key)
	}
}

func (d *debouncer) flushLocked(key string) {
	p := d.pend[key]
	if p == nil {
		return
	}
	delete(d.pend, key)
	p.timer.Stop()
	d.enqueue(mergeIncoming(p.ins), p.wk)
}

// FlushAll releases every open window at once (graceful shutdown).
func (d *debouncer) FlushAll() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for key := range d.pend {
		d.flushLocked(key)
	}
}

// mergeIncoming joins the texts with newlines; the result takes the last message's identity (it is what the reply
// quotes) and keeps the first message's sender lookup ids.
func mergeIncoming(ins []Incoming) Incoming {
	if len(ins) == 1 {
		return ins[0]
	}
	out := ins[len(ins)-1]
	texts := make([]string, 0, len(ins))
	for _, in := range ins {
		texts = append(texts, in.Text)
		out.Mentioned = out.Mentioned || in.Mentioned
	}
	out.Text = strings.Join(texts, "\n")
	out.senderIDs = ins[0].senderIDs
	return out
}
