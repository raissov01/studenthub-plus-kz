// notebook-ingest: index library books for «Кітаптан сұра» ahead of the first question, and measure what indexing
// and a question cost (docs/NOTEBOOK.md). Books are the library's file ids (the "<id>_" prefix of the files in
// NOTEBOOK_LIBRARY_DIR); one book at a time.
//
//	go run ./cmd/notebook-ingest 147 25                                  # index (resumes, OCR pages cached)
//	go run ./cmd/notebook-ingest -ask "What is task 1?" -lang en 147     # + one question, its tokens and $
//	go run ./cmd/notebook-ingest -study summary:1-10 147                 # + a study output from pages 1–10
//	docker compose run --rm api /app/notebook-ingest 147                 # in production, the API image
//
// Env: DATABASE_URL, NOTEBOOK_LIBRARY_DIR, OPENAI_API_KEY (+ OPENAI_BASE_URL, OPENAI_MODEL, OPENAI_VISION_MODEL),
// NOTEBOOK_OCR_MAX_PAGES, NOTEBOOK_OCR_PAGES_PER_DAY. Prices per 1M tokens for the report: NOTEBOOK_PRICE_IN (0.40),
// NOTEBOOK_PRICE_OUT (1.60), NOTEBOOK_PRICE_EMBED (0.02) — gpt-4.1-mini and text-embedding-3-small list prices.
// Nothing secret is printed.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/notebook"
)

func price(key string, def float64) float64 {
	if v, err := strconv.ParseFloat(config.Str(key, ""), 64); err == nil {
		return v
	}
	return def
}

func cost(in, out, embed int) float64 {
	return (float64(in)*price("NOTEBOOK_PRICE_IN", 0.40) + float64(out)*price("NOTEBOOK_PRICE_OUT", 1.60) +
		float64(embed)*price("NOTEBOOK_PRICE_EMBED", 0.02)) / 1e6
}

func main() {
	question := flag.String("ask", "", "ask this question after indexing")
	lang := flag.String("lang", "kk", "answer language: kk | ru | en")
	studyArg := flag.String("study", "", "kind:from-to, e.g. summary:1-10, cards:5-8, quiz:3-12")
	flag.Parse()
	log.SetFlags(0)
	log.SetPrefix("notebook-ingest: ")
	if flag.NArg() == 0 {
		log.Fatal("give one or more library file ids")
	}
	if !chat.Ready() {
		log.Fatal("no OpenAI key is set: the notebook needs OPENAI_API_KEY (embeddings and page OCR run on OpenAI only, there is no fallback for them)")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	for _, file := range flag.Args() {
		id, title, err := notebook.LibraryBook(ctx, file)
		if err != nil {
			log.Fatalf("%s: %v", file, err)
		}
		fmt.Printf("== %s «%s» (row %d)\n", file, title, id)
		st, err := notebook.Ingest(ctx, id)
		if err != nil {
			log.Fatalf("%s: index: %v", file, err)
		}
		fmt.Printf("index: %d pages (%d text layer, %d OCR this run, %d without text), %d passages, %s\n",
			st.Pages, st.TextPages, st.OCRPages, st.OCRSkipped, st.Chunks, st.Took.Round(time.Second))
		fmt.Printf("index tokens: embed %d, OCR in %d / out %d → $%.4f\n", st.Embed.PromptTokens, st.OCR.PromptTokens,
			st.OCR.CompletionTokens, cost(st.OCR.PromptTokens, st.OCR.CompletionTokens, st.Embed.PromptTokens))
		if *question != "" {
			t0 := time.Now()
			ans, as, err := notebook.AskLibrary(ctx, file, *question, *lang)
			if err != nil {
				log.Fatalf("%s: ask: %v", file, err)
			}
			b, _ := json.MarshalIndent(map[string]any{"found": ans.Found, "text": ans.Text, "citations": ans.Citations}, "", "  ")
			fmt.Printf("ask (%s, best %.2f, %d passages): %s\n", time.Since(t0).Round(time.Millisecond), as.Best, as.Passages, b)
			fmt.Printf("ask tokens: embed %d, in %d / out %d → $%.5f\n", as.Embed.PromptTokens, as.Chat.PromptTokens,
				as.Chat.CompletionTokens, cost(as.Chat.PromptTokens, as.Chat.CompletionTokens, as.Embed.PromptTokens))
		}
		if *studyArg != "" {
			kind, rng, _ := strings.Cut(*studyArg, ":")
			a, b, _ := strings.Cut(rng, "-")
			from, _ := strconv.Atoi(a)
			to, _ := strconv.Atoi(b)
			if !notebook.StudyKinds[kind] || from < 1 || to < from {
				log.Fatalf("bad -study %q", *studyArg)
			}
			t0 := time.Now()
			out, u, err := notebook.StudyLibrary(ctx, file, kind, *lang, from, to, 8)
			if err != nil {
				log.Fatalf("%s: study: %v", file, err)
			}
			b2, _ := json.MarshalIndent(out, "", "  ")
			fmt.Printf("study (%s): %s\n", time.Since(t0).Round(time.Millisecond), b2)
			fmt.Printf("study tokens: in %d / out %d → $%.5f\n", u.PromptTokens, u.CompletionTokens, cost(u.PromptTokens, u.CompletionTokens, 0))
		}
	}
}
