/* Quiz homework (FEATURE_QUIZHW, backend/internal/quiz/homework.go; the Go code wins): API shapes and calls, and the
   pure step that puts the homework given to the student into their assignments (lib/assignments.ts — an own deadline
   with id `qhw-<id>`, the subject guessed from the homework's subject, a link to the homework). Answer keys never
   reach the client: a homework attempt answers right / wrong per question only. */
import { almatyHm, almatyYmd, isClosedStatus, type OwnDeadline } from './calendar';
import type { Subject } from './subjects';
import { guessSubject } from './assignments';

export interface Homework {
  id: number;
  code: string;
  /** the owner only */
  quizId?: number;
  title: string;
  subject: string;
  note: string;
  /** RFC 3339 */
  dueAt: string;
  maxAttempts: number;
  groupId: number | null;
  groupName?: string;
  questionCount: number;
  timePerQuestion: number;
  shuffle: boolean;
  closed: boolean;
  isOwner: boolean;
  attemptsUsed: number;
  bestPercentage: number | null;
  /** owner: students with at least one attempt / assigned students */
  completed?: number;
  assigned?: number;
  createdAt: string;
}
export interface HomeworkMine { assigned: Homework[]; created: Homework[] }
export interface HomeworkAnswer { position: number; questionId: number; graded: boolean; isCorrect: boolean; credit: number }
export interface HomeworkResult {
  attemptId: number; score: number; maxScore: number; percentage: number; correctCount: number; total: number;
  attemptsLeft: number; answers: HomeworkAnswer[];
}
export interface ReportStudent { name: string; attempts: number; best: number | null; lastAt: string | null }
export interface ReportQuestion { questionId: number; position: number; prompt: string; correct: number; answered: number; rate: number }
export interface HomeworkReport {
  homework: Homework; assigned: number; completed: number; students: ReportStudent[];
  /** best scores in 0–19, 20–39, 40–59, 60–79, 80–100 */
  distribution: number[];
  hardest: ReportQuestion[];
  average: number | null;
}

/** the id an assignment made from homework has on the device */
export const hwTaskId = (id: number) => `qhw-${id}`;
const HW_ID = /^qhw-\d+$/;
export const isHomeworkTask = (d: Pick<OwnDeadline, 'id'>) => HW_ID.test(d.id);

/** «date» 'YYYY-MM-DD' + «time» 'HH:MM' (Almaty wall clock, UTC+5) → RFC 3339; '' when either is malformed */
export function dueInput(date: string, time: string): string {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(date) || !/^([01]\d|2[0-3]):[0-5]\d$/.test(time)) return '';
  const ms = Date.parse(`${date}T${time}:00+05:00`);
  return Number.isNaN(ms) ? '' : `${date}T${time}:00+05:00`;
}

/** the label of distribution bucket i */
export const BUCKETS = ['0–19%', '20–39%', '40–59%', '60–79%', '80–100%'];

/** attempts the student still has (0 when closed) */
export function attemptsLeft(h: Pick<Homework, 'maxAttempts' | 'attemptsUsed' | 'closed'>): number {
  return h.closed ? 0 : Math.max(0, h.maxAttempts - h.attemptsUsed);
}

/**
 * The assignments after merging the homework given to the student (GET /api/quiz/homework/mine → assigned).
 * New homework becomes an assignment (status «todo», or «submitted» once attempted); an existing one keeps the
 * student's own status, priority, note and grade, but takes the title, due moment and link from the server, and is
 * marked «submitted» after the first attempt. Homework the server no longer lists (withdrawn, the student left the
 * group) is dropped while still open. Returns null when nothing changed.
 */
export function mergeHomework(
  list: OwnDeadline[], assigned: Homework[], subjects: Pick<Subject, 'id' | 'names'>[], now: number, origin: string,
): OwnDeadline[] | null {
  const byId = new Map(list.map(d => [d.id, d]));
  const live = new Set<string>();
  const out: OwnDeadline[] = [];
  let changed = false;
  for (const h of assigned) {
    if (h.isOwner || !h.dueAt || Number.isNaN(Date.parse(h.dueAt))) continue;
    const id = hwTaskId(h.id);
    live.add(id);
    const date = almatyYmd(h.dueAt), time = almatyHm(h.dueAt);
    const link = `${origin}/quiz/hw/${h.code}`;
    const title = h.title.slice(0, 200);
    const old = byId.get(id);
    if (!old) {
      const done = h.attemptsUsed > 0;
      out.push({
        id, title, date, time, note: [h.groupName, h.note].filter(Boolean).join(' · ').slice(0, 2000), created: now,
        prio: 'mid', done: done ? now : 0, end: '', place: '', color: 0, status: done ? 'submitted' : 'todo',
        subject: guessSubject(`${h.subject} ${h.title}`, subjects), grade: null, link, remind: true,
      });
      changed = true;
      continue;
    }
    const next = { ...old, title, date, time, link, color: 0 };
    if (h.attemptsUsed > 0 && !isClosedStatus(next.status)) { next.status = 'submitted'; next.done = now; }
    if (next.title !== old.title || next.date !== old.date || next.time !== old.time || next.link !== old.link
      || next.status !== old.status || next.color !== old.color) changed = true;
    byId.set(id, next);
  }
  const kept: OwnDeadline[] = [];
  for (const d of list) {
    if (isHomeworkTask(d) && !live.has(d.id) && !isClosedStatus(d.status)) { changed = true; continue; }
    kept.push(byId.get(d.id) ?? d);
  }
  return changed ? [...kept, ...out] : null;
}
