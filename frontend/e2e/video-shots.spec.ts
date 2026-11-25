import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { test, expect, type Page, type Route } from '@playwright/test';
import { PDFDocument } from 'pdf-lib';
import { config, content as baseContent } from './content';

/* Populated phone screenshots of the student screens for the promo video (mocked API, illustrative data only:
   no real accounts or people). Each screen -> <OUT>/<name>.png (tab bar hidden) + <name>-nav.png (the tab bar),
   and <OUT>/shots.json gets {route, h, nav, mode}. Runs only with VIDEO_SHOTS=1:
     VIDEO_SHOTS=1 npx playwright test e2e/video-shots.spec.ts --project=kk-390 --workers=1 */
test.skip(process.env.VIDEO_SHOTS !== '1', 'video screenshots on demand');
test.use({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 3, isMobile: true, hasTouch: true, colorScheme: 'light', locale: 'kk-KZ' });

const OUT = process.env.VIDEO_SHOTS_OUT || '/home/midoriya/siva-video/public/shots';
const CAP = 2400;

/* ---------- dates (Almaty) ---------- */
const DAY = 86400_000;
const almaty = (ms = Date.now()) => new Date(ms + 5 * 3600_000);
const ymd = (n = 0) => almaty(Date.now() + n * DAY).toISOString().slice(0, 10);
/** an instant n days ahead at hh:mm Almaty */
const at = (n: number, hh: number, mm = 0) => new Date(Date.parse(`${ymd(n)}T00:00:00Z`) + ((hh - 5) * 60 + mm) * 60_000).toISOString();
const ago = (n: number, hh = 10) => at(-n, hh);

/* ---------- content feed ---------- */
const prov = (over: Record<string, unknown> = {}) => ({
  source_url: 'https://kazatu.edu.kz', posted_at: ymd(-3), verified_at: ymd(-1), verified_by: 'SIVA модераторы', contact: {}, is_demo: false,
  deadline: null, city: 'astana', ...over,
});
const L = (kk: string, ru = kk) => ({ kk, ru });
const job = (id: string, title: string, org: string, pay: number, per: 'hour' | 'shift' | 'month', hours: number, sched: string, tags: string[], over: Record<string, unknown> = {}) => ({
  ...prov(), id, title: L(title), org: L(org), pay, per, hours, sched: L(sched), tags, skills: ['comm'], spec: ['all'],
  desc: L('Сабақтан кейінгі икемді кесте, оқуға кедергі жоқ. Алғашқы аптада тәлімгер үйретеді.'), req: [L('2-курстан бастап')],
  apply: L('Сайттағы өтінім арқылы қысқа хат жіберіңіз.'), source: 'employer',
  employer: { name: org, website: 'https://example.kz', about: '', verified: true, verified_at: ymd(-5), verification_meaning: L('БСН мен байланыстар тексерілген') },
  ...over,
});
const opp = (id: string, type: string, title: string, org: string, deadlineIn: number | null, over: Record<string, unknown> = {}) => ({
  ...prov({ deadline: deadlineIn == null ? null : ymd(deadlineIn) }), id, type, funded: true, title: L(title), org: L(org),
  req: { course: 2, gpa: 3 }, spec: ['all'], desc: L('Бағдарлама студенттерге нақты жобада тәжірибе жинауға мүмкіндік береді.'),
  docs: [L('Түйіндеме'), L('Транскрипт'), L('Мотивациялық хат')], steps: [L('Өтінім формасын толтырыңыз'), L('Онлайн сұхбаттан өтіңіз')], ...over,
});
const OPP_ID = 'e2e-intern'; // the server-side fixture knows this id, so /opportunity/<id> renders
const richOpp = opp(OPP_ID, 'company', 'Деректер талдау бойынша жазғы тағылымдама', 'Altyn Data', 18, {
  source: 'feed', source_url: 'https://t.me/astana_students/1842', subtype: undefined,
  desc: L('Сегіз апталық тағылымдама: Python мен SQL арқылы ауыл шаруашылығы деректерін талдау, тәлімгермен апта сайынғы кездесу, соңында жоба қорғау. Үздік қатысушыларға жұмыс ұсынылады.'),
  req: { course: 2, gpa: 3, en: 'B1', skills: ['excel'] },
  contact: { site: 'https://example.kz/internship' },
  feed: {
    category: 'internship', source_id: 'tg-astana-students', source_name: 'Astana Students', original_url: 'https://t.me/astana_students/1842',
    apply_url: 'https://example.kz/internship', event_date: '', online: false, eligibility: '2–4-курс студенттері', funding: 'fully', country: 'Қазақстан',
    reviewed: true, note: L('ЖИ қысқаша мазмұндады, модератор тексерді. Түпнұсқасын қараңыз.'), extra_sources: [{ name: 'Сейфуллин университеті', url: 'https://kazatu.edu.kz' }], confidence: 0.93,
  },
});
const content = {
  ...baseContent,
  jobs: [
    job('job-101', 'Кітапхана көмекшісі', 'Сейфуллин университеті кітапханасы', 1500, 'hour', 3, 'Сабақтан кейін, 15:00–18:00', ['noexp', 'near']),
    job('job-102', 'Бариста (кешкі ауысым)', '«Дән» кофеханасы', 9000, 'shift', 5, 'Аптасына 3 кеш', ['noexp']),
    job('job-103', 'SMM-көмекші', 'Qazaq Agro Tech', 120000, 'month', 4, 'Қашықтан, күніне 4 сағат', ['remote']),
    job('job-104', 'Зертхана лаборанты', 'Агробиотехнология орталығы', 2000, 'hour', 4, 'Сенбі мен жексенбі', ['near']),
    job('job-105', 'Іс-шара волонтері (ақылы)', 'Astana Expo орталығы', 8000, 'shift', 6, 'Демалыс күндері', ['noexp']),
    job('e2e-youth', 'Жастар практикасы: аудан әкімдігі', 'Сарыарқа ауданы әкімдігі', 85000, 'month', 8, 'Толық күн, 6 ай', [], { subtype: 'youthpractice' }),
  ],
  opportunities: [
    richOpp,
    opp('opp-2', 'company', 'Агроном-стажер', 'Qazaq Agro Tech', 9, { funded: true }),
    opp('opp-3', 'company', 'Frontend тағылымдамасы', 'Nomad Soft', 24),
    opp('opp-4', 'grant', 'Студенттік ғылыми жобаларға грант', 'Жас ғалымдар қоры', 12, { subtype: 'scholarship' }),
    opp('opp-5', 'mobility', 'Академиялық ұтқырлық: көктемгі семестр', 'Халықаралық бөлім', 30),
    opp('e2e-wat', 'intl', 'Work and Travel 2027', 'Халықаралық бөлім', null, { subtype: 'workandtravel' }),
    opp('e2e-contest', 'grant', 'AgroTech хакатоны', 'Astana Hub', 6, { subtype: 'competition' }),
  ],
  discounts: [
    { ...prov(), id: 'd1', cat: 'food', pct: '15%', name: L('Кампус асханасы'), what: L('Түскі ас мәзіріне'), cond: L('Студенттік куәлікті кассада көрсетіңіз. Жұмыс күндері 14:00–16:00.') },
    { ...prov(), id: 'd2', cat: 'cinema', pct: '30%', name: L('«Арман» кинотеатры'), what: L('Дүйсенбі–бейсенбі сеанстары'), cond: L('Студенттік куәлік міндетті.') },
    { ...prov(), id: 'd3', cat: 'sport', pct: '20%', name: L('FitLine спорт залы'), what: L('Айлық абонемент'), cond: L('Бір студентке бір абонемент.') },
    { ...prov(), id: 'd4', cat: 'books', pct: '10%', name: L('«Кітап әлемі» дүкені'), what: L('Оқу әдебиеті'), cond: L('Кассада куәлікті көрсетіңіз.') },
    { ...prov(), id: 'd5', cat: 'lang', pct: '25%', name: L('Speak Up тіл орталығы'), what: L('IELTS дайындық курсы'), cond: L('Алғашқы айға.') },
    { ...prov(), id: 'd6', cat: 'cowork', pct: '50%', name: L('Q-Space коворкингі'), what: L('Күндізгі билет'), cond: L('Сессия кезінде.') },
  ],
  events: [
    { id: 601, title_kk: 'Мансап күні 2026', title_ru: null, desc_kk: '20-дан астам жұмыс беруші, түйіндеме тексеру аймағы.', desc_ru: null, cat: 'career', starts_at: at(3, 11), ends_at: at(3, 15), university: 'KATU', place_text: 'Бас корпус, акт залы', building_id: 'b1' },
    { id: 602, title_kk: 'AgroTech хакатоны', title_ru: null, desc_kk: '48 сағат, 4 адамдық командалар.', desc_ru: null, cat: 'hackathon', starts_at: at(6, 10), ends_at: at(7, 18), university: 'KATU', place_text: '4-корпус, 301', building_id: 'b5' },
    { id: 603, title_kk: 'Пікір-сайыс турнирі', title_ru: null, desc_kk: 'Факультетаралық дебат.', desc_ru: null, cat: 'debate', starts_at: at(2, 17), ends_at: at(2, 20), university: 'KATU', place_text: 'Бас корпус, 214', building_id: 'b1' },
    { id: 604, title_kk: 'Волейболдан университет кубогы', title_ru: null, desc_kk: 'Финал ойындары.', desc_ru: null, cat: 'sport', starts_at: at(4, 15), ends_at: at(4, 18), university: 'KATU', place_text: 'Спорт кешені', building_id: null },
    { id: 605, title_kk: 'Python-ға кіріспе: шеберлік сабағы', title_ru: null, desc_kk: 'Ноутбукпен келіңіз.', desc_ru: null, cat: 'workshop', starts_at: at(1, 16), ends_at: at(1, 18), university: 'KATU', place_text: 'IT-орталық, 105', building_id: null },
  ],
  source: 'api', updated_at: ymd(0),
};

/* ---------- the signed-in student ---------- */
const USER = { id: 501, name: 'Аружан Ермекова', role: 'student', lang: 'kk', consentAt: '2026-09-01', isAdult: true, university: 'KATU', faculty: 'IT', course: 2, username: 'aruzhan_e' };
const FEATURES = {
  events: true, ambassador: false, mentors: true, market: true, portfolio: true, b2b: true, quiz: true, points: true, cafe: true, print: true,
  surveys: true, feedback: true, wellbeing: true, lostfound: true, courseqa: true, roommates: true, clubs: true, feeds: true, streak: true, fairs: false,
};

/* ---------- device state (localStorage studenthub.v1 + the notes WAL) ---------- */
const TT = [
  ['Микроэкономика', 'Дәріс', '4-214'], ['Деректер қоры', 'Зертхана', '4-305'], ['Ағылшын тілі', 'Практика', '1-118'],
  ['Статистика', 'Семинар', '4-108'], ['Python бағдарламалау', 'Зертхана', 'IT-105'], ['Философия', 'Дәріс', '1-201'],
];
const timetable = [0, 1, 2, 3, 4].flatMap(wd => [
  { i: (wd * 2) % 6, t: '08:30', end: '09:20' }, { i: (wd * 2 + 1) % 6, t: '09:30', end: '10:20' }, { i: (wd + 3) % 6, t: '11:00', end: '11:50' },
  ...(wd % 2 === 0 ? [{ i: (wd + 4) % 6, t: '13:00', end: '13:50' }] : []),
].map((c, k) => ({ id: `tt${wd}${k}`, name: TT[c.i][0], wd, t: c.t, end: c.end, room: TT[c.i][2], kind: TT[c.i][1] })));
const decks = [
  { id: 'dk1', name: 'Микроэкономика: Сұраныс пен ұсыныс', cards: [
    { q: 'Сұраныс заңы', a: 'Баға өссе, сұраныс көлемі азаяды (басқа жағдайлар өзгермесе)' },
    { q: 'Баға икемділігі', a: 'Сұраныс көлемінің бағаның 1 %-дық өзгерісіне пайыздық жауабы' },
    { q: 'Тепе-теңдік баға', a: 'Сұраныс пен ұсыныс көлемі тең болатын баға' },
    { q: 'Алмастырушы тауар', a: 'Бірінің бағасы өссе, екіншісіне сұраныс артады (шай мен кофе)' },
    { q: 'Тапшылық', a: 'Баға тепе-теңдіктен төмен болғанда сұраныс ұсыныстан асады' },
  ] },
  { id: 'dk2', name: 'Деректер қоры: SQL негіздері', cards: [
    { q: 'PRIMARY KEY', a: 'Кестедегі әр жолды бірегей анықтайтын баған' },
    { q: 'JOIN', a: 'Екі кестені ортақ баған бойынша біріктіру' },
    { q: 'Нормализация', a: 'Қайталануды азайту үшін деректерді кестелерге бөлу' },
    { q: 'INDEX', a: 'Іздеуді жылдамдататын қосымша құрылым' },
  ] },
  { id: 'dk3', name: 'Ағылшын: Academic vocabulary', cards: [
    { q: 'to assess', a: 'бағалау' }, { q: 'evidence', a: 'дәлел, айғақ' }, { q: 'significant', a: 'маңызды, елеулі' },
  ] },
];
const now = Date.now();
const deadlines = [
  { id: 'dl1', title: 'Статистика: СӨЖ №3 тапсыру', date: ymd(2), time: '23:59', note: '', created: now, prio: 'high', done: 0, end: '', place: '', color: 0 },
  { id: 'dl2', title: 'Микроэкономика: аралық бақылау', date: ymd(5), time: '10:00', note: '4-214', created: now, prio: 'high', done: 0, end: '11:00', place: '4-214', color: 1 },
  { id: 'dl3', title: 'Деректер қоры: курстық жоба', date: ymd(9), time: '', note: '', created: now, prio: 'mid', done: 0, end: '', place: '', color: 0 },
  { id: 'dl4', title: 'Дебат клубы', date: ymd(1), time: '18:00', note: '', created: now, prio: 'mid', done: 0, end: '19:30', place: 'Бас корпус, 214', color: 4 },
  { id: 'dl5', title: 'Ағылшын: эссе', date: ymd(-2), time: '', note: '', created: now, prio: 'mid', done: now - DAY, end: '', place: '', color: 0 },
  { id: 'dl6', title: 'Волейбол жаттығуы', date: ymd(3), time: '19:00', note: '', created: now, prio: 'low', done: 0, end: '20:30', place: 'Спорт кешені', color: 6 },
  { id: 'dl7', title: 'Python: зертханалық жұмыс №5', date: ymd(12), time: '13:00', note: '', created: now, prio: 'mid', done: 0, end: '', place: '', color: 0 },
  { id: 'dl8', title: 'Философия: емтихан', date: ymd(16), time: '09:00', note: '', created: now, prio: 'high', done: 0, end: '11:00', place: '1-201', color: 2 },
];
const calendarPins = [
  { ref: 'event:601', kind: 'event', title: L('Мансап күні 2026'), date: ymd(3), time: '11:00', prio: 'mid', done: 0, created: now },
  { ref: `opp:${OPP_ID}`, kind: 'opp', title: L('Деректер талдау бойынша жазғы тағылымдама'), date: ymd(18), time: '', prio: 'high', done: 0, created: now },
];
const STATE = {
  v: 1, lang: 'kk', onboarded: true, theme: 'light', noteSeen: true,
  profile: { name: 'Аружан Ермекова', spec: 'it', course: 2, gpa: 3.62, credits: 64, en: 'B2', city: 'astana', skills: ['excel', 'comm', 'kz', 'python', 'sql'].filter(Boolean),
    exp: 'Университет кітапханасында көмекші (3 ай)', about: 'Деректер талдауы мен ауыл шаруашылығындағы IT-ге қызығамын.', phone: '', email: '' },
  applied: {}, saved: { [`opp:${OPP_ID}`]: now, 'job:job-101': now, 'opp:opp-4': now }, oppDocs: {}, fav: { d1: now }, read: {}, remind: {}, done: {},
  certs: [{ title: 'Elements of AI', org: 'University of Helsinki', date: '2026-06' }, { title: 'IELTS 6.5', org: 'British Council', date: '2026-04' }],
  plans: [], decks, chat: [], gpaPlan: [],
  roadmap: { chosen: ['internship', 'research', 'work_travel'], done: { internship: [0, 1], research: [0] }, activeWeeks: [], pausedWeeks: [] },
  deadlines, calendarPins, timetable, scores: [], applications: [],
};
let nid = 0;
const blk = (t: string, text: string, extra: Record<string, unknown> = {}) => ({ id: 'bk' + (++nid), t, text, ...extra });
const subj = (name: string) => { let h = 5381; for (const ch of name.trim().toLowerCase()) h = (Math.imul(h, 33) ^ ch.codePointAt(0)!) >>> 0; return 's' + h.toString(36); };
const NOTES = [
  { id: 'n1', subject: subj('Микроэкономика'), template: 'cornell', title: 'Сұраныс пен ұсыныс', date: ymd(-1), classT: '08:30', created: now - 2 * DAY, updated: now - 3600_000, blocks: [
    blk('p', 'Сұраныс неге азаяды?', { zone: 'cue' }), blk('p', 'Икемділік деген не?', { zone: 'cue' }),
    blk('p', 'Баға өскенде сұраныс көлемі азаяды, басқа жағдайлар өзгермесе. Бұл — сұраныс заңы.', { zone: 'main' }),
    blk('li', 'Тепе-теңдік: сұраныс = ұсыныс', { zone: 'main' }), blk('li', 'Икемділік: пайыздық жауап', { zone: 'main' }),
    blk('callout', 'ЖИ қорытындысы: Баға мен сұраныс кері байланысты. Нарық тепе-теңдік бағаға ұмтылады, ал икемділік тұтынушылардың бағаға сезімталдығын көрсетеді.', { zone: 'sum' }),
  ] },
  { id: 'n2', subject: subj('Деректер қоры'), template: 'lecture', title: 'SQL: JOIN түрлері', date: ymd(-2), classT: '09:30', created: now - 3 * DAY, updated: now - DAY, blocks: [
    blk('h', 'Негізгі ойлар'), blk('li', 'INNER JOIN — екі кестеде де бар жолдар'), blk('li', 'LEFT JOIN — сол кестенің барлық жолы'),
    blk('h', 'Терминдер'), blk('li', 'PRIMARY KEY — бірегей кілт'), blk('li', 'FOREIGN KEY — басқа кестеге сілтеме'),
    blk('callout', 'ЖИ қорытындысы: JOIN кестелерді ортақ баған арқылы біріктіреді; түрі қай жолдардың нәтижеге кіретінін анықтайды.'),
  ] },
  { id: 'n3', subject: subj('Статистика'), template: 'seminar', title: 'Корреляция және регрессия', date: ymd(-4), classT: '11:00', created: now - 5 * DAY, updated: now - 2 * DAY, blocks: [
    blk('h', 'Тапсырма'), blk('p', 'Екі айнымалы арасындағы байланысты Excel-де есептеу.'),
    blk('h', 'Жоспар'), blk('todo', 'Деректерді жинау', { checked: true }), blk('todo', 'CORREL функциясы', { checked: true }), blk('todo', 'График салу'),
    blk('h', 'Қорытынды'), blk('callout', 'r = 0,82 — күшті оң байланыс.'),
  ] },
  { id: 'n4', subject: subj('Философия'), template: 'lecture', title: 'Әл-Фараби: Қайырымды қала', date: ymd(-6), classT: '13:00', created: now - 7 * DAY, updated: now - 4 * DAY, blocks: [
    blk('h', 'Негізгі ойлар'), blk('li', 'Бақытқа жету — қоғамның басты мақсаты'), blk('li', 'Қала тұрғындары бір-біріне көмектеседі'),
    blk('h', 'Сұрақтар'), blk('todo', 'Платонның «Мемлекет» еңбегімен салыстыру'),
  ] },
];

async function seedDevice(page: Page) {
  await page.addInitScript(({ state, notes }) => {
    try {
      if (!localStorage.getItem('__videoSeeded')) {
        localStorage.setItem('studenthub.v1', JSON.stringify(state));
        localStorage.setItem('studenthub.notes.wal', JSON.stringify(Object.fromEntries(notes.map(n => [n.id, n]))));
        localStorage.setItem('__videoSeeded', '1');
      }
    } catch { /* ignore */ }
  }, { state: STATE, notes: NOTES });
}

/* ---------- API data ---------- */
const points = {
  xp: 1240, level: 6, levelXp: 1100, nextLevelXp: 1500, coins: 86,
  streak: { days: 12, best: 19, freezes: 1, maxFreezes: 2, freezeCost: 20, activeToday: true },
  today: { xp: 35, coins: 6, xpCap: 150, coinsCap: 30 },
  tasks: [
    { id: 'daily_open', xp: 5, coins: 1, perDay: 1, deviceOnly: false, done: 1, week: 6 },
    { id: 'quiz', xp: 10, coins: 2, perDay: 5, deviceOnly: false, done: 2, week: 9 },
    { id: 'event_checkin', xp: 30, coins: 15, perDay: 3, deviceOnly: false, done: 0, week: 2 },
    { id: 'roadmap_step', xp: 5, coins: 0, perDay: 1, perWeek: 3, deviceOnly: true, done: 1, week: 2 },
  ],
  settings: { leaderboardOptOut: false, studyGroup: 'АЖ-24-2' },
  recent: [{ delta: 15, reason: 'event_checkin', createdAt: ago(1) }, { delta: 2, reason: 'quiz', createdAt: ago(0, 9) }, { delta: 1, reason: 'daily_open', createdAt: ago(0, 8) }],
};
const rewards = [
  { id: 7, kind: 'merch', titleKk: 'Университет футболкасы', titleRu: '', descKk: 'M, L өлшемдері', descRu: '', cost: 60, stock: 12, perUserLimit: 1, discountId: null, active: true, mine: 0 },
  { id: 8, kind: 'discount', titleKk: 'Кофеханаға −10 %', titleRu: '', descKk: 'Бас корпустағы кофеханада', descRu: '', cost: 25, stock: 40, perUserLimit: 3, discountId: null, active: true, mine: 1 },
  { id: 9, kind: 'merch', titleKk: 'SIVA стикерпагы', titleRu: '', descKk: '8 стикер', descRu: '', cost: 15, stock: 30, perUserLimit: 2, discountId: null, active: true, mine: 0 },
  { id: 10, kind: 'merch', titleKk: 'Термокесе', titleRu: '', descKk: '350 мл', descRu: '', cost: 120, stock: 5, perUserLimit: 1, discountId: null, active: true, mine: 0 },
];
const cafe = {
  id: 3, nameKk: 'Бас корпус кофеханасы', nameRu: 'Кофейня главного корпуса', building: 'Бас корпус', placeKk: '1-қабат, кіреберіс жанында', placeRu: '1 этаж',
  openTime: '08:00', closeTime: '19:00', openDays: [1, 2, 3, 4, 5, 6], slotMinutes: 10, slotCapacity: 6, leadMinutes: 10,
  active: true, paymentMode: 'both', isDemo: false, openNow: true, payments: ['pickup', 'kaspi'],
};
const cafe2 = { ...cafe, id: 4, nameKk: '4-корпус кофе-пойнты', nameRu: 'Кофе-поинт 4 корпуса', building: '4-корпус', placeKk: '2-қабат, холл', openTime: '08:30', closeTime: '17:00' };
const sizes = (base: number) => [{ id: 'size', nameKk: 'Көлемі', nameRu: 'Объём', required: true, multi: false, choices: [
  { id: 's', nameKk: '250 мл', nameRu: '250 мл', delta: 0 }, { id: 'l', nameKk: '400 мл', nameRu: '400 мл', delta: base }] }];
const item = (id: number, categoryId: number, name: string, desc: string, price: number, opts = false) => ({
  id, cafeId: 3, categoryId, nameKk: name, nameRu: name, descKk: desc, descRu: desc, price, available: true, archived: false, sort: id, options: opts ? sizes(30000) : [],
});
const menu = {
  cafe,
  categories: [{ id: 1, nameKk: 'Кофе', nameRu: 'Кофе', sort: 1, active: true }, { id: 2, nameKk: 'Шай', nameRu: 'Чай', sort: 2, active: true }, { id: 3, nameKk: 'Тағамдар', nameRu: 'Еда', sort: 3, active: true }],
  items: [
    item(11, 1, 'Латте', 'Эспрессо мен сүт', 90000, true), item(12, 1, 'Капучино', 'Сүт көбігімен', 85000, true), item(13, 1, 'Американо', 'Қара кофе', 60000, true),
    item(14, 1, 'Раф ванильді', 'Кілегей, ваниль', 110000, true), item(21, 2, 'Қара шай', 'Сүтпен немесе лимонмен', 30000), item(22, 2, 'Шөп шайы', 'Жалбыз, мелисса', 35000),
    item(31, 3, 'Круассан', 'Жаңа піскен', 60000), item(32, 3, 'Самса', 'Етпен', 45000), item(33, 3, 'Сэндвич', 'Тауық еті, ірімшік', 95000),
  ],
  slots: [10, 20, 30, 40, 50, 60].map((m, i) => ({ at: new Date(Math.ceil(Date.now() / 600_000) * 600_000 + m * 60_000).toISOString(), full: i === 1 })),
};
const shop = {
  id: 4, nameKk: 'Бас корпус полиграфиясы', nameRu: 'Полиграфия главного корпуса', building: 'Бас корпус', placeKk: '1-қабат, 104', placeRu: '1 этаж, 104',
  openTime: '08:30', closeTime: '18:00', openDays: [1, 2, 3, 4, 5, 6], slotMinutes: 15, leadMinutes: 20, minOrder: 0,
  accepts: ['pdf', 'docx', 'xlsx', 'pptx', 'jpg', 'png'], retentionDays: 3, active: true, paymentMode: 'both', noteKk: '', noteRu: '', openNow: true, payments: ['pickup', 'kaspi'],
};
const printSvc = { id: 21, shopId: 4, kind: 'print', nameKk: 'Басып шығару', nameRu: 'Печать', descKk: 'А4, ақ-қара не түсті', descRu: '', online: true, active: true, sort: 0,
  pricing: { sizes: { A4: { bw: 2000, color: 10000, bwDuplex: 1500, colorDuplex: 9000 }, A3: { bw: 4000, color: 20000, bwDuplex: 3500, colorDuplex: 18000 } } } };
const binding = { ...printSvc, id: 22, kind: 'binding', nameKk: 'Түптеу (пружина)', nameRu: 'Переплёт', descKk: '', pricing: { tiers: [{ maxSheets: 100, price: 50000 }, { maxSheets: 250, price: 80000 }] } };
const lamination = { ...printSvc, id: 24, kind: 'lamination', nameKk: 'Ламинация', nameRu: 'Ламинация', descKk: '', pricing: { sizes: { A4: 30000 } } };
const scan = { ...printSvc, id: 23, kind: 'unit', nameKk: 'Сканерлеу', nameRu: 'Сканирование', descKk: '', online: false, pricing: { price: 5000, unitKk: 'бет', unitRu: 'стр.' } };
const catalog = {
  shop, services: [printSvc, binding, scan], goods: [{ id: 31, shopId: 4, nameKk: 'Мөлдір папка', nameRu: 'Папка', price: 30000, inStock: true, archived: false, sort: 0 }, { id: 32, shopId: 4, nameKk: 'Дәптер 48 п.', nameRu: 'Тетрадь', price: 25000, inStock: true, archived: false, sort: 1 }],
  slots: [{ at: at(0, 15) }], limits: { maxFileBytes: 20971520, maxFiles: 5, dailyFiles: 30, dailyBytes: 209715200 },
};
void lamination;
const upload = { id: 91, name: 'Курстық_жоба_Деректер_қоры.pdf', kind: 'pdf', bytes: 1843200, pages: 24, pagesHint: null, jobId: null, createdAt: ago(0), deleted: false, url: '/api/print/files/91?v=1' };
const clubBase = {
  name_ru: null, summary_ru: null, about_kk: null, about_ru: null, university: 'Сейфуллин университеті', room: null, schedule_ru: null, leader_title_ru: null,
  leader_contact: null, leader_contact_public: false, telegram_url: null, instagram_url: null, join_mode: 'request', join_link: null, recruiting: false, status: 'active',
  source_url: 'https://kazatu.edu.kz', verified_at: ymd(-4), leader_title_kk: 'Төраға', building_id: 'b1',
};
const clubs = [
  { ...clubBase, id: 1, name_kk: '«Шырақ» пікір-сайыс клубы', direction: 'debate', room: '214', schedule_kk: 'Сейсенбі, 18:00', summary_kk: 'Қазақ тіліндегі дебат, апта сайын турнир.', recruiting: true, members: 46 },
  { ...clubBase, id: 2, name_kk: 'AgroCode IT клубы', direction: 'it', room: 'IT-105', schedule_kk: 'Бейсенбі, 17:00', summary_kk: 'Python, веб және ауыл шаруашылығына арналған жобалар.', recruiting: true, members: 38, building_id: 'b5' },
  { ...clubBase, id: 3, name_kk: '«Жас ғалым» ғылыми үйірмесі', direction: 'science', schedule_kk: 'Жұма, 15:00', summary_kk: 'Студенттік конференцияға мақала дайындау.', members: 21 },
  { ...clubBase, id: 4, name_kk: '«Сарыарқа» еріктілер тобы', direction: 'volunteer', schedule_kk: 'Сенбі', summary_kk: 'Қайырымдылық акциялары мен қала іс-шаралары.', members: 64 },
  { ...clubBase, id: 5, name_kk: 'Волейбол командасы', direction: 'sport', schedule_kk: 'Дүйсенбі, Сәрсенбі 19:00', summary_kk: 'Университет құрамасы, жаңа ойыншылар қабылданады.', recruiting: true, members: 27 },
  { ...clubBase, id: 6, name_kk: '«Arrow crew» би тобы', direction: 'art', join_mode: 'link', join_link: 'https://t.me/example', summary_kk: 'K-pop, hip-hop, jazz-funk.', members: 33 },
  { ...clubBase, id: 7, name_kk: 'English Speaking Club', direction: 'languages', schedule_kk: 'Сәрсенбі, 16:00', summary_kk: 'Ағылшынша еркін сөйлеу практикасы.', members: 52 },
].map(c => ({ ...c, my: c.id === 2 ? { status: 'member', admin: false } : undefined }));
const lfPost = (id: number, kind: string, category: string, title: string, building: string, room: string, n: number, over: Record<string, unknown> = {}) => ({
  id, kind, category, title, desc: '', building, room, happenedOn: ymd(-n), photo: null, handedTo: '', university: 'KATU', status: 'active', createdAt: ago(n), expiresAt: at(30, 10), mine: false, ...over,
});
const lfPosts = [
  lfPost(7, 'found', 'keys', 'Көк брелокты кілттер', 'b1', '1-305', 0),
  lfPost(8, 'lost', 'electronics', 'Ақ түсті құлаққап (кейсімен)', 'b5', '301', 1),
  lfPost(9, 'found', 'cards', 'Студенттік билет', 'b1', '', 1, { handedTo: 'dean' }),
  lfPost(10, 'found', 'books', 'Статистика оқулығы', 'b3', 'Кітапхана', 2),
  lfPost(11, 'lost', 'clothes', 'Сұр шарф', 'b7', 'Гардероб', 3),
  lfPost(12, 'found', 'bag', 'Қара әмиян', 'b1', 'Асхана', 4, { handedTo: 'security' }),
];
const question = (id: number, subject: string, title: string, answers: number, score: number, n: number, over: Record<string, unknown> = {}) => ({
  id, subject, subjectKey: subject.toLowerCase(), facultyOnly: false, title, body: '', tags: [], anonymous: id % 2 === 0, author: id % 2 ? { name: 'Дана К.' } : null,
  status: 'active', locked: false, lockedReason: null, acceptedAnswerId: answers ? 1 : null, answers, score, voted: false, mine: false, createdAt: ago(n), ...over,
});
const questions = [
  question(12, 'Микроэкономика', 'Икемділік коэффициенті теріс болса нені білдіреді?', 3, 7, 0),
  question(13, 'Деректер қоры', 'LEFT JOIN мен INNER JOIN-ның айырмасы мысалмен?', 2, 5, 1),
  question(14, 'Статистика', 'Excel-де стандартты ауытқуды қалай есептейміз?', 4, 9, 1),
  question(15, 'Python бағдарламалау', 'Тізім мен кортеж (tuple) қашан қолданылады?', 1, 3, 2),
  question(16, 'Философия', 'Әл-Фарабидің «Қайырымды қала» еңбегінің негізгі идеясы?', 0, 2, 3, { acceptedAnswerId: null }),
];
const listing = (id: number, kind: string, housing: string, district: string, min: number, max: number, habits: string[], about: string, gender: string, n: number) => ({
  id, kind, housing, district, budgetMin: min, budgetMax: max, moveIn: ymd(10 + n), habits, about, sameGender: true, gender, university: 'KATU', status: 'active',
  createdAt: ago(n), expiresAt: at(25, 10), mine: false, myRequest: null,
});
const listings = [
  listing(21, 'have_room', 'flat', 'Сарыарқа ауданы', 45000, 70000, ['quiet', 'tidy', 'no_smoking'], 'Университетке 10 минут жаяу. 2 бөлмелі пәтер, бір орын бос.', 'f', 0),
  listing(22, 'need_room', 'flat', 'Алматы ауданы', 40000, 60000, ['early_bird', 'studious'], '2-курс, ақпараттық жүйелер. Тыныш көрші іздеймін.', 'f', 1),
  listing(23, 'have_room', 'dorm', '№5 жатақхана', 15000, 15000, ['tidy', 'cooks'], 'Бөлмеде бір орын босады.', 'f', 2),
  listing(24, 'need_room', 'flat', 'Есіл ауданы', 50000, 80000, ['sport', 'no_pets'], 'Магистрант, күндіз жұмыстамын.', 'f', 4),
];
const marketItem = (id: number, title: string, category: string, condition: string, desc: string, n: number) => ({
  id, title, desc, category, condition, university: 'KATU', photos: [], status: 'active', createdAt: ago(n), expiresAt: at(20, 10), daysAgo: n, mine: false,
  pickup: 'b9', pickupHint: '№4 жатақхана, кіреберіс', author: { name: 'Дана К.', username: null },
});
const marketItems = [
  marketItem(31, 'Микроэкономика оқулығы (Мэнкью)', 'books', 'good', 'Белгілері аз, толық.', 0),
  marketItem(32, 'Үстел шамы', 'dorm', 'good', 'LED, жарықтығы реттеледі.', 1),
  marketItem(33, 'Электр шәйнек', 'dorm', 'used', 'Жұмыс істейді.', 2),
  marketItem(34, 'Калькулятор Casio fx-991', 'tech', 'good', 'Статистикаға ыңғайлы.', 2),
  marketItem(35, 'Қысқы күртке (M)', 'clothes', 'used', 'Жылы, таза.', 3),
  marketItem(36, 'Йога кілемшесі', 'sport', 'new', 'Қолданылмаған.', 5),
];
const survey = {
  id: 12, university: 'KATU', title: 'Асхана сапасы: күзгі семестр', intro: 'Жауаптарыңыз асхана мәзірін жақсартуға көмектеседі. 2 минут.', anonymous: true, status: 'published', opensAt: null,
  closesAt: at(12, 23), createdAt: ago(3), publishedAt: ago(3), responses: 214, audience: { faculties: [], courses: [], groups: [] },
  questions: [
    { id: 'q1', type: 'single', text: 'Асханада қаншалықты жиі тамақтанасыз?', required: true, options: ['Күн сайын', 'Аптасына 2–3 рет', 'Сирек'] },
    { id: 'q2', type: 'scale', text: 'Тамақ сапасын бағалаңыз', required: true, max: 5, minLabel: 'Нашар', maxLabel: 'Өте жақсы' },
    { id: 'q3', type: 'text', text: 'Мәзірге не қосар едіңіз?', required: false },
  ],
};
const survey2 = { ...survey, id: 13, title: 'Кітапхананың жұмыс уақыты', intro: '', responses: 96, closesAt: at(5, 23), questions: survey.questions.slice(0, 2), done: true };

/* ---------- the mocked API ---------- */
type Res = { status?: number; json: unknown } | undefined;
const unmocked = new Set<string>();

function api(method: string, p: string, url: URL): Res {
  const ok = (json: unknown) => ({ json });
  if (p === '/api/config') return ok({ ...config, botUsername: 'SivaStudentBot', features: { ...config.features, ...FEATURES } });
  if (p === '/api/content') return ok(content);
  if (p === '/api/me') return ok({ user: USER, needsConsent: false, inboxUnread: 2 });
  if (/^\/api\/(events|analytics|client-errors)$/.test(p) && method === 'POST') return ok({ ok: true });
  if (/^\/api\/discounts\//.test(p)) return ok({ worked: 14, failed: 1, mine: null });
  if (p === '/api/me/inbox') return ok({ items: [
    { id: 3, category: 'community', text: 'Сіз AgroCode IT клубына қабылдандыңыз.', link: '/clubs', createdAt: ago(0, 9), readAt: null, read: false },
    { id: 2, category: 'events', text: 'Мансап күні 3 күннен кейін басталады.', link: '/events', createdAt: ago(1), readAt: null, read: false },
  ], unread: 2, nextBefore: null });
  // points
  if (p === '/api/points/me') return ok(points);
  if (p === '/api/points/daily') return ok({ award: null, me: points });
  if (p === '/api/points/leaderboard') return ok({ scope: url.searchParams.get('scope') || 'faculty', status: 'ok', members: 148, minMembers: 5, optedOut: false, weekStart: ago(1), resetsAt: at(6, 0),
    leaders: [{ rank: 1, name: 'Дана К.', xp: 320, me: false }, { rank: 2, name: 'Нұрлан С.', xp: 285, me: false }, { rank: 3, name: 'Аружан Е.', xp: 240, me: true }, { rank: 4, name: 'Тимур Б.', xp: 190, me: false }, { rank: 5, name: 'Әсем Ж.', xp: 160, me: false }] });
  if (p === '/api/points/rewards') return ok({ rewards });
  if (p === '/api/points/redemptions') return ok({ redemptions: [{ id: 12, rewardId: 8, kind: 'discount', titleKk: 'Кофеханаға −10 %', titleRu: '', cost: 25, status: 'approved', code: 'SIVA-COFFEE-10', note: null, createdAt: ago(3), decidedAt: ago(2) }] });
  if (p === '/api/points/streak') return ok(points.streak);
  // cafe
  if (p === '/api/cafes') return ok({ cafes: [cafe, cafe2] });
  if (p === '/api/cafes/3/menu') return ok(menu);
  if (p === '/api/cafe/orders/mine') return ok({ orders: [] });
  // print
  if (p === '/api/print/shops') return ok({ shops: [shop] });
  if (p === '/api/print/shops/4') return ok(catalog);
  if (p === '/api/print/jobs/mine') return ok({ jobs: [] });
  if (p === '/api/print/uploads' && method === 'POST') return { status: 201, json: { upload } };
  if (p === '/api/print/quote' || p === '/api/print/estimate') {
    const lines = [{ kind: 'file', fileId: 91, nameKk: upload.name, nameRu: upload.name, size: 'A4', duplex: true, copies: 1, pages: 24, sheets: 12,
      parts: [{ nameKk: 'Басып шығару', nameRu: 'Печать', amount: 36000 }, { nameKk: 'Түптеу (пружина)', nameRu: 'Переплёт', amount: 50000 }], total: 86000 }];
    return ok({ quote: { lines, total: 86000, review: false } });
  }
  // clubs
  if (p === '/api/clubs') return ok({ clubs });
  if (p === '/api/events' && method === 'GET') return ok({ events: [] });
  // community
  if (p === '/api/lostfound/posts') return ok({ posts: lfPosts, university: 'KATU' });
  if (p === '/api/qa/questions') return ok({ questions, subjectKey: '', university: 'KATU', facultyScoped: false });
  if (p === '/api/roommates/me') return ok({ gender: 'f', listing: null, requestsToday: 0, dailyLimit: 10, blockers: [] });
  if (p === '/api/roommates/listings') return ok({ listings, university: 'KATU' });
  if (p === '/api/roommates/requests') return ok({ requests: [] });
  // market
  if (p === '/api/market/items') return ok({ items: marketItems, university: 'KATU', season: null, nextBefore: undefined });
  if (p === '/api/market/me') return ok({ canPublish: true, blockers: [], rulesAccepted: true, hasUsername: true, banUntil: null, today: 0, dailyLimit: 3 });
  if (p === '/api/market/mine') return ok({ items: [] });
  // mentors
  if (p === '/api/mentors/summary') return ok({ university: 'KATU', stats: { university: 'KATU', mentors: 34, freeMentors: 9, waiting: 4, typicalDays: 3 },
    me: { isAdult: true, request: null, mentorStatus: null },
    groupMeetings: [{ id: 'g1', title: 'Бірінші сессияға қалай дайындалу керек', startsAt: at(2, 17), place: 'Бас корпус, 214', online: false, url: '' },
      { id: 'g2', title: 'Тағылымдамаға түйіндеме жазу', startsAt: at(5, 18), place: '', online: true, url: 'https://meet.example.kz/x' }] });
  if (p === '/api/mentors/me') return ok({ mentor: null });
  if (p === '/api/mentors/pairs') return ok({ pairs: [] });
  // voice
  if (p === '/api/surveys') return ok({ surveys: [{ ...survey, done: false }, survey2] });
  if (p === '/api/surveys/12') return ok({ survey: { ...survey, done: false } });
  if (p === '/api/feedback/recipients') return ok({ recipients: [
    { id: 3, key: 'dorm', nameKk: 'Жатақхана', nameRu: 'Общежитие', slaHours: 48, active: true },
    { id: 4, key: 'canteen', nameKk: 'Асхана', nameRu: 'Столовая', slaHours: 72, active: true },
    { id: 5, key: 'dean', nameKk: 'Деканат', nameRu: 'Деканат', slaHours: 72, active: true },
    { id: 6, key: 'library', nameKk: 'Кітапхана', nameRu: 'Библиотека', slaHours: 72, active: true },
  ], categories: [], university: 'KATU' });
  if (p === '/api/feedback/mine') return ok({ tickets: [] });
  if (p === '/api/wellbeing/contacts') return ok({ contacts: [] });
  // portfolio
  if (p === '/api/portfolio/me') return ok(portfolioMe);
  if (p === '/api/portfolio/certificates') return ok({ certificates: certs, usage: { files: certs.length, bytes: 2_400_000, maxFiles: 30, maxBytes: 100 * 1024 * 1024 }, pageVisible: true });
  if (p === '/api/events/my') return ok({ registrations: [] });
  if (p === '/api/events/my/attendance') return ok({ attendance: [] });
  if (p === '/api/applications/my') return ok({ applications: [] });
  // quizzes
  if (p === '/api/quiz/quizzes' && method === 'GET') return ok({ quizzes: quizzes, hasMore: false });
  if (p === '/api/quiz/mine') return ok({ quizzes: quizzes.slice(0, 2).map(q => ({ ...q, isMine: true })) });
  if (p === '/api/quiz/attempts') return ok({ attempts: [] });
  unmocked.add(`${method} ${p}${url.search}`);
  return undefined;
}
const quiz = (id: number, title: string, description: string, subject: string, questionCount: number, plays: number, n: number) => ({
  id, title, description, subject, visibility: 'public', isDraft: false, timePerQuestion: 30, shuffle: true, source: 'manual', questionCount, plays, version: 1,
  createdAt: ago(n), updatedAt: ago(n), isMine: false,
});
const quizzes = [
  quiz(1, 'Микроэкономика: сұраныс пен ұсыныс', 'Аралық бақылауға дайындық', 'Микроэкономика', 12, 184, 1),
  quiz(2, 'SQL негіздері', 'SELECT, JOIN, GROUP BY', 'Деректер қоры', 15, 236, 2),
  quiz(3, 'Academic English: 50 сөз', 'IELTS лексикасы', 'Ағылшын тілі', 20, 412, 3),
  quiz(4, 'Статистика: орта мән мен дисперсия', 'Формулалар мен есептер', 'Статистика', 10, 97, 4),
  quiz(5, 'Python: тізімдер мен циклдар', 'Зертханалық жұмысқа дейін', 'Python бағдарламалау', 14, 158, 5),
  quiz(6, 'Қазақстан тарихы: Алаш қозғалысы', 'Емтихан сұрақтары', 'Қазақстан тарихы', 25, 521, 6),
];
const certs = [
  { id: 41, title: 'Elements of AI', issuer: 'University of Helsinki', issuedOn: '2026-06-12', credentialId: '', credentialUrl: '', category: 'course', kind: 'pdf', mime: 'application/pdf', bytes: 820000, width: null, height: null, public: true, url: '/api/portfolio/files/a.pdf', createdAt: ago(20) },
  { id: 42, title: 'IELTS Academic 6.5', issuer: 'British Council', issuedOn: '2026-04-20', credentialId: '', credentialUrl: '', category: 'language', kind: 'pdf', mime: 'application/pdf', bytes: 640000, width: null, height: null, public: true, url: '/api/portfolio/files/b.pdf', createdAt: ago(40) },
];
const portfolioMe = {
  settings: { enabled: true, slug: 'aruzhan-e', url: 'https://siva.kz/p/aruzhan-e', displayName: null, headline: 'Деректер талдауына қызығатын 2-курс студенті', bio: null,
    showUniversity: true, showCourse: true, showEvents: true, showCerts: true, showExperience: true, showSkills: true, showBadges: true, showContact: false,
    syncConsentAt: ago(10), slugRotatedAt: null, updatedAt: ago(1) },
  items: [],
  preview: {
    noindex: true, profile: { name: 'Аружан Ермекова', headline: 'Деректер талдауына қызығатын 2-курс студенті', bio: null, university: 'Сейфуллин университеті', course: 2 },
    verified: {
      events: [
        { title: L('Мансап күні 2026'), date: ymd(-20), organizer: 'Мансап орталығы', verifyUrl: 'https://siva.kz/v/1', verified: true },
        { title: L('AgroTech хакатоны'), date: ymd(-45), organizer: 'AgroCode IT клубы', verifyUrl: 'https://siva.kz/v/2', verified: true },
        { title: L('Python-ға кіріспе: шеберлік сабағы'), date: ymd(-60), organizer: 'IT-орталық', verifyUrl: 'https://siva.kz/v/3', verified: true },
      ],
      certificates: [{ kind: 'event', title: L('AgroTech хакатоны: қатысушы'), issuer: 'Сейфуллин университеті', issuedAt: ymd(-44), verifyUrl: 'https://siva.kz/v/c1', verified: true }],
      badges: [{ badge: 'generous', awardedAt: ago(15), verified: true }],
    },
    selfReported: { certificates: [], files: [], experience: [], skills: [], badges: [] },
    contact: null, og: { title: 'Аружан Ермекова', description: null, image: 'https://siva.kz/og.png', url: 'https://siva.kz/p/aruzhan-e' }, site: 'https://siva.kz',
  },
};

async function mockApi(page: Page) {
  await page.route('**/api/**', async (route: Route) => {
    const req = route.request();
    const url = new URL(req.url());
    const r = api(req.method(), url.pathname, url);
    if (!r) return route.fulfill({ status: 404, json: { error: { code: 'not_found' } } });
    return route.fulfill({ status: r.status ?? 200, json: r.json });
  });
  await page.route('https://fonts.googleapis.com/**', route => route.fulfill({ contentType: 'text/css', body: '' }));
  await page.route('https://telegram.org/js/**', route => route.fulfill({ contentType: 'application/javascript', body: '' }));
}

/* ---------- capture ---------- */
const STRIP_EMOJI = () => {
  const re = /[\u{1F300}-\u{1FAFF}\u{2600}-\u{2712}\u{2714}-\u{27BF}\u{FE0F}]/gu;
  const w = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  let n: Node | null;
  while ((n = w.nextNode())) if (n.nodeValue && re.test(n.nodeValue)) n.nodeValue = n.nodeValue.replace(re, '').replace(/\s+$/, '');
};

async function capture(page: Page, name: string, route: string, mode: 'full' | 'view', tall = false) {
  await page.evaluate(() => (document.activeElement as HTMLElement | null)?.blur?.());
  await page.addStyleTag({ content: '.toast,.skip-link{display:none!important}' });
  await page.evaluate(STRIP_EMOJI);
  await page.waitForTimeout(200);
  mkdirSync(OUT, { recursive: true });
  const nav = page.locator('nav.tabbar');
  const hasNav = (await nav.count()) > 0 && await nav.first().isVisible();
  if (hasNav) await nav.first().screenshot({ path: `${OUT}/${name}-nav.png`, animations: 'disabled' });
  await page.addStyleTag({ content: 'nav.tabbar{display:none!important}' });
  await page.waitForTimeout(250);
  let h = 844;
  if (mode === 'view') {
    await page.evaluate(() => window.scrollTo(0, 0));
    await page.waitForTimeout(300);
    await page.screenshot({ path: `${OUT}/${name}.png`, animations: 'disabled' });
  } else {
    await page.evaluate(() => window.scrollTo(0, 0));
    await page.waitForTimeout(200);
    h = Math.min(CAP, await page.evaluate(() => document.scrollingElement!.scrollHeight));
    if (tall) {
      // fixed bars land where they belong (top / bottom) when the viewport itself is the page's height
      await page.setViewportSize({ width: 390, height: h });
      await page.waitForTimeout(500);
      await page.screenshot({ path: `${OUT}/${name}.png`, animations: 'disabled' });
      await page.setViewportSize({ width: 390, height: 844 });
    } else {
      await page.screenshot({ path: `${OUT}/${name}.png`, fullPage: true, clip: { x: 0, y: 0, width: 390, height: h }, animations: 'disabled' });
    }
  }
  const file = `${OUT}/shots.json`;
  let meta: Record<string, unknown> = {};
  try { meta = JSON.parse(readFileSync(file, 'utf8')); } catch { /* new file */ }
  meta[name] = { route, h, nav: hasNav, mode };
  writeFileSync(file, JSON.stringify(meta, null, 1));
}

type Shot = { name: string; route: string; mode?: 'full' | 'view'; tall?: boolean; wait?: string; prep?: (page: Page) => Promise<void> };
const SHOTS: Shot[] = [
  { name: 'home', route: '/' },
  { name: 'search', route: '/search' },
  { name: 'intern', route: '/internships' },
  { name: 'events', route: '/events' },
  { name: 'discounts', route: '/discounts' },
  { name: 'notes', route: '/notes' },
  { name: 'note', route: '/notes?id=n1', prep: async page => {
    await page.route('**/api/chat', route => route.fulfill({ json: { text: [
      'ҚОРЫТЫНДЫ:', 'Баға өскенде сұраныс көлемі азаяды — бұл сұраныс заңы. Нарық сұраныс пен ұсыныс тең болатын тепе-теңдік бағаға ұмтылады. Икемділік тұтынушылардың бағаға қаншалықты сезімтал екенін көрсетеді.',
      'КАРТОЧКАЛАР:', 'С: Сұраныс заңы | Ж: Баға өссе, сұраныс көлемі азаяды', 'С: Тепе-теңдік баға | Ж: Сұраныс пен ұсыныс тең болатын баға',
      'С: Баға икемділігі | Ж: Сұраныстың бағаның 1 %-дық өзгерісіне пайыздық жауабы', 'С: Тапшылық | Ж: Баға тепе-теңдіктен төмен болғанда пайда болады',
    ].join('\n') } }));
    const btn = page.locator('#aiNoteBtn');
    await btn.scrollIntoViewIfNeeded();
    await btn.click();
    await expect(page.locator('.ai-draft')).toBeVisible();
  } },
  { name: 'review', route: '/review', prep: async page => {
    const grade = async (label: string) => {
      const flip = page.getByRole('button', { name: /Жауабын көрсету|Жауапты көрсету|Аудару|Көрсету/ }).first();
      if (await flip.count()) await flip.click();
      await page.getByRole('button', { name: new RegExp('^' + label) }).first().click();
    };
    await grade('Жақсы');
    await grade('Оңай');
    const flip = page.getByRole('button', { name: /Жауабын көрсету|Жауапты көрсету|Аудару|Көрсету/ }).first();
    if (await flip.count()) await flip.click();
  } },
  { name: 'calendar', route: '/calendar' },
  { name: 'timetable', route: '/timetable' },
  { name: 'ai', route: '/ai' },
  { name: 'quiz', route: '/quiz' },
  { name: 'roadmap', route: '/roadmap' },
  { name: 'points', route: '/points' },
  { name: 'clubs', route: '/clubs' },
  { name: 'cafe', route: '/cafe?id=3', mode: 'view', prep: async page => {
    await page.getByRole('button', { name: 'Латте: себетке қосу' }).click();
    const sheet = page.getByRole('dialog');
    await sheet.getByRole('button', { name: /400 мл/ }).click();
    await sheet.getByRole('button', { name: 'Себетке қосу' }).click();
    await expect(sheet).toBeHidden();
    await page.getByRole('button', { name: 'Круассан: себетке қосу' }).click();
    await expect(page.locator('#cafeCart')).toBeVisible();
  } },
  { name: 'print', route: '/print?id=4', prep: async page => {
    const doc = await PDFDocument.create();
    for (let i = 0; i < 24; i++) doc.addPage([595, 842]);
    await page.locator('#printFile').setInputFiles({ name: upload.name, mimeType: 'application/pdf', buffer: Buffer.from(await doc.save()) });
    const card = page.getByRole('article', { name: upload.name });
    await expect(card).toBeVisible();
    await card.getByRole('checkbox', { name: 'Екі жақты' }).check();
    await card.getByLabel('Түптеу').selectOption('22');
    await expect(page.locator('#printTotal')).toHaveText(/860\s₸/);
  } },
  { name: 'map', route: '/map', mode: 'view', prep: async page => { await page.waitForTimeout(2500); } },
  { name: 'lostfound', route: '/lostfound' },
  { name: 'roommates', route: '/roommates' },
  { name: 'qa', route: '/qa' },
  { name: 'market', route: '/market' },
  { name: 'mentors', route: '/mentors' },
  { name: 'surveys', route: '/surveys' },
  { name: 'feedback', route: '/feedback' },
  { name: 'wellbeing', route: '/wellbeing' },
  { name: 'portfolio', route: '/portfolio' },
  { name: 'settings', route: '/settings' },
  { name: 'profile', route: '/profile' },
  { name: 'opp', route: `/opportunity/${OPP_ID}`, tall: true },
];

const only = process.env.VIDEO_ONLY ? new Set(process.env.VIDEO_ONLY.split(',')) : null;
for (const s of SHOTS) {
  test(`video shot: ${s.name}`, async ({ page }) => {
    test.skip(!!only && !only.has(s.name), 'not selected');
    unmocked.clear();
    await mockApi(page);
    await seedDevice(page);
    await page.goto(s.route);
    await expect(page.locator('main')).toBeVisible();
    await page.waitForLoadState('networkidle').catch(() => {});
    await page.waitForTimeout(900);
    if (s.prep) await s.prep(page);
    await page.waitForTimeout(400);
    await capture(page, s.name, s.route.replace(/\?.*$/, ''), s.mode ?? 'full', s.tall);
    if (unmocked.size) console.log(`[${s.name}] unmocked: ${[...unmocked].join(', ')}`);
  });
}
