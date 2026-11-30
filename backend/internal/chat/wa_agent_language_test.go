package chat

import (
	"context"
	"fmt"
	"testing"
)

func TestNaturalCorrectionHonorPositiveLanguage(t *testing.T) {
	u := newUpstream(t)
	for _, tc := range []struct{ name, text, lang, old string }{
		{"reject_old_russian_choose_kazakh", "не на русском, казакша жасаш", "kk", "ru"},
		{"reject_old_kazakh_choose_russian", "қазақша емес, на русском", "ru", "kk"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setPlannerOutput(t, u, fmt.Sprintf(`{"lang":"kk","actions":[{"kind":"quiz","source":"previous","total":24,"lang":%q}]}`, tc.lang))
			in := WAAgentInput{Text: tc.text, Lang: "kk", Source: "Разделы геометрической оптики. Свет и его преломление.", Task: WAAction{Kind: "quiz", Source: "previous", Total: 24, Lang: tc.old, LanguageExplicit: true}}
			plan, err := PlanWhatsAppTurn(context.Background(), in)
			if err != nil {
				t.Fatal(err)
			}
			if len(plan.Actions) != 1 {
				t.Fatalf("missing action: %+v", plan)
			}
			a := plan.Actions[0]
			if a.Lang != tc.lang || !a.LanguageExplicit || a.Total != 24 || a.Source != "previous" {
				t.Fatalf("correct local provider output was overwritten: expected lang=%q source=previous total=24, got %+v", tc.lang, a)
			}
		})
	}
}
