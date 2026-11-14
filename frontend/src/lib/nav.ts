/* The information architecture: five tabs — Басты · Мүмкіндіктер · Оқу · Кампус · Мен — and
   every module of the app filed under exactly one of them, in a segment of that tab's hub page. The phone tab bar,
   the hub pages, the laptop sidebar, the «Бөлімдер» results of «Іздеу» and the «which tab lights up» rule all read
   this one list, so a module is never reachable from one place and missing from another.
   A module switched off by its FEATURE_* flag is hidden everywhere; a module with no content right now (no jobs,
   no discounts) is hidden from the hubs and the sidebar but still found by search. Pure: no React. */
import type { FeatureName } from '@/lib/config';
import type { IconName } from '@/lib/icons';
import { sectionCount, sectionShown, tabCount, visibleTabs, type SectionData, type SectionId } from '@/lib/sections';

export type Pair = [string, string];
export type HubId = 'home' | 'opportunities' | 'learn' | 'campus-life' | 'profile';

export interface Hub { id: HubId; label: Pair; icon: IconName; segs: { id: string; label: Pair }[] }

/** the five tabs, in the tab bar's order; each id is also the hub's view id (lib/routes.ts) */
export const HUBS: Hub[] = [
  { id: 'home', label: ['Басты', 'Главная'], icon: 'home', segs: [] },
  {
    id: 'opportunities', label: ['Мүмкіндіктер', 'Возможности'], icon: 'briefcase',
    segs: [
      { id: 'career', label: ['Мансап', 'Карьера'] },
      { id: 'grants', label: ['Гранттар мен курстар', 'Гранты и курсы'] },
      { id: 'events', label: ['Іс-шаралар', 'Мероприятия'] },
    ],
  },
  {
    id: 'learn', label: ['Оқу', 'Учёба'], icon: 'cap',
    segs: [
      { id: 'week', label: ['Кесте', 'Расписание'] },
      { id: 'marks', label: ['Пәндер мен бағалар', 'Предметы и оценки'] },
      { id: 'tools', label: ['ЖИ және дайындық', 'ИИ и подготовка'] },
    ],
  },
  {
    id: 'campus-life', label: ['Кампус', 'Кампус'], icon: 'building',
    segs: [
      { id: 'community', label: ['Қауымдастық', 'Сообщество'] },
      { id: 'places', label: ['Орындар мен қызметтер', 'Места и сервисы'] },
      { id: 'help', label: ['Көмек және дауыс', 'Помощь и голос'] },
    ],
  },
  {
    id: 'profile', label: ['Мен', 'Я'], icon: 'user',
    segs: [
      { id: 'progress', label: ['Прогресім', 'Мой прогресс'] },
      { id: 'mine', label: ['Менікі', 'Моё'] },
      { id: 'account', label: ['Аккаунт', 'Аккаунт'] },
    ],
  },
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
}

export interface NavModule {
  /** stable id (tests, analytics) */
  id: string;
  /** the view it opens (lib/routes.ts pathOf) */
  view: string;
  icon: IconName;
  label: Pair;
  desc: Pair;
  hub: Exclude<HubId, 'home'>;
  seg: string;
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
  /** «Тапсырмалар»: the calendar opened on its tasks view */
  calView?: 'tasks';
  /** found by search only: the hub page itself already shows it (the verification block on «Мен») */
  searchOnly?: boolean;
}

const m = (x: NavModule) => x;

export const MODULES: NavModule[] = [
  /* ---------- Мүмкіндіктер ---------- */
  m({ id: 'jobs', view: 'opps:jobs', icon: 'briefcase', hub: 'opportunities', seg: 'career', section: 'jobs', label: ['Жұмыс', 'Работа'], desc: ['Қосымша жұмыс, жастар практикасы', 'Подработка, молодёжная практика'], keys: 'вакансия vacancy job подработка' }),
  m({ id: 'internships', view: 'opps:intern', icon: 'globe', hub: 'opportunities', seg: 'career', section: 'intern', label: ['Тағылымдама', 'Стажировки'], desc: ['Компаниялар, ұтқырлық, Work & Travel', 'Компании, мобильность, Work & Travel'], keys: 'internship стажер мобильность обмен exchange' }),
  m({ id: 'applications', view: 'applications', icon: 'file', hub: 'opportunities', seg: 'career', label: ['Менің өтінімдерім', 'Мои отклики'], desc: ['Қай кезеңде екенін бақылау', 'Этапы и напоминания'], keys: 'өтінім отклик заявка application' }),
  m({ id: 'alerts', view: 'alerts', icon: 'bell', hub: 'opportunities', seg: 'career', flags: ['alerts'], label: ['Сақталған іздеулер', 'Сохранённые поиски'], desc: ['Жаңа сәйкестік туралы хабар', 'Уведомления о новых совпадениях'], keys: 'alert подписка saved search іздеу поиск' }),
  m({ id: 'mentors', view: 'mentors', icon: 'mentor', hub: 'opportunities', seg: 'career', flags: ['mentors'], label: ['Менторлар', 'Менторы'], desc: ['Тәжірибелі студенттен кеңес', 'Совет от старшекурсника'], keys: 'mentor наставник' }),
  m({ id: 'ambassador', view: 'ambassador', icon: 'flag', hub: 'opportunities', seg: 'career', flags: ['ambassador'], label: ['Амбассадор', 'Амбассадор'], desc: ['SIVA өкілі болу', 'Стать представителем SIVA'], keys: 'ambassador' }),
  m({ id: 'grants', view: 'opps:intern?t=grants', icon: 'award', hub: 'opportunities', seg: 'grants', section: 'intern', tab: 'grants', label: ['Гранттар мен стипендиялар', 'Гранты и стипендии'], desc: ['Оқу мен зерттеуге қаржы', 'Деньги на учёбу и исследования'], keys: 'grant стипендия scholarship грант' }),
  m({ id: 'courses', view: 'opps:courses', icon: 'course', hub: 'opportunities', seg: 'grants', label: ['Курстар', 'Курсы'], desc: ['Тегін онлайн курстар', 'Бесплатные онлайн-курсы'], keys: 'course курс сертификат' }),
  m({ id: 'suggest', view: 'suggest', icon: 'plus', hub: 'opportunities', seg: 'grants', label: ['Мүмкіндік ұсыну', 'Предложить возможность'], desc: ['Байқау не грант таптыңыз ба?', 'Нашли конкурс или грант?'], keys: 'ұсыну предложить suggest' }),
  m({ id: 'events', view: 'opps:events', icon: 'ticket', hub: 'opportunities', seg: 'events', section: 'events', label: ['Іс-шаралар', 'Мероприятия'], desc: ['Байқаулар, конференциялар', 'Конкурсы, конференции'], keys: 'event ивент конкурс конференция форум' }),
  m({ id: 'hackathons', view: 'opps:events?t=hackathons', icon: 'bolt', hub: 'opportunities', seg: 'events', section: 'events', tab: 'hackathons', label: ['Хакатондар', 'Хакатоны'], desc: ['Командалық жарыстар', 'Командные соревнования'], keys: 'hackathon хакатон' }),
  m({ id: 'fairs', view: 'opps:events?t=conf', icon: 'building', hub: 'opportunities', seg: 'events', section: 'events', tab: 'conf', flags: ['events', 'fairs'], label: ['Мансап жәрмеңкелері', 'Ярмарки вакансий'], desc: ['Стендтер мен жұмыс берушілер', 'Стенды и работодатели'], keys: 'fair ярмарка жәрмеңке' }),
  m({ id: 'discounts', view: 'bonus', icon: 'tag', hub: 'opportunities', seg: 'events', section: 'deals', label: ['Жеңілдіктер', 'Скидки'], desc: ['Студенттерге арналған', 'Для студентов'], keys: 'discount скидка жеңілдік промокод' }),

  /* ---------- Оқу ---------- */
  m({ id: 'timetable', view: 'timetable', icon: 'timetable', hub: 'learn', seg: 'week', label: ['Сабақ кестесі', 'Расписание занятий'], desc: ['Апталық сабақтар', 'Пары на неделю'], keys: 'schedule расписание кесте пара' }),
  m({ id: 'group', view: 'group', icon: 'users', hub: 'learn', seg: 'week', flags: ['groups'], label: ['Менің тобым', 'Моя группа'], desc: ['Топ кестесі мен хабарландырулар', 'Расписание группы и объявления'], keys: 'group группа топ староста' }),
  m({ id: 'assignments', view: 'calendar', calView: 'tasks', icon: 'check', hub: 'learn', seg: 'week', label: ['Тапсырмалар', 'Задания'], desc: ['Үй жұмысы мен мерзімдер', 'Домашка и сроки'], keys: 'assignment task задание задача дедлайн' }),
  m({ id: 'calendar', view: 'calendar', icon: 'calendar', hub: 'learn', seg: 'week', label: ['Күнтізбе', 'Календарь'], desc: ['Мерзімдер мен іс-шаралар', 'Сроки и события'], keys: 'calendar календарь дедлайн deadline' }),
  m({ id: 'subjects', view: 'subjects', icon: 'book', hub: 'learn', seg: 'marks', label: ['Пәндер', 'Предметы'], desc: ['Пән бойынша бәрі бір жерде', 'Всё по предмету в одном месте'], keys: 'subject предмет дисциплина' }),
  m({ id: 'grades', view: 'grades', icon: 'grades', hub: 'learn', seg: 'marks', label: ['Бағалар', 'Оценки'], desc: ['РК, емтихан, қатыспау', 'РК, экзамены, пропуски'], keys: 'grade оценка баға рк рейтинг' }),
  m({ id: 'gpa', view: 'gpa', icon: 'calc', hub: 'learn', seg: 'marks', label: ['GPA калькулятор', 'Калькулятор GPA'], desc: ['Сессиядан кейінгі GPA', 'GPA после сессии'], keys: 'gpa калькулятор' }),
  m({ id: 'notes', view: 'notes', icon: 'edit', hub: 'learn', seg: 'marks', label: ['Конспектілер', 'Конспекты'], desc: ['Дәріс жазбалары', 'Записи лекций'], keys: 'note конспект жазба' }),
  m({ id: 'studyfiles', view: 'notes?files=1', icon: 'file', hub: 'learn', seg: 'tools', flags: ['studyai', 'quiz'], label: ['Файлдан оқу', 'Учёба по файлам'], desc: ['Карточка, конспект, квиз файлдан', 'Карточки, конспект, квиз из файла'], keys: 'pdf файл file конспект summary карточка' }),
  m({ id: 'materials', view: 'materials', icon: 'folder', hub: 'learn', seg: 'marks', label: ['Оқу материалдары', 'Учебные материалы'], desc: ['Кітаптар мен сілтемелер', 'Книги и ссылки'], keys: 'material материал кітап книга' }),
  m({ id: 'ai', view: 'ai', icon: 'spark', hub: 'learn', seg: 'tools', label: ['ЖИ көмекші', 'AI-помощник'], desc: ['Түйіндеме, сұхбат, емтихан', 'Резюме, собеседование, экзамен'], keys: 'ai жи ии чат chat gpt' }),
  m({ id: 'quiz', view: 'quiz', icon: 'cards', hub: 'learn', seg: 'tools', flags: ['quiz'], label: ['Квиздер', 'Квизы'], desc: ['Өзіңді тексер', 'Проверь себя'], keys: 'quiz квиз тест test' }),
  m({ id: 'cards', view: 'cards', icon: 'cards', hub: 'learn', seg: 'tools', label: ['Карточкалар', 'Карточки'], desc: ['Аралық қайталау', 'Интервальное повторение'], keys: 'flashcard карточка' }),
  m({ id: 'review', view: 'review', icon: 'sync', hub: 'learn', seg: 'tools', label: ['Қайталау', 'Повторение'], desc: ['Бүгінгі карточкалар', 'Карточки на сегодня'], keys: 'review повтор' }),
  m({ id: 'roadmap', view: 'roadmap', icon: 'target', hub: 'learn', seg: 'tools', label: ['Даму жоспары', 'План развития'], desc: ['Қадамдап мақсатқа', 'Шаг за шагом к цели'], keys: 'roadmap план мақсат' }),
  m({ id: 'qa', view: 'qa', icon: 'qa', hub: 'learn', seg: 'tools', flags: ['courseqa'], label: ['Сұрақ-жауап', 'Вопросы и ответы'], desc: ['Пән бойынша сұрақтар', 'Вопросы по предметам'], keys: 'question вопрос сұрақ' }),

  /* ---------- Кампус ---------- */
  m({ id: 'campus', view: 'campus', icon: 'megaphone', hub: 'campus-life', seg: 'community', flags: ['campus'], label: ['Кампус сұрақтары', 'Вопросы кампуса'], desc: ['Университет ағыны мен сауалнамалар', 'Лента вуза и опросы'], keys: 'feed лента ағын кампус' }),
  m({ id: 'clubs', view: 'clubs', icon: 'sport', hub: 'campus-life', seg: 'community', flags: ['clubs'], label: ['Клубтар', 'Клубы'], desc: ['Қызығушылық бойынша', 'По интересам'], keys: 'club клуб' }),
  m({ id: 'announcements', view: 'announcements', icon: 'bell', hub: 'campus-life', seg: 'community', label: ['Ресми хабарландырулар', 'Официальные объявления'], desc: ['Университеттен', 'От университета'], keys: 'announcement объявление хабарландыру' }),
  m({ id: 'market', view: 'market', icon: 'gift', hub: 'campus-life', seg: 'community', flags: ['market'], label: ['Тегін заттар', 'Отдам даром'], desc: ['Беру және алу', 'Отдать и забрать'], keys: 'market отдам даром тегін free' }),
  m({ id: 'roommates', view: 'roommates', icon: 'bed', hub: 'campus-life', seg: 'community', flags: ['roommates'], label: ['Пәтерлес', 'Соседи по жилью'], desc: ['Бөлме не көрші іздеу', 'Комната или сосед'], keys: 'roommate сосед пәтер квартира жатақхана общежитие' }),
  m({ id: 'map', view: 'map', icon: 'map', hub: 'campus-life', seg: 'places', label: ['Кампус картасы', 'Карта кампуса'], desc: ['Ғимараттар мен аудиториялар', 'Корпуса и аудитории'], keys: 'map карта аудитория корпус' }),
  m({ id: 'near', view: 'map:near', icon: 'pin', hub: 'campus-life', seg: 'places', label: ['Жақын маңда', 'Рядом с кампусом'], desc: ['Тамақ, дәріхана, көлік', 'Еда, аптека, транспорт'], keys: 'near рядом жақын' }),
  m({ id: 'cafe', view: 'cafe', icon: 'cup', hub: 'campus-life', seg: 'places', flags: ['cafe'], label: ['Кофехана', 'Кофейня'], desc: ['Алдын ала тапсырыс', 'Предзаказ'], keys: 'cafe кофе coffee асхана столовая' }),
  m({ id: 'print', view: 'print', icon: 'printer', hub: 'campus-life', seg: 'places', flags: ['print'], label: ['Полиграфия', 'Полиграфия'], desc: ['Басып шығару, көшірме', 'Печать, копии'], keys: 'print печать басып шығару принтер' }),
  m({ id: 'lostfound', view: 'lostfound', icon: 'lostfound', hub: 'campus-life', seg: 'places', flags: ['lostfound'], label: ['Табылған заттар', 'Бюро находок'], desc: ['Жоғалды не табылды', 'Потеряли или нашли'], keys: 'lost found находка потеря' }),
  m({ id: 'services', view: 'services', icon: 'building', hub: 'campus-life', seg: 'places', label: ['Университет қызметтері', 'Услуги университета'], desc: ['Анықтама, оқу ақысы, түсу', 'Справки, оплата, поступление'], keys: 'service услуга анықтама справка' }),
  m({ id: 'surveys', view: 'surveys', icon: 'survey', hub: 'campus-life', seg: 'help', flags: ['surveys'], label: ['Сауалнамалар', 'Опросы'], desc: ['Студент дауысы', 'Голос студентов'], keys: 'survey опрос сауалнама voice дауыс голос' }),
  m({ id: 'wellbeing', view: 'wellbeing', icon: 'health', hub: 'campus-life', seg: 'help', flags: ['wellbeing'], label: ['Әл-ауқат', 'Благополучие'], desc: ['Психолог, қолдау', 'Психолог, поддержка'], keys: 'wellbeing психолог стресс' }),
  m({ id: 'feedback', view: 'feedback', icon: 'feedback', hub: 'campus-life', seg: 'help', flags: ['feedback'], label: ['Ұсыныс және шағым', 'Предложения и жалобы'], desc: ['Анонимді түрде', 'Анонимно'], keys: 'feedback жалоба шағым' }),

  /* ---------- Мен ---------- */
  m({ id: 'points', view: 'points', icon: 'trophy', hub: 'profile', seg: 'progress', flags: ['points'], label: ['Ұпай', 'Баллы'], desc: ['XP, серия, сыйлықтар', 'XP, серия, награды'], keys: 'points xp баллы ұпай streak серия' }),
  m({ id: 'portfolio', view: 'portfolio', icon: 'award', hub: 'profile', seg: 'progress', label: ['Жетістіктер', 'Достижения'], desc: ['Сертификаттар мен портфолио', 'Сертификаты и портфолио'], keys: 'portfolio certificate сертификат портфолио' }),
  m({ id: 'saved', view: 'saved', icon: 'bookmark', hub: 'profile', seg: 'mine', label: ['Сақталғандар', 'Сохранённое'], desc: ['Белгіленген мүмкіндіктер', 'Отмеченные возможности'], keys: 'saved сохран избранное' }),
  m({ id: 'mine', view: 'mine', icon: 'history', hub: 'profile', seg: 'mine', label: ['Іс-әрекет тарихы', 'История действий'], desc: ['Не істедіңіз', 'Что вы делали'], keys: 'history история' }),
  m({ id: 'notif', view: 'notif', icon: 'bell', hub: 'profile', seg: 'mine', label: ['Хабарламалар', 'Уведомления'], desc: ['Мерзімдер мен хаттар', 'Сроки и сообщения'], keys: 'inbox notification уведомление' }),
  m({ id: 'mydocs', view: 'docs', icon: 'file', hub: 'profile', seg: 'mine', flags: ['docreq'], label: ['Құжаттарым', 'Мои документы'], desc: ['Анықтамаға өтінім және күйі', 'Заявки на справки и статус'], keys: 'справка анықтама document документ' }),
  m({ id: 'docs', view: 'docs', unless: 'docreq', icon: 'doc', hub: 'profile', seg: 'mine', label: ['Құжаттар мен анықтамалар', 'Документы и справки'], desc: ['Анықтама алу жолы', 'Как получить справку'], keys: 'document документ справка' }),
  m({ id: 'verify', view: 'profile', icon: 'badge', hub: 'profile', seg: 'account', flags: ['verify'], searchOnly: true, label: ['Студент мәртебесі', 'Статус студента'], desc: ['Растау және студент картасы', 'Подтверждение и студенческая карта'], keys: 'verify верификация растау карта card студенттік студенческий' }),
  m({ id: 'edit', view: 'edit', icon: 'user', hub: 'profile', seg: 'account', label: ['Жеке ақпарат', 'Личные данные'], desc: ['Факультет, курс, байланыс', 'Факультет, курс, контакты'], keys: 'profile профиль' }),
  m({ id: 'settings', view: 'settings', icon: 'gear', hub: 'profile', seg: 'account', label: ['Параметрлер', 'Параметры'], desc: ['Тіл, тақырып, деректер', 'Язык, тема, данные'], keys: 'settings настройки тіл язык тема' }),
  m({ id: 'privacy', view: 'privacy', icon: 'shield', hub: 'profile', seg: 'account', label: ['Құпиялылық', 'Конфиденциальность'], desc: ['Деректер қалай сақталады', 'Как хранятся данные'], keys: 'privacy приватность' }),
  m({ id: 'admin', view: 'admin', icon: 'dashboard', hub: 'profile', seg: 'account', console: true, label: ['Басқару панелі', 'Панель управления'], desc: ['Модерация және контент', 'Модерация и контент'], keys: 'admin админ' }),
];

const byId = new Map(MODULES.map(x => [x.id, x]));
export const moduleById = (id: string) => byId.get(id);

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
  if (x.flags && !x.flags.every(f => c.features[f])) return false;
  if (x.console && !c.console) return false;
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

/** a hub's segments with their shown modules; a segment with nothing in it is left out */
export function hubSections(hub: HubId, c: NavCtx): { id: string; label: Pair; items: NavModule[] }[] {
  const h = hubById(hub);
  if (!h) return [];
  return h.segs
    .map(s => ({ id: s.id, label: s.label, items: MODULES.filter(x => x.hub === hub && x.seg === s.id && !x.searchOnly && moduleShown(x, c)) }))
    .filter(s => s.items.length > 0);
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

/** the tab of a view name ('opps' -> Мүмкіндіктер, 'timetable' -> Оқу); '' when the screen belongs to no tab */
const EXTRA_TAB: Record<string, HubId> = {
  home: 'home', search: 'home', opportunities: 'opportunities', learn: 'learn', 'campus-life': 'campus-life', profile: 'profile',
  opps: 'opportunities', bonus: 'opportunities', job: 'opportunities', opp: 'opportunities', event: 'opportunities', suggestions: 'profile',
  booth: 'opportunities', match: 'opportunities', checkin: 'opportunities', organize: 'profile', certificate: 'profile',
  chat: 'learn', resume: 'learn', interview: 'learn', exam: 'learn', plan: 'learn', deck: 'learn', study: 'learn',
  club: 'campus-life', voice: 'campus-life', v: 'campus-life', doc: 'profile', pay: 'campus-life', admission: 'campus-life',
  employer: 'profile', university: 'profile', admin: 'profile',
};
export function tabOfView(name: string): HubId | '' {
  return moduleTab(name) || EXTRA_TAB[name] || '';
}
/** the tab of the module that owns this view name ('timetable' -> Оқу); '' for shared screens (a job, search, AI tools) */
export function moduleTab(name: string): HubId | '' {
  if ((HUB_IDS as string[]).includes(name)) return name as HubId;
  if (name === 'opps' || name === 'bonus') return 'opportunities';
  const hit = MODULES.find(x => !x.searchOnly && x.view.split(/[:?]/)[0] === name);
  return hit ? hit.hub : '';
}
