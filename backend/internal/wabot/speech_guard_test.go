package wabot

import (
	"context"
	"testing"
)

func TestSpeechGuardBlocksProfanityBeforeProviderEvenInConstructiveText(t *testing.T) {
	env(t, true)
	memLimits(t)
	calls, _ := setupVoice(t, 200)
	for _, bad := range []string{"fuck", "f.u.c.k", "f u c k", "сука", "с.у.к.а", "cyka", "қотақ", "қ о т а қ", "бл*ядь", "қалай fuck айтады"} {
		replies, ok := spokenLiteralReplies(context.Background(), "kk", bad, false)
		if ok || len(replies) != 1 || replies[0].Audio != nil || replies[0].Text == "" || *calls != 0 {
			t.Fatalf("profanity reached TTS: %q", bad)
		}
	}
	for _, allowed := range []string{"Apple", "қазақша", "Кинематика", "2*3", "foo_bar", "су каналы"} {
		replies, ok := spokenLiteralReplies(context.Background(), "kk", allowed, false)
		if !ok || len(replies) != 1 || replies[0].Audio == nil {
			t.Fatalf("safe text refused: %q", allowed)
		}
	}
	if *calls != 6 {
		t.Fatal("unexpected provider calls", *calls)
	}
}
