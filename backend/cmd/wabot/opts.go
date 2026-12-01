package main

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// transportOpts are the optional WhatsApp-UX features of the transport. The zero value (used by unit tests) has
// every feature off; loadTransportOpts returns the production defaults.
type transportOpts struct {
	Typing   bool // WA_TYPING: composing indicator while a message is processed
	Read     bool // WA_SEND_READ: blue ticks for processed messages only
	Split    bool // WA_SPLIT_REPLIES: long private replies go out as <= 3 bubbles
	VoiceIn  bool // WA_VOICE_IN: incoming voice notes are transcribed (needs OPENAI_API_KEY)
	AckMode  string
	Debounce time.Duration // WA_DEBOUNCE_MS: longest wait for follow-up messages (0 = off)
	AckAfter time.Duration // work longer than this gets the ack reaction

	TypingEvery time.Duration // composing refresh period
	TypingMax   time.Duration // never keep typing longer than this

	VoiceMaxSeconds   uint32
	VoiceDailyPerUser int
	VoiceDailyGlobal  int
	VoiceModel        string
	OpenAIKey         string
	OpenAIBase        string
}

// ack modes: "" (off), "remove" (👀 then removed), "done" (👀 then ✅)
const (
	ackOff    = ""
	ackRemove = "remove"
	ackDone   = "done"
)

// topts is set once at startup (setTransportOpts) before any message is handled.
var topts transportOpts

func envBool(k string, def bool) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(k))) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return def
}

func envInt(k string, def int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(os.Getenv(k))); err == nil && n >= 0 {
		return n
	}
	return def
}

func parseAckMode(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "1", "true", "yes", "on", "remove":
		return ackRemove
	case "done", "check":
		return ackDone
	}
	return ackOff // "0", "false", "off", anything unknown
}

func loadTransportOpts() transportOpts {
	o := transportOpts{
		Typing: envBool("WA_TYPING", true), Read: envBool("WA_SEND_READ", true), Split: envBool("WA_SPLIT_REPLIES", true),
		Debounce:    time.Duration(envInt("WA_DEBOUNCE_MS", 2500)) * time.Millisecond,
		AckMode:     parseAckMode(envOr("WA_ACK_REACTION", "remove")),
		AckAfter:    5 * time.Second,
		TypingEvery: 15 * time.Second, TypingMax: 3 * time.Minute,
		VoiceMaxSeconds:   uint32(envInt("WA_VOICE_MAX_SECONDS", 120)),
		VoiceDailyPerUser: envInt("WA_VOICE_DAILY", 20),
		VoiceDailyGlobal:  envInt("WA_VOICE_DAILY_GLOBAL", 500),
		VoiceModel:        envOr("WA_VOICE_MODEL", "gpt-4o-mini-transcribe"),
		OpenAIKey:         strings.TrimSpace(os.Getenv("OPENAI_API_KEY")),
		OpenAIBase:        envOr("OPENAI_BASE_URL", "https://api.openai.com/v1"),
	}
	// voice needs a key; with the flag on and no key the feature stays off (logged by main)
	o.VoiceIn = envBool("WA_VOICE_IN", true) && o.OpenAIKey != ""
	return o
}
