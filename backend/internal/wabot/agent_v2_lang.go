package wabot

import (
	"strings"
	"unicode"
)

// The persona prompt is static (prompt-cacheable) and only tells the model to answer in the user's language; some models
// (Haiku) drift to Russian on a short English question. The per-turn state line below names the language outright.
// Priority: an explicit request («на русском», «қазақша жаз»), the language of the last message, the thread's language.
const v2LangPrefix = "Reply language:"

// v2ReplyLanguage returns kk, ru or en, or "" when neither the message nor the thread settles it.
func v2ReplyLanguage(q, threadLang string) string {
	if lang := quizExplicitLang(q); lang != "" {
		return lang
	}
	if lang := messageLanguage(q); lang != "" {
		return lang
	}
	switch threadLang {
	case "kk", "ru", "en":
		return threadLang
	}
	return ""
}

// kazakhMarkers are Kazakh words without the special letters (no Russian reading) that settle a mixed-script message.
var kazakhMarkers = map[string]bool{"пен": true, "бен": true, "неде": true, "айырмасы": true, "деген": true, "емес": true, "үшін": true,
	"туралы": true, "қалай": true, "калай": true, "қандай": true, "кандай": true, "түсіндір": true,
	// question particles and chat words typed without the special letters
	"ба": true, "бе": true, "па": true, "пе": true, "ма": true, "ме": true, "берш": true, "бершы": true, "жаса": true, "аласн": true,
	"аласың": true, "анау": true, "әлгі": true, "ше": true, "ғой": true, "кайда": true, "бугин": true, "ертен": true}

// russianMarkers are Russian function words with no Kazakh reading: the only evidence that makes a Cyrillic message
// without Kazakh letters Russian. Without it the thread's (or account's) language decides.
var russianMarkers = map[string]bool{"что": true, "как": true, "это": true, "мне": true, "мой": true, "моя": true, "мои": true, "для": true, "или": true,
	"когда": true, "где": true, "какой": true, "какая": true, "какие": true, "можно": true, "нужно": true, "надо": true, "пожалуйста": true, "привет": true,
	"спасибо": true, "есть": true, "будет": true, "был": true, "была": true, "если": true, "чтобы": true, "потому": true, "почему": true, "сколько": true,
	"такое": true, "объясни": true, "расскажи": true, "покажи": true, "скажи": true, "помоги": true, "сделай": true, "напиши": true, "дай": true,
	"расписание": true, "оценки": true, "завтра": true, "сегодня": true, "вчера": true, "меня": true, "тебя": true, "тебе": true, "они": true, "его": true,
	"её": true, "ещё": true, "уже": true, "очень": true, "тоже": true, "только": true, "короче": true, "ничего": true, "всё": true, "все": true, "этот": true,
	"эта": true, "эти": true, "свои": true, "свой": true, "могу": true, "можешь": true, "хочу": true, "хочешь": true, "ты": true, "вы": true, "мы": true}

// messageLanguage is the language of a message, or "" when it is not certain. A message that mixes Cyrillic and Latin
// («Python-да list пен tuple айырмасы неде?») is Kazakh only when its Cyrillic words say so; otherwise the model decides.
func messageLanguage(q string) string {
	cyr, lat, marks, russian := 0, 0, 0, 0
	for _, w := range strings.FieldsFunc(strings.ToLower(q), func(r rune) bool { return !unicode.IsLetter(r) }) {
		for _, r := range w {
			switch {
			case unicode.Is(unicode.Cyrillic, r):
				cyr++
			case r < 128 && unicode.IsLetter(r):
				lat++
			}
		}
		if kazakhMarkers[w] || kazakhWord(w) {
			marks++
		}
		if russianMarkers[w] {
			russian++
		}
	}
	switch {
	case cyr == 0 && lat < 3:
		return ""
	case cyr == 0:
		return "en"
	case lat >= 3:
		if strings.ContainsAny(q, kazakhLetters) || marks > 0 {
			return "kk"
		}
		return ""
	case cyr < 3:
		return ""
	}
	// Cyrillic only: Kazakh and English are settled by DetectLang; «ru» is its default for everything unrecognised, so it
	// counts only with Russian evidence and without Kazakh evidence. Otherwise "" and the thread language decides.
	lang := DetectLang(q, "")
	if lang != "ru" {
		return lang
	}
	switch {
	case russian > 0 && marks == 0:
		return "ru"
	case marks > 0 && russian == 0:
		return "kk"
	}
	return ""
}

func v2LanguageLine(q, threadLang string) string {
	switch v2ReplyLanguage(q, threadLang) {
	case "en":
		return v2LangPrefix + " English. Write the whole answer in English."
	case "kk":
		return "Жауап тілі: қазақша. " + v2LangPrefix + " Kazakh. Write the whole answer in Kazakh."
	case "ru":
		return "Язык ответа: русский. " + v2LangPrefix + " Russian. Write the whole answer in Russian."
	}
	return ""
}

// langState puts the language line first in the server state of a turn (once).
func (e *v2Turn) langState(state []string) []string {
	for _, s := range state {
		if strings.Contains(s, v2LangPrefix) {
			return state
		}
	}
	line := v2LanguageLine(e.q, e.lang)
	if line == "" {
		return state
	}
	return append([]string{line}, state...)
}
