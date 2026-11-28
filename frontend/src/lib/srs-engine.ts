/* The FSRS scheduler (see lib/srs.ts for the algorithm and the stored shape). Kept apart from lib/srs.ts so that
   `ts-fsrs` is loaded only by the review screen (dynamic import), not by every page. */
import { fsrs, createEmptyCard, generatorParameters, Rating, StrategyMode, type Card, type FSRS, type State } from 'ts-fsrs';
import { addDays, type Ymd } from './calendar';
import { cleanRetention, clamp, easeFromDifficulty, GRADES, MAX_DAYS, round2, type Grade, type SrState } from './srs';

export interface SrOptions {
  /** the card's key: seeds the fuzz so the preview and the answer agree */
  key?: string;
  /** desired retention, RETENTIONS; default 0.9 */
  retention?: number;
}

const engines = new Map<number, FSRS>();
/** the fuzz seed of the call in progress: the library builds a fresh scheduler per repeat() and re-seeds it from its
    own strategy, so the seed must come from a strategy (`f.seed = …` is overwritten). Calls are synchronous. */
let seedKey = '';
function engine(retention: number): FSRS {
  let f = engines.get(retention);
  if (!f) {
    f = fsrs(generatorParameters({ request_retention: retention, maximum_interval: MAX_DAYS, enable_fuzz: true, enable_short_term: false }))
      .useStrategy(StrategyMode.SEED, function () { return `${seedKey}:${this.current.reps}`; });
    engines.set(retention, f);
  }
  return f;
}

/** a calendar day as one fixed instant (UTC noon), so the library's whole-day arithmetic is exact */
const dayDate = (d: Ymd) => new Date(d + 'T12:00:00Z');


function toCard(s: SrState | undefined, today: Ymd): Card {
  if (!s) return createEmptyCard(dayDate(today));
  return {
    due: dayDate(s.due), stability: s.stability, difficulty: s.difficulty, elapsed_days: 0, scheduled_days: s.interval,
    learning_steps: 0, reps: s.reps, lapses: s.lapses, state: s.phase as State, last_review: dayDate(s.last),
  };
}

function plan(s: SrState | undefined, today: Ymd, opts: SrOptions): { next: Record<Grade, SrState>; days: Record<Grade, number> } {
  const f = engine(cleanRetention(opts.retention));
  seedKey = opts.key ?? '';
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
      v: 2, stability: Math.max(0.01, round2(c.stability)), difficulty, phase: g === 'again' ? (!s || s.phase === 1 ? 1 : 3) : 2, reps: (s?.reps ?? 0) + 1,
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
