package chat

import (
	"context"
	"testing"
)

func TestWAPlannerConstrainsMaterialAndTranslation(t *testing.T) {
	u := newUpstream(t)
	setPlannerOutput(t, u, `{"lang":"kk","reply":"","actions":[{"kind":"quiz","topic":"Оптика","source":"topic","total":8,"parts":0,"perPart":0,"split":false,"lang":"kk","languageExplicit":true}]}`)
	p, err := PlanWhatsAppTurn(context.Background(), WAAgentInput{Text: "по этому материалу сделай тест из8вопросов", Lang: "ru", Source: "1. Закон преломления\n2. Скорость света"})
	if err != nil || len(p.Actions) != 1 {
		t.Fatal("invalid plan", err)
	}
	a := p.Actions[0]
	if a.Source != "previous" || a.Lang != "ru" || a.LanguageExplicit {
		t.Fatal("model changed a material reference into a translated free topic", a)
	}
}
func TestWAPlannerPartitionFlagIsConsistent(t *testing.T) {
	u := newUpstream(t)
	setPlannerOutput(t, u, `{"lang":"kk","actions":[{"kind":"quiz","source":"topic","topic":"Физика","total":200,"perPart":50,"parts":0,"split":false,"lang":"kk"}]}`)
	p, err := PlanWhatsAppTurn(context.Background(), WAAgentInput{Text: "200 сұрақ50-денбөл", Lang: "kk"})
	if err != nil || !p.Actions[0].Split {
		t.Fatal("partition intent not preserved", err)
	}
}
