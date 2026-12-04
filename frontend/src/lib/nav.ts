/* The information architecture, super-app style (Kaspi, Alipay «Service Center»): four tabs — Бүгін · Оқу · ЖИ ·
   Барлығы — with the profile («Мен») behind the round avatar in the header, and every module of the app filed under exactly one category of «Барлық қызметтер» (Оқу, Мүмкіндіктер,
   Кампус, Профиль). The tab bar shows only the five tabs; the long tail lives in the «Барлығы» grid and in search.
   The phone tab bar, the «Оқу» and «Мен» pages, the «Барлығы» grid, the laptop sidebar, the «Бөлімдер» results of
   «Іздеу» and the «which tab lights up» rule all read this one list, so a module is never reachable from one place
   and missing from another.
   A module switched off by its FEATURE_* flag is hidden everywhere; a module with no content right now (no jobs,
   no discounts) is hidden from the grids but still found by search. Pure: no React. */
import type { FeatureName } from '@/lib/config';
import type { IconName } from '@/lib/icons';
import { pageOfModule, pageOfView, visiblePageTabs } from '@/lib/pages';
import { sectionCount, sectionShown, tabCount, visibleTabs, type SectionData, type SectionId } from '@/lib/sections';

export type Pair = [string, string];

/* ---------- the five tabs of the bottom bar ---------- */
export type TabId = 'home' | 'learn' | 'ai' | 'all';
export interface Tab { id: TabId; label: Pair; icon: IconName }
/** in the bar's order; each id is also the tab's view id (lib/routes.ts); «ЖИ» is the emphasised centre one */
export const TABS: Tab[] = [
  { id: 'home', label: ['Бүгін', 'Сегодня'], icon: 'home' },
  { id: 'learn', label: ['Оқу', 'Учёба'], icon: 'cap' },
  { id: 'ai', label: ['ЖИ', 'ИИ'], icon: 'spark' },
  { id: 'all', label: ['Барлығы', 'Все'], icon: 'grid' },
];
export const TAB_IDS = TABS.map(t => t.id);

/* ---------- the categories of «Барлық қызметтер» ---------- */
/** a category; «Оқу» and «Мен» are also tabs, «Мүмкіндіктер» and «Кампус» keep their list pages (/opportunities,
    /campus-life) reached from the «Барлығы» grid */
export type HubId = 'learn' | 'opportunities' | 'campus-life' | 'profile';

export interface Hub { id: HubId; label: Pair; icon: IconName }

/** the label of the collapsed group at the end of a category's list page */
export const MORE_LABEL: Pair = ['Тағы', 'Ещё'];

/** in the «Барлығы» grid's order: academic help first */
export const HUBS: Hub[] = [
  { id: 'learn', label: ['Оқу', 'Учёба'], icon: 'cap' },
  { id: 'opportunities', label: ['Мүмкіндіктер', 'Возможности'], icon: 'briefcase' },
  { id: 'campus-life', label: ['Кампус', 'Кампус'], icon: 'building' },
  { id: 'profile', label: ['Профиль', 'Профиль'], icon: 'user' },
];
export const HUB_IDS = HUBS.map(h => h.id);
export const hubById = (id: string) => HUBS.find(h => h.id === id);

/** what decides whether a module shows */
export interface NavCtx {
  features: Partial<Record<FeatureName, boolean>>;
  /** the feed behind the Opportunities sections (lib/sections.ts); absent or loading never hides anything */
  sections?: SectionData;
  signedIn?: boolean;
  /** the account has an /admin panel (a role, a scoped grant or a staff row) */
  console?: boolean;
  /** the server offers the Platonus link (config platonusConnect) */
  platonus?: boolean;
  /** «Студент ағыны» answered 200 (it has no config switch: the API is 404 while FEATURE_SOCIAL_FEED is off) */
  social?: boolean;
}

export interface NavModule {
  /** stable id (tests, analytics) */
  id: string;
  /** the view it opens (lib/routes.ts pathOf) */
  view: string;
  icon: IconName;
  label: Pair;
  /** the 1–2 word name on a grid tile (the screen itself keeps the full label) */
  short?: Pair;
  desc: Pair;
  /** its category in «Барлық қызметтер» */
  hub: HubId;
  /** where it sits in its hub: the primary list (default), the collapsed «Тағы» group, inside another page's tabs
      (found by search, not listed) or apart at the bottom (the admin console) */
  slot?: 'more' | 'sub' | 'console';
  /** slot 'sub': the id of the module whose page holds it (that one lights up while this screen is open) */
  in?: string;
  /** shown only while every one of these switches is on */
  flags?: FeatureName[];
  /** extra words search matches (both languages, lower case) */
  keys?: string;
  /** an Opportunities section (and sub-tab): counted, and hidden from hubs and the sidebar while it holds nothing
      (lib/sections.ts sectionShown / tabCount; still found by search) */
  section?: SectionId;
  tab?: string;
  /** hidden while this switch is on (a module another one replaces) */
  unless?: FeatureName;
  /** shown only to an account with an /admin panel */
  console?: boolean;
  /** found by search only: the hub page itself already shows it (the verification block on «Мен») */
  searchOnly?: boolean;
  /** shown only while the server offers the Platonus link (signed out, it leads to sign-in first) */
  platonus?: boolean;
  /** shown only while /api/social answers (lib/social-api.ts useSocial) */
  social?: boolean;
}

const m = (x: NavModule) => x;

export const MODULES: NavModule[] = [
  // Within a hub the order is the menu order: the primary items first (academic help leads), then «Тағы» (slot 'more');
  // slot 'sub' modules live inside another page (tabs, lib/pages.ts) and are found by search only; 'console' sits apart.
  /* ---------- Мүмкіндіктер ---------- */
  m({ id: 'foryou', view: 'foryou', icon: 'target', hub: 'opportunities', flags: ['feed'], label: ['Саған сай', 'Подобрано для тебя'], short: ['Саған сай', 'Для тебя'], desc: ['Академиялық бірінші, мерзімі жақындар жоғары', 'Сначала учёба, ближайшие сроки выше'], keys: 'feed лента для тебя сен үшін foryou саған сай подобрано для тебя picked for you' }),
  m({ id: 'grants', view: 'opps:grants', icon: 'award', hub: 'opportunities', section: 'grants', label: ['Гранттар мен стипендиялар', 'Гранты и стипендии'], short: ['Гранттар', 'Гранты'], desc: ['Оқу мен зерттеуге қаржы, ұтқырлық, алмасу', 'Деньги на учёбу, мобильность, обмены'], keys: 'grant стипендия scholarship грант mobility мобильность обмен exchange ұтқырлық алмасу' }),
  m({ id: 'internships', view: 'opps:intern', icon: 'globe', hub: 'opportunities', section: 'intern', label: ['Тағылымдама', 'Стажировки'], short: ['Тағылымдама', 'Стажировки'], desc: ['Компаниялар, практика, Work & Travel', 'Компании, практика, Work & Travel'], keys: 'internship стажер практика лагерь camp' }),
  m({ id: 'events', view: 'opps:events', icon: 'ticket', hub: 'opportunities', section: 'events', label: ['Іс-шаралар', 'Мероприятия'], desc: ['Байқаулар, конференциялар', 'Конкурсы, конференции'], keys: 'event ивент конкурс конференция форум' }),
  m({ id: 'jobs', view: 'opps:jobs', icon: 'briefcase', hub: 'opportunities', section: 'jobs', label: ['Жұмыс', 'Работа'], desc: ['Қосымша жұмыс, жастар практикасы', 'Подработка, молодёжная практика'], keys: 'вакансия vacancy job подработка сұхбат собеседование interview сұхбатқа дайындық подготовка к собеседованию' }),
  m({ id: 'courses', view: 'opps:courses', icon: 'course', hub: 'opportunities', label: ['Курстар', 'Курсы'], desc: ['Тегін онлайн курстар', 'Бесплатные онлайн-курсы'], keys: 'course курс сертификат' }),
  m({ id: 'applications', view: 'applications', icon: 'file', hub: 'opportunities', label: ['Менің өтінімдерім', 'Мои отклики'], short: ['Өтінімдерім', 'Отклики'], desc: ['Қай кезеңде екенін бақылау', 'Этапы и напоминания'], keys: 'өтінім отклик заявка application' }),
  m({ id: 'mentors', view: 'mentors', icon: 'mentor', hub: 'opportunities', slot: 'more', flags: ['mentors'], label: ['Менторлар', 'Менторы'], desc: ['Тәжірибелі студенттен кеңес', 'Совет от старшекурсника'], keys: 'mentor наставник' }),
  m({ id: 'discounts', view: 'bonus', icon: 'tag', hub: 'opportunities', slot: 'more', section: 'deals', label: ['Жеңілдіктер', 'Скидки'], desc: ['Студенттерге арналған', 'Для студентов'], keys: 'discount скидка жеңілдік промокод' }),
  m({ id: 'ambassador', view: 'ambassador', icon: 'flag', hub: 'opportunities', slot: 'more', flags: ['ambassador'], label: ['Амбассадор', 'Амбассадор'], desc: ['SIVA өкілі болу', 'Стать представителем SIVA'], keys: 'ambassador' }),
  m({ id: 'masters', view: 'masters', icon: 'cap', hub: 'opportunities', slot: 'sub', in: 'grants', label: ['Шетелде магистратура', 'Магистратура за рубежом'], short: ['Магистратура', 'Магистратура'], desc: ['Стипендиялар, университеттер, мерзімдер', 'Стипендии, университеты, сроки'], keys: 'masters магистратура стипендия scholarship chevening daad bolashak болашақ университет university ielts' }),
  m({ id: 'gradintern', view: 'grad-internships', icon: 'globe', hub: 'opportunities', slot: 'sub', in: 'internships', label: ['Шетелде тағылымдама', 'Стажировки за рубежом'], short: ['Шетелде тағылымдама', 'Стажировки за рубежом'], desc: ['Бітіргеннен кейін', 'После выпуска'], keys: 'internship abroad стажировка за рубежом тағылымдама түлек выпускник graduate' }),
  m({ id: 'suggest', view: 'suggest', icon: 'plus', hub: 'opportunities', slot: 'more', label: ['Мүмкіндік ұсыну', 'Предложить возможность'], short: ['Ұсыну', 'Предложить'], desc: ['Байқау не грант таптыңыз ба?', 'Нашли конкурс или грант?'], keys: 'ұсыну предложить suggest' }),
  m({ id: 'alerts', view: 'alerts', icon: 'bell', hub: 'opportunities', slot: 'sub', in: 'applications', flags: ['alerts'], label: ['Сақталған іздеулер', 'Сохранённые поиски'], desc: ['Жаңа сәйкестік туралы хабар', 'Уведомления о новых совпадениях'], keys: 'alert подписка saved search іздеу поиск' }),
  m({ id: 'hackathons', view: 'opps:events?t=hackathons', icon: 'bolt', hub: 'opportunities', slot: 'sub', in: 'events', section: 'events', tab: 'hackathons', label: ['Хакатондар', 'Хакатоны'], desc: ['Командалық жарыстар', 'Командные соревнования'], keys: 'hackathon хакатон' }),
  m({ id: 'fairs', view: 'opps:events?t=conf', icon: 'building', hub: 'opportunities', slot: 'sub', in: 'events', section: 'events', tab: 'conf', flags: ['events', 'fairs'], label: ['Мансап жәрмеңкелері', 'Ярмарки вакансий'], desc: ['Стендтер мен жұмыс берушілер', 'Стенды и работодатели'], keys: 'fair ярмарка жәрмеңке' }),

  /* ---------- Оқу ---------- */
  m({ id: 'timetable', view: 'timetable', icon: 'timetable', hub: 'learn', label: ['Сабақ кестесі', 'Расписание занятий'], short: ['Кесте', 'Расписание'], desc: ['Апталық сабақтар', 'Пары на неделю'], keys: 'schedule расписание кесте пара' }),
  m({ id: 'grades', view: 'grades', icon: 'grades', hub: 'learn', label: ['Бағалар', 'Оценки'], desc: ['РК, емтихан, қатыспау', 'РК, экзамены, пропуски'], keys: 'grade оценка баға рк рейтинг' }),
  m({ id: 'tools', view: 'tools', icon: 'book', hub: 'learn', label: ['Оқу құралдары', 'Учебные инструменты'], short: ['Оқу құралы', 'Инструменты'], desc: ['Конспектілер, карточкалар, қайталау, файлдан оқу', 'Конспекты, карточки, повторение, учёба по файлам'], keys: 'tools инструменты құрал конспект карточка повтор материал файл notes cards review flashcard оқу материалдары учебные материалы емтиханға дайындық подготовка к экзамену exam' }),
  m({ id: 'ai', view: 'ai', icon: 'spark', hub: 'learn', label: ['ЖИ көмекші', 'AI-помощник'], short: ['ЖИ көмекші', 'AI-помощник'], desc: ['Түйіндеме, сұхбат, емтихан', 'Резюме, собеседование, экзамен'], keys: 'ai жи ии чат chat gpt' }),
  m({ id: 'group', view: 'group', icon: 'users', hub: 'learn', flags: ['groups'], label: ['Менің тобым', 'Моя группа'], short: ['Тобым', 'Группа'], desc: ['Топ кестесі мен хабарландырулар', 'Расписание группы и объявления'], keys: 'group группа топ староста' }),
  m({ id: 'journey', view: 'journey', icon: 'map', hub: 'learn', label: ['Менің жолым', 'Мой путь'], short: ['Менің жолым', 'Мой путь'], desc: ['Студенттік жол мен даму жоспары', 'Путь студента и план развития'], keys: 'journey путь жол roadmap work and travel мобильность магистратура курс студенттік жол студенческий путь даму жоспары план развития мақсат my path' }),
  m({ id: 'subjects', view: 'subjects', icon: 'layers', hub: 'learn', label: ['Пәндер', 'Предметы'], desc: ['Пән бойынша бәрі бір жерде', 'Всё по предмету в одном месте'], keys: 'subject предмет дисциплина' }),
  m({ id: 'calendar', view: 'calendar', icon: 'calendar', hub: 'learn', label: ['Күнтізбе мен тапсырмалар', 'Календарь и задания'], short: ['Күнтізбе', 'Календарь'], desc: ['Мерзімдер, үй жұмысы, іс-шаралар', 'Сроки, домашка и события'], keys: 'calendar календарь дедлайн deadline assignment task задание задача тапсырма тапсырмалар күнтізбе' }),
  m({ id: 'sim', view: 'sim', icon: 'grades', hub: 'learn', slot: 'more', flags: ['examsim'], label: ['Емтихан симуляторлары', 'Симуляторы экзаменов'], desc: ['SAT және IELTS сынақ тесттері', 'Пробные тесты SAT и IELTS'], keys: 'sat ielts mock exam simulator сынақ пробный тест симулятор емтихан экзамен' }),
  m({ id: 'quiz', view: 'quiz', icon: 'cards', hub: 'learn', slot: 'more', flags: ['quiz'], label: ['Квиздер', 'Квизы'], desc: ['Өзіңді тексер', 'Проверь себя'], keys: 'quiz квиз тест test' }),
  m({ id: 'qa', view: 'qa', icon: 'qa', hub: 'learn', slot: 'more', flags: ['courseqa'], label: ['Сұрақ-жауап', 'Вопросы и ответы'], desc: ['Пән бойынша сұрақтар', 'Вопросы по предметам'], keys: 'question вопрос сұрақ' }),
  m({ id: 'useful', view: 'useful', icon: 'folder', hub: 'learn', slot: 'more', label: ['Кітапхана мен материалдар', 'Библиотека и материалы'], short: ['Кітапхана', 'Библиотека'], desc: ['Файлдар кітапханасы, IELTS, SAT, түсу, шәкіртақы', 'Библиотека файлов, IELTS, SAT, поступление, стипендии'], keys: 'useful пайдалы материалдар полезные материалы library кітапхана библиотека материал пайдалы полезные ielts sat toefl gre nuet daad erasmus europass scholar материалы resources' }),
  m({ id: 'gpa', view: 'gpa', icon: 'calc', hub: 'learn', slot: 'sub', in: 'grades', label: ['GPA калькулятор', 'Калькулятор GPA'], desc: ['Сессиядан кейінгі GPA', 'GPA после сессии'], keys: 'gpa калькулятор симулятор what-if что если пересдача цель gpa calculator simulator retake target' }),
  m({ id: 'notes', view: 'notes', icon: 'edit', hub: 'learn', slot: 'sub', in: 'tools', label: ['Конспектілер', 'Конспекты'], desc: ['Дәріс жазбалары', 'Записи лекций'], keys: 'note конспект жазба' }),
  m({ id: 'cards', view: 'cards', icon: 'cards', hub: 'learn', slot: 'sub', in: 'tools', label: ['Карточкалар', 'Карточки'], desc: ['Аралық қайталау', 'Интервальное повторение'], keys: 'flashcard карточка' }),
  m({ id: 'focus', view: 'focus', icon: 'clock', hub: 'learn', slot: 'more', flags: ['focus'], label: ['Фокус', 'Фокус'], desc: ['Таймер: 25 + 5, 50 + 10 немесе өз уақытың', 'Таймер: 25 + 5, 50 + 10 или своё время'], keys: 'focus фокус pomodoro помодоро таймер timer концентрация зейін оқу уақыты время учёбы study time' }),
  m({ id: 'review', view: 'review', icon: 'sync', hub: 'learn', slot: 'sub', in: 'tools', label: ['Қайталау', 'Повторение'], desc: ['Бүгінгі карточкалар', 'Карточки на сегодня'], keys: 'review повтор' }),
  m({ id: 'studyfiles', view: 'notes?files=1', icon: 'file', hub: 'learn', slot: 'sub', in: 'tools', flags: ['studyai', 'quiz'], label: ['Файлдан оқу', 'Учёба по файлам'], short: ['Файлдан оқу', 'По файлам'], desc: ['Карточка, конспект, квиз файлдан', 'Карточки, конспект, квиз из файла'], keys: 'pdf файл file конспект summary карточка' }),
  m({ id: 'mybooks', view: 'tools?t=books', icon: 'book', hub: 'learn', slot: 'sub', in: 'tools', flags: ['reader'], label: ['Менің кітаптарым', 'Мои книги'], desc: ['Ашылған кітаптар, соңғы бет', 'Открытые книги, последняя страница'], keys: 'book книга кітап pdf reader читалка оқу read' }),

  /* ---------- Кампус ---------- */
  m({ id: 'services', view: 'services', icon: 'building', hub: 'campus-life', label: ['Университет қызметтері', 'Услуги университета'], short: ['Қызметтер', 'Услуги'], desc: ['Анықтама, оқу ақысы, түсу', 'Справки, оплата, поступление'], keys: 'service услуга анықтама справка' }),
  m({ id: 'map', view: 'map', icon: 'map', hub: 'campus-life', label: ['Кампус картасы', 'Карта кампуса'], short: ['Карта', 'Карта'], desc: ['Ғимараттар мен аудиториялар', 'Корпуса и аудитории'], keys: 'map карта аудитория корпус' }),
  m({ id: 'clubs', view: 'clubs', icon: 'sport', hub: 'campus-life', flags: ['clubs'], label: ['Клубтар', 'Клубы'], desc: ['Қызығушылық бойынша', 'По интересам'], keys: 'club клуб' }),
  m({ id: 'campus', view: 'campus', icon: 'megaphone', hub: 'campus-life', flags: ['campus'], label: ['Университет жаңалықтары', 'Новости университета'], short: ['Жаңалықтар', 'Новости вуза'], desc: ['Университет ағыны, сауалнамалар, ресми хабарлар', 'Лента вуза, опросы, официальные объявления'], keys: 'feed лента ағын кампус кампус сұрақтары вопросы кампуса ресми хабарландырулар официальные объявления announcement объявление хабарландыру university news' }),
  m({ id: 'social', view: 'feed', icon: 'chat', hub: 'campus-life', social: true, label: ['Студент ағыны', 'Студенческая лента'], short: ['Ағын', 'Лента'], desc: ['Гранттар, тағылымдама, сұрақтар: жазыңыз, талқылаңыз', 'Гранты, стажировки, вопросы: пишите, обсуждайте'], keys: 'social лента ағын пост post жазба пікір комментарий reddit threads қауымдастық сообщество community' }),
  m({ id: 'feedback', view: 'feedback', icon: 'feedback', hub: 'campus-life', flags: ['feedback'], label: ['Ұсыныс және шағым', 'Предложения и жалобы'], short: ['Ұсыныс, шағым', 'Жалобы'], desc: ['Анонимді түрде', 'Анонимно'], keys: 'feedback жалоба шағым' }),
  m({ id: 'cafe', view: 'cafe', icon: 'cup', hub: 'campus-life', slot: 'more', flags: ['cafe'], label: ['Кофехана', 'Кофейня'], desc: ['Алдын ала тапсырыс', 'Предзаказ'], keys: 'cafe кофе coffee асхана столовая' }),
  m({ id: 'coworking', view: 'coworking', icon: 'users', hub: 'campus-life', slot: 'more', flags: ['coworking'], label: ['Коворкинг', 'Коворкинг'], desc: ['Орынды брондау', 'Бронь места'], keys: 'coworking коворкинг бронь брондау орын место seat desk study space оқу кеңістігі' }),
  m({ id: 'print', view: 'print', icon: 'printer', hub: 'campus-life', slot: 'more', flags: ['print'], label: ['Полиграфия', 'Полиграфия'], desc: ['Басып шығару, көшірме', 'Печать, копии'], keys: 'print печать басып шығару принтер' }),
  m({ id: 'lostfound', view: 'lostfound', icon: 'lostfound', hub: 'campus-life', slot: 'more', flags: ['lostfound'], label: ['Табылған заттар', 'Бюро находок'], short: ['Табылғандар', 'Находки'], desc: ['Жоғалды не табылды', 'Потеряли или нашли'], keys: 'lost found находка потеря' }),
  m({ id: 'market', view: 'market', icon: 'gift', hub: 'campus-life', slot: 'more', flags: ['market'], label: ['Тегін заттар', 'Отдам даром'], desc: ['Беру және алу', 'Отдать и забрать'], keys: 'market отдам даром тегін free' }),
  m({ id: 'roommates', view: 'roommates', icon: 'bed', hub: 'campus-life', slot: 'more', flags: ['roommates'], label: ['Пәтерлес', 'Соседи по жилью'], short: ['Пәтерлес', 'Соседи'], desc: ['Бөлме не көрші іздеу', 'Комната или сосед'], keys: 'roommate сосед пәтер квартира жатақхана общежитие' }),
  m({ id: 'wellbeing', view: 'wellbeing', icon: 'health', hub: 'campus-life', slot: 'more', flags: ['wellbeing'], label: ['Психологиялық қолдау', 'Психологическая поддержка'], short: ['Психолог', 'Психолог'], desc: ['Психолог, қолдау', 'Психолог, поддержка'], keys: 'wellbeing психолог стресс әл-ауқат благополучие mental health support' }),
  m({ id: 'near', view: 'map:near', icon: 'pin', hub: 'campus-life', slot: 'sub', in: 'map', label: ['Жақын маңда', 'Рядом с кампусом'], desc: ['Тамақ, дәріхана, көлік', 'Еда, аптека, транспорт'], keys: 'near рядом жақын' }),
  m({ id: 'surveys', view: 'surveys', icon: 'survey', hub: 'campus-life', slot: 'sub', in: 'feedback', flags: ['surveys'], label: ['Сауалнамалар', 'Опросы'], desc: ['Студент дауысы', 'Голос студентов'], keys: 'survey опрос сауалнама voice дауыс голос' }),

  /* ---------- Мен ---------- */
  m({ id: 'edit', view: 'edit', icon: 'user', hub: 'profile', label: ['Жеке ақпарат', 'Личные данные'], short: ['Жеке ақпарат', 'Личные данные'], desc: ['Факультет, курс, байланыс', 'Факультет, курс, контакты'], keys: 'profile профиль' }),
  m({ id: 'platonus', view: 'grades?t=platonus', icon: 'chart', hub: 'profile', platonus: true, label: ['Platonus', 'Platonus'], desc: ['Ресми бағалар, транскрипт, анықтамалар', 'Официальные оценки, транскрипт, справки'], keys: 'platonus платонус транскрипт transcript' }),
  m({ id: 'portfolio', view: 'portfolio', icon: 'award', hub: 'profile', label: ['Жетістіктер', 'Достижения'], desc: ['Сертификаттар мен портфолио', 'Сертификаты и портфолио'], keys: 'portfolio certificate сертификат портфолио' }),
  m({ id: 'saved', view: 'saved', icon: 'bookmark', hub: 'profile', label: ['Сақталғандар', 'Сохранённое'], short: ['Сақталған', 'Сохранённое'], desc: ['Белгіленген мүмкіндіктер', 'Отмеченные возможности'], keys: 'saved сохран избранное' }),
  m({ id: 'notif', view: 'notif', icon: 'bell', hub: 'profile', label: ['Хабарламалар', 'Уведомления'], short: ['Хабарлар', 'Уведомления'], desc: ['Мерзімдер мен хаттар', 'Сроки и сообщения'], keys: 'inbox notification уведомление' }),
  m({ id: 'settings', view: 'settings', icon: 'gear', hub: 'profile', label: ['Параметрлер', 'Параметры'], desc: ['Тіл, тақырып, деректер', 'Язык, тема, данные'], keys: 'settings настройки тіл язык тема' }),
  m({ id: 'points', view: 'points', icon: 'trophy', hub: 'profile', slot: 'sub', in: 'portfolio', flags: ['points'], label: ['Ұпай', 'Баллы'], desc: ['XP, серия, сыйлықтар', 'XP, серия, награды'], keys: 'points xp баллы ұпай streak серия' }),
  m({ id: 'mine', view: 'mine', icon: 'history', hub: 'profile', slot: 'sub', in: 'settings', label: ['Іс-әрекет тарихы', 'История действий'], desc: ['Не істедіңіз', 'Что вы делали'], keys: 'history история' }),
  // «Анықтама мен құжаттар»: /certificates (the Platonus list and form, or its connect prompt) and /docs as its two tabs (lib/pages.ts)
  m({ id: 'certificates', view: 'certificates', icon: 'file', hub: 'campus-life', slot: 'sub', in: 'services', label: ['Анықтама мен құжаттар', 'Справки и документы'], desc: ['Platonus арқылы анықтама, өтінімдер күйі, құжаттар', 'Справка через Platonus, статус заявок, документы'], keys: 'справка анықтама certificate platonus по месту требования pdf document документ құжаттарым мои документы құжаттар мен анықтамалар документы и справки' }),
  m({ id: 'verify', view: 'profile', icon: 'badge', hub: 'profile', slot: 'sub', in: 'edit', flags: ['verify'], searchOnly: true, label: ['Студент мәртебесі', 'Статус студента'], desc: ['Растау және студент картасы', 'Подтверждение и студенческая карта'], keys: 'verify верификация растау карта card студенттік студенческий' }),
  m({ id: 'privacy', view: 'privacy', icon: 'shield', hub: 'profile', label: ['Құпиялылық', 'Конфиденциальность'], desc: ['Деректер қалай сақталады', 'Как хранятся данные'], keys: 'privacy приватность' }),
  m({ id: 'admin', view: 'admin', icon: 'dashboard', hub: 'profile', slot: 'console', console: true, label: ['Басқару панелі', 'Панель управления'], short: ['Басқару', 'Управление'], desc: ['Модерация және контент', 'Модерация и контент'], keys: 'admin админ' }),
];

const byId = new Map(MODULES.map(x => [x.id, x]));

/** ids of modules that were merged into another entry (menu cleanup 2026-11-27): a saved pin, a recent or a link by
    the old id still finds the entry that took its place */
export const MODULE_ALIASES: Record<string, string> = {
  assignments: 'calendar', mydocs: 'certificates', docs: 'certificates', materials: 'tools', roadmap: 'journey', announcements: 'campus',
};
/** the old screens that have no module of their own any more, and the entry that holds them ('announcements' lives in «Университет жаңалықтары») */
const VIEW_ALIASES: Record<string, string> = { announcements: 'campus' };

export const moduleById = (id: string) => byId.get(id) ?? byId.get(MODULE_ALIASES[id] ?? '');

/** the entry that holds a screen which is a tab of a page or an old merged screen ('docs' -> «Анықтама мен құжаттар»,
    'roadmap' -> «Менің жолым», 'exam' -> «Оқу құралдары»); undefined when the screen is not one of those */
export function moduleHoldingView(name: string): NavModule | undefined {
  const page = pageOfView(name);
  return (page && byId.get(page.id)) || byId.get(VIEW_ALIASES[name] ?? '');
}

/** the old 19-item menu plus the 11 modules no menu reached (UX audit 2026-11-14): each must stay reachable */
export const LEGACY_DESTINATIONS = [
  'opps:jobs', 'opps:intern', 'opps:events', 'opps:courses', 'bonus',
  'materials', 'ai', 'quiz', 'roadmap', 'timetable', 'qa',
  'services', 'map', 'cafe', 'print', 'lostfound', 'campus',
  'saved', 'settings', 'feedback', 'admin',
  'clubs', 'mentors', 'ambassador', 'roommates', 'wellbeing', 'surveys', 'market', 'grades', 'notes', 'subjects', 'applications',
] as const;

/** the module's switches are on and the viewer may use it (search: empty content does not hide it) */
export function moduleOn(x: NavModule, c: NavCtx): boolean {
  // the entry of a page with tabs is on while any of its tabs is (the tabs' switches are independent of each other)
  const page = pageOfModule(x.id);
  if (page ? !visiblePageTabs(page, { features: c.features, signedIn: !!c.signedIn }).length : x.flags && !x.flags.every(f => c.features[f])) return false;
  if (x.console && !c.console) return false;
  if (x.platonus && !c.platonus) return false;
  if (x.social && !c.social) return false;
  if (x.unless && c.features[x.unless]) return false;
  return true;
}

/** shown in hubs and the sidebar: on, and not known to be empty */
export function moduleShown(x: NavModule, c: NavCtx): boolean {
  if (!moduleOn(x, c)) return false;
  const d = c.sections;
  if (x.section && d && !d.loading) {
    if (x.tab) {
      if (!visibleTabs(x.section, d).some(t => t.id === x.tab)) return false;
      if (tabCount(x.section, x.tab, d) === 0) return false;
    } else if (!sectionShown(x.section, d)) return false;
  }
  return true;
}

/** how many items a section module holds (null: not countable, or the feed is still loading) */
export function moduleCount(x: NavModule, c: NavCtx): number | null {
  const d = c.sections;
  if (!x.section || !d || d.loading) return null;
  return x.tab ? tabCount(x.section, x.tab, d) : sectionCount(x.section, d);
}

/** a hub's menu: the primary items (at most 6, academic first), the «Тағы» group, and the console entry (shown apart);
    anything switched off or empty is left out of all three */
export function hubMenu(hub: HubId, c: NavCtx): { primary: NavModule[]; more: NavModule[]; console: NavModule[] } {
  const shown = MODULES.filter(x => x.hub === hub && !x.searchOnly && moduleShown(x, c));
  return {
    primary: shown.filter(x => !x.slot),
    more: shown.filter(x => x.slot === 'more'),
    console: shown.filter(x => x.slot === 'console'),
  };
}

/** the primary list and the «Тағы» group of a hub as segments, empty ones left out (the console entry is not in them) */
export function hubSections(hub: HubId, c: NavCtx): { id: string; label: Pair; items: NavModule[] }[] {
  const h = hubById(hub);
  if (!h) return [];
  const m = hubMenu(hub, c);
  return [{ id: 'main', label: h.label, items: m.primary }, { id: 'more', label: MORE_LABEL, items: m.more }].filter(s => s.items.length > 0);
}

/** the module whose menu entry lights up for a module that lives inside its page (a note -> «Оқу құралдары») */
export function menuModule(x: NavModule): NavModule {
  return (x.slot === 'sub' && x.in && moduleById(x.in)) || x;
}

const norm = (s: string) => s.toLowerCase().replace(/ё/g, 'е');

/** «Бөлімдер» results of search: every word of the query in the module's names, description or keywords (both
    languages, so a Russian word finds a module in the Kazakh UI too); best matches (the name starts with it) first */
export function searchModules(q: string, c: NavCtx): NavModule[] {
  const words = norm(q).trim().split(/\s+/).filter(Boolean);
  if (!words.length) return [];
  const hits = MODULES.filter(x => moduleOn(x, c)).map(x => {
    const names = norm(x.label.join(' '));
    const hay = [names, norm(x.desc.join(' ')), norm(x.keys ?? ''), x.id].join(' ');
    if (!words.every(w => hay.includes(w))) return null;
    const score = words.every(w => names.split(/\s+/).some(n => n.startsWith(w))) ? 0 : 1;
    return { x, score };
  }).filter((h): h is { x: NavModule; score: number } => !!h);
  return hits.sort((a, b) => a.score - b.score).map(h => h.x);
}

/* ---------- which tab lights up ---------- */

/** the tab a module belongs to: «ЖИ» its own tab, «Оқу» its tab, the profile modules none (they open from the header
    avatar; the shell keeps the tab they were opened from), the rest «Барлығы» */
export function tabOfModule(x: NavModule): TabId | '' {
  if (x.id === 'ai') return 'ai';
  if (x.hub === 'learn') return 'learn';
  if (x.hub === 'profile') return '';
  return 'all';
}

/** the tab of a view name ('opps' -> Барлығы, 'timetable' -> Оқу); '' when the screen belongs to no tab */
const EXTRA_TAB: Record<string, TabId> = {
  home: 'home', read: 'learn', search: 'all', opportunities: 'all', 'campus-life': 'all',
  opps: 'all', bonus: 'all', job: 'all', opp: 'all', event: 'all',
  booth: 'all', match: 'ai', checkin: 'all',
  chat: 'ai', resume: 'ai', interview: 'ai', exam: 'ai', plan: 'ai', deck: 'learn', study: 'ai',
  club: 'all', voice: 'all', v: 'all', doc: 'all', pay: 'all', admission: 'all',
};
export function tabOfView(name: string): TabId | '' {
  return moduleTab(name) || EXTRA_TAB[name] || '';
}
/** the tab of the module that owns this view name ('timetable' -> Оқу); '' for shared screens (a job, search, AI tools) */
export function moduleTab(name: string): TabId | '' {
  if ((TAB_IDS as string[]).includes(name)) return name as TabId;
  if (name === 'opportunities' || name === 'campus-life' || name === 'opps' || name === 'bonus') return 'all';
  if (name === 'profile') return '';
  const hit = MODULES.find(x => !x.searchOnly && x.view.split(/[:?]/)[0] === name) ?? moduleHoldingView(name);
  return hit ? tabOfModule(hit) : '';
}

/* ---------- grids: «Барлығы», «Оқу», pins and recents ---------- */

/** the name on a grid tile */
export const tileLabel = (x: NavModule): Pair => x.short ?? x.label;

/** «Барлық қызметтер»: every category with the modules it lists (the primary list, «Тағы» and the console entry; a
    module that lives inside another page is reached through that page and found by search) */
export function allSections(c: NavCtx): { hub: Hub; items: NavModule[] }[] {
  return HUBS.map(hub => {
    const m = hubMenu(hub.id, c);
    return { hub, items: [...m.primary, ...m.more, ...m.console] };
  }).filter(s => s.items.length > 0);
}

/** the «Оқу» tab: the academic core as tiles, the study tools as a row of shortcuts, the rest as a short list.
    «ЖИ көмекші» is a tab of its own, so it is not repeated here. */
export const LEARN_MAIN = ['timetable', 'grades', 'tools', 'subjects', 'calendar', 'group', 'journey'];
export const LEARN_TOOLS = ['notes', 'cards', 'review', 'focus', 'studyfiles', 'quiz'];
export function learnLayout(c: NavCtx): { main: NavModule[]; tools: NavModule[]; more: NavModule[] } {
  const pick = (ids: string[]) => ids.map(id => moduleById(id)).filter((x): x is NavModule => !!x && moduleShown(x, c));
  const taken = new Set([...LEARN_MAIN, ...LEARN_TOOLS, 'ai']);
  return {
    main: pick(LEARN_MAIN),
    tools: pick(LEARN_TOOLS),
    more: MODULES.filter(x => x.hub === 'learn' && !x.slot && !taken.has(x.id) && moduleShown(x, c))
      .concat(MODULES.filter(x => x.hub === 'learn' && x.slot === 'more' && !taken.has(x.id) && moduleShown(x, c))),
  };
}

/** the module a screen is (for «Соңғы ашылғандар»): the exact view, else the entry whose page holds it;
    a tab or a screen that is no module gives undefined */
export function moduleOfView(v: string): NavModule | undefined {
  const name = v.split(/[:?]/)[0];
  if ((TAB_IDS as string[]).includes(name) || name === 'profile' || name === 'opportunities' || name === 'campus-life') return undefined;
  return MODULES.find(x => !x.searchOnly && x.view === v) ?? MODULES.find(x => !x.searchOnly && x.view === name) ?? moduleHoldingView(name);
}
