/* Spec 02 «Тапсырмалар»: assignments with a status, a subject, a due moment, a grade, a note and a link. Pure (no DOM,
   no storage, no React); tested in lib/assignments.test.ts. The data is the student's own deadlines
   (AppState.deadlines, lib/calendar.ts OwnDeadline) on this device; own events (color > 0) are not assignments.
   Due moments are Almaty wall-clock times (UTC+5 all year), so every comparison is on absolute milliseconds and does
   not depend on the device's zone. A deadline without a time is due at the end of its Almaty day. */
import {
  addDays, isClosedStatus, TASK_STATUSES, type OwnDeadline, type Priority, type TaskStatus, type Ymd,
} from './calendar';
import { mentions, type Subject } from './subjects';

export { TASK_STATUSES, isClosedStatus, type TaskStatus };

export const STATUS_LABEL: Record<TaskStatus, { kk: string; ru: string }> = {
  todo: { kk: 'Істеу керек', ru: 'К выполнению' },
  doing: { kk: 'Істеп жатырмын', ru: 'В работе' },
  submitted: { kk: 'Тапсырылды', ru: 'Сдано' },
  graded: { kk: 'Бағаланды', ru: 'Оценено' },
};

/** the status one tap moves to: todo → doing → submitted → graded → todo */
export function nextStatus(s: TaskStatus): TaskStatus {
  return TASK_STATUSES[(TASK_STATUSES.indexOf(s) + 1) % TASK_STATUSES.length];
}

/** an own deadline that is an assignment (not an own event) */
export const isAssignment = (d: Pick<OwnDeadline, 'color'>) => !d.color;

/** set the status and keep `done` in step (done = when it was submitted; 0 while open); a grade stays only when graded */
export function applyStatus(d: OwnDeadline, s: TaskStatus, now: number): void {
  const wasClosed = isClosedStatus(d.status);
  d.status = s;
  if (isClosedStatus(s)) { if (!wasClosed || !d.done) d.done = now; } else d.done = 0;
  if (s !== 'graded') d.grade = null;
}

/** a typed grade: '' → null, 0–100 with at most one decimal (comma or dot), else 'invalid' */
export function parseGrade(raw: string): number | null | 'invalid' {
  const s = raw.trim().replace(',', '.');
  if (!s) return null;
  if (!/^\d{1,3}(\.\d)?$/.test(s)) return 'invalid';
  const n = Number(s);
  return n <= 100 ? n : 'invalid';
}

const ALMATY = '+05:00';
/** the due moment (ms): the time on its Almaty day, or 23:59 for a deadline without a time; null when undated */
export function dueMs(d: Pick<OwnDeadline, 'date' | 'time'>): number | null {
  if (!d.date) return null;
  return Date.parse(`${d.date}T${d.time || '23:59'}:00${ALMATY}`);
}
/** from when it is overdue (ms): just after the due minute, or the next Almaty midnight for a deadline without a time */
export function overdueFrom(d: Pick<OwnDeadline, 'date' | 'time'>): number | null {
  if (!d.date) return null;
  return d.time ? Date.parse(`${d.date}T${d.time}:00${ALMATY}`) + 60_000 : Date.parse(`${addDays(d.date, 1)}T00:00:00${ALMATY}`);
}
/** open and past its due moment */
export function isOverdue(d: Pick<OwnDeadline, 'date' | 'time' | 'done'>, now: number): boolean {
  const o = overdueFrom(d);
  return !d.done && o != null && now >= o;
}

/** what the upcoming order needs of an item (own assignments and pinned/feed items alike) */
export interface UpcomingLike { title: string; date: Ymd; time: string; prio?: Priority; done: number }

const PRIO: Record<Priority, number> = { high: 0, mid: 1, low: 2 };
/** «Upcoming» order: overdue first (the longest overdue on top), then by due moment, undated last; ties by priority
    (high first) and title */
export function compareUpcoming(now: number) {
  return (a: UpcomingLike, b: UpcomingLike): number => {
    const oa = isOverdue(a, now), ob = isOverdue(b, now);
    if (oa !== ob) return oa ? -1 : 1;
    const da = dueMs(a), db = dueMs(b);
    if ((da == null) !== (db == null)) return da == null ? 1 : -1;
    return (da ?? 0) - (db ?? 0) || PRIO[a.prio ?? 'mid'] - PRIO[b.prio ?? 'mid'] || a.title.localeCompare(b.title);
  };
}
/** the open items in «Upcoming» order */
export function upcoming<T extends UpcomingLike>(items: T[], now: number): T[] {
  return items.filter(i => !i.done).sort(compareUpcoming(now));
}

export interface TaskFilter {
  /** a subject id, '' = all, '-' = without a subject */
  subject: string;
  /** '' = all statuses */
  status: TaskStatus | '';
}
export function matchesFilter(d: Pick<OwnDeadline, 'subject' | 'status'>, f: TaskFilter): boolean {
  if (f.subject === '-' ? !!d.subject : f.subject && d.subject !== f.subject) return false;
  return !f.status || d.status === f.status;
}

/** how many assignments are in each status (the board summary) */
export function statusCounts(list: Pick<OwnDeadline, 'status' | 'color'>[]): Record<TaskStatus, number> {
  const out: Record<TaskStatus, number> = { todo: 0, doing: 0, submitted: 0, graded: 0 };
  for (const d of list) if (isAssignment(d)) out[d.status]++;
  return out;
}

/** the subject an old to-do item names in its title (the first one in the list), else '' */
export function guessSubject(title: string, subjects: Pick<Subject, 'id' | 'names'>[]): string {
  return subjects.find(s => mentions(s, title))?.id ?? '';
}

/* ---------- reminders (the server copy, internal/tasks) ---------- */
export interface ReminderCopy { key: string; title: string; dueAt: string; allDay: boolean }

/** the reminder the server should hold for an item now: an open, dated assignment with reminders on, due in the
    future; null otherwise (then any server copy is deleted) */
export function reminderOf(d: OwnDeadline, now: number): ReminderCopy | null {
  if (!isAssignment(d) || !d.remind || d.done || isClosedStatus(d.status) || !/^[A-Za-z0-9_-]{1,64}$/.test(d.id)) return null;
  const due = dueMs(d);
  if (due == null || due <= now) return null;
  return { key: d.id, title: d.title.trim().slice(0, 200), dueAt: `${d.date}T${d.time || '23:59'}:00${ALMATY}`, allDay: !d.time };
}

/** the evening-before (19:00 Almaty) and 2-hours-before moments of a reminder, as the server computes them */
export function reminderTimes(r: Pick<ReminderCopy, 'dueAt'>): { eve: number; h2: number } {
  const due = Date.parse(r.dueAt);
  const day = new Date(due + 5 * 3600_000).toISOString().slice(0, 10);
  return { eve: Date.parse(`${addDays(day, -1)}T19:00:00${ALMATY}`), h2: due - 2 * 3600_000 };
}

/** a short signature of what was sent, so an unchanged copy is not sent again */
export const reminderSig = (r: ReminderCopy) => `${r.dueAt}|${r.allDay ? 1 : 0}|${r.title}`;

/** what to send: PUT the new and changed copies, DELETE the ones the server holds that are no longer wanted */
export function reminderDiff(wanted: ReminderCopy[], synced: Record<string, string>): { put: ReminderCopy[]; del: string[] } {
  const keys = new Set(wanted.map(w => w.key));
  return {
    put: wanted.filter(w => synced[w.key] !== reminderSig(w)),
    del: Object.keys(synced).filter(k => !keys.has(k)),
  };
}

/** the clock, for screens that order by «now» (a render reads it once) */
export const nowMs = () => Date.now();
