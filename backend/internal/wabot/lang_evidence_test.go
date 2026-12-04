package wabot

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
)

// Kazakh typed without the special letters, a Russian loanword with a Kazakh ending and Kazakh in Latin letters are
// Kazakh whatever the chat's language; only Russian evidence makes a message Russian.
func TestDetectLangKazakhWithoutSpecialLettersAndLatin(t *testing.T) {
	kazakh := []string{
		"кестени жиберши", "кестени корсетши", "жиберши", "расписаниени жибер", "расписание жиберши", "экзамен качан",
		"сессия расписаниеси", "сива сессия расписаниесы", "сессия кестесин жиберш", "кестесин жибериниз",
		"группа кодын жаздым", "бизге сессия расписаниесин жибериндерши экзамен кашан",
		"kesteni jibershi", "salem", "rakhmet", "sessia kestesi kerek", "kalaisyn", "sabak kestesi", "emtihan kashan",
	}
	for _, q := range kazakh {
		for _, fb := range []string{"kk", "ru", "en"} {
			if got := DetectLang(q, fb); got != "kk" {
				t.Errorf("DetectLang(%q, %s) = %s, want kk", q, fb, got)
			}
		}
		if got := messageLanguage(q); got != "kk" {
			t.Errorf("messageLanguage(%q) = %q, want kk", q, got)
		}
	}
	russian := []string{"что такое сессия", "дай расписание", "когда экзамен", "привет", "спасибо", "скинь расписание на завтра", "пиши", "напиши код"}
	for _, q := range russian {
		for _, fb := range []string{"kk", "ru", "en"} {
			if got := DetectLang(q, fb); got != "ru" {
				t.Errorf("DetectLang(%q, %s) = %s, want ru", q, fb, got)
			}
		}
	}
	for _, q := range []string{"exam schedule please", "hi", "thanks"} {
		for _, fb := range []string{"kk", "ru"} {
			if got := DetectLang(q, fb); got != "en" {
				t.Errorf("DetectLang(%q, %s) = %s, want en", q, fb, got)
			}
		}
	}
	// neutral: loanwords shared by both languages, a bare code, digits, an emoji keep the caller's fallback
	for _, q := range []string{"ок", "сессия", "экзамен", "группа", "расписание", "06-057-25-02", "2026", "👍", "сессия экзамен"} {
		for fb, want := range map[string]string{"kk": "kk", "ru": "ru", "en": "en", "": "kk"} {
			if got := DetectLang(q, fb); got != want {
				t.Errorf("neutral DetectLang(%q, %q) = %s, want %s", q, fb, got, want)
			}
		}
		if got := messageLanguage(q); got != "" {
			t.Errorf("neutral messageLanguage(%q) = %q, want none", q, got)
		}
	}
}

// The state line, the code-built replies and the tools of one turn use one language: the one DetectLang decided.
func TestV2LanguageLineFollowsTheTurnLanguage(t *testing.T) {
	for _, q := range []string{
		"бизге сессия расписаниесин жибериндерши экзамен кашан", "сессия кестесин жиберш", "дай расписание", "ок", "06-057-25-02",
		"exam schedule please", "explain производная and gradient descent please", "ну короче берш анау",
	} {
		for _, fb := range []string{"kk", "ru", "en"} {
			lang := DetectLang(q, fb)
			state := (&v2Turn{q: q, lang: lang}).langState(nil)
			want := map[string]string{"kk": "Kazakh.", "ru": "Russian.", "en": "English."}[lang]
			if len(state) != 1 || !strings.Contains(state[0], v2LangPrefix+" "+want) {
				t.Errorf("%q (fallback %s): turn language %s, state %q", q, fb, lang, state)
			}
		}
	}
}

// examLangAsk records the language of each exam lookup.
type examLangAsk struct {
	mu    sync.Mutex
	langs []string
}

func useExamLangAsk(t *testing.T) *examLangAsk {
	t.Helper()
	x := &examLangAsk{}
	old := Ask
	Ask = func(_ context.Context, lang, _, q string, _ chat.Tone, _ func(string) bool) (string, error) {
		x.mu.Lock()
		defer x.mu.Unlock()
		x.langs = append(x.langs, lang)
		return tr(lang, "Сессия кестесі: ", "Расписание сессии: ", "Exam schedule: ") + examGroupCode(q), nil
	}
	t.Cleanup(func() { Ask = old })
	return x
}

func (x *examLangAsk) got() []string {
	x.mu.Lock()
	defer x.mu.Unlock()
	return append([]string(nil), x.langs...)
}

// A linked account whose profile language is Russian writes Kazakh without the special letters: the clarifying
// question, the model's state line and the continued lookup are Kazakh.
func TestV2PrivateKazakhWithoutLettersOnARussianProfile(t *testing.T) {
	s := v2env(t, true)
	useLiveMemory(t)
	useExamLangAsk(t)
	noGroupDay(t)
	uid := newUser(t, "ru")
	who := nextChat(false)
	linkChat(t, s, uid, who)
	m := useModel(t, callStep("exam_schedule", `{"request":"сессия кестесі"}`))
	out := Handle(context.Background(), s, Incoming{ID: "kl-1", Chat: who, Text: "бизге сессия расписаниесин жибериндерши экзамен кашан"})
	if len(out) != 1 || !strings.Contains(out[0].Text, "Қай топтың") {
		t.Fatalf("the clarifying question is not Kazakh: %+v", out)
	}
	if hist := m.allText(0); !strings.Contains(hist, v2LangPrefix+" Kazakh.") || strings.Contains(hist, v2LangPrefix+" Russian.") {
		t.Fatalf("the state line is not Kazakh:\n%s", hist)
	}
	th, err := loadAgentThread(context.Background(), s, s.HashHex("chat", who), uid)
	if err != nil || !th.Exam.pending(time.Now()) || th.Exam.Lang != "kk" {
		t.Fatalf("pending marker %+v %v", th.Exam, err)
	}
}

// The exam route: the pending «which group?» of a Kazakh request typed without the special letters, then a bare code,
// answers in Kazakh (unlinked private chat and group).
func TestExamPendingKazakhWithoutLettersThenBareCode(t *testing.T) {
	s := v2env(t, true)
	noCooldown(t)
	useLiveMemory(t)
	ask := useExamLangAsk(t)
	noGroupDay(t)
	who := nextChat(false)
	useModel(t, callStep("exam_schedule", `{"request":"сессия кестесі"}`))
	out := Handle(context.Background(), s, Incoming{ID: "ek-1", Chat: who, Text: "сессия кестесин жиберш"})
	if len(out) != 1 || !strings.Contains(out[0].Text, "Қай топтың") {
		t.Fatalf("private question: %+v", out)
	}
	out = Handle(context.Background(), s, Incoming{ID: "ek-2", Chat: who, Text: "06-057-25-02"})
	if len(out) != 1 || !strings.Contains(out[0].Text, "Сессия кестесі: 06-057-25-02") {
		t.Fatalf("private bare code: %+v", out)
	}
	g, snd := nextChat(true), nextChat(false)
	useModel(t, callStep("exam_schedule", `{"request":"сессия кестесі"}`))
	out = Handle(context.Background(), s, groupIn(g, snd, "Сива, сессия кестесин жиберш"))
	if len(out) != 1 || !strings.Contains(out[0].Text, "Қай топтың") {
		t.Fatalf("group question: %+v", out)
	}
	out = Handle(context.Background(), s, groupIn(g, snd, "Сива, 06-057-25-02"))
	if len(out) != 1 || !strings.Contains(out[0].Text, "Сессия кестесі: 06-057-25-02") {
		t.Fatalf("group bare code: %+v", out)
	}
	if got := ask.got(); len(got) != 2 || got[0] != "kk" || got[1] != "kk" {
		t.Fatalf("lookup languages %v", got)
	}
}
