// Package notify is the only sendMessage path: persist the inbox, queue delivery,
// and reserve the user's shared Almaty-day budget before contacting Telegram.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/webpush"
)

var client = &http.Client{Timeout: 10 * time.Second}

// Dispatcher also lets the bot use its existing pool and configured Telegram client.
// Every instance shares the same database budgets, outbox and idempotency keys.
type Dispatcher struct {
	Pool           *pgxpool.Pool
	Token, APIBase string
	Client         *http.Client
	// Push overrides the Web Push sender (tests); nil means webpush.Default(), which is
	// nil unless FEATURE_WEBPUSH is on and the VAPID keys are set.
	Push *webpush.Sender
	// sawPush (tests) sees each push message before it is encrypted
	sawPush func(webpush.Message)
}

func (d *Dispatcher) pushSender() *webpush.Sender {
	if d.Push != nil {
		return d.Push
	}
	return webpush.Default()
}

// reachable: the account can get a delivery on some channel (bot chat or browser push).
// Unreachable accounts still get the inbox row.
func (d *Dispatcher) reachable(ctx context.Context, tx pgx.Tx, userID int64) (bool, error) {
	ok, err := HasTelegram(ctx, tx, userID)
	if err != nil || ok || d.pushSender() == nil {
		return ok, err
	}
	return webpush.Has(ctx, tx, userID)
}

func dispatcher(ctx context.Context) (*Dispatcher, error) {
	p, err := db.Pool(ctx)
	return &Dispatcher{Pool: p, Token: config.Str("BOT_TOKEN", ""), APIBase: config.Str("TELEGRAM_API_BASE", "https://api.telegram.org"), Client: client}, err
}

// Direct and DirectAs are compatibility adapters, not budget exemptions.
func Direct(ctx context.Context, userID int64, text string) error {
	return DirectAs(ctx, userID, CatModeration, text)
}
func DirectAs(ctx context.Context, userID int64, c Category, text string) error {
	_, err := Send(ctx, userID, c, text, Opts{})
	return err
}
func DirectFor(c Category) func(context.Context, int64, string) error { return For(c) }

// HasTelegram excludes deleted, unlinked and inactive accounts; they still get inbox rows.
func HasTelegram(ctx context.Context, q Querier, userID int64) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `select exists (select 1 from users where id = $1 and telegram_id is not null and not bot_inactive and deleted_at is null)`, userID).Scan(&ok)
	return ok, err
}

// TelegramRejection means Telegram explicitly refused a channel send. An error of
// any other type does not authorize the caller to retry the send.
type TelegramRejection struct {
	Code       int
	RetryAfter time.Duration
}

func (e *TelegramRejection) Error() string {
	return fmt.Sprintf("telegram rejected the channel message (code %d)", e.Code)
}

type telegramResponse struct {
	OK          *bool  `json:"ok"`
	Code        int    `json:"error_code"`
	Description string `json:"description"`
}

// Channel submits one HTML message to a channel the bot administers. Channel posts
// have no recipient budget, inbox or quiet hours. The caller owns the delivery state.
func Channel(ctx context.Context, chat, text string) error {
	token := config.Str("BOT_TOKEN", "")
	if token == "" || strings.TrimSpace(chat) == "" {
		return errors.New("telegram: BOT_TOKEN or channel is not set")
	}
	body, err := json.Marshal(map[string]any{"chat_id": chat, "text": text, "parse_mode": "HTML", "disable_web_page_preview": false})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	base := strings.TrimRight(config.Str("TELEGRAM_API_BASE", "https://api.telegram.org"), "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/bot"+token+"/sendMessage", bytes.NewReader(body))
	if err != nil {
		return errors.New("telegram: bad request")
	}
	req.Header.Set("Content-Type", "application/json")
	// A 307 or 308 could otherwise replay the POST before the caller sees the response.
	channelClient := *client
	channelClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := channelClient.Do(req)
	if err != nil {
		return errors.New("telegram: channel transport outcome is unknown")
	}
	defer res.Body.Close()
	const maxResponseBytes = 64 << 10
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxResponseBytes+1))
	if err != nil || len(raw) > maxResponseBytes {
		raw = nil
	}
	return classifyChannelResponse(res.StatusCode, raw)
}

func classifyChannelResponse(status int, raw []byte) error {
	ambiguous := fmt.Errorf("telegram: ambiguous channel response (HTTP %d)", status)
	if !utf8.Valid(raw) {
		return ambiguous
	}
	fields, valid := channelObjectFields(raw, "ok", "error_code", "result", "parameters")
	var ok *bool
	if !valid || json.Unmarshal(fields["ok"], &ok) != nil || ok == nil {
		return ambiguous
	}
	if *ok {
		result, valid := channelObjectFields(fields["result"], "message_id")
		var messageID int64
		if !valid || json.Unmarshal(result["message_id"], &messageID) != nil || messageID <= 0 ||
			status < 200 || status >= 300 || fields["error_code"] != nil || fields["parameters"] != nil {
			return ambiguous
		}
		return nil
	}
	var code int
	if json.Unmarshal(fields["error_code"], &code) != nil || code != status || status < 400 || status >= 600 || fields["result"] != nil {
		return ambiguous
	}
	rejection := &TelegramRejection{Code: code}
	if fields["parameters"] != nil {
		parameters, valid := channelObjectFields(fields["parameters"], "retry_after")
		if !valid {
			return ambiguous
		}
		if delay := parameters["retry_after"]; delay != nil {
			var seconds *int64
			if json.Unmarshal(delay, &seconds) != nil || seconds == nil || *seconds < 0 {
				return ambiguous
			}
			if code == http.StatusTooManyRequests {
				rejection.RetryAfter = time.Duration(min(*seconds, math.MaxInt64/int64(time.Second))) * time.Second
			}
		}
	}
	return rejection
}

// channelObjectFields reads the fields that determine delivery or retry. JSON struct
// decoding matches keys case-insensitively and lets later duplicates override earlier ones.
func channelObjectFields(raw []byte, names ...string) (map[string]json.RawMessage, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, false
	}
	fields := make(map[string]json.RawMessage, len(names))
	for dec.More() {
		tok, err := dec.Token()
		key, isString := tok.(string)
		if err != nil || !isString {
			return nil, false
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, false
		}
		for _, name := range names {
			if !strings.EqualFold(key, name) {
				continue
			}
			if key != name || fields[name] != nil {
				return nil, false
			}
			fields[name] = value
			break
		}
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
		return nil, false
	}
	_, err := dec.Token()
	return fields, err == io.EOF
}

type delivery struct {
	text        string
	link        string // site path of the first item, opened by a click on the push
	push        *webpush.Sender
	subs        []webpush.Subscription
	markup      json.RawMessage
	chatID      int64
	ids         []int64
	reservation int64
	kind        string
	category    Category // of the first message: the push title says what it is about
	lang        string   // the receiver's users.lang
}

type telegramResult struct {
	sent, rejected, blocked bool
	err                     error
}

// deliver tries Web Push first when the account has subscriptions, then the bot. A push is
// sent when at least one browser's push service accepted it. Retrying a push is harmless:
// the notification tag ("notify-<outbox id>") replaces an earlier copy on the device.
func (d *Dispatcher) deliver(ctx context.Context, m delivery) (telegramResult, string) {
	if len(m.subs) > 0 && m.push != nil {
		url := m.link
		if url == "" {
			url = "/notifications"
		}
		title, body := PushText(m.category, m.lang, m.text)
		msg := webpush.Message{Title: title, Body: body, URL: url, Tag: fmt.Sprintf("notify-%d", m.ids[0])}
		if d.sawPush != nil {
			d.sawPush(msg)
		}
		payload, err := msg.Payload()
		if err == nil {
			res := m.push.SendAll(ctx, d.Pool, m.subs, payload, "normal")
			if res.Delivered > 0 {
				return telegramResult{sent: true}, "push"
			}
			err = fmt.Errorf("push: %d gone, %d failed", res.Gone, res.Failed)
		}
		if m.chatID == 0 {
			// Known failure, nothing accepted it: retry later (or drop once no channel is left).
			return telegramResult{rejected: true, err: err}, ""
		}
		log.Printf("notify: %v; falling back to the bot", err)
	}
	if m.chatID == 0 {
		return telegramResult{rejected: true, err: errors.New("notify: no delivery channel")}, ""
	}
	return d.transmit(ctx, m), "telegram"
}

// transmit never retries an ambiguous outcome: Telegram has no idempotency token.
// Only an explicit ok:false response is safe to retry. Reservations stay consumed
// for timeouts, broken responses and a crash after Telegram accepted a message.
func (d *Dispatcher) transmit(ctx context.Context, m delivery) telegramResult {
	body, err := json.Marshal(map[string]any{"chat_id": m.chatID, "text": m.text, "parse_mode": "HTML", "disable_web_page_preview": true, "reply_markup": m.markup})
	if err != nil {
		return telegramResult{rejected: true, err: err}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	base := d.APIBase
	if base == "" {
		base = "https://api.telegram.org"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/bot"+d.Token+"/sendMessage", bytes.NewReader(body))
	if err != nil {
		return telegramResult{rejected: true, err: err}
	}
	req.Header.Set("Content-Type", "application/json")
	c := d.Client
	if c == nil {
		c = client
	}
	res, err := c.Do(req)
	if err != nil {
		// net/http wraps failures in a URL containing the bot token. Never log it.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return telegramResult{err: fmt.Errorf("telegram transport: %w", err)}
	}
	defer res.Body.Close()
	var response telegramResponse
	if err := json.NewDecoder(res.Body).Decode(&response); err != nil || response.OK == nil {
		return telegramResult{err: fmt.Errorf("telegram: ambiguous response (%s)", res.Status)}
	}
	if *response.OK {
		return telegramResult{sent: true}
	}
	return telegramResult{rejected: true, blocked: response.Code == 403, err: fmt.Errorf("telegram: %d %s", response.Code, response.Description)}
}
