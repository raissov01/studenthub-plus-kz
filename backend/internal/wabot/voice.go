package wabot

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
)

const maxVoiceBytes = 2 << 20

var voiceHTTP = &http.Client{Timeout: 20 * time.Second}
var voiceBase = "https://api.elevenlabs.io/v1/text-to-speech/"
var voiceIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}$`)
var voiceCommand = regexp.MustCompile(`(?i)(дауыспен\s+(жауап\s+бер|айт|оқып\s+бер)|дауыстап\s+(айт|оқып\s+бер)|дауыстық\s+жауап(?:\s+бер)?|ответь\s+голосом|скажи\s+голосом|голосом\s+ответь|озвучь|reply\s+(?:with|by)\s+voice|answer\s+(?:with|by)\s+voice|read\s+aloud)`)
var voiceSendCommand = regexp.MustCompile(`(?i)(дауысты[қк]\s+(?:хабарлама|хабар)\s+(?:ж[іи]бер(?:ш[іи])?|жолда(?:шы)?)|(?:голосовое|голосовой|гс)\s+(?:сообщение\s+)?(?:ж[іи]бер(?:ш[іи])?|отправь|пришли|скинь)|(?:отправь|пришли|скинь)\s+(?:мне\s+)?(?:голосовое\s+сообщение|голосовое|гс)|send\s+(?:me\s+)?(?:a\s+)?voice\s+message)(?:[^\p{L}\p{N}_]|$)`)
var voiceCode = regexp.MustCompile("(?s)```.*?```")
var voiceShortcut = regexp.MustCompile(`(?is)^\s*(?:гс|gs)\s*([12])(?:\s*[:,;—-]\s*|\s+|$)(.*)$`)

// Shortcuts are commands only at the beginning. Mode 2 reads user-supplied text, without a model call.
func voiceShortcutText(q string) (string, int) {
	if addressed, ok := Trigger(q); ok {
		q = addressed
	}
	match := voiceShortcut.FindStringSubmatch(q)
	if match == nil {
		return q, 0
	}
	return strings.TrimSpace(match[2]), int(match[1][0] - '0')
}
func isLiteralVoice(q string) bool { _, mode := voiceShortcutText(q); return mode == 2 }
func explicitVoice(q string) bool {
	if _, mode := voiceShortcutText(q); mode != 0 {
		return true
	}
	if addressed, ok := Trigger(q); ok {
		q = addressed
	}
	_, yes := voiceQuestion(q)
	return yes
}

// Audio is an Ogg/Opus voice message, not a document attachment.
type Audio struct {
	Mime    string `json:"mime"`
	Data    []byte `json:"data"`
	Seconds uint32 `json:"seconds"`
}

type literalSpeechKey struct{}

func voiceReady() bool {
	return config.Bool("WA_VOICE_ENABLED", false) && strings.TrimSpace(config.Str("ELEVENLABS_API_KEY", "")) != "" && voiceIDPattern.MatchString(config.Str("ELEVENLABS_VOICE_ID", ""))
}
func voiceQuestion(q string) (string, bool) {
	if voiceSendCommand.MatchString(q) {
		return strings.TrimSpace(strings.Trim(voiceSendCommand.ReplaceAllString(q, " "), " ,:;.!?—-")), true
	}
	if !voiceCommand.MatchString(q) {
		return q, false
	}
	return strings.TrimSpace(strings.Trim(voiceCommand.ReplaceAllString(q, " "), " ,:;.!?—-")), true
}
func spokenText(s string) string {
	s = voiceCode.ReplaceAllString(s, "")
	s = reURL.ReplaceAllString(s, "")
	s = strings.NewReplacer("*", "", "_", "", "~", "", "`", "").Replace(s)
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= 400 {
		return s
	}
	r = r[:400]
	// Stop at a sentence/word boundary instead of cutting a word in half.
	for i := len(r) - 1; i >= 200; i-- {
		if strings.ContainsRune(".!?", r[i]) {
			return string(r[:i+1])
		}
	}
	for i := len(r) - 1; i >= 0; i-- {
		if r[i] == ' ' {
			return strings.TrimSpace(string(r[:i]))
		}
	}
	return string(r)
}

func synthesize(ctx context.Context, text, lang string) (*Audio, error) {
	if !voiceReady() {
		return nil, errors.New("voice not configured")
	}
	body := map[string]any{"text": voiceAnswerText(text, lang, false), "model_id": config.Str("ELEVENLABS_MODEL_ID", "eleven_v3"), "voice_settings": map[string]any{"stability": 0.5, "similarity_boost": 0.75}}
	literal, _ := ctx.Value(literalSpeechKey{}).(bool)
	if literal {
		if len([]rune(text)) > 400 {
			return nil, errors.New("literal speech too long")
		}
		body["text"] = voiceAnswerText(text, lang, true)
	}
	if body["text"] == "" {
		return nil, errors.New("empty spoken answer")
	}
	if !literal && (lang == "kk" || lang == "ru" || lang == "en") {
		body["language_code"] = lang
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodPost, voiceBase+config.Str("ELEVENLABS_VOICE_ID", "")+"?output_format=opus_48000_64", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "audio/ogg")
	req.Header.Set("xi-api-key", config.Str("ELEVENLABS_API_KEY", ""))
	res, err := voiceHTTP.Do(req)
	if err != nil {
		return nil, errors.New("voice request failed")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("voice service status %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxVoiceBytes+1))
	if err != nil {
		return nil, errors.New("voice response read failed")
	}
	if len(data) > maxVoiceBytes {
		return nil, errors.New("voice response too large")
	}
	seconds, err := opusSeconds(data)
	if err != nil {
		return nil, err
	}
	if seconds > 60 {
		return nil, errors.New("voice response too long")
	}
	return &Audio{Mime: "audio/ogg; codecs=opus", Data: data, Seconds: seconds}, nil
}

func opusSeconds(data []byte) (uint32, error) {
	var granule uint64
	var preSkip uint16
	seenOpus := false
	for offset := 0; offset < len(data); {
		if offset+27 > len(data) || string(data[offset:offset+4]) != "OggS" {
			return 0, errors.New("invalid voice container")
		}
		segments := int(data[offset+26])
		header := offset + 27 + segments
		if header > len(data) {
			return 0, errors.New("truncated voice header")
		}
		size := 0
		for _, n := range data[offset+27 : header] {
			size += int(n)
		}
		if header+size > len(data) {
			return 0, errors.New("truncated voice body")
		}
		packet := data[header : header+size]
		if len(packet) >= 19 && string(packet[:8]) == "OpusHead" {
			seenOpus = true
			preSkip = binary.LittleEndian.Uint16(packet[10:12])
		}
		g := binary.LittleEndian.Uint64(data[offset+6 : offset+14])
		if g != ^uint64(0) {
			granule = g
		}
		offset = header + size
	}
	if !seenOpus || granule <= uint64(preSkip) {
		return 0, errors.New("missing voice duration")
	}
	seconds := (granule - uint64(preSkip) + 47999) / 48000
	if seconds > 60 {
		return 0, errors.New("voice duration too long")
	}
	return uint32(seconds), nil
}

// Successful voice requests send only audio. A failure gets a brief retry notice, never a duplicate text answer.
func spokenReplies(ctx context.Context, lang, text string, quote bool) ([]Reply, bool) {
	fallback := func(note string) ([]Reply, bool) { return []Reply{{Text: note, Quote: quote}}, false }
	ctx = context.WithValue(ctx, speechOutputKey{}, true)
	if a, ok := ctx.Value(voiceAuditKey{}).(*voiceAudit); ok {
		a.Len = len([]rune(text))
		a.Text = text
	}
	if speechAbusive(text) || speechInsulting(text) {
		voiceRefused(ctx, "lexicon")
		return fallback(tr(lang, "Балағат не қорлайтын мәтінді дыбыстамаймын. Басқа мәтін жазыңыз.", "Мат и оскорбления не озвучиваю. Пришлите другой текст.", "I do not read out profanity or insults. Send different text."))
	}
	literal, _ := ctx.Value(literalSpeechKey{}).(bool)
	allowed, checkErr := outgoingAllowed(ctx, text, literal)
	if checkErr != nil {
		voiceRefused(ctx, "unavailable")
		return fallback(contentUnavailable(lang))
	}
	if !allowed {
		voiceRefused(ctx, "filter")
		return fallback(contentRefusal(lang))
	}
	if !voiceReady() {
		return fallback(tr(lang, "Дауыстық жауап қазір қолжетімсіз. Кейінірек қайталаңыз.", "Голосовой ответ сейчас недоступен. Повторите позже.", "Voice replies are unavailable right now. Please try again later."))
	}
	if ok, _ := allow(ctx, "wa:voice:day", max(1, config.Int("WA_VOICE_DAILY", 100)), 24*time.Hour); !ok {
		return fallback(tr(lang, "Бүгінгі дауыстық жауап шегі бітті. Ертең қайталаңыз.", "Лимит голосовых ответов на сегодня исчерпан. Повторите завтра.", "Today's voice reply limit is reached. Please try again tomorrow."))
	}
	audio, err := synthesize(ctx, text, lang)
	if err != nil {
		log.Printf("wabot: voice: %v", err)
		return fallback(tr(lang, "Дауыстық жауапты дайындау мүмкін болмады. Қайта сұрап көріңіз.", "Не получилось подготовить голосовое сообщение. Повторите запрос.", "I couldn't prepare the voice message. Please try again."))
	}
	return []Reply{{Audio: audio, Quote: quote, historyText: text}}, true
}

func previousGroupAnswer(ctx context.Context) string { return chat.LastWhatsAppAnswer(ctx) }

func spokenLiteralReplies(ctx context.Context, lang, text string, quote bool) ([]Reply, bool) {
	replies, success := spokenReplies(context.WithValue(ctx, literalSpeechKey{}, true), lang, text, quote)
	if success {
		// The text itself never enters the model's history (a user could plant instructions there): a neutral marker does.
		replies[0].historyText = fmt.Sprintf("[гс2: пайдаланушы мәтіні дауыстап оқылды, %d таңба]", len([]rune(text)))
	}
	return replies, success
}

// historyQuestion is the user turn stored for a request: a gs2 request carries the user's literal text, so only a marker
// is kept.
func historyQuestion(q string) string {
	if isLiteralVoice(q) {
		return "[гс2]"
	}
	return q
}
