package wabot

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

var errWelcomeGroup = errors.New("wabot: invalid welcome group")

// GroupWelcome describes only capabilities that are available. It is sent once on a real join event.
func GroupWelcome() string {
	text := "Сәлем! Мен *SIVA* — студенттерге арналған ЖИ көмекшімін.\n\n" +
		"• Оқу, емтихан, грант және SIVA туралы сұрақтарға жауап беремін.\n" +
		"• Топ кестесін жіберіп, сабақ алдында еске сала аламын — оны топ әкімшісі қосады.\n"
	if chat.AssistantToolsEnabled() {
		text += "• Ауа райы мен валюта бағамын айтамын.\n"
	}
	if voiceReady() {
		text += "• Сұрасаңыз, дауыстық жауап жіберемін: «Сива, дауыспен жауап бер …».\n"
	}
	personal := "Жеке бағалар мен анықтамалар — SIVA сайтында: " + config.SiteURL()
	if privateOn() {
		personal = "Баға мен справка үшін сайтқа кіріңіз немесе тіркеліңіз, «WhatsApp қосу» кодын маған жекеге жіберіңіз: " + config.SiteURL() + "/settings?s=notify#wa-settings"
	}
	return text + "\nМені *«Сива, …»* деп шақырыңыз, @белгілеңіз немесе хабарламама жауап беріңіз. Жай әңгімеге араласпаймын.\n" +
		"*Сива, көмек* — мүмкіндіктерім.\n*Сива, админ командалары* — кестені қосу.\n" +
		personal
}

// WelcomeGroup queues an introduction atomically with its persistent receipt. Retried notifications cannot
// enqueue a second introduction, even after delivery was acknowledged or the containers restarted.
func WelcomeGroup(ctx context.Context, s Settings, rawChat string) error {
	group := NormalizeChat(rawChat)
	if group == "" || !strings.HasSuffix(group, "@g.us") {
		return errWelcomeGroup
	}
	hash := s.HashHex("chat", group)
	if !s.Ready() || paused(ctx, s) || !s.groupAllowed(group) || groupBlocked(ctx, hash) {
		return nil
	}
	return db.Tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `insert into wa_group_welcomes (group_hash) values ($1) on conflict do nothing`, hash)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		enc, err := s.Seal(0, group)
		if err != nil {
			return err
		}
		var id string
		if err = tx.QueryRow(ctx, `insert into wa_outbox (chat_enc, body) values ($1,$2) returning id::text`, enc, GroupWelcome()).Scan(&id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `update wa_group_welcomes set outbox_id=$2::uuid where group_hash=$1`, hash, id)
		return err
	})
}
