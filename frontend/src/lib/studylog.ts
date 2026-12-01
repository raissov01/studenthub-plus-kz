/* «Оқу журналы»: what the student did on this device, per Almaty calendar day, kept in localStorage
   "studenthub.studylog.v1" = { [ymd]: { cards, focusMin, bySubject: { [subjectId]: focus minutes } } }.
   Device-only: nothing here goes to the server. Shared by the focus timer (lib/focus.ts, N2) and the activity grid
   (components/views/activity.tsx, N3). Days older than KEEP_DAYS are cut on every write; a broken value reads as an
   empty log; where localStorage is unavailable (private window, blocked) the log lives in memory for the session.
   Pure apart from the storage and the subscription, so the unit tests run it with a storage fixture. */
import { useSyncExternalStore } from 'react';
import { addDays, almatyYmd, daysBetween, isYmd, weekdayMon, type Ymd } from '@/lib/calendar';

export const STUDYLOG_KEY = 'studenthub.studylog.v1';
export const KEEP_DAYS = 120;
/** one «unit» of the activity grid: a card reviewed, or this many minutes of focus */
export const FOCUS_MIN_PER_UNIT = 5;
/** cell levels: units per day -> 0 (none) … 4 (10 and more) */
export const LEVEL_FROM = [1, 3, 6, 10] as const;
export const GRID_WEEKS = 12;

const MAX_CARDS = 100_000;
const MAX_FOCUS_MIN = 1440;
const MAX_SUBJECTS = 40;

export interface DayLog { cards: number; focusMin: number; bySubject: Record<string, number> }
export type StudyLog = Record<Ymd, DayLog>;
/** what bump() adds to a day; `subject` (a «Пәндер» id) takes the focus minutes into bySubject */
export interface LogPatch { cards?: number; focusMin?: number; subject?: string }

const count = (v: unknown, max: number): number => (typeof v === 'number' && Number.isFinite(v) && v > 0 ? Math.min(Math.floor(v), max) : 0);

function cleanDay(raw: unknown): DayLog | null {
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return null;
  const o = raw as Record<string, unknown>;
  const bySubject: Record<string, number> = {};
  if (o.bySubject && typeof o.bySubject === 'object' && !Array.isArray(o.bySubject)) {
    for (const [id, v] of Object.entries(o.bySubject as Record<string, unknown>)) {
      const n = count(v, MAX_FOCUS_MIN);
      if (n && id && id.length <= 64 && Object.keys(bySubject).length < MAX_SUBJECTS) bySubject[id] = n;
    }
  }
  const day = { cards: count(o.cards, MAX_CARDS), focusMin: count(o.focusMin, MAX_FOCUS_MIN), bySubject };
  return day.cards || day.focusMin ? day : null;
}

/** a stored value -> a clean log: bad days dropped, days older than KEEP_DAYS (and further ahead than tomorrow) cut */
export function cleanLog(raw: unknown, today: Ymd): StudyLog {
  const out: StudyLog = {};
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return out;
  for (const [ymd, v] of Object.entries(raw as Record<string, unknown>)) {
    if (!isYmd(ymd)) continue;
    const age = daysBetween(ymd, today);
    if (age >= KEEP_DAYS || age < -1) continue;
    const d = cleanDay(v);
    if (d) out[ymd] = d;
  }
  return out;
}

/** apply a patch to one day of a log (a copy); an unusable patch or day changes nothing */
export function applyPatch(log: StudyLog, day: Ymd, patch: LogPatch): StudyLog {
  if (!isYmd(day)) return log;
  const cards = count(patch.cards, MAX_CARDS), focus = count(patch.focusMin, MAX_FOCUS_MIN);
  if (!cards && !focus) return log;
  const prev = log[day] ?? { cards: 0, focusMin: 0, bySubject: {} };
  const bySubject = { ...prev.bySubject };
  if (focus && patch.subject && patch.subject.length <= 64 && (patch.subject in bySubject || Object.keys(bySubject).length < MAX_SUBJECTS)) {
    bySubject[patch.subject] = Math.min((bySubject[patch.subject] ?? 0) + focus, MAX_FOCUS_MIN);
  }
  return { ...log, [day]: { cards: Math.min(prev.cards + cards, MAX_CARDS), focusMin: Math.min(prev.focusMin + focus, MAX_FOCUS_MIN), bySubject } };
}

/* ---------- storage ---------- */
function ls(): Storage | null {
  try { return globalThis.localStorage ?? null; } catch { return null; }
}

let cache: { raw: string | null; log: StudyLog } = { raw: null, log: {} };
/** the last write did not reach storage: the in-memory log is the truth until one does */
let memOnly = false;
let mem: StudyLog = {};
const listeners = new Set<() => void>();

/** the log of this device, the same object until something changes (a stable snapshot for React) */
export function readLog(now: number = Date.now()): StudyLog {
  if (memOnly) return mem;
  let raw: string | null;
  try { raw = ls()?.getItem(STUDYLOG_KEY) ?? null; } catch { return mem; }
  if (raw === cache.raw) return cache.log;
  let parsed: unknown = null;
  if (raw) { try { parsed = JSON.parse(raw); } catch { parsed = null; } }
  cache = { raw, log: cleanLog(parsed, almatyYmd(now)) };
  mem = cache.log;
  return cache.log;
}

function writeLog(log: StudyLog) {
  mem = log;
  try {
    const raw = JSON.stringify(log);
    ls()?.setItem(STUDYLOG_KEY, raw);
    memOnly = ls() === null;
    cache = { raw, log };
  } catch { memOnly = true; }
  listeners.forEach(l => l());
}

/** add to one day (default: today) and save; days older than KEEP_DAYS are dropped on the way */
export function bump(day: Ymd, patch: LogPatch, now: number = Date.now()): StudyLog {
  const cur = readLog(now);
  const patched = applyPatch(cur, day, patch);
  if (patched === cur) return cur;
  const next = cleanLog(patched, almatyYmd(now));
  writeLog(next);
  return next;
}

/** forget the log (tests; the privacy erase) */
export function clearLog() {
  mem = {}; memOnly = false; cache = { raw: null, log: {} };
  try { ls()?.removeItem(STUDYLOG_KEY); } catch { /* nothing to erase */ }
  listeners.forEach(l => l());
}

function subscribe(l: () => void) {
  listeners.add(l);
  const onStorage = (e: StorageEvent) => { if (e.key === STUDYLOG_KEY || e.key === null) l(); };
  if (typeof window !== 'undefined') window.addEventListener('storage', onStorage);
  return () => { listeners.delete(l); if (typeof window !== 'undefined') window.removeEventListener('storage', onStorage); };
}
const EMPTY: StudyLog = {};
/** React: the log of this device (empty on the server and until hydrated) */
export const useStudyLog = (): StudyLog => useSyncExternalStore(subscribe, () => readLog(), () => EMPTY);

/* ---------- reading ---------- */
export const dayUnits = (d: Pick<DayLog, 'cards' | 'focusMin'> | undefined): number => (d ? d.cards + Math.floor(d.focusMin / FOCUS_MIN_PER_UNIT) : 0);
export type Level = 0 | 1 | 2 | 3 | 4;
/** units -> cell level: 0, 1–2, 3–5, 6–9, 10+ */
export function levelOf(units: number): Level {
  let l = 0;
  for (const from of LEVEL_FROM) if (units >= from) l++;
  return l as Level;
}

export interface DayRow { ymd: Ymd; cards: number; focusMin: number }
/** the last n days ending today, oldest first (days without a record are zeros) */
export function lastDays(log: StudyLog, n: number, today: Ymd): DayRow[] {
  const out: DayRow[] = [];
  for (let i = n - 1; i >= 0; i--) {
    const ymd = addDays(today, -i);
    out.push({ ymd, cards: log[ymd]?.cards ?? 0, focusMin: log[ymd]?.focusMin ?? 0 });
  }
  return out;
}

/** Monday of the week of a day */
export const weekStart = (d: Ymd): Ymd => addDays(d, -weekdayMon(d));

export interface Cell { ymd: Ymd; cards: number; focusMin: number; units: number; level: Level; future: boolean }
/** GRID_WEEKS weeks (Mon–Sun), the current one last: columns of 7 cells, days after today flagged `future` */
export function gridWeeks(log: StudyLog, today: Ymd, weeks: number = GRID_WEEKS): Cell[][] {
  const first = addDays(weekStart(today), -7 * (weeks - 1));
  const out: Cell[][] = [];
  for (let w = 0; w < weeks; w++) {
    const col: Cell[] = [];
    for (let d = 0; d < 7; d++) {
      const ymd = addDays(first, w * 7 + d);
      const future = ymd > today;
      const day = future ? undefined : log[ymd];
      const units = dayUnits(day);
      col.push({ ymd, cards: day?.cards ?? 0, focusMin: day?.focusMin ?? 0, units, level: levelOf(units), future });
    }
    out.push(col);
  }
  return out;
}

export interface Totals { cards: number; focusMin: number; days: number }
const sum = (rows: DayRow[]): Totals => ({ cards: rows.reduce((n, r) => n + r.cards, 0), focusMin: rows.reduce((n, r) => n + r.focusMin, 0), days: rows.filter(r => r.cards || r.focusMin).length });
/** this week (Monday to today) */
export function weekTotals(log: StudyLog, today: Ymd): Totals {
  return sum(lastDays(log, weekdayMon(today) + 1, today));
}
/** the last n days */
export const periodTotals = (log: StudyLog, n: number, today: Ymd): Totals => sum(lastDays(log, n, today));
export const todayTotals = (log: StudyLog, today: Ymd): Totals => sum(lastDays(log, 1, today));
export const isEmptyLog = (log: StudyLog): boolean => Object.keys(log).length === 0;

/** quiz attempts of the server's history per Almaty day (the grid does not count them; the week text does) */
export function quizDays(attempts: { createdAt: string }[]): Record<Ymd, number> {
  const out: Record<Ymd, number> = {};
  for (const a of attempts) {
    const t = Date.parse(a.createdAt);
    if (Number.isNaN(t)) continue;
    const ymd = almatyYmd(t);
    out[ymd] = (out[ymd] ?? 0) + 1;
  }
  return out;
}
/** attempts made this week (Monday to today) */
export function quizzesThisWeek(days: Record<Ymd, number>, today: Ymd): number {
  const from = weekStart(today);
  return Object.entries(days).reduce((n, [ymd, c]) => (ymd >= from && ymd <= today ? n + c : n), 0);
}

/** 125 -> { h: 2, m: 5 } */
export const hm = (min: number) => ({ h: Math.floor(min / 60), m: Math.round(min % 60) });

/** 80 -> «1 сағ 20 мин»; 45 -> «45 мин»; 120 -> «2 сағ» (tt: the screen's two-language picker) */
export function fmtDuration(min: number, tt: (kk: string, ru: string) => string): string {
  const { h, m } = hm(min);
  if (!h) return `${m} ${tt('мин', 'мин')}`;
  return m ? `${h} ${tt('сағ', 'ч')} ${m} ${tt('мин', 'мин')}` : `${h} ${tt('сағ', 'ч')}`;
}
