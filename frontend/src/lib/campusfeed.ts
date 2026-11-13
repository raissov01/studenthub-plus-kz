/* «Кампус сұрақтары» (FEATURE_CAMPUS) on the client: a closed feed per university — questions, discussions and
   polls with topic chips, answers, upvotes, a best answer and the post of the day. API shapes, labels, the route and
   the same text rules the server applies (backend/internal/community/campus*.go wins), so the composer can warn
   before sending. Pure. (lib/campus.ts is the campus MAP, not this.) */

export const CAMPUS_TOPICS = ['teachers', 'schedule', 'dorm', 'events', 'food', 'study', 'work', 'other'] as const;
export type CampusTopic = (typeof CAMPUS_TOPICS)[number];
export type CampusKind = 'question' | 'discussion' | 'poll';

/** [kk, ru] label of each topic chip */
export const TOPIC_LABEL: Record<CampusTopic, [string, string]> = {
  teachers: ['Оқытушылар', 'Преподаватели'],
  schedule: ['Кесте', 'Расписание'],
  dorm: ['Жатақхана', 'Общежитие'],
  events: ['Іс-шара', 'Мероприятия'],
  food: ['Тамақ', 'Еда'],
  study: ['Оқу', 'Учёба'],
  work: ['Жұмыс', 'Работа'],
  other: ['Басқа', 'Другое'],
};
export const KIND_LABEL: Record<CampusKind, [string, string]> = {
  question: ['Сұрақ', 'Вопрос'],
  discussion: ['Талқылау', 'Обсуждение'],
  poll: ['Сауалнама', 'Опрос'],
};

export const isTopic = (s: string): s is CampusTopic => (CAMPUS_TOPICS as readonly string[]).includes(s);

export type CampusAuthor = { name: string } | null;
export interface CampusPollOption { idx: number; label: string; votes: number | null }
export interface CampusPoll { options: CampusPollOption[]; total: number | null; myVote: number | null; closesAt: string; closed: boolean }
export interface CampusPost {
  id: number; kind: CampusKind; topic: CampusTopic; title: string; body: string; anonymous: boolean; author: CampusAuthor;
  status: 'active' | 'hidden' | 'deleted'; bestAnswerId: number | null; answers: number; score: number; voted: boolean; mine: boolean;
  editedByMod: boolean; createdAt: string; poll: CampusPoll | null; authorId?: number;
}
export interface CampusAnswer {
  id: number; body: string; anonymous: boolean; author: CampusAuthor; score: number; voted: boolean; mine: boolean; best: boolean;
  editedByMod: boolean; createdAt: string; authorId?: number;
}
export interface CampusFeed {
  posts: CampusPost[]; pinned: CampusPost | null; topics: Partial<Record<CampusTopic, number>>; total: number; university: string;
  nextBefore?: number; nextPage?: number;
}
export interface CampusDetail { post: CampusPost; answers: CampusAnswer[] }
export type CampusBlock = '' | 'signin' | 'no_university' | 'consent' | 'unverified' | 'blocked';
export interface CampusMe {
  signedIn: boolean; university: string | null; member: boolean; verified: boolean; canPost: boolean; block: CampusBlock;
  rulesAccepted: boolean; recent: number; pinned: { id: number; title: string } | null;
  limits: { postsPerDay: number; answersPerHour: number };
}

export const CAMPUS_LIMITS = { title: 150, body: 2000, answer: 2000, option: 80, minTitle: 8, minAnswer: 2, minOptions: 2, maxOptions: 6, minDays: 1, maxDays: 14 };

/* ---------- route: /campus, /campus?id=<n>, /campus?id=t:<topic> ---------- */
export type CampusRoute = { kind: 'feed'; topic: CampusTopic | '' } | { kind: 'post'; id: number } | { kind: 'bad' };
export function parseCampusRoute(prm: string | null | undefined): CampusRoute {
  const p = (prm ?? '').trim();
  if (!p) return { kind: 'feed', topic: '' };
  if (/^\d{1,15}$/.test(p) && +p > 0) return { kind: 'post', id: +p };
  if (p.startsWith('t:') && isTopic(p.slice(2))) return { kind: 'feed', topic: p.slice(2) as CampusTopic };
  return { kind: 'bad' };
}

/* ---------- text rules (mirror of the server; the server decides) ---------- */
const LINK_RE = /t\.me\/|wa\.me\/|https?:\/\/|www\.|[a-z0-9._%+-]+@[a-z0-9.-]+\.[a-z]{2,}|\b[a-z0-9-]+\.(kz|ru|com|me|org|net|io)\b/i;
const HANDLE_RE = /(^|[^a-z0-9._%+-])@[a-z0-9_]{4,}/i;
const PHONE_RE = /\+?\d{7,}/;
const squeeze = (s: string) => s.replace(/[\s\-().]/g, '');
/** a phone, @handle, e-mail or link: the campus feed carries none (no DMs, no doxxing) */
export const hasContactOrLink = (s: string) => LINK_RE.test(s) || HANDLE_RE.test(s) || PHONE_RE.test(squeeze(s));

// Latin look-alikes typed to dodge the filter are read as Cyrillic first
const LOOKALIKE: Record<string, string> = { a: 'а', e: 'е', o: 'о', p: 'р', c: 'с', x: 'х', y: 'у', k: 'к', m: 'м', t: 'т', b: 'в', h: 'н' };
// roots that may appear inside a word (на-хуй, рас-пизд-яй) / word starts only (дебаты, ребаланс are fine)
// keep equal to backend/internal/community/campus_guard.go (profaneInside, profaneStart, profaneWord)
const INSIDE = ['хуй', 'хуя', 'пизд', 'еблан', 'ебло', 'заеб', 'наеб', 'выеб', 'уеб', 'бляд', 'блят', 'мудак', 'мудил', 'пидор', 'пидар', 'гандон', 'залуп', 'шлюх'];
const STARTS = ['хуе', 'нахуе', 'охуе', 'ахуе', 'ебан', 'ебат', 'ебал', 'ебуч', 'сучк', 'сучар', 'қотақ', 'қотағ', 'сігей', 'сігем', 'сікті', 'сіктір', 'сікей', 'амыңа', 'амыңды', 'көтіңе', 'көтіңді'];
const WORDS = ['бля', 'сука', 'суки', 'суку', 'сукой', 'амың'];
/** a small kk/ru list of obscene roots; the server's list is the source of truth */
export function hasProfanity(s: string): boolean {
  const low = s.toLowerCase().replace(/ё/g, 'е');
  const cyr = low.replace(/[a-z]/g, ch => LOOKALIKE[ch] ?? ch);
  return [low, cyr].some(t => {
    if (INSIDE.some(r => t.includes(r.replace(/ё/g, 'е')))) return true;
    return t.split(/[^\p{L}]+/u).some(w => WORDS.includes(w) || STARTS.some(r => w.startsWith(r)));
  });
}

/** the rule a draft breaks ('' = none): profanity first, then contacts */
export const draftProblem = (s: string): '' | 'profanity' | 'has_contact' => (hasProfanity(s) ? 'profanity' : hasContactOrLink(s) ? 'has_contact' : '');

/* ---------- poll ---------- */
/** whole percent of one option (0 when nobody voted or results are hidden) */
export const pollPercent = (votes: number | null, total: number | null) => (!votes || !total ? 0 : Math.round((votes / total) * 100));
/** results are visible once the viewer voted, the poll closed, or the server sent the counts (the author) */
export const pollShowsResults = (p: CampusPoll) => p.total !== null && (p.myVote !== null || p.closed || p.options.every(o => o.votes !== null));
export const pollClosed = (p: CampusPoll, now = Date.now()) => p.closed || Date.parse(p.closesAt) <= now;
/** the options the composer sends: trimmed, no blanks, no duplicates */
export function cleanOptions(opts: string[]): string[] {
  const out: string[] = [];
  for (const o of opts) {
    const t = o.trim();
    if (t && !out.some(x => x.toLowerCase() === t.toLowerCase())) out.push(t);
  }
  return out;
}
export const optionsOk = (opts: string[]) => {
  const c = cleanOptions(opts);
  return c.length >= CAMPUS_LIMITS.minOptions && c.length <= CAMPUS_LIMITS.maxOptions && c.length === opts.filter(o => o.trim()).length
    && c.every(o => Array.from(o).length <= CAMPUS_LIMITS.option);
};

/** what the composer can send */
export interface CampusDraft { kind: CampusKind; topic: CampusTopic | ''; title: string; body: string; anonymous: boolean; options: string[]; days: number; rules: boolean }
export function draftIssues(d: CampusDraft, rulesAccepted: boolean): string[] {
  const out: string[] = [];
  if (!d.topic) out.push('topic');
  const n = Array.from(d.title.trim()).length;
  if (n < CAMPUS_LIMITS.minTitle || n > CAMPUS_LIMITS.title) out.push('title');
  if (Array.from(d.body).length > CAMPUS_LIMITS.body) out.push('body');
  if (d.kind === 'poll' && (!optionsOk(d.options) || d.days < CAMPUS_LIMITS.minDays || d.days > CAMPUS_LIMITS.maxDays)) out.push('poll');
  if (!rulesAccepted && !d.rules) out.push('rules');
  const p = draftProblem([d.title, d.body, ...(d.kind === 'poll' ? d.options : [])].join('\n'));
  if (p) out.push(p);
  return out;
}
export function draftBody(d: CampusDraft) {
  const base = { kind: d.kind, topic: d.topic, title: d.title.trim(), anonymous: d.anonymous, rules: d.rules };
  return d.kind === 'poll' ? { ...base, body: d.body.trim(), options: cleanOptions(d.options), days: d.days } : { ...base, body: d.body.trim() };
}

/** hours since a post (for «3 сағ бұрын») */
export const hoursAgo = (iso: string, now = Date.now()) => Math.max(0, Math.floor((now - Date.parse(iso)) / 3_600_000));
