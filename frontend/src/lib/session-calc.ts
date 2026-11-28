/* «Сессия калькуляторы»: the Platonus gradebook in what-if mode. The student types hypothetical marks into the empty
   week cells of a subject's groups and sees the predicted ТК, РК, Р of each half, the admission rating and «what do I need
   on the exam». Device-only: the typed marks live in localStorage (components/views/session-calc.tsx), never on the
   server. Pure, no React; tested in session-calc.test.ts.

   The rule below reproduces what KazATU's Platonus shows (checked on 26 real halves of 13 subjects, docs/PLATONUS.md
   «Сессия калькуляторы»):
   - group ТК of a half = the mean of its numeric week marks, «н» counts as 0, «н.п.» / empty / other text are skipped;
   - ТК ОБЩ. = a weighted sum of the group ТК: lecture 0.2, СРСП 0.3, the practical groups (practice / lab / other)
     share the rest equally (0.5 with a lecture, 0.7 without one);
   - РК = the plain mean of the group ТК (Platonus prints it cut down to an integer);
   - Р = (ТК ОБЩ. + РК) / 2, with the unrounded РК;
   - admission = (Р1 + Р2) / 2 (printed rounded), final = 0.6·admission + 0.4·exam (lib/scores.ts GRADING).
   Cases the real pages did not have (only a lecture + СРСП, several practical groups, a group without marks in a half)
   follow the same rule and are a guess: the screen labels every number «болжам». */
import { WEEKS, FIRST_HALF, cellOf, groupKind, mark, type GroupKind } from '@/lib/gradebook';
import type { GradeGroup, GradeSubject } from '@/lib/platonus-view';
import { admission, final, GRADING, needTable, nextReachable } from '@/lib/scores';

/** typed marks of one subject: slot key (`slotKey`) → 0–100 */
export type SubjectTyped = Record<string, number>;
/** typed marks of a term: subject name → its typed marks */
export type TermTyped = Record<string, SubjectTyped>;

/** a group's slot: its stream code (or position when Platonus gave none) and the week */
/** a group's slot id: its stream code and its position (two groups may share a code) */
export const groupId = (g: Pick<GradeGroup, 'code'>, i: number) => `${g.code.trim()}#${i}`;
export const slotKey = (gid: string, week: number) => `${gid}|${week}`;

export const halfWeeks = (half: 1 | 2): number[] => (half === 1 ? Array.from({ length: FIRST_HALF }, (_, i) => i + 1) : Array.from({ length: WEEKS - FIRST_HALF }, (_, i) => FIRST_HALF + 1 + i));

/** the empty week cells of a group: the only ones a student may type into */
export function emptyWeeks(g: Pick<GradeGroup, 'weeks'>): number[] {
  return Array.from({ length: WEEKS }, (_, i) => i + 1).filter(w => cellOf(w, g.weeks[String(w)]).kind === 'empty');
}

/** the marks of one group in a half that count: numbers, «н» as 0, a typed mark in an empty cell */
export function groupMarks(g: Pick<GradeGroup, 'weeks'>, gid: string, half: 1 | 2, typed: SubjectTyped = {}): number[] {
  const out: number[] = [];
  for (const w of halfWeeks(half)) {
    const c = cellOf(w, g.weeks[String(w)]);
    if (c.kind === 'num') out.push(c.value!);
    else if (c.kind === 'abs') out.push(0);
    else if (c.kind === 'empty') { const t = typed[slotKey(gid, w)]; if (typeof t === 'number') out.push(t); }
  }
  return out;
}

const mean = (xs: number[]) => xs.reduce((a, b) => a + b, 0) / xs.length;

/** the ТК ОБЩ. weights of the groups (by kind): lecture 0.2, СРСП 0.3, the practical groups share the rest equally;
    a single group weighs 1; nothing practical left → the lecture and СРСП weights are scaled to sum to 1 */
export function groupWeights(kinds: GroupKind[]): number[] {
  if (kinds.length === 1) return [1];
  const fixed = (k: GroupKind) => (k === 'lecture' ? 0.2 : k === 'srsp' ? 0.3 : null);
  const practical = kinds.filter(k => fixed(k) == null).length;
  const taken = kinds.reduce((s, k) => s + (fixed(k) ?? 0), 0);
  const w = kinds.map(k => fixed(k) ?? (practical ? Math.max(0, 1 - taken) / practical : 0));
  const sum = w.reduce((a, b) => a + b, 0);
  return sum > 0 ? w.map(x => x / sum) : kinds.map(() => 1 / kinds.length);
}

export interface Half {
  /** each group's ТК (null: no mark in this half) in Platonus' order */
  groups: (number | null)[];
  /** ТК ОБЩ. */
  tk: number;
  /** РК unrounded (the plain mean of the group ТК) and as Platonus prints it */
  rkRaw: number; rk: number;
  /** Р */
  r: number;
}

/** one half of a subject; null when no group has a mark in it */
export function halfOf(s: Pick<GradeSubject, 'groups'>, half: 1 | 2, typed: SubjectTyped = {}): Half | null {
  const groups = s.groups.map((g, i) => { const m = groupMarks(g, groupId(g, i), half, typed); return m.length ? mean(m) : null; });
  const live = groups.map((v, i) => ({ v, k: groupKind(s.groups[i].code).kind })).filter((x): x is { v: number; k: GroupKind } => x.v != null);
  if (!live.length) return null;
  const w = groupWeights(live.map(x => x.k));
  const tk = live.reduce((a, x, i) => a + x.v * w[i], 0);
  const rkRaw = mean(live.map(x => x.v));
  return { groups, tk, rkRaw, rk: Math.floor(rkRaw + 1e-9), r: (tk + rkRaw) / 2 };
}

/** Platonus' admission and final print: half up to an integer */
export const roundPl = (x: number) => Math.floor(x + 0.5 + 1e-9);

export interface Prediction {
  h1: Half | null; h2: Half | null;
  /** (Р1 + Р2) / 2 unrounded; Р1 alone while the second half is empty; null with no marks at all */
  admission: number | null;
  /** only one half has marks yet */
  partial: boolean;
  /** the printed (rounded) admission ≥ the minimum; null until both halves are complete */
  admitted: boolean | null;
  /** empty week cells still without a mark (graded or typed) in the term; 0 = the rating is final */
  open: number;
  /** both halves are complete: no open cell left, or Platonus already printed the admission / the exam */
  complete: boolean;
  /** the exam Platonus already has (a number), and the final it gives */
  exam: number | null; final: number | null;
  /** «what do I need on the exam» per letter (lib/scores.ts), only while admitted and the exam is not in */
  need: { letter: string; need: number | null }[] | null;
  reach: { letter: string; need: number } | null;
  /** how many typed marks this subject uses */
  typedCount: number;
}

/** a half with no typed mark keeps Platonus' own printed ТК ОБЩ. / РК / Р when it has them (our rule reproduces them,
    but what Platonus says wins); a half with a typed mark is recomputed */
function halfShown(s: Pick<GradeSubject, 'groups' | 'tk1' | 'rk1' | 'r1' | 'tk2' | 'rk2' | 'r2'>, half: 1 | 2, typed: SubjectTyped): Half | null {
  const calc = halfOf(s, half, typed);
  // only a typed mark still sitting in an empty cell of this half counts (a stale one, since graded, does not)
  const slots = new Set(s.groups.flatMap((g, i) => emptyWeeks(g).filter(w => halfWeeks(half).includes(w)).map(w => slotKey(groupId(g, i), w))));
  const touched = Object.keys(typed).some(k => slots.has(k));
  const r = mark(half === 1 ? s.r1 : s.r2);
  if (touched || r == null) return calc;
  const tk = mark(half === 1 ? s.tk1 : s.tk2), rk = mark(half === 1 ? s.rk1 : s.rk2);
  return { groups: calc?.groups ?? s.groups.map(() => null), tk: tk ?? calc?.tk ?? r, rkRaw: calc?.rkRaw ?? rk ?? r, rk: rk ?? calc?.rk ?? Math.floor(r), r };
}

export function predict(s: Pick<GradeSubject, 'groups' | 'finalControl' | 'admission' | 'tk1' | 'rk1' | 'r1' | 'tk2' | 'rk2' | 'r2'>, typed: SubjectTyped = {}): Prediction {
  const h1 = halfShown(s, 1, typed), h2 = halfShown(s, 2, typed);
  const e = { rk1: h1?.r ?? null, rk2: h2?.r ?? null };
  const adm = admission(e);
  const both = h1 != null && h2 != null;
  // a half that has started is not finished: weeks still empty (not graded, not typed) keep the rating open, so no
  // «admitted» verdict until every empty cell has a mark — unless Platonus already printed the admission or the exam
  const open = s.groups.reduce((n, g, i) => n + emptyWeeks(g).filter(w => typeof typed[slotKey(groupId(g, i), w)] !== 'number').length, 0);
  const printed = mark((s as { admission?: string }).admission) != null || mark(s.finalControl) != null;
  const complete = both && (open === 0 || printed);
  // admitted on the value Platonus prints (rounded half up): 49.6 shows 50 and is admitted, 49.4 shows 49 and is not
  const admitted = complete ? roundPl(adm!) >= GRADING.minAdmission : null;
  // the exam table follows the same edge (lib/scores.ts compares the unrounded rating)
  const g = { ...GRADING, minAdmission: GRADING.minAdmission - 0.5 };
  const exam = mark(s.finalControl);
  const fin = both && exam != null ? final({ ...e, exam }) : null;
  const need = complete && admitted && exam == null ? needTable(e, g) : null;
  const ids = new Set(s.groups.flatMap((g, i) => emptyWeeks(g).map(w => slotKey(groupId(g, i), w))));
  return {
    h1, h2, admission: adm, partial: (h1 == null) !== (h2 == null), admitted, open, complete, exam, final: fin,
    need, reach: need ? nextReachable(e, g) : null, typedCount: Object.keys(typed).filter(k => ids.has(k)).length,
  };
}

/** parse a typed mark: '' → null, an integer or one decimal 0–100, otherwise 'invalid' */
export function parseTyped(raw: string): number | null | 'invalid' {
  const t = raw.trim().replace(',', '.');
  if (!t) return null;
  if (!/^\d{1,3}(\.\d)?$/.test(t)) return 'invalid';
  const n = Number(t);
  return n >= 0 && n <= 100 ? n : 'invalid';
}

/** set or clear one typed mark of a subject; an empty subject is dropped */
export function setTyped(all: TermTyped, subject: string, key: string, v: number | null): TermTyped {
  const cur = { ...(all[subject] ?? {}) };
  if (v == null) delete cur[key]; else cur[key] = v;
  const next = { ...all };
  if (Object.keys(cur).length) next[subject] = cur; else delete next[subject];
  return next;
}
export function clearSubject(all: TermTyped, subject: string): TermTyped {
  const next = { ...all };
  delete next[subject];
  return next;
}

/** the storage key: per account (or this device's guest), academic year and term */
export const storageKey = (user: number | string | null | undefined, year: number, term: number) => `siva.sesscalc.v1:${user ?? 'guest'}:${year}:${term}`;

/** stored typed marks (damaged, foreign or out-of-range values dropped) → a valid map */
export function cleanTyped(raw: unknown): TermTyped {
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return {};
  const out: TermTyped = {};
  for (const [subject, marks] of Object.entries(raw as Record<string, unknown>)) {
    if (!subject || !marks || typeof marks !== 'object' || Array.isArray(marks)) continue;
    const m: SubjectTyped = {};
    for (const [k, v] of Object.entries(marks as Record<string, unknown>)) {
      if (!/\|\d{1,2}$/.test(k) || typeof v !== 'number' || !Number.isFinite(v) || v < 0 || v > 100) continue;
      m[k] = Math.round(v * 10) / 10;
    }
    if (Object.keys(m).length) out[subject] = m;
  }
  return out;
}

/* ---------- the main path: «what will you average in the remaining classes?» ---------- */

/** every empty week cell of a subject as a slot key, in Platonus' group order */
export function emptySlots(s: Pick<GradeSubject, 'groups'>): string[] {
  return s.groups.flatMap((g, i) => emptyWeeks(g).map(w => slotKey(groupId(g, i), w)));
}

/** the typed marks that put one average into every remaining (empty) week of a subject; null clears them all.
    It replaces the subject's typed marks: the single question overrides any per-week edit */
export function fillRemaining(s: Pick<GradeSubject, 'groups'>, avg: number | null): SubjectTyped {
  if (avg == null) return {};
  const v = Math.round(Math.min(100, Math.max(0, avg)) * 10) / 10;
  return Object.fromEntries(emptySlots(s).map(k => [k, v]));
}

/** the one value every remaining week shares (the answer to the question), null when none is typed,
    'mixed' when the weeks were edited one by one (or only some are filled) */
export function uniformAvg(s: Pick<GradeSubject, 'groups'>, typed: SubjectTyped): number | null | 'mixed' {
  const slots = emptySlots(s);
  const vals = slots.map(k => typed[k]).filter((v): v is number => typeof v === 'number');
  if (!vals.length) return null;
  return vals.length === slots.length && vals.every(v => v === vals[0]) ? vals[0] : 'mixed';
}

/** the lowest whole average (0–100) in every remaining week that gets the student admitted; null when even 100 is not
    enough or nothing is left to fill. Admission only grows with the average, so the first hit is the minimum */
export function minAvgForAdmission(s: Parameters<typeof predict>[0]): number | null {
  if (!emptySlots(s).length) return null;
  for (let x = 0; x <= 100; x++) if (predict(s, fillRemaining(s, x)).admitted === true) return x;
  return null;
}

/** how many weeks are still ahead («5 апта қалды»): the weeks after the last one with a real mark («н» counts) that
    still have an empty, untyped cell in some group; a term with gaps only before that week counts its gap weeks */
export function weeksLeft(s: Pick<GradeSubject, 'groups'>, typed: SubjectTyped = {}): number {
  const weeks = new Set<number>();
  let last = 0;
  s.groups.forEach((g, i) => {
    for (let w = 1; w <= WEEKS; w++) { const k = cellOf(w, g.weeks[String(w)]).kind; if ((k === 'num' || k === 'abs') && w > last) last = w; }
    emptyWeeks(g).forEach(w => { if (typeof typed[slotKey(groupId(g, i), w)] !== 'number') weeks.add(w); });
  });
  const ahead = [...weeks].filter(w => w > last).length;
  return ahead || weeks.size;
}

export type CalcStatusKind = 'admitted' | 'not-admitted' | 'no-show' | 'risky' | 'open' | 'exam' | 'none';
export interface CalcStatus {
  kind: CalcStatusKind;
  /** the admission as Platonus would print it (rounded) once complete, else the current one (one decimal) */
  admission: number | null;
  weeksLeft: number;
  /** the lowest average needed in the remaining weeks (minAvgForAdmission), null when not found or nothing left */
  minAvg: number | null;
  /** even 100 in every remaining week gives a «not admitted» verdict (an unknown verdict is not «unreachable») */
  unreachable: boolean;
  /** Platonus' own word in the exam column: «недоп.» (not admitted) or «н» (did not come to the exam) */
  platonus: 'not-admitted' | 'no-show' | null;
}

/** the exam column's own verdict: «недоп.» / «недопуск» → not admitted, «н» → did not come to the exam */
export function examWord(raw: string | undefined | null): 'not-admitted' | 'no-show' | null {
  const t = (raw ?? '').trim().toLowerCase();
  if (t.startsWith('недоп')) return 'not-admitted';
  if (t === 'н' || t === 'н.') return 'no-show';
  return null;
}

/** «недоп.» while the term still has empty weeks is Platonus saying «marks not complete yet», not a verdict */
export function pendingNotAdmitted(s: Pick<GradeSubject, 'groups' | 'finalControl'>): boolean {
  return examWord(s.finalControl) === 'not-admitted' && emptySlots(s).length > 0;
}

/** the subject as the calculator reads it: a pending «недоп.» (above) and the admission printed with it are set aside, so
    the term counts as still running and the student's own forecast decides; otherwise the subject as it is */
export function forCalc<T extends Pick<GradeSubject, 'groups' | 'finalControl' | 'admission'>>(s: T): T {
  return pendingNotAdmitted(s) ? { ...s, finalControl: '', admission: '' } : s;
}

/** «not admitted» for sure: filling every remaining week with 100 still gives admitted === false */
export function admissionUnreachable(s: Parameters<typeof predict>[0]): boolean {
  return emptySlots(s).length > 0 && predict(s, fillRemaining(s, 100)).admitted === false;
}

/** a subject's status in words for the list: Platonus' «н» and a final «недоп.» (no empty week left) in the exam column
    win — a «недоп.» while weeks are still empty only means the marks are incomplete, so the forecast decides; the exam mark is in →
    «exam»; complete → admitted or not; still open → «risky» when the rating so far is under the minimum or admission is
    surely out of reach, else «open». A closed term (the exam column filled) with nothing typed shows the admission
    Platonus printed */
export function subjectStatus(raw: Parameters<typeof predict>[0], typed: SubjectTyped = {}): CalcStatus {
  const pending = pendingNotAdmitted(raw);
  const s = forCalc(raw);
  const p = predict(s, typed);
  const left = weeksLeft(s, typed);
  const minAvg = minAvgForAdmission(s);
  const unreachable = admissionUnreachable(s);
  const printed = mark((s as { admission?: string }).admission);
  const word = pending ? 'not-admitted' as const : examWord(s.finalControl);
  const base = { weeksLeft: 0, minAvg, unreachable, platonus: word };
  const shownAdm = printed != null ? roundPl(printed) : p.admission != null ? roundPl(p.admission) : null;
  if (word === 'not-admitted' && !pending) return { ...base, kind: 'not-admitted', admission: shownAdm };
  if (word === 'no-show') return { ...base, kind: 'no-show', admission: shownAdm };
  // the term is closed (the exam column has a mark or other text) and nothing is typed: Platonus' printed admission wins
  if (s.finalControl.trim() && printed != null && !p.typedCount) {
    if (p.exam != null) return { ...base, kind: 'exam', admission: roundPl(printed) };
    return { ...base, kind: roundPl(printed) >= GRADING.minAdmission ? 'admitted' : 'not-admitted', admission: roundPl(printed) };
  }
  if (p.admission == null) return { ...base, kind: 'none', admission: null, weeksLeft: left };
  if (p.exam != null) return { ...base, kind: 'exam', admission: roundPl(p.admission) };
  if (p.complete) return { ...base, kind: p.admitted ? 'admitted' : 'not-admitted', admission: roundPl(p.admission) };
  const risky = roundPl(p.admission) < GRADING.minAdmission || unreachable;
  return { ...base, kind: risky ? 'risky' : 'open', admission: Math.round(p.admission * 10) / 10, weeksLeft: left };
}

/** list order: where the student must act first */
export const STATUS_RANK: Record<CalcStatusKind, number> = { 'not-admitted': 0, 'no-show': 0, risky: 1, open: 2, admitted: 3, exam: 4, none: 5 };
