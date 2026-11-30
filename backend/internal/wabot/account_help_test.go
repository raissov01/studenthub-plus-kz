package wabot

import (
	"context"
	"strings"
	"testing"
)

func TestAccountInstructionsAlwaysIncludeSiteAndRegistration(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	for _, lang := range []string{"kk", "ru", "en"} {
		for _, reply := range []string{linkHelp(lang, s), privateHint(lang), helpMenu(lang)} {
			if !strings.Contains(reply, "https://studenthub.studywithraissov.com/settings?s=notify#wa-settings") {
				t.Fatalf("missing direct link: %s", lang)
			}
		}
	}
	who := nextChat(false)
	replies := joined(Handle(context.Background(), s, Incoming{Chat: who, Sender: who, Text: "справка"}))
	if (!strings.Contains(replies, "тіркеліңіз") && !strings.Contains(replies, "зарегистрируйтесь")) || !strings.Contains(replies, "/settings?s=notify#wa-settings") {
		t.Fatal("new student got account jargon without a link")
	}
}
