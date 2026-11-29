package wabot

import (
	"context"
	"strings"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
)

func TestToneOnlyForSafeGroupQuestions(t *testing.T) {
	s := env(t, true)
	ctx := context.Background()
	ask := func(t *testing.T, group bool, text string) chat.Tone {
		t.Helper()
		memLimits(t)
		ai := useAI(t)
		ai.answer = "Жауап."
		chatID, sender := nextChat(group), nextChat(false)
		if !group {
			uid := newUser(t, "kk")
			linkChat(t, s, uid, sender)
			chatID = sender
		}
		Handle(ctx, s, Incoming{Chat: chatID, Sender: sender, Group: group, Text: text})
		if ai.calls != 1 {
			t.Fatalf("%q: model calls %d", text, ai.calls)
		}
		return ai.tones[0]
	}
	if tn := ask(t, true, "Сива, грантқа қалай өтінім беремін?"); !tn.Fun {
		t.Error("a plain group question should get the fun tone")
	}
	for _, q := range []string{"Сива, атам қайтыс болды, сабаққа бара алмаймын", "Сива, оқытушы әділетсіз, шағым қайда жазамын?",
		"Сива, контракт ақшасын қалай төлеймін?", "Сива, стипендия қашан түседі?", "Сива, мені біреу қудалап жүр", "Сива, мне грустно и одиноко"} {
		if tn := ask(t, true, q); tn.Fun {
			t.Errorf("%q: fun tone on a sensitive topic", q)
		}
	}
	if tn := ask(t, false, "Грантқа қалай өтінім беремін?"); tn.Fun {
		t.Error("the fun tone in a private chat")
	}
	t.Setenv("WA_GROUP_TONE", "neutral")
	if tn := ask(t, true, "Сива, грант туралы айтшы"); tn.Fun {
		t.Error("WA_GROUP_TONE=neutral ignored")
	}
	t.Setenv("WA_GROUP_TONE", "")
	if tn := ask(t, true, "Сива, Асан туралы бір мем айтшы"); !tn.AboutPerson {
		t.Error("a question about a person is not marked")
	}
}

func TestPersonMemeNeverAboutAMember(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	ai := useAI(t)
	ai.answer = "Я тебя могну 💪 Асан, сессияны жабасың."
	out := joined(Handle(context.Background(), s, Incoming{Chat: nextChat(true), Sender: nextChat(false), Group: true, Text: "Сива, Асан туралы бірдеңе айтшы"}))
	if strings.Contains(strings.ToLower(out), "могну") {
		t.Fatalf("a never_about_person meme reached an answer about a member: %q", out)
	}
	if !ai.tones[0].AboutPerson {
		t.Fatal("not marked as about a person")
	}
	if strings.Contains(chat.ToneBlock("Асан туралы айтшы, сессияны жабамын", chat.Tone{Fun: true, AboutPerson: true}), "могну") {
		t.Fatal("the prompt offered the phrase for a question about a person")
	}
}
