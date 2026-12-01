package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"sync"
	"time"
	"unicode"

	"go.mau.fi/whatsmeow"
)

// Incoming voice notes: the transport downloads the audio, OpenAI transcribes it, and the text goes on to the agent
// as an ordinary text message prefixed with the microphone marker. Audio and transcript are never logged or stored.

const (
	voiceMarker     = "🎤 "
	voiceMaxBytes   = 3 << 20 // 2 min of WhatsApp opus is well below this
	voiceMaxRunes   = 1500
	voiceSTTTimeout = 40 * time.Second
)

// voice error codes carried in Incoming.voiceErr; each has a fixed user-facing line.
const (
	voiceErrTooLong = "too_long"
	voiceErrLimit   = "limit"
	voiceErrFailed  = "failed"
)

func voiceErrorText(code string) string {
	switch code {
	case voiceErrTooLong:
		return "Дауыстық хабар 2 минуттан ұзақ екен. Қысқарақ жібер немесе мәтінмен жаз."
	case voiceErrLimit:
		return "Бүгінгі дауыстық хабар лимиті таусылды. Мәтінмен жазып жібер, жауап беремін."
	}
	return "Дауысты түсіне алмадым. Мәтінмен жазып жіберші."
}

// STT is a minimal OpenAI audio-transcription client. The language is left to auto-detection so Kazakh, Russian
// and English notes all work without a hint.
type STT struct {
	Base, Key, Model string
	Prompt           string // optional spelling/language hint (a short sample sentence)
	hc               *http.Client
}

func NewSTT(base, key, model string) *STT {
	return &STT{Base: strings.TrimRight(base, "/"), Key: key, Model: model, hc: &http.Client{Timeout: voiceSTTTimeout}}
}

// defaultVoicePrompt biases auto-detection toward Kazakh spelling (without it Kazakh drifts to Kyrgyz-like text);
// measured on 8 synthetic notes: 3 of 8 Kazakh/mixed misses without it, 1 with it. Override: WA_VOICE_PROMPT.
const defaultVoicePrompt = "Студент қазақша, орысша немесе ағылшынша сөйлейді. Мысалы: Сива, ертең сабақ қашан басталады? Философиядан емтихан қашан болады?"

var errSTT = errors.New("transcription failed")

func (s *STT) Transcribe(ctx context.Context, audio []byte, mime string) (string, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="file"; filename="voice.ogg"`)
	if mime == "" {
		mime = "audio/ogg"
	}
	h.Set("Content-Type", mime)
	fw, err := mw.CreatePart(h)
	if err != nil {
		return "", errSTT
	}
	fw.Write(audio)
	mw.WriteField("model", s.Model)
	mw.WriteField("response_format", "json")
	mw.WriteField("temperature", "0")
	if s.Prompt != "" {
		mw.WriteField("prompt", s.Prompt)
	}
	mw.Close()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.Base+"/audio/transcriptions", &body)
	if err != nil {
		return "", errSTT
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+s.Key)
	resp, err := s.hc.Do(req)
	if err != nil {
		return "", errSTT // the error text may carry the URL; keep it out of logs
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("transcription status %d", resp.StatusCode)
	}
	var out struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &out) != nil {
		return "", errSTT
	}
	return out.Text, nil
}

// Typical speech-to-text hallucinations on silence/noise; a transcript equal to one of these is treated as empty.
var sttHallucinations = []string{
	"продолжение следует", "субтитры сделал", "субтитры создавал", "редактор субтитров", "спасибо за просмотр",
	"thanks for watching", "thank you for watching", "amara.org", "подписывайтесь на канал",
}

// cleanTranscript normalises a transcript to one line and drops empty / hallucinated output.
func cleanTranscript(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return ""
	}
	letters := 0
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			letters++
		}
	}
	if letters == 0 {
		return ""
	}
	low := strings.ToLower(s)
	for _, h := range sttHallucinations {
		if strings.Contains(low, h) && len([]rune(low)) < len([]rune(h))+25 {
			return ""
		}
	}
	if r := []rune(s); len(r) > voiceMaxRunes {
		s = string(r[:voiceMaxRunes])
	}
	return s
}

// voiceQuota caps transcriptions per sender and overall per (Almaty) day. In memory: a restart resets it, which is
// acceptable for a spend guard.
type voiceQuota struct {
	mu          sync.Mutex
	day         string
	perUser     map[string]int
	global      int
	userLimit   int
	globalLimit int
	now         func() time.Time
}

func newVoiceQuota(user, global int) *voiceQuota {
	return &voiceQuota{perUser: map[string]int{}, userLimit: user, globalLimit: global, now: time.Now}
}

var almaty = time.FixedZone("Asia/Almaty", 5*3600)

// Allow reserves one transcription for sender; false when either cap is reached.
func (q *voiceQuota) Allow(sender string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	day := q.now().In(almaty).Format("2006-01-02")
	if day != q.day {
		q.day, q.perUser, q.global = day, map[string]int{}, 0
	}
	if q.global >= q.globalLimit || q.perUser[sender] >= q.userLimit {
		return false
	}
	q.global++
	q.perUser[sender]++
	return true
}

// enrichVoice turns a voice note into Incoming.Text ("🎤 …"). On failure it sets voiceErr instead.
func (w *WA) enrichVoice(in Incoming) Incoming {
	a := in.audioMessage
	if a == nil || in.FromMe {
		return in
	}
	if w.stt == nil || w.voiceQuota == nil {
		in.voiceErr = voiceErrFailed
		return in
	}
	if a.GetSeconds() > topts.VoiceMaxSeconds || a.GetFileLength() > voiceMaxBytes {
		in.voiceErr = voiceErrTooLong
		return in
	}
	if !w.voiceQuota.Allow(in.Sender) {
		in.voiceErr = voiceErrLimit
		return in
	}
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second+voiceSTTTimeout)
	defer cancel()
	data, err := w.download(ctx, a)
	if err != nil || len(data) == 0 || len(data) > voiceMaxBytes {
		w.log.Warn("voice download failed", "chat", shortHash(in.Chat))
		in.voiceErr = voiceErrFailed
		return in
	}
	text, err := w.stt.Transcribe(ctx, data, a.GetMimetype())
	text = cleanTranscript(text)
	if err != nil || text == "" {
		w.log.Warn("voice transcription failed", "chat", shortHash(in.Chat), "err", err, "empty", err == nil)
		in.voiceErr = voiceErrFailed
		return in
	}
	w.log.Info("voice transcribed", "chat", shortHash(in.Chat), "seconds", a.GetSeconds(), "chars", len([]rune(text)), "ms", time.Since(start).Milliseconds())
	in.Text = voiceMarker + text
	in.audioMessage = nil
	return in
}

func (w *WA) download(ctx context.Context, m whatsmeow.DownloadableMessage) ([]byte, error) {
	if w.dl != nil {
		return w.dl(ctx, m)
	}
	return w.cli.Download(ctx, m)
}
