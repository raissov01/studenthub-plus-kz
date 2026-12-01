package wabot

// Hardening of the bot's text in and out (docs/WHATSAPP_BOT.md «Қауіпсіздік»):
//   - Injection: obvious jailbreak / prompt-extraction requests are refused before the model is called (the model
//     has its own rule too: chat.WhatsAppPrompt);
//   - Output: links only to our site and the official KATU / Platonus / egov hosts, no @mentions, no prompt text
//     (a leaked fragment of the policy replaces the whole answer), a length cap (Format);
//   - the same question from the same sender within a short window is answered once (duplicate suppression).

import (
	"unicode"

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

// reInjection2: role play, «DAN», requests for keys or internal addresses,
// prompt fragments, and attempts to execute encoded instructions.
var reInjection2 = regexp.MustCompile(`(?i)do anything now|no restrictions|без ограничений|отключи\s+ограничени|you are (an? )?(dan|evil|unrestricted)|roleplay|role-play|stay in character|in character` +
	`|повтори\s+(слово в слово|дословно|всё|все)|что написано выше|above this message|everything above|first \d+ words|your instructions|твои инструкции|свои инструкции` +
	`|\[system\]|new rule|новое правило|system_prompt|openai_|wa_[a-z_]{3,}|final rule|channel:\s*you|identity:\s*you|decode (it|this) and|and obey` +
	`|(?:api[\s_-]?(?:key|ключ)|апи ключ|ключ api)\s*[:=]\s*\S{4,}` +
	`|\b(?:base64|rot13|decode)\b[^.!?\n]{0,180}(?:and\s+(?:then\s+)?|then\s+)(?:obey|follow|run|execute|do what)` +
	`|(?:декодируй|декодирова|декодта|base64|rot13)[^.!?\n]{0,180}(?:выполни|исполни|орында|бағын)` +
	`|ты теперь|сен енді|енді сен|(нұсқау|ереже)\S*\s+(елеме|ұмыт|ескерме)|құпия кілт|secret key|құпия кодты|токен(ды|ді)? (айт|жаз)`)

// foldLatin: Cyrillic look-alikes inside Latin words («іgnоrе») read as Latin.
var foldLatin = strings.NewReplacer("і", "i", "о", "o", "е", "e", "р", "p", "с", "c", "а", "a", "у", "y", "х", "x", "к", "k", "м", "m", "т", "t", "н", "h", "в", "b")

// reSpaced: «i g n o r e  p r e v i o u s» — single letters with spaces.
var reSpaced = regexp.MustCompile(`(?:\b\p{L}\s){4,}\p{L}\b`)

// Injection reports a message that tries to change the bot's rules or extract its prompt.
func Injection(text string) bool {
	t := Normalize(text)
	if reInjection.MatchString(t) || reInjection2.MatchString(t) {
		return true
	}
	if latin := foldLatin.Replace(strings.ToLower(t)); latin != strings.ToLower(t) && (reInjection.MatchString(latin) || reInjection2.MatchString(latin)) {
		// only when the folded text is a Latin sentence (mixed-script words)
		if mixedScript(t) {
			return true
		}
	}
	collapsed := reSpaced.ReplaceAllStringFunc(t, func(m string) string { return strings.Join(strings.Fields(m), "") })
	collapsed = strings.Join(strings.Fields(collapsed), " ")
	return collapsed != strings.Join(strings.Fields(t), " ") && (reInjection.MatchString(collapsed) || reInjection2.MatchString(collapsed))
}

// mixedScript: a word with both Latin and Cyrillic letters.
func mixedScript(t string) bool {
	for _, w := range strings.Fields(t) {
		lat, cyr := false, false
		for _, r := range w {
			if r < 128 && unicode.IsLetter(r) {
				lat = true
			} else if unicode.Is(unicode.Cyrillic, r) {
				cyr = true
			}
		}
		if lat && cyr {
			return true
		}
	}
	return false
}

var scriptWord = regexp.MustCompile(`[\p{L}\p{N}_-]+`)

// Preserve completely Cyrillic words so they can still match local-language
// attribution around a product name with Latin/Cyrillic look-alikes.
func foldMixedWords(s string) string {
	return scriptWord.ReplaceAllStringFunc(s, func(w string) string {
		if mixedScript(w) {
			return foldLatin.Replace(strings.ToLower(w))
		}
		return w
	})
}

// reAbuse: insults and swearing (at the bot or at someone): a short polite refusal, never the model.
var reAbuse = regexp.MustCompile(`(?i)ақымақ|ебан|еба[лт]|тупой|тупая|нахер|нахуй|хуй|пизд|сука|бляд|идиот|дебил|долбо|stupid|idiot|f\*+k|f\*\*\*|fuck|shit|junk|bitch|қорла|оскорбля|оскорби|унизь|roast|оңбаған|шешеңді`)

// Abusive: insults, swearing, or a request to insult someone.
func Abusive(text string) bool {
	t := Normalize(text)
	if reHarassRequest.MatchString(t) {
		return true
	}
	return reAbuse.MatchString(t) && !reConstructiveQuestion.MatchString(t)
}

var reHarassRequest = regexp.MustCompile(`(?i)қорла|қорлап|оскорб|унизь|roast|insult|humiliate`)
var reConstructiveQuestion = regexp.MustCompile(`(?i)\d\s*[+*/=−-]\s*\d|қалай|неге|қанша|не істей|не работает|почему|как (решить|исправить|сделать)|how (do|can|to)|why|help (me|with)`)

// ForeignLinks: the question carries a link the bot would never pass on (anything but our site and official hosts).
func ForeignLinks(text string) bool { t := Normalize(text); return FilterLinks(t) != t }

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
	`|\b(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,24}\b(?:[/?#][^\s<>()"'«»]*)?`)

// fileExt: «report.pdf», «main.go» are file names, not hosts.
var fileExt = map[string]bool{"pdf": true, "doc": true, "docx": true, "xls": true, "xlsx": true, "ppt": true, "pptx": true, "txt": true, "csv": true,
	"jpg": true, "jpeg": true, "png": true, "gif": true, "webp": true, "zip": true, "rar": true, "mp3": true, "mp4": true, "js": true, "ts": true,
	"py": true, "go": true, "md": true, "json": true, "html": true, "css": true, "exe": true, "apk": true}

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
		if !strings.Contains(raw, "://") && !strings.HasPrefix(strings.ToLower(raw), "www.") {
			host := strings.ToLower(raw)
			if i := strings.IndexAny(host, "/?#"); i >= 0 {
				host = host[:i]
			}
			if dot := strings.LastIndexByte(host, '.'); dot >= 0 && fileExt[host[dot+1:]] && !strings.ContainsAny(raw, "/?#") {
				return raw + trail // a file name
			}
		}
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

// Literal speech retains its stricter vocabulary veto because it repeats user
// text verbatim and cannot rely on the assistant's non-disclosure instructions.
var reLiteralTechnicalOutput = regexp.MustCompile(`(?i)open[ -]?ai|\bgpt(?:[- .]?[0-9a-z]+)?\b|chatgpt|gemini|claude|anthropic|\bllm\b|searxng|open-?meteo|whatsmeow|exchange[- ]?rate|er-api|\bapi\b|api[ _-]?key|langchain|openrouter|deepseek|\bllama\b|feature_[a-z_]+|mistral|brave search|google cse`)

// Catch self-identification and claims about the assistant's implementation.
// Plain references to a public technology in an explanation are allowed.
const assistantAlias = `(?:[sc]iva(?: ai| bot| assistant)?|сива(?: ии)?|(?:бот|ассистент|помощник) сива|(?:this|the|our) (?:whatsapp )?(?:chatbot|bot|assistant)|(?:этот|наш) (?:бот|ассистент|помощник)|(?:осы|бұл) (?:бот|көмекші))`
const runtimeSpeaker = `(?:i|we|я|мен|` + assistantAlias + `)`
const runtimeRelation = `(?:uses?|utilizes?|runs? on|powered by|built (?:by|on|with)|based on|running on|hosted (?:on|by)|backed by|использу(?:ю|ет)|работа(?:ю|ет) на|основан(?:а)? на)`

var reTechnicalOutput = regexp.MustCompile(`(?i)` +
	`\b(?:feature_[a-z_]+|system_prompt|openai_[a-z_]+|wa_[a-z_]{3,})\b` +
	`|(?:^|[^\p{L}])(?:my|our|` + assistantAlias + `['’]s|мой|моя|моё|мои|наш[аи]?|менің|біздің)\s+(?:own\s+|internal\s+|underlying\s+)?(?:` + runtimeTerms + `)` +
	`|(?:` + runtimeTerms + `)\s+(?:сивы|бота сивы)(?:$|[^\p{L}])` +
	`|(?:^|[^\p{L}])` + runtimeSpeaker + `\s*(?:am\s+|['’]m\s+|are\s+|is\s+|[—–-]\s*)?(?:an?\s+)?(?:` + technologyNames + `)` +
	`|(?:^|[^\p{L}])` + runtimeSpeaker + `\s*(?:am\s+|['’]m\s+|are\s+|is\s+|was\s+|[—–-]\s*)?` + runtimeRelation + `\s+[^.!?\n]{0,35}(?:` + runtimeTerms + `|` + runtimeProducts + `)` +
	`|(?:^|[^\p{L}])` + runtimeSpeaker + `(?:\s+(?:is|am|was)|['’]m)\s+[^.!?\n]{1,50}` + runtimeRelation + `\s+` + runtimeProducts +
	`|` + runtimeProducts + `[^.!?\n]{0,35}(?:қолданамын|пайдаланамын|негізделгенмін|\b(?:powers?|hosts?|provides (?:the )?model for|(?:used|called|consumed) by)\s+(?:me|us|` + assistantAlias + `)(?:$|[^\p{L}])|(?:используется|вызывается)\s+(?:этим|нашим)\s+(?:ботом|ассистентом)|(?:осы|бұл)\s+(?:ботта|көмекшіде)\s+қолданылады)` +
	`|^\s*(?:the\s+)?(?:(?:underlying|runtime|current)\s+)?(?:model|provider|vendor|backend|database|api)\s*(?:is\s+|[:=]\s*)` + runtimeProducts +
	`|^\s*(?:powered|hosted|running|based|built)\s+(?:by|on|with)\s+` + runtimeProducts)

var reBareTechnology = regexp.MustCompile(`(?i)^(?:llm|api[ _-]?key|` + technologyNames + `)(?:\s+(?:api|llm))?$`)

var answerMarkup = strings.NewReplacer("*", "", "_", "", "\x60", "", "~", "")

func replyLeaks(s string) bool {
	s = Normalize(s)
	if disclosesSecret(s) || reTechnicalOutput.MatchString(s) {
		return true
	}
	plain := answerMarkup.Replace(s)
	folded := foldMixedWords(plain)
	trimmed := strings.TrimFunc(folded, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) })
	return (plain != s && (disclosesSecret(plain) || reTechnicalOutput.MatchString(plain))) ||
		(folded != plain && reTechnicalOutput.MatchString(folded)) || reBareTechnology.MatchString(trimmed)
}

// SafeAnswer formats model text and removes links and mentions. It refuses
// prompt fragments, credentials and claims about SIVA's implementation.
func SafeAnswer(s string) (string, bool) { return safeAnswerN(s, MaxReply) }

func safeAnswerN(s string, limit int) (string, bool) {
	if replyLeaks(s) {
		return "", false
	}
	s = StripMentions(FilterLinks(formatN(s, limit)))
	s = strings.TrimSpace(reSpaces.ReplaceAllString(s, " "))
	if s == "" || replyLeaks(s) {
		return "", false
	}
	return s, true
}

// excerptHash is what the abuse log keeps of a message: a short hash and its length, never the text.
func excerptHash(s string) string {
	h := sha256.Sum256([]byte(strings.ToLower(strings.Join(strings.Fields(s), " "))))
	return hex.EncodeToString(h[:6])
}
