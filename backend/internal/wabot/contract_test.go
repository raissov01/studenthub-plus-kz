package wabot

import (
	"context"
	"strings"
	"testing"
)

func TestContractRequestUsesRelevantServicesAndKeepsConfirmation(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	ai := useAI(t)
	f := useTools(t)
	f.services = append(f.services, CertService{ID: 33, Tier: 1, Online: true, Name: [3]string{"Білім беру қызметі келісімшарты (грант)", "Договор образовательных услуг (грант)", "Education services contract (grant)"}}, CertService{ID: 36, Tier: 1, Online: true, Name: [3]string{"Грант келісімшарты", "Договор: грант", "Contract: grant"}})
	uid := newUser(t, "kk")
	who := nextChat(false)
	linkChat(t, s, uid, who)
	for _, q := range []string{"Маған договор об оказаний услуг керек", "Сива, білім беру келісімшарты керек"} {
		if ParseCommand(q) != CmdCert {
			t.Fatalf("contract not recognized: %s", q)
		}
		out := joined(Handle(context.Background(), s, Incoming{Chat: who, Sender: who, Text: q}))
		if !strings.Contains(out, "Білім беру қызметі") || strings.Contains(out, "Транскрипт") || strings.Contains(out, "Грант келісімшарты\n") {
			t.Fatal("request not focused on education contracts", out)
		}
	}
	if ai.calls != 0 || len(f.submits) != 0 {
		t.Fatal("contract request reached AI or submitted without confirmation")
	}
}
