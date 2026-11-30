package wabot

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
)

// Settings of the bot, read from the environment on every request (docs/WHATSAPP_BOT.md «Айнымалылар»).
type Settings struct {
	Secret     string   // WA_BOT_SECRET, the header the wabot container sends (≥ 32 characters)
	Key        []byte   // WA_DATA_KEY, 64 hex: hashes and encrypts chat ids, hashes link codes
	Paused     bool     // WA_PAUSED: kill switch (the bot answers nothing; the admin toggle is another one)
	GroupAllow []string // WA_GROUP_ALLOWLIST: when set, only these group ids are answered
	GroupBlock []string // WA_GROUP_BLOCKLIST: never answered
	// Daily budgets are fixed 24-hour windows of the shared limiter (internal/ratelimit): they roll over at 00:00 UTC,
	// which is 05:00 Asia/Almaty (docs/WHATSAPP_BOT.md).
	GroupDaily        int           // WA_GROUP_DAILY: answers per group per day
	KeywordGroupDaily int           // WA_GROUP_KEYWORD_DAILY: keyword-triggered (no «Сива») answers per group per day
	SenderCooldown    time.Duration // WA_SENDER_COOLDOWN_SEC: one answer per sender per window (groups)
	SenderDaily       int           // WA_SENDER_DAILY: answers per sender per day (groups + private AI)
	AIDaily           int           // WA_AI_DAILY: model calls of the whole bot per day (the bill)
	MaxLen            int           // WA_MAX_MSG_LEN: longer questions are refused
	BotNumber         string        // WA_BOT_NUMBER: shown with the link code («+7 7xx …»), optional
	BotIDs            []string      // WA_BOT_IDS: other bots' ids (loop protection), optional
}

var reHex64 = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)

// Load reads the settings.
func Load() Settings {
	s := Settings{
		Secret:            config.Str("WA_BOT_SECRET", ""),
		Paused:            config.Bool("WA_PAUSED", false),
		GroupAllow:        config.List("WA_GROUP_ALLOWLIST", ""),
		GroupBlock:        config.List("WA_GROUP_BLOCKLIST", ""),
		GroupDaily:        max(1, config.Int("WA_GROUP_DAILY", 200)),
		KeywordGroupDaily: max(1, config.Int("WA_GROUP_KEYWORD_DAILY", 20)),
		SenderCooldown:    time.Duration(max(5, config.Int("WA_SENDER_COOLDOWN_SEC", 5))) * time.Second,
		SenderDaily:       max(1, config.Int("WA_SENDER_DAILY", 100)),
		AIDaily:           max(1, config.Int("WA_AI_DAILY", 500)),
		MaxLen:            min(max(50, config.Int("WA_MAX_MSG_LEN", 2000)), 2000),
		BotNumber:         config.Str("WA_BOT_NUMBER", ""),
		BotIDs:            config.List("WA_BOT_IDS", ""),
	}
	s.GroupAllow, s.GroupBlock, s.BotIDs = normList(s.GroupAllow), normList(s.GroupBlock), normList(s.BotIDs)
	if k := config.Str("WA_DATA_KEY", ""); reHex64.MatchString(k) {
		s.Key, _ = hex.DecodeString(k)
	}
	return s
}

func normList(in []string) []string {
	var out []string
	for _, v := range in {
		if n := NormalizeChat(v); n != "" {
			out = append(out, n)
		}
	}
	return out
}

// Ready: the switch is on and both secrets are configured.
func (s Settings) Ready() bool {
	return features.Enabled("whatsapp") && len(s.Secret) >= 32 && s.Key != nil
}

func (s Settings) groupAllowed(chat string) bool {
	if slices.Contains(s.GroupBlock, chat) {
		return false
	}
	return len(s.GroupAllow) == 0 || slices.Contains(s.GroupAllow, chat)
}

func (s Settings) sub(label string) []byte {
	m := hmac.New(sha256.New, s.Key)
	m.Write([]byte("siva-wa:" + label))
	return m.Sum(nil)
}

// Hash is the lookup key of a chat id / sender / code (HMAC-SHA256 with a key derived from WA_DATA_KEY).
func (s Settings) Hash(kind, v string) []byte {
	m := hmac.New(sha256.New, s.sub("hash"))
	m.Write([]byte(kind + "\x00" + v))
	return m.Sum(nil)
}

// HashHex is Hash as the short hex used in rate-limit keys and logs.
func (s Settings) HashHex(kind, v string) string { return hex.EncodeToString(s.Hash(kind, v)[:12]) }

var errCipher = errors.New("wabot: bad ciphertext")

// Seal encrypts a chat id for wa_links.chat_enc (AES-256-GCM, the user id as additional data).
func (s Settings) Seal(userID int64, plain string) (string, error) {
	blk, err := aes.NewCipher(s.sub("enc"))
	if err != nil {
		return "", err
	}
	g, err := cipher.NewGCM(blk)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	out := g.Seal(nonce, nonce, []byte(plain), aad(userID))
	return "v1:" + base64.RawStdEncoding.EncodeToString(out), nil
}

// Open decrypts Seal's output.
func (s Settings) Open(userID int64, sealed string) (string, error) {
	raw, ok := strings.CutPrefix(sealed, "v1:")
	if !ok {
		return "", errCipher
	}
	b, err := base64.RawStdEncoding.DecodeString(raw)
	if err != nil {
		return "", errCipher
	}
	blk, err := aes.NewCipher(s.sub("enc"))
	if err != nil {
		return "", err
	}
	g, err := cipher.NewGCM(blk)
	if err != nil {
		return "", err
	}
	if len(b) < g.NonceSize() {
		return "", errCipher
	}
	p, err := g.Open(nil, b[:g.NonceSize()], b[g.NonceSize():], aad(userID))
	if err != nil {
		return "", errCipher
	}
	return string(p), nil
}

func aad(userID int64) []byte { return []byte("siva-wa-chat:" + strconv.FormatInt(userID, 10)) }

// NewCode is a random link code of CodeLen characters of codeAlphabet.
func NewCode() (string, error) {
	b := make([]byte, CodeLen)
	out := make([]byte, CodeLen)
	for i := 0; i < CodeLen; {
		if _, err := rand.Read(b[:1]); err != nil {
			return "", err
		}
		// rejection sampling: no modulo bias (248 = 8 × 31)
		if b[0] >= 248 {
			continue
		}
		out[i] = codeAlphabet[int(b[0])%len(codeAlphabet)]
		i++
	}
	return string(out), nil
}

// NormalizeChat keeps a chat id as WhatsApp gives it for users («77011234567@s.whatsapp.net», a device suffix
// «:12» dropped) and groups («…@g.us»); "" for anything else (status, broadcast, newsletters).
func NormalizeChat(id string) string {
	id = strings.TrimSpace(strings.ToLower(id))
	user, server, ok := strings.Cut(id, "@")
	if !ok || user == "" {
		return ""
	}
	if i := strings.IndexByte(user, ':'); i >= 0 {
		user = user[:i]
	}
	switch server {
	case "s.whatsapp.net", "lid", "g.us":
	default:
		return ""
	}
	for _, r := range user {
		if (r < '0' || r > '9') && r != '-' {
			return ""
		}
	}
	return user + "@" + server
}
