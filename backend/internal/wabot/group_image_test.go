package wabot

import (
	"context"
	"errors"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"strings"
	"testing"
)

func TestGroupPhotoRequiresAddressingAndReadsSource(t *testing.T) {
	for _, kind := range []string{"passive", "reply", "caption", "failed", "private"} {
		t.Run(kind, func(t *testing.T) {
			s := env(t, true)
			memLimits(t)
			oldRead, oldAsk := ReadImage, Ask
			t.Cleanup(func() { ReadImage = oldRead; Ask = oldAsk })
			reads, answers := 0, 0
			ReadImage = func(context.Context, []byte) (string, error) {
				reads++
				if kind == "failed" {
					return "", errors.New("provider unavailable")
				}
				if kind == "private" {
					return "ИИН: 990101123456", nil
				}
				return "Тақырып 10. Кеңестік мемлекеттік құрылыс. [cropped]", nil
			}
			Ask = func(ctx context.Context, lang, mode, q string, _ chat.Tone, _ func(string) bool) (string, error) {
				answers++
				if mode != chat.WAGroup || lang != "kk" || !strings.Contains(chat.WhatsAppImageText(ctx), "Тақырып 10") || !strings.Contains(q, "Фотодағы") {
					t.Fatal("image source or task lost")
				}
				return "Фотода кеңестік құрылыс туралы. Төменгі бөлігі қиылған.", nil
			}
			who := nextChat(true)
			in := Incoming{ID: kind, Chat: who, Sender: nextChat(false), Group: true, ReplyToBot: kind != "passive", Document: &Document{Mime: "image/jpeg", Data: []byte("image")}}
			if kind == "caption" {
				in.Text = "Сива"
				in.ReplyToBot = false
			}
			got := Handle(context.Background(), s, in)
			if kind == "passive" {
				if reads != 0 || answers != 0 || len(got) != 0 {
					t.Fatal("passive photo processed")
				}
				return
			}
			if reads != 1 || len(got) != 1 || !got[0].Quote {
				t.Fatal("addressed photo ignored")
			}
			want := 1
			if kind == "private" || kind == "failed" {
				want = 0
			}
			if answers != want {
				t.Fatal("image guard bypassed")
			}
		})
	}
}
func TestGroupDismissalsStaySilent(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	ai := useAI(t)
	for _, q := range []string{"Сива, шығып кет группадан", "Сива, пайдаң жоқ екен", "Сива, кое", "Сива, Базар жок", "Сива, ХЭАХАХАХАХА"} {
		who := nextChat(true)
		if got := Handle(context.Background(), s, Incoming{ID: q, Chat: who, Sender: nextChat(false), Group: true, Text: q}); len(got) != 0 {
			t.Errorf("chatter got response: %q", q)
		}
	}
	if ai.calls != 0 {
		t.Fatal("chatter reached model")
	}
	if GroupChatter("Кеңестік кезең туралы түсіндір") {
		t.Fatal("study question suppressed")
	}
}

func TestGeneralGradeRulesDoNotRequirePrivateAccount(t *testing.T) {
	for _, q := range []string{"Сива емтиханға жіберу баллы қалай есептелінеді", "Баға қалай есептеледі?", "Как рассчитывается рейтинг допуска?", "Что такое GPA?", "How is the final grade calculated?"} {
		if GroupPersonal(q) || isGradeQuestion(q) {
			t.Errorf("general explanation marked personal: %q", q)
		}
		s := env(t, true)
		memLimits(t)
		ai := useAI(t)
		ai.answer = "SIVA-дағы әдепкі есеп: рұқсат рейтингі = (Р1 + Р2) / 2."
		who := nextChat(true)
		got := Handle(context.Background(), s, Incoming{ID: q, Chat: who, Sender: nextChat(false), Group: true, Text: q, Mentioned: true})
		if ai.calls != 1 || len(got) != 1 || strings.Contains(got[0].Text, "WhatsApp қосу") {
			t.Errorf("general rule did not reach model: %q", q)
		}
	}
	for _, q := range []string{"Менің бағаларымды көрсет және қалай есептелетінін түсіндір", "Покажи мои оценки и как рассчитывается GPA", "ЖСН 990101123456 бойынша баға қалай есептеледі"} {
		if generalGradeExplanation(q) {
			t.Errorf("personal lookup bypassed protection: %q", q)
		}
	}
}
