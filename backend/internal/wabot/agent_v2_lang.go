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

// messageLanguage is the language of a message, or "" when it is not certain (the caller's fallback or the thread's
// language decides). Kazakh letters or Kazakh words (lang_evidence.go) make it Kazakh, in Cyrillic or Latin letters; a
// Cyrillic message is Russian only on Russian evidence without Kazakh evidence. A message that mixes Cyrillic and
// Latin («Python-да list пен tuple айырмасы неде?») is Kazakh only on Kazakh evidence; otherwise the model decides.
func messageLanguage(q string) string {
	words := langWords(q)
	cyr, lat, kk, ru := 0, 0, 0, 0
	for _, w := range words {
		for _, r := range w {
			switch {
			case unicode.Is(unicode.Cyrillic, r):
				cyr++
			case r < 128 && unicode.IsLetter(r):
				lat++
			}
		}
		if kazakhEvidence(w, len(words)) {
			kk++
		}
		if russianEvidence(w, len(words)) {
			ru++
		}
	}
	switch {
	case strings.ContainsAny(q, kazakhLetters):
		return "kk"
	case cyr == 0:
		// Latin only: Kazakh typed in Latin («kesteni jibershi», «salem») when its words carry the message
		if kk > 0 && (kk >= 2 || kk*3 >= len(words)) {
			return "kk"
		}
		if lat < 3 {
			return ""
		}
		return "en"
	case lat >= 3:
		// Latin terms inside a sentence: its Cyrillic words decide when they carry it
		switch {
		case kk > 0:
			return "kk"
		case ru > 0 && cyr >= lat:
			return "ru"
		}
		return ""
	case kk > 0 && ru == 0:
		return "kk"
	case ru > 0 && kk == 0:
		return "ru"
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
	// e.lang is DetectLang(e.q, …) of the turn's entry, and DetectLang returns messageLanguage whenever it is certain:
	// the line names the same language as the code-built replies, the tools and the stored exam state.
	line := v2LanguageLine(e.q, e.lang)
	if line == "" {
		return state
	}
	return append([]string{line}, state...)
}
