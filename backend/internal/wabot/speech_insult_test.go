package wabot

import (
	"context"
	"strings"
	"testing"
)

func TestSpeechInsultingCatchesNameCallingInAllWritings(t *testing.T) {
	for _, q := range []string{
		"Айдос маймыл", "Айдос маймыл!", "айдос маймыл", "сен маймылсың", "Нұрлан ит", "Сен ақымақсың", "ты дурак", "Ты тупой", "он урод", "Ты обезьяна", "ты осёл",
		"м а й м ы л", "м.а.й.м.ы.л", "маймыл", "мaймыл", "Aйдос mаймыл", "Айдос м-а-й-м-ы-л", "you are a loser", "Азамат — идиот", "Бекзат дурак", "@77010000001 маймыл", "Марат свинья",
	} {
		if !speechInsulting(q) && !speechAbusive(q) {
			t.Errorf("%q must not be read aloud", q)
		}
	}
	for _, q := range []string{
		"Apple", "Привет, как дела", "Маймылдар приматтар қатарына жатады және ағаштарда тіршілік етеді", "Собаки хорошо поддаются дрессировке и живут рядом с людьми",
		"Сәлем, бүгін ауа райы жақсы", "Ұйымдастыру комитеті сабақ кестесін жариялады", "The monkey is a primate that lives in trees",
		"Завтра в 9:00 лекция по физике в аудитории 305", "Ит — адамның досы және адал жануар болып саналады", "Спасибо за помощь, увидимся завтра",
	} {
		if speechInsulting(q) || speechAbusive(q) {
			t.Errorf("%q is neutral and must be readable", q)
		}
	}
}

func TestGs2NeverVoicesAnInsultAndNeverStoresIt(t *testing.T) {
	s := v2env(t, true)
	useAI(t)
	m := useModel(t, sayStep("x"))
	calls, _ := setupVoice(t, 200)
	for _, v2 := range []bool{true, false} {
		t.Setenv("WA_AGENT_V2", map[bool]string{true: "true", false: "false"}[v2])
		for _, q := range []string{"гс2 Айдос маймыл", "гс2 сен ақымақсың", "гс2 м а й м ы л", "гс2 Азамат — идиот"} {
			g := nextChat(true)
			out := Handle(context.Background(), s, groupIn(g, nextChat(false), "Сива, "+q))
			if len(out) != 1 || out[0].Audio != nil || out[0].Text == "" {
				t.Errorf("v2=%v %q: expected a polite refusal, got %+v", v2, q, out)
			}
			for _, turn := range groupContexts.load(context.Background(), s, g).turns {
				if c, _ := turn.Content.(string); strings.Contains(strings.ToLower(c), "маймыл") || strings.Contains(c, "идиот") {
					t.Errorf("v2=%v %q: the refused text was written to the group context", v2, q)
				}
			}
			// the same in a private chat
			p := Handle(context.Background(), s, Incoming{ID: "pv" + itoa(len(q)), Chat: nextChat(false), Text: q})
			for _, r := range p {
				if r.Audio != nil {
					t.Errorf("v2=%v private %q was spoken", v2, q)
				}
			}
		}
	}
	if *calls != 0 || m.calls() != 0 {
		t.Fatalf("speech calls %d, agent model calls %d", *calls, m.calls())
	}
}

func TestGs2ReadsNeutralTextAloud(t *testing.T) {
	s := v2env(t, true)
	useAI(t)
	useModel(t, sayStep("x"))
	calls, body := setupVoice(t, 200)
	out := Handle(context.Background(), s, groupIn(nextChat(true), nextChat(false), "Сива, гс2 Маймылдар приматтар қатарына жатады"))
	if len(out) != 1 || out[0].Audio == nil || *calls != 1 || (*body)["text"] != "Маймылдар приматтар қатарына жатады" {
		t.Fatalf("a neutral text must be spoken: %+v calls=%d", out, *calls)
	}
}
