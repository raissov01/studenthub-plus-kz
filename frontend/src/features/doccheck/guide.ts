// «Құжаттарды дайындау» жалпы бағдары (/docguide/<түр>): шетелге шығатын студентке әдетте керек құжаттар, Қазақстанда
// қайдан алынады және шамамен қанша уақыт кетеді. Бұл ЖАЛПЫ бағдар: нақты тізім бағдарламаның өз бетінде.
// Қайдан / мерзімі — тек ресми көздерден (old.adilet.zan.kz мемлекеттік қызмет ережелері, ielts.org, gov.uk, елшіліктер),
// тексерілді 2026-11-27. Ресми көз мерзімін жазбаған жерде мерзім көрсетілмейді.
import type { LText } from '@/lib/types';
import type { DocKind, ProgType } from './logic';

export interface GuideTopic {
  key: string;
  /** which programme documents it explains (DocEntry.kind) */
  kinds: DocKind[];
  name: LText;
  where: LText;
  time?: LText;
  /** SIVA's own flow for it (Platonus certificates), opened, never submitted */
  siva?: 'certificates';
  links: { label: string; url: string }[];
  checked: string;
}

const CHECKED = '2026-11-27';
const RULES_613 = 'https://old.adilet.zan.kz/rus/docs/V080005499_';

export const TOPICS: GuideTopic[] = [
  {
    key: 'passport', kinds: ['passport'],
    name: { kk: 'Төлқұжат (паспорт)', ru: 'Паспорт', en: 'Passport' },
    where: { kk: '«Азаматтарға арналған үкімет» мемлекеттік корпорациясы (ХҚО), электрондық өтінім.', ru: 'Госкорпорация «Правительство для граждан» (ЦОН), электронная заявка.', en: 'The Government for Citizens State Corporation (public service centre), electronic application.' },
    time: { kk: 'Жалпы тәртіппен 15 жұмыс күнінен кешіктірмей; жеделдетілген тәртіппен 1–7 жұмыс күні (қала мен санатқа қарай).', ru: 'В общем порядке не позднее 15 рабочих дней; в ускоренном — 1–7 рабочих дней (зависит от города и категории).', en: 'Standard: no later than 15 working days; expedited: 1–7 working days (depends on the city and category).' },
    links: [{ label: 'Правила оказания госуслуги «Выдача паспортов, удостоверений личности» (Әділет)', url: 'https://old.adilet.zan.kz/rus/docs/V2000020192' }],
    checked: CHECKED,
  },
  {
    key: 'id_card', kinds: ['id_card'],
    name: { kk: 'Жеке куәлік', ru: 'Удостоверение личности', en: 'ID card' },
    where: { kk: 'ХҚО, төлқұжатпен бір мемлекеттік қызмет.', ru: 'ЦОН, та же госуслуга, что и паспорт.', en: 'Public service centre, the same public service as the passport.' },
    time: { kk: 'Жалпы тәртіппен 15 жұмыс күнінен кешіктірмей.', ru: 'В общем порядке не позднее 15 рабочих дней.', en: 'Standard: no later than 15 working days.' },
    links: [{ label: 'Правила оказания госуслуги «Выдача паспортов, удостоверений личности» (Әділет)', url: 'https://old.adilet.zan.kz/rus/docs/V2000020192' }],
    checked: CHECKED,
  },
  {
    key: 'study_cert', kinds: ['study_cert'], siva: 'certificates',
    name: { kk: 'Анықтама (оқу орнынан)', ru: 'Справка с места учёбы', en: 'Certificate of enrolment' },
    where: { kk: 'Өз ЖОО-ң. Platonus қосылған болса, SIVA-да «Анықтама» бетінен өтінімді өзің толтырып жібересің.', ru: 'Ваш вуз. Если Platonus подключён — заявку заполняете и отправляете сами на странице «Справка» в SIVA.', en: 'Your university. With Platonus connected, you fill in and send the request yourself on the SIVA «Certificate» page.' },
    links: [],
    checked: CHECKED,
  },
  {
    key: 'transcript_en', kinds: ['transcript', 'transcript_en'], siva: 'certificates',
    name: { kk: 'Транскрипт ағылшынша', ru: 'Транскрипт на английском', en: 'Transcript in English' },
    where: { kk: 'Өз ЖОО-ң (тіркеу кеңсесі). Platonus қосылған болса, SIVA-да «Анықтама» бетіндегі «Транскрипт» қызметінде тілді таңдап, өтінімді өзің жібересің.', ru: 'Ваш вуз (офис регистратора). Если Platonus подключён — в услуге «Транскрипт» на странице «Справка» в SIVA выберите язык и отправьте заявку сами.', en: 'Your university (registrar). With Platonus connected, choose the language in the «Transcript» service on the SIVA «Certificate» page and send the request yourself.' },
    links: [],
    checked: CHECKED,
  },
  {
    key: 'apostille', kinds: ['diploma'],
    name: { kk: 'Білім құжатына апостиль', ru: 'Апостиль на документ об образовании', en: 'Apostille on an education document' },
    where: { kk: 'ХҚО не eGov порталы арқылы өтінім; ЖОО құжаттарына Ғылым және жоғары білім саласындағы сапаны қамтамасыз ету комитеті қояды.', ru: 'Заявление через ЦОН или портал eGov; на документы вузов ставит Комитет по обеспечению качества в сфере науки и высшего образования.', en: 'Apply via a public service centre or the eGov portal; for university documents it is issued by the Committee for Quality Assurance in Science and Higher Education.' },
    time: { kk: 'ЖОО құжаттарына 20 жұмыс күні; мектеп пен колледж құжаттарына 15 жұмыс күні.', ru: 'Документы вузов — 20 рабочих дней; школ и колледжей — 15 рабочих дней.', en: 'University documents: 20 working days; school and college documents: 15 working days.' },
    links: [{ label: 'Правила оказания госуслуги по апостилированию документов об образовании (Әділет)', url: 'https://old.adilet.zan.kz/rus/docs/V2300033771' }],
    checked: CHECKED,
  },
  {
    key: 'notary_translation', kinds: [],
    name: { kk: 'Нотариат куәландырған аударма', ru: 'Нотариально заверенный перевод', en: 'Notarised translation' },
    where: { kk: 'Нотариус. Ол екі тілді білсе, аударманың дұрыстығын өзі куәландырады; білмесе, аударманы аудармашы жасайды, нотариус оның қолын куәландырады.', ru: 'Нотариус. Если он владеет обоими языками, сам свидетельствует верность перевода; если нет — перевод делает переводчик, нотариус свидетельствует его подпись.', en: 'A notary. If they know both languages, they certify the translation themselves; otherwise a translator makes it and the notary certifies the translator\'s signature.' },
    links: [{ label: 'Правила совершения нотариальных действий нотариусами (Әділет)', url: 'https://old.adilet.zan.kz/rus/docs/V1200007447' }],
    checked: CHECKED,
  },
  {
    key: 'ielts', kinds: ['language_cert'],
    name: { kk: 'IELTS (тіл сертификаты)', ru: 'IELTS (языковой сертификат)', en: 'IELTS (language certificate)' },
    where: { kk: 'Ресми тест орталығы: ielts.org сайтында ел бойынша іздеуге болады.', ru: 'Официальный центр тестирования: ищите на ielts.org по стране.', en: 'An official test centre: search by country on ielts.org.' },
    time: { kk: 'Компьютерлік IELTS нәтижесі әдетте 1–2 күнде шығады (ielts.org).', ru: 'Результат IELTS на компьютере обычно через 1–2 дня (ielts.org).', en: 'IELTS on computer: results usually within 1–2 days (ielts.org).' },
    links: [{ label: 'IELTS: results', url: 'https://www.ielts.org/for-test-takers/results' }],
    checked: CHECKED,
  },
  {
    key: 'no_criminal', kinds: [],
    name: { kk: 'Соттылығы жоқ туралы анықтама', ru: 'Справка о несудимости', en: 'Certificate of no criminal record' },
    where: { kk: 'ХҚО, eGov порталы не eGov мобильді қосымшасы.', ru: 'ЦОН, портал eGov или мобильное приложение eGov.', en: 'A public service centre, the eGov portal or the eGov mobile app.' },
    time: { kk: 'Онлайн 10 минут, қосымша тексеру болса 5 жұмыс күні. Шетелге шығуға қағаз нұсқасы: Астана, облыс орталықтары мен республикалық маңызы бар қалаларда 5 жұмыс күні, басқа жерде 10 жұмыс күні.', ru: 'Онлайн 10 минут, при дополнительной проверке 5 рабочих дней. Бумажная для выезда за рубеж: в Астане, областных центрах и городах республиканского значения 5 рабочих дней, в остальных 10.', en: 'Online: 10 minutes, or 5 working days if an extra check is needed. A paper one for travel abroad: 5 working days in Astana, regional centres and cities of republican significance, 10 elsewhere.' },
    links: [{ label: 'Правила оказания госуслуги «Выдача справки о наличии либо отсутствии судимости» (Әділет)', url: 'https://old.adilet.zan.kz/rus/docs/V2000020674' }],
    checked: CHECKED,
  },
  {
    key: 'medical', kinds: ['medical'],
    name: { kk: 'Медициналық анықтама', ru: 'Медицинская справка', en: 'Medical certificate' },
    where: { kk: 'Тіркелген емханаң не уәкілетті медициналық ұйым. Нысанын бағдарламадан нақтыла: мысалы, бюджеттік ұтқырлық конкурсы шетелге шығатындарға 072/у нысанын сұрайды.', ru: 'Поликлиника по прикреплению или уполномоченная медорганизация. Форму уточните в программе: например, конкурс бюджетной мобильности требует форму 072/у для выезжающих за рубеж.', en: 'Your registered clinic or an authorised medical organisation. Check the form with the programme: for example, the budget mobility competition asks for form 072/u for travel abroad.' },
    links: [{ label: 'Правила направления для обучения за рубежом, в т.ч. академической мобильности (приказ № 613, Әділет)', url: RULES_613 }],
    checked: CHECKED,
  },
  {
    key: 'bank', kinds: ['bank'],
    name: { kk: 'Банк анықтамасы (қаражат бары туралы)', ru: 'Банковская справка (о наличии средств)', en: 'Bank statement (proof of funds)' },
    where: { kk: 'Шотың ашылған банк. Мерзімі мен нысанына ортақ ресми ереже табылмады: банктен және бағдарламаның (елшіліктің) талабынан сұра.', ru: 'Банк, где открыт ваш счёт. Общего официального правила о сроке и форме не нашли: уточните в банке и в требованиях программы (посольства).', en: 'The bank that holds your account. We found no general official rule on its timing or form: ask the bank and check the programme (embassy) requirements.' },
    links: [],
    checked: CHECKED,
  },
  {
    key: 'visa_us', kinds: ['visa', 'form'],
    name: { kk: 'АҚШ визасы', ru: 'Виза США', en: 'US visa' },
    where: { kk: 'Алдымен DS-160 нысанын толтырасың, сосын DS-160 растау нөмірімен ais.usvisa-info.com жүйесінде сұхбатқа жазыласың.', ru: 'Сначала заполните DS-160, затем запишитесь на собеседование в ais.usvisa-info.com по номеру подтверждения DS-160.', en: 'Complete the DS-160 first, then book the interview on ais.usvisa-info.com with the DS-160 confirmation number.' },
    links: [{ label: 'U.S. visa appointments in Kazakhstan', url: 'https://ais.usvisa-info.com/en-kz/niv' }, { label: 'J-1: interviews and documents', url: 'https://j1visa.state.gov/?page_id=158' }],
    checked: CHECKED,
  },
  {
    key: 'visa_uk', kinds: ['visa'],
    name: { kk: 'Ұлыбритания студент визасы', ru: 'Студенческая виза Великобритании', en: 'UK Student visa' },
    where: { kk: 'Ұлыбританиядан тыс жерден онлайн.', ru: 'Онлайн, из-за пределов Великобритании.', en: 'Online, from outside the UK.' },
    time: { kk: 'Ұлыбританиядан тыс жерде болсаң, шешім әдетте 3 аптада.', ru: 'Если вы за пределами Великобритании, решение обычно через 3 недели.', en: 'Usually a decision within 3 weeks if you are outside the UK.' },
    links: [{ label: 'GOV.UK: Student visa', url: 'https://www.gov.uk/student-visa' }],
    checked: CHECKED,
  },
  {
    key: 'visa_de', kinds: ['visa'],
    name: { kk: 'Германия визасы', ru: 'Виза в Германию', en: 'German visa' },
    where: { kk: 'Тұрғылықты жерің бойынша Германия өкілдігі: Астанадағы елшілік не Алматыдағы бас консулдық.', ru: 'Представительство Германии по месту жительства: посольство в Астане или генконсульство в Алматы.', en: 'The German mission for your place of residence: the Embassy in Astana or the Consulate General in Almaty.' },
    time: { kk: 'Студенттерге әдетте 23 күннен кем емес; жалпы өңдеу мерзімі 3 ай.', ru: 'Для студентов обычно не меньше 23 дней; обычный срок обработки 3 месяца.', en: 'For students usually no less than 23 days; the regular processing time is 3 months.' },
    links: [{ label: 'Deutsche Vertretungen in Kasachstan: Visa FAQ', url: 'https://kasachstan.diplo.de/kz-de/service/2239894-2239894' }],
    checked: CHECKED,
  },
];

export interface TypeGuide { title: LText; intro: LText; topics: string[] }
export const TYPE_GUIDES: Record<ProgType, TypeGuide> = {
  masters: {
    title: { kk: 'Шетелде магистратура: құжаттар', ru: 'Магистратура за рубежом: документы', en: 'Master\'s abroad: documents' },
    intro: { kk: 'Стипендиялар мен ЖОО-лар әдетте сұрайтын құжаттар. Нақты тізім әр бағдарламаның бетінде.', ru: 'Документы, которые обычно просят стипендии и вузы. Точный список — на странице каждой программы.', en: 'Documents scholarships and universities usually ask for. The exact list is on each programme\'s page.' },
    topics: ['passport', 'transcript_en', 'apostille', 'notary_translation', 'ielts', 'medical', 'no_criminal', 'bank', 'visa_us', 'visa_uk', 'visa_de'],
  },
  internship: {
    title: { kk: 'Шетелде тағылымдама: құжаттар', ru: 'Стажировка за рубежом: документы', en: 'Internship abroad: documents' },
    intro: { kk: 'Тағылымдама бағдарламалары мен визаға әдетте керек құжаттар. Нақты тізім әр бағдарламаның бетінде.', ru: 'Документы, которые обычно нужны для стажировок и визы. Точный список — на странице каждой программы.', en: 'Documents internship programmes and visas usually need. The exact list is on each programme\'s page.' },
    topics: ['passport', 'study_cert', 'transcript_en', 'apostille', 'notary_translation', 'ielts', 'bank', 'medical', 'visa_us', 'visa_de'],
  },
  exchange: {
    title: { kk: 'Алмасу және академиялық ұтқырлық: құжаттар', ru: 'Обмен и академическая мобильность: документы', en: 'Exchange and academic mobility: documents' },
    intro: { kk: 'Бір семестр не бір жыл шетелде оқуға әдетте керек құжаттар. Конкурсты өз ЖОО-ңның халықаралық бөлімі жариялайды.', ru: 'Документы, которые обычно нужны для семестра или года учёбы за рубежом. Конкурс объявляет международный отдел вашего вуза.', en: 'Documents usually needed for a semester or a year of study abroad. Your university\'s international office announces the competition.' },
    topics: ['passport', 'study_cert', 'transcript_en', 'ielts', 'medical', 'notary_translation', 'visa_uk', 'visa_de'],
  },
  wat: {
    title: { kk: 'Work and Travel: құжаттар', ru: 'Work and Travel: документы', en: 'Work and Travel: documents' },
    intro: { kk: 'J-1 Summer Work Travel бағдарламасы мен АҚШ визасына әдетте керек құжаттар.', ru: 'Документы, которые обычно нужны для J-1 Summer Work Travel и визы США.', en: 'Documents usually needed for J-1 Summer Work Travel and the US visa.' },
    topics: ['passport', 'study_cert', 'visa_us'],
  },
};

export const PROG_TYPES: ProgType[] = ['masters', 'internship', 'exchange', 'wat'];
