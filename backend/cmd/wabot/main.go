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

	// per-chat ordering: a chat always hashes to the same worker
	queues := make([]chan Incoming, cfg.Workers)
	for i := range queues {
		queues[i] = make(chan Incoming, 64)
		go func(q chan Incoming) {
			for in := range q {
				handle(ctx, log, api, tr, tr.Enrich(in))
			}
		}(queues[i])
	}
	tr.OnMessage(func(in Incoming) {
		h := fnv.New32a()
		h.Write([]byte(in.Chat))
		select {
		case queues[int(h.Sum32())%len(queues)] <- in:
		default:
			log.Warn("queue full, message dropped", "chat", shortHash(in.Chat))
		}
	})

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
	case code = <-exit:
	}
	tr.Close()
	os.Exit(code)
}

func handle(ctx context.Context, log *slog.Logger, api *API, tr Transport, in Incoming) {
	replies, err := api.Message(ctx, in, func(reply Reply) {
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
	for _, r := range replies {
		out := Outgoing{Text: r.Text, Document: r.Document, Audio: r.Audio}
		if r.Quote {
			out.QuoteID, out.QuoteSender, out.QuoteText = in.ID, in.Sender, in.Text
		}
		if out.Text == "" && out.Document == nil && out.Audio == nil {
			continue
		}
		if err := tr.Send(ctx, in.Chat, out); err != nil {
			log.Warn("send failed", "chat", shortHash(in.Chat), "err", err)
		}
	}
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
