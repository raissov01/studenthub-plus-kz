// Command social-seed imports the curated channels and posts of the social feed (docs/SOCIAL.md; the file format
// is in docs/api/social.md). It is idempotent: a second run adds nothing and only refreshes the text of the posts
// it already imported.
//
//	cd backend && DATABASE_URL=postgres://... go run ./cmd/social-seed [-file data/social_seed.json]
package main

import (
	"context"
	"flag"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/social"
)

func main() {
	file := flag.String("file", filepath.Join(config.Str("DATA_DIR", "data"), "social_seed.json"), "seed JSON")
	flag.Parse()
	raw, err := os.ReadFile(*file)
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	rep, err := social.ImportSeed(ctx, raw)
	if err != nil {
		log.Fatal(err)
	}
	for _, s := range rep.Skipped {
		log.Printf("skipped: %s", s)
	}
	log.Printf("social seed: %d channels, %d posts added, %d updated, %d skipped, %d older posts fingerprinted", rep.Channels, rep.Added, rep.Updated, len(rep.Skipped), rep.Fingerprinted)
}
