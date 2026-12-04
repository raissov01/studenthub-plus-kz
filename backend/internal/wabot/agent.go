package wabot

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/materiallang"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/quiz"
)

var PlanAgent = chat.PlanWhatsAppTurn

// handleAgentPrivate runs one private turn. If an earlier event of the chat was left pending (the process restarted or a
// model call was cut), the first answer says so once and the stale marks are cleared.
func handleAgentPrivate(ctx context.Context, s Settings, in Incoming, uid int64, lang string) ([]Reply, bool) {
	flag := &stalePending{}
	replies, ok := handleAgentPrivateTurn(context.WithValue(ctx, stalePendingKey{}, flag), s, in, uid, lang)
	if flag.cleared > 0 && ok && len(replies) > 0 && replies[0].Text != "" && replies[0].Audio == nil {
		note := Reply{Text: tr(lang, "Алдыңғы хабарыңа жауап бере алмай қалдым (қате болды). Қажет болса, қайта жібер.", "На твоё предыдущее сообщение я не успел ответить (был сбой). Если нужно, отправь его ещё раз.", "I could not answer your previous message (something failed). Please send it again if you still need it.")}
		replies = append([]Reply{note}, replies...)
	}
	return replies, ok
}

type stalePendingKey struct{}
type stalePending struct{ cleared int }

func handleAgentPrivateTurn(ctx context.Context, s Settings, in Incoming, uid int64, lang string) ([]Reply, bool) {
	q := strings.TrimSpace(Normalize(in.Text))
	if stripped, ok := Trigger(q); ok {
		q = stripped
	}
	// Withdrawal remains available during an interrupted quiz, a restriction, or
	// a private feature outage. The authenticated data owner is still known.
	if explicitTrainingPreference(q) == "disable" && authoredPreference(in, q) {
		return agentWithdrawWithoutPlanner(ctx, s, in, uid, lang), true
	}
	key := s.HashHex("chat", in.Chat)
	consentUID := uid
	trainingChecked := false
	// Deterministic refusals bypass the normal preference turn.
	defer func() {
		if !trainingChecked {
			interruptAgentTraining(ctx, s, key, consentUID)
		}
	}()
	if !config.Bool("WA_AGENT_ENABLED", true) {
		fuid := uid
		if !privateOn() {
			fuid = 0
		}
		if replies, ok := agentV2Forget(ctx, s, in, q, lang, fuid); ok {
			return replies, true // erasing data does not depend on the agent switch either
		}
		return nil, false
	}
	if utf8.RuneCountInString(q) > 8000 || len(in.ID) > 512 {
		return text(agentInputTooLarge(lang)), true
	}
	if !privateOn() {
		uid = 0
	}
	// «Forget me» comes before the guards and limits (an injection filter or a spent daily limit must not stop it) and
	// works whether or not WA_AGENT_V2 is on: erasing data is never gated by a rollout flag.
	if replies, ok := agentV2Forget(ctx, s, in, q, lang, uid); ok {
		return replies, true
	}
	// Unlinking and account binding remain in the account state machine.
	if _, ok := NormalizeCode(q); ok || IsStop(q) {
		return nil, false
	}
	var u *auth.User
	var sess *Session
	if uid > 0 {
		var blocked bool
		var err error
		u, blocked, err = loadUser(ctx, uid)
		if err != nil || u == nil {
			return text(agentUnavailable(lang)), true
		}
		lang = DetectLang(q, u.Lang)
		if blocked {
			return text(tr(lang, "Аккаунтыңыз әкімші шешімімен шектелген.", "Ваш аккаунт ограничен администратором.", "Your account is restricted.")), true
		}
		sess, err = loadSession(ctx, s, in.Chat, uid)
		if err != nil {
			return text(agentUnavailable(lang)), true
		}
	}
	if Injection(q) || Abusive(q) || ForeignLinks(q) {
		if !agentV2On() || !softGuard(ctx, q, key, false) {
			return text(refusal(lang)), true
		}
		abuse("soft-guard", key, key, q)
		ctx = withSoftGuard(ctx) // the agent answers calmly; the server only adds a state line
	}
	if OthersData(q) || (!agentV2On() && AsksContact(q)) {
		return text(contactRefusal(lang)), true
	}
	if !agentV2On() && TechProbe(q) {
		return text(techDeflect(lang)), true // the agent answers these itself
	}
	thread, err := loadAgentThread(ctx, s, key, uid)
	if err != nil {
		log.Printf("wabot: agent checkpoint unavailable")
		return text(agentUnavailable(lang)), true
	}
	if pending := thread.PendingQueue; pending != nil {
		replies, _, err := finishAgentQueueIntent(ctx, s, in.Chat, u, &thread)
		if err != nil {
			return text(agentUnavailable(lang)), true
		}
		if pending.EventID == in.ID {
			trainingChecked = true
			return replies, true
		}
	}
	if thread.interrupted(in.ID) {
		trainingChecked = true
		return text(agentInterrupted(lang)), true
	}
	if replies, ok := thread.replay(in.ID); ok {
		trainingChecked = true
		return replies, true
	}
	if n := thread.clearStalePending(in.ID, 90*time.Second); n > 0 {
		if flag, ok := ctx.Value(stalePendingKey{}).(*stalePending); ok {
			flag.cleared += n
		}
	}
	if thread.LastID != "" {
		thread.record(thread.LastID, nil)
	}
	thread.LastID, thread.LastReplies = "", nil
	ctx = chat.WithWhatsAppHistory(ctx, thread.History)
	ctx = chat.WithWhatsAppActions(ctx, nil)
	// The general answer helper may be called by an existing executor. Agent
	// turns have their own account-scoped checkpoint, including the guest scope.
	ctx = context.WithValue(ctx, privateMemoryKey{}, false)
	certOpen := sess != nil && sess.Flow == "cert"
	if consentUID != 0 {
		otherScope := int64(0)
		if uid == 0 {
			otherScope = consentUID
		}
		interruptAgentTrainingScope(ctx, s, key, otherScope)
	}
	wasPending := thread.TrainingChoice != ""
	pref, confirmedPref := trainingPreferenceTurn(&thread, in, q, consentUID)
	freshMaterial := in.Document != nil || quizSourceText(q)
	replacesFirst := freshMaterial && thread.Waiting == "first"
	if replacesFirst {
		thread.Waiting, thread.LastAsked = "", ""
	}
	if wasPending || replacesFirst {
		// Close confirmations before a new turn can fail its rate, upload or
		// planner checks and leave the previous question active.
		if err := saveAgentThread(ctx, s, key, &thread); err != nil {
			return text(agentUnavailable(lang)), true
		}
	}
	trainingChecked = true
	var grant TrainingConsent
	if pref == "" && sess == nil && agentCanCapture(&thread, in, q) {
		grant, _ = GetTrainingConsent(ctx, s, in.Chat, consentUID)
	}
	// An open paid-work dialog (works.go) owns the receipt file, the student's own yes/no to the quote and a bare
	// size number: decided by the server, never by the model. The rate limit is asked before anything is done.
	// The exam schedule's «which group?» lasts one turn: this turn either continues it (below) or moves on.
	thread.examPending = thread.Exam.pending(time.Now())
	thread.Exam.AskedAt = 0
	permit := func() bool {
		allowed, _ := allow(ctx, "wa:pm:"+key, 30, time.Minute)
		return allowed
	}
	if replies, summary, asked, ok := worksTurn(ctx, s, in, q, lang, thread.LastAsked, certOpen, permit); ok {
		if len(replies) == 0 {
			return nil, true
		}
		thread.LastAsked = asked
		thread.record(in.ID, replies)
		thread.add("Paid work order step.", summary)
		if err := saveAgentThread(ctx, s, key, &thread); err != nil {
			log.Printf("wabot: agent checkpoint write unavailable")
		}
		return replies, true
	}
	jobCommand := ""
	if in.Document == nil && !in.Forwarded && in.Sender == in.Chat {
		jobCommand = agentJobCommand(q)
	}
	shortcut := in.Document == nil && (pref != "" || jobCommand != "" || q == "" || exactAgentCommand(q) || word(q) == "5" || certOpen && agentCertChoice(sess, q, true))
	if shortcut {
		if ok, _ := allow(ctx, "wa:pm:"+key, 30, time.Minute); !ok && pref != "disable" {
			if agentV2On() && noticeOnce(ctx, "wa:floodnote:"+key, time.Minute) {
				return text(msgFlood(lang)), true
			}
			return nil, true
		}
	} else if ok, _ := allow(ctx, "wa:sd:"+s.HashHex("sender", in.Sender), s.SenderDaily, 24*time.Hour); !ok {
		if agentV2On() && !noticeOnce(ctx, "wa:sdnote:"+s.HashHex("sender", in.Sender), 24*time.Hour) {
			return nil, true // the limit was already announced today
		}
		return text(tr(lang, "Бүгінгі сұрақ лимиті бітті.", "Лимит вопросов на сегодня исчерпан.", "Today's question limit is used up.")), true
	}
	if freshMaterial {
		if refusal := thread.receiveMaterial(ctx, s, q, in.Document, lang); len(refusal) != 0 {
			return refusal, true
		}
		if err := saveAgentThread(ctx, s, key, &thread); err != nil {
			return text(agentUnavailable(lang)), true
		}
	}

	status := ""
	if thread.JobID != "" {
		status, _ = agentJobStatus(ctx, key, thread.JobID, uid)
	}
	waiting := thread.Waiting
	if certOpen {
		waiting = "cert_" + sess.Step
	}
	input := chat.WAAgentInput{Text: q, Lang: lang, History: thread.History, Task: thread.Task, Waiting: waiting, Source: thread.Source, HasFile: thread.Attachment != nil, JobStatus: status}
	var plan chat.WAAgentPlan
	var simple []Reply
	privateResult := false
	voiceShortcut := false
	if certOpen && (IsYes(q) || IsNo(q)) && (in.Forwarded || in.Document != nil || in.Sender != in.Chat) {
		return text(tr(lang, "Растауды өзіңіз жеке мәтіндік хабарламада жіберіңіз.", "Подтвердите запрос сами отдельным текстовым сообщением.", "Please confirm in your own text message.")), true
	}
	firstAnswer := agentFirstAnswerTurn(&thread, in, q)
	if !certOpen && thread.Waiting == "first" && thread.LastAsked == "first" && in.Document == nil && (IsYes(q) || IsNo(q)) && !firstAnswer {
		return text(tr(lang, "Растауды өзіңіз жеке мәтіндік хабарламада жіберіңіз.", "Подтвердите ответ сами отдельным текстовым сообщением.", "Please confirm in your own text message.")), true
	}
	certAnswer := certOpen && agentCertChoice(sess, q, in.Document == nil)
	if pref != "" {
		plan = chat.WAAgentPlan{Lang: lang, Actions: []chat.WAAction{{Kind: "training_consent", Consent: pref, Lang: lang}}}
	} else if certAnswer {
		plan = chat.WAAgentPlan{Lang: lang, Actions: []chat.WAAction{{Kind: "certificate", Lang: lang}}}
	} else if jobCommand != "" {
		plan = chat.WAAgentPlan{Lang: lang, Actions: []chat.WAAction{{Kind: jobCommand, Lang: lang}}}
	} else if !certOpen && thread.Waiting == "source" && thread.Task.Source == "ready" &&
		(in.Document != nil && (in.Forwarded || q == "" || q == in.Document.FileName) || quiz.IsReadyQuizText(q) ||
			anyOf(q, "квиз керек", "квиз қажет", "квиз", "квиз жаса", "нужен квиз", "сделай квиз", "quiz please")) {
		// The student already chose a full ready-file import. An uploaded file
		// or a generic reiteration supplies no new question count or subject.
		plan = chat.WAAgentPlan{Lang: lang, Actions: []chat.WAAction{thread.Task}}
	} else if !certOpen && thread.LastAsked != "" && thread.LastAsked == thread.Waiting && (thread.Waiting != "first" || firstAnswer) {
		plan = agentSlotPlan(thread, q, lang)
	}
	if len(plan.Actions) == 0 && in.Document == nil && !in.Forwarded && agentGradeSelection(q, sess) {
		plan = chat.WAAgentPlan{Lang: lang, Actions: []chat.WAAction{{Kind: "grades", Request: q, Lang: lang}}}
	}
	if len(plan.Actions) == 0 && thread.examPending && in.Document == nil && !in.Forwarded && !certAnswer {
		if code, ok := examCodeAnswer(q); ok {
			// The group code answers the bot's own «which group?» of the exam schedule: the exam lookup continues here,
			// never the ordinary class timetable and never a model's guess.
			l := lang
			if thread.Exam.Lang != "" {
				l = thread.Exam.Lang
			}
			plan = chat.WAAgentPlan{Lang: l, Actions: []chat.WAAction{{Kind: "exam_schedule", Request: code, Lang: l}}}
		}
	}
	if len(plan.Actions) == 0 && in.Document == nil {
		spoken, mode := voiceShortcutText(q)
		command := word(q)
		switch {
		case mode == 2 || mode == 1 && spoken == "":
			voiceShortcut = true
		case mode == 1:
			plan.Actions = []chat.WAAction{{Kind: "voice", Request: spoken, Lang: lang}}
		case q == "" && sess != nil && (sess.Flow == "grades" || certOpen):
			// a bare «Сива» during an open dialog: no numbered menu (the next «1» belongs to the dialog), only its question
			simple = text(openDialogLine(lang, sess))
		case q == "":
			// a bare «Сива» (the name only): the greeting, like the menu words; the model is never given an empty turn
			if u != nil {
				simple = text(menu(lang))
			} else {
				simple = text(publicHello(lang))
			}
		case command == "5":
			plan = chat.WAAgentPlan{Lang: lang, Actions: []chat.WAAction{{Kind: "quiz", Lang: lang, Source: "topic"}}}
		case exactAgentCommand(q):
			switch ParseCommand(q) {
			case CmdToday, CmdTomorrow:
				plan.Actions = []chat.WAAction{{Kind: "timetable", Request: q, Lang: lang}}
			case CmdGrades:
				plan.Actions = []chat.WAAction{{Kind: "grades", Request: q, Lang: lang}}
			case CmdCert:
				plan.Actions = []chat.WAAction{{Kind: "certificate", Request: q, Lang: lang}}
			default:
				switch {
				case IsAdminHelp(q):
					simple = text(adminMenu(lang, false))
				case IsMenu(q) && u != nil:
					simple = text(menu(lang))
				case IsHelp(q):
					simple = text(helpMenu(lang))
				default:
					simple = text(publicHello(lang))
				}
			}
		case (IsYes(q) || IsNo(q)) && !certOpen && thread.Waiting == "" && uid > 0:
			// Keep a stray confirmation away from the model and from new applications.
			return nil, false
		}
	}
	if agentV2On() && len(plan.Actions) == 0 && certOpen && (sess.Step == "org" || sess.Step == "region") && in.Document == nil && !in.Forwarded && in.Sender == in.Chat &&
		certOrgAnswer(q) {
		// The organisation / city answer of an open certificate dialog belongs to the dialog, not to the model.
		plan = chat.WAAgentPlan{Lang: lang, Actions: []chat.WAAction{{Kind: "certificate", Lang: lang}}}
	}
	if agentV2On() && len(plan.Actions) == 0 && len(simple) == 0 && !voiceShortcut && in.Document == nil {
		// An explicit voice request («дауыспен жауап бер», «ответь голосом», «голосовое») is decided by the server, not by
		// the model: the old answer-and-speak path produces the audio reply.
		if _, yes := voiceQuestion(q); yes {
			voiceShortcut = true
		}
	}
	if len(plan.Actions) == 0 && len(simple) == 0 && !voiceShortcut && agentV2On() {
		return agentV2Private(ctx, s, in, q, lang, u, uid, consentUID, &thread, sess, certOpen, status, grant)
	}
	if len(plan.Actions) == 0 && len(simple) == 0 && !voiceShortcut {
		if limited := agentAIBudget(ctx, s, lang); len(limited) > 0 {
			return limited, true
		}
		cctx, cancel := context.WithTimeout(ctx, 25*time.Second)
		plan, err = PlanAgent(cctx, input)
		cancel()
		if err != nil {
			return text(agentUnavailable(lang)), true
		}
	}
	if plan.Lang != "" {
		lang = plan.Lang
	}
	if err := validateAgentActions(plan.Actions); err != nil {
		return text(tr(lang, "Жалпы неше сұрақ керек және оларды қалай бөлейін?", "Сколько всего вопросов нужно и как их разделить?", "How many questions do you want, and how should I split them?")), true
	}
	singleQuiz := len(plan.Actions) == 1 && plan.Actions[0].Kind == "quiz"
	// Only an effect that a retried webhook could repeat needs the reservation; a plain answer, a lookup or a voice reply
	// is simply asked again (a reservation held during a model call is what left messages pending after a restart).
	if in.ID != "" && !singleQuiz && needsReservation(plan.Actions) {
		// Reserve compound turns and personal service actions before their first
		// effect. A single quiz persists its exact operation at the creation boundary.
		thread.reserve(in.ID)
		if err := saveAgentThread(ctx, s, key, &thread); err != nil {
			if errors.Is(err, errAgentConflict) {
				current, readErr := loadAgentThread(ctx, s, key, uid)
				if readErr == nil {
					if replies, ok := current.replay(in.ID); ok {
						return replies, true
					}
				}
			}
			return text(agentUnavailable(lang)), true
		}
	}
	preference := len(plan.Actions) == 1 && plan.Actions[0].Kind == "training_consent"
	keepsSession := sess != nil && len(plan.Actions) == 1 && (sess.Flow == "grades" && plan.Actions[0].Kind == "grades" || sess.Flow == "cert" && plan.Actions[0].Kind == "certificate")
	// a bare «Сива» (the greeting) moves nowhere: an open journal or certificate dialog stays open
	keepsSession = keepsSession || q == "" && len(plan.Actions) == 0
	if sess != nil && (sess.Flow == "grades" || certOpen) && !preference && !keepsSession {
		if err := saveSession(ctx, s, in.Chat, uid, nil); err != nil {
			return text(agentUnavailable(lang)), true
		}
	}
	replies := simple
	answer := ""
	trainingResult := ""
	if voiceShortcut {
		thread.LastAsked = ""
		replies, _ = answerAIResult(ctx, s, lang, chat.WAPublic, q, s.HashHex("sender", in.Sender), false)
		answer = "A voice shortcut was handled."
		privateResult = true
	} else if len(simple) > 0 {
		thread.LastAsked = ""
		answer = "The commands menu was shown."
	} else if len(plan.Actions) == 0 {
		thread.LastAsked = ""
		safe, ok := SafeAnswer(plan.Reply)
		if !ok {
			return text(techDeflect(lang)), true
		}
		allowed, err := outgoingAllowed(ctx, safe, false)
		if err != nil {
			return text(contentUnavailable(lang)), true
		}
		if !allowed {
			return text(answerRefusal(lang)), true
		}
		replies, answer = text(safe), safe
		trainingResult = "answered"
		if strings.HasSuffix(strings.TrimSpace(safe), "?") {
			trainingResult = "clarification"
		}
	} else {
		for i, a := range plan.Actions {
			if a.Lang == "" {
				a.Lang = lang
			}
			if a.Kind != "quiz" && a.Kind != "training_consent" {
				thread.LastAsked = ""
			}
			var out []Reply
			var summary string
			if a.Kind == "training_consent" {
				out = agentTrainingPreference(ctx, s, in, &thread, consentUID, a.Consent, lang, confirmedPref, certOpen)
				summary = "The training preference was handled."
			} else if a.Kind == "certificate" && certOpen && (certAnswer || sess.Step == "org" || sess.Step == "region") && u != nil && !u.NeedsConsent() {
				// Only the original user message can select, confirm or submit.
				r, next := stepCert(ctx, u, lang, sess, in.Text, s.Hash("chat", in.Chat))
				if err := saveSession(ctx, s, in.Chat, uid, next); err != nil {
					return text(agentUnavailable(lang)), true
				}
				out, summary = r, "The certificate dialog advanced."
			} else {
				out, summary = executeAgentAction(ctx, s, in, u, &thread, a, i, consentUID, lang)
			}
			if a.Kind == "grades" || a.Kind == "timetable" || a.Kind == "certificate" || a.Kind == "exam_calc" {
				privateResult = true
			}
			if len(plan.Actions) == 1 && len(out) == 1 && out[0].Text != "" {
				switch {
				case a.Kind == "chat" && out[0].Text == summary:
					trainingResult = "answered"
				case a.Kind == "quiz" && thread.LastAsked != "" && out[0].Text == summary:
					trainingResult = "clarification"
				case a.Kind == "quiz" && thread.JobID != "" && out[0].Text == summary:
					trainingResult = "queued"
				case a.Kind == "quiz" && strings.HasPrefix(summary, "A quiz with "):
					trainingResult = "completed"
				}
			}
			replies = append(replies, out...)
			answer += summary + "\n"
		}
	}
	if len(replies) == 0 {
		replies = text(agentUnavailable(lang))
	}
	if thread.PendingQueue != nil {
		return replies, true
	}
	if preference {
		if uid == consentUID {
			thread.record(in.ID, replies)
		} else {
			thread.record(in.ID, nil)
		}
	} else if privateResult {
		thread.record(in.ID, nil)
		thread.add("Personal service request.", strings.TrimSpace(answer))
	} else {
		thread.record(in.ID, replies)
		thread.add(q, strings.TrimSpace(answer))
	}
	if err := saveAgentThread(ctx, s, key, &thread); err != nil {
		log.Printf("wabot: agent checkpoint write unavailable")
	} else if grant.Enabled() && !privateResult && !preference && trainingResult != "" && len(replies) == 1 {
		var kinds []string
		for _, a := range plan.Actions {
			kinds = append(kinds, a.Kind)
		}
		_, err := RecordTrainingExample(ctx, s, grant, in, TrainingTurn{Reply: replies[0].Text, Actions: kinds, Lang: lang, Result: trainingResult, Model: chat.Model()})
		if err != nil {
			log.Printf("wabot: training example not saved")
		}
	}
	return replies, true
}

// Store an upload independently of the next inference so a transient planner
// error can be retried without requesting the same material again.
func (t *agentThread) receiveMaterial(ctx context.Context, s Settings, q string, d *Document, lang string) []Reply {
	if d != nil {
		if d.Error != "" || len(d.Data) == 0 || len(d.Data) > 4<<20 || len(d.FileName) > 1024 || len(d.Mime) > 128 {
			return text(tr(lang, "Файл жүктелмеді. 4 МБ-қа дейінгі файлды қайта жіберіңіз.", "Файл не загрузился. Пришлите файл до 4 МБ.", "Please resend a file up to 4 MB."))
		}
		t.Source, t.Attachment, t.AttachmentNotes = "", d, false
		if strings.HasPrefix(d.Mime, "image/") && ReadImage != nil {
			if limited := agentAIBudget(ctx, s, lang); len(limited) > 0 {
				return limited
			}
			source, err := ReadImage(ctx, d.Data)
			if errors.Is(err, quiz.ErrPhotoSourceTooLong) {
				return text(quiz.PhotoSourceTooLongMessage(lang))
			}
			if err != nil || strings.TrimSpace(source) == "" {
				return text(tr(lang, "Фото анық оқылмады. Анығырақ фото жіберіңіз.", "Не удалось прочитать фото. Пришлите более чёткое.", "Please send a clearer photo."))
			}
			if utf8.RuneCountInString(source) > 8000 {
				return text(agentInputTooLarge(lang))
			}
			if MentionsPassword(source) || AsksContact(source) || OthersData(source) {
				return text(contactRefusal(lang))
			}
			t.Source, t.Attachment = source, nil
		}
	} else if quizSourceText(q) {
		if !quiz.IsReadyQuizText(q) {
			q = quizExamSource(q)
		}
		t.Source, t.Attachment, t.AttachmentNotes = q, nil, false
	}
	if t.Waiting == "" {
		t.Task = chat.WAAction{}
	}
	return nil
}

// A numbered subject selection belongs to the student's open journal menu.
func agentGradeSelection(q string, sess *Session) bool {
	if sess == nil || sess.Flow != "grades" || !gradeFollowup(q, sess) {
		return false
	}
	if Choice(q, len(sess.GradeChoices)) > 0 {
		return true
	}
	if explicitVoice(q) || quizQuestion(q) || publicExamSchedule(q) || generalGradeExplanation(q) {
		return false
	}
	if isGradeDayFollowup(q) || isGradeNext(q) || isGradeQuestion(q) {
		return true
	}
	if len(strings.Fields(q)) <= 3 && (len(requestedGradeKinds(q)) > 0 || gradeWeek.MatchString(q)) {
		return true
	}
	// A short subject name can contain a typo. An instruction that merely
	// mentions a subject needs planning, rather than another record read.
	words := gradeSubjectTokens(q)
	for _, subject := range sess.GradeChoices {
		all := len(words) > 0
		for _, w := range words {
			if len(matchingGradeSubjects(w, []GradeLine{{Name: subject}})) == 0 {
				all = false
				break
			}
		}
		if all {
			return true
		}
	}
	return false
}

// openDialogLine repeats where an open dialog stands: the subject list of the journal, or that the certificate dialog
// waits for an answer to its last question (*жоқ* cancels it, as in stepCert).
func openDialogLine(lang string, sess *Session) string {
	if sess.Flow == "grades" && len(sess.GradeChoices) > 0 {
		var b strings.Builder
		b.WriteString(tr(lang, "Пәнді таңдаңыз (нөмірін жазыңыз):", "Выберите предмет (напишите номер):", "Pick a subject (send its number):"))
		for i, name := range sess.GradeChoices {
			fmt.Fprintf(&b, "\n%d. %s", i+1, name)
		}
		return b.String()
	}
	if sess.Flow == "grades" {
		return tr(lang, "Бағалар ашық тұр: пәнді немесе кезеңді жазыңыз.", "Оценки открыты: напишите предмет или период.", "Your grades are open: name a subject or a period.")
	}
	return tr(lang, "Справка рәсімдеу ашық тұр: соңғы сұраққа жауап беріңіз немесе тоқтату үшін *жоқ* деп жазыңыз.", "Оформление справки открыто: ответьте на последний вопрос или напишите *нет*, чтобы отменить.", "The certificate request is open: answer its last question, or send *no* to cancel.")
}

func agentCertChoice(sess *Session, q string, textOnly bool) bool {
	if !textOnly {
		return false
	}
	if IsNo(q) || IsYes(q) {
		return true
	}
	switch sess.Step {
	case "pick", "regionPick":
		return Choice(q, 999) > 0
	case "langs":
		return len(Choices(q, len(langPick))) > 0
	}
	return false
}

func agentSlotPlan(t agentThread, q, lang string) chat.WAAgentPlan {
	a := t.Task
	if t.Waiting == "first" && (IsYes(q) || IsNo(q)) && a.Kind == "quiz" {
		return chat.WAAgentPlan{Lang: lang, Actions: []chat.WAAction{a}}
	}
	n, err := strconv.Atoi(q)
	if err != nil || n <= 0 || a.Kind != "quiz" {
		return chat.WAAgentPlan{}
	}
	switch t.Waiting {
	case "total":
		a.Total = n
	case "parts":
		a.Parts, a.PerPart = n, 0
	case "perPart":
		a.PerPart, a.Parts = n, 0
	default:
		return chat.WAAgentPlan{}
	}
	return chat.WAAgentPlan{Lang: lang, Actions: []chat.WAAction{a}}
}

func agentFirstAnswerTurn(t *agentThread, in Incoming, q string) bool {
	return t.Waiting == "first" && t.LastAsked == "first" && t.Attachment != nil && authoredQuizConfirmation(in) && (IsYes(q) || IsNo(q))
}

func agentJobCommand(q string) string {
	switch {
	case anyOf(q, "статус", "статус квиза", "квиз күйі", "квиз статусы", "status", "quiz status"):
		return "status"
	case anyOf(q, "отмена", "отмени квиз", "отмена квиза", "квизді тоқтат", "болдырмау", "cancel", "cancel quiz"):
		return "cancel"
	default:
		return ""
	}
}

func exactAgentCommand(q string) bool {
	return anyOf(q, "1", "2", "3", "4", "?", "мәзір", "мазир", "мэзир", "меню", "menu", "команды", "командалар", "команда", "commands", "help", "помощь", "көмек", "админ", "admin help", "бағалар", "багалар", "оценки", "grades", "кесте", "расписание", "timetable", "schedule", "справка", "анықтама", "certificate")
}
func agentAIBudget(ctx context.Context, s Settings, lang string) []Reply {
	if ok, _ := allow(ctx, "wa:ai:day", s.AIDaily, 24*time.Hour); ok {
		return nil
	}
	return text(tr(lang, "SIVA AI бүгінгі сұрақ лимитіне жетті. Ертең қайта сұраңыз.", "Дневной лимит SIVA AI исчерпан. Попробуйте завтра.", "SIVA AI has reached its daily limit. Please try again tomorrow."))
}
func agentInputTooLarge(lang string) string {
	return tr(lang, "Материал тым ұзын. Бір хабарламада 8000 таңбаға дейін жіберіңіз.", "Материал слишком длинный. Пришлите до 8000 знаков за раз.", "Please send up to 8,000 characters of material at a time.")
}
func agentUnavailable(lang string) string {
	return tr(lang, "Сұрауды қазір өңдей алмадым. Қайта жіберіңіз.", "Сейчас не удалось обработать запрос. Отправьте ещё раз.", "I could not process that request right now. Please try again.")
}
func validateAgentActions(actions []chat.WAAction) error {
	if len(actions) > 3 {
		return fmt.Errorf("too many actions")
	}
	irreversible := 0
	for _, a := range actions {
		switch a.Kind {
		case "certificate":
			irreversible++
		case "training_consent":
			if len(actions) != 1 || (a.Consent != "enable" && a.Consent != "disable" && a.Consent != "status") {
				return fmt.Errorf("invalid training preference")
			}
		case "quiz", "grades", "timetable", "chat", "voice", "exam_calc", "exam_schedule", "cancel", "status":
		default:
			return fmt.Errorf("unknown action")
		}
		if len([]rune(a.Topic)) > 500 || len([]rune(a.Request)) > 2000 {
			return fmt.Errorf("oversized action field")
		}
		if a.Total < 0 || a.Total > 300 || a.Parts < 0 || a.Parts > 50 || a.PerPart < 0 || a.PerPart > 300 {
			return fmt.Errorf("invalid bounds")
		}
		if a.Total > 0 && a.Parts > a.Total {
			return fmt.Errorf("more parts than questions")
		}
		if a.Total > 0 && a.Parts > 0 && a.PerPart > 0 && a.Parts != (a.Total+a.PerPart-1)/a.PerPart {
			return fmt.Errorf("conflicting partition")
		}
	}
	if irreversible > 0 && len(actions) > 1 {
		return fmt.Errorf("certificate must be separate")
	}
	return nil
}
func executeAgentAction(ctx context.Context, s Settings, in Incoming, u *auth.User, t *agentThread, a chat.WAAction, index int, bindingOwner int64, lang string) ([]Reply, string) {
	key := s.HashHex("chat", in.Chat)
	if (a.Kind == "chat" || a.Kind == "voice") && t.Source != "" && (in.Document != nil || quizSourceText(in.Text) || a.Source == "previous" || a.Source == "notes" || calcContains(strings.ToLower(in.Text), "на фото", "на картинке", "эту фотографию", "этот материал", "этом материале", "осы сурет", "мына сурет", "сол сурет", "мына фото", "осы фото", "суретт", "осыны", "this photo", "this picture", "this material", "that photo")) {
		ctx = chat.WithWhatsAppImageText(ctx, t.Source)
	}
	if a.Kind == "grades" && generalGradeExplanation(in.Text) {
		a.Kind, a.Request = "chat", in.Text
	}
	if a.Kind == "timetable" && publicExamSchedule(in.Text) {
		a.Kind, a.Request = "exam_schedule", in.Text
	}
	if (a.Kind == "cancel" || a.Kind == "status") && (in.Forwarded || in.Document != nil || quizSourceText(in.Text)) {
		return text(tr(lang, "Тапсырманы басқару үшін бөлек хабарлама жазыңыз.", "Чтобы управлять задачей, напишите отдельное сообщение.", "Send a separate message to manage your quiz.")), "Attached or forwarded material did not authorize a job action."
	}
	switch a.Kind {
	case "cancel":
		if err := cancelAgentJob(ctx, key, t.JobID, t.UserID); err != nil {
			if errors.Is(err, errAgentJobInactive) {
				return agentJobStatusReply(ctx, s, key, t.JobID, lang, t.UserID), "The quiz was already inactive. Its current status was shown."
			}
			return text(agentUnavailable(lang)), "Cancellation failed."
		}
		t.Task = chat.WAAction{}
		t.Waiting = ""
		t.JobID = ""
		t.Attachment, t.AttachmentNotes, t.Source, t.LastAsked = nil, false, "", ""
		msg := tr(lang, "Тапсырманы тоқтаттым.", "Задачу остановил.", "The task is stopped.")
		return text(msg), msg
	case "status":
		if t.JobID != "" {
			return agentJobStatusReply(ctx, s, key, t.JobID, lang, t.UserID), "Task progress was shown."
		}
		return text(tr(lang, "Қазір орындалып жатқан тапсырма жоқ.", "Сейчас нет выполняемой задачи.", "No task is running right now.")), "No task running."
	case "quiz":
		return executeAgentQuiz(ctx, s, in, u, t, a, index, bindingOwner, lang)
	case "grades", "timetable", "certificate":
		// Instructions quoted inside course material cannot request a personal
		// service. An attachment's caption can authorize a separate explicit action.
		if quizSourceText(in.Text) || in.Document != nil && !agentPersonalCaption(in.Text, a.Kind) {
			return text(tr(lang, "Жеке қызмет керек болса, оны бөлек хабарламада сұраңыз.", "Если нужна личная услуга, попросите о ней отдельным сообщением.", "Please request a personal service in a separate message.")), "The source material did not authorize a personal request."
		}
		if !privateOn() {
			return text(soonText(lang)), "Private services are disabled."
		}
		if u == nil {
			return text(linkHelp(lang, s)), "Account linking was requested for own personal records."
		}
		if u.NeedsConsent() {
			return text(linkHelp(lang, s)), "Consent required before personal records."
		}
		switch a.Kind {
		case "grades":
			previous, err := loadSession(ctx, s, in.Chat, u.ID)
			if err != nil {
				return text(agentUnavailable(lang)), "Grade service unavailable."
			}
			r, next := gradeReply(ctx, u, lang, a.Request, previous)
			_ = saveSession(ctx, s, in.Chat, u.ID, next)
			return r, "The student's own grades were shown through the authorized service. No grade values are included in this history."
		case "timetable":
			off := 0
			if word(a.Request) == "2" || calcContains(strings.ToLower(a.Request), "ертен", "ертең", "завтра", "tomorrow") {
				off = 1
			}
			return text(timetable(ctx, u, lang, off)), "The student's own timetable was shown through the authorized service."
		case "certificate":
			r, next := startCertForQuestion(ctx, u, lang, a.Request)
			_ = saveSession(ctx, s, in.Chat, u.ID, next)
			return r, "A certificate request was prepared; explicit confirmation is still required."
		}
	case "exam_schedule":
		code := examGroupCode(a.Request)
		if code == "" {
			code = examKnownCode(t.Exam, "", u)
		}
		r, summary, outcome := examLookup(ctx, s, s.HashHex("agent-exam-schedule", key+strconv.FormatInt(t.UserID, 10)), s.HashHex("sender", in.Sender), code, lang)
		t.Exam.after(code, outcome, lang, time.Now())
		return r, summary
	case "exam_calc":
		r, _ := examCalcReply(ctx, s.HashHex("agent-exam-calc", key+strconv.FormatInt(t.UserID, 10)), a.Request, lang)
		return r, "An exam what-if calculation was requested; no personal records fetched."
	case "voice":
		cctx := chat.WithWhatsAppActions(ctx, nil)
		cctx = context.WithValue(cctx, actionStateKey{}, &actionState{})
		return answerAI(cctx, s, lang, chat.WAUnlinked, "гс1 "+a.Request, s.HashHex("sender", in.Sender), false), "A voice response was requested."
	case "chat":
		cctx := chat.WithWhatsAppActions(ctx, nil)
		r, ok := answerAIResult(cctx, s, lang, chat.WAPublic, a.Request, s.HashHex("sender", in.Sender), false)
		if ok && len(r) > 0 {
			return r, r[0].Text
		}
		return r, "The answer service was unavailable."
	}
	return text(agentUnavailable(lang)), "Unsupported action."
}

func agentReadyFileRequest(q string) bool {
	q = commandLetters.Replace(strings.ToLower(q))
	return calcContains(q, "дайын файл", "дайын сурак", "дайын тесттен", "готовый файл", "готового файла", "готовом файле", "готовый вопрос", "готовые вопрос", "готовых вопрос", "готовыми вопрос", "импортируй тест", "из готового теста", "existing questions", "prepared questions", "ready-made")
}

func agentPersonalCaption(q, kind string) bool {
	switch kind {
	case "grades":
		return isGradeQuestion(q) && !generalGradeExplanation(q)
	case "timetable":
		cmd := ParseCommand(q)
		return cmd == CmdToday || cmd == CmdTomorrow
	case "certificate":
		return ParseCommand(q) == CmdCert
	default:
		return false
	}
}

func executeAgentQuiz(ctx context.Context, s Settings, in Incoming, u *auth.User, t *agentThread, a chat.WAAction, index int, bindingOwner int64, lang string) ([]Reply, string) {
	key := s.HashHex("chat", in.Chat)
	if u != nil && u.NeedsConsent() {
		return text(linkHelp(lang, s)), "Consent required before creating an owned quiz."
	}
	// A bare menu command starts a new quiz. An explicit, new topic must
	// not silently acquire the previous document or its language preference.
	pastedMaterial := quizSourceText(in.Text)
	freshMaterial := in.Document != nil || pastedMaterial
	readyRequest := !pastedMaterial && !in.Forwarded && in.Sender == in.Chat && agentReadyFileRequest(in.Text)
	readyContext := t.Task.Kind == "quiz" && t.Task.Source == "ready" && (!freshMaterial || t.Waiting == "source")
	if readyRequest && !freshMaterial {
		reusesMaterial := a.Source == "previous" && (t.Source != "" || t.Attachment != nil)
		if !reusesMaterial && (t.Waiting == "" || t.Task.Source != "ready") {
			// A newly requested ready file is independent of an earlier draft.
			t.Source, t.Attachment, t.AttachmentNotes = "", nil, false
			t.Task = chat.WAAction{}
		}
	}
	if readyRequest || in.Document != nil && t.Waiting == "source" && readyContext {
		a.Source = "ready"
	} else if a.Source == "ready" && !readyContext {
		// A generic upload lets the adapter recognize either a bank or a lecture.
		a.Source = "previous"
	}
	numericSlot := t.LastAsked != "" && t.LastAsked == t.Waiting && (t.Waiting == "parts" || t.Waiting == "perPart" || t.Waiting == "total")
	menuQuiz := word(in.Text) == "5" && !numericSlot
	newTopic := a.Source == "topic" && !freshMaterial && (menuQuiz || t.Task.Kind != "quiz" || !strings.EqualFold(a.Topic, t.Task.Topic))
	if newTopic {
		t.Source, t.Attachment, t.AttachmentNotes = "", nil, false
	}
	sameTask := t.Task.Kind == "quiz" && !newTopic && (!freshMaterial || t.Waiting == "source")
	directRevision := sameTask && !freshMaterial && !in.Forwarded && in.Sender == in.Chat
	if sameTask {
		if (a.Source == "" || a.Source == "previous") && (t.Task.Source == "notes" || t.Task.Source == "ready") {
			a.Source = t.Task.Source
		}
		if a.Total == 0 {
			a.Total = t.Task.Total
		}
		if a.Topic == "" {
			a.Topic = t.Task.Topic
		}
		withdrawsSplit := directRevision && !a.Split && singleQuizRequested(in.Text)
		if a.Parts == 0 && a.PerPart == 0 && !withdrawsSplit {
			a.Parts, a.PerPart = t.Task.Parts, t.Task.PerPart
			a.Split = a.Split || t.Task.Split
		}
	} else {
		// A newly chosen task has no job yet. An older job continues under its
		// original identity and can still deliver its own result.
		t.JobID = ""
	}
	if t.Attachment == nil && quiz.IsPhotoMetaOnly(t.Source) {
		// Earlier photo reads could save a provider comment as material. Keep
		// the requested count and partition while asking for a readable source.
		t.Source, a.Source, a.Topic = "", "previous", ""
		if !a.LanguageExplicit {
			a.Lang = lang
		}
	}
	if a.Source == "notes" {
		t.AttachmentNotes = true
	} else if a.Source == "ready" {
		t.AttachmentNotes = false
	}
	explicit := quizExplicitLang(in.Text)
	if sameTask && (!freshMaterial || a.Source != "topic") && explicit == "" && t.Task.LanguageExplicit {
		explicit = t.Task.Lang
	}
	// PlanWhatsAppTurn also recognizes explicit language requests in the
	// current turn. Never reuse a previous file's translation preference.
	if explicit == "" && a.LanguageExplicit && !(freshMaterial && t.Task.LanguageExplicit) {
		explicit = a.Lang
	}
	if pastedMaterial {
		explicit = ""
	}
	a.LanguageExplicit = explicit != ""
	if explicit != "" {
		a.Lang = explicit
	} else if t.Source != "" {
		a.Lang = materiallang.Detect(t.Source, a.Lang)
	} else if t.Attachment != nil && sameTask && t.Task.Lang != "" {
		a.Lang = t.Task.Lang
	}
	readyText := !t.AttachmentNotes && quiz.IsReadyQuizText(t.Source)
	var relativeTotal int
	var specifiesRatio bool
	if directRevision {
		relativeTotal, specifiesRatio = relativeQuizTotal(in.Text, t.Task)
	}
	if freshMaterial && in.Document == nil && readyText {
		// The numbers in a pasted ready quiz belong to that quiz.
		a.Total = 0
	} else if specifiesRatio {
		a.Total = relativeTotal
	} else if a.Total != 0 && !(sameTask && a.Total == t.Task.Total) && !agentQuantityGrounded(in.Text, a) {
		a.Total = 0
	}
	if a.Total > 0 && a.Parts > a.Total {
		return text(tr(lang, "Бөлік саны сұрақ санынан артық. Қанша бөлік керек?", "Число частей больше числа вопросов. Сколько частей нужно?", "There are more parts than questions. How many parts do you want?")), "The requested partition needs clarification."
	}
	t.Task = a
	ask := func(slot, msg string) ([]Reply, string) {
		t.Waiting = slot
		t.LastAsked = slot
		return text(msg), msg
	}
	if a.Source == "ready" && t.Source == "" && t.Attachment == nil {
		return ask("source", tr(lang, "Дайын сұрақтары мен жауаптары бар Word, PDF немесе Excel файлын жіберіңіз. Сұрақтарды өзгертпей оқимын.", "Пришлите Word, PDF или Excel с готовыми вопросами и ответами. Сохраню исходные вопросы и ключи.", "Send the Word, PDF or Excel file with the prepared questions and answers. I’ll preserve its questions and keys."))
	}
	if a.Source == "previous" && t.Source == "" && t.Attachment == nil && !(sameTask && a.Topic != "") {
		return ask("source", tr(lang, "Материалды қайта жіберіңіз. Сұрақ саны мен бөлу параметрі сақталды.", "Пришлите материал ещё раз. Число вопросов и параметры разделения сохранены.", "Please resend the material. Your count and partition settings are saved."))
	}
	if t.Source == "" && t.Attachment == nil && len([]rune(a.Topic)) < 3 {
		return ask("topic", tr(lang, "Қай тақырыптан квиз керек? Тақырыпты не материалды жіберіңіз.", "На какую тему нужен квиз? Пришлите тему или материал.", "Which topic should the quiz cover? Send the topic or material."))
	}
	if a.Total == 0 && t.Attachment == nil && !readyText {
		return ask("total", tr(lang, "Жалпы шамамен қанша сұрақ керек? Санын жазыңыз.", "Сколько примерно вопросов нужно всего? Напишите число.", "About how many questions would you like in total?"))
	}
	request := QuizRequest{Topic: a.Topic, Source: t.Source, OwnerKey: key, Lang: a.Lang, ReplyLang: lang, Count: a.Total, Parts: a.Parts, PerPart: a.PerPart, LanguageExplicit: a.LanguageExplicit, Notes: t.AttachmentNotes, ReadyOnly: a.Source == "ready", AskCount: a.Total == 0}
	request.Playable = u != nil && (a.Parts > 1 || a.PerPart > 0 && (a.Total == 0 || a.PerPart < a.Total))
	if t.Attachment != nil {
		request.FileName = t.Attachment.FileName
		request.Data = t.Attachment.Data
	}
	needsParts := a.Split && a.Parts == 0 && a.PerPart == 0
	if !request.ReadyOnly && !request.Notes && (request.Count >= 40 || (needsParts && request.Count == 0)) && quiz.WAFileIsNotes(ctx, request.Data) {
		request.Notes, t.AttachmentNotes, t.Task.Source = true, true, "notes"
	}
	if needsParts && !(a.Total == 0 && request.Notes) {
		return ask("parts", tr(lang, fmt.Sprintf("Жалпы %d сұрақты қанша бөлікке бөлемін? Мысалы, 4 бөлікке немесе «50 сұрақтан» деп жазыңыз.", a.Total), fmt.Sprintf("На сколько частей разделить все %d вопросов? Например, 4 части или «по 50 вопросов».", a.Total), fmt.Sprintf("How many parts should the %d questions have? For example 4 parts or 50 questions per part.", a.Total)))
	}
	q := strings.TrimSpace(Normalize(in.Text))
	if stripped, ok := Trigger(q); ok {
		q = stripped
	}
	if agentFirstAnswerTurn(t, in, q) {
		if IsNo(q) {
			t.Waiting, t.LastAsked = "", ""
			return text(tr(lang, "Дұрыс жауаптары белгіленген файлды немесе жауап кілтін жіберіңіз.", "Пришлите файл с отмеченными правильными ответами или ключ.", "Send a file with marked correct answers or its key.")), "Answer key requested; no guessing of first option."
		}
		request.FirstAnswerConfirmed = true
	}
	// Ready documents are parsed locally and can require a direct confirmation
	// before using the first option as the answer key. Keep that prompt in this turn.
	readyDocument := len(request.Data) > 0 && !request.Notes
	readyImport := request.ReadyOnly || readyDocument || readyText
	if !readyImport {
		// Only generation treats the requested total as the final size. Keep
		// the original partition choice through an import's key confirmation.
		if a.Parts == 1 {
			// One part is the whole quiz. A per-part size left over from an earlier
			// partition would split the next, larger total again.
			a.PerPart = 0
		}
		if a.Total > 0 && a.Parts > 1 && a.PerPart == 0 && a.Total%a.Parts == 0 {
			a.PerPart = a.Total / a.Parts
		}
		if a.Total > 0 && a.PerPart > 0 && a.Parts == 0 {
			a.Parts = (a.Total + a.PerPart - 1) / a.PerPart
		}
		t.Task.Parts, t.Task.PerPart = a.Parts, a.PerPart
	}
	if request.Count >= 40 && !readyImport {
		if in.ID == "" {
			return text(agentUnavailable(lang)), "The job has no message identity."
		}
		binding, err := LinkedUser(ctx, s, in.Chat)
		if err != nil || binding != bindingOwner {
			return text(agentUnavailable(lang)), "The chat binding could not be verified."
		}
		if request.Notes && len(request.Data) > 0 {
			if msg := quiz.CheckWANotesFile(ctx, request.FileName, request.Data, lang); msg != "" {
				return text(msg), "The notes file could not be used for generation."
			}
		}
		delivery := a
		delivery.Lang, delivery.Request = lang, ""
		spec := request
		// The encrypted thread already contains the original bytes/text. It cannot
		// accept a new turn until its pending queue intent has finished.
		spec.Data, spec.Source = nil, ""
		t.PendingQueue = &agentQueueIntent{Address: NormalizeChat(in.Chat), BindingOwnerID: bindingOwner, EventID: in.ID, Index: index, Action: delivery, Request: spec}
		t.reserve(in.ID)
		if err := saveAgentThread(ctx, s, key, t); err != nil {
			return text(agentUnavailable(lang)), "Unable to reserve the queue request."
		}
		out, summary, err := finishAgentQueueIntent(ctx, s, in.Chat, u, t)
		if err != nil {
			return text(agentUnavailable(lang)), "The pending quiz request can be retried."
		}
		return out, summary
	}
	if CreateQuiz == nil {
		return text(agentUnavailable(lang)), "Quiz service unavailable."
	}
	if in.ID != "" && !t.interrupted(in.ID) {
		t.reserve(in.ID)
		if err := saveAgentThread(ctx, s, key, t); err != nil {
			return text(agentInterrupted(lang)), "A previous turn is still processing."
		}
	}
	cctx, cancel := context.WithTimeout(ctx, 110*time.Second)
	defer cancel()
	if progress, ok := ctx.Value(progressKey{}).(func(string)); ok {
		request.Progress = func() {
			progress(tr(lang, "Квиз жасалып жатыр, сәл күтіңіз…", "Квиз создаётся, немного подождите…", "Creating your quiz, please wait…"))
		}
	}
	r := CreateQuiz(cctx, u, request)
	if r.NeedCount {
		if r.Notes {
			t.AttachmentNotes, t.Task.Source = true, "notes"
		}
		if r.Source != "" {
			if utf8.RuneCountInString(r.Source) > 8000 {
				return text(agentInputTooLarge(lang)), "Source exceeded the input limit."
			}
			t.Source = r.Source
			t.Attachment = nil
		}
		return ask("total", tr(lang, "Материал оқылды. Жалпы шамамен қанша сұрақ керек?", "Материал прочитан. Сколько примерно вопросов нужно всего?", "I read the material. About how many questions would you like in total?"))
	}
	if r.ConfirmFirst {
		t.AttachmentNotes, t.Task.Source = false, "ready"
		return ask("first", tr(lang, fmt.Sprintf("Файлдан %d сұрақ оқылды, бірақ жауап кілті толық емес. Белгіленбеген сұрақтарда бірінші нұсқа дұрыс па? Иә немесе жоқ деп жазыңыз.", r.Count), fmt.Sprintf("Прочитано %d вопросов, но ключ неполный. В неотмеченных вопросах верен первый вариант? Ответьте да или нет.", r.Count), fmt.Sprintf("Read %d questions, but some keys are missing. Is the first option correct for unmarked questions? Reply yes or no.", r.Count)))
	}
	if r.Error != "" {
		if request.ReadyOnly {
			// The same prepared file failed again: stop asking for the same import (it was repeated four times in one chat)
			// and offer a way out that works.
			t.ReadyFails++
			if t.ReadyFails >= 2 {
				t.ReadyFails, t.Waiting, t.LastAsked = 0, "", ""
				t.Task.Source = ""
				return text(r.Error + "\n\n" + tr(lang, "Бұл файлды дайын сұрақ ретінде оқи алмадым. Сол мәтіннен жаңа квиз жасауға болады: «осы мәтіннен квиз жаса, 10 сұрақ» деп жазыңыз.", "Этот файл не читается как готовый тест. Могу сделать новый квиз из этого текста: напишите «сделай квиз из этого текста, 10 вопросов».", "I cannot read this file as a ready-made test. I can make a new quiz from the text: write «make a quiz from this text, 10 questions».")), "The prepared-quiz import failed twice; a different way was offered."
			}
		}
		return text(r.Error), "Quiz generation failed; no completed quiz was reported."
	}
	if r.URL == "" || r.Count < 1 || (!r.Ready && request.Count > 0 && r.Count != request.Count) {
		return text(agentUnavailable(lang)), "Quiz result failed validation."
	}
	if r.Notes {
		t.AttachmentNotes, t.Task.Source = true, "notes"
	} else if r.Ready {
		t.AttachmentNotes, t.Task.Source = false, "ready"
	}
	t.Task.Total = r.Count
	t.Waiting, t.LastAsked, t.JobID = "", "", ""
	delivery := a
	delivery.Lang = lang
	msg := formatAgentQuiz(r, delivery)
	return agentQuizReplies(msg), fmt.Sprintf("A quiz with %d questions was created.", r.Count)
}

// The planner may interpret number words. A count cannot come from a model
// default when the turn contains no stated quantity or retained task count.
var agentNumber = regexp.MustCompile(`[0-9]+`)
var agentNumberWords = func() map[string]int {
	words := map[string]int{}
	for n, terms := range map[int]string{
		1: "one один одна одно бір бир", 2: "two два две двух екі еки", 3: "three три трёх трех үш уш",
		4: "four четыре четырёх четырех төрт торт", 5: "five пять пяти бес", 6: "six шесть шести алты",
		7: "seven семь семи жеті жети", 8: "eight восемь восьми сегіз сегиз", 9: "nine девять девяти тоғыз тогыз",
		10: "ten десять десяти он", 11: "eleven одиннадцать", 12: "twelve dozen двенадцать дюжину",
		13: "thirteen тринадцать", 14: "fourteen четырнадцать", 15: "fifteen пятнадцать", 16: "sixteen шестнадцать",
		17: "seventeen семнадцать", 18: "eighteen восемнадцать", 19: "nineteen девятнадцать",
		20: "twenty двадцать жиырма", 30: "thirty тридцать отыз", 40: "forty сорок қырық кырык",
		50: "fifty пятьдесят елу", 60: "sixty шестьдесят алпыс", 70: "seventy семьдесят жетпіс жетпис",
		80: "eighty восемьдесят сексен", 90: "ninety девяносто тоқсан токсан", 100: "hundred сто сотню жүз жуз",
		200: "двести", 300: "триста",
	} {
		for _, w := range strings.Fields(terms) {
			words[w] = n
		}
	}
	return words
}()

func agentQuantityGrounded(q string, a chat.WAAction) bool {
	if quizSourceText(q) {
		// The paragraph numbers in a pasted topic list are not a requested count.
		q = numberedSource.ReplaceAllString(q, "")
	}
	for _, v := range agentNumber.FindAllString(q, -1) {
		n, err := strconv.Atoi(v)
		if err == nil && n == a.Total {
			return true
		}
	}
	if a.Parts > 0 && a.PerPart > 0 && a.Total == a.Parts*a.PerPart && strings.Contains(q, strconv.Itoa(a.Parts)) && strings.Contains(q, strconv.Itoa(a.PerPart)) {
		return true
	}
	n := 0
	for _, w := range strings.FieldsFunc(strings.ToLower(q), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if w == "and" && n >= 100 {
			continue
		}
		v, ok := agentNumberWords[w]
		if !ok {
			if n == a.Total {
				return true
			}
			n = 0
		} else if v == 100 && n > 0 && n < 10 {
			n *= 100
		} else {
			n += v
		}
	}
	return n == a.Total
}

func agentInterrupted(lang string) string {
	return tr(lang, "Бұл хабарлама өңделіп жатыр немесе өңдеу үзіліп қалды. Қайталап орындамас бұрын нәтижесін тексеріңіз.", "Предыдущий запрос ещё обрабатывается или был прерван. Проверьте результат перед повторной отправкой.", "The previous request is still processing or was interrupted. Check the result before sending a new request.")
}

func finishAgentQueueIntent(ctx context.Context, s Settings, address string, u *auth.User, t *agentThread) ([]Reply, string, error) {
	p := t.PendingQueue
	key := s.HashHex("chat", address)
	owner := int64(0)
	if u != nil {
		owner = u.ID
	}
	if p == nil || !p.matchesChat(s, key) || p.Request.OwnerKey != key || t.UserID != owner {
		return nil, "", errCipher
	}
	if p.Address != "" {
		binding, err := LinkedUser(ctx, s, address)
		if err != nil {
			return nil, "", err
		}
		if binding != p.BindingOwnerID || (owner != 0 && owner != binding) {
			return nil, "", errCipher
		}
	}
	lang := p.Action.Lang
	req := p.Request
	req.Source = t.Source
	if t.Attachment != nil {
		req.FileName, req.Data = t.Attachment.FileName, t.Attachment.Data
	}
	var msg string
	if u != nil && u.NeedsConsent() {
		msg = linkHelp(lang, s)
	} else {
		id, err := queueAgentQuiz(ctx, s, Incoming{Chat: address, ID: p.EventID}, p.Index, u, p.Action, req)
		switch {
		case errors.Is(err, errAgentJobDaily):
			msg = tr(lang, "Бүгінгі үлкен квиз лимиті бітті.", "Лимит больших квизов на сегодня исчерпан.", "Today's large quiz limit is used up.")
		case errors.Is(err, errAgentQueueBusy):
			msg = tr(lang, "Квиз кезегі толы. Біраздан кейін қайта жіберіңіз.", "Очередь квизов заполнена. Попробуйте чуть позже.", "The quiz queue is full. Please try again shortly.")
		case err != nil:
			return nil, "", err
		default:
			t.JobID, t.Waiting, t.LastAsked = id, "", ""
			a := p.Action
			msg = tr(lang, fmt.Sprintf("%d сұрақтық квизді дайындап жатырмын. Дайын болғанда осы чатқа жіберемін.", req.Count), fmt.Sprintf("Готовлю квиз на %d вопросов. Когда закончу, отправлю сюда.", req.Count), fmt.Sprintf("Preparing your %d-question quiz. I'll send it here when complete.", req.Count))
			if a.PerPart > 0 {
				msg += tr(lang, fmt.Sprintf(" %d сұрақтан %d бөлік болады.", a.PerPart, a.Parts), fmt.Sprintf(" Будет %d частей по %d вопросов.", a.Parts, a.PerPart), fmt.Sprintf(" %d parts with up to %d questions each.", a.Parts, a.PerPart))
			} else if a.Parts > 0 {
				msg += tr(lang, fmt.Sprintf(" %d бөлік болады.", a.Parts), fmt.Sprintf(" Будет %d частей.", a.Parts), fmt.Sprintf(" There will be %d parts.", a.Parts))
			}
		}
	}
	out := text(msg)
	t.PendingQueue = nil
	t.record(p.EventID, out)
	if err := saveAgentThread(ctx, s, key, t); err != nil {
		if errors.Is(err, errAgentConflict) {
			current, readErr := loadAgentThread(ctx, s, key, t.UserID)
			if readErr == nil {
				if replay, ok := current.replay(p.EventID); ok {
					*t = current
					return replay, msg, nil
				}
			}
		}
		t.PendingQueue = p
		return nil, "", err
	}
	return out, msg, nil
}

func needsReservation(actions []chat.WAAction) bool {
	for _, a := range actions {
		switch a.Kind {
		case "chat", "voice", "exam_schedule", "exam_calc", "status":
		default:
			return true
		}
	}
	return false
}
