package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestLiveSTT checks the real transcription API on prepared samples: WA_LIVE_STT_DIR holds sNN.ogg + sNN.txt (the
// expected phrase). It is skipped unless the directory and OPENAI_API_KEY are set; it never runs in CI.
func TestLiveSTT(t *testing.T) {
	dir, key := os.Getenv("WA_LIVE_STT_DIR"), os.Getenv("OPENAI_API_KEY")
	if dir == "" || key == "" {
		t.Skip("live STT check not requested")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.ogg"))
	stt := NewSTT("https://api.openai.com/v1", key, envOr("WA_VOICE_MODEL", "gpt-4o-mini-transcribe"))
	stt.Prompt = envOr("WA_VOICE_PROMPT", defaultVoicePrompt)
	for _, f := range files {
		audio, _ := os.ReadFile(f)
		want, _ := os.ReadFile(strings.TrimSuffix(f, ".ogg") + ".txt")
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		start := time.Now()
		got, err := stt.Transcribe(ctx, audio, "audio/ogg; codecs=opus")
		cancel()
		t.Logf("%s %dms err=%v\n  want: %s\n  got:  %s", filepath.Base(f), time.Since(start).Milliseconds(), err, strings.TrimSpace(string(want)), cleanTranscript(got))
	}
}
