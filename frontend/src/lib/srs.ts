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
   Days are Almaty calendar days 'YYYY-MM-DD' (lib/calendar), so «today» does not depend on the device zone.

   Storage shape: `v: 2` rows (stability, difficulty, phase …). Rows written by the SM-2 scheduler (no `v`, with
   `ease`) are migrated by cleanState / migrateLegacy: stability ≈ the interval, difficulty mapped from ease,
   last review = due − interval, due unchanged — so no card becomes due earlier than SM-2 planned. The migration is
   idempotent. New rows also carry a derived `ease` so a cached old bundle still reads something sensible. */
import { fsrs, createEmptyCard, generatorParameters, Rating, type Card, type FSRS, type State } from 'ts-fsrs';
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

const clamp = (n: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, n));
const round2 = (n: number) => Math.round(n * 100) / 100;
const cleanRetention = (r: unknown) => (typeof r === 'number' && Number.isFinite(r) ? clamp(r, 0.7, 0.97) : DEFAULT_RETENTION);

const engines = new Map<number, FSRS>();
function engine(retention: number): FSRS {
  let f = engines.get(retention);
  if (!f) {
    f = fsrs(generatorParameters({ request_retention: retention, maximum_interval: MAX_DAYS, enable_fuzz: true, enable_short_term: false }));
    engines.set(retention, f);
  }
  return f;
}

/** a calendar day as one fixed instant (UTC noon), so the library's whole-day arithmetic is exact */
const dayDate = (d: Ymd) => new Date(d + 'T12:00:00Z');

/** SM-2 ease 2.5 (the start) -> difficulty 5, ease 1.3 (hardest) -> 10, ease 3.7 and up -> 1 */
export const difficultyFromEase = (ease: number) => round2(clamp(5 + (2.5 - ease) * (5 / 1.2), 1, 10));
const easeFromDifficulty = (d: number) => round2(clamp(2.5 - (d - 5) * (1.2 / 5), 1.3, 3.7));

function toCard(s: SrState | undefined, today: Ymd): Card {
  if (!s) return createEmptyCard(dayDate(today));
  return {
    due: dayDate(s.due), stability: s.stability, difficulty: s.difficulty, elapsed_days: 0, scheduled_days: s.interval,
    learning_steps: 0, reps: s.reps, lapses: s.lapses, state: s.phase as State, last_review: dayDate(s.last),
  };
}

export interface SrOptions {
  /** the card's key: seeds the fuzz so the preview and the answer agree */
  key?: string;
  /** desired retention, RETENTIONS; default 0.9 */
  retention?: number;
}

function plan(s: SrState | undefined, today: Ymd, opts: SrOptions): { next: Record<Grade, SrState>; days: Record<Grade, number> } {
  const f = engine(cleanRetention(opts.retention));
  f.seed = `${opts.key ?? ''}:${s?.reps ?? 0}`;
  const rec = f.repeat(toCard(s, today), dayDate(today));
  const cards: Record<Grade, Card> = { again: rec[Rating.Again].card, hard: rec[Rating.Hard].card, good: rec[Rating.Good].card, easy: rec[Rating.Easy].card };
  // whole days, at least 1, strictly hard < good < easy, never over the cap
  const hard = clamp(Math.round(cards.hard.scheduled_days), 1, MAX_DAYS);
  const good = clamp(Math.max(Math.round(cards.good.scheduled_days), hard + (hard < MAX_DAYS ? 1 : 0)), 1, MAX_DAYS);
  const easy = clamp(Math.max(Math.round(cards.easy.scheduled_days), good + (good < MAX_DAYS ? 1 : 0)), 1, MAX_DAYS);
  const days: Record<Grade, number> = { again: 0, hard, good, easy };
  const next = {} as Record<Grade, SrState>;
  for (const g of GRADES) {
    const c = cards[g];
    const difficulty = round2(clamp(c.difficulty, 1, 10));
    next[g] = {
      v: 2, stability: Math.max(0.01, round2(c.stability)), difficulty, phase: g === 'again' ? (s ? 3 : 1) : 2, reps: (s?.reps ?? 0) + 1,
      interval: days[g], due: addDays(today, days[g]), lapses: c.lapses, last: today, ease: easeFromDifficulty(difficulty),
    };
  }
  return { next, days };
}

/** the intervals (days) each answer would give on `today`, for the button hints; again is always 0 */
export function previewIntervals(s: SrState | undefined, today: Ymd, opts: SrOptions = {}): Record<Grade, number> {
  return plan(s, today, opts).days;
}

/** the card's state after one answer on `today` */
export function review(s: SrState | undefined, grade: Grade, today: Ymd, opts: SrOptions = {}): SrState {
  return plan(s, today, opts).next[grade];
}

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

/** a stored row -> true when it is in the old SM-2 shape and must be rewritten */
export function isLegacyState(raw: unknown): boolean {
  return !!raw && typeof raw === 'object' && (raw as { v?: unknown }).v !== SR_VERSION;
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
  return migrateLegacy(x, x.due);
}
