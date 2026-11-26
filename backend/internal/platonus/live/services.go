package live

// The student service centre (ЦОО) services SIVA shows, as an explicit list (docs/PLATONUS_SERVICES.md). Nothing
// outside Services is ever listed, created or downloaded; Denied ids are refused with 403 even if a client asks.
//
// Tiers (owner decision 2026-11-25):
//   - 1: documents and ordinary applications (certificates, transcripts, copies, contract copies, …): one «Растау»;
//   - 2: applications that change the study plan or personal data: a second confirmation (confirmImportant) and the
//     AI chat never drafts them;
//   - 3 (Denied): not available in SIVA at all (withdrawal, обходной лист, admission): «Platonus-та немесе ЦОО-да».
//
// Online is true only for a service whose form was verified against a real application (72-78 so far, 2026-11-25).
// Every other service is listed with its status tracking, but its online form waits for the recon
// (cmd/platonus-recon): until then the UI says «Platonus-та немесе ЦОО-да тапсырыңыз» and POST refuses it with
// 409 service_offline.

import "github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/ssc"

// L is a text in the three interface languages.
type L struct {
	KK string `json:"kk"`
	RU string `json:"ru"`
	EN string `json:"en"`
}

// FieldKind is one kind of form field a service's application needs.
type FieldKind string

const (
	FieldLanguages FieldKind = "languages" // selectedLanguagesIssuedDocument
	FieldRegion    FieldKind = "region"    // documentForRegionCato* + org type/name («по месту требования»)
	FieldReason    FieldKind = "reason"    // applicationSubmitReason (+RU/KZ/EN)
)

// Service is one ЦОО service as SIVA offers it.
type Service struct {
	ID       int         `json:"id"`
	Group    string      `json:"group"` // general | social | military | study | contracts | applications
	Tier     int         `json:"tier"`
	Name     L           `json:"name"`
	Purpose  L           `json:"purpose"`
	Online   bool        `json:"online"`   // the form is verified: SIVA can submit it
	Delivery string      `json:"delivery"` // "pdf" (issued online, downloadable) | "office" (collect at ЦОО) | "unknown"
	Days     int         `json:"days"`     // typical days until ready; 0 = minutes (automatic) or unknown
	Fields   []FieldKind `json:"fields"`
	Verified bool        `json:"verified"` // the config above was read from a real application
	// Family: services shown as one item (72-78: one per institute, the institute picks the id)
	Family string `json:"family,omitempty"`
	// NeedsDocs: Platonus wants scanned documents with the application (studentSubmissionDocuments required +
	// documentScanCopy); the student upload endpoint is not clear, so such a service stays offline («құжатпен ЦОО-ға»)
	NeedsDocs bool `json:"needsDocs,omitempty"`
	// Closed: Platonus refused a draft outside its filing period (recon 2026-11-26); shown as «Қазір өтінім қабылданбайды»
	Closed string `json:"closed,omitempty"`
}

// recon 2026-11-26 (cmd/platonus-recon, docs/PLATONUS_SERVICES.md): per service whether the form shows the region /
// organisation block (showDocumentForRegion), the submit reason (displayApplicationSubmitReason), the ready-document
// delivery (allowGetReadyDocOnline + templates -> pdf, else office), termOfServiceInDays, required scans, or the
// refusal of an out-of-period draft.
type reconRow struct {
	region, reason, pdf, docs bool
	days                      int
	closed                    string
}

var recon = map[int]reconRow{
	10: {region: true, reason: true, pdf: true, docs: true, days: 3},
	12: {region: true, reason: true, pdf: true, docs: true, days: 3},
	13: {region: true, reason: true, pdf: true, docs: true, days: 3},
	9:  {region: true, reason: true, pdf: true, docs: true, days: 3},
	53: {region: true, reason: true, pdf: true, docs: true},
	3:  {region: true, reason: true, pdf: true, docs: true, days: 3},
	55: {region: true, reason: true, pdf: true, docs: true},
	6:  {region: true, reason: true, pdf: true, docs: true, days: 3},
	5:  {region: true, reason: true, pdf: true, docs: true, days: 3},
	54: {region: true, reason: true, pdf: true, docs: true},
	7:  {region: true, reason: true, pdf: true, docs: true, days: 3},
	25: {region: true, reason: true, pdf: true, docs: true, days: 3},
	1:  {region: true, reason: true, days: 1},
	81: {region: true, reason: true, days: 1},
	14: {region: true, reason: true, pdf: true, days: 3},
	36: {pdf: true}, 69: {pdf: true}, 67: {pdf: true}, 42: {pdf: true}, 70: {pdf: true}, 68: {pdf: true},
	82: {pdf: true}, 56: {pdf: true}, 33: {pdf: true}, 66: {pdf: true}, 71: {pdf: true}, 57: {pdf: true},
	62: {pdf: true}, 64: {pdf: true}, 63: {pdf: true},
	-10: {closed: "Период подачи на услугу с 11.01.2023 по 31.01.2023"},
	44:  {region: true, reason: true, pdf: true},
	23:  {region: true, reason: true, pdf: true, days: 3},
	-1:  {closed: "Период подачи на услугу с 13.04.2026 по 19.06.2026"},
	29:  {pdf: true},
	49:  {region: true, reason: true, pdf: true},
	2:   {reason: true, days: 1},
	-3:  {closed: "Подача заявки на заданную услугу возможна только в каникулярные дни"},
	-4:  {closed: "Подача заявки на заданную услугу возможна только в каникулярные дни"},
	-5:  {},
	-6:  {pdf: true, docs: true},
	51:  {pdf: true, docs: true},
	50:  {region: true, reason: true, pdf: true},
}

// applyRecon fills Fields / Delivery / Days / Online from the recon. Online: no required scans and not closed;
// Verified stays false (only 72-78 have a verified submit; the first real success flips it, see verifiedServices).
func applyRecon(list []Service) []Service {
	for i, sv := range list {
		r, ok := recon[sv.ID]
		if !ok || sv.Family == "region" {
			continue
		}
		f := []FieldKind{FieldLanguages}
		if r.region {
			f = append(f, FieldRegion)
		}
		if r.reason {
			f = append(f, FieldReason)
		}
		sv.Fields, sv.Days, sv.NeedsDocs, sv.Closed = f, r.days, r.docs, r.closed
		sv.Delivery = "office"
		if r.pdf {
			sv.Delivery = "pdf"
		}
		sv.Online = !r.docs && r.closed == ""
		if r.closed != "" {
			sv.Fields, sv.Delivery = nil, "unknown"
		}
		list[i] = sv
	}
	return list
}

var regionFields = []FieldKind{FieldLanguages, FieldRegion}

func gcvp(id int, kk, ru, en string) Service {
	return Service{ID: id, Group: "social", Tier: 1, Delivery: "unknown", Fields: nil,
		Name:    L{"ГЦВП анықтамасы: " + kk, "Справка ГЦВП: " + ru, "State benefits centre certificate: " + en},
		Purpose: L{"Мемлекеттік зейнетақы/жәрдемақы төлеу орталығына (ГЦВП) оқитыныңыз туралы.", "Для ГЦВП (центр выплат пенсий и пособий): что вы обучаетесь.", "For the state pension and benefits centre (ГЦВП): proof that you study."}}
}

// Services is the allowlist, in display order.
var Services = applyRecon(func() []Service {
	out := []Service{}
	for id := ssc.ServiceEnergy; id <= ssc.ServiceEngineering; id++ {
		out = append(out, Service{ID: id, Group: "general", Tier: 1, Online: true, Delivery: "pdf", Fields: regionFields, Verified: true, Family: "region",
			Name:    L{"Оқу орнынан анықтама (талап етілетін жерге)", "Справка по месту требования", "Certificate of study (for any organisation)"},
			Purpose: L{"Студент екеніңізді растайды: жұмысқа, банкке, визаға, т.б. Онлайн ~2 минутта PDF.", "Подтверждает, что вы студент: для работы, банка, визы и т.д. Онлайн, PDF за ~2 минуты.", "Confirms you are a student: for work, a bank, a visa, etc. Online, a PDF in ~2 minutes."}})
	}
	add := func(s Service) { out = append(out, s) }
	add(Service{ID: 10, Group: "general", Tier: 1, Delivery: "unknown",
		Name:    L{"Жатақханада тұратыны туралы анықтама", "Справка о проживании в общежитии", "Dormitory residence certificate"},
		Purpose: L{"Жатақханада тұратыныңызды растайды (тіркеу, жәрдемақы үшін).", "Подтверждает проживание в общежитии (для регистрации, пособий).", "Confirms you live in the dormitory (registration, benefits)."}})
	add(Service{ID: 12, Group: "social", Tier: 1, Delivery: "unknown",
		Name:    L{"Шәкіртақы және басқа табыс туралы анықтама", "Справка о стипендии и других доходах", "Scholarship and income certificate"},
		Purpose: L{"Шәкіртақы мөлшері мен табысыңыз туралы (әлеуметтік көмек, салық үшін).", "О размере стипендии и доходах (для соцпомощи, налогов).", "Your scholarship and income (social aid, taxes)."}})
	add(Service{ID: 13, Group: "study", Tier: 1, Delivery: "unknown",
		Name:    L{"Оқу ақысының сомасы туралы анықтама", "Справка о сумме обучения за учебный год", "Tuition fee certificate for the academic year"},
		Purpose: L{"Бір оқу жылына төленген сома (салық шегерімі, демеуші үшін).", "Сумма оплаты за учебный год (налоговый вычет, спонсор).", "The fee paid for the academic year (tax deduction, sponsor)."}})
	add(Service{ID: 9, Group: "military", Tier: 1, Delivery: "unknown",
		Name:    L{"Әскери комиссариатқа анықтама (№3 қосымша)", "Справка в военкомат (Приложение №3)", "Certificate for the military office (Annex 3)"},
		Purpose: L{"Әскерге шақыруды кейінге қалдыру үшін оқитыныңыз туралы.", "Для отсрочки от призыва: что вы обучаетесь.", "For a deferment from conscription: proof that you study."}})
	for _, g := range []struct {
		id         int
		kk, ru, en string
	}{
		{53, "2-қосымша (асыраушысынан айрылу)", "Приложение 2 (потеря кормильца)", "Annex 2 (loss of breadwinner)"},
		{3, "2.1-қосымша (мүгедектік, асыраушысынан айрылу)", "Приложение 2.1 (инвалидность, потеря кормильца)", "Annex 2.1 (disability, loss of breadwinner)"},
		{55, "29-қосымша (көпбалалы отбасы)", "Приложение 29 (многодетная семья)", "Annex 29 (large family)"},
		{6, "31-қосымша (Мемлекеттік қордан әлеуметтік төлем)", "Приложение 31 (соцвыплаты из Госфонда)", "Annex 31 (state social fund payments)"},
		{5, "4-қосымша (бюджеттен зейнетақы)", "Приложение 4 (пенсия за счёт бюджета)", "Annex 4 (budget pension)"},
		{54, "4-қосымша, жаңа (асыраушысынан айрылу)", "Приложение 4, новая (потеря кормильца)", "Annex 4, new (loss of breadwinner)"},
		{7, "6-қосымша (бюджеттен зейнетақы)", "Приложение 6 (пенсия за счёт бюджета)", "Annex 6 (budget pension)"},
		{25, "қосымша нөмірінсіз", "без номера приложения", "without an annex number"},
	} {
		add(gcvp(g.id, g.kk, g.ru, g.en))
	}
	add(Service{ID: 1, Group: "study", Tier: 1, Delivery: "unknown",
		Name:    L{"Транскрипт", "Транскрипт", "Transcript"},
		Purpose: L{"Барлық пәндер мен бағалардың ресми тізімі (ауысу, шетелге оқу, жұмыс үшін).", "Официальный список всех предметов и оценок (перевод, учёба за рубежом, работа).", "The official list of all subjects and marks (transfer, study abroad, work)."}})
	add(Service{ID: 81, Group: "study", Tier: 1, Delivery: "unknown",
		Name:    L{"Транскрипт (Жер ресурстары және сәулет институты)", "Транскрипт (Институт земельных ресурсов и архитектуры)", "Transcript (Institute of Land Resources and Architecture)"},
		Purpose: L{"Осы институт студенттеріне арналған транскрипт.", "Транскрипт для студентов этого института.", "The transcript for students of this institute."}})
	add(Service{ID: 14, Group: "study", Tier: 1, Delivery: "unknown",
		Name:    L{"Жеке іс құжаттарының көшірмесі", "Копии документов из личного дела", "Copies of documents from your personal file"},
		Purpose: L{"Университетке тапсырған құжаттарыңыздың көшірмесі (аттестат, т.б.).", "Копии документов, которые вы сдали в вуз (аттестат и др.).", "Copies of the documents you gave the university (school certificate, etc.)."}})
	for _, c := range []struct {
		id         int
		kk, ru, en string
	}{
		{36, "Грант келісімшарты", "Договор: грант", "Contract: grant"},
		{69, "Грант келісімшарты (докторантура)", "Договор: грант, докторантура", "Contract: grant, doctorate"},
		{67, "Грант келісімшарты (магистратура)", "Договор: грант, магистратура", "Contract: grant, master's"},
		{42, "Ақылы оқу келісімшарты", "Договор: платное", "Contract: paid"},
		{70, "Ақылы оқу келісімшарты (докторантура)", "Договор: платное, докторантура", "Contract: paid, doctorate"},
		{68, "Ақылы оқу келісімшарты (магистратура)", "Договор: платное, магистратура", "Contract: paid, master's"},
		{82, "Жатақхана бөлмесін жалға алу келісімшарты", "Договор аренды жилого помещения в общежитии", "Dormitory room rental contract"},
		{56, "Білім беру қызметі келісімшарты (шартты түрде қабылданғандар)", "Договор образовательных услуг (условно зачисленные)", "Education services contract (conditionally enrolled)"},
		{33, "Білім беру қызметі келісімшарты (грант)", "Договор образовательных услуг (грант)", "Education services contract (grant)"},
		{66, "Білім беру қызметі келісімшарты (ақылы магистратура)", "Договор образовательных услуг (платная магистратура)", "Education services contract (paid master's)"},
		{71, "Білім беру қызметі келісімшартына қосымша", "Дополнение к договору образовательных услуг", "Addendum to the education services contract"},
		{57, "Қосымша грант келісімшарты", "Договор: дополнительный грант", "Contract: additional grant"},
		{62, "Үшжақты келісімшарт (бакалавриат, ақылы)", "Трёхсторонний договор (бакалавриат, платно)", "Three-party contract (bachelor's, paid)"},
		{64, "Үшжақты келісімшарт (докторантура, ақылы)", "Трёхсторонний договор (докторантура, платно)", "Three-party contract (doctorate, paid)"},
		{63, "Үшжақты келісімшарт (магистратура, ақылы)", "Трёхсторонний договор (магистратура, платно)", "Three-party contract (master's, paid)"},
	} {
		add(Service{ID: c.id, Group: "contracts", Tier: 1, Delivery: "unknown", Name: L{c.kk, c.ru, c.en},
			Purpose: L{"Келісімшарттың көшірмесін алу.", "Получить копию договора.", "Get a copy of the contract."}})
	}
	add(Service{ID: -10, Group: "applications", Tier: 1, Delivery: "unknown",
		Name:    L{"Жол шығынын өтеу туралы өтініш", "Заявление на дорожную компенсацию", "Travel compensation application"},
		Purpose: L{"Үйге бару жол шығынын өтеуді сұрау (бар болса).", "Запросить компенсацию проезда домой (если положена).", "Ask for travel-home compensation (where it applies)."}})
	add(Service{ID: 44, Group: "applications", Tier: 1, Delivery: "unknown",
		Name:    L{"Президент шәкіртақысына өтініш", "Заявление на Президентскую стипендию", "President's scholarship application"},
		Purpose: L{"Президент шәкіртақысына үміткер болу.", "Подать заявку на Президентскую стипендию.", "Apply for the President's scholarship."}})
	add(Service{ID: 23, Group: "applications", Tier: 1, Delivery: "unknown",
		Name:    L{"Бос грантқа өтініш", "Заявление на вакантный грант", "Vacant grant application"},
		Purpose: L{"Босаған мемлекеттік грантқа өтініш беру.", "Подать заявку на освободившийся грант.", "Apply for a grant that became free."}})
	for _, a := range []struct {
		id         int
		kk, ru, en string
		pk, pr, pe string
	}{
		{-1, "Жазғы/қосымша семестрге қатысу", "Участие в летнем/дополнительном семестре", "Summer/additional semester",
			"Пәнді жазғы семестрде оқу (оқу жоспарыңыз өзгереді).", "Изучить предмет в летнем семестре (меняет учебный план).", "Take a subject in the summer semester (changes your study plan)."},
		{29, "Курсты қайта оқу туралы өтініш", "Заявление о повторном курсе обучения", "Repeat course application",
			"Курсты қайта оқу (оқу жоспарыңыз өзгереді).", "Повторно пройти курс (меняет учебный план).", "Repeat a year (changes your study plan)."},
		{49, "Қайта курсқа өтініш", "Заявление на повторный курс", "Repeat course request",
			"Курсты қайта оқу (оқу жоспарыңыз өзгереді).", "Повторный курс (меняет учебный план).", "Repeat a year (changes your study plan)."},
		{2, "Жеке оқу жоспары (ЖОЖ)", "Индивидуальный учебный план (ИУП)", "Individual study plan (IUP)",
			"ЖОЖ-ды бекітуге не өзгертуге өтініш.", "Заявка на утверждение или изменение ИУП.", "Approve or change your study plan."},
		{-3, "Салыстыру ведомосы және ББ-дан ББ-ға ауысу", "Сличительная ведомость и перевод с ОП на ОП", "Credit comparison and programme transfer",
			"Басқа білім беру бағдарламасына ауысу.", "Перевод на другую образовательную программу.", "Transfer to another programme."},
		{-4, "Салыстыру ведомосы және ББТ-дан ББТ-ға ауысу", "Сличительная ведомость и перевод с ГОП на ГОП", "Credit comparison and programme-group transfer",
			"Басқа бағдарламалар тобына ауысу.", "Перевод на другую группу программ.", "Transfer to another programme group."},
		{-5, "Салыстыру ведомосы (ішкі студенттер)", "Сличительная ведомость для внутренних обучающихся", "Credit comparison (internal students)",
			"Пәндердің сәйкестігін есептеу.", "Сопоставление изученных дисциплин.", "Match the subjects you have taken."},
		{-6, "Салыстыру ведомосы (сырттан келген студенттер)", "Сличительная ведомость для внешних обучающихся", "Credit comparison (external students)",
			"Басқа вузда оқыған пәндердің сәйкестігі.", "Сопоставление дисциплин из другого вуза.", "Match subjects taken at another university."},
		{51, "Қосымша білім гранты бойынша қабылдау (бакалавриат)", "Зачисление по дополнительному образовательному гранту (бакалавриат)", "Enrolment on an additional grant (bachelor's)",
			"Қосымша грантқа ауысу.", "Зачисление на дополнительный грант.", "Move to an additional grant."},
		{50, "Жеке деректерді өзгерту туралы өтініш", "Заявление на смену персональных данных", "Personal data change application",
			"Аты-жөні, құжат деректерін өзгерту.", "Изменение ФИО и данных документов.", "Change your name or document details."},
	} {
		add(Service{ID: a.id, Group: "important", Tier: 2, Delivery: "unknown", Name: L{a.kk, a.ru, a.en}, Purpose: L{a.pk, a.pr, a.pe}})
	}
	return out
}())

// Denied (tier 3): never created, submitted or downloaded through SIVA.
var Denied = map[int]L{
	45: {"Оқудан шығу туралы өтініш", "Заявление на отчисление", "Withdrawal application"},
	15: {"Айналма парақ (бакалавр, грант)", "Обходной лист (бакалавр, грант)", "Clearance sheet (bachelor's, grant)"},
	17: {"Айналма парақ (бакалавр, келісімшарт)", "Обходной лист (бакалавр, договор)", "Clearance sheet (bachelor's, contract)"},
	19: {"Айналма парақ (магистратура/докторантура, грант)", "Обходной лист (магистратура/докторантура, грант)", "Clearance sheet (master's/doctorate, grant)"},
	21: {"Айналма парақ (магистратура/докторантура, келісімшарт)", "Обходной лист (магистратура/докторантура, договор)", "Clearance sheet (master's/doctorate, contract)"},
	27: {"Талапкерлерге білім беру қызметі келісімшарты", "Договор образовательных услуг (для абитуриентов)", "Education services contract (applicants)"},
}

var serviceByID = func() map[int]Service {
	m := map[int]Service{}
	for _, s := range Services {
		m[s.ID] = s
	}
	return m
}()

// ServiceInfo is the allowlisted service, or false.
func ServiceInfo(id int) (Service, bool) {
	s, ok := serviceByID[id]
	return s, ok
}

// Allowed reports whether SIVA shows the service at all.
func Allowed(id int) bool { _, ok := serviceByID[id]; return ok }
