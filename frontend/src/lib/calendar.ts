/* «Күнтізбе» (deadline calendar): pure date logic. Every date is an Almaty calendar day 'YYYY-MM-DD' (UTC+5 all
   year since 2024-03-01), so the grid does not depend on the device's zone. Weeks start on Monday. No DOM, no imports. */

export type Ymd = string;
export type CalLang = 'kk' | 'ru' | 'en';

/** how much an item matters to the student: set on own deadlines and pinned items */
export type Priority = 'high' | 'mid' | 'low';
export const PRIORITIES: Priority[] = ['high', 'mid', 'low'];
export const isPriority = (p: unknown): p is Priority => p === 'high' || p === 'mid' || p === 'low';

/** spec 02: where an assignment is. «todo»/«doing» are open; «submitted»/«graded» are done (`done` > 0) */
export type TaskStatus = 'todo' | 'doing' | 'submitted' | 'graded';
export const TASK_STATUSES: TaskStatus[] = ['todo', 'doing', 'submitted', 'graded'];
export const isTaskStatus = (v: unknown): v is TaskStatus => v === 'todo' || v === 'doing' || v === 'submitted' || v === 'graded';
export const isClosedStatus = (s: TaskStatus) => s === 'submitted' || s === 'graded';

/** a deadline (or a to-do task, an assignment) the student added on this device (AppState.deadlines) */
export interface OwnDeadline {
  id: string;
  title: string;
  /** 'YYYY-MM-DD' Almaty day; '' = a to-do task without a date (never on the grid) */
  date: Ymd;
  /** 'HH:MM' Almaty wall clock, empty for an all-day deadline */
  time: string;
  note: string;
  created: number;
  /** added with the to-do list: older stored data gets 'mid' and 0 */
  prio: Priority;
  /** when it was checked off; 0 = open */
  done: number;
  /** an own event's end 'HH:MM' (after `time`), '' = no end; older stored data gets '' */
  end: string;
  /** where it happens (an own event), '' = not set */
  place: string;
  /** 0 = a deadline or a to-do task (the «Менікі» colour); 1–8 = an own event in colour --ev-N (lib/calview.ts) */
  color: number;
  /** spec 02 assignment fields; older stored data is migrated in cleanDeadlines (status from `done`) */
  status: TaskStatus;
  /** «Пәндер» subject id (lib/subjects.ts), '' = none */
  subject: string;
  /** the score once graded (0–100), null = not entered */
  grade: number | null;
  /** an http(s) link (the task in the LMS, a shared doc), '' = none */
  link: string;
  /** reminders the evening before and 2 h before (signed in, FEATURE_ASSIGNMENTS); on unless turned off */
  remind: boolean;
}

/** what can be pinned into the student's own calendar from a page or a list row */
export type PinKind = 'opp' | 'job' | 'event';
/** an opportunity, vacancy or event the student pinned (AppState.calendarPins). The title and date are a copy, so the
    pin stays on the calendar when the item leaves the feed; the live item's date wins while it is there. */
export interface CalPin {
  /** the item's view id: 'opp:<id>', 'job:<id>', 'event:<id>' */
  ref: string;
  kind: PinKind;
  title: { kk: string; ru: string };
  date: Ymd;
  time: string;
  prio: Priority;
  done: number;
  created: number;
}

export const ALMATY_TZ = 'Asia/Almaty';
const OFFSET_MS = 5 * 3600_000;
const DAY_MS = 86400_000;
const pad = (n: number) => String(n).padStart(2, '0');

export const MONTHS: Record<CalLang, string[]> = {
  kk: ['Қаңтар', 'Ақпан', 'Наурыз', 'Сәуір', 'Мамыр', 'Маусым', 'Шілде', 'Тамыз', 'Қыркүйек', 'Қазан', 'Қараша', 'Желтоқсан'],
  ru: ['Январь', 'Февраль', 'Март', 'Апрель', 'Май', 'Июнь', 'Июль', 'Август', 'Сентябрь', 'Октябрь', 'Ноябрь', 'Декабрь'],
  en: ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December'],
};
/** column heads, Monday first */
export const WEEK_SHORT: Record<CalLang, string[]> = {
  kk: ['Дс', 'Сс', 'Ср', 'Бс', 'Жм', 'Сб', 'Жс'],
  ru: ['Пн', 'Вт', 'Ср', 'Чт', 'Пт', 'Сб', 'Вс'],
  en: ['Mo', 'Tu', 'We', 'Th', 'Fr', 'Sa', 'Su'],
};

export const isYmd = (s: unknown): s is Ymd => typeof s === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(s) && !Number.isNaN(Date.parse(s + 'T00:00:00Z'));
export const isHm = (s: unknown): s is string => typeof s === 'string' && /^([01]\d|2[0-3]):[0-5]\d$/.test(s);

/** the Almaty calendar day of an instant */
export function almatyYmd(at: Date | number | string): Ymd {
  const t = typeof at === 'number' ? at : new Date(at).getTime();
  return new Date(t + OFFSET_MS).toISOString().slice(0, 10);
}
/** the Almaty wall-clock time 'HH:MM' of an instant */
export function almatyHm(at: Date | number | string): string {
  const t = typeof at === 'number' ? at : new Date(at).getTime();
  return new Date(t + OFFSET_MS).toISOString().slice(11, 16);
}

const utc = (d: Ymd) => new Date(d + 'T00:00:00Z');
export function addDays(d: Ymd, n: number): Ymd {
  return new Date(utc(d).getTime() + n * DAY_MS).toISOString().slice(0, 10);
}
/** whole days from a to b (b − a) */
export const daysBetween = (a: Ymd, b: Ymd) => Math.round((utc(b).getTime() - utc(a).getTime()) / DAY_MS);
/** 0 = Monday … 6 = Sunday */
export const weekdayMon = (d: Ymd) => (utc(d).getUTCDay() + 6) % 7;
/** 0 = Sunday … 6 = Saturday (the i18n `wd` order) */
export const weekdaySun = (d: Ymd) => utc(d).getUTCDay();

export interface MonthRef { y: number; m: number } // m: 0–11
export const monthOf = (d: Ymd): MonthRef => ({ y: +d.slice(0, 4), m: +d.slice(5, 7) - 1 });
export function shiftMonth(r: MonthRef, n: number): MonthRef {
  const k = r.y * 12 + r.m + n;
  return { y: Math.floor(k / 12), m: ((k % 12) + 12) % 12 };
}
export const monthKey = (r: MonthRef) => `${r.y}-${pad(r.m + 1)}`;

export interface GridDay { ymd: Ymd; day: number; inMonth: boolean }
/** whole Monday-first weeks covering the month (4–6 rows of 7) */
export function monthGrid(r: MonthRef): GridDay[][] {
  const first = `${r.y}-${pad(r.m + 1)}-01`;
  const start = addDays(first, -weekdayMon(first));
  const next = shiftMonth(r, 1);
  const last = addDays(`${next.y}-${pad(next.m + 1)}-01`, -1);
  const end = addDays(last, 6 - weekdayMon(last));
  const weeks: GridDay[][] = [];
  for (let d = start; d <= end; d = addDays(d, 7)) {
    const w: GridDay[] = [];
    for (let i = 0; i < 7; i++) {
      const x = addDays(d, i);
      w.push({ ymd: x, day: +x.slice(8, 10), inMonth: x.slice(0, 7) === first.slice(0, 7) });
    }
    weeks.push(w);
  }
  return weeks;
}

/** items keyed by day, each day's items sorted by time (all-day first) */
export function byDay<T extends { date: Ymd; time?: string }>(items: T[]): Map<Ymd, T[]> {
  const m = new Map<Ymd, T[]>();
  for (const it of items) {
    const a = m.get(it.date);
    if (a) a.push(it); else m.set(it.date, [it]);
  }
  for (const a of m.values()) a.sort((x, y) => (x.time || '').localeCompare(y.time || ''));
  return m;
}

/** the next `days` days from `from` (inclusive) that have items, in order */
export function agenda<T extends { date: Ymd; time?: string }>(items: T[], from: Ymd, days: number): [Ymd, T[]][] {
  const until = addDays(from, days - 1);
  return [...byDay(items.filter(i => i.date >= from && i.date <= until)).entries()].sort((a, b) => a[0].localeCompare(b[0]));
}

/** an http(s) URL of at most 500 characters, else '' */
export function cleanLink(v: unknown): string {
  if (typeof v !== 'string') return '';
  const s = v.trim();
  if (!s || s.length > 500 || !/^https?:\/\/[^\s]+$/i.test(s)) return '';
  try { const u = new URL(s); return u.protocol === 'http:' || u.protocol === 'https:' ? s : ''; } catch { return ''; }
}

/** stored deadlines (absent before the feature, or edited by hand) -> valid OwnDeadline[].
    Spec 02 migration: an item saved before assignments gets status «submitted» when it was checked off, else «todo»,
    and the subject `guessSubject` finds in its title (the existing «name appears in the title» rule), else none.
    `done` stays the source of truth for open/closed, so code that only toggles `done` keeps the status in step. */
export function cleanDeadlines(raw: unknown, guessSubject?: (title: string) => string): OwnDeadline[] {
  if (!Array.isArray(raw)) return [];
  const out: OwnDeadline[] = [];
  for (const r of raw) {
    if (!r || typeof r !== 'object') continue;
    const x = r as Partial<OwnDeadline>;
    if (typeof x.id !== 'string' || !x.id || typeof x.title !== 'string' || !x.title.trim() || !(isYmd(x.date) || x.date === '')) continue;
    const time = x.date && isHm(x.time) ? x.time : '';
    const color = Number.isInteger(x.color) && x.color! >= 1 && x.color! <= 8 && x.date ? x.color! : 0;
    const done = typeof x.done === 'number' && x.done > 0 ? x.done : 0;
    let status: TaskStatus = isTaskStatus(x.status) ? x.status : done ? 'submitted' : 'todo';
    if (done && !isClosedStatus(status)) status = 'submitted';
    if (!done && isClosedStatus(status)) status = 'todo';
    const legacy = !('status' in x);
    const title = x.title.slice(0, 200);
    const subject = typeof x.subject === 'string' && /^[A-Za-z0-9_-]{0,64}$/.test(x.subject) ? x.subject
      : legacy && !color && guessSubject ? guessSubject(title) : '';
    const grade = status === 'graded' && typeof x.grade === 'number' && Number.isFinite(x.grade) && x.grade >= 0 && x.grade <= 100
      ? Math.round(x.grade * 10) / 10 : null;
    out.push({
      id: x.id, title, date: x.date, time,
      note: typeof x.note === 'string' ? x.note.slice(0, 2000) : '', created: typeof x.created === 'number' ? x.created : 0,
      prio: isPriority(x.prio) ? x.prio : 'mid', done,
      end: time && isHm(x.end) && x.end > time ? x.end : '',
      place: typeof x.place === 'string' ? x.place.slice(0, 200) : '', color,
      status, subject, grade, link: cleanLink(x.link), remind: x.remind !== false,
    });
  }
  return out;
}

/** stored pins (absent before the feature) -> valid CalPin[], one per item */
export function cleanPins(raw: unknown): CalPin[] {
  if (!Array.isArray(raw)) return [];
  const out: CalPin[] = [];
  const seen = new Set<string>();
  for (const r of raw) {
    if (!r || typeof r !== 'object') continue;
    const x = r as Partial<CalPin>;
    if (typeof x.ref !== 'string' || seen.has(x.ref) || !/^(opp|job|event):\S+$/.test(x.ref) || !isYmd(x.date)) continue;
    const kind = x.ref.slice(0, x.ref.indexOf(':')) as PinKind;
    const t = x.title && typeof x.title === 'object' ? x.title : { kk: '', ru: '' };
    const kk = typeof t.kk === 'string' ? t.kk.slice(0, 200) : '', ru = typeof t.ru === 'string' ? t.ru.slice(0, 200) : '';
    if (!kk && !ru) continue;
    seen.add(x.ref);
    out.push({
      ref: x.ref, kind, title: { kk: kk || ru, ru: ru || kk }, date: x.date, time: isHm(x.time) ? x.time : '',
      prio: isPriority(x.prio) ? x.prio : 'mid', done: typeof x.done === 'number' && x.done > 0 ? x.done : 0,
      created: typeof x.created === 'number' ? x.created : 0,
    });
  }
  return out;
}

/* ---------- export to other calendars ---------- */
export interface CalExport { title: string; date: Ymd; time?: string; /** 'HH:MM' end on the same day; else one hour */ end?: string; details?: string; location?: string }

const compact = (d: Ymd) => d.replace(/-/g, '');
/** Google Calendar «add event» link: an all-day event, or one hour from `time` in Almaty */
export function googleCalendarUrl(e: CalExport): string {
  let dates: string, tz = '';
  if (e.time && isHm(e.time)) {
    const [h, mi] = e.time.split(':').map(Number);
    const endMin = e.end && isHm(e.end) && e.end > e.time ? +e.end.slice(0, 2) * 60 + +e.end.slice(3, 5) : h * 60 + mi + 60;
    const endDay = endMin >= 1440 ? addDays(e.date, 1) : e.date;
    const em = endMin % 1440;
    dates = `${compact(e.date)}T${pad(h)}${pad(mi)}00/${compact(endDay)}T${pad(Math.floor(em / 60))}${pad(em % 60)}00`;
    tz = '&ctz=' + encodeURIComponent(ALMATY_TZ);
  } else {
    dates = `${compact(e.date)}/${compact(addDays(e.date, 1))}`;
  }
  return 'https://calendar.google.com/calendar/render?action=TEMPLATE'
    + '&text=' + encodeURIComponent(e.title)
    + '&dates=' + dates
    + (e.details ? '&details=' + encodeURIComponent(e.details) : '')
    + (e.location ? '&location=' + encodeURIComponent(e.location) : '')
    + tz;
}
