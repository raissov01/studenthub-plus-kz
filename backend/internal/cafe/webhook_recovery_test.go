package cafe

import (
	"net/http"
	"testing"
)

func TestWebhookReplaysEarlyReceipt(t *testing.T) {
	useFakes(t)
	f := newCafe(t, "kaspi")
	order := place(t, f, newUser(t, "student"), "kaspi")
	const op = "9007199254740993"
	payload := map[string]any{"event": "payment.success", "paymentId": op, "status": "Processed", "amount": float64(order.Total) / 100}
	w := webhookCall(t, payload)
	if w.Code != http.StatusConflict {
		t.Fatalf("early delivery: %d %s", w.Code, w.Body)
	}
	if state := scalar[string](t, `select outcome from cafe_kaspi_webhooks where operation_id = $1`, op); state != "unknown_operation" {
		t.Fatalf("early receipt outcome: %s", state)
	}

	exec(t, `update cafe_orders set payment_status = 'pending', kaspi_operation_id = $2 where id = $1`, order.ID, op)
	for _, outcome := range []string{"paid", "duplicate"} {
		w = webhookCall(t, payload)
		receipt := decode[struct {
			OK              bool
			Outcome         string
			PreviousOutcome string
		}](t, w)
		if w.Code != http.StatusOK || !receipt.OK || receipt.Outcome != outcome {
			t.Fatalf("want %q: %d %s", outcome, w.Code, w.Body)
		}
		if outcome == "duplicate" && receipt.PreviousOutcome != "paid" {
			t.Fatalf("duplicate receipt omitted the prior paid outcome: %s", w.Body)
		}
	}
	if n := scalar[int](t, `select count(*) from cafe_order_events where order_id = $1 and kind = 'paid'`, order.ID); n != 1 {
		t.Fatalf("paid events: %d", n)
	}
	if n := scalar[int](t, `select count(*) from cafe_kaspi_webhooks where operation_id = $1 and outcome = 'paid'`, op); n != 1 {
		t.Fatalf("final receipts: %d", n)
	}
}
