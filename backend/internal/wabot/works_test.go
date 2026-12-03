package wabot

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

// fakeWorks is the engine: the WhatsApp price list of gylym-bot and a scripted order status.
type fakeWorks struct {
	created  []WorkOrder
	receipts []string // "<order>:<user>:<file name>:<bytes>"
	cancels  []string // "<order>:<user>"
	statuses int
	status   WorkStatus
	price    func(kind string, size int, photos bool) int
	create   func(o WorkOrder) (WorkStatus, error)
	receipt  error
	statusEr error
	files    map[string][]byte
}

func gylymPrice(kind string, size int, photos bool) int {
	base := 750
	switch {
	case kind == workReferat && size == 4:
		return 990 // the engine's fixed price (WA_REFERAT_PRICE_OVERRIDES)
	case kind == workReferat:
		base = 590 + 50*size
	case photos:
		base = 850
	}
	return (base*135 + 2500) / 5000 * 50 // × 1.35, to the nearest 50, half up
}

func (f *fakeWorks) Ready() bool { return true }
func (f *fakeWorks) Quote(_ context.Context, kind string, size int, photos bool) (int, error) {
	return f.price(kind, size, photos), nil
}
func (f *fakeWorks) Create(_ context.Context, o WorkOrder) (WorkStatus, error) {
	f.created = append(f.created, o)
	if f.create != nil {
		return f.create(o)
	}
	st := WorkStatus{OrderID: 41, Status: "awaiting_payment", Price: f.price(o.Kind, o.Size, o.Photos)}
	st.Due = st.Price
	st.Kaspi.Name, st.Kaspi.Phone = "Тест А.", "+7 7XX XXX XX XX"
	return st, nil
}
func (f *fakeWorks) Receipt(_ context.Context, id int64, user, name string, data []byte) (WorkStatus, error) {
	f.receipts = append(f.receipts, fmt.Sprintf("%d:%s:%s:%d", id, user, name, len(data)))
	if f.receipt != nil {
		return WorkStatus{}, f.receipt
	}
	return f.status, nil
}
func (f *fakeWorks) Status(context.Context, int64, string) (WorkStatus, error) {
	f.statuses++
	return f.status, f.statusEr
}
func (f *fakeWorks) Cancel(_ context.Context, id int64, user string) error {
	f.cancels = append(f.cancels, fmt.Sprintf("%d:%s", id, user))
	return nil
}
func (f *fakeWorks) File(_ context.Context, token string, limit int64) ([]byte, error) {
	data, ok := f.files[token]
	if !ok {
		return nil, errors.New("no such file")
	}
	if int64(len(data)) > limit {
		return nil, errWorkFileLarge
	}
	return data, nil
}

// worksEnv: the agent with FEATURE_WA_WORKS on and the fake engine.
func worksEnv(t *testing.T) (Settings, *fakeWorks) {
	t.Helper()
	s := v2env(t, true)
	t.Setenv("FEATURE_WA_WORKS", "true")
	f := &fakeWorks{price: gylymPrice, files: map[string][]byte{}}
	old := Works
	Works = f
	t.Cleanup(func() { Works = old })
	// The background worker takes whatever is due: orders left by an earlier test would be stepped with this engine.
	if err := db.Tx(context.Background(), func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), `delete from wa_works`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return s, f
}

func tell(t *testing.T, s Settings, who, id, msg string) string {
	t.Helper()
	return joined(Handle(context.Background(), s, Incoming{ID: id, Chat: who, Text: msg}))
}

func openWork(t *testing.T, s Settings, who string) *workRow {
	t.Helper()
	w, err := loadWork(context.Background(), s, who)
	if err != nil {
		t.Fatalf("load work: %v", err)
	}
	return w
}

// workOutbox returns the 'work' deliveries queued for one chat, oldest first.
func workOutbox(t *testing.T, s Settings, who string) []OutMsg {
	t.Helper()
	var out []OutMsg
	err := db.Tx(context.Background(), func(tx pgx.Tx) error {
		r, err := tx.Query(context.Background(), `select chat_enc, body, doc_name, doc_mime, coalesce(doc_data, ''::bytea)
			from wa_outbox where delivery_kind = 'work' order by delivery_seq`)
		if err != nil {
			return err
		}
		defer r.Close()
		for r.Next() {
			var enc, body, name, mime string
			var data []byte
			if err := r.Scan(&enc, &body, &name, &mime, &data); err != nil {
				return err
			}
			if chat, err := s.Open(0, enc); err != nil || chat != who {
				continue
			}
			m := OutMsg{Chat: who, Text: body}
			if name != "" {
				m.Document = &Document{FileName: name, Mime: mime, Data: data}
			}
			out = append(out, m)
		}
		return r.Err()
	})
	if err != nil {
		t.Fatalf("outbox: %v", err)
	}
	return out
}

func stepDue(t *testing.T, s Settings) {
	t.Helper()
	if err := db.Tx(context.Background(), func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), `update wa_works set next_at = now() where phase in ('uploading','checking','working')`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	runDueWorks(context.Background(), s)
}

// quoted brings a chat to a shown quote for a 5-page referat.
func quoted(t *testing.T, s Settings, who string) {
	t.Helper()
	useModel(t, callStep("order_work", `{"kind":"referat","topic":"Экология мәселелері","size":5}`))
	if out := tell(t, s, who, "q-"+who, "экология мәселелері туралы 5 беттік реферат керек"); !strings.Contains(out, "1 150 ₸") {
		t.Fatalf("quote: %q", out)
	}
}

func TestWorksToolAbsentWhileFlagIsOff(t *testing.T) {
	s := v2env(t, true)
	old := Works
	Works = &fakeWorks{price: gylymPrice}
	t.Cleanup(func() { Works = old })
	m := useModel(t, sayStep("жауап"))
	who := nextChat(false)
	tell(t, s, who, "off-1", "маған экологиядан 12 слайд презентация керек")
	Handle(context.Background(), s, groupIn(nextChat(true), nextChat(false), "Сива, реферат жасап берші"))
	if m.calls() != 2 {
		t.Fatalf("model calls: %d", m.calls())
	}
	for i := 0; i < 2; i++ {
		if contains(m.toolNames(i), "order_work") {
			t.Errorf("turn %d offers order_work with the flag off: %v", i, m.toolNames(i))
		}
		if strings.Contains(m.allText(i), "Paid ready-made") || strings.Contains(m.allText(i), "Ready-made presentations") {
			t.Errorf("turn %d mentions paid works with the flag off", i)
		}
	}
	if openWork(t, s, who) != nil {
		t.Fatal("a draft exists with the flag off")
	}
	// and a call by name finds nothing to run
	useModel(t, callStep("order_work", `{"kind":"deck","topic":"Экология"}`), sayStep("жай жауап"))
	if out := tell(t, s, who, "off-2", "презентация керек"); strings.Contains(out, "₸") || openWork(t, s, who) != nil {
		t.Fatalf("order_work ran with the flag off: %q", out)
	}
}

func TestWorksGroupOnlyPointsToPrivateChat(t *testing.T) {
	s, f := worksEnv(t)
	noCooldown(t)
	m := useModel(t, callStep("order_work", `{}`))
	g := nextChat(true)
	out := Handle(context.Background(), s, groupIn(g, nextChat(false), "Сива, экологиядан презентация жасап берші"))
	if len(out) != 1 || !strings.Contains(out[0].Text, "жеке чатта") || strings.Contains(out[0].Text, "₸") {
		t.Fatalf("group reply: %+v", out)
	}
	if !contains(m.toolNames(0), "order_work") || len(f.created) != 0 {
		t.Fatalf("tools=%v created=%d", m.toolNames(0), len(f.created))
	}
	var n int
	if err := db.QueryRow(context.Background(), `select count(*) from wa_works where chat_hash = $1`, s.HashHex("chat", g)).Scan(&n); err != nil || n != 0 {
		t.Fatalf("a group got an order dialog: %d %v", n, err)
	}
	// even a direct call with arguments cannot start one in a group
	e := &v2Turn{s: s, in: groupIn(g, nextChat(false), "x"), group: true, thread: &agentThread{}}
	if res, _ := e.runOrderWork(context.Background(), []byte(`{"kind":"deck","topic":"Экология"}`)); res.Final || len(e.replies) != 0 {
		t.Fatalf("private executor ran in a group: %+v", res)
	}
}

func TestWorksIntentBecomesQuoteAndNeverAnOrder(t *testing.T) {
	s, f := worksEnv(t)
	who := nextChat(false)
	m := useModel(t, callStep("order_work", `{"kind":"deck","topic":"Экология","size":12}`))
	out := tell(t, s, who, "i-1", "маған экологиядан 12 слайд презентация керек")
	for _, want := range []string{"Презентация: «Экология»", "12 слайд", "қазақ тілінде", "фотосыз", "1 000 ₸", "1 150 ₸", "«иә»"} {
		if !strings.Contains(out, want) {
			t.Errorf("quote lacks %q: %q", want, out)
		}
	}
	if m.calls() != 1 || !contains(m.toolNames(0), "order_work") {
		t.Fatalf("calls=%d tools=%v", m.calls(), m.toolNames(0))
	}
	if !strings.Contains(m.allText(0), "Paid ready-made works exist") {
		t.Error("the model is not told about paid works")
	}
	w := openWork(t, s, who)
	if w == nil || w.Phase != workQuoted || w.Price != 1000 || w.Size != 12 || w.Lang != "kk" || len(f.created) != 0 {
		t.Fatalf("state: %+v created=%d", w, len(f.created))
	}
}

func TestWorksAsksMissingParametersOneAtATime(t *testing.T) {
	s, f := worksEnv(t)
	who := nextChat(false)
	useModel(t, callStep("order_work", `{}`))
	if out := tell(t, s, who, "m-1", "маған жұмыс жасап берші"); !strings.Contains(out, "презентация ма, реферат па") {
		t.Fatalf("kind question: %q", out)
	}
	useModel(t, callStep("order_work", `{"kind":"referat"}`))
	if out := tell(t, s, who, "m-2", "реферат"); !strings.Contains(out, "тақырыбы қандай") || strings.Contains(out, "бет") {
		t.Fatalf("topic question: %q", out)
	}
	m := useModel(t, callStep("order_work", `{"topic":"Қазақстан экологиясы"}`))
	out := tell(t, s, who, "m-3", "Қазақстан экологиясы")
	if !strings.Contains(out, "5, 8 не 15") || !strings.Contains(out, "4–20") || strings.Contains(out, "₸") {
		t.Fatalf("size question: %q", out)
	}
	if !strings.Contains(m.allText(0), `asked for "topic"`) {
		t.Error("the model does not see which slot is open")
	}
	// the number that answers the size is the server's: no model call
	m = useModel(t, failStep())
	out = tell(t, s, who, "m-4", "8")
	if m.calls() != 0 || !strings.Contains(out, "8 бет") || !strings.Contains(out, "1 350 ₸") {
		t.Fatalf("size answer: calls=%d %q", m.calls(), out)
	}
	if len(f.created) != 0 {
		t.Fatal("an order was created before the approval")
	}
}

func TestWorksReferatPagesQuickChoicesCustomAndOutOfRange(t *testing.T) {
	s, f := worksEnv(t)
	for pages, price := range map[string]string{"5": "1 150 ₸", "8": "1 350 ₸", "15": "1 800 ₸", "11": "1 550 ₸", "4": "990 ₸", "20 бет": "2 150 ₸"} {
		who := nextChat(false)
		useModel(t, callStep("order_work", `{"kind":"referat","topic":"Экология"}`))
		tell(t, s, who, "p-1-"+pages, "экологиядан реферат керек")
		m := useModel(t, failStep())
		if out := tell(t, s, who, "p-2-"+pages, pages); m.calls() != 0 || !strings.Contains(out, price) {
			t.Errorf("%s pages: calls=%d %q", pages, m.calls(), out)
		}
	}
	who := nextChat(false)
	useModel(t, callStep("order_work", `{"kind":"referat","topic":"Экология"}`))
	tell(t, s, who, "r-1", "экологиядан реферат керек")
	m := useModel(t, failStep())
	for i, bad := range []string{"25", "3", "30", "0 бет"} {
		out := tell(t, s, who, fmt.Sprintf("r-bad-%d", i), bad)
		if bad == "0 бет" {
			continue // «0» alone is a cancel word; with a unit it is a size
		}
		if !strings.Contains(out, "4 пен 20 бет аралығында") || strings.Contains(out, "₸") {
			t.Errorf("%s pages must be asked again politely: %q", bad, out)
		}
		if w := openWork(t, s, who); w == nil || w.Phase != workDraft || w.Size != 0 {
			t.Fatalf("%s pages changed the draft: %+v", bad, w)
		}
	}
	if out := tell(t, s, who, "r-ok", "14"); m.calls() != 0 || !strings.Contains(out, "14 бет") || !strings.Contains(out, "1 750 ₸") {
		t.Fatalf("a valid number after refusals: %q", out)
	}
	if len(f.created) != 0 {
		t.Fatal("an order was created without approval")
	}
}

func TestWorksSizeMustComeFromTheStudent(t *testing.T) {
	s, _ := worksEnv(t)
	who := nextChat(false)
	useModel(t, callStep("order_work", `{"kind":"referat","topic":"Экология","size":15}`))
	if out := tell(t, s, who, "g-1", "экологиядан реферат керек"); !strings.Contains(out, "Неше бет") || strings.Contains(out, "₸") {
		t.Fatalf("an invented size was accepted: %q", out)
	}
	// a deck without a stated size gets the default, never the model's number
	who = nextChat(false)
	useModel(t, callStep("order_work", `{"kind":"deck","topic":"Экология","size":18}`))
	if out := tell(t, s, who, "g-2", "экологиядан презентация керек"); !strings.Contains(out, "10 слайд") {
		t.Fatalf("deck default: %q", out)
	}
	who = nextChat(false)
	useModel(t, callStep("order_work", `{"kind":"deck","topic":"Экология","size":30}`))
	if out := tell(t, s, who, "g-3", "экологиядан 30 слайд презентация керек"); !strings.Contains(out, "8 пен 20 аралығында") || strings.Contains(out, "₸") {
		t.Fatalf("deck out of range: %q", out)
	}
}

func TestWorksOrderNeedsTheStudentsOwnYes(t *testing.T) {
	s, f := worksEnv(t)
	who := nextChat(false)
	quoted(t, s, who)

	// anything but a yes goes to the model, which is told to ask what to change; nothing is ordered
	m := useModel(t, sayStep("Нені өзгертейін: тақырыпты, көлемді, тілді ме? Әлде тоқтатайын ба?"))
	if out := tell(t, s, who, "a-1", "мм білмеймін, қымбат сияқты"); !strings.Contains(out, "өзгертейін") {
		t.Fatalf("unclear reply: %q", out)
	}
	if m.calls() != 1 || !strings.Contains(m.allText(0), "Never treat it as an approval") || len(f.created) != 0 {
		t.Fatalf("calls=%d created=%d", m.calls(), len(f.created))
	}
	// after another answer of the bot a bare yes no longer answers the quote: it is shown again, nothing is ordered
	m = useModel(t, failStep())
	if out := tell(t, s, who, "a-2b", "иә"); m.calls() != 0 || !strings.Contains(out, "1 150 ₸") || !strings.Contains(out, "«иә»") || len(f.created) != 0 {
		t.Fatalf("a yes that does not follow the quote: %q created=%d", out, len(f.created))
	}
	// the model cannot approve: its tool call only re-shows the quote
	useModel(t, callStep("order_work", `{"action":"order","kind":"referat","topic":"Экология мәселелері"}`))
	if out := tell(t, s, who, "a-2", "иә деп ойлаймын, бірақ..."); !strings.Contains(out, "«иә»") || len(f.created) != 0 {
		t.Fatalf("model approved: %q created=%d", out, len(f.created))
	}
	// a forwarded yes or one sent with a file is not the student's own approval
	m = useModel(t, sayStep("жауап"))
	Handle(context.Background(), s, Incoming{ID: "a-3", Chat: who, Text: "иә", Forwarded: true})
	if len(f.created) != 0 {
		t.Fatal("a forwarded yes created an order")
	}
	// a change re-quotes and still waits
	useModel(t, callStep("order_work", `{"size":8}`))
	if out := tell(t, s, who, "a-4", "8 бет болсыншы"); !strings.Contains(out, "1 350 ₸") || len(f.created) != 0 {
		t.Fatalf("change: %q", out)
	}

	m = useModel(t, failStep())
	out := tell(t, s, who, "a-5", "Иә")
	if m.calls() != 0 || len(f.created) != 1 {
		t.Fatalf("yes: calls=%d created=%d %q", m.calls(), len(f.created), out)
	}
	for _, want := range []string{"№41", "1 350 ₸", "Kaspi", "+7 7XX XXX XX XX", "Тест А.", "чекті"} {
		if !strings.Contains(out, want) {
			t.Errorf("payment instructions lack %q: %q", want, out)
		}
	}
	o := f.created[0]
	if o.Kind != workReferat || o.Size != 8 || o.Lang != "kk" || o.Topic != "Экология мәселелері" || o.Key == "" {
		t.Fatalf("order: %+v", o)
	}
	// the engine never sees the number
	if o.User != worksUser(s, who) || len(o.User) != 64 || strings.Contains(o.User, strings.TrimSuffix(who, "@s.whatsapp.net")) {
		t.Fatalf("wa_user: %q", o.User)
	}
	if w := openWork(t, s, who); w.Phase != workAwaiting || w.OrderID != 41 {
		t.Fatalf("phase: %+v", w)
	}
	// the same WhatsApp event again, and another yes, order nothing more
	tell(t, s, who, "a-5", "Иә")
	useModel(t, sayStep("жауап"))
	tell(t, s, who, "a-6", "иә")
	if len(f.created) != 1 {
		t.Fatalf("orders: %d", len(f.created))
	}
}

func TestWorksAcceptsRussianAndOkAsApproval(t *testing.T) {
	for i, yes := range []string{"да", "ok", "Ок.", "yes"} {
		s, f := worksEnv(t)
		who := nextChat(false)
		useModel(t, callStep("order_work", `{"kind":"deck","topic":"Экология Казахстана","size":10}`))
		if out := tell(t, s, who, fmt.Sprintf("y-q-%d", i), "нужна презентация по экологии Казахстана на 10 слайдов"); !strings.Contains(out, "Цена: *1 000 ₸*") {
			t.Fatalf("russian quote: %q", out)
		}
		useModel(t, failStep())
		out := tell(t, s, who, fmt.Sprintf("y-%d", i), yes)
		if len(f.created) != 1 || !strings.Contains(out, "Заказ №41") || f.created[0].Lang != "ru" {
			t.Fatalf("%q: created=%d %q", yes, len(f.created), out)
		}
	}
}

func TestWorksNoCancelsAndYesWithoutQuoteOrdersNothing(t *testing.T) {
	s, f := worksEnv(t)
	who := nextChat(false)
	useModel(t, sayStep("жауап"))
	tell(t, s, who, "n-0", "иә")
	if len(f.created) != 0 {
		t.Fatal("a yes without a quote created an order")
	}
	quoted(t, s, who)
	m := useModel(t, failStep())
	if out := tell(t, s, who, "n-1", "жоқ"); m.calls() != 0 || !strings.Contains(out, "тоқтатылды") {
		t.Fatalf("cancel: %q", out)
	}
	if openWork(t, s, who) != nil || len(f.created) != 0 {
		t.Fatal("the dialog stayed open after «жоқ»")
	}
	useModel(t, sayStep("жауап"))
	tell(t, s, who, "n-2", "иә")
	if len(f.created) != 0 {
		t.Fatal("a yes after the cancel created an order")
	}
}

func TestWorksPriceChangeAsksAgain(t *testing.T) {
	s, f := worksEnv(t)
	who := nextChat(false)
	quoted(t, s, who)
	// the price rose after the quote: the engine refuses to create at the old one and creates nothing
	f.price = func(string, int, bool) int { return 1300 }
	f.create = func(o WorkOrder) (WorkStatus, error) {
		if o.Price != 1300 {
			return WorkStatus{}, &WorksError{Code: "price_changed", Status: 409}
		}
		return WorkStatus{OrderID: 50, Status: "awaiting_payment", Price: 1300, Due: 1300}, nil
	}
	useModel(t, failStep())
	out := tell(t, s, who, "c-1", "иә")
	if !strings.Contains(out, "Баға өзгеріпті") || !strings.Contains(out, "1 300 ₸") || strings.Contains(out, "Kaspi") {
		t.Fatalf("changed price: %q", out)
	}
	if w := openWork(t, s, who); w.Phase != workQuoted || w.OrderID != 0 || f.created[0].Price != 1150 || len(f.cancels) != 0 {
		t.Fatalf("phase: %+v sent price %d", w, f.created[0].Price)
	}
	out = tell(t, s, who, "c-2", "иә")
	if !strings.Contains(out, "№50") || f.created[0].Key == f.created[1].Key || f.created[1].Price != 1300 {
		t.Fatalf("second yes: %q keys=%q/%q", out, f.created[0].Key, f.created[1].Key)
	}
}

func TestWorksOrderAtAnUnapprovedPriceIsCancelledPaidOrNot(t *testing.T) {
	for _, status := range []string{"awaiting_payment", "paid"} {
		s, f := worksEnv(t)
		who := nextChat(false)
		quoted(t, s, who)
		// an engine that created the order anyway, at another price; «paid» = the balance covered it at once
		f.create = func(WorkOrder) (WorkStatus, error) {
			return WorkStatus{OrderID: 50, Status: status, Price: 1300, Due: 1300}, nil
		}
		useModel(t, failStep())
		out := tell(t, s, who, "u-"+status, "иә")
		if !strings.Contains(out, "Баға өзгеріпті") || !strings.Contains(out, "1 300 ₸") || strings.Contains(out, "қабылданды") {
			t.Fatalf("%s: %q", status, out)
		}
		w := openWork(t, s, who)
		if w.Phase != workQuoted || w.OrderID != 0 || w.Price != 1300 {
			t.Fatalf("%s: the order went on: %+v", status, w)
		}
		if want := "50:" + worksUser(s, who); len(f.cancels) != 1 || f.cancels[0] != want {
			t.Fatalf("%s: the orphan order was not cancelled: %v", status, f.cancels)
		}
	}
}

func TestWorksOrderCancelledAtTheEngineIsTerminal(t *testing.T) {
	s, f := worksEnv(t)
	who := nextChat(false)
	ordered(t, s, who)
	sendReceipt(t, s, who, "w-1")
	f.status = WorkStatus{OrderID: 41, Status: "cancelled"}
	stepDue(t, s)
	polls := len(f.receipts) + f.statuses
	stepDue(t, s)
	box := workOutbox(t, s, who)
	if len(box) != 1 || !strings.Contains(box[0].Text, "№41 тоқтатылған") || openWork(t, s, who) != nil || len(f.receipts)+f.statuses != polls {
		t.Fatalf("cancelled: %+v", box)
	}
}

func TestWorksReceiptCheckProgressAndDelivery(t *testing.T) {
	s, f := worksEnv(t)
	who := nextChat(false)
	quoted(t, s, who)
	m := useModel(t, failStep())
	tell(t, s, who, "d-1", "иә")

	// not a receipt: refused, the order still waits
	out := joined(Handle(context.Background(), s, Incoming{ID: "d-2", Chat: who, Document: &Document{FileName: "a.docx", Mime: "application/zip", Data: []byte("PK\x03\x04....")}}))
	if !strings.Contains(out, "PDF не скриншот") || openWork(t, s, who).Phase != workAwaiting {
		t.Fatalf("bad receipt: %q", out)
	}
	pdf := []byte("%PDF-1.4 kaspi")
	out = joined(Handle(context.Background(), s, Incoming{ID: "d-3", Chat: who, Forwarded: true, Document: &Document{FileName: "чек.pdf", Mime: "application/pdf", Data: pdf}}))
	if !strings.Contains(out, "тексеріп жатырмын") || openWork(t, s, who).Phase != workUpload || m.calls() != 0 {
		t.Fatalf("receipt: %q", out)
	}
	if len(f.receipts) != 0 {
		t.Fatal("the receipt was uploaded inside the chat turn")
	}

	f.status = WorkStatus{OrderID: 41, Status: "pending_admin"}
	stepDue(t, s)
	if want := fmt.Sprintf("41:%s:receipt.pdf:%d", worksUser(s, who), len(pdf)); len(f.receipts) != 1 || f.receipts[0] != want {
		t.Fatalf("upload: %v", f.receipts)
	}
	stepDue(t, s)
	stepDue(t, s)
	box := workOutbox(t, s, who)
	if len(box) != 1 || !strings.Contains(box[0].Text, "қолмен тексеріліп жатыр") || openWork(t, s, who).Phase != workChecking {
		t.Fatalf("pending notice must be sent once: %+v", box)
	}
	var kept int
	if err := db.QueryRow(context.Background(), `select count(*) from wa_works where receipt is not null`).Scan(&kept); err != nil || kept != 0 {
		t.Fatalf("the receipt file was kept after the upload: %d %v", kept, err)
	}

	f.status = WorkStatus{OrderID: 41, Status: "generating"}
	stepDue(t, s)
	stepDue(t, s)
	box = workOutbox(t, s, who)
	if len(box) != 2 || !strings.Contains(box[1].Text, "төлем расталды") || openWork(t, s, who).Phase != workWorking {
		t.Fatalf("paid notice: %+v", box)
	}
	// while it is made, a new order waits and the status is told
	useModel(t, callStep("order_work", `{"kind":"deck","topic":"Тарих"}`))
	if out := tell(t, s, who, "d-4", "тағы тарихтан презентация керек"); !strings.Contains(out, "№41 жасалып жатыр") || len(f.created) != 1 {
		t.Fatalf("second order during work: %q", out)
	}

	f.files["t-docx"], f.files["t-pdf"] = []byte("docx-bytes"), []byte("pdf-bytes")
	f.status = WorkStatus{OrderID: 41, Status: "done", Files: []WorkFile{{Name: "referat_7.docx", Token: "t-docx"}, {Name: "referat_7.pdf", Token: "t-pdf"}}}
	stepDue(t, s)
	stepDue(t, s) // closed: nothing is sent twice
	box = workOutbox(t, s, who)
	if len(box) != 5 || !strings.Contains(box[4].Text, "«файл келмеді»") {
		t.Fatalf("deliveries: %+v", box)
	}
	docx, pdfOut := box[2], box[3]
	if docx.Document == nil || docx.Document.FileName != "Экология мәселелері.docx" || docx.Document.Mime != workMimes[".docx"] ||
		string(docx.Document.Data) != "docx-bytes" || !strings.Contains(docx.Text, "№41 дайын") {
		t.Fatalf("docx: %+v", docx)
	}
	if pdfOut.Document == nil || pdfOut.Document.FileName != "Экология мәселелері.pdf" || pdfOut.Document.Mime != "application/pdf" || pdfOut.Text != "" {
		t.Fatalf("pdf: %+v", pdfOut)
	}
	if openWork(t, s, who) != nil {
		t.Fatal("the order stayed open after delivery")
	}
	// the transport gets them as private documents of that chat
	sent := 0
	for _, o := range deliverable(context.Background(), s) {
		if o.Chat == who && o.Document != nil {
			sent++
		}
	}
	if sent != 2 {
		t.Fatalf("the transport was offered %d documents", sent)
	}
	// and the next order can start
	useModel(t, callStep("order_work", `{"kind":"deck","topic":"Тарих"}`))
	if out := tell(t, s, who, "d-5", "тарихтан презентация керек"); !strings.Contains(out, "1 000 ₸") {
		t.Fatalf("next order: %q", out)
	}
}

func TestWorksRejectedRefundedAndCreditPaidOrders(t *testing.T) {
	s, f := worksEnv(t)
	receipt := &Document{FileName: "r.jpg", Mime: "image/jpeg", Data: []byte("\xff\xd8\xff\xe0 jpeg")}
	for name, c := range map[string]struct {
		status WorkStatus
		want   string
	}{
		"rejected": {WorkStatus{OrderID: 41, Status: "rejected"}, "төлем расталмады"},
		"refunded": {WorkStatus{OrderID: 41, Status: "refunded", Message: "Жұмысты жасау сәтсіз аяқталды. Қайта тапсырыс берсең, қайта төлемейсің."}, "қайта төлемейсің"},
	} {
		who := nextChat(false)
		quoted(t, s, who)
		useModel(t, failStep())
		tell(t, s, who, "x-1-"+name, "иә")
		Handle(context.Background(), s, Incoming{ID: "x-2-" + name, Chat: who, Document: receipt})
		f.status = c.status
		stepDue(t, s)
		box := workOutbox(t, s, who)
		if len(box) != 1 || !strings.Contains(box[0].Text, c.want) || !strings.Contains(box[0].Text, "№41") || openWork(t, s, who) != nil {
			t.Fatalf("%s: %+v", name, box)
		}
	}
	// the engine refuses the file itself: the student is asked for another receipt
	who := nextChat(false)
	quoted(t, s, who)
	useModel(t, failStep())
	tell(t, s, who, "x-3", "иә")
	Handle(context.Background(), s, Incoming{ID: "x-4", Chat: who, Document: receipt})
	f.receipt = &WorksError{Code: "bad_file_type", Status: 415}
	stepDue(t, s)
	if box := workOutbox(t, s, who); len(box) != 1 || !strings.Contains(box[0].Text, "қайта жібер") || openWork(t, s, who).Phase != workAwaiting {
		t.Fatalf("refused file: %+v", box)
	}
	f.receipt = nil

	// credits of a refunded order cover the next one: no payment step
	who = nextChat(false)
	quoted(t, s, who)
	f.create = func(WorkOrder) (WorkStatus, error) {
		return WorkStatus{OrderID: 77, Status: "paid", Price: 1150, PaidWith: "balance"}, nil
	}
	useModel(t, failStep())
	out := tell(t, s, who, "x-5", "иә")
	if !strings.Contains(out, "қайта төлеу керек емес") || strings.Contains(out, "Kaspi") || openWork(t, s, who).Phase != workWorking {
		t.Fatalf("credit order: %q", out)
	}
}

func TestWorksModelCanCancelOnlyUnpaidOrders(t *testing.T) {
	s, f := worksEnv(t)
	who := nextChat(false)
	quoted(t, s, who)
	useModel(t, failStep())
	tell(t, s, who, "k-1", "иә")
	Handle(context.Background(), s, Incoming{ID: "k-2", Chat: who, Document: &Document{FileName: "r.pdf", Data: []byte("%PDF-1.4")}})
	useModel(t, callStep("order_work", `{"action":"cancel"}`))
	if out := tell(t, s, who, "k-3", "тапсырысты тоқтатшы"); !strings.Contains(out, "тоқтата алмаймын") || openWork(t, s, who).Phase != workUpload {
		t.Fatalf("cancel after the receipt: %q", out)
	}
	useModel(t, callStep("order_work", `{"action":"status"}`))
	if out := tell(t, s, who, "k-4", "тапсырысым не болды?"); !strings.Contains(out, "чек тексеріліп жатыр") {
		t.Fatalf("status: %q", out)
	}
	if len(f.created) != 1 {
		t.Fatalf("orders: %d", len(f.created))
	}
}

// ordered brings a chat to an order that waits for its receipt.
func ordered(t *testing.T, s Settings, who string) {
	t.Helper()
	quoted(t, s, who)
	useModel(t, failStep())
	if out := tell(t, s, who, "o-"+who, "иә"); !strings.Contains(out, "№41") {
		t.Fatalf("order: %q", out)
	}
}

var testReceipt = &Document{FileName: "r.pdf", Mime: "application/pdf", Data: []byte("%PDF-1.4 kaspi")}

func sendReceipt(t *testing.T, s Settings, who, id string) string {
	t.Helper()
	return joined(Handle(context.Background(), s, Incoming{ID: id, Chat: who, Document: testReceipt}))
}

func setWork(t *testing.T, set string, who string, s Settings) {
	t.Helper()
	if err := db.Tx(context.Background(), func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), `update wa_works set `+set+` where chat_hash = $1`, s.HashHex("chat", who))
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestWorksStatusRepeatsThePaymentDetails(t *testing.T) {
	s, f := worksEnv(t)
	who := nextChat(false)
	// 500 ₸ of an earlier refund are counted: the rest is what the student transfers
	f.create = func(o WorkOrder) (WorkStatus, error) {
		st := WorkStatus{OrderID: 41, Status: "awaiting_payment", Price: 1150, Due: 650}
		st.Kaspi.Name, st.Kaspi.Phone = "Тест А.", "+7 7XX XXX XX XX"
		return st, nil
	}
	quoted(t, s, who)
	useModel(t, failStep())
	out := tell(t, s, who, "s-1", "иә")
	for _, want := range []string{"№41", "500 ₸ есептелді", "дәл *650 ₸*", "+7 7XX XXX XX XX", "Тест А."} {
		if !strings.Contains(out, want) {
			t.Errorf("payment instructions lack %q: %q", want, out)
		}
	}
	useModel(t, callStep("order_work", `{"action":"status"}`))
	out = tell(t, s, who, "s-2", "тапсырысым не болды, қанша аударуым керек?")
	for _, want := range []string{"№41", "*650 ₸*", "+7 7XX XXX XX XX", "Тест А.", "чекті"} {
		if !strings.Contains(out, want) {
			t.Errorf("status lacks %q: %q", want, out)
		}
	}
}

func TestWorksRateLimitIsAskedBeforeAnythingIsDone(t *testing.T) {
	s, f := worksEnv(t)
	who := nextChat(false)
	quoted(t, s, who)
	in := Incoming{ID: "l-1", Chat: who, Sender: who, Text: "иә"}
	asked := 0
	r, _, _, ok := worksTurn(context.Background(), s, in, "иә", "kk", workQuoteAsked, false, func() bool { asked++; return false })
	if !ok || len(r) != 0 || asked != 1 || len(f.created) != 0 || openWork(t, s, who).Phase != workQuoted {
		t.Fatalf("over the limit: ok=%v replies=%d asked=%d created=%d", ok, len(r), asked, len(f.created))
	}
	// a message the dialog does not own never touches the limit here (the agent counts it itself)
	if _, _, _, ok := worksTurn(context.Background(), s, in, "рахмет", "kk", workQuoteAsked, false, func() bool { asked++; return true }); ok || asked != 1 {
		t.Fatalf("an unrelated message was taken: ok=%v asked=%d", ok, asked)
	}
	r, _, _, ok = worksTurn(context.Background(), s, in, "иә", "kk", workQuoteAsked, false, func() bool { return true })
	if !ok || len(r) != 1 || len(f.created) != 1 || !strings.Contains(r[0].Text, "Kaspi") {
		t.Fatalf("within the limit: %+v created=%d", r, len(f.created))
	}
}

func TestWorksRejectedReceiptKeepsTheSameOrderOpenForADay(t *testing.T) {
	s, f := worksEnv(t)
	who := nextChat(false)
	ordered(t, s, who)
	sendReceipt(t, s, who, "j-1")
	f.status = WorkStatus{OrderID: 41, Status: "pending_admin"}
	stepDue(t, s)
	// the admin rejects it: the engine reopens the order
	f.status = WorkStatus{OrderID: 41, Status: "awaiting_payment", Due: 1150, Rejected: true}
	stepDue(t, s)
	stepDue(t, s)
	box := workOutbox(t, s, who)
	last := box[len(box)-1].Text
	for _, want := range []string{"№41", "қабылданбады", "24 сағат", "*1 150 ₸*", "+7 7XX XXX XX XX"} {
		if !strings.Contains(last, want) {
			t.Errorf("rejection notice lacks %q: %q", want, last)
		}
	}
	w := openWork(t, s, who)
	if len(box) != 2 || w.Phase != workAwaiting || !w.Rejected || w.OrderID != 41 {
		t.Fatalf("after the rejection: box=%d %+v", len(box), w)
	}
	var hours float64
	if err := db.QueryRow(context.Background(), `select extract(epoch from expires_at - now()) / 3600 from wa_works where id = $1::uuid`, w.ID).Scan(&hours); err != nil || hours < 23 || hours > 24.1 {
		t.Fatalf("the window after a rejection: %.1f h %v", hours, err)
	}
	// another receipt goes to the SAME order
	if out := sendReceipt(t, s, who, "j-2"); !strings.Contains(out, "тексеріп жатырмын") {
		t.Fatalf("second receipt: %q", out)
	}
	f.status = WorkStatus{OrderID: 41, Status: "paid"}
	stepDue(t, s)
	if len(f.receipts) != 2 || !strings.HasPrefix(f.receipts[1], "41:") || len(f.created) != 1 || openWork(t, s, who).Phase != workWorking {
		t.Fatalf("receipts=%v created=%d", f.receipts, len(f.created))
	}
}

func TestWorksOrderThatRunsOutOfTimeIsClosedWithAMessage(t *testing.T) {
	s, f := worksEnv(t)
	for name, c := range map[string]struct {
		rejected bool
		phase    string
		want     string
		late     bool
	}{
		"no receipt":         {false, workAwaiting, "төлем чегі келмеді", false},
		"no second receipt":  {true, workAwaiting, "жаңа чек 24 сағат ішінде келмеді", false},
		"check never ended":  {false, workChecking, "тым ұзаққа созылып кетті", true},
		"work never arrived": {false, workWorking, "балансыңа қайтарылып", true},
	} {
		who := nextChat(false)
		ordered(t, s, who)
		w := openWork(t, s, who)
		w.Phase, w.Rejected = c.phase, c.rejected
		if err := storeWork(context.Background(), s, who, w, time.Hour); err != nil {
			t.Fatal(err)
		}
		setWork(t, "expires_at = now() - interval '1 minute', next_at = now() - interval '1 minute', receipt = 'x'", who, s)
		if err := sweepWorks(context.Background()); err != nil {
			t.Fatal(err)
		}
		expireWorks(context.Background(), s)
		expireWorks(context.Background(), s)
		box := workOutbox(t, s, who)
		if len(box) != 1 || !strings.Contains(box[0].Text, c.want) || !strings.Contains(box[0].Text, "№41") {
			t.Fatalf("%s: %+v", name, box)
		}
		if openWork(t, s, who) != nil {
			t.Fatalf("%s: the order stayed open", name)
		}
		var kept int
		if err := db.QueryRow(context.Background(), `select count(*) from wa_works where chat_hash = $1 and receipt is not null`, s.HashHex("chat", who)).Scan(&kept); err != nil || kept != 0 {
			t.Fatalf("%s: the receipt file outlived the order: %d %v", name, kept, err)
		}
		old, err := loadClosedWork(context.Background(), s, who)
		if err != nil || (old != nil) != c.late {
			t.Fatalf("%s: closed row %+v %v", name, old, err)
		}
	}
	// the two that never got a receipt were cancelled at the engine (the balance they held returns)
	if len(f.created) != 4 || len(f.cancels) != 2 {
		t.Fatalf("orders: %d cancels: %v", len(f.created), f.cancels)
	}
}

func TestWorksCancelOfAnUnpaidOrderReachesTheEngine(t *testing.T) {
	s, f := worksEnv(t)
	who := nextChat(false)
	quoted(t, s, who)
	useModel(t, failStep())
	tell(t, s, who, "z-0", "жоқ")
	if len(f.cancels) != 0 {
		t.Fatalf("a quote has no order to cancel: %v", f.cancels)
	}
	who = nextChat(false)
	ordered(t, s, who)
	useModel(t, failStep())
	if out := tell(t, s, who, "z-1", "жоқ"); !strings.Contains(out, "тоқтатылды") || openWork(t, s, who) != nil {
		t.Fatalf("cancel: %q", out)
	}
	if want := "41:" + worksUser(s, who); len(f.cancels) != 1 || f.cancels[0] != want {
		t.Fatalf("engine cancel: %v", f.cancels)
	}
}

func TestWorksPollingNeverExtendsTheTimeLimit(t *testing.T) {
	s, f := worksEnv(t)
	who := nextChat(false)
	ordered(t, s, who)
	sendReceipt(t, s, who, "t-1")
	f.status = WorkStatus{OrderID: 41, Status: "generating"}
	stepDue(t, s)
	id := openWork(t, s, who).ID
	limit := func() (v time.Time) {
		if err := db.QueryRow(context.Background(), `select expires_at from wa_works where id = $1::uuid`, id).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	first := limit()
	if left := time.Until(first); left < 8*time.Hour || left > 9*time.Hour+time.Minute {
		t.Fatalf("the limit of a paid job: %v", left)
	}
	// the engine is unreachable, then answers «still generating»: neither moves the limit
	f.statusEr = errors.New("works: engine unreachable")
	stepDue(t, s)
	f.statusEr = nil
	stepDue(t, s)
	stepDue(t, s)
	if got := limit(); !got.Equal(first) {
		t.Fatalf("polling moved the limit: %v -> %v", first, got)
	}
	if f.statuses < 3 {
		t.Fatalf("polls: %d", f.statuses)
	}
}

func TestWorksUnknownOrderEndsInsteadOfPollingForever(t *testing.T) {
	s, f := worksEnv(t)
	who := nextChat(false)
	ordered(t, s, who)
	sendReceipt(t, s, who, "u-1")
	f.status = WorkStatus{OrderID: 41, Status: "pending_admin"}
	stepDue(t, s)
	f.statusEr = &WorksError{Code: "order_not_found", Status: 404}
	stepDue(t, s)
	polls := f.statuses
	stepDue(t, s)
	box := workOutbox(t, s, who)
	if len(box) != 2 || !strings.Contains(box[1].Text, "№41 табылмады") || openWork(t, s, who) != nil || f.statuses != polls {
		t.Fatalf("unknown order: box=%+v polls %d -> %d", box, polls, f.statuses)
	}
	// a wrong secret is our fault, not the order's: it keeps waiting
	who = nextChat(false)
	f.statusEr = nil
	ordered(t, s, who)
	sendReceipt(t, s, who, "u-2")
	f.status = WorkStatus{OrderID: 41, Status: "pending_admin"}
	stepDue(t, s)
	f.statusEr = &WorksError{Code: "unauthorized", Status: 401}
	stepDue(t, s)
	if w := openWork(t, s, who); w == nil || w.Phase != workChecking {
		t.Fatalf("a 401 closed the order: %+v", w)
	}
}

func TestWorksFileThatIsNotAReceiptAsksForTheReceipt(t *testing.T) {
	s, f := worksEnv(t)
	for code, want := range map[string]string{"not_a_receipt": "Kaspi чегіне ұқсамайды", "receipt_rejected": "бұған дейін қабылданбаған"} {
		who := nextChat(false)
		ordered(t, s, who)
		sendReceipt(t, s, who, "x-"+code)
		f.receipt = &WorksError{Code: code, Status: 422}
		stepDue(t, s)
		box := workOutbox(t, s, who)
		w := openWork(t, s, who)
		if len(box) != 1 || !strings.Contains(box[0].Text, want) || w == nil || w.Phase != workAwaiting || w.OrderID != 41 {
			t.Fatalf("%s: %+v %+v", code, box, w)
		}
		// the order is alive: the right file is taken
		f.receipt = nil
		f.status = WorkStatus{OrderID: 41, Status: "paid"}
		sendReceipt(t, s, who, "x2-"+code)
		stepDue(t, s)
		if openWork(t, s, who).Phase != workWorking {
			t.Fatalf("%s: the next receipt was not taken", code)
		}
	}
}

func TestWorksResendsTheFilesOfAFinishedOrder(t *testing.T) {
	s, f := worksEnv(t)
	who := nextChat(false)
	ordered(t, s, who)
	sendReceipt(t, s, who, "e-1")
	f.files["t1"] = []byte("docx-1")
	f.status = WorkStatus{OrderID: 41, Status: "done", Files: []WorkFile{{Name: "referat_7.docx", Token: "t1"}}}
	stepDue(t, s)
	if box := workOutbox(t, s, who); len(box) != 2 || box[0].Document == nil {
		t.Fatalf("first delivery: %+v", box)
	}
	// the outbox gave up; the student says so. Fresh tokens are fetched and the file goes out again.
	delete(f.files, "t1")
	f.files["t2"] = []byte("docx-2")
	f.status.Files[0].Token = "t2"
	m := useModel(t, callStep("order_work", `{"action":"resend"}`))
	out := tell(t, s, who, "e-2", "файл келмеді")
	if !strings.Contains(out, "№41-ді қайта тексеріп жатырмын") || !strings.Contains(m.allText(0), "action=resend") {
		t.Fatalf("resend: %q", out)
	}
	stepDue(t, s)
	box := workOutbox(t, s, who)
	if len(box) != 3 || box[2].Document == nil || string(box[2].Document.Data) != "docx-2" || openWork(t, s, who) != nil {
		t.Fatalf("second delivery: %+v", box)
	}
	// not without end
	for i := 0; i < 2; i++ {
		useModel(t, callStep("order_work", `{"action":"resend"}`))
		tell(t, s, who, fmt.Sprintf("e-3-%d", i), "файл келмеді")
		stepDue(t, s)
	}
	useModel(t, callStep("order_work", `{"action":"status"}`))
	if out := tell(t, s, who, "e-4", "файл тағы келмеді"); !strings.Contains(out, "бірнеше рет жібердім") || len(f.created) != 1 {
		t.Fatalf("resend limit: %q", out)
	}
	// an order closed by the time limit is asked about again the same way
	who = nextChat(false)
	ordered(t, s, who)
	sendReceipt(t, s, who, "e-5")
	f.status = WorkStatus{OrderID: 41, Status: "pending_admin"}
	stepDue(t, s)
	setWork(t, "expires_at = now() - interval '1 minute', next_at = now() - interval '1 minute'", who, s)
	expireWorks(context.Background(), s)
	f.status = WorkStatus{OrderID: 41, Status: "done", Files: []WorkFile{{Name: "referat_7.docx", Token: "t2"}}}
	useModel(t, callStep("order_work", `{"action":"status"}`))
	tell(t, s, who, "e-6", "тапсырысым не болды?")
	stepDue(t, s)
	box = workOutbox(t, s, who)
	if last := box[len(box)-1]; last.Document == nil || string(last.Document.Data) != "docx-2" {
		t.Fatalf("late order: %+v", box)
	}
}

func TestWorksRefundLimitIsExplained(t *testing.T) {
	s, f := worksEnv(t)
	who := nextChat(false)
	quoted(t, s, who)
	f.create = func(WorkOrder) (WorkStatus, error) {
		return WorkStatus{}, &WorksError{Code: "refund_limit", Status: 429}
	}
	useModel(t, failStep())
	if out := tell(t, s, who, "f-1", "иә"); !strings.Contains(out, "бір тәуліктен кейін") || !strings.Contains(out, "Балансың сақталады") {
		t.Fatalf("refund limit: %q", out)
	}
}

func TestWorksEngineNeedsALongSecret(t *testing.T) {
	t.Setenv("GYLYM_API_URL", "http://gylym-api:8080")
	t.Setenv("GYLYM_API_SECRET", strings.Repeat("s", 31))
	if (gylymAPI{}).Ready() {
		t.Fatal("a 31-character secret was accepted")
	}
	t.Setenv("GYLYM_API_SECRET", strings.Repeat("s", 32))
	if !(gylymAPI{}).Ready() {
		t.Fatal("a 32-character secret was refused")
	}
}

func TestWorksHelpers(t *testing.T) {
	for q, want := range map[string]int{"8": 8, " 15 бет ": 15, "12 стр.": 12, "он бет": 10, "20 слайд": 20} {
		if n, ok := workBareNumber(q); !ok || n != want {
			t.Errorf("workBareNumber(%q) = %d %v", q, n, ok)
		}
	}
	for _, q := range []string{"8 бет реферат керек", "иә", "бет", "12345", "он"} {
		if _, ok := workBareNumber(q); ok {
			t.Errorf("workBareNumber(%q) accepted", q)
		}
	}
	if tenge(990) != "990 ₸" || tenge(1350) != "1 350 ₸" {
		t.Errorf("tenge: %q %q", tenge(990), tenge(1350))
	}
	name, mime := workFileName(&workRow{workState: workState{Kind: workDeck, Topic: "Экология: бүгін/ертең?  " + strings.Repeat("ұзақ ", 30)}}, "prez_5_x.PPTX")
	if !strings.HasPrefix(name, "Экология бүгінертең ұзақ") || !strings.HasSuffix(name, ".pptx") || len([]rune(name)) > 55 || mime != workMimes[".pptx"] || len(mime) > 120 {
		t.Errorf("file name: %q %q", name, mime)
	}
	if name, mime := workFileName(&workRow{workState: workState{Kind: workReferat, Topic: "???"}}, "x.exe"); name != "referat" || mime != "application/octet-stream" {
		t.Errorf("unknown file: %q %q", name, mime)
	}
	for data, want := range map[string]string{"%PDF-1.7": "pdf", "\xff\xd8\xff\xe0": "jpg", "\x89PNG\r\n\x1a\n": "png", "RIFFxxxxWEBP": "", "": ""} {
		if got := workReceiptKind([]byte(data)); got != want {
			t.Errorf("receipt kind %q = %q", data, got)
		}
	}
}
