/* GPA what-if simulator: pure functions, no React, nothing leaves the device. The letter → points table is the app's
   own (GRADES in lib/data/static.ts, the KZ 4.0 scale) and a typed 0–100 score becomes a letter through the existing
   GRADING table (lib/scores.ts letter()). Averages are weighted by credits and rounded to 2 decimals, as the GPA
   calculator always did. Scholarship / grant thresholds are NOT known here: the student types their own. */
import { GRADES } from '@/lib/data/static';
import { letter as letterOfScore, parseScore } from '@/lib/scores';

export type Item = { cr: number; g: string };
export type PastSubject = { n: string; cr: number; l: string };
/** where the student stands before the semester: either a typed GPA + credits or computed from `past` */
export type Standing = { gpa: number | null; credits: number };
/** device state of the simulator (AppState.gpaSim) */
export type GpaSim = {
  /** typed cumulative GPA and earned credits; null = take them from the profile */
  gpa: number | null;
  credits: number | null;
  /** past subjects; when `usePast` is on and the list is not empty the standing is computed from it */
  past: PastSubject[];
  usePast: boolean;
  /** the student's own threshold chip (scholarship, grant, honours…); null = none */
  threshold: number | null;
  /** retake what-if: index in `past` and the new letter */
  retake: { i: number; l: string } | null;
};
/** typed input a later import from Platonus will fill */
export type Transcript = { gpa: number | null; credits: number; subjects?: PastSubject[] };

export const round2 = (x: number) => Math.round(x * 100 + 1e-9) / 100;
export const emptyGpaSim = (): GpaSim => ({ gpa: null, credits: null, past: [], usePast: false, threshold: null, retake: null });

const norm = (s: string) => s.trim().toUpperCase().replace(/[−–—]/g, '-');
export const LETTERS = GRADES.map(g => g[0]);

/** a letter ('B+', 'b-', 'В−' is not accepted) or a 0–100 score → the letter; null if it is neither */
export function toLetter(raw: string): string | null {
  const t = norm(raw);
  if (!t) return null;
  if (t === 'FX') return 'F';
  if (LETTERS.includes(t)) return t;
  const sc = parseScore(raw);
  return sc == null || sc === 'invalid' ? null : letterOfScore(sc);
}

/** grade points of a letter or score; null if unknown */
export function pointsOf(raw: string): number | null {
  const l = toLetter(raw);
  const row = l == null ? undefined : GRADES.find(g => g[0] === l);
  return row ? row[1] : null;
}

const okCr = (cr: number) => Number.isFinite(cr) && cr > 0;

/** credit-weighted GPA of graded items; items with unknown grade or no credits are skipped. null without credits */
export function weighted(items: Item[]): { gpa: number | null; credits: number } {
  let cr = 0, pts = 0;
  for (const it of items) {
    const p = pointsOf(it.g);
    if (p == null || !okCr(it.cr)) continue;
    cr += it.cr; pts += it.cr * p;
  }
  return { gpa: cr > 0 ? round2(pts / cr) : null, credits: cr };
}

export const standingFromSubjects = (past: PastSubject[]): Standing => weighted(past.map(s => ({ cr: s.cr, g: s.l })));

/** the hook for a later Platonus import: a transcript becomes a standing (its subject list wins when it has one) */
export function fromTranscript(t: Transcript): { standing: Standing; sim: Pick<GpaSim, 'gpa' | 'credits' | 'past' | 'usePast'> } {
  const past = (t.subjects ?? []).filter(s => okCr(s.cr) && toLetter(s.l) != null).map(s => ({ n: s.n, cr: s.cr, l: toLetter(s.l) as string }));
  const usePast = past.length > 0;
  const gpa = t.gpa != null && Number.isFinite(t.gpa) ? round2(Math.max(0, Math.min(4, t.gpa))) : null;
  const credits = Math.max(0, Math.round(t.credits) || 0);
  return { standing: usePast ? standingFromSubjects(past) : { gpa, credits }, sim: { gpa, credits, past, usePast } };
}

/** the simulator's inputs with a connected Platonus transcript under them: what the student typed wins, an empty field
    takes the transcript's GPA / credits, and the transcript's subjects are used while the student listed none. Both the
    «Ағымдағы GPA» card and the simulator read this, so they never disagree */
export function withTranscript(manual: GpaSim, t: Transcript | null | undefined): GpaSim {
  const plat = fromTranscript(t ?? { gpa: null, credits: 0 });
  if (plat.sim.gpa == null && !(plat.sim.credits ?? 0)) return manual;
  return { ...manual, gpa: manual.gpa ?? plat.sim.gpa, credits: manual.credits ?? (plat.sim.credits || null), ...(manual.past.length ? {} : { past: plat.sim.past, usePast: plat.sim.usePast }) };
}

/** the standing the simulator starts from: computed from past subjects, else typed values, else the profile's */
export function currentStanding(sim: GpaSim, profile: { gpa: number | null; credits: number }): Standing {
  if (sim.usePast && sim.past.length) return standingFromSubjects(sim.past);
  const gpa = sim.gpa ?? profile.gpa;
  const credits = sim.credits ?? profile.credits;
  return { gpa: gpa == null ? null : round2(gpa), credits: Math.max(0, credits || 0) };
}

export type Projection = { semGpa: number | null; semCredits: number; newGpa: number | null; newCredits: number; delta: number | null };

/** this semester's GPA and the new cumulative GPA; with no earned credits the cumulative is the semester GPA */
export function project(st: Standing, plan: Item[]): Projection {
  const sem = weighted(plan);
  const base = st.gpa != null && st.credits > 0 ? { pts: st.gpa * st.credits, cr: st.credits } : { pts: 0, cr: 0 };
  const cr = base.cr + sem.credits;
  const newGpa = sem.gpa == null ? (st.gpa != null && st.credits > 0 ? round2(st.gpa) : null)
    : round2((base.pts + sem.gpa * sem.credits) / cr);
  const delta = newGpa != null && st.gpa != null && st.credits > 0 ? round2(newGpa - round2(st.gpa)) : null;
  return { semGpa: sem.gpa, semCredits: sem.credits, newGpa, newCredits: cr, delta };
}

/** lowest letter whose points reach `need` (need in (0, 4]); null if above 4 */
export function letterFor(need: number): string | null {
  if (need > 4 + 1e-9) return null;
  const hit = GRADES.slice().reverse().find(g => g[1] >= need - 1e-9);
  return hit ? hit[0] : null;
}

export type Target =
  | { status: 'nocredits' }              // nothing to spread the grades over
  | { status: 'met'; need: number }       // reached even with all F (need <= 0)
  | { status: 'unreachable'; need: number; maxGpa: number } // would need more than 4.0 ; maxGpa = best possible cumulative
  | { status: 'ok'; need: number; letter: string; below: string[] };

/** the minimum average GPA on `credits` remaining credits that lifts the cumulative to `target`, the letter that
    covers it, and (when planned subjects are given) which of them are expected below that letter */
export function solveTarget(st: Standing, target: number, credits: number, plan: { n: string; cr: number; g: string }[] = []): Target {
  if (!okCr(credits)) return { status: 'nocredits' };
  const base = st.gpa != null && st.credits > 0 ? st.gpa * st.credits : 0;
  const baseCr = st.gpa != null && st.credits > 0 ? st.credits : 0;
  const need = round2((target * (baseCr + credits) - base) / credits);
  if (need <= 0) return { status: 'met', need: 0 };
  if (need > 4) return { status: 'unreachable', need, maxGpa: round2((base + 4 * credits) / (baseCr + credits)) };
  const l = letterFor(need) as string;
  const lp = pointsOf(l) as number;
  const below = plan.filter(x => { const p = pointsOf(x.g); return p != null && p < lp - 1e-9; }).map(x => x.n || '—');
  return { status: 'ok', need, letter: l, below };
}

/** replace one past grade (retake): the cumulative before and after; null when the list/index/letter is unusable */
export function retakeEffect(past: PastSubject[], i: number, newLetter: string): { before: number | null; after: number | null; delta: number | null } | null {
  const nl = toLetter(newLetter);
  if (!past[i] || nl == null) return null;
  const before = standingFromSubjects(past).gpa;
  const after = standingFromSubjects(past.map((s, j) => (j === i ? { ...s, l: nl } : s))).gpa;
  return { before, after, delta: before != null && after != null ? round2(after - before) : null };
}

/** does the projected GPA clear the student's own threshold? null when either is missing */
export const clears = (gpa: number | null, threshold: number | null): boolean | null => (gpa == null || threshold == null ? null : round2(gpa) >= round2(threshold));

/** device state read back from storage: anything malformed becomes the empty simulator */
export function cleanGpaSim(raw: unknown): GpaSim {
  const d = emptyGpaSim();
  if (!raw || typeof raw !== 'object') return d;
  const r = raw as Partial<Record<keyof GpaSim, unknown>>;
  const num = (v: unknown, lo: number, hi: number) => (typeof v === 'number' && Number.isFinite(v) ? Math.max(lo, Math.min(hi, v)) : null);
  const past = (Array.isArray(r.past) ? r.past : []).slice(0, 80).flatMap((x): PastSubject[] => {
    if (!x || typeof x !== 'object') return [];
    const o = x as Record<string, unknown>;
    const l = typeof o.l === 'string' ? toLetter(o.l) : null;
    const cr = num(o.cr, 0, 30);
    return l != null && cr != null ? [{ n: typeof o.n === 'string' ? o.n.slice(0, 80) : '', cr, l }] : [];
  });
  const rt = r.retake && typeof r.retake === 'object' ? r.retake as Record<string, unknown> : null;
  const rl = rt && typeof rt.l === 'string' ? toLetter(rt.l) : null;
  const ri = rt && typeof rt.i === 'number' && Number.isInteger(rt.i) && rt.i >= 0 && rt.i < past.length ? rt.i : null;
  const cr = num(r.credits, 0, 1000);
  return {
    gpa: num(r.gpa, 0, 4), credits: cr == null ? null : Math.round(cr), past, usePast: r.usePast === true && past.length > 0,
    threshold: num(r.threshold, 0, 4), retake: ri != null && rl != null ? { i: ri, l: rl } : null,
  };
}
