package bot

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestTodayAndGroupDeepLink(t *testing.T) {
	h := newHarness(t)
	oldToday, oldJoin := GroupToday, GroupJoin
	defer func() { GroupToday, GroupJoin = oldToday, oldJoin }()

	// not wired (switch off): /today is the help text
	GroupToday, GroupJoin = nil, nil
	h.say(901, "/today")
	if m := h.messages(901); len(m) == 0 || m[0].Body["text"] != txt("kk").Help {
		t.Fatalf("unwired /today: %v", m)
	}

	var asked []string
	GroupToday = func(_ context.Context, uid int64, lang string, _ time.Time) (string, bool, error) {
		asked = append(asked, lang)
		if lang == "ru" {
			return "", false, nil
		}
		return "<b>Бүгін, жұма</b>\n10:00 Математика", true, nil
	}
	h.reset()
	h.say(902, "/today")
	m := h.messages(902)
	if len(m) == 0 || !strings.Contains(m[0].Body["text"].(string), "10:00 Математика") {
		t.Fatalf("/today: %v", m)
	}
	h.reset()
	h.say(903, "/today", "ru")
	if m := h.messages(903); len(m) == 0 || !strings.Contains(m[0].Body["text"].(string), "не состоите в группе") {
		t.Fatalf("/today without a group: %v", m)
	}

	// /start group_<code>: a bot-only account (no site consent) is sent to the site with the code
	joined := ""
	GroupJoin = func(_ context.Context, uid int64, code string) (string, error) {
		if code == "BADBADBA" {
			return "", errors.New("unknown")
		}
		joined = code
		return "ВТ-21-1", nil
	}
	h.reset()
	h.say(904, "/start group_ABCDEFGH")
	m = h.messages(904)
	if joined != "" || len(m) == 0 || !strings.Contains(strings.ToLower(m[0].Body["text"].(string)), "сайт") || !strings.Contains(mustJSON(m[0].Body["reply_markup"]), "/group?join=ABCDEFGH") {
		t.Fatalf("unconsented deep link: joined=%q %v", joined, m)
	}
	// with consent the bot joins directly
	if _, err := testPool.Exec(context.Background(), `update users set consent_at = now() where telegram_id = 904`); err != nil {
		t.Fatal(err)
	}
	h.reset()
	h.say(904, "/start group_ABCDEFGH")
	if m := h.messages(904); joined != "ABCDEFGH" || len(m) == 0 || !strings.Contains(m[0].Body["text"].(string), "«ВТ-21-1» тобына қосылдыңыз") {
		t.Fatalf("deep link join: %q %v", joined, m)
	}
	h.reset()
	// (a fresh chat: bot replies share the daily notify budget)
	if _, err := testPool.Exec(context.Background(), `insert into users (telegram_id, lang, consent_at) values (905, 'kk', now())`); err != nil {
		t.Fatal(err)
	}
	h.say(905, "/start group_BADBADBA")
	if m := h.messages(905); len(m) == 0 || !strings.Contains(m[0].Body["text"].(string), "мүмкін болмады") {
		t.Fatalf("bad code: %v", m)
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
