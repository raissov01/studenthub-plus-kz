/* Study groups and the group timetable (FEATURE_GROUPS) on the client: API shapes (backend/internal/groups, docs/groups.md;
   the Go code wins), the week parity (numerator / denominator weeks from the semester start), one day's classes with the
   starosta's one-day changes applied, the merge with the student's own device-only timetable, and the paste / CSV
   parser for fast entry. Pure: no React, no storage, so unit tests import it. */
import type { ClassItem, TimetableEntry } from '@/lib/types';

export type Kind = 'lecture' | 'practice' | 'lab';
export type Parity = 'every' | 'num' | 'den';
export const KINDS: Kind[] = ['lecture', 'practice', 'lab'];
export const PARITIES: Parity[] = ['every', 'num', 'den'];

export interface Group {
  id: number; university: string; name: string; join_code: string; semester_start: string | null;
  role: 'member' | 'starosta'; members: number;
}
export interface GroupEntry {
  id: number; group_id: number; wd: number; t: string; end: string; subject: string; room: string; teacher: string;
  kind: Kind; parity: Parity;
}
export interface GroupOverride {
  entry_id: number; group_id: number; date: string; cancelled: boolean; room: string | null; t: string | null; end: string | null; note: string | null;
}
export interface Broadcast { id: number; group_id: number; body: string; due_date: string | null; link_url: string | null; created_at: string; poll?: Poll }
/** a poll in a starosta announcement: votes / total are null until the viewer may see results (voted, starosta, closed) */
export interface Poll {
  question: string; options: { idx: number; label: string; votes: number | null }[]; closes_at: string; closed: boolean;
  my_vote: number | null; total: number | null;
}
export interface PollIn { question: string; options: string[]; closes_on: string }
/** a member's pending verification request as the starosta sees it (GET /api/groups/{id}/verifications) */
export interface VerifyRequest { id: number; user_id: number; name: string | null; note: string | null; created_at: string }
export interface VerifyQueue { can_verify: boolean; used: number; limit: number; requests: VerifyRequest[] }
export interface Member { user_id: number; name: string | null; username: string | null; role: 'member' | 'starosta'; joined_at: string }
export interface Mine { groups: Group[]; entries: GroupEntry[]; overrides: GroupOverride[]; broadcasts: Broadcast[]; today: string }
export interface GroupDetail { group: Group; entries: GroupEntry[]; overrides: GroupOverride[]; broadcasts: Broadcast[]; members?: Member[] }
/** what the starosta sends for one class */
export type EntryIn = Omit<GroupEntry, 'id' | 'group_id'>;

export const EMPTY_MINE: Mine = { groups: [], entries: [], overrides: [], broadcasts: [], today: '' };

const YMD = /^\d{4}-\d{2}-\d{2}$/;
const HM = /^([01]\d|2[0-3]):[0-5]\d$/;

/** days since 1970-01-01 of a 'YYYY-MM-DD' calendar date (no clock, no DST) */
export function dayNum(ymd: string): number {
  const [y, m, d] = ymd.split('-').map(Number);
  return Math.floor(Date.UTC(y, m - 1, d) / 86400000);
}
/** Monday = 0 … Sunday = 6 (1970-01-01 was a Thursday) */
export const weekdayNum = (n: number) => (((n + 3) % 7) + 7) % 7;
export const weekdayYmd = (ymd: string) => weekdayNum(dayNum(ymd));

/** 'num' for the week of the semester start and every second week from it (both directions), else 'den'; weeks run Monday–Sunday */
export function weekParity(semesterStart: string, ymd: string): 'num' | 'den' {
  const a = dayNum(semesterStart), b = dayNum(ymd);
  const weeks = Math.round(((b - weekdayNum(b)) - (a - weekdayNum(a))) / 7);
  return Math.abs(weeks) % 2 === 0 ? 'num' : 'den';
}

/** whether a weekly class happens on a date; without a semester start numerator / denominator classes show every week */
export function occurs(e: Pick<GroupEntry, 'wd' | 'parity'>, ymd: string, semesterStart: string | null): boolean {
  if (weekdayYmd(ymd) !== e.wd) return false;
  if (e.parity === 'every' || !semesterStart || !YMD.test(semesterStart)) return true;
  return weekParity(semesterStart, ymd) === e.parity;
}

export interface Occurrence extends GroupEntry { date: string; cancelled: boolean; changed: boolean; note: string; group: string }

/** one date's group classes: parity applied, then the override of that date (its room / time replace the entry's;
    a cancelled class stays in the list, marked) */
export function groupDay(m: Mine, ymd: string): Occurrence[] {
  const groups = new Map(m.groups.map(g => [g.id, g]));
  const ov = new Map(m.overrides.filter(o => o.date === ymd).map(o => [o.entry_id, o]));
  const out: Occurrence[] = [];
  for (const e of m.entries) {
    const g = groups.get(e.group_id);
    if (!g || !occurs(e, ymd, g.semester_start)) continue;
    const o = ov.get(e.id);
    const oc: Occurrence = { ...e, date: ymd, cancelled: false, changed: false, note: '', group: g.name };
    if (o) {
      oc.changed = true;
      oc.cancelled = o.cancelled;
      if (o.room !== null) oc.room = o.room;
      if (o.t && o.end) { oc.t = o.t; oc.end = o.end; }
      if (o.note) oc.note = o.note;
    }
    out.push(oc);
  }
  return out.sort((a, b) => a.t.localeCompare(b.t) || a.subject.localeCompare(b.subject));
}

/** a class the screens show: the group's and the student's own, merged */
export interface DayClass extends ClassItem { key: string; cancelled?: boolean; changed?: boolean; group?: string; teacher?: string; note?: string; parity?: Parity }

const norm = (s: string) => s.toLowerCase().replace(/ё/g, 'е').replace(/\s+/g, ' ').trim();

/** the classes of one date: group classes plus the student's own device entries for that weekday; an own entry at the same
    start time with the same subject as a group class is the same class and is shown once (the group's, it has the changes) */
export function classesForDate(own: TimetableEntry[], m: Mine | null, ymd: string, kindLabel: (k: Kind) => string = k => k): DayClass[] {
  const group = m ? groupDay(m, ymd) : [];
  const out: DayClass[] = group.map(o => ({
    key: `g${o.id}`, t: o.t, end: o.end, name: o.subject, room: o.room, kind: kindLabel(o.kind), cancelled: o.cancelled, changed: o.changed,
    group: o.group, teacher: o.teacher, note: o.note, parity: o.parity,
  }));
  const taken = new Set(group.map(o => o.t + '|' + norm(o.subject)));
  const wd = weekdayYmd(ymd);
  for (const e of own) {
    if (e.wd !== wd || taken.has(e.t + '|' + norm(e.name))) continue;
    out.push({ key: 'own' + e.id, t: e.t, end: e.end, name: e.name, room: e.room, kind: e.kind });
  }
  return out.sort((a, b) => a.t.localeCompare(b.t));
}

const toMin = (t: string) => { const [h, mm] = t.split(':').map(Number); return h * 60 + mm; };

/** the class of a date that has not ended at minute `mins` (in progress or next); cancelled classes are skipped */
export function nextOf(list: DayClass[], mins: number): DayClass | null {
  return list.find(c => !c.cancelled && toMin(c.end) > mins) || null;
}

/** local 'YYYY-MM-DD' of a Date */
export function ymdOf(d: Date): string {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
}

/* ---------- fast entry ---------- */

const KIND_WORDS: [Kind, RegExp][] = [
  ['lab', /(лаб|зертхан|lab)/i],
  ['practice', /(прак|семин|practi|sem)/i],
  ['lecture', /(лек|дәріс|дарис|lect)/i],
];
/** a free-text kind («Дәріс», «Практика», «Лаб.») -> the API kind; unknown -> lecture */
export function guessKind(s: string): Kind {
  for (const [k, re] of KIND_WORDS) if (re.test(s)) return k;
  return 'lecture';
}
const PARITY_WORDS: [Parity, RegExp][] = [
  ['num', /^(num|числ|алым|чис|1|a|а)$/i],
  ['den', /^(den|знам|бөлім|бол|зн|2|b|б)$/i],
];
export function guessParity(s: string): Parity {
  const x = s.trim().replace(/[.\s].*$/, '');
  for (const [p, re] of PARITY_WORDS) if (re.test(x) || re.test(s.trim())) return p;
  return 'every';
}
const DAY_WORDS: RegExp[] = [
  /^(пн|пон|дүй|дуй|mon|1)/i, /^(вт|втор|сей|tue|2)/i, /^(ср|сред|сәр|сар|wed|3)/i, /^(чт|чет|бей|thu|4)/i,
  /^(пт|пят|жұм|жум|fri|5)/i, /^(сб|суб|сен|sat|6)/i, /^(вс|вос|жек|sun|7)/i,
];
/** «Дүйсенбі», «Пн», «mon», «1» -> 0 … 6; -1 when not a day */
export function parseDay(s: string): number {
  const x = s.trim().toLowerCase();
  if (!x) return -1;
  return DAY_WORDS.findIndex(re => re.test(x));
}
const pad = (t: string) => (/^\d:\d\d$/.test(t) ? '0' + t : t);
/** «8:00-9:20», «08.00–09.20», «08:00» (+80 min) -> [start, end] or null */
export function parseTimes(s: string): [string, string] | null {
  const m = s.trim().replace(/\./g, ':').match(/^(\d{1,2}:\d\d)\s*(?:[-–—]\s*(\d{1,2}:\d\d))?$/);
  if (!m) return null;
  const a = pad(m[1]);
  const b = m[2] ? pad(m[2]) : addMin(a, 80);
  return HM.test(a) && HM.test(b) && b > a ? [a, b] : null;
}
function addMin(t: string, n: number): string {
  const m = Math.min(23 * 60 + 59, toMin(t) + n);
  return `${String(Math.floor(m / 60)).padStart(2, '0')}:${String(m % 60).padStart(2, '0')}`;
}

export interface ParsedRows { rows: EntryIn[]; errors: number[] }
/** a pasted table (from Excel / Google Sheets: tabs; or CSV with , or ;), one class per line:
    day, time («08:00-09:20»), subject, room, teacher, kind, parity. A header line and empty lines are skipped.
    errors: 1-based numbers of the lines that could not be read. */
export function parsePaste(text: string): ParsedRows {
  const rows: EntryIn[] = [];
  const errors: number[] = [];
  text.replace(/\r/g, '').split('\n').forEach((line, i) => {
    if (!line.trim()) return;
    const sep = line.includes('\t') ? '\t' : line.includes(';') ? ';' : ',';
    const cells = splitCsv(line, sep).map(c => c.trim());
    const wd = parseDay(cells[0] ?? '');
    const times = parseTimes(cells[1] ?? '');
    const subject = (cells[2] ?? '').slice(0, 120);
    if (wd < 0 || !times || !subject) {
      if (i === 0 && wd < 0) return; // a header line
      errors.push(i + 1);
      return;
    }
    rows.push({
      wd, t: times[0], end: times[1], subject, room: (cells[3] ?? '').slice(0, 40), teacher: (cells[4] ?? '').slice(0, 80),
      kind: guessKind(cells[5] ?? ''), parity: guessParity(cells[6] ?? ''),
    });
  });
  return { rows, errors };
}
function splitCsv(line: string, sep: string): string[] {
  const out: string[] = [];
  let cur = '', q = false;
  for (let i = 0; i < line.length; i++) {
    const c = line[i];
    if (q) {
      if (c === '"' && line[i + 1] === '"') { cur += '"'; i++; } else if (c === '"') q = false; else cur += c;
    } else if (c === '"' && !cur.trim()) q = true;
    else if (c === sep) { out.push(cur); cur = ''; } else cur += c;
  }
  out.push(cur);
  return out;
}

/** the student's own device timetable as group classes («import my timetable into the group») */
export function fromManual(list: TimetableEntry[]): EntryIn[] {
  return list.map(e => ({ wd: e.wd, t: e.t, end: e.end, subject: e.name, room: e.room, teacher: '', kind: guessKind(e.kind), parity: 'every' as Parity }));
}

/** the same class repeated on other weekdays («copy a row, repeat on other days») */
export const repeatOn = (e: EntryIn, days: number[]): EntryIn[] => days.filter(d => d !== e.wd && d >= 0 && d <= 6).map(wd => ({ ...e, wd }));

/** join links: the site (/group?join=CODE) and the bot (t.me/<bot>?start=group_CODE) */
export function joinLinks(code: string, origin: string, bot: string): { web: string; tg: string | null } {
  return { web: `${origin}/group?join=${code}`, tg: bot ? `https://t.me/${bot}?start=group_${code}` : null };
}

/** whatever was cached or received -> a valid Mine (bad rows dropped) */
export function cleanMine(raw: unknown): Mine {
  if (!raw || typeof raw !== 'object') return EMPTY_MINE;
  const x = raw as Partial<Mine>;
  const arr = <T,>(v: unknown, ok: (r: T) => boolean): T[] => (Array.isArray(v) ? (v as T[]).filter(r => r && typeof r === 'object' && ok(r)) : []);
  return {
    groups: arr<Group>(x.groups, g => typeof g.id === 'number' && typeof g.name === 'string'),
    entries: arr<GroupEntry>(x.entries, e => typeof e.id === 'number' && Number.isInteger(e.wd) && HM.test(e.t) && HM.test(e.end) && typeof e.subject === 'string'),
    overrides: arr<GroupOverride>(x.overrides, o => typeof o.entry_id === 'number' && typeof o.date === 'string' && YMD.test(o.date)),
    broadcasts: arr<Broadcast>(x.broadcasts, b => typeof b.id === 'number' && typeof b.body === 'string'),
    today: typeof x.today === 'string' ? x.today : '',
  };
}

/* ---------- polls in announcements ---------- */

/** the poll the form would send, or an error code (the server checks the same: question 1–200, 2–6 different options
    of 1–80 characters, a closing day from today to 60 days ahead) */
export function pollInput(question: string, options: string[], closesOn: string, today: string): PollIn | 'question' | 'options' | 'date' {
  const one = (s: string) => s.replace(/\s+/g, ' ').trim();
  const q = one(question);
  if (!q || q.length > 200) return 'question';
  const opts = options.map(one).filter(Boolean);
  if (opts.length < 2 || opts.length > 6 || opts.some(o => o.length > 80) || new Set(opts.map(o => o.toLowerCase())).size !== opts.length) return 'options';
  if (!YMD.test(closesOn) || !YMD.test(today) || dayNum(closesOn) < dayNum(today) || dayNum(closesOn) > dayNum(today) + 60) return 'date';
  return { question: q, options: opts, closes_on: closesOn };
}

/** an option's share of the votes in whole percent (0 without votes) */
export const pollShare = (votes: number | null, total: number | null) => (votes && total ? Math.round((votes / total) * 100) : 0);
