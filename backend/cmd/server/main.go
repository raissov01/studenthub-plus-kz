// Command server runs the API locally on :8080 (next dev proxies /api/* here).
package main

import (
	"context"
	"log"
	"net/http"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/clubs"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/server"
)

func main() {
	addr := config.Str("API_ADDR", ":8080")
	// CLUBS_SEED=1: import the verified KazATU clubs once (idempotent, keyed by seed_key; docs/clubs-seed.md)
	if config.Bool("CLUBS_SEED", false) {
		if n, err := clubs.Seed(context.Background()); err != nil {
			log.Printf("clubs seed: %v", err)
		} else {
			log.Printf("clubs seed: %d added", n)
		}
	}
	log.Printf("api listening on %s", addr)
	server.StartBackground(context.Background())
	// Slow-client limits (docs/SECURITY.md H2). The request-body deadline is per route (server.bodyDeadline);
	// no WriteTimeout: AI answers and the WhatsApp NDJSON stream write late, live quiz is a WebSocket.
	srv := &http.Server{
		Addr:              addr,
		Handler:           server.Handler(),
		ReadHeaderTimeout: time.Duration(config.Int("API_READ_HEADER_TIMEOUT_MS", 10000)) * time.Millisecond,
		IdleTimeout:       time.Duration(config.Int("API_IDLE_TIMEOUT_MS", 120000)) * time.Millisecond,
		MaxHeaderBytes:    64 << 10,
	}
	log.Fatal(srv.ListenAndServe())
}
