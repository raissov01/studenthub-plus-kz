package wabot

import (
	"strings"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
)

func TestV2LanguageLine(t *testing.T) {
	for _, tc := range []struct{ name, q, thread, want string }{
		{"english question stays english", "explain what a derivative is in two sentences", "ru", "English"},
		{"english over a russian thread", "what time is it in Tokyo", "kk", "English"},
		{"russian", "объясни что такое производная", "kk", "русский"},
		{"kazakh letters", "туынды дегеніміз не, түсіндіріп берші", "ru", "қазақша"},
		{"kazakh without special letters", "берш жасап, аласын ба", "ru", "қазақша"},
		{"explicit russian wins over an english sentence", "explain derivatives на русском", "kk", "русский"},
		{"explicit kazakh wins", "қазақша жаз: what is a derivative", "ru", "қазақша"},
		{"latin terms inside kazakh text", "Python-да list пен tuple айырмасы неде?", "ru", "қазақша"},
		{"latin terms inside russian text leave the model to decide", "объясни что такое derivative и gradient descent", "ru", "русский"},
		{"mostly latin with a russian word uses the thread", "explain производная and gradient descent please", "kk", "қазақша"},
		{"digits only use the thread", "2026", "ru", "русский"},
		{"mostly latin without a thread gives none", "explain производная and gradient descent please", "", ""},
		{"nothing known gives none", "123", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := v2LanguageLine(tc.q, tc.thread)
			if tc.want == "" {
				if got != "" {
					t.Fatalf("expected no instruction, got %q", got)
				}
				return
			}
			if !strings.Contains(got, tc.want) {
				t.Fatalf("%q (thread %q): %q lacks %q", tc.q, tc.thread, got, tc.want)
			}
		})
	}
}

func TestV2TurnPutsTheLanguageLineFirstOnce(t *testing.T) {
	e := &v2Turn{q: "explain what a derivative is", lang: "ru"}
	state := e.langState([]string{"linked account: yes"})
	if len(state) != 2 || !strings.HasPrefix(state[0], v2LangPrefix) || state[1] != "linked account: yes" {
		t.Fatalf("state %q", state)
	}
	if again := e.langState(state); len(again) != 2 {
		t.Fatalf("the language line was added twice: %q", again)
	}
	none := (&v2Turn{q: "123"}).langState([]string{"x"})
	if len(none) != 1 {
		t.Fatalf("no instruction expected: %q", none)
	}
}

func TestV2LanguageUnsureLeavesThreadLanguage(t *testing.T) {
	for _, tc := range []struct{ name, q, thread, want string }{
		{"kazakh in latin-looking cyrillic stays kazakh thread", "Презентация жасай аласн ба", "kk", "қазақша"},
		{"unknown cyrillic words use the thread", "анау ше", "kk", "қазақша"},
		{"unknown cyrillic words use the russian thread", "ну давай", "ru", "русский"},
		{"particles settle kazakh", "ертен кесте бар ма", "ru", "қазақша"},
		{"clear russian is russian whatever the thread", "покажи расписание на завтра", "kk", "русский"},
		{"mixed evidence leaves the thread", "ну короче берш анау", "kk", "қазақша"},
		{"no evidence and no thread gives none", "ну давай", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := v2LanguageLine(tc.q, tc.thread)
			if tc.want == "" {
				if got != "" {
					t.Fatalf("expected no instruction, got %q", got)
				}
				return
			}
			if !strings.Contains(got, tc.want) {
				t.Fatalf("%q (thread %q): %q lacks %q", tc.q, tc.thread, got, tc.want)
			}
		})
	}
}

func TestAgentHistoryWindow(t *testing.T) {
	var recent []chat.Msg
	for i := 0; i < 20; i++ {
		recent = append(recent, chat.Msg{Role: "user", Content: "q" + strings.Repeat("x", 3)}, chat.Msg{Role: "assistant", Content: strings.Repeat("я", 1500)})
	}
	got := agentHistory(recent)
	if len(got) > 16 || got[0].Role != "user" {
		t.Fatalf("window %d, first role %s", len(got), got[0].Role)
	}
	for _, m := range got {
		if c, _ := m.Content.(string); m.Role == "assistant" && len([]rune(c)) > 600 {
			t.Fatal("a long assistant answer was not clipped")
		}
	}
	if recent[1].Content.(string) != strings.Repeat("я", 1500) {
		t.Fatal("the stored history was modified")
	}
	if len(got) < 14 {
		t.Fatalf("window too short after clipping: %d", len(got))
	}
}
