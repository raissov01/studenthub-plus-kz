/* «Бүгін» (the home tab): which dated items it shows. Owner rule: only what is the student's own — own tasks, exams,
   classes, application follow-ups, the group's dated announcements — plus the catalogue items (opportunities, jobs,
   events) the student explicitly asked to be reminded of («Дедлайнды еске сал» or «Күнтізбеге қосу»). Never the whole
   catalogue. The calendar items already apply that rule (components/views/calendar.tsx calItems with lib/oppremind.ts
   catalogueVisible), so the default `reminded` lets every catalogue item that reaches here through; a caller with an
   unfiltered list passes its own. Pure: no React, tested in today.test.ts. */
import { addDays, type Ymd } from '@/lib/calendar';
import type { CalKind } from '@/lib/caltasks';

export interface DatedItem { key: string; kind: CalKind; date: Ymd; time?: string; done: number; pin?: unknown }

/** the student's own: never from the catalogue */
export function isPersonal(it: DatedItem): boolean {
  if (it.kind === 'own' || it.kind === 'exam' || it.kind === 'class') return true;
  return it.key.startsWith('follow:') || it.key.startsWith('gb:');
}

/** the default «asked to be reminded»: the list was filtered upstream (calItems) */
export const pinnedReminder = (it: DatedItem) => !!it.pin;
const upstream = () => true;

/** shown on «Бүгін»: personal items or reminded catalogue items */
export function onToday(it: DatedItem, reminded: (it: DatedItem) => boolean = upstream): boolean {
  return isPersonal(it) || reminded(it);
}

/** the «Мерзімі жақын» list: the student's own open items due within `days` (7, the Classroom «Due soon» window) and
    overdue own tasks, plus every upcoming catalogue item the student asked to be reminded of (they asked: shown until
    the deadline); overdue first, then by date and time; at most `max` (5) */
export function remindedDeadlines<T extends DatedItem>(items: T[], o: { today: Ymd; reminded?: (it: DatedItem) => boolean; days?: number; max?: number }): T[] {
  const last = addDays(o.today, o.days ?? 7);
  const r = o.reminded ?? upstream;
  return items
    .filter(it => !it.done && it.kind !== 'class' && onToday(it, r)
      && (isPersonal(it)
        ? (it.date >= o.today && it.date <= last) || (it.kind === 'own' && it.date < o.today)
        : it.date >= o.today))
    .sort((a, b) => (a.date < o.today ? 0 : 1) - (b.date < o.today ? 0 : 1) || a.date.localeCompare(b.date) || (a.time ?? '').localeCompare(b.time ?? ''))
    .slice(0, o.max ?? 5);
}

/* ---------- «Жаңа баға»: a Platonus mark is new only against what the student has already seen ---------- */
export interface MarkRow { name: string; mark: string }
export interface SeenMarks { uid: number; marks: Record<string, string> }
export const MARKS_KEY = 'siva.today.marks.v1';
type MarkKV = Pick<Storage, 'getItem' | 'setItem'>;

/** the marks the student has already seen on this device, for this account (null: none recorded yet, or another account's) */
export function readSeenMarks(ls: MarkKV | null, uid: number): Record<string, string> | null {
  try {
    const j = JSON.parse(ls?.getItem(MARKS_KEY) || 'null') as Partial<SeenMarks> | null;
    if (!j || j.uid !== uid || !j.marks || typeof j.marks !== 'object') return null;
    const out: Record<string, string> = {};
    for (const [k, v] of Object.entries(j.marks)) if (typeof v === 'string') out[k] = v;
    return out;
  } catch { return null; }
}
export function writeSeenMarks(ls: MarkKV | null, uid: number, rows: MarkRow[]): void {
  const marks: Record<string, string> = {};
  for (const r of rows) marks[r.name] = r.mark;
  try { ls?.setItem(MARKS_KEY, JSON.stringify({ uid, marks } satisfies SeenMarks)); } catch { /* private mode: nothing is remembered, nothing is called new */ }
}
/** the marks that differ from the last seen ones (a subject not seen before counts). Nothing recorded yet: none is new
    (the first look only sets the baseline), never «new» just because the list was never compared */
export function freshMarks(rows: MarkRow[], seen: Record<string, string> | null): MarkRow[] {
  if (!seen) return [];
  return rows.filter(r => r.mark && seen[r.name] !== r.mark);
}
