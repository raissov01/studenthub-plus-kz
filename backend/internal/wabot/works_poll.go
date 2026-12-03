package wabot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/safego"
)

// The background half of paid works (works.go): hand the receipt to the engine, follow the order with a growing
// interval and put the notices and the result files into the outbox (delivery_kind 'work'). A notice and the row's new
// phase commit together, so a restart neither repeats nor loses a step.

const workFileLimit = 20 << 20 // the outbox's document limit

// StartWorks runs the follow-up worker until ctx ends. Idle while FEATURE_WA_WORKS is off.
func StartWorks(ctx context.Context) {
	safego.Go("wabot: works poll", func() {
		tick := time.NewTicker(10 * time.Second)
		defer tick.Stop()
		for n := 0; ; n++ {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			safego.Do("wabot: works poll", func() { worksTick(ctx, n) })
		}
	})
}

// worksTick is one round of the worker: every 30th round expires and sweeps, then the due orders are followed.
func worksTick(ctx context.Context, n int) {
	s := Load()
	if n%30 == 0 {
		sweepCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		if s.Ready() {
			expireWorks(sweepCtx, s)
		}
		if err := sweepWorks(sweepCtx); err != nil && !errors.Is(err, db.ErrNoDB) && ctx.Err() == nil {
			log.Printf("wabot: works cleanup unavailable")
		}
	}
	if worksOn() && s.Ready() && !paused(ctx, s) {
		runDueWorks(ctx, s)
	}
}

// claimWorks runs a claiming statement (returning id, chat_hash, chat_enc, phase, order_id, tries, state_enc,
// receipt) and opens the rows it returns.
func claimWorks(ctx context.Context, s Settings, sql string) ([]*workRow, error) {
	var out []*workRow
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		r, err := tx.Query(ctx, sql)
		if err != nil {
			return err
		}
		defer r.Close()
		for r.Next() {
			var w workRow
			var hash, chatEnc, sealed string
			if err := r.Scan(&w.ID, &hash, &chatEnc, &w.Phase, &w.OrderID, &w.Tries, &sealed, &w.Receipt); err != nil {
				return err
			}
			chat, err := s.Open(0, chatEnc)
			if err != nil || NormalizeChat(chat) == "" || s.HashHex("chat", chat) != hash {
				continue
			}
			plain, err := worksCipher(s, hash).Open(0, sealed)
			if err != nil || json.Unmarshal([]byte(plain), &w.workState) != nil {
				continue
			}
			w.Chat = chat
			out = append(out, &w)
		}
		return r.Err()
	})
	return out, err
}

// expireWorks closes the orders whose phase ran out of time, each with a message: an order never just disappears.
// The row stays for a day (phase failed, Late), so «what happened to my order» can still ask the engine.
func expireWorks(ctx context.Context, s Settings) {
	rows, err := claimWorks(ctx, s, `update wa_works set next_at = now() + interval '3 minutes' where id in
		(select id from wa_works where phase in ('awaiting_payment','uploading','checking','working') and order_id is not null
		 and expires_at <= clock_timestamp() and next_at <= now() order by expires_at limit 20 for update skip locked)
		returning id::text, chat_hash, chat_enc, phase, coalesce(order_id, 0), tries, state_enc, receipt`)
	if err != nil {
		if !errors.Is(err, db.ErrNoDB) && ctx.Err() == nil {
			log.Printf("wabot: works expiry unavailable")
		}
		return
	}
	for _, w := range rows {
		lang, n, msg := w.UI, w.OrderID, ""
		switch {
		case w.Phase == workAwaiting && w.Rejected:
			msg = fmt.Sprintf(tr(lang, "Тапсырыс №%d: жаңа чек 24 сағат ішінде келмеді, тапсырыс жабылды. Керек болса қайта тапсырыс бер.",
				"Заказ №%d: новый чек не пришёл за 24 часа, заказ закрыт. Если нужно, оформи заказ заново.",
				"Order #%d: no new receipt came within 24 hours, the order is closed. Order again if you still need it."), n)
		case w.Phase == workAwaiting:
			msg = fmt.Sprintf(tr(lang, "Тапсырыс №%d: төлем чегі келмеді, тапсырыс жабылды. Керек болса қайта тапсырыс бер.",
				"Заказ №%d: чек об оплате не пришёл, заказ закрыт. Если нужно, оформи заказ заново.",
				"Order #%d: no payment receipt came, the order is closed. Order again if you still need it."), n)
		default:
			w.Late = true
			msg = fmt.Sprintf(tr(lang, "Тапсырыс №%d тым ұзаққа созылып кетті, мен оны күтуді тоқтаттым. Төлемің жоғалмайды: жұмыс жасалмаса, сомасы балансыңа қайтарылып, келесі тапсырысқа есептеледі. Кейінірек «тапсырысым не болды» деп жазсаң, қайта тексеремін.",
				"Заказ №%d слишком затянулся, я перестал его ждать. Оплата не пропадёт: если работа не будет сделана, сумма вернётся на баланс и зачтётся в следующий заказ. Напиши позже «что с моим заказом», и я проверю ещё раз.",
				"Order #%d took too long and I stopped waiting for it. Your payment is not lost: if the work is not made, the amount returns to your balance and counts towards the next order. Write «what happened to my order» later and I will check again."), n)
		}
		if w.Phase == workAwaiting && worksOn() {
			// Best effort: the engine closes an unpaid order by itself later.
			if err := Works.Cancel(ctx, w.OrderID, worksUser(s, w.Chat)); err != nil {
				log.Printf("wabot: works cancel not delivered")
			}
		}
		w.to(workFailed)
		err := db.Tx(ctx, func(tx pgx.Tx) error {
			if err := enqueueIn(ctx, tx, s, []OutMsg{{privateKind: "work", Chat: w.Chat, Text: msg}}); err != nil {
				return err
			}
			return saveWork(ctx, tx, s, w.Chat, w, time.Hour)
		})
		if err != nil && ctx.Err() == nil {
			log.Printf("wabot: works expiry not saved")
		}
	}
}

// runDueWorks takes the orders that are due (leased for three minutes) and moves each one step.
func runDueWorks(ctx context.Context, s Settings) {
	due, err := claimWorks(ctx, s, `update wa_works set next_at = now() + interval '3 minutes', tries = tries + 1 where id in
		(select id from wa_works where phase in ('uploading','checking','working') and next_at <= now()
		 and expires_at > clock_timestamp() order by next_at limit 3 for update skip locked)
		returning id::text, chat_hash, chat_enc, phase, coalesce(order_id, 0), tries, state_enc, receipt`)
	if err != nil {
		if !errors.Is(err, db.ErrNoDB) && ctx.Err() == nil {
			log.Printf("wabot: works poll unavailable")
		}
		return
	}
	for _, w := range due {
		msgs, delay := stepWork(ctx, s, w)
		err := db.Tx(ctx, func(tx pgx.Tx) error {
			if err := enqueueIn(ctx, tx, s, msgs); err != nil {
				return err
			}
			return saveWork(ctx, tx, s, w.Chat, w, delay)
		})
		if err != nil && ctx.Err() == nil {
			log.Printf("wabot: works step not saved") // the lease expires and the step runs again
		}
	}
}

func workDelay(w *workRow) time.Duration {
	if w.Phase == workWorking {
		return 20 * time.Second
	}
	switch {
	case w.Tries <= 4:
		return 30 * time.Second
	case w.Tries <= 10:
		return time.Minute
	case w.Tries <= 20:
		return 2 * time.Minute
	}
	return 5 * time.Minute
}

func (w *workRow) to(phase string) {
	if w.Phase != phase {
		w.Phase, w.Tries = phase, 0
	}
}

// stepWork moves one order one step and returns what to tell the student and when to look again.
func stepWork(ctx context.Context, s Settings, w *workRow) ([]OutMsg, time.Duration) {
	lang := w.UI
	say := func(t string) []OutMsg { return []OutMsg{{privateKind: "work", Chat: w.Chat, Text: t}} }
	user := worksUser(s, w.Chat)
	var st WorkStatus
	var err error
	if w.Phase == workUpload {
		st, err = Works.Receipt(ctx, w.OrderID, user, "receipt."+workReceiptKind(w.Receipt), w.Receipt)
		var refused *WorksError
		switch {
		case errors.As(err, &refused) && refused.Status == 404:
			return workLost(w, lang), time.Hour
		case errors.As(err, &refused) && refused.Code == "not_a_receipt":
			w.to(workAwaiting)
			return say(fmt.Sprintf(tr(lang, "Тапсырыс №%d: бұл файл Kaspi чегіне ұқсамайды — сома мен алушы оқылмады. Аударымның чегін (PDF не анық скриншот) осы чатқа жібер.",
				"Заказ №%d: этот файл не похож на чек Kaspi — сумма и получатель не читаются. Пришли чек перевода (PDF или чёткий скриншот) в этот чат.",
				"Order #%d: this file does not look like a Kaspi receipt — no amount or recipient could be read. Send the transfer receipt (PDF or a clear screenshot) to this chat."), w.OrderID)), time.Hour
		case errors.As(err, &refused) && refused.Code == "receipt_rejected":
			w.to(workAwaiting)
			return say(fmt.Sprintf(tr(lang, "Тапсырыс №%d: дәл осы чек бұған дейін қабылданбаған. Дұрыс аударымның чегін жібер.",
				"Заказ №%d: именно этот чек уже был отклонён. Пришли чек правильного перевода.",
				"Order #%d: this very receipt was already rejected. Send the receipt of the right transfer."), w.OrderID)), time.Hour
		case errors.As(err, &refused) && refused.Status == 429:
			w.to(workAwaiting)
			return say(tr(lang, "Бүгін тым көп чек жіберілді, тексере алмадым. Ертең чекті қайта жібер.", "Сегодня отправлено слишком много чеков, проверить не получилось. Пришли чек завтра.", "Too many receipts were sent today, I could not check this one. Send the receipt again tomorrow.")), time.Hour
		case errors.As(err, &refused) && refused.Status < 500, err != nil && w.Tries >= 6:
			w.to(workAwaiting)
			return say(tr(lang, "Чекті тексере алмадым. Kaspi чегін PDF не скриншот түрінде қайта жібер.", "Не получилось проверить чек. Пришли чек Kaspi ещё раз: PDF или скриншот.", "I could not check the receipt. Send the Kaspi receipt again as a PDF or a screenshot.")), time.Hour
		case err != nil:
			return nil, time.Duration(w.Tries) * 30 * time.Second
		}
	} else {
		st, err = Works.Status(ctx, w.OrderID, user)
		var refused *WorksError
		if errors.As(err, &refused) && (refused.Status == 404 || refused.Status == 403 || refused.Status == 410) {
			// The engine does not know this order (any more): waiting longer changes nothing.
			return workLost(w, lang), time.Hour
		}
		if err != nil {
			// Unreachable or misconfigured: try later. The phase's time limit is not extended (saveWork), so
			// this ends with expireWorks, not never.
			return nil, workDelay(w)
		}
	}
	n := w.OrderID
	switch st.Status {
	case "pending_admin":
		w.to(workChecking)
		if w.Told == "pending_admin" {
			return nil, workDelay(w)
		}
		w.Told = "pending_admin"
		return say(fmt.Sprintf(tr(lang, "Тапсырыс №%d: чекті автоматты растай алмадым, ол қолмен тексеріліп жатыр. Расталған соң өзім жазамын.",
			"Заказ №%d: автоматически подтвердить чек не получилось, его проверяют вручную. Напишу, как только подтвердится.",
			"Order #%d: the receipt could not be confirmed automatically and is being checked by hand. I will write when it is confirmed."), n)), workDelay(w)
	case "paid", "generating":
		w.to(workWorking)
		if w.Told == "paid" {
			return nil, workDelay(w)
		}
		w.Told = "paid"
		minutes := 10
		if w.Kind == workDeck {
			minutes = 5
		}
		return say(fmt.Sprintf(tr(lang, "Тапсырыс №%d: төлем расталды, жұмыс басталды. Шамамен %d минут. Дайын болғанда файлды осында жіберемін.",
			"Заказ №%d: оплата подтверждена, работа началась. Примерно %d минут. Пришлю файл сюда, когда будет готов.",
			"Order #%d: the payment is confirmed and the work has started. About %d minutes. I will send the file here when it is ready."), n, minutes)), workDelay(w)
	case "done":
		var out []OutMsg
		for i, f := range st.Files {
			if i == 3 {
				break
			}
			data, err := Works.File(ctx, f.Token, workFileLimit)
			if errors.Is(err, errWorkFileLarge) {
				continue
			}
			if err != nil || len(data) == 0 {
				return nil, 30 * time.Second // fresh tokens come with the next status
			}
			name, mime := workFileName(w, f.Name)
			m := OutMsg{privateKind: "work", Chat: w.Chat, Document: &Document{FileName: name, Mime: mime, Data: data}}
			if len(out) == 0 {
				m.Text = fmt.Sprintf(tr(lang, "Тапсырыс №%d дайын.", "Заказ №%d готов.", "Order #%d is ready."), n)
			}
			out = append(out, m)
		}
		if len(out) == 0 {
			w.to(workFailed)
			w.Ready = true
			return say(fmt.Sprintf(tr(lang, "Тапсырыс №%d дайын, бірақ файл WhatsApp-қа сыймады. Осы чатқа «файл келмеді» деп жазсаң, қайта жіберіп көремін.",
				"Заказ №%d готов, но файл не поместился в WhatsApp. Напиши в этот чат «файл не пришёл», и я попробую отправить ещё раз.",
				"Order #%d is ready, but the file did not fit into WhatsApp. Write «the file did not arrive» in this chat and I will try again."), n)), time.Hour
		}
		w.to(workDone)
		w.Ready, w.Late = true, false
		if w.Resent > 0 {
			return out, time.Hour
		}
		out = append(out, OutMsg{privateKind: "work", Chat: w.Chat, Text: tr(lang, "Файл келмесе, осы чатқа «файл келмеді» деп жаз — қайта жіберемін.",
			"Если файл не дойдёт, напиши в этот чат «файл не пришёл» — отправлю ещё раз.",
			"If the file does not arrive, write «the file did not arrive» in this chat and I will send it again.")})
		return out, time.Hour
	case "rejected":
		w.to(workFailed)
		return say(fmt.Sprintf(tr(lang, "Тапсырыс №%d: төлем расталмады, жұмыс басталған жоқ. Дұрыс чекпен қайта тапсырыс беруге болады.",
			"Заказ №%d: оплата не подтверждена, работа не начата. Можно оформить заказ заново с правильным чеком.",
			"Order #%d: the payment was not confirmed and the work did not start. You can order again with the right receipt."), n)), time.Hour
	case "refunded", "failed":
		w.to(workFailed)
		msg := strings.TrimSpace(st.Message)
		if msg == "" || HasControl(msg) {
			msg = tr(lang, "Жұмысты жасау сәтсіз аяқталды. Дәл осындай тапсырысты қайта берсең, қайта төлемейсің.", "Не получилось сделать работу. Закажи такую же ещё раз, платить повторно не нужно.", "The work could not be made. Order the same again and you will not pay twice.")
		}
		return say(fmt.Sprintf(tr(lang, "Тапсырыс №%d: ", "Заказ №%d: ", "Order #%d: "), n) + clipRunes(msg, 600)), time.Hour
	case "cancelled":
		// Closed at the engine before it was paid (terminal, like «expired»).
		w.to(workFailed)
		return say(fmt.Sprintf(tr(lang, "Тапсырыс №%d тоқтатылған. Керек болса қайта тапсырыс бер.", "Заказ №%d отменён. Если нужно, оформи заказ заново.", "Order #%d is cancelled. Order again if you still need it."), n)), time.Hour
	case "expired":
		w.to(workFailed)
		msg := strings.TrimSpace(st.Message)
		if msg == "" || HasControl(msg) {
			msg = tr(lang, "Жаңа чек уақытында келмеді, тапсырыс жабылды.", "Новый чек не пришёл вовремя, заказ закрыт.", "No new receipt came in time, the order is closed.")
		}
		return say(fmt.Sprintf(tr(lang, "Тапсырыс №%d: ", "Заказ №%d: ", "Order #%d: "), n) + clipRunes(msg, 600)), time.Hour
	case "awaiting_payment":
		w.to(workAwaiting)
		if st.Due > 0 {
			w.Due = st.Due
		}
		if st.Rejected {
			// The admin did not accept the receipt: the same order waits for another one (saveWork gives it a day).
			w.Rejected, w.Told = true, ""
			return say(workRejectedText(w, lang)), time.Hour
		}
		return say(workStatusText(w, lang)), time.Hour
	}
	return nil, workDelay(w)
}

// workLost closes an order the engine does not know.
func workLost(w *workRow, lang string) []OutMsg {
	w.to(workFailed)
	return []OutMsg{{privateKind: "work", Chat: w.Chat, Text: fmt.Sprintf(tr(lang, "Тапсырыс №%d табылмады, оны жалғастыра алмаймын. Төлеп қойған болсаң, чекті сақта да, қайта тапсырыс беріп, сол чекті жібер.",
		"Заказ №%d не найден, продолжить его не могу. Если ты уже оплатил, сохрани чек, оформи заказ заново и пришли этот чек.",
		"Order #%d was not found and I cannot continue it. If you already paid, keep the receipt, order again and send that receipt."), w.OrderID)}}
}

var workMimes = map[string]string{
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".pdf":  "application/pdf",
}

// workFileName names the file by the topic («Экология мәселелері.pptx»); the engine's own name is a row id.
func workFileName(w *workRow, engineName string) (name, mime string) {
	ext := strings.ToLower(filepath.Ext(engineName))
	mime = workMimes[ext]
	if mime == "" {
		ext, mime = "", "application/octet-stream"
	}
	base := strings.Map(func(r rune) rune {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == ' ':
			return r
		}
		return -1
	}, w.Topic)
	base = clipRunes(strings.Join(strings.Fields(base), " "), 50)
	if base == "" {
		base = map[string]string{workDeck: "presentation", workReferat: "referat"}[w.Kind]
	}
	return base + ext, mime
}
