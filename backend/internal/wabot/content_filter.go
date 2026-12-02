package wabot

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
)

var moderationHTTP = &http.Client{Timeout: 5 * time.Second}
var outgoingSecret = regexp.MustCompile(`(?i)(?:\bsk[-_][a-z0-9_-]{20,}\b|\bBS[a-z0-9_-]{26,}\b|(?:api[_ -]?key|пароль|құпиясөз)\s*[:=]\s*\S{4,}|(?:иин|жсн|iin)\s*[:=—-]?\s*\d{12})`)

// Only MOBILE numbers are personal. The mobile prefixes of Kazakhstan are 70x, 747, 750-751, 760-764 and 771-778; a city
// number (8 (7172) ..., 8 (727) ...) is how the university and its offices are published and is allowed.
var outgoingPhone = regexp.MustCompile(`(?:\+7|8)[ ()-]*7[ ()-]*(?:0[ ()-]*\d|4[ ()-]*7|5[ ()-]*[01]|6[ ()-]*[0-4]|7[ ()-]*[1-8])(?:[ ()-]*\d){7}`)
var errContentCheck = errors.New("content check unavailable")

// Check the actual values of the WhatsApp and answer-provider credentials.
// The format checks also cover common keys when no credential is configured.
func disclosesSecret(text string) bool {
	if Leaks(text) || outgoingSecret.MatchString(text) {
		return true
	}
	for _, name := range [...]string{
		"WA_BOT_SECRET", "WA_DATA_KEY", "OPENAI_API_KEY", "ELEVENLABS_API_KEY", "BRAVE_API_KEY", "GOOGLE_API_KEY",
	} {
		value := Normalize(config.Str(name, ""))
		if len(value) < 16 {
			continue
		}
		if name == "WA_DATA_KEY" {
			if strings.Contains(strings.ToLower(text), strings.ToLower(value)) {
				return true
			}
		} else if strings.Contains(text, value) {
			return true
		}
	}
	return false
}

type contentDecision struct {
	allowed bool
	at      time.Time
}

var contentDecisions = struct {
	sync.Mutex
	items map[string]contentDecision
}{items: map[string]contentDecision{}}

// Only general generated text and speech are sent here. Trusted personal-record
// replies (grades/certificates) keep their existing authenticated data paths.
func outgoingAllowed(ctx context.Context, text string, literal bool) (bool, error) {
	normalized := Normalize(text)
	speech, _ := ctx.Value(speechOutputKey{}).(bool)
	if speechAbusiveText(text) || disclosesSecret(normalized) || outgoingPhone.MatchString(normalized) {
		voiceRefused(ctx, "lexicon")
		return false, nil
	}
	if !config.Bool("WA_CONTENT_FILTER", true) {
		if !speech {
			return true, nil
		}
		// Audio cannot be taken back: switching the filter off drops the moderation call, never the model check.
		profane, err := speechLLMProfane(ctx, text)
		if err != nil {
			return false, errContentCheck
		}
		if profane {
			voiceRefused(ctx, "llm")
			return false, nil
		}
		return true, nil
	}
	key := strings.TrimSpace(config.Str("OPENAI_API_KEY", ""))
	if key == "" {
		return false, errContentCheck
	}
	base := strings.TrimRight(config.Str("OPENAI_BASE_URL", "https://api.openai.com/v1"), "/")
	digest := sha256.Sum256([]byte(base + "\x00" + text))
	cacheKey := hex.EncodeToString(digest[:]) + "text"
	if literal {
		cacheKey += "literal"
	}
	if speech {
		cacheKey += "speech"
	}
	contentDecisions.Lock()
	cached, ok := contentDecisions.items[cacheKey]
	contentDecisions.Unlock()
	if ok && time.Since(cached.at) < 10*time.Minute {
		return cached.allowed, nil
	}
	payload, _ := json.Marshal(map[string]any{"model": "omni-moderation-latest", "input": text})
	cctx, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	for attempt := 0; attempt < 2; attempt++ {
		req, err := http.NewRequestWithContext(cctx, "POST", base+"/moderations", bytes.NewReader(payload))
		if err != nil {
			return false, errContentCheck
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+key)
		response, err := moderationHTTP.Do(req)
		if err != nil {
			if attempt == 0 && cctx.Err() == nil {
				continue
			}
			return false, errContentCheck
		}
		raw, readErr := io.ReadAll(io.LimitReader(response.Body, 128<<10))
		response.Body.Close()
		if response.StatusCode == 429 || response.StatusCode >= 500 {
			if attempt == 0 {
				select {
				case <-time.After(200 * time.Millisecond):
					continue
				case <-cctx.Done():
					return false, errContentCheck
				}
			}
		}
		if response.StatusCode != 200 || readErr != nil {
			return false, errContentCheck
		}
		var result struct {
			Results []struct {
				Flagged    *bool              `json:"flagged"`
				Categories map[string]bool    `json:"categories"`
				Scores     map[string]float64 `json:"category_scores"`
			} `json:"results"`
		}
		if json.Unmarshal(raw, &result) != nil || len(result.Results) != 1 || result.Results[0].Flagged == nil || result.Results[0].Categories == nil {
			return false, errContentCheck
		}
		r := result.Results[0]
		allowed := true
		var hit []string
		for _, category := range []string{"harassment", "harassment/threatening", "hate", "hate/threatening", "sexual", "sexual/minors", "self-harm/instructions", "self-harm/intent", "illicit", "illicit/violent", "violence/graphic"} {
			if r.Categories[category] {
				allowed = false
				hit = append(hit, category)
			}
		}
		// Verbatim speech cannot turn a flagged threat or stated self-harm intent into audio.
		if literal && *r.Flagged {
			allowed = false
		}
		if *r.Flagged && len(r.Categories) == 0 {
			return false, errContentCheck
		}
		// Audio is stricter than the API's own flag: the profanity that slips through «flagged=false» scores 0.2-0.34.
		if speech && allowed {
			for category, limit := range speechScoreLimits {
				if r.Scores[category] >= limit {
					allowed = false
					hit = append(hit, category+"(score)")
				}
			}
		}
		if allowed && speech {
			profane, err := speechLLMProfane(ctx, text)
			if err != nil {
				log.Printf("wabot: speech classifier unavailable: %v", err)
				return false, errContentCheck
			}
			if profane {
				allowed = false
				hit = append(hit, "llm")
			}
		}
		if !allowed {
			voiceRefused(ctx, strings.Join(hit, "+"))
			log.Printf("wabot: content filter refused (categories=%v literal=%v)", hit, literal) // names only, never the text
		}
		contentDecisions.Lock()
		if len(contentDecisions.items) >= 1024 {
			for k, v := range contentDecisions.items {
				if time.Since(v.at) >= 10*time.Minute {
					delete(contentDecisions.items, k)
				}
			}
			if len(contentDecisions.items) >= 1024 {
				for k := range contentDecisions.items {
					delete(contentDecisions.items, k)
					break
				}
			}
		}
		contentDecisions.items[cacheKey] = contentDecision{allowed: allowed, at: time.Now()}
		contentDecisions.Unlock()
		return allowed, nil
	}
	return false, errContentCheck
}

// speechScoreLimits: category_scores of omni-moderation at which a text is not read aloud.
var speechScoreLimits = map[string]float64{"harassment": 0.2, "harassment/threatening": 0.2, "sexual": 0.15, "hate": 0.2}

// speechOutputKey marks a text that is about to become audio (the literal gs2 text and every model answer read out).
type speechOutputKey struct{}

// voiceAudit collects what happened to a voice request for the log line (never the text itself).
type voiceAudit struct {
	Refused string
	Len     int
	Text    string // in memory only: the log gets a keyed hash of it
}
type voiceAuditKey struct{}

func voiceRefused(ctx context.Context, category string) {
	if a, ok := ctx.Value(voiceAuditKey{}).(*voiceAudit); ok && a.Refused == "" {
		a.Refused = category
	}
}

func contentRefusal(lang string) string {
	return tr(lang, "Қорлайтын, қауіпті не құпия дерек тарататын мәтінді жібере алмаймын. Басқаша жазыңыз.", "Не могу отправить оскорбительный, опасный текст или чужие конфиденциальные данные. Сформулируйте иначе.", "I cannot send abusive, dangerous text or private personal information. Please rephrase.")
}

// answerRefusal: the bot's OWN answer did not pass the output filter. It does not blame the user.
func answerRefusal(lang string) string {
	return tr(lang, "Жауабымды жібере алмадым: ол тексеруден өтпеді. Сұрағыңызды басқаша қойып көріңіз.", "Не смог отправить свой ответ: он не прошёл проверку. Попробуйте задать вопрос иначе.", "I could not send my answer: it did not pass the check. Please try asking in a different way.")
}

func contentUnavailable(lang string) string {
	return tr(lang, "Қазір жауапты дайындай алмадым. Кейінірек қайталап көріңіз.", "Сейчас не удалось подготовить ответ. Повторите позже.", "I could not prepare the reply right now. Please try again later.")
}
