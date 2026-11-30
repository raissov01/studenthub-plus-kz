package wabot

// «Справка» in the private chat: the web form as a dialog. The student picks a service from the numbered list,
// types where the document goes and the place (CATO search), picks the languages, reads the application text and
// confirms with an explicit «иә» — that word replaces the web checkbox «Өтініш мәтінімен таныстым және толық
// келісемін», so Agree (Platonus `agreement`) is sent only after it. A tier-2 service asks a second «иә»
// (ConfirmImportant); a tier-3 service is never submitted: the bot gives the Platonus link. The submit itself is the
// web form's handler (live.WASubmitCertificate through CertAPI), so its gate, limits and locks apply unchanged.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
)

// CertService is one service as the bot lists it.
type CertService struct {
	ID         int       // 0 = «справка по месту требования» (the institute picks 72-78)
	Tier       int       // 1, 2; Denied services are tier 3
	Name       [3]string // kk, ru, en
	NeedRegion bool      // the form has the organisation + place block
	Online     bool      // SIVA can submit it
	Denied     bool      // tier 3: only in Platonus / ЦОО
}

// Region is one CATO place of the search.
type Region struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	NameRu string `json:"nameRu,omitempty"`
	NameKz string `json:"nameKz,omitempty"`
}

// CertRequest is what the web form posts (live.WACert).
type CertRequest struct {
	ServiceID                        int
	Languages                        []int
	Region                           Region
	OrgName                          string
	Confirm, ConfirmImportant, Agree bool
}

// SubmitResult is the web form's answer, read.
type SubmitResult struct {
	Status       int
	AppID        int
	TrackingRef  string
	State        string // ready | pending | unknown | failed
	Downloadable bool
	Message      string // the error text for the student (with Platonus' own words when it gave them)
}

// CertAPI is the certificate flow of the web (server glue: internal/platonus/live), replaced by tests.
type CertAPI interface {
	Ready() bool
	LinkState(ctx context.Context, userID int64) (string, error)
	Services() []CertService
	PlatonusURL() string
	Regions(ctx context.Context, u *auth.User, q, lang string) ([]Region, error)
	Submit(ctx context.Context, u *auth.User, r CertRequest, idem, lang string) SubmitResult
	PDF(ctx context.Context, u *auth.User, appID int, langCode, trackingRef string) (data []byte, generation string, status int)
}

// Certs is set by server glue; nil = «справка» unavailable.
var Certs CertAPI

// Platonus document languages (ssc.LangRU / LangKZ / LangEN) in the bot's picker order: 1 kz, 2 ru, 3 en.
var langPick = []struct {
	id   int
	code string
	name [3]string
}{{2, "kz", [3]string{"қазақша", "казахский", "Kazakh"}}, {1, "ru", [3]string{"орысша", "русский", "Russian"}}, {3, "en", [3]string{"ағылшынша", "английский", "English"}}}

func langCode(id int) string {
	for _, l := range langPick {
		if l.id == id {
			return l.code
		}
	}
	return ""
}

// Session is a private chat's dialog state (wa_sessions.state).
type Session struct {
	GradeDay     string   `json:"gradeDay,omitempty"`
	GradeOffset  int      `json:"gradeOffset,omitempty"`
	GradeSubject string   `json:"gradeSubject,omitempty"`
	GradeChoices []string `json:"gradeChoices,omitempty"`
	GradeKinds   []string `json:"gradeKinds,omitempty"`
	GradeWeek    string   `json:"gradeWeek,omitempty"`
	Flow         string   `json:"flow"`
	Step         string   `json:"step"` // pick | org | region | regionPick | langs | confirm | confirm2
	Options      []int    `json:"options,omitempty"`
	ServiceID    int      `json:"serviceId"`
	Tier         int      `json:"tier"`
	NeedRegion   bool     `json:"needRegion"`
	Org          string   `json:"org,omitempty"`
	Regions      []Region `json:"regions,omitempty"`
	Region       *Region  `json:"region,omitempty"`
	Langs        []int    `json:"langs,omitempty"`
	Idem         string   `json:"idem,omitempty"`
}

func li(lang string) int {
	switch lang {
	case "ru":
		return 1
	case "en":
		return 2
	}
	return 0
}

func tr(lang, kk, ru, en string) string { return [3]string{kk, ru, en}[li(lang)] }

func certIntro(lang string) string {
	return tr(lang, "SIVA ресми емес; өтінім сіздің Platonus аккаунтыңыздан ҚАТУ-ға жіберіледі.",
		"SIVA неофициальна; заявка уходит в КАТУ из вашего аккаунта Platonus.",
		"SIVA is unofficial; the application goes to KATU from your Platonus account.")
}

// startCert lists the services (or explains why it cannot).
func startCert(ctx context.Context, u *auth.User, lang string) ([]Reply, *Session) {
	return startCertFocused(ctx, u, lang, nil)
}
func contractQuestion(q string) bool {
	q = commandLetters.Replace(strings.ToLower(q))
	return strings.Contains(q, "договор") || strings.Contains(q, "келисимшарт") || strings.Contains(q, "келисим шарт") || strings.Contains(q, "контракт")
}
func contractRequest(q string) bool {
	if !contractQuestion(q) {
		return false
	}
	q = commandLetters.Replace(strings.ToLower(q))
	for _, word := range []string{"акша", "толей", "толеу", "оплат", "платить", "стоимост", "канша тура"} {
		if strings.Contains(q, word) {
			return false
		}
	}
	return true
}
func startCertForQuestion(ctx context.Context, u *auth.User, lang, q string) ([]Reply, *Session) {
	if !contractQuestion(q) {
		return startCert(ctx, u, lang)
	}
	lower := commandLetters.Replace(strings.ToLower(q))
	education := strings.Contains(lower, "услуг") || strings.Contains(lower, "билим беру") || strings.Contains(lower, "образоват")
	return startCertFocused(ctx, u, lang, func(s CertService) bool {
		names := commandLetters.Replace(strings.ToLower(strings.Join(s.Name[:], " ")))
		if education {
			return strings.Contains(names, "образовательн") || strings.Contains(names, "билим беру кызмет") || strings.Contains(names, "education services")
		}
		return contractQuestion(names)
	})
}
func startCertFocused(ctx context.Context, u *auth.User, lang string, keep func(CertService) bool) ([]Reply, *Session) {
	api := Certs
	if api == nil || !api.Ready() {
		return text(tr(lang, "Справка қазір қолжетімсіз.", "Справки сейчас недоступны.", "Certificates are not available right now.")), nil
	}
	switch st, err := api.LinkState(ctx, u.ID); {
	case err != nil:
		log.Printf("wabot: link state: %v", err)
		return text(tr(lang, "Қате шықты, кейінірек қайталаңыз.", "Ошибка, повторите позже.", "Something went wrong, try again later.")), nil
	case st == "none":
		return text(tr(lang, "Алдымен SIVA-да Platonus-ты қосыңыз: Баптаулар → Platonus. Құпиясөзді WhatsApp-қа ешқашан жібермеңіз.",
			"Сначала подключите Platonus в SIVA: Настройки → Platonus. Никогда не отправляйте пароль в WhatsApp.",
			"First connect Platonus in SIVA: Settings → Platonus. Never send your password over WhatsApp.") + "\n" + config.SiteURL()), nil
	}
	var b strings.Builder
	b.WriteString(tr(lang, "*Справка / өтініш*\nНөмірін жазыңыз:\n", "*Справка / заявление*\nНапишите номер:\n", "*Certificate / application*\nSend the number:\n"))
	s := &Session{Flow: "cert", Step: "pick"}
	n := 0
	offline := 0
	for _, svc := range api.Services() {
		if keep != nil && !keep(svc) {
			continue
		}
		switch {
		case svc.Denied:
		case svc.Online:
		default:
			offline++
			continue
		}
		n++
		s.Options = append(s.Options, svc.ID)
		tag := ""
		switch {
		case svc.Denied:
			tag = tr(lang, " (тек Platonus-та)", " (только в Platonus)", " (Platonus only)")
		case svc.Tier >= 2:
			tag = tr(lang, " (маңызды өтініш)", " (важное заявление)", " (important)")
		}
		fmt.Fprintf(&b, "%d. %s%s\n", n, svc.Name[li(lang)], tag)
	}
	if offline > 0 {
		b.WriteString(tr(lang, "\nБасқа қызметтер (транскрипт, ГЦВП, келісімшарт…) әзірге Platonus-та немесе ЦОО-да: ",
			"\nДругие услуги (транскрипт, ГЦВП, договоры…) пока в Platonus или ЦОО: ",
			"\nOther services (transcript, ГЦВП, contracts…) are in Platonus or the service centre for now: ") + api.PlatonusURL() + "\n")
	}
	b.WriteString(tr(lang, "\nБас тарту: *жоқ*", "\nОтмена: *нет*", "\nCancel: *no*"))
	if n == 0 {
		return text(tr(lang, "SIVA арқылы берілетін қызмет қазір жоқ: ", "Сейчас нет услуг, которые можно подать через SIVA: ", "No service can be filed through SIVA right now: ") + api.PlatonusURL()), nil
	}
	return text(b.String()), s
}

func service(api CertAPI, id int) (CertService, bool) {
	for _, s := range api.Services() {
		if s.ID == id {
			return s, true
		}
	}
	return CertService{}, false
}

// stepCert advances the dialog with the student's message. Nothing is submitted outside the confirm steps, and
// there only after IsYes.
func stepCert(ctx context.Context, u *auth.User, lang string, s *Session, msg string, chatHash []byte) ([]Reply, *Session) {
	api := Certs
	if api == nil || !api.Ready() {
		return text(tr(lang, "Справка қазір қолжетімсіз.", "Справки сейчас недоступны.", "Certificates are not available right now.")), nil
	}
	if IsNo(msg) {
		return text(tr(lang, "Тоқтатылды. Мәзір: *мәзір*", "Отменено. Меню: *меню*", "Cancelled. Menu: *menu*")), nil
	}
	if Injection(msg) {
		return text(refusal(lang)), s // not taken as an organisation or a place either
	}
	if HasControl(msg) {
		return text(tr(lang, "Қайталап жазыңыз.", "Напишите ещё раз.", "Please type it again.")), s
	}
	if s.Tier >= 3 {
		return text(tr(lang, "Бұл өтінішті тек Platonus-та немесе ЦОО-да тапсырыңыз: ", "Это заявление подаётся только в Platonus или в ЦОО: ", "File this one only in Platonus or at the service centre: ") + api.PlatonusURL()), nil
	}
	switch s.Step {
	case "pick":
		i := Choice(msg, len(s.Options))
		if i == 0 {
			return text(tr(lang, "Тізімнен нөмір жазыңыз (не *жоқ*).", "Напишите номер из списка (или *нет*).", "Send a number from the list (or *no*).")), s
		}
		svc, ok := service(api, s.Options[i-1])
		if !ok {
			return text(tr(lang, "Мұндай қызмет жоқ.", "Такой услуги нет.", "No such service.")), nil
		}
		if svc.Denied || svc.Tier >= 3 {
			// tier 3: never created or submitted through SIVA
			return text(tr(lang, "Бұл өтінішті тек Platonus-та немесе ЦОО-да тапсырыңыз: ", "Это заявление подаётся только в Platonus или в ЦОО: ", "File this one only in Platonus or at the service centre: ") + api.PlatonusURL()), nil
		}
		if !svc.Online {
			return text(tr(lang, "Бұл қызметке SIVA-дан онлайн өтінім әзірге жоқ: ", "Онлайн-заявки на эту услугу через SIVA пока нет: ", "SIVA cannot file this service online yet: ") + api.PlatonusURL()), nil
		}
		s.ServiceID, s.Tier, s.NeedRegion = svc.ID, svc.Tier, svc.NeedRegion
		if s.NeedRegion {
			s.Step = "org"
			return text(tr(lang, "Анықтама қайда беріледі? Ұйым атауын жазыңыз (мысалы: «Kaspi Bank»).",
				"Куда предоставляется справка? Напишите название организации (например: «Kaspi Bank»).",
				"Where is the certificate for? Send the organisation's name (e.g. «Kaspi Bank»).")), s
		}
		s.Step = "langs"
		return text(langQuestion(lang)), s
	case "org":
		org := strings.Join(strings.Fields(msg), " ")
		if n := utf8.RuneCountInString(org); n < 2 || n > 200 || IsYes(org) || strings.IndexFunc(org, unicode.IsLetter) < 0 {
			return text(tr(lang, "Ұйым атауы 2–200 таңба болсын.", "Название: 2–200 символов.", "The name should be 2–200 characters.")), s
		}
		s.Org = org
		s.Step = "region"
		return text(tr(lang, "Ұйым қай қалада / елді мекенде? Атауын жазыңыз (мысалы: Астана).",
			"В каком городе / населённом пункте организация? Напишите название (например: Астана).",
			"Which city or town is it in? Send the name (e.g. Astana).")), s
	case "region":
		q := strings.Join(strings.Fields(msg), " ")
		if n := utf8.RuneCountInString(q); n < 2 || n > 60 {
			return text(tr(lang, "Елді мекен атауының кемінде 2 әрпін жазыңыз.", "Введите хотя бы 2 буквы названия.", "Send at least 2 letters of the name.")), s
		}
		list, err := api.Regions(ctx, u, q, lang)
		if err != nil {
			return text(tr(lang, "Іздеу істемеді: Platonus жауап бермеді не сессия ескірді. Кейінірек қайталаңыз.",
				"Поиск не сработал: Platonus не ответил или сессия устарела. Повторите позже.",
				"The search failed: Platonus did not answer or the session expired. Try again later.")), s
		}
		if len(list) == 0 {
			return text(tr(lang, "Табылмады. Басқаша жазып көріңіз.", "Не найдено. Попробуйте написать иначе.", "Nothing found. Try another spelling.")), s
		}
		if len(list) > 8 {
			list = list[:8]
		}
		s.Regions = list
		s.Step = "regionPick"
		var b strings.Builder
		b.WriteString(tr(lang, "Нөмірін жазыңыз:\n", "Напишите номер:\n", "Send the number:\n"))
		for i, r := range list {
			fmt.Fprintf(&b, "%d. %s\n", i+1, regionName(r, lang))
		}
		return text(strings.TrimSpace(b.String())), s
	case "regionPick":
		i := Choice(msg, len(s.Regions))
		if i == 0 {
			return text(tr(lang, "Тізімнен нөмір жазыңыз.", "Напишите номер из списка.", "Send a number from the list.")), s
		}
		r := s.Regions[i-1]
		s.Region, s.Regions = &r, nil
		s.Step = "langs"
		return text(langQuestion(lang)), s
	case "langs":
		picks := Choices(msg, len(langPick))
		if len(picks) == 0 {
			return text(langQuestion(lang)), s
		}
		s.Langs = nil
		for _, p := range picks {
			s.Langs = append(s.Langs, langPick[p-1].id)
		}
		s.Step = "confirm"
		return text(applicationText(api, lang, s)), s
	case "confirm":
		if !IsYes(msg) {
			return text(tr(lang, "Жіберу үшін *иә* деп жазыңыз, бас тарту үшін *жоқ*.", "Чтобы отправить, напишите *да*, для отмены — *нет*.", "Send *yes* to submit or *no* to cancel.")), s
		}
		if s.Tier >= 2 {
			s.Step = "confirm2"
			return text(tr(lang, "Бұл өтініш оқу жоспарыңызды не деректеріңізді өзгертеді. Өзіңіз беретініңізді растау үшін тағы бір рет *иә* деп жазыңыз.",
				"Это заявление меняет ваш учебный план или данные. Чтобы подтвердить, что подаёте его сами, ещё раз напишите *да*.",
				"This application changes your study plan or data. Send *yes* once more to confirm you file it yourself.")), s
		}
		return submit(ctx, u, lang, s, false, chatHash)
	case "confirm2":
		if !IsYes(msg) {
			return text(tr(lang, "Жіберу үшін тағы бір рет *иә*, бас тарту үшін *жоқ*.", "Ещё раз *да*, чтобы отправить, или *нет*.", "Send *yes* again to submit, or *no*.")), s
		}
		return submit(ctx, u, lang, s, true, chatHash)
	}
	return text(tr(lang, "Тоқтатылды.", "Отменено.", "Cancelled.")), nil
}

func regionName(r Region, lang string) string {
	switch {
	case lang == "kk" && r.NameKz != "":
		return r.NameKz
	case lang != "kk" && r.NameRu != "":
		return r.NameRu
	}
	return r.Name
}

func langQuestion(lang string) string {
	return tr(lang, "Қай тілде? Нөмірін жазыңыз (бірнешеуі болса: 1, 2):\n1. қазақша\n2. орысша\n3. ағылшынша",
		"На каком языке? Напишите номер (несколько: 1, 2):\n1. казахский\n2. русский\n3. английский",
		"Which language? Send the number (several: 1, 2):\n1. Kazakh\n2. Russian\n3. English")
}

// applicationText is the summary the student agrees to: the web «Тексеріңіз» card plus the agreement sentence.
func applicationText(api CertAPI, lang string, s *Session) string {
	svc, _ := service(api, s.ServiceID)
	var langs []string
	for _, id := range s.Langs {
		for _, l := range langPick {
			if l.id == id {
				langs = append(langs, l.name[li(lang)])
			}
		}
	}
	var b strings.Builder
	b.WriteString(tr(lang, "*Өтініш мәтінін тексеріңіз*\n", "*Проверьте текст заявления*\n", "*Check the application*\n"))
	fmt.Fprintf(&b, "%s: %s\n", tr(lang, "Өтініш", "Заявление", "Application"), svc.Name[li(lang)])
	if s.NeedRegion {
		fmt.Fprintf(&b, "%s: %s\n", tr(lang, "Қайда беріледі", "Куда предоставляется", "For"), s.Org)
		if s.Region != nil {
			fmt.Fprintf(&b, "%s: %s\n", tr(lang, "Аймақ", "Регион", "Place"), regionName(*s.Region, lang))
		}
	}
	fmt.Fprintf(&b, "%s: %s\n\n", tr(lang, "Тілдері", "Языки", "Languages"), strings.Join(langs, ", "))
	b.WriteString(certIntro(lang) + " " + tr(lang, "Тәулігіне ең көбі 3 анықтама.", "Не больше 3 справок в сутки.", "At most 3 certificates a day.") + "\n\n")
	b.WriteString(tr(lang, "«Өтініш мәтінімен таныстым және толық келісемін» — растау үшін *иә* деп жазыңыз. Бас тарту: *жоқ*.",
		"«Ознакомлен(а) с текстом заявления и полностью согласен(на) с ним» — чтобы подтвердить, напишите *да*. Отмена: *нет*.",
		"«I have read the application text and fully agree with it» — send *yes* to confirm. Cancel: *no*."))
	return b.String()
}

func newIdem() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return "wa-" + hex.EncodeToString(b)
}

// submit is reached only from the confirm steps after IsYes; important is the second confirmation of tier 2.
func submit(ctx context.Context, u *auth.User, lang string, s *Session, important bool, chatHash []byte) ([]Reply, *Session) {
	api := Certs
	if svc, ok := service(api, s.ServiceID); !ok || svc.Denied || svc.Tier >= 3 || !svc.Online || svc.Tier != s.Tier || (s.Tier >= 2 && !important) {
		// the session must still describe an online tier-1/2 service with the confirmations it needs
		return text(tr(lang, "Бұл өтінішті SIVA арқылы жіберу мүмкін емес: ", "Это заявление нельзя отправить через SIVA: ", "This application cannot be sent through SIVA: ") + api.PlatonusURL()), nil
	}
	if s.Idem == "" {
		s.Idem = newIdem()
	}
	req := CertRequest{ServiceID: s.ServiceID, Languages: s.Langs, OrgName: s.Org, Confirm: true, ConfirmImportant: important && s.Tier >= 2, Agree: true}
	if s.Region != nil {
		req.Region = *s.Region
	}
	res := api.Submit(ctx, u, req, s.Idem, lang)
	if len(chatHash) > 0 && !certificateChatLinked(ctx, u.ID, chatHash) {
		return nil, nil
	}
	switch {
	case res.Status == 201 || res.Status == 202:
	case res.Status == 429:
		return text(tr(lang, "Бір тәулікте ең көбі 3 анықтама сұрауға болады.", "Не больше 3 справок в сутки.", "At most 3 certificates a day.")), nil
	default:
		msg := res.Message
		if msg == "" {
			msg = tr(lang, "Өтініш жіберілмеді. Кейінірек қайталаңыз.", "Заявка не отправлена. Повторите позже.", "The application was not sent. Try again later.")
		}
		return text(msg), nil
	}
	if res.AppID <= 0 {
		return text(tr(lang, "Сервер өтінімді қабылдағанын растамады. SIVA-да «Справка» бөлімін тексеріңіз.",
			"Сервер не подтвердил приём заявки. Проверьте раздел «Справка» в SIVA.",
			"The server did not confirm the application. Check «Certificates» in SIVA.")), nil
	}
	langs := make([]string, 0, len(s.Langs))
	for _, l := range s.Langs {
		langs = append(langs, langCode(l))
	}
	svc, _ := service(api, s.ServiceID)
	queued := false
	readyPDF := res.State == "ready" && res.Downloadable
	if svc.ID == 0 || svc.NeedRegion || readyPDF {
		due := Now()
		if !readyPDF {
			due = due.Add(time.Minute)
		}
		var err error
		queued, err = addPending(ctx, u.ID, res.AppID, strings.Join(langs, ","), res.TrackingRef, chatHash, due)
		if err != nil {
			log.Printf("wabot: pending: %v", err)
		}
	}

	if res.State == "unknown" {
		return text(tr(lang, fmt.Sprintf("№%d өтінішінің жіберілгені әзірге расталған жоқ. Күйін SIVA-дағы «Справка» бөлімінен тексеріңіз.", res.AppID),
			fmt.Sprintf("Отправка заявки №%d пока не подтверждена. Проверьте статус в разделе «Справка» в SIVA.", res.AppID),
			fmt.Sprintf("Submission of application #%d is awaiting confirmation. Check its status under «Certificates» in SIVA.", res.AppID))), nil
	}
	if queued && readyPDF {
		return text(tr(lang, fmt.Sprintf("№%d өтінім қабылданды. PDF-ті тексеріп, осы чатқа жібереміз.", res.AppID),
			fmt.Sprintf("Заявка №%d принята. Проверим PDF и отправим его в этот чат.", res.AppID),
			fmt.Sprintf("Application #%d was accepted. We’ll check the PDF and send it here.", res.AppID))), nil
	}
	if queued {
		return text(tr(lang, fmt.Sprintf("Өтінім жіберілді (№%d). ҚАТУ әдетте 2 минутта береді: PDF дайын болғанда осында келеді.", res.AppID),
			fmt.Sprintf("Заявка отправлена (№%d). КАТУ обычно выдаёт за 2 минуты: PDF придёт сюда, когда будет готов.", res.AppID),
			fmt.Sprintf("Sent (#%d). KATU usually issues it in 2 minutes. The PDF will come here when ready.", res.AppID))), nil
	}
	return text(tr(lang, fmt.Sprintf("Өтінім жіберілді (№%d). Күйін SIVA-дағы «Справка» бөлімінен көріңіз.", res.AppID),
		fmt.Sprintf("Заявка отправлена (№%d). Статус — в разделе «Справка» в SIVA.", res.AppID),
		fmt.Sprintf("Sent (#%d). See its status under «Certificates» in SIVA.", res.AppID))), nil
}

type certificatePDFs struct {
	docs         []Reply
	generation   string
	wait         bool
	wrongAccount bool
}

// pdfs returns documents only when every download used the same verified link.
func pdfs(ctx context.Context, u *auth.User, appID int, langs []string, trackingRef string) certificatePDFs {
	if !reCertificateTrackingRef.MatchString(trackingRef) {
		return certificatePDFs{wrongAccount: true}
	}
	if len(langs) == 0 {
		langs = []string{""}
	}
	var out certificatePDFs
	for _, l := range langs {
		data, generation, status := Certs.PDF(ctx, u, appID, l, trackingRef)
		if status == http.StatusGone {
			return certificatePDFs{wrongAccount: true}
		}
		if generation != "" {
			if out.generation != "" && generation != out.generation {
				return certificatePDFs{wait: true}
			}
			out.generation = generation
		}
		switch {
		case status == http.StatusOK && len(data) > 0 && generation != "":
			out.docs = append(out.docs, Reply{Document: &Document{FileName: fmt.Sprintf("spravka-%d-%s.pdf", appID, l),
				Mime: "application/pdf", Data: data}})
		case status != http.StatusBadRequest:
			return certificatePDFs{generation: out.generation, wait: true}
		}
	}
	return out
}

// readSubmit turns the web handler's response into a SubmitResult (used by server glue).
func ReadSubmit(status int, body []byte) SubmitResult {
	res := SubmitResult{Status: status}
	var v struct {
		State       string `json:"state"`
		AppID       int    `json:"applicationId"`
		TrackingRef string `json:"trackingRef"`
		Application *struct {
			ID           int    `json:"id"`
			State        string `json:"state"`
			Downloadable bool   `json:"downloadable"`
		} `json:"application"`
		Error *struct {
			Message         string `json:"message"`
			PlatonusMessage string `json:"platonusMessage"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &v) != nil {
		return res
	}
	res.State, res.AppID, res.TrackingRef = v.State, v.AppID, v.TrackingRef
	if v.Application != nil {
		res.AppID, res.Downloadable = v.Application.ID, v.Application.Downloadable
		if v.Application.State != "" {
			res.State = v.Application.State
		}
	}
	if v.Error != nil {
		res.Message = v.Error.Message
		if v.Error.PlatonusMessage != "" {
			res.Message += " Platonus: «" + clipRunes(v.Error.PlatonusMessage, 300) + "»"
		}
	}
	return res
}
