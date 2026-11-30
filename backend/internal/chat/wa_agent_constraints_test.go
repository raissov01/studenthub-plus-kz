package chat

import (
	"context"
	"testing"
)

func TestWAPlannerConstrainsMaterialAndTranslation(t *testing.T) {
	u := newUpstream(t)
	setPlannerOutput(t, u, `{"lang":"kk","reply":"","actions":[{"kind":"quiz","topic":"Оптика","source":"topic","total":8,"parts":0,"perPart":0,"split":false,"lang":"kk","languageExplicit":true}]}`)
	source := "Қазақ ұлттық университеті\nЛекция по геометрической оптике. Для описания преломления света используется показатель среды, который зависит от её физических свойств."
	p, err := PlanWhatsAppTurn(context.Background(), WAAgentInput{Text: "осы материалдан 8 сұрақ құрастыр", Lang: "kk", Source: source})
	if err != nil || len(p.Actions) != 1 {
		t.Fatal("invalid plan", err)
	}
	a := p.Actions[0]
	if a.Source != "previous" || a.Lang != "ru" || a.LanguageExplicit {
		t.Fatal("model changed a material reference into a translated free topic", a)
	}
	if p.Lang != "kk" {
		t.Fatal("material language replaced the conversation language", p.Lang)
	}
	setPlannerOutput(t, u, `{"lang":"ru","actions":[{"kind":"quiz","source":"previous","lang":"ru"}]}`)
	p, err = PlanWhatsAppTurn(context.Background(), WAAgentInput{Text: "а теперь сделай на английском", Lang: "ru", Source: source})
	if err != nil || p.Actions[0].Lang != "en" || !p.Actions[0].LanguageExplicit {
		t.Fatal("explicit translation did not override source language", p, err)
	}
	p, err = PlanWhatsAppTurn(context.Background(), WAAgentInput{Text: "те же вопросы по четыре в части", Lang: "ru", Source: source, Task: p.Actions[0]})
	if err != nil || p.Actions[0].Lang != "en" || !p.Actions[0].LanguageExplicit {
		t.Fatal("follow-up lost explicit translation", p, err)
	}
	p, err = PlanWhatsAppTurn(context.Background(), WAAgentInput{Text: "теперь эти же вопросы в двух частях", Lang: "ru", HasFile: true, Task: p.Actions[0]})
	if err != nil || p.Actions[0].Lang != "en" || !p.Actions[0].LanguageExplicit {
		t.Fatal("attachment follow-up lost explicit translation", p, err)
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
