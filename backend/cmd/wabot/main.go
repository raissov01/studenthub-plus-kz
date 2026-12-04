package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"hash/fnv"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"strconv"
	"sync"
	"syscall"
	"time"

	_ "modernc.org/sqlite"
)

type config struct {
	APIURL, Secret, DataDir, BotName string
	OutboxEvery                      time.Duration
	LogQR                            bool
	Workers                          int
}

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func loadConfig() (config, error) {
	c := config{
		APIURL: envOr("WA_API_URL", "http://api:8110"), Secret: os.Getenv("WA_BOT_SECRET"),
		DataDir: envOr("WA_DATA_DIR", "/data"), LogQR: os.Getenv("WA_LOG_QR") != "false", BotName: envOr("WA_BOT_NAME", "SIVA"),
	}
	if len(c.Secret) < 32 {
		return c, fmt.Errorf("WA_BOT_SECRET is required and must be at least 32 characters")
	}
	secs := 20
	if v := os.Getenv("WA_OUTBOX_SECONDS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return c, fmt.Errorf("WA_OUTBOX_SECONDS is not a number")
		}
		secs = n
	}
	if secs < 5 {
		secs = 5
	}
	c.OutboxEvery = time.Duration(secs) * time.Second
	c.Workers = 4
	if v := os.Getenv("WA_WORKERS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return c, fmt.Errorf("WA_WORKERS must be a positive number")
		}
		c.Workers = n
	}
	return c, nil
}

func main() {
	selftest := flag.Bool("selftest", false, "validate the configuration and exit")
	flag.Parse()
	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintln(os.Stderr, "wabot:", err)
		os.Exit(2)
	}
	if *selftest {
		fmt.Println("wabot: config ok")
		return
	}
	setLogKey(deriveLogKey(cfg.Secret))
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(100 << 20)
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	exit := make(chan int, 1)
	var tr Transport
	wa, err := NewWA(ctx, cfg.DataDir, cfg.BotName, cfg.LogQR, log, func(code int) {
		select {
		case exit <- code:
		default:
		}
	})
	if err != nil {
		log.Error("init failed", "err", err)
		os.Exit(1)
	}
	tr = wa
	topts = loadTransportOpts()
	if os.Getenv("WA_VOICE_IN") != "" && envBool("WA_VOICE_IN", true) && !topts.VoiceIn {
		log.Warn("WA_VOICE_IN is on but OPENAI_API_KEY is missing: voice notes stay ignored")
	}
	if topts.VoiceIn {
		stt := NewSTT(topts.OpenAIBase, topts.OpenAIKey, topts.VoiceModel)
		stt.Prompt = envOr("WA_VOICE_PROMPT", defaultVoicePrompt)
		wa.SetVoice(stt, newVoiceQuota(topts.VoiceDailyPerUser, topts.VoiceDailyGlobal))
	}
	log.Info("transport options", "debounce_ms", topts.Debounce.Milliseconds(), "typing", topts.Typing, "read", topts.Read, "split", topts.Split, "ack", topts.AckMode, "voice", topts.VoiceIn)
	api := NewAPI(cfg.APIURL, cfg.Secret)

	var goneInFlight sync.Map
	reportGone := func(chat string) {
		if _, pending := goneInFlight.LoadOrStore(chat, struct{}{}); pending {
			return
		}
		go func() {
			defer goneInFlight.Delete(chat)
			handleGone(ctx, log, api, chat)
		}()
	}
	tr.OnGone(reportGone)
	tr.OnJoined(func(chat string) { go handleJoined(ctx, log, api, chat) })

	// per-chat ordering: a chat always hashes to the same worker. Handlers get their own context so a graceful
	// shutdown can still finish (and flush) what is in flight; hcancel cuts them after the grace period.
	hctx, hcancel := context.WithCancel(context.WithoutCancel(ctx))
	defer hcancel()
	var inflight sync.WaitGroup
	type job struct {
		in Incoming
		wk *work
	}
	queues := make([]chan job, cfg.Workers)
	for i := range queues {
		queues[i] = make(chan job, 64)
		go func(q chan job) {
			for j := range q {
				handleQueued(hctx, log, api, tr, j.in, j.wk)
				inflight.Done()
			}
		}(queues[i])
	}
	enqueue := func(in Incoming, wk *work) {
		h := fnv.New32a()
		h.Write([]byte(in.Chat))
		inflight.Add(1)
		select {
		case queues[int(h.Sum32())%len(queues)] <- job{in, wk}:
		default:
			inflight.Done()
			wk.Finish()
			log.Warn("queue full, message dropped", "chat", shortHash(in.Chat))
		}
	}
	deb := newDebouncer(topts.Debounce, enqueue,
		func(in Incoming) *work { return startWork(hctx, log, tr, in) },
		func(wk *work, in Incoming) { go wk.Extra(hctx, in) })
	tr.OnMessage(deb.Add)

	if err := tr.Start(ctx); err != nil && ctx.Err() == nil {
		log.Error("start failed", "err", err)
		os.Exit(1)
	}
	log.Info("wabot started", "workers", cfg.Workers)
	go outboxLoop(ctx, log, api, tr, cfg.OutboxEvery)

	code := 0
	select {
	case <-ctx.Done():
		log.Info("shutting down")
		deb.FlushAll() // messages waiting in a debounce window were already acknowledged to WhatsApp: do not lose them
		done := make(chan struct{})
		go func() { inflight.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(7 * time.Second):
			log.Warn("shutdown grace expired with work in flight")
		}
	case code = <-exit:
	}
	hcancel()
	tr.Close()
	os.Exit(code)
}

// handleQueued is the worker entry: presence starts before Enrich so a slow voice transcription already shows
// «typing…», then the enriched message goes through handleWith.
func handleQueued(ctx context.Context, log *slog.Logger, api *API, tr Transport, in Incoming, wk *work) {
	if wk == nil {
		wk = startWork(ctx, log, tr, in)
	}
	defer wk.Finish()
	handleWith(ctx, log, api, tr, tr.Enrich(in), wk)
}

func handle(ctx context.Context, log *slog.Logger, api *API, tr Transport, in Incoming) {
	wk := startWork(ctx, log, tr, in)
	defer wk.Finish()
	handleWith(ctx, log, api, tr, in, wk)
}

func handleWith(ctx context.Context, log *slog.Logger, api *API, tr Transport, in Incoming, wk *work) {
	if in.voiceErr != "" {
		// a voice note that could not be used gets one fixed line instead of silence
		if err := tr.Send(ctx, in.Chat, Outgoing{Text: voiceErrorText(in.voiceErr), QuoteID: quoteIf(in.Group, in.ID), QuoteSender: quoteIf(in.Group, in.Sender), QuoteText: quoteIf(in.Group, "🎤")}); err != nil {
			log.Warn("voice notice failed", "chat", shortHash(in.Chat), "err", err)
		}
		return
	}
	replies, err := api.Message(ctx, in, func(reply Reply) {
		wk.Slow() // progress means long work: ack reaction right away
		if reply.Text == "" {
			return
		}
		sendCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := tr.Send(sendCtx, in.Chat, Outgoing{Text: reply.Text}); err != nil {
			log.Warn("progress send failed", "chat", shortHash(in.Chat), "err", err)
		}
	})
	if err != nil {
		log.Warn("api message failed", "chat", shortHash(in.Chat), "err", err)
		return
	}
	reaction := ""
	textFailed := false // a text that did not go (or a cancelled send): no sticker after it, no reaction for the turn
	defer func() {
		// after the text, so a failed reaction never costs the answer; with presence work Finish sends it last. It goes
		// on in, the message the reply quotes (the last one of a merged window).
		if reaction != "" && !textFailed && !wk.SetReaction(in, reaction) {
			sendReaction(ctx, log, tr, in, reaction)
		}
	}()
	for _, r := range replies {
		if reaction == "" && r.Reaction != "" {
			if reactionAllowed(r.Reaction) {
				reaction = r.Reaction
			} else {
				log.Warn("reaction refused", "chat", shortHash(in.Chat), "kind", "invalid")
			}
		}
		quote := func(out *Outgoing) {
			if r.Quote {
				out.QuoteID, out.QuoteSender, out.QuoteText = in.ID, in.Sender, in.Text
			}
		}
		if r.Text == "" && r.Document == nil && r.Audio == nil && r.Video == nil && r.Sticker == nil {
			continue
		}
		parts := []string{r.Text}
		if topts.Split && !in.Group && r.Document == nil && r.Audio == nil && r.Video == nil {
			parts = splitBubbles(r.Text)
		}
		if r.Text == "" && r.Document == nil && r.Audio == nil && r.Video == nil {
			parts = nil // a sticker-only reply
		}
		for i, part := range parts {
			out := Outgoing{Text: part, Document: r.Document, Audio: r.Audio, Video: r.Video}
			if i == 0 {
				quote(&out) // only the first bubble quotes the question
			} else {
				wk.Pulse(ctx)
				select {
				case <-time.After(bubbleGap()):
				case <-ctx.Done():
					textFailed = true
					return
				}
			}
			if err := tr.Send(ctx, in.Chat, out); err != nil {
				if out.Video != nil && out.Text != "" {
					// the video did not go: the plain answer goes instead (the API's 6-hour mark already counts it)
					log.Warn("video send failed", "chat", shortHash(in.Chat), "key", out.Video.Key, "kind", videoErrKind(err))
					fallback := Outgoing{Text: out.Text, QuoteID: out.QuoteID, QuoteSender: out.QuoteSender, QuoteText: out.QuoteText}
					if err := tr.Send(ctx, in.Chat, fallback); err != nil {
						log.Warn("send failed", "chat", shortHash(in.Chat), "err", err)
						textFailed = true
					}
					break
				}
				log.Warn("send failed", "chat", shortHash(in.Chat), "err", err)
				textFailed = true
				break
			}
		}
		if r.Sticker != nil && !textFailed {
			// after the text, never retried; a failure costs only the sticker
			out := Outgoing{Sticker: r.Sticker}
			if len(parts) == 0 {
				quote(&out) // a sticker-only reply quotes the question (groups); after a text the text already does
			}
			if err := tr.Send(ctx, in.Chat, out); err != nil {
				log.Warn("sticker send failed", "chat", shortHash(in.Chat), "key", r.Sticker.Key, "kind", stickerErrKind(err))
			}
		}
	}
}

func quoteIf(group bool, v string) string {
	if group {
		return v
	}
	return ""
}

func outboxLoop(ctx context.Context, log *slog.Logger, api *API, tr Transport, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if !tr.Connected() {
			continue
		}
		msgs, err := api.Outbox(ctx)
		if err != nil {
			log.Warn("outbox failed", "err", err)
			continue
		}
		var sent []string
		for _, m := range msgs {
			err := tr.Send(ctx, m.Chat, Outgoing{ID: m.ID, Text: m.Text, Document: m.Document})
			if err == nil {
				if m.ID != "" {
					sent = append(sent, m.ID)
				}
			} else {
				log.Warn("outbox send failed", "chat", shortHash(m.Chat), "err", err)
			}
		}
		if len(sent) > 0 {
			if err := api.Ack(ctx, sent); err != nil {
				log.Warn("outbox ack failed", "err", err)
			}
		}
	}
}

func handleGone(ctx context.Context, log *slog.Logger, api *API, chat string) {
	for attempt := 0; attempt < 3 && ctx.Err() == nil; attempt++ {
		err := api.Gone(ctx, chat)
		if err == nil {
			log.Info("reported group gone", "chat", shortHash(chat))
			return
		}
		log.Warn("gone report failed", "chat", shortHash(chat), "err", err)
		var status goneStatusError
		if attempt == 2 || (errors.As(err, &status) && status < 500 && status != http.StatusRequestTimeout && status != http.StatusTooManyRequests) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Duration(attempt+1) * time.Second):
		}
	}
}

// The API persists the welcome before returning 200, so transient request failures are safe to retry.
func handleJoined(ctx context.Context, log *slog.Logger, api *API, chat string) {
	for attempt := 0; attempt < 3; attempt++ {
		cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		_, err := api.Message(cctx, Incoming{Chat: chat, Group: true, Joined: true})
		cancel()
		if err == nil {
			log.Info("group introduction queued", "chat", shortHash(chat))
			return
		}
		log.Warn("group introduction request failed", "chat", shortHash(chat), "err", err)
		if attempt == 2 {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Duration(attempt+1) * time.Second):
		}
	}
}

// stickerErrKind names a failed sticker send without its data or connection details.
func stickerErrKind(err error) string {
	switch {
	case errors.Is(err, errStickerInvalid):
		return "invalid"
	case errors.Is(err, errStickerUpload):
		return "upload"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return "timeout"
	}
	return "send"
}

// videoErrKind names a failed video send without its data or connection details.
func videoErrKind(err error) string {
	switch {
	case errors.Is(err, errVideoInvalid):
		return "invalid"
	case errors.Is(err, errVideoUpload):
		return "upload"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return "timeout"
	}
	return "send"
}
