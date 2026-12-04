package main

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"strings"
	"sync"
	"time"
)

// Presencer is the optional transport capability behind typing / read receipts / reactions. Transports (and test
// doubles) that do not implement it simply get none of these features.
type Presencer interface {
	Typing(ctx context.Context, in Incoming, on bool) error
	MarkRead(ctx context.Context, in Incoming) error
	// React sets an emoji reaction on the incoming message; "" removes it.
	React(ctx context.Context, in Incoming, emoji string) error
}

// workEligible: only messages the bot will actually process get presence signals. In a group that is a message
// addressed to the bot (mention / reply / «Сива» first word); anything else would reveal the bot reads the group.
func workEligible(in Incoming) bool {
	if in.FromMe || in.Joined || in.ID == "" {
		return false
	}
	if !in.Group {
		return true
	}
	return !in.Forwarded && (in.Mentioned || in.ReplyToBot || imageCaptionAddressed(in.Text))
}

// work tracks the visible "the bot is busy" state for one incoming message.
type work struct {
	p      Presencer
	log    *slog.Logger
	in     Incoming
	done   chan struct{}
	wg     sync.WaitGroup
	ackNow chan struct{}

	mu       sync.Mutex
	typing   bool
	reacted  bool
	finished bool
	final    string   // the reply's reaction: Finish sends it instead of clearing the ack
	finalIn  Incoming // the message it goes on (the last of a merged window; w.in is the first)
}

var noWork = &work{}

// startWork begins read receipt + typing (+ ack timer) in the background. It never blocks the message path.
func startWork(ctx context.Context, log *slog.Logger, tr Transport, in Incoming) *work {
	p, ok := tr.(Presencer)
	if !ok || !(topts.Typing || topts.Read || topts.AckMode != ackOff) || !workEligible(in) {
		return noWork
	}
	w := &work{p: p, log: log, in: in, done: make(chan struct{}), ackNow: make(chan struct{}, 1)}
	w.wg.Add(1)
	go w.run(ctx)
	return w
}

func (w *work) call(ctx context.Context, what string, f func(context.Context) error) bool {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := f(cctx); err != nil {
		w.log.Debug("presence call failed", "what", what, "chat", shortHash(w.in.Chat), "err", err)
		return false
	}
	return true
}

func (w *work) run(ctx context.Context) {
	defer w.wg.Done()
	if topts.Read {
		w.call(ctx, "read", func(c context.Context) error { return w.p.MarkRead(c, w.in) })
	}
	if topts.Typing {
		w.setTyping(ctx)
	}
	var tick <-chan time.Time
	if topts.Typing && topts.TypingEvery > 0 {
		t := time.NewTicker(topts.TypingEvery)
		defer t.Stop()
		tick = t.C
	}
	var ack <-chan time.Time
	if topts.AckMode != ackOff {
		t := time.NewTimer(topts.AckAfter)
		defer t.Stop()
		ack = t.C
	}
	var stopTyping <-chan time.Time
	if topts.TypingMax > 0 {
		t := time.NewTimer(topts.TypingMax)
		defer t.Stop()
		stopTyping = t.C
	}
	for {
		select {
		case <-w.done:
			return
		case <-ctx.Done():
			return
		case <-tick:
			w.setTyping(ctx)
		case <-stopTyping:
			tick = nil // a stuck request must not show «typing…» forever
		case <-ack:
			ack = nil
			w.react(ctx)
		case <-w.ackNow:
			ack = nil
			w.react(ctx)
		}
	}
}

func (w *work) setTyping(ctx context.Context) {
	if w.call(ctx, "typing", func(c context.Context) error { return w.p.Typing(c, w.in, true) }) {
		w.mu.Lock()
		w.typing = true
		w.mu.Unlock()
	}
}

func (w *work) react(ctx context.Context) {
	if w.call(ctx, "react", func(c context.Context) error { return w.p.React(c, w.in, "👀") }) {
		w.mu.Lock()
		w.reacted = true
		w.mu.Unlock()
	}
}

// Extra sends the read receipt for a further message merged into the same request.
func (w *work) Extra(ctx context.Context, in Incoming) {
	if w == nil || w.p == nil || !topts.Read || in.ID == "" {
		return
	}
	w.call(ctx, "read", func(c context.Context) error { return w.p.MarkRead(c, in) })
}

// Pulse re-shows «typing…» (a delivered bubble clears it on the recipient's side).
func (w *work) Pulse(ctx context.Context) {
	if w == nil || w.p == nil || !topts.Typing {
		return
	}
	w.setTyping(ctx)
}

// Slow is called when the API reports long work (progress frame): the ack reaction goes up at once.
func (w *work) Slow() {
	if w == nil || w.p == nil || topts.AckMode == ackOff {
		return
	}
	select {
	case w.ackNow <- struct{}{}:
	default:
	}
}

// Finish stops typing and clears (or completes) the ack reaction. Safe to call on noWork and more than once.
func (w *work) Finish() {
	if w == nil || w.p == nil {
		return
	}
	w.mu.Lock()
	if w.finished {
		w.mu.Unlock()
		return
	}
	w.finished = true
	w.mu.Unlock()
	close(w.done)
	w.wg.Wait()
	// the parent context may be cancelled at shutdown; cleanup gets its own short deadline
	ctx := context.Background()
	w.mu.Lock()
	typing, reacted, final, finalIn := w.typing, w.reacted, w.final, w.finalIn
	w.mu.Unlock()
	if typing {
		w.call(ctx, "paused", func(c context.Context) error { return w.p.Typing(c, w.in, false) })
	}
	if final != "" {
		// the ack timer is stopped: the reply's emoji is set now, and on the ack's own message nothing clears it later
		cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := w.p.React(cctx, finalIn, final)
		cancel()
		if err != nil {
			w.log.Warn("reaction failed", "chat", shortHash(w.in.Chat), "kind", reactErrKind(err))
		} else if finalIn.ID == w.in.ID {
			return // it replaced the ack
		}
	}
	if reacted {
		emoji := ""
		if topts.AckMode == ackDone {
			emoji = "✅"
		}
		w.call(ctx, "unreact", func(c context.Context) error { return w.p.React(c, w.in, emoji) })
	}
}

// SetReaction hands the reply's reaction for message in to Finish, which sends it after stopping the ack timer (the 👀
// removal cannot wipe it). False when no presence work runs (noWork, or already finished): the caller sends it itself.
func (w *work) SetReaction(in Incoming, emoji string) bool {
	if w == nil || w.p == nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.finished {
		return false
	}
	w.final, w.finalIn = emoji, in
	return true
}

// reactionEmojis mirrors the API's allow-list (backend/internal/wabot/reaction.go); anything else is never sent.
var reactionEmojis = map[string]bool{"👍": true, "❤️": true, "🙏": true, "😂": true, "🔥": true, "🎉": true, "👌": true, "😢": true}

func reactionAllowed(emoji string) bool { return reactionEmojis[emoji] }

// sendReaction puts the reply's reaction on the incoming message when no presence work runs. A transport without
// reactions skips it; a failure is logged by kind only.
func sendReaction(ctx context.Context, log *slog.Logger, tr Transport, in Incoming, emoji string) {
	p, ok := tr.(Presencer)
	if !ok || in.ID == "" {
		return
	}
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := p.React(cctx, in, emoji); err != nil {
		log.Warn("reaction failed", "chat", shortHash(in.Chat), "kind", reactErrKind(err))
	}
}

// reactErrKind names a failed reaction without its details.
func reactErrKind(err error) string {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return "timeout"
	}
	return "send"
}

// ---- splitting a long reply into a few bubbles ----

const (
	splitMinRunes  = 600 // shorter replies always stay one message
	splitMaxBubble = 3
)

// bubbleGap is the pause between bubbles of one reply (0.6-1.2 s); replaced in tests.
var bubbleGap = func() time.Duration {
	return 600*time.Millisecond + time.Duration(rand.Int64N(int64(600*time.Millisecond)))
}

func isListLine(l string) bool {
	t := strings.TrimLeft(l, " \t")
	if t == "" {
		return false
	}
	if strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "* ") || strings.HasPrefix(t, "• ") || strings.HasPrefix(t, "> ") {
		return true
	}
	i := 0
	for i < len(t) && t[i] >= '0' && t[i] <= '9' {
		i++
	}
	return i > 0 && i < len(t) && (t[i] == '.' || t[i] == ')') && i+1 < len(t) && t[i+1] == ' '
}

// paragraphs splits at blank lines outside code fences, then glues back what must stay together: a list (or any
// paragraph starting with a list line) to the paragraph before it, a paragraph after one ending in «:» to its intro.
func paragraphs(text string) []string {
	var raw []string
	var cur []string
	inCode := false
	flush := func() {
		if len(cur) > 0 {
			raw = append(raw, strings.Join(cur, "\n"))
			cur = nil
		}
	}
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			inCode = !inCode
			cur = append(cur, l)
			continue
		}
		if !inCode && strings.TrimSpace(l) == "" {
			flush()
			continue
		}
		cur = append(cur, l)
	}
	flush()
	var out []string
	for _, p := range raw {
		first := strings.SplitN(p, "\n", 2)[0]
		if n := len(out); n > 0 && (isListLine(first) || strings.HasSuffix(strings.TrimSpace(out[n-1]), ":") || strings.HasPrefix(strings.TrimSpace(p), "```")) {
			out[n-1] += "\n\n" + p
			continue
		}
		out = append(out, p)
	}
	return out
}

// splitBubbles cuts a long reply into at most splitMaxBubble parts on paragraph boundaries, keeping the order and
// never cutting a list or a code block. A reply that is short or has a single paragraph is returned whole.
func splitBubbles(text string) []string {
	total := len([]rune(text))
	if total < splitMinRunes {
		return []string{text}
	}
	paras := paragraphs(text)
	if len(paras) < 2 {
		return []string{text}
	}
	n := min(splitMaxBubble, (total+splitMinRunes-1)/splitMinRunes, len(paras))
	target := total / n
	var out []string
	var cur []string
	size := 0
	for i, p := range paras {
		pl := len([]rune(p)) + 2
		// close the bubble before p when that lands nearer to the target size, while enough paragraphs remain
		if len(cur) > 0 && len(out) < n-1 && size+pl/2 >= target && len(paras)-i >= n-1-len(out) {
			out = append(out, strings.Join(cur, "\n\n"))
			cur, size = nil, 0
		}
		cur = append(cur, p)
		size += pl
	}
	if len(cur) > 0 {
		out = append(out, strings.Join(cur, "\n\n"))
	}
	return out
}
