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
)

// The background half of paid works (works.go): hand the receipt to the engine, follow the order with a growing
// interval and put the notices and the result files into the outbox (delivery_kind 'work'). A notice and the row's new
// phase commit together, so a restart neither repeats nor loses a step.

const workFileLimit = 20 << 20 // the outbox's document limit

// StartWorks runs the follow-up worker until ctx ends. Idle while FEATURE_WA_WORKS is off.
func StartWorks(ctx context.Context) {
	go func() {
		tick := time.NewTicker(10 * time.Second)
		defer tick.Stop()
		for n := 0; ; n++ {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			if n%30 == 0 {
				sweepCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
				if err := sweepWorks(sweepCtx); err != nil && !errors.Is(err, db.ErrNoDB) && ctx.Err() == nil {
					log.Printf("wabot: works cleanup unavailable")
				}
				cancel()
			}
			if s := Load(); worksOn() && s.Ready() && !paused(ctx, s) {
				runDueWorks(ctx, s)
			}
		}
	}()
}

// runDueWorks takes the orders that are due (leased for three minutes) and moves each one step.
func runDueWorks(ctx context.Context, s Settings) {
	var due []*workRow
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		r, err := tx.Query(ctx, `update wa_works set next_at = now() + interval '3 minutes', tries = tries + 1 where id in
			(select id from wa_works where phase in ('uploading','checking','working') and next_at <= now()
			 and expires_at > clock_timestamp() order by next_at limit 3 for update skip locked)
			returning id::text, chat_hash, chat_enc, phase, coalesce(order_id, 0), tries, state_enc, receipt`)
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
			due = append(due, &w)
		}
		return r.Err()
	})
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
		case errors.As(err, &refused) && refused.Status == 429:
			w.to(workAwaiting)
			w.Receipt = nil
			return say(tr(lang, "Бүгін тым көп чек жіберілді, тексере алмадым. Ертең чекті қайта жібер.", "Сегодня отправлено слишком много чеков, проверить не получилось. Пришли чек завтра.", "Too many receipts were sent today, I could not check this one. Send the receipt again tomorrow.")), time.Hour
		case errors.As(err, &refused) && refused.Status < 500, err != nil && w.Tries >= 6:
			w.to(workAwaiting)
			w.Receipt = nil
			return say(tr(lang, "Чекті тексере алмадым. Kaspi чегін PDF не скриншот түрінде қайта жібер.", "Не получилось проверить чек. Пришли чек Kaspi ещё раз: PDF или скриншот.", "I could not check the receipt. Send the Kaspi receipt again as a PDF or a screenshot.")), time.Hour
		case err != nil:
			return nil, time.Duration(w.Tries) * 30 * time.Second
		}
		w.Receipt = nil
	} else {
		st, err = Works.Status(ctx, w.OrderID, user)
		if err != nil {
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
			return say(fmt.Sprintf(tr(lang, "Тапсырыс №%d дайын, бірақ файлды WhatsApp арқылы жібере алмадым. Осы чатқа «файл келмеді» деп жаз.",
				"Заказ №%d готов, но отправить файл через WhatsApp не получилось. Напиши в этот чат «файл не пришёл».",
				"Order #%d is ready, but I could not send the file over WhatsApp. Write «the file did not arrive» in this chat."), n)), time.Hour
		}
		w.to(workDone)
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
	case "awaiting_payment":
		w.to(workAwaiting)
		return say(workStatusText(w, lang)), time.Hour
	}
	return nil, workDelay(w)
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
