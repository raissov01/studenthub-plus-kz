// Шетелде магистратураға гранттар (Қазақстан азаматтарына ашық). Тексерілген күні: 2026-11-19.
// Тексерілмеген сан қосылмаған. `months` — әдетте өтінім қабылданатын айлар.

export type L = { kk: string; ru: string };
export type Scholarship = {
  id: string; name: string; country: L; level: ('master' | 'phd')[];
  funding: 'full' | 'partial'; covers: L;
  req: { minGpa?: number /* on 4.0 */; ielts?: number; toefl?: number; maxAge?: number; workYears?: number; note?: L };
  fields?: string[];            // if restricted (e.g. 'stem','development','any')
  deadline: { months: number[] /* typical application months 1-12 */; note: L; next?: string /* ISO date if officially announced for the 2027 intake */ };
  url: string; tip?: L; sources: { label: string; url: string }[];
};

const s = (kk: string, ru: string): L => ({ kk, ru });

export const SCHOLARSHIPS: Scholarship[] = [
  {
    id: 'bolashak', name: 'Болашақ', country: s('Әлемнің ұсынылған ЖОО-лары', 'Рекомендованные вузы мира'),
    level: ['master', 'phd'], funding: 'full',
    covers: s(
      'Ай сайынғы стипендия (тұру, тамақ, оқулық) министрлік бұйрығымен бекітілген; басқа шығындардың нормасы елге қарай ресми тізімде.',
      'Ежемесячная стипендия (проживание, питание, литература) по приказу министерства; нормы прочих расходов по странам — в официальном перечне.',
    ),
    req: {
      minGpa: 3.0,
      note: s(
        'Ұсынылған тізімдегі ЖОО-дан шартсыз оффер керек; қазақ тілі B1-ден төмен емес (ҚАЗТЕСТ не Qazaq Resmi Test). Кей санаттарға жұмыс өтілі керек: инженер мен дәрігерге 1 жыл, мемлекеттік қызметшіге 3 жыл. Шет тілі бойынша ең төменгі балл Үкімет қаулысында.',
        'Нужен безусловный оффер из рекомендованного вуза; казахский язык не ниже B1 (КАЗТЕСТ или Qazaq Resmi Test). Для ряда категорий нужен стаж: инженерам и медикам 1 год, госслужащим 3 года. Минимум по иностранному языку — в постановлении Правительства.',
      ),
    },
    fields: ['priority'],
    deadline: {
      months: [3, 4, 5, 6, 7, 8, 9, 10, 11, 12],
      note: s(
        'Құжаттар eGov арқылы қабылданады; 2026 жылы қабылдау наурызда ашылды. Жыл сайын ресми хабарландыруды тексер.',
        'Документы принимаются через eGov; в 2026 году приём открылся в марте. Каждый год проверяйте официальное объявление.',
      ),
    },
    url: 'https://bolashak.gov.kz/ru/pretendentu',
    tip: s('Алдымен ЖОО-ға түсіп, шартсыз оффер ал — онсыз өтінім қабылданбайды.', 'Сначала поступите и получите безусловный оффер — без него заявку не примут.'),
    sources: [
      { label: 'Болашак: требования к претенденту', url: 'https://bolashak.gov.kz/ru/pretendentu/pravila' },
      { label: 'Болашак: претенденту', url: 'https://bolashak.gov.kz/ru/pretendentu' },
      { label: 'Болашак: главная (объявление о приёме 2026)', url: 'https://bolashak.gov.kz/' },
    ],
  },
  {
    id: 'chevening', name: 'Chevening', country: s('Ұлыбритания', 'Великобритания'),
    level: ['master'], funding: 'full',
    covers: s(
      'Оқу ақысы, ай сайынғы тұрмыс стипендиясы, елге барып-қайту эконом билеті.',
      'Оплата обучения, ежемесячная стипендия на проживание, перелёт эконом-классом туда и обратно.',
    ),
    req: {
      workYears: 2,
      note: s(
        'Бакалаврдан кейін 2 жыл (2 800 сағат) жұмыс тәжірибесі. 3 британдық бағдарламаға өтінім беріп, дедлайнға дейін біреуінен шартсыз оффер алуың керек. Біткен соң елге кемінде 2 жылға оралу міндетті. Бір жылдық магистратура ғана.',
        'Опыт работы 2 года (2 800 часов) после бакалавриата. Подать на 3 британские программы и к дедлайну получить безусловный оффер от одной. После учёбы — вернуться в страну минимум на 2 года. Только одногодичная магистратура.',
      ),
    },
    fields: ['any'],
    deadline: {
      months: [8, 9, 10],
      note: s(
        '2027/28 жылғы өтінім 2026 жылдың тамыз–қазанында болды және жабылды. Келесі цикл шамамен 2027 жылдың тамызында ашылады.',
        'Приём на 2027/28 шёл в августе–октябре 2026 и закрыт. Следующий цикл откроется примерно в августе 2027.',
      ),
    },
    url: 'https://www.chevening.org/scholarship/kazakhstan/',
    tip: s('Жұмыс өтілін студент кезінде жинай бастама — бакалаврдан кейінгі жұмыс қана есептеледі.', 'Стаж, набранный во время учёбы, не считается — только после бакалавриата.'),
    sources: [
      { label: 'Chevening: Kazakhstan', url: 'https://www.chevening.org/scholarship/kazakhstan/' },
      { label: 'Chevening: eligibility', url: 'https://www.chevening.org/scholarships/eligibility/' },
      { label: 'Chevening FAQ: what does a scholarship cover', url: 'https://www.chevening.org/scholarships/what-does-a-chevening-scholarship-cover/' },
    ],
  },
  {
    id: 'fulbright', name: 'Fulbright Foreign Student Program', country: s('АҚШ', 'США'),
    level: ['master', 'phd'], funding: 'full',
    covers: s('J-1 визасына демеушілік, қаржыландыру, медициналық сақтандыру және қосымша іс-шаралар.', 'Спонсорство визы J-1, финансирование, медстраховка и дополнительные мероприятия.'),
    req: {
      ielts: 6.5, toefl: 79,
      note: s(
        'Өтінім кезінде Қазақстанда тұруың керек; бағдарлама басталғанда бакалавр дипломы болуы шарт. АҚШ азаматтары мен қос азаматтығы барлар қатыса алмайды. Клиникалық медицина бағыттары қабылданбайды. Тіл балы — ұсынылатын деңгей.',
        'На момент подачи нужно жить в Казахстане; к началу программы — диплом бакалавра. Граждане США и с двойным гражданством не участвуют. Клиническая медицина не принимается. Баллы по языку — рекомендуемые.',
      ),
    },
    fields: ['any'],
    deadline: {
      months: [],
      note: s(
        'Қазақстан үшін нақты мерзімді АҚШ елшілігі мен Fulbright кеңсесі жариялайды; ресми 2027/28 датасын таба алмадық, елшілік сайтынан тексер.',
        'Сроки для Казахстана объявляют посольство США и офис Fulbright; официальную дату на 2027/28 найти не удалось — проверяйте на сайте посольства.',
      ),
    },
    url: 'https://foreign.fulbrightonline.org/apply',
    sources: [{ label: 'Fulbright Foreign Student Program: apply', url: 'https://foreign.fulbrightonline.org/apply' }],
  },
  {
    id: 'daad_epos', name: 'DAAD EPOS', country: s('Германия', 'Германия'),
    level: ['master', 'phd'], funding: 'full',
    covers: s(
      'Магистрантқа айына 992 евро, медициналық сақтандыру, жол ақысы; кейбір жағдайда тұрғын үйге қосымша. Ұзақтығы 12–42 ай.',
      'Магистранту 992 евро в месяц, медстраховка, дорожные; в некоторых случаях доплата на жильё. Срок 12–42 месяца.',
    ),
    req: {
      workYears: 2,
      note: s(
        'Даму саласына қатысты бағдарламалар. Бірінші дипломнан кейін кемінде 2 жыл тәжірибе, диплом 6 жылдан ескі болмауы керек, үлгерімі курстың жоғарғы үштен бірінде. Ағылшын бағдарламасына IELTS не TOEFL керек (institutional TOEFL жарамайды). Қазақстан қатысушы елдер тізімінде бар.',
        'Программы, связанные с развитием. Не менее 2 лет опыта после первого диплома, диплом не старше 6 лет, успеваемость в верхней трети. Для англоязычных программ — IELTS или TOEFL (institutional TOEFL не принимается). Казахстан есть в списке стран.',
      ),
    },
    fields: ['development'],
    deadline: {
      months: [8, 9, 10],
      note: s(
        'Мерзімді әр бағдарлама өзі белгілейді (2027/28 тізімінде «курс сайтын қара» деп тұр); көбіне оқудан бір жыл бұрын күзде (шамамен).',
        'Срок устанавливает каждая программа (в списке на 2027/28 — «смотрите сайт курса»); обычно осенью за год до учёбы (примерно).',
      ),
    },
    url: 'https://www.daad.de/en/information-services-for-higher-education-institutions/further-information-on-daad-programmes/epos/',
    tip: s('Өтінімді DAAD-қа емес, таңдаған бағдарламаға тікелей жібересің.', 'Заявку подают не в DAAD, а напрямую в выбранную программу.'),
    sources: [
      { label: 'DAAD EPOS', url: 'https://www.daad.de/en/information-services-for-higher-education-institutions/further-information-on-daad-programmes/epos/' },
      { label: 'DAAD scholarship database: EPOS', url: 'https://www2.daad.de/deutschland/stipendium/datenbank/en/21148-scholarship-database/?detail=50076777' },
      { label: 'DAAD: DAC country list 2024–2025 (PDF)', url: 'https://static.daad.de/media/daad_de/pdfs_nicht_barrierefrei/dac-l%C3%A4nderliste_berichtsjahre_2024-2025.pdf' },
      { label: 'EPOS course overview 2027/28 (PDF)', url: 'https://static.daad.de/media/daad_de/pdfs_nicht_barrierefrei/in-deutschland-studieren-forschen-lehren/epos-course_overview__2027_28.pdf' },
    ],
  },
  {
    id: 'erasmus_mundus', name: 'Erasmus Mundus Joint Masters', country: s('Еуропа (бірнеше ел)', 'Европа (несколько стран)'),
    level: ['master'], funding: 'full',
    covers: s(
      'Үздік студенттерге толық грант: қатысу ақысы, жол мен визаға қосымша, тұрмыс стипендиясы. Бағдарлама 1–2 жыл, бірнеше елде оқисың.',
      'Полная стипендия лучшим студентам: стоимость участия, доплата на дорогу и визу, стипендия на проживание. Программа 1–2 года в нескольких странах.',
    ),
    req: { note: s('Әлемнің кез келген елінен қабылдайды. Талаптарды әр бағдарлама өзі қояды.', 'Принимают из любой страны. Требования устанавливает каждая программа.') },
    fields: ['any'],
    deadline: {
      months: [10, 11, 12, 1],
      note: s('Әр бағдарламаның өз мерзімі бар, көбі қазан–қаңтарда. Каталогтан тексер.', 'У каждой программы свой срок, чаще октябрь–январь. Смотрите каталог.'),
    },
    url: 'https://www.eacea.ec.europa.eu/scholarships/erasmus-mundus-catalogue_en',
    tip: s('Бір жылы бірнеше бағдарламаға өтінім беруге болады.', 'В один год можно подать на несколько программ.'),
    sources: [
      { label: 'Erasmus+: Erasmus Mundus Joint Masters', url: 'https://erasmus-plus.ec.europa.eu/opportunities/opportunities-for-individuals/students/erasmus-mundus-joint-masters' },
      { label: 'EACEA: Erasmus Mundus catalogue', url: 'https://www.eacea.ec.europa.eu/scholarships/erasmus-mundus-catalogue_en' },
    ],
  },
  {
    id: 'stipendium_hungaricum', name: 'Stipendium Hungaricum', country: s('Венгрия', 'Венгрия'),
    level: ['master', 'phd'], funding: 'full',
    covers: s(
      'Оқу ақысы толық, ай сайынғы стипендия, тұрғын үйге қосымша; бакалавр мен магистрге 2 семестр тегін венгр тілі курсы.',
      'Полная оплата обучения, ежемесячная стипендия, доплата на жильё; бакалаврам и магистрантам — бесплатный курс венгерского на 2 семестра.',
    ),
    req: { note: s('Қазақстанның жіберуші серіктесі — «Болашақ» Халықаралық бағдарламалар орталығы. Медициналық анықтама керек.', 'Направляющий партнёр от Казахстана — Центр международных программ «Болашак». Нужна медсправка.') },
    fields: ['any'],
    deadline: {
      months: [11, 12, 1],
      note: s(
        '2026/27 жылға өтінім 2026 жылғы 15 қаңтарда жабылды. 2027/28 жылғы конкурс әлі жарияланбады, мерзімі шамамен қаңтар.',
        'Приём на 2026/27 закрылся 15 января 2026. Конкурс на 2027/28 ещё не объявлен, срок — примерно январь.',
      ),
    },
    url: 'https://stipendiumhungaricum.hu/apply/',
    sources: [
      { label: 'Stipendium Hungaricum: apply', url: 'https://stipendiumhungaricum.hu/apply/' },
      { label: 'Stipendium Hungaricum: partners (Kazakhstan)', url: 'https://stipendiumhungaricum.hu/partners/' },
    ],
  },
  {
    id: 'gks', name: 'Global Korea Scholarship (GKS)', country: s('Оңтүстік Корея', 'Южная Корея'),
    level: ['master', 'phd'], funding: 'full',
    covers: s(
      'Ұшақ билеті, оқу ақысы (5 млн вонға дейін), 1 жыл корей тілі курсы, айына 1 380 000 вон стипендия (тіл жылында 1 200 000). 2026 ережесі бойынша.',
      'Авиабилеты, обучение (до 5 млн вон), 1 год корейского языка, стипендия 1 380 000 вон в месяц (в языковой год — 1 200 000). По правилам 2026 года.',
    ),
    req: {
      minGpa: 2.64, maxAge: 39,
      note: s(
        '40 жасқа толмаған болуың керек. GPA: 100 балдық шкаламен 80% не курстың үздік 20%-ы. TOPIK міндетті емес, бірақ TOPIK не IELTS/TOEFL қосымша ұпай береді. Елшілік арқылы Қазақстанға 2026 жылы 13 орын бөлінген.',
        'Нужно быть младше 40 лет. GPA: 80% по 100-балльной шкале или топ-20% курса. TOPIK не обязателен, но TOPIK или IELTS/TOEFL дают доп. баллы. По линии посольства Казахстану в 2026 году выделено 13 мест.',
      ),
    },
    fields: ['any'],
    deadline: {
      months: [2, 3],
      note: s(
        '2026 жылы елшілік арқылы өтінім 12–25 ақпанда болды. 2027 жылғы ереже әлі жарияланбады.',
        'В 2026 году приём через посольство шёл 12–25 февраля. Правила на 2027 год ещё не опубликованы.',
      ),
    },
    url: 'https://www.studyinkorea.go.kr',
    tip: s('Корей тілін ерте баста: TOPIK сертификаты іріктеуде ұпай қосады.', 'Начните корейский заранее: сертификат TOPIK добавляет баллы при отборе.'),
    sources: [{ label: '2026 GKS Graduate Application Guidelines (NIIED, PDF)', url: 'https://www.esteri.it/wp-content/uploads/2026/02/2026-GKS-G-Application-Guidelines-English.pdf' }],
  },
  {
    id: 'mext', name: 'MEXT (Monbukagakusho)', country: s('Жапония', 'Япония'),
    level: ['master', 'phd'], funding: 'full',
    covers: s(
      'Магистрантқа айына 144 000 иена, оқу, түсу және емтихан ақысы төленбейді, белгілі шартпен екі жаққа эконом билет.',
      'Магистранту 144 000 иен в месяц, обучение, вступительные и экзаменационные сборы не оплачиваются, при условиях — авиабилеты эконом туда и обратно.',
    ),
    req: {
      maxAge: 34,
      note: s(
        '2027 жылғы конкурста 1992 жылғы 2 сәуірде не одан кейін туғандар қатыса алды. Бакалавр дипломы керек. Жапон және ағылшын тілінен жазбаша тест бар, жапон тілін үйренуге дайын болуың керек.',
        'В конкурсе 2027 года — родившиеся 2 апреля 1992 или позже. Нужен диплом бакалавра. Есть письменные тесты по японскому и английскому, нужна готовность учить японский.',
      ),
    },
    fields: ['any'],
    deadline: {
      months: [4, 5],
      note: s(
        'Іріктеуді Жапонияның Астанадағы елшілігі жүргізеді; 2027 жылғы оқуға құжаттар 2026 жылғы мамырдың соңына дейін қабылданды. Келесі хабарландыру шамамен 2027 жылдың көктемінде.',
        'Отбор проводит посольство Японии в Астане; документы на 2027 год принимали до конца мая 2026. Следующее объявление — примерно весной 2027.',
      ),
    },
    url: 'https://www.studyinjapan.go.jp/en/smap-stopj-applications-research.html',
    sources: [
      { label: 'Study in Japan: MEXT research students', url: 'https://www.studyinjapan.go.jp/en/smap-stopj-applications-research.html' },
      { label: 'MEXT 2027 Research Students Guidelines (PDF)', url: 'https://www.studyinjapan.go.jp/en/_mt/2026/04/01-2027_Research_Guidelines_E.pdf' },
      { label: 'Посольство Японии в Казахстане', url: 'https://www.kz.emb-japan.go.jp/itpr_ru/11_000001_00641.html' },
    ],
  },
  {
    id: 'turkiye_burslari', name: 'Türkiye Bursları', country: s('Түркия', 'Турция'),
    level: ['master', 'phd'], funding: 'full',
    covers: s(
      'ЖОО-ға орналастыру, оқу ақысы, жатақхана, медициналық сақтандыру, 1 жыл түрік тілі курсы, оқу басында және соңында ұшақ билеті, магистрантқа айына 9 500 лира.',
      'Распределение в вуз, обучение, общежитие, медстраховка, 1 год турецкого языка, авиабилеты в начале и в конце учёбы, магистранту 9 500 лир в месяц.',
    ),
    req: {
      maxAge: 29,
      note: s(
        'Магистратураға 30 жасқа толмаған болуың керек, PhD-ге 35-ке толмаған. Ең төменгі үлгерім 75% (денсаулық саласы бойынша 90%).',
        'На магистратуру — младше 30 лет, на PhD — младше 35. Минимальная успеваемость 75% (в медицинских направлениях — 90%).',
      ),
    },
    fields: ['any'],
    deadline: {
      months: [1, 2],
      note: s('Онлайн өтінім жыл сайын 10 қаңтар — 20 ақпан; сұхбат сәуір–маусымда.', 'Онлайн-заявка ежегодно 10 января — 20 февраля; собеседования апрель–июнь.'),
    },
    url: 'https://www.turkiyeburslari.gov.tr',
    sources: [
      { label: 'Türkiye Bursları: calendar', url: 'https://www.turkiyeburslari.gov.tr/calendar' },
      { label: 'Türkiye Bursları: full-time programs', url: 'https://www.turkiyeburslari.gov.tr/fulltimeprograms' },
      { label: 'Türkiye Bursları: scholarship programs', url: 'https://www.turkiyeburslari.gov.tr/scholarshipsprograms' },
    ],
  },
  {
    id: 'csc_china', name: 'Chinese Government Scholarship (CSC)', country: s('Қытай', 'Китай'),
    level: ['master', 'phd'], funding: 'full',
    covers: s(
      'Оқу ақысы, ай сайынғы стипендия, медициналық сақтандыру, жатақхана. Жол шығынын өзің төлейсің.',
      'Обучение, ежемесячная стипендия, медстраховка, общежитие. Дорогу оплачиваете сами.',
    ),
    req: {
      note: s(
        'Үкіметаралық келісім бойынша конкурсты «Болашақ» Халықаралық бағдарламалар орталығы өткізеді; алдымен campuschina.org-та тіркелесің. Оқудан кейін Қазақстанға оралып, 1 жыл үздіксіз жұмыс істеу міндетті. 2026 жылы 73 грант (бакалавр, магистр, PhD).',
        'По межправсоглашению конкурс проводит Центр международных программ «Болашак»; сначала регистрация на campuschina.org. После учёбы — вернуться и отработать в Казахстане 1 год непрерывно. В 2026 году — 73 гранта (бакалавриат, магистратура, PhD).',
      ),
    },
    fields: ['any'],
    deadline: {
      months: [1, 2],
      note: s(
        '2026 жылы өтінім 21 қаңтар — 18 ақпан аралығында болды (ұзартылған). 2027 жылғы хабарландыру әлі жоқ.',
        'В 2026 году приём шёл с 21 января по 18 февраля (с продлением). Объявления на 2027 год пока нет.',
      ),
    },
    url: 'https://bolashak.gov.kz/en/acceptance-documents',
    sources: [{ label: 'ЦМП «Болашак»: межправительственные гранты 2026', url: 'https://bolashak.gov.kz/en/acceptance-documents' }],
  },
  {
    id: 'gates_cambridge', name: 'Gates Cambridge', country: s('Ұлыбритания (Кембридж)', 'Великобритания (Кембридж)'),
    level: ['master', 'phd'], funding: 'full',
    covers: s(
      'Кембридждегі оқудың толық құны: оқу ақысы, жылына £23 152 стипендия (2026-27), басы мен соңында эконом билет, виза мен медициналық алым.',
      'Полная стоимость учёбы в Кембридже: обучение, стипендия £23 152 в год (2026-27), авиабилет эконом в начале и конце, виза и медсбор.',
    ),
    req: { note: s('Ұлыбританиядан басқа кез келген елдің азаматы. MBA, MFin, PGCE, MASt бағдарламалары кірмейді.', 'Гражданин любой страны, кроме Великобритании. Программы MBA, MFin, PGCE, MASt не входят.') },
    fields: ['any'],
    deadline: {
      months: [12, 1],
      note: s(
        '2027/28 оқуына (АҚШ-тан тыс үміткерлер) курсқа қарай 2026 жылғы 8 желтоқсан не 2027 жылғы 6 қаңтар. Нәтиже 2027 жылғы 8 наурызға дейін.',
        'На 2027/28 (кандидаты не из США) — 8 декабря 2026 или 6 января 2027 в зависимости от курса. Результаты до 8 марта 2027.',
      ),
    },
    url: 'https://www.gatescambridge.org/apply/eligibility/',
    tip: s('Кембриджге өтінім бергенде Gates-ке де сол формада белгі қоясың.', 'Заявка на Gates подаётся в той же форме, что и в Кембридж.'),
    sources: [
      { label: 'Gates Cambridge: eligibility', url: 'https://www.gatescambridge.org/apply/eligibility/' },
      { label: 'Gates Cambridge: timeline', url: 'https://www.gatescambridge.org/apply/timeline/' },
      { label: 'Gates Cambridge: the scholarship', url: 'https://www.gatescambridge.org/programme/the-scholarship/' },
    ],
  },
  {
    id: 'knight_hennessy', name: 'Knight-Hennessy Scholars', country: s('АҚШ (Стэнфорд)', 'США (Стэнфорд)'),
    level: ['master', 'phd'], funding: 'full',
    covers: s('3 жылға дейін оқу ақысы, стипендия және жыл сайынғы жол шығыны.', 'До 3 лет оплаты обучения, стипендия и ежегодные поездки.'),
    req: {
      note: s(
        'Азаматтыққа шектеу жоқ. 2027 когортасы үшін бірінші бакалавр дипломы 2020 жылдың қаңтарынан кейін алынған болуы керек.',
        'Ограничений по гражданству нет. Для когорты 2027 первый диплом бакалавра — не раньше января 2020.',
      ),
    },
    fields: ['any'],
    deadline: {
      months: [7, 8, 9, 10],
      note: s(
        '2027 когортасының мерзімі 2026 жылғы 6 қазанда өтті. 2028 когортасына өтінім шамамен 2027 жылдың жазында ашылады.',
        'Срок для когорты 2027 прошёл 6 октября 2026. Приём на когорту 2028 откроется примерно летом 2027.',
      ),
    },
    url: 'https://knight-hennessy.stanford.edu/',
    sources: [
      { label: 'Knight-Hennessy: eligibility', url: 'https://knight-hennessy.stanford.edu/admission/before-you-apply/eligibility' },
      { label: 'Knight-Hennessy: deadlines', url: 'https://knight-hennessy.stanford.edu/admission/before-you-apply/application-deadlines' },
    ],
  },
];
