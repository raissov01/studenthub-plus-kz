package wabot

// Sign-up through the private WhatsApp chat (docs/WA_SIGNUP.md, FEATURE_WA_SIGNUP). A student who writes privately and
// has no linked account is offered an account: the bot asks whether one already exists on the site (then the old link
// code flow), the name (required), the study group (optional) and the privacy consent, and then opens the account and
// binds it to this very number: WhatsApp itself proves the number. A group never starts or continues this flow.
// A password is never asked for or accepted.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
)

// SignupTTL: an unfinished sign-up dialog is forgotten after this much time (it does not slide).
var SignupTTL = 15 * time.Minute

// SignupOn: the sign-up / sign-in-by-WhatsApp feature is switched on (it needs the private chat too).
func SignupOn() bool {
	return features.Enabled("whatsapp") && features.Enabled("whatsapp_private") && features.Enabled("wa_signup")
}

var errSignupTaken = errors.New("wabot: this chat already has an account")

type signupDialog struct {
	Step, Name, Group, Lang string
	Attempts                int
}

const privateSuffix = "@s.whatsapp.net"

func loadSignup(ctx context.Context, s Settings, chat string) (*signupDialog, error) {
	var d signupDialog
	found := true
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		// expired dialogs (a name, a group) are removed as soon as anyone looks, not only when the next one is saved
		if _, err := tx.Exec(ctx, `delete from wa_signups where expires_at <= $1`, Now()); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `select step, coalesce(name,''), coalesce(study_group,''), lang, attempts from wa_signups
			where chat_hash = $1`, s.Hash("chat", chat)).Scan(&d.Step, &d.Name, &d.Group, &d.Lang, &d.Attempts)
		if errors.Is(err, pgx.ErrNoRows) {
			found = false // the transaction must still commit the cleanup above
			return nil
		}
		return err
	})
	if err != nil || !found {
		return nil, err
	}
	return &d, nil
}

// startSignup opens a fresh dialog: the expiry is set here once and never moved by later steps.
func startSignup(ctx context.Context, s Settings, chat string, d *signupDialog) error {
	return db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `delete from wa_signups where chat_hash = $1 or expires_at <= $2`, s.Hash("chat", chat), Now()); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `insert into wa_signups (chat_hash, step, name, study_group, lang, attempts, expires_at)
			values ($1, $2, nullif($3,''), nullif($4,''), $5, $6, $7)`,
			s.Hash("chat", chat), d.Step, d.Name, d.Group, d.Lang, d.Attempts, Now().Add(SignupTTL))
		return err
	})
}

// saveSignup stores the next step of an open dialog; its expiry stays as it was.
func saveSignup(ctx context.Context, s Settings, chat string, d *signupDialog) error {
	return db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update wa_signups set step = $2, name = nullif($3,''), study_group = nullif($4,''), lang = $5, attempts = $6
			where chat_hash = $1 and expires_at > $7`, s.Hash("chat", chat), d.Step, d.Name, d.Group, d.Lang, d.Attempts, Now())
		return err
	})
}

func clearSignup(ctx context.Context, s Settings, chat string) {
	_ = db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `delete from wa_signups where chat_hash = $1`, s.Hash("chat", chat))
		return err
	})
}

var reSignupIntent = regexp.MustCompile(`(?i)тіркел|тiркел|тіркеу|тиркел|аккаунт\s*(аш|жаса)|регистр|зарегистр|создать\s+аккаунт|завести\s+аккаунт|sign\s*up|register|(create|open|make)\s+(an?\s+)?account`)

// SignupIntent: the student asks to register.
func SignupIntent(text string) bool { return reSignupIntent.MatchString(text) }

var (
	reName  = regexp.MustCompile(`^[\p{L}][\p{L} .'’\-]{1,59}$`)
	reGroup = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} ./\-]{1,39}$`)
)

// cleanName: the name the student typed, or "" when it is not a plain name (digits, links, @, a pasted secret).
func cleanName(text string) string {
	n := strings.Join(strings.Fields(Normalize(text)), " ")
	if utf8.RuneCountInString(n) < 2 || !reName.MatchString(n) || reservedWord(n) {
		return ""
	}
	return n
}

func reservedWord(t string) bool {
	return IsYes(t) || IsNo(t) || IsMenu(t) || IsStop(t) || IsHelp(t) || isCancel(t) || isSkip(t)
}

func isCancel(text string) bool {
	return anyOf(text, "болдырмау", "отмена", "отменить", "cancel", "бас тарту", "стоп", "stop", "тоқтат", "токтат")
}

func isSkip(text string) bool {
	return anyOf(text, "өткізу", "откізу", "өткізіп жіберу", "пропустить", "пропуск", "skip", "-", "жоқ", "жок", "нет", "no")
}

func cleanGroup(text string) string {
	g := strings.Join(strings.Fields(Normalize(text)), " ")
	if !reGroup.MatchString(g) || reservedWord(g) {
		return ""
	}
	return g
}

// handleSignup runs the sign-up dialog of a private chat that has no account. start: begin an offer even without the
// word «тіркелу» (the student asked for something that needs an account). ok=false: not a sign-up message.
func handleSignup(ctx context.Context, s Settings, in Incoming, chatHash, msg, lang string, start bool) ([]Reply, bool) {
	if in.Group || !strings.HasSuffix(in.Chat, privateSuffix) && !strings.HasSuffix(in.Chat, "@lid") {
		return nil, false // never in a group, never for anything that is not a person's chat
	}
	d, err := loadSignup(ctx, s, in.Chat)
	if err != nil {
		log.Printf("wabot: signup state: %v", err)
		return nil, false
	}
	if d == nil {
		if !start && !SignupIntent(msg) {
			return nil, false
		}
		if !strings.HasSuffix(in.Chat, privateSuffix) {
			// a WhatsApp privacy id (LID) without a phone number: the number cannot be bound or used for sign-in
			return text(signupNoNumber(lang)), true
		}
		if ok, _ := allow(ctx, "wa:signup:start:"+chatHash, 5, time.Hour); !ok {
			return text(tr(lang, "Тым көп әрекет. Бір сағаттан кейін қайталаңыз.", "Слишком много попыток. Повторите через час.", "Too many attempts. Try again in an hour.")), true
		}
		d = &signupDialog{Step: "ask_exists", Lang: lang}
		if err := startSignup(ctx, s, in.Chat, d); err != nil {
			log.Printf("wabot: signup start: %v", err)
			return nil, false
		}
		return text(signupOffer(lang)), true
	}
	lang = d.Lang
	if ok, _ := allow(ctx, "wa:signup:msg:"+chatHash, 40, time.Hour); !ok {
		return nil, true
	}
	if isCancel(msg) {
		clearSignup(ctx, s, in.Chat)
		return text(tr(lang, "Тіркелу тоқтатылды. Қайта бастау: «тіркелу».", "Регистрация отменена. Начать снова: «регистрация».", "Sign-up cancelled. Start again: «sign up».")), true
	}
	retry := func(prompt string) ([]Reply, bool) {
		d.Attempts++
		if d.Attempts >= 3 {
			clearSignup(ctx, s, in.Chat)
			return text(tr(lang, "Түсінбедім, тіркелуді тоқтаттым. Қайта бастау: «тіркелу».", "Не понял, остановил регистрацию. Начать снова: «регистрация».", "I did not understand, so I stopped the sign-up. Start again: «sign up».")), true
		}
		_ = saveSignup(ctx, s, in.Chat, d)
		return text(prompt), true
	}
	switch d.Step {
	case "ask_exists":
		if code, ok := NormalizeCode(msg); ok && code != "" {
			clearSignup(ctx, s, in.Chat) // a link code: the old flow
			return nil, false
		}
		switch c := Choice(msg, 2); {
		case c == 1 || IsYes(msg) || anyOf(msg, "бар", "есть", "имеется"):
			clearSignup(ctx, s, in.Chat)
			return text(tr(lang, "Жақсы, жаңа аккаунт ашпаймыз.\n\n", "Хорошо, новый аккаунт не открываем.\n\n", "Good, we will not open a new account.\n\n") + linkHelp(lang, s)), true
		case c == 2 || IsNo(msg):
			d.Step, d.Attempts = "name", 0
			_ = saveSignup(ctx, s, in.Chat, d)
			return text(tr(lang, "Атыңызды жазыңыз (міндетті), мысалы: Айгерім.\nПлатонус не басқа құпиясөзді жазбаңыз.", "Напишите ваше имя (обязательно), например: Айгерим.\nНе пишите пароли.", "Send your name (required), for example: Aigerim.\nDo not send any passwords.")), true
		}
		return retry(signupOffer(lang))
	case "name":
		name := cleanName(msg)
		if name == "" {
			return retry(tr(lang, "Атыңызды әріппен ғана жазыңыз (2–60 таңба), сан, сілтеме немесе құпиясөзсіз.", "Напишите имя только буквами (2–60 символов), без цифр, ссылок и паролей.", "Write your name with letters only (2–60 characters), no digits, links or passwords."))
		}
		d.Name, d.Step, d.Attempts = name, "group", 0
		_ = saveSignup(ctx, s, in.Chat, d)
		return text(tr(lang, "Тобыңызды жазыңыз, мысалы 06-057-25-02 (міндетті емес). Өткізу үшін: *өткізу*.", "Напишите вашу группу, например 06-057-25-02 (необязательно). Чтобы пропустить: *пропустить*.", "Send your study group, for example 06-057-25-02 (optional). To skip: *skip*.")), true
	case "group":
		if !isSkip(msg) {
			g := cleanGroup(msg)
			if g == "" {
				return retry(tr(lang, "Топ атауы дұрыс емес. Мысалы 06-057-25-02, не *өткізу*.", "Название группы не подходит. Например 06-057-25-02, либо *пропустить*.", "That is not a group name. For example 06-057-25-02, or *skip*."))
			}
			d.Group = g
		}
		d.Step, d.Attempts = "consent", 0
		_ = saveSignup(ctx, s, in.Chat, d)
		return text(signupConsent(lang, d.Name)), true
	case "consent":
		switch {
		case IsYes(msg):
			return finishSignup(ctx, s, in, chatHash, d)
		case IsNo(msg):
			clearSignup(ctx, s, in.Chat)
			return text(tr(lang, "Келіспедіңіз, аккаунт ашылмады. Жалпы сұрақтарға жауап бере беремін.", "Вы не согласились, аккаунт не открыт. На общие вопросы я отвечу по-прежнему.", "You did not agree, so no account was opened. I will still answer general questions.")), true
		}
		return retry(tr(lang, "Келісу үшін «иә» деп жазыңыз, бас тарту үшін «болдырмау».", "Чтобы согласиться, напишите «да», чтобы отказаться: «отмена».", "Write «yes» to agree or «cancel» to stop."))
	}
	clearSignup(ctx, s, in.Chat)
	return nil, false
}

func signupNoNumber(lang string) string {
	return tr(lang, "WhatsApp нөміріңізді анықтай алмадым, сондықтан осы чатта аккаунт аша алмаймын. SIVA сайтында тіркеліп, «WhatsApp қосу» кодын жіберіңіз: "+config.SiteURL(),
		"Не удалось определить ваш номер WhatsApp, поэтому открыть аккаунт в этом чате я не могу. Зарегистрируйтесь на сайте SIVA и отправьте код «Подключить WhatsApp»: "+config.SiteURL(),
		"I could not determine your WhatsApp number, so I cannot open an account in this chat. Register on the SIVA site and send the «Connect WhatsApp» code: "+config.SiteURL())
}

func signupOffer(lang string) string {
	return tr(lang, "Кесте, квиз, топ және басқа мүмкіндіктер үшін SIVA аккаунты керек. Сайтта SIVA аккаунтыңыз бар ма?\n1. Иә, бар\n2. Жоқ, осында тіркеліңіз\nБас тарту: *болдырмау*",
		"Для расписания, квизов, группы и других функций нужен аккаунт SIVA. У вас уже есть аккаунт на сайте?\n1. Да, есть\n2. Нет, зарегистрируйте здесь\nОтмена: *отмена*",
		"You need a SIVA account for the timetable, quizzes, your group and more. Do you already have an account on the site?\n1. Yes, I do\n2. No, register me here\nCancel: *cancel*")
}

func signupConsent(lang, name string) string {
	site := config.SiteURL()
	return tr(lang, fmt.Sprintf("%s, аккаунт ашудан бұрын қысқаша:\n• Сақталады: WhatsApp нөміріңіз (шифрланған), атыңыз, тобыңыз, SIVA-дағы әрекеттеріңіз.\n• Кім көреді: тек сіз және SIVA әкімшілері. Деректер сатылмайды.\n• Өшіру: SIVA → Баптаулар → Аккаунт → «Аккаунтты өшіру»; деректерді жүктеп алуға болады.\n• Құпиясөзді WhatsApp-қа ешқашан жазбаңыз.\nТолық саясат: %s/privacy\n\nКелісесіз бе? «иә» деп жазыңыз. Бас тарту: *болдырмау*", name, site),
		fmt.Sprintf("%s, перед открытием аккаунта коротко:\n• Хранится: ваш номер WhatsApp (в зашифрованном виде), имя, группа, ваши действия в SIVA.\n• Кто видит: только вы и администраторы SIVA. Данные не продаются.\n• Удаление: SIVA → Настройки → Аккаунт → «Удалить аккаунт»; данные можно скачать.\n• Никогда не пишите пароли в WhatsApp.\nПолная политика: %s/privacy\n\nСогласны? Напишите «да». Отмена: *отмена*", name, site),
		fmt.Sprintf("%s, before I open the account:\n• Stored: your WhatsApp number (encrypted), name, group and what you do in SIVA.\n• Who sees it: only you and SIVA admins. Data is never sold.\n• Deleting: SIVA → Settings → Account → «Delete account»; you can download your data.\n• Never type passwords in WhatsApp.\nFull policy: %s/privacy\n\nDo you agree? Write «yes». Cancel: *cancel*", name, site))
}

func finishSignup(ctx context.Context, s Settings, in Incoming, chatHash string, d *signupDialog) ([]Reply, bool) {
	lang := d.Lang
	if in.Group || !strings.HasSuffix(in.Chat, privateSuffix) {
		return nil, false
	}
	if ok, _ := allow(ctx, "wa:signup:create:"+chatHash, 3, 24*time.Hour); !ok {
		return text(tr(lang, "Тым көп әрекет. Ертең қайталаңыз немесе сайтта тіркеліңіз: "+config.SiteURL(), "Слишком много попыток. Повторите завтра или зарегистрируйтесь на сайте: "+config.SiteURL(), "Too many attempts. Try again tomorrow or register on the site: "+config.SiteURL())), true
	}
	if ok, _ := allow(ctx, "wa:signup:global", max(1, config.Int("WA_SIGNUP_DAILY", 200)), 24*time.Hour); !ok {
		return text(tr(lang, "Бүгін WhatsApp арқылы тіркелу лимиті бітті. Сайтта тіркеліңіз: "+config.SiteURL(), "Лимит регистраций через WhatsApp на сегодня исчерпан. Зарегистрируйтесь на сайте: "+config.SiteURL(), "Today's WhatsApp sign-up limit is used up. Register on the site: "+config.SiteURL())), true
	}
	_, followed, err := CreateSignupAccount(ctx, s, in.Chat, d)
	switch {
	case errors.Is(err, errSignupTaken):
		clearSignup(ctx, s, in.Chat)
		return text(tr(lang, "Бұл WhatsApp нөміріне аккаунт бұрыннан ашылған. Мәзір үшін «мәзір» деп жазыңыз.", "Для этого номера WhatsApp аккаунт уже открыт. Меню: «меню».", "An account already exists for this WhatsApp number. Send «menu».")), true
	case err != nil:
		log.Printf("wabot: signup create: %v", err)
		return text(tr(lang, "Қате шықты, кейінірек қайталаңыз.", "Ошибка, повторите позже.", "Something went wrong, try again later.")), true
	}
	out := tr(lang, fmt.Sprintf("Дайын, %s! SIVA аккаунтыңыз ашылды және осы WhatsApp-қа байланды.\n", d.Name),
		fmt.Sprintf("Готово, %s! Аккаунт SIVA открыт и привязан к этому WhatsApp.\n", d.Name),
		fmt.Sprintf("Done, %s! Your SIVA account is open and linked to this WhatsApp.\n", d.Name))
	switch {
	case followed:
		out += tr(lang, "Топ кестесі қосылды.\n", "Расписание группы подключено.\n", "Your group timetable is on.\n")
	case d.Group != "":
		out += tr(lang, "Топты табе алмадым: оны сайтта Кесте бөлімінде таңдай аласыз.\n", "Группу не нашёл: выберите её на сайте в разделе «Расписание».\n", "I could not find that group: pick it on the site under Timetable.\n")
	}
	out += tr(lang, "Қазір квиз, топ кестесі және сұрақ-жауап ашық. Бағалар үшін Platonus қосыңыз: «Platonus қосу» деп жазыңыз, бір реттік сілтеме беремін.\n\n",
		"Сейчас доступны квиз, расписание группы и вопросы-ответы. Для оценок подключите Platonus: напишите «подключить Platonus», я пришлю одноразовую ссылку.\n\n",
		"Quizzes, the group timetable and Q&A work now. For grades, connect Platonus: write «connect Platonus» and I will send a one-time link.\n\n")
	return text(out + menu(lang)), true
}

// CreateSignupAccount opens the account of the chat, consents it and binds the chat in one transaction. A chat that
// already has an account (also when two confirmations race) gives errSignupTaken and leaves nothing behind.
// followed: the typed group was found among the official timetable groups and is now followed.
func CreateSignupAccount(ctx context.Context, s Settings, chat string, d *signupDialog) (uid int64, followed bool, err error) {
	if !strings.HasSuffix(chat, privateSuffix) {
		return 0, false, errSignupTaken
	}
	lang := "kk"
	if d.Lang == "ru" || d.Lang == "en" {
		lang = "ru" // users.lang has Kazakh and Russian; English readers get the Russian fallback of the site
	}
	h := s.Hash("chat", chat)
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		var taken bool
		if err := tx.QueryRow(ctx, `select exists(select 1 from wa_links where chat_hash = $1)`, h).Scan(&taken); err != nil {
			return err
		}
		if taken {
			return errSignupTaken
		}
		if err := tx.QueryRow(ctx, `insert into users (name, lang, consent_at, wa_signup_at, last_seen_at)
			values ($1, $2, now(), now(), now()) returning id`, d.Name, lang).Scan(&uid); err != nil {
			return err
		}
		enc, err := s.Seal(uid, chat)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `insert into wa_links (user_id, chat_hash, chat_enc) values ($1, $2, $3)`, uid, h, enc); err != nil {
			return err
		}
		if d.Group != "" {
			t, err := tx.Exec(ctx, `insert into katu_tt_follow (user_id, group_id)
				select $1, g.group_id from katu_tt_groups g where lower(g.code) = lower($2) and not g.stale limit 1
				on conflict (user_id) do nothing`, uid, d.Group)
			if err != nil {
				return err
			}
			followed = t.RowsAffected() == 1
		}
		if _, err := tx.Exec(ctx, `insert into audit_log (actor_id, action, target_id, reason, meta)
			values ($1, 'wa_signup', $1, null, '{}')`, uid); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `delete from wa_signups where chat_hash = $1`, h)
		return err
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return 0, false, errSignupTaken // a parallel confirmation won; this transaction left nothing
	}
	if err != nil {
		return 0, false, err
	}
	return uid, followed, nil
}

// handleSignupFlow: the deterministic account steps that run before the AI agent: the sign-up dialog of an unlinked
// chat, and «Platonus қосу» of a linked one.
func handleSignupFlow(ctx context.Context, s Settings, in Incoming, uid int64, chatHash, msg, lang string) ([]Reply, bool) {
	if in.Group {
		return nil, false
	}
	accountQ := msg
	if addressed, ok := Trigger(msg); ok {
		accountQ = addressed
	}
	if uid == 0 {
		return handleSignup(ctx, s, in, chatHash, accountQ, lang, false)
	}
	if PlatonusConnectIntent(accountQ) {
		return platonusLinkReply(ctx, s, in, uid, chatHash, lang)
	}
	return nil, false
}

var (
	rePlatonusWord = regexp.MustCompile(`(?i)platonus|платонус|платонас`)
	rePlatonusVerb = regexp.MustCompile(`(?i)қос|косу|байланыс|кіру|кир|подключ|привяз|войти|вход|ссылк|сілтеме|connect|link|sign\s*in|log\s*in`)
)

// PlatonusConnectIntent: «Platonus қосу», «подключить платонус», «connect Platonus».
func PlatonusConnectIntent(text string) bool {
	return len([]rune(text)) <= 120 && rePlatonusWord.MatchString(text) && rePlatonusVerb.MatchString(text)
}

// platonusConnectOn: the site can take a Platonus connection now (the switches and the key, Certs.Ready); while it
// cannot, the bot neither hands out a connect link nor suggests one.
func platonusConnectOn() bool { return Certs != nil && Certs.Ready() }

func platonusLinkReply(ctx context.Context, s Settings, in Incoming, uid int64, chatHash, lang string) ([]Reply, bool) {
	u, blocked, err := loadUser(ctx, uid)
	if err != nil || u == nil || blocked {
		return nil, false
	}
	if sess, _ := loadSession(ctx, s, in.Chat, uid); sess != nil {
		return nil, false // a certificate dialog is open: it keeps the floor
	}
	lang = DetectLang(in.Text, u.Lang)
	if !platonusConnectOn() {
		return text(tr(lang, "Platonus-ты қосу уақытша қолжетімсіз. Кейінірек қайталаңыз.",
			"Подключение Platonus временно недоступно. Повторите позже.",
			"Connecting Platonus is temporarily unavailable. Try again later.")), true
	}
	if ok, _ := allow(ctx, "wa:weblink:"+chatHash, 3, WebLinkTTL); !ok {
		return text(tr(lang, "Сілтеме жақында жіберілді. 10 минуттан кейін қайталаңыз.", "Ссылка уже отправлялась. Повторите через 10 минут.", "A link was just sent. Try again in 10 minutes.")), true
	}
	tok, _, err := IssueWebLink(ctx, s, uid, in.Chat)
	if err != nil {
		log.Printf("wabot: web link: %v", err)
		return text(tr(lang, "Қате шықты, кейінірек қайталаңыз.", "Ошибка, повторите позже.", "Something went wrong, try again later.")), true
	}
	url := config.SiteURL() + "/wa-link#t=" + tok
	return text(tr(lang, "Platonus-ты қосу үшін бір реттік сілтеме (10 минут жарамды, бір рет ашылады, тек осы аккаунтқа):\n"+url+"\nСілтемені ашқанда осы чатқа растау коды келеді: оны тек өзіңіз ашқан бетке енгізіңіз. Сілтемені ешкімге жібермеңіз. Platonus логині мен құпиясөзін WhatsApp-қа жазбаңыз: оларды тек сайт бетінде енгізесіз.",
		"Одноразовая ссылка для подключения Platonus (действует 10 минут, открывается один раз, только для этого аккаунта):\n"+url+"\nПри открытии сюда придёт код подтверждения: вводите его только на странице, которую открыли сами. Не пересылайте ссылку. Логин и пароль Platonus не пишите в WhatsApp: их вводят только на странице сайта.",
		"One-time link to connect Platonus (valid for 10 minutes, opens once, only for this account):\n"+url+"\nWhen you open it, a confirmation code arrives in this chat: enter it only on the page you opened yourself. Do not forward the link. Never type your Platonus login or password in WhatsApp: you enter them only on the site page.")), true
}
