package wabot

import "testing"

func TestKazakhNumericVoiceIsUnambiguous(t *testing.T) {
	for input, want := range map[string]string{"0": "нөл", "4": "төрт", "21": "жиырма бір", "100": "жүз", "1000": "мың", "2001": "екі мың бір", "-4": "минус төрт", "68128192": "алпыс сегіз миллион жүз жиырма сегіз мың жүз тоқсан екі"} {
		got, ok := voiceInteger(input, "kk")
		if !ok || got != want {
			t.Fatalf("%s => %s", input, got)
		}
	}
	if got := voiceAnswerText("4", "kk", false); got != "Жауабы — төрт." {
		t.Fatal(got)
	}
	if got := voiceAnswerText("4", "kk", true); got != "төрт" {
		t.Fatal("literal number acquired explanation", got)
	}
	if got := voiceAnswerText("Apple", "kk", true); got != "Apple" {
		t.Fatal("literal word changed", got)
	}
	if got := voiceAnswerText("2*3", "kk", true); got != "2*3" {
		t.Fatal("literal symbols changed", got)
	}
}
