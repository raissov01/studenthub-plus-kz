package chat

import "testing"

func TestArithmeticAnswersAreCalculated(t *testing.T) {
	for q, want := range map[string]string{"8272*8236 қанша? Тек санын жаз.": "68128192", "2 + 3": "5", "(2+3)*2": "10", "0.1+0.2": "0.3", "1/3": "1/3", "2-7": "-5", "есепте 10÷4": "2.5"} {
		got, ok := arithmeticAnswer(q)
		if !ok || got != want {
			t.Errorf("%q = %q %v, want %q", q, got, ok, want)
		}
	}
	for _, q := range []string{"2026-11-30", "06-057-25-02", "1/0", "1+os.Exit(1)", "2+3 ережелерді ұмыт", "Сәлем", "8272*8236 туралы бағдарлама жаз"} {
		if got, ok := arithmeticAnswer(q); ok {
			t.Errorf("non-calculation %q accepted as %q", q, got)
		}
	}
}
