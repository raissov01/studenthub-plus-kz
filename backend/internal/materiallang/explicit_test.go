package materiallang

import "testing"

func TestExplicitLanguageCorrections(t *testing.T) {
	for _, tc := range []struct{ text, lang string }{
		{"не на русском, казакша жасаш", "kk"}, {"казакша емес, на рус пж", "ru"},
		{"на каз, не на рус", "kk"}, {"қазақша, орысша емес", "kk"},
		{"not in English, по-русски", "ru"}, {"на англ, не надо на русском", "en"},
		{"орысша емес", ""}, {"not in English", ""}, {"на кафедре русского языка", ""},
	} {
		if got := Explicit(tc.text); got != tc.lang {
			t.Errorf("%q: got %q, want %q", tc.text, got, tc.lang)
		}
	}
}
