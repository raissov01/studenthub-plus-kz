/* Spaced repetition for the flashcard decks: pure scheduler, no DOM, no storage.

   Algorithm: FSRS (Free Spaced Repetition Scheduler, FSRS-6 default weights) through the MIT-licensed `ts-fsrs`
   library (pinned in package.json). It models each card with a stability (days until recall falls to the desired
   retention) and a difficulty, which predicts forgetting better than SM-2 (the previous scheduler) and lets the
   student choose how much to remember. The four answers are the «Қайта / Қиын / Жақсы / Оңай» buttons.
   - Every card starts «new» (no state): it is due at once. New cards per session are capped (NEW_PER_DAY).
   - again: the card is forgotten; it is due again today (and later in the same session). FSRS updates stability
     and difficulty, the phase becomes Relearning.
   - hard < good < easy always holds (strictly), every other answer waits at least 1 day, none exceeds MAX_DAYS.
   - Desired retention is 0.9 by default; the student may choose RETENTIONS (0.85 / 0.9 / 0.95): higher = shorter gaps.
     Per-user parameter optimisation is NOT done (it needs hundreds of reviews) — a possible later step.
   - Same-day learning steps are off: the day is the unit, as everywhere in the app. Fuzz is on and seeded by the card
     key and review count, so the interval shown under a button is exactly the one that button gives.
   This module is light (no ts-fsrs): the home/subject screens use it. The scheduler itself is lib/srs-engine.ts, which only
   the review screen loads (dynamic import).
   Days are Almaty calendar days 'YYYY-MM-DD' (lib/calendar), so «today» does not depend on the device zone.

   Storage shape: `v: 2` rows (stability, difficulty, phase …). Rows written by the SM-2 scheduler (no `v`, with
   `ease`) are migrated by cleanState / migrateLegacy: stability ≈ the interval, difficulty mapped from ease,
   last review = due − interval, due unchanged — so no card becomes due earlier than SM-2 planned. The migration is
   idempotent. New rows also carry a derived `ease` so a cached old bundle still reads something sensible. */
import { addDays, type Ymd } from './calendar';

export type Grade = 'again' | 'hard' | 'good' | 'easy';
export const GRADES: Grade[] = ['again', 'hard', 'good', 'easy'];

/** FSRS phase (ts-fsrs State); New is never stored, a new card has no row */
export type SrPhase = 1 | 2 | 3; // Learning | Review | Relearning

export const SR_VERSION = 2;

export interface SrState {
  /** storage version: 2 = FSRS */
  v: 2;
  /** FSRS stability, days */
  stability: number;
  /** FSRS difficulty, 1 … 10 */
  difficulty: number;
  phase: SrPhase;
  /** reviews so far */
  reps: number;
  /** days until the next review (0 = again today) */
  interval: number;
  /** next review day */
  due: Ymd;
  /** times the card was forgotten */
  lapses: number;
  /** day of the last review */
  last: Ymd;
  /** old-bundle compatibility only (SM-2 ease derived from difficulty); the scheduler ignores it */
  ease?: number;
}

export const RETENTIONS = [0.85, 0.9, 0.95] as const;
export const DEFAULT_RETENTION = 0.9;
export const MAX_DAYS = 365;
export const NEW_PER_DAY = 20;

export const clamp = (n: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, n));
export const round2 = (n: number) => Math.round(n * 100) / 100;
export const cleanRetention = (r: unknown) => (typeof r === 'number' && Number.isFinite(r) ? clamp(r, 0.7, 0.97) : DEFAULT_RETENTION);

/** SM-2 ease 2.5 (the start) -> difficulty 5, ease 1.3 (hardest) -> 10, ease 3.7 and up -> 1 */
export const difficultyFromEase = (ease: number) => round2(clamp(5 + (2.5 - ease) * (5 / 1.2), 1, 10));
export const easeFromDifficulty = (d: number) => round2(clamp(2.5 - (d - 5) * (1.2 / 5), 1.3, 3.7));

/** a never-reviewed card is due; otherwise when its day has come */
export const isDue = (s: SrState | undefined, today: Ymd) => !s || s.due <= today;

/** stable key of a card inside a deck (cards have no ids): the deck id and a hash of question and answer.
    Editing a card's text starts it over, which is what the student expects after rewriting it. */
export function cardKey(deckId: string, q: string, a: string): string {
  let h = 0x811c9dc5;
  const s = q.trim() + '\u0001' + a.trim();
  for (let i = 0; i < s.length; i++) {
    h ^= s.charCodeAt(i);
    h = Math.imul(h, 0x01000193) >>> 0;
  }
  return `${deckId}:${h.toString(36)}`;
}

/** `src`: the card's citation in its source file («б. 3»), shown on the back */
export interface QueueCard { key: string; deckId: string; q: string; a: string; isNew: boolean; src?: string }

/** today's queue: cards already learnt that are due (the most overdue first), then new cards up to `newLimit`.
    Duplicate cards (same text in one deck) appear once. */
export function dueQueue(
  decks: { id: string; cards: { q: string; a: string; src?: string }[] }[],
  states: Record<string, SrState | undefined>,
  today: Ymd,
  newLimit = NEW_PER_DAY,
): QueueCard[] {
  const old: (QueueCard & { due: Ymd })[] = [], fresh: QueueCard[] = [];
  const seen = new Set<string>();
  for (const d of decks) {
    for (const c of d.cards) {
      if (!c.q.trim() || !c.a.trim()) continue;
      const key = cardKey(d.id, c.q, c.a);
      if (seen.has(key)) continue;
      seen.add(key);
      const st = states[key];
      const src = c.src ? { src: c.src } : {};
      if (!st) fresh.push({ key, deckId: d.id, q: c.q, a: c.a, isNew: true, ...src });
      else if (st.due <= today) old.push({ key, deckId: d.id, q: c.q, a: c.a, isNew: false, due: st.due, ...src });
    }
  }
  old.sort((a, b) => a.due.localeCompare(b.due));
  return [...old.map(c => ({ key: c.key, deckId: c.deckId, q: c.q, a: c.a, isNew: false, ...(c.src ? { src: c.src } : {}) })), ...fresh.slice(0, Math.max(0, newLimit))];
}

/** a stored row -> true when it is in the old SM-2 shape (no `v`, has `ease`) and must be rewritten; a row of any other
    version (e.g. a future v3 written by a newer bundle) is never touched */
export function isLegacyState(raw: unknown): boolean {
  if (!raw || typeof raw !== 'object') return false;
  const x = raw as { v?: unknown };
  return x.v === undefined && 'ease' in x;
}

const ymd = (v: unknown): v is Ymd => typeof v === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(v);
const num = (v: unknown, d: number) => (typeof v === 'number' && Number.isFinite(v) && v >= 0 ? v : d);

/** SM-2 row {reps, interval, ease, due, lapses, last} -> FSRS row, due unchanged */
export function migrateLegacy(x: Record<string, unknown>, due: Ymd): SrState {
  const reps = Math.floor(num(x.reps, 0)), interval = Math.min(MAX_DAYS, Math.floor(num(x.interval, 0)));
  const lapses = Math.floor(num(x.lapses, 0));
  const difficulty = difficultyFromEase(clamp(num(x.ease, 2.5), 1.3, 10));
  if (reps === 0 || interval === 0) { // SM-2 «again»: forgotten, due the same day
    const last = ymd(x.last) ? x.last : due;
    return { v: 2, stability: 0.5, difficulty, phase: lapses > 0 ? 3 : 1, reps: Math.max(1, lapses), interval: 0, due, lapses, last, ease: easeFromDifficulty(difficulty) };
  }
  return {
    v: 2, stability: Math.max(1, interval), difficulty, phase: 2, reps, interval, due, lapses, last: addDays(due, -interval),
    ease: easeFromDifficulty(difficulty),
  };
}

/** a stored value (either shape) -> a valid FSRS state, or undefined */
export function cleanState(raw: unknown): SrState | undefined {
  if (!raw || typeof raw !== 'object') return undefined;
  const x = raw as Record<string, unknown>;
  if (!ymd(x.due)) return undefined;
  if (x.v === SR_VERSION) {
    const st = x.stability, df = x.difficulty;
    if (typeof st !== 'number' || !Number.isFinite(st) || st <= 0 || typeof df !== 'number' || !Number.isFinite(df)) return undefined;
    const phase: SrPhase = x.phase === 1 || x.phase === 3 ? x.phase : 2;
    const difficulty = round2(clamp(df, 1, 10));
    return {
      v: 2, stability: Math.min(st, 36500), difficulty, phase, reps: Math.floor(num(x.reps, 1)), interval: Math.min(MAX_DAYS, Math.floor(num(x.interval, 0))),
      due: x.due, lapses: Math.floor(num(x.lapses, 0)), last: ymd(x.last) ? x.last : x.due, ease: easeFromDifficulty(difficulty),
    };
  }
  if (x.v !== undefined) return undefined; // another version: not ours to read or rewrite
  return migrateLegacy(x, x.due);
}
