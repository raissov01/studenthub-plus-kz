package materiallang

import "testing"

func TestExplicitLanguageCorrections(t *testing.T) {
	for _, tc := range []struct{ text, lang string }{
		{"не на русском, казакша жасаш", "kk"}, {"казакша емес, на рус пж", "ru"},
		{"на каз, не на рус", "kk"}, {"қазақша, орысша емес", "kk"},
		{"not in English, по-русски", "ru"}, {"на англ, не надо на русском", "en"},
		{"орысша емес", ""}, {"not in English", ""}, {"на кафедре русского языка", ""},
		// Kazakh case endings
		{"қазақшаға аудар", "kk"}, {"орысшаға аудар", "ru"}, {"ағылшыншаға аударып бер", "en"}, {"қазақшада жаз", "kk"},
		{"казакшага аудар", "kk"}, {"орыс тіліне аудар", "ru"}, {"қазақ тілінде жауап бер", "kk"},
		// Negation within a short phrase
		{"не переводи на русский", ""}, {"не надо переводить на русском", ""}, {"без перевода на английский", ""},
		{"на русском не надо", ""}, {"на русском не нужно, оставь как есть", ""}, {"don't use in english", ""}, {"do not translate into English", ""},
		{"не надо переводить на русском, на казахском", "kk"}, {"на английском не надо, сделай на русском", "ru"},
		// A distant negation does not reject the language
		{"не знаю, сделай на русском", "ru"}, {"не знаю сделай на русском", "ru"}, {"переведи на русский", "ru"}, {"сделай на русском и не дели", "ru"},
	} {
		if got := Explicit(tc.text); got != tc.lang {
			t.Errorf("%q: got %q, want %q", tc.text, got, tc.lang)
		}
	}
}
