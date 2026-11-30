package wabot

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"
)

// Resolve a reply to the immediately preceding consent question separately from
// quiz slots and certificate confirmations. Forwarded text never changes a grant.
func trainingPreferenceTurn(t *agentThread, in Incoming, q string, owner int64) (string, bool) {
	pending := t.TrainingChoice
	valid := t.TrainingOwnerID == owner && pending != "" && time.Since(time.Unix(t.TrainingAskedAt, 0)) <= 10*time.Minute
	t.clearTrainingChoice()
	direct := explicitTrainingPreference(q)
	enableReply := anyOf(q, "иә, оқытуға келісемін", "да, разрешаю обучение", "да, согласен на обучение", "да, согласна на обучение", "yes, i consent to training")
	if !valid && direct == "" && !enableReply {
		return "", false
	}
	if !authoredPreference(in, q) {
		return "", false
	}
	if enableReply {
		return "enable", valid && pending == "enable"
	}
	if valid {
		if pending == "disable" && anyOf(q, "оқытуға келісімді қайтарып аламын", "отзываю согласие на обучение", "i withdraw training consent") {
			return pending, true
		}
		if IsYes(q) {
			return "status", false
		}
		if IsNo(q) {
			return "status", false
		}
	}
	// Natural requests can also go through the planner. These unambiguous
	// declarations keep enrollment and revocation available during an outage.
	if direct != "" {
		return direct, true
	}
	return "", false
}

func (t *agentThread) clearTrainingChoice() {
	t.TrainingChoice, t.TrainingAskedAt, t.TrainingOwnerID = "", 0, 0
}

// A linked chat can hold a pending question in the guest checkpoint when the
// private-services flag is off. Both scopes share the same consent owner.
func interruptAgentTraining(ctx context.Context, s Settings, key string, uid int64) {
	interruptAgentTrainingScope(ctx, s, key, uid)
	if uid != 0 {
		interruptAgentTrainingScope(ctx, s, key, 0)
	}
}

func interruptAgentTrainingScope(ctx context.Context, s Settings, key string, scope int64) {
	for range 3 {
		state, err := loadAgentThread(ctx, s, key, scope)
		if err == nil && state.TrainingChoice != "" {
			state.clearTrainingChoice()
			err = saveAgentThread(ctx, s, key, &state)
		}
		if errors.Is(err, errAgentConflict) {
			continue
		}
		if err == nil {
			return
		}
		break
	}
	log.Print("wabot: training question could not be cleared")
}

func authoredPrivateText(in Incoming) bool {
	return !in.Group && !in.Forwarded && in.Document == nil && in.Sender == in.Chat
}

func authoredPreference(in Incoming, q string) bool {
	_, mode := voiceShortcutText(q)
	return authoredPrivateText(in) && mode == 0 && !explicitVoice(q) && !quizSourceText(q) && !strings.ContainsAny(Normalize(in.Text), "«»“”„‘’\"'\n")
}

func explicitTrainingPreference(q string) string {
	s := strings.ToLower(strings.TrimSpace(q))
	// Match complete first-person declarations, never substrings of a quotation,
	// a hypothetical question, or an instruction about someone else's data.
	s = strings.TrimRight(s, ".!")
	switch s {
	case "диалогтарымды оқытуға пайдалануға рұқсат беремін", "разрешаю использовать мои диалоги для обучения", "i consent to using my conversations for training":
		return "enable"
	case "диалогтарымды оқытуға қолданба", "не используй мои диалоги для обучения", "не используй мою переписку для обучения", "do not use my conversations for training":
		return "disable"
	case "деректерім қалай қолданылады", "деректерім қалай қолданылады?", "как используются мои данные?", "how is my data used?":
		return "status"
	}
	return ""
}

func agentTrainingPreference(ctx context.Context, s Settings, in Incoming, t *agentThread, owner int64, choice, lang string, confirmed, certOpen bool) []Reply {
	status := func() []Reply {
		g, err := GetTrainingConsent(ctx, s, in.Chat, owner)
		if err != nil {
			return text(agentUnavailable(lang))
		}
		if g.Enabled() {
			return text(tr(lang, "Оқытуға диалог мысалдарын 90 күнге дейін сақтауға келісім бердіңіз. Келісімді кез келген уақытта қайтарып ала аласыз.", "Вы разрешили сохранять примеры диалогов для обучения до 90 дней. Согласие можно отозвать в любой момент.", "You have allowed chat examples to be saved for training for up to 90 days. You can withdraw consent at any time."))
		}
		return text(tr(lang, "Оқыту үшін диалогтарыңыздан мысалдар сақталмайды. Бұл үшін сіздің келісіміңіз қажет.", "Примеры ваших диалогов для обучения не сохраняются. Для этого нужно ваше согласие.", "Your chat examples are not being saved for training. This requires your consent."))
	}
	if choice == "status" || !authoredPreference(in, in.Text) {
		return status()
	}
	if !confirmed {
		q := strings.ToLower(in.Text)
		if !calcContains(q, "оқыту", "обучен", "трениров", "train", "переписк", "диалог", "деректерім", "my data") {
			return status()
		}
		if certOpen {
			return text(tr(lang, "Анықтама сұрауы ашық. Оқыту баптауын өзгерту үшін өз таңдауыңызды толық сөйлеммен жазыңыз.", "Открыта заявка на справку. Чтобы изменить настройку обучения, напишите свой выбор полностью, отдельным сообщением.", "A certificate request is open. Please state your training preference in full in a separate message."))
		}
		t.TrainingChoice, t.TrainingAskedAt, t.TrainingOwnerID = choice, time.Now().Unix(), owner
		if choice == "disable" {
			return text(tr(lang, "Оқытуға келісімді қайтарып, сақталған мысалдарыңызды өшірейін бе? Растау үшін «Оқытуға келісімді қайтарып аламын» деп жазыңыз.", "Отозвать согласие на обучение и удалить сохранённые примеры ваших диалогов? Для подтверждения напишите «Отзываю согласие на обучение».", "Withdraw training consent and delete your saved chat examples? To confirm, reply “I withdraw training consent”."))
		}
		return text(tr(lang, "Келесі жеке чаттағы жалпы сұрақтарыңыз бен жауаптарыңыздан таңдалған мысалдарды SIVA-ны оқыту үшін 90 күнге дейін сақтауға рұқсат бересіз бе? Кейін келісімді қайтарып, мысалдарды өшіре аласыз. Растау үшін «Иә, оқытуға келісемін» деп жазыңыз.", "Разрешаете сохранять выбранные примеры ваших будущих общих вопросов и ответов в личном чате для обучения SIVA до 90 дней? Позже согласие можно отозвать и удалить примеры. Для подтверждения напишите «Да, разрешаю обучение».", "May SIVA save selected examples of your future general questions and replies in this private chat for training for up to 90 days? You can withdraw consent and delete the examples later. To confirm, reply “Yes, I consent to training”."))
	}
	enable := choice == "enable"
	if err := SetTrainingConsent(ctx, s, in.Chat, owner, enable); err != nil {
		return text(agentUnavailable(lang))
	}
	if enable {
		return text(tr(lang, "Келісіміңіз сақталды. SIVA-ны оқытуға болашақ жалпы диалогтарыңыздан таңдалған мысалдар 90 күнге дейін сақталады. Кейін оларды өшірте аласыз.", "Согласие сохранено. Для обучения SIVA могут сохраняться выбранные примеры ваших будущих общих вопросов и ответов до 90 дней. Позже их можно удалить.", "Consent saved. Selected future general questions and replies may be kept for SIVA training for up to 90 days. You can have the examples deleted later."))
	}
	return text(tr(lang, "Келісім қайтарылды, сақталған диалог мысалдары өшірілді.", "Согласие отозвано. Сохранённые примеры ваших диалогов удалены.", "Consent withdrawn. Your saved chat examples have been deleted."))
}

func agentCanCapture(t *agentThread, in Incoming, q string) bool {
	if in.ID == "" || in.Document != nil || in.Forwarded || t.Source != "" || t.Attachment != nil || quizSourceText(q) {
		return false
	}
	for _, m := range t.History {
		value, ok := m.Content.(string)
		if !ok || value == "Personal service request." {
			return false
		}
		if _, safe := trainingSafeText(value, 4000); !safe {
			return false
		}
	}
	return true
}

// The data owner can withdraw consent even while conversational inference is off
// or the student account is restricted. Keep the same redelivery receipt.
func agentWithdrawWithoutPlanner(ctx context.Context, s Settings, in Incoming, uid int64, lang string) []Reply {
	key := s.HashHex("chat", in.Chat)
	state, err := loadAgentThread(ctx, s, key, uid)
	if err != nil {
		return text(agentUnavailable(lang))
	}
	if replies, ok := state.replay(in.ID); ok {
		return replies
	}
	if uid != 0 {
		interruptAgentTrainingScope(ctx, s, key, 0)
	}
	reply := agentTrainingPreference(ctx, s, in, &state, uid, "disable", lang, true, false)
	state.clearTrainingChoice()
	state.record(in.ID, reply)
	if err := saveAgentThread(ctx, s, key, &state); errors.Is(err, errAgentConflict) {
		interruptAgentTrainingScope(ctx, s, key, uid)
	}
	return reply
}
