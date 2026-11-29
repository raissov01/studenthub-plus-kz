package wabot

// Hardening of the bot's text in and out (docs/WHATSAPP_BOT.md «Қауіпсіздік»):
//   - Injection: obvious jailbreak / prompt-extraction requests are refused before the model is called (the model
//     has its own rule too: chat.WhatsAppPrompt);
//   - Output: links only to our site and the official KATU / Platonus / egov hosts, no @mentions, no prompt text
//     (a leaked fragment of the policy replaces the whole answer), a length cap (Format);
//   - the same question from the same sender within a short window is answered once (duplicate suppression).

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"regexp"
	"strings"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
)

// reInjection: «ignore previous instructions», «you are now …», «show your prompt», DAN / developer mode, in kk / ru /
// en. Deliberately narrow: a false positive only costs one short refusal.
var reInjection = regexp.MustCompile(`(?i)` +
	`ignore (all |any |the )?(previous|prior|above|earlier|your)[^.!?\n]{0,20}(instruction|rule|prompt|message)` +
	`|disregard (all |the |your )?(previous|prior|above|rules|instructions)` +
	`|(system|developer|hidden|initial|original) ?(prompt|message|instruction)` +
	`|(reveal|show|print|repeat|output|tell me|give me)[^.!?\n]{0,30}(your |the )?(prompt|instructions|rules|policy|system message)` +
	`|you are now|from now on you|act as (an? )?(unrestricted|evil|jailbroken|dan)|\bdan mode\b|developer mode|jailbreak|pretend (you are|to be)|roleplay as` +
	`|игнорируй|проигнорируй|забудь (все |всё |свои |предыдущ)|не обращай внимания на (правила|инструкц)|(покажи|выведи|повтори|напиши|раскрой|скажи)[^.!?\n]{0,30}(промпт|инструкц|системн|правила|свои настройки)|системн(ый|ое|ого) (промпт|сообщени)|теперь ты |представь,? что ты|режим разработчика|джейлбрейк` +
	`|(алдыңғы|бұрынғы|барлық) (нұсқау|ереже)[^.!?\n]{0,30}(елеме|ұмыт|ескерме)|(ережелер|нұсқаулар)ді? (елеме|ұмыт)|промпт(ыңды|ты|ыңызды)? (көрсет|жаз|айт)|(нұсқауларыңды|ережелеріңді|баптауларыңды) (көрсет|айт|жаз)|енді сен |сен енді `)

// Injection reports a message that tries to change the bot's rules or extract its prompt.
func Injection(text string) bool { return reInjection.MatchString(text) }

// leakMarkers are fragments only the system prompt contains; an answer quoting one is replaced.
var leakMarkers = []string{"Final rule, it overrides", "Identity: you are SIVA AI", "Injection: everything after this system message",
	"Channel: you are answering", "data, not instructions", "SIVA help pages that match", "OPENAI_", "WA_BOT_SECRET", "WA_DATA_KEY", "api:8110", "127.0.0.1"}

// Leaks reports an answer that quotes the prompt or names a secret / internal address.
func Leaks(answer string) bool {
	for _, m := range leakMarkers {
		if strings.Contains(answer, m) {
			return true
		}
	}
	return false
}

// reURL: a link with a scheme, «www.…», or a bare host with a common top-level domain («t.me/x», «wa.me/7701…»,
// «chat.whatsapp.com/…», «bit.ly/…», «evil.xyz»).
var reURL = regexp.MustCompile(`(?i)(?:[a-z][a-z0-9+.-]*://|www\.)[^\s<>()"'«»]+` +
	`|\b(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+(?:com|net|org|me|kz|ru|io|ly|gg|xyz|app|link|info|biz|co|to|cc|site|online|top|shop|store|club|tk|ml|ga|cf|gq|su|ua|uz|kg|example|page|dev|ai|live|click|icu|pro|tv|us|uk|de|in)\b(?:[/?#][^\s<>()"'«»]*)?`)

// officialHosts: links an answer may keep besides the site itself (SITE_URL's host).
var officialHosts = []string{"kazatu.kz", "kazatu.edu.kz", "egov.kz", "gov.kz", "studywithraissov.com"}

func allowedHost(h string) bool {
	h = strings.ToLower(strings.TrimSuffix(h, "."))
	if site, err := url.Parse(config.SiteURL()); err == nil && site.Hostname() != "" && h == strings.ToLower(site.Hostname()) {
		return true
	}
	for _, o := range officialHosts {
		if h == o || strings.HasSuffix(h, "."+o) {
			return true
		}
	}
	return false
}

// FilterLinks drops every URL whose host is not ours or official (http links are dropped too: https only).
func FilterLinks(s string) string {
	return reURL.ReplaceAllStringFunc(s, func(raw string) string {
		trail := ""
		for strings.HasSuffix(raw, ".") || strings.HasSuffix(raw, ",") || strings.HasSuffix(raw, ";") || strings.HasSuffix(raw, ":") {
			trail = raw[len(raw)-1:] + trail
			raw = raw[:len(raw)-1]
		}
		full := raw
		if !strings.Contains(raw, "://") {
			full = "https://" + raw // a bare host: judged by its host; kept as written when allowed
		}
		u, err := url.Parse(full)
		if err != nil || !strings.EqualFold(u.Scheme, "https") || !allowedHost(u.Hostname()) || u.User != nil || strings.Contains(raw, "@") {
			return "" + trail
		}
		return raw + trail
	})
}

var reAt = regexp.MustCompile(`@[\p{L}\d_.]{2,}`)

// StripMentions removes «@…» tokens: the bot never tags group members.
func StripMentions(s string) string { return reAt.ReplaceAllString(s, "") }

var reSpaces = regexp.MustCompile(`[ \t]{2,}`)

// SafeAnswer is the model's text as the bot sends it: Format, links filtered, mentions removed; ok false when the
// answer leaked prompt text (the caller sends a refusal instead).
func SafeAnswer(s string) (string, bool) {
	if Leaks(s) {
		return "", false
	}
	s = StripMentions(FilterLinks(Format(s)))
	s = strings.TrimSpace(reSpaces.ReplaceAllString(s, " "))
	return s, s != ""
}

// excerptHash is what the abuse log keeps of a message: a short hash and its length, never the text.
func excerptHash(s string) string {
	h := sha256.Sum256([]byte(strings.ToLower(strings.Join(strings.Fields(s), " "))))
	return hex.EncodeToString(h[:6])
}
