package chat

// Currency tool: a free no-key FX API (open.er-api.com, USD base). KZT/USD/EUR/RUB; «100 доллар қанша теңге».
// Rates cached ~1 hour. Public info.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
)

var fxURL = "https://open.er-api.com/v6/latest/USD"

var fxCache struct {
	mu    sync.Mutex
	at    time.Time
	rates map[string]float64
}

// fxTTL is how long USD-base rates are reused.
var fxTTL = time.Hour

func fxRates(ctx context.Context) (map[string]float64, error) {
	fxCache.mu.Lock()
	if fxCache.rates != nil && time.Since(fxCache.at) < fxTTL {
		r := fxCache.rates
		fxCache.mu.Unlock()
		return r, nil
	}
	fxCache.mu.Unlock()
	var data struct {
		Result string             `json:"result"`
		Rates  map[string]float64 `json:"rates"`
	}
	if err := toolGet(ctx, fxURL, &data); err != nil {
		return nil, err
	}
	if data.Result != "success" || data.Rates["USD"] == 0 {
		return nil, ErrUpstream
	}
	fxCache.mu.Lock()
	fxCache.at, fxCache.rates = time.Now(), data.Rates
	fxCache.mu.Unlock()
	return data.Rates, nil
}

var fxNames = map[string]string{
	"ТЕНГЕ": "KZT", "ТЕҢГЕ": "KZT", "ТГ": "KZT", "TENGE": "KZT", "KZT": "KZT",
	"ДОЛЛАР": "USD", "ДОЛЛАРОВ": "USD", "ДОЛЛ": "USD", "USD": "USD", "DOLLAR": "USD", "DOLLARS": "USD", "$": "USD",
	"ЕВРО": "EUR", "EUR": "EUR", "EURO": "EUR", "€": "EUR",
	"РУБЛЬ": "RUB", "РУБЛЕЙ": "RUB", "РУБ": "RUB", "RUB": "RUB", "RUBLE": "RUB", "ROUBLE": "RUB", "₽": "RUB",
}

func fxCode(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	if c, ok := fxNames[s]; ok {
		return c
	}
	if len(s) == 3 {
		return s
	}
	return ""
}

// currencyRun converts {amount} {from} to {to} using USD cross rates.
func currencyRun(ctx context.Context, args json.RawMessage, lang string) (string, error) {
	var a struct {
		Amount float64 `json:"amount"`
		From   string  `json:"from"`
		To     string  `json:"to"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return "", err
	}
	from, to := fxCode(a.From), fxCode(a.To)
	if a.Amount <= 0 {
		a.Amount = 1
	}
	if a.Amount > 1e12 || from == "" || to == "" {
		return [3]string{"Валютаны түсінбедім (KZT, USD, EUR, RUB).", "Не понял валюту (KZT, USD, EUR, RUB).", "I didn't get the currency (KZT, USD, EUR, RUB)."}[langIdx(lang)], nil
	}
	rates, err := fxRates(ctx)
	if err != nil {
		return "", err
	}
	rf, ro := rates[from], rates[to]
	if rf == 0 || ro == 0 {
		return [3]string{"Бұл валюта қолжетімсіз.", "Эта валюта недоступна.", "That currency is unavailable."}[langIdx(lang)], nil
	}
	// USD base: amount in `from` → USD → `to`
	result := a.Amount / rf * ro
	one := 1 / rf * ro
	return map[int]string{
		0: fmt.Sprintf("%.2f %s = %.2f %s (1 %s = %.4f %s, open.er-api.com).", a.Amount, from, result, to, from, one, to),
		1: fmt.Sprintf("%.2f %s = %.2f %s (1 %s = %.4f %s, open.er-api.com).", a.Amount, from, result, to, from, one, to),
		2: fmt.Sprintf("%.2f %s = %.2f %s (1 %s = %.4f %s, open.er-api.com).", a.Amount, from, result, to, from, one, to),
	}[langIdx(lang)], nil
}
