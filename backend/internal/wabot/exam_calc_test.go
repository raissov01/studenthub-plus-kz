package wabot

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestExamGoalWithoutAnAccountAsksRatingsAndCalculates(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	ai := useAI(t)
	for _, linked := range []bool{false, true} {
		who := nextChat(false)
		if linked {
			linkChat(t, s, newUser(t, "kk"), who)
		}
		ask := func(q string) string {
			return joined(Handle(context.Background(), s, Incoming{Chat: who, Sender: who, Text: q}))
		}
		out := ask("гпа емес маған 4 деген бағаға жету үшін сессиядан неше балл алуым керек соны қарағым келіп тұр")
		if !strings.Contains(out, "Р1=80") || strings.Contains(out, "/settings") {
			t.Fatal("exam target became account/grades command", out)
		}
		out = ask("Р1=80, Р2=85")
		if !strings.Contains(out, "кемінде 52/100") && !strings.Contains(out, "кемінде 52/100*") {
			t.Fatal("wrong exam target", out)
		}
	}
	if ai.calls != 0 {
		t.Fatal("deterministic calculation called the model")
	}
}

func TestExamCalculatorBoundsIsolationAndExpiry(t *testing.T) {
	memLimits(t)
	ctx := context.Background()
	_, ok := examCalcReply(ctx, "calc-a", "Сессиядан 5 алу үшін неше балл керек?", "kk")
	if !ok {
		t.Fatal("not recognized")
	}
	if _, ok := examCalcReply(ctx, "calc-b", "80 85", "kk"); ok {
		t.Fatal("ratings leaked across chats")
	}
	out, _ := examCalcReply(ctx, "calc-a", "РД=50", "kk")
	if !strings.Contains(joined(out), "100-ден артық") {
		t.Fatal("impossible target", out)
	}
	_, _ = examCalcReply(ctx, "calc-a", "Емтиханнан 4 үшін қанша балл?", "kk")
	out, _ = examCalcReply(ctx, "calc-a", "Р1=120, Р2=90", "kk")
	if !strings.Contains(joined(out), "0–100") {
		t.Fatal("accepted out-of-range rating", out)
	}
	out, _ = examCalcReply(ctx, "calc-a", "80 85", "kk")
	if !strings.Contains(joined(out), "52/100") {
		t.Fatal("bare pair not accepted", out)
	}
	_, _ = examCalcReply(ctx, "calc-a", "Емтиханнан 4 үшін қанша балл?", "kk")
	out, _ = examCalcReply(ctx, "calc-a", "РД=100", "kk")
	if !strings.Contains(joined(out), "50/100") {
		t.Fatal("minimum exam score lost", out)
	}
	_, _ = examCalcReply(ctx, "calc-a", "Емтиханнан 4 үшін қанша балл?", "kk")
	examCalculations.Lock()
	state := examCalculations.chats["calc-a"]
	state.updated = time.Now().Add(-16 * time.Minute)
	examCalculations.chats["calc-a"] = state
	examCalculations.Unlock()
	if _, ok := examCalcReply(ctx, "calc-a", "80 85", "kk"); ok {
		t.Fatal("expired calculator retained ratings")
	}
}
