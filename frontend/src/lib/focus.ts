/* «Фокус»: the state machine of the focus timer. Pure: every function takes `now` (ms), nothing reads the clock, a
   timer or storage, so the unit tests drive it with fixed instants.
   The timer never counts. A session is {startedAt, endsAt}, absolute instants: what is left is `endsAt - now`, so a
   closed tab, a locked screen or a throttled background page shows the right time the moment it is looked at again.
   idle -> running (work) -> break (rest) -> done; stopping a running session returns to idle.
   A session counts for the study log only when at least COUNT_RATIO of the work part has passed (finish()); a shorter
   one is simply not recorded. No points, no penalty. Persistence and the log write: lib/focus-store.ts. */
import { almatyYmd, type Ymd } from '@/lib/calendar';

export const MIN_MS = 60_000;
/** ready-made lengths: work and rest, minutes */
export const PRESETS = [{ work: 25, rest: 5 }, { work: 50, rest: 10 }] as const;
export const CUSTOM_MIN = 5;
export const CUSTOM_MAX = 120;
export const MAX_REST = 30;
/** the share of the work part that has to pass for the session to count */
export const COUNT_RATIO = 0.9;
/** a session whose end is older than this is dropped on load, not credited */
export const STALE_MS = 24 * 3600_000;

export type Phase = 'idle' | 'running' | 'break' | 'done';
export interface FocusState {
  phase: Phase;
  /** minutes of the work and rest parts */
  work: number;
  rest: number;
  /** «Пәндер» id, '' = none */
  subject: string;
  /** when the work part started (0 while idle) */
  startedAt: number;
  /** when the current phase ends (running: the work part, break: the rest) */
  endsAt: number;
  /** minutes put into the log for this session (set when the work part is over) */
  credited: number;
}

export const IDLE: FocusState = { phase: 'idle', work: 25, rest: 5, subject: '', startedAt: 0, endsAt: 0, credited: 0 };

/** a rest that goes with an own length: a fifth of the work, 1–30 minutes (25 -> 5, 50 -> 10) */
export const restFor = (work: number): number => Math.min(MAX_REST, Math.max(1, Math.round(work / 5)));
export const validWork = (n: unknown): n is number => typeof n === 'number' && Number.isInteger(n) && n >= CUSTOM_MIN && n <= CUSTOM_MAX;
export const validRest = (n: unknown): n is number => typeof n === 'number' && Number.isInteger(n) && n >= 0 && n <= MAX_REST;

/** the idle state that keeps the chosen length and subject */
export const toIdle = (s: FocusState): FocusState => ({ ...IDLE, work: s.work, rest: s.rest, subject: s.subject });

/** idle with another length (an invalid one is ignored) or subject */
export function configure(s: FocusState, patch: { work?: number; rest?: number; subject?: string }): FocusState {
  if (s.phase !== 'idle') return s;
  const work = validWork(patch.work) ? patch.work : s.work;
  const rest = validRest(patch.rest) ? patch.rest : patch.work !== undefined && validWork(patch.work) ? restFor(work) : s.rest;
  const subject = typeof patch.subject === 'string' && patch.subject.length <= 64 ? patch.subject : s.subject;
  return { ...s, work, rest, subject };
}

export function start(s: FocusState, now: number): FocusState {
  if (s.phase === 'running' || s.phase === 'break') return s;
  return { ...s, phase: 'running', startedAt: now, endsAt: now + s.work * MIN_MS, credited: 0 };
}

export interface Credit { day: Ymd; minutes: number; subject: string }

/** time passes: a work part that has ended turns into the rest (or done) and yields its credit once; a rest that has
    ended turns into done. Called on every look at the state, so a state older than any interval is caught up at once. */
export function settle(s: FocusState, now: number): { state: FocusState; credit: Credit | null } {
  let state = s, credit: Credit | null = null;
  if (state.phase === 'running' && now >= state.endsAt) {
    credit = { day: almatyYmd(state.endsAt), minutes: state.work, subject: state.subject };
    state = state.rest > 0
      ? { ...state, phase: 'break', endsAt: state.endsAt + state.rest * MIN_MS, credited: state.work }
      : { ...state, phase: 'done', credited: state.work };
  }
  if (state.phase === 'break' && now >= state.endsAt) state = { ...state, phase: 'done' };
  return { state, credit };
}

/** what a session stopped at `now` is worth: counted when COUNT_RATIO of the work part has passed */
export function finish(s: FocusState, now: number): { counted: boolean; minutes: number; elapsedMin: number } {
  if (s.phase !== 'running') return { counted: false, minutes: 0, elapsedMin: 0 };
  const total = s.work * MIN_MS;
  const elapsed = Math.min(Math.max(Math.min(now, s.endsAt) - s.startedAt, 0), total);
  const counted = elapsed >= COUNT_RATIO * total;
  return { counted, minutes: counted ? Math.min(s.work, Math.floor(elapsed / MIN_MS)) : 0, elapsedMin: Math.floor(elapsed / MIN_MS) };
}

export interface Stopped { state: FocusState; credit: Credit | null; counted: boolean; minutes: number }
/** «Тоқтату» (or leaving the rest): back to idle. A running session below COUNT_RATIO is dropped without a record. */
export function stop(s: FocusState, now: number): Stopped {
  const caught = settle(s, now);
  if (caught.credit) return { state: toIdle(caught.state), credit: caught.credit, counted: true, minutes: caught.credit.minutes };
  if (caught.state.phase !== 'running') return { state: toIdle(caught.state), credit: null, counted: caught.state.credited > 0, minutes: caught.state.credited };
  const f = finish(caught.state, now);
  return {
    state: toIdle(caught.state),
    credit: f.counted ? { day: almatyYmd(now), minutes: f.minutes, subject: caught.state.subject } : null,
    counted: f.counted,
    minutes: f.minutes,
  };
}

/** milliseconds left in the current phase; a clock set back cannot show more than the phase is long */
export function remainingMs(s: FocusState, now: number): number {
  if (s.phase !== 'running' && s.phase !== 'break') return 0;
  const len = (s.phase === 'running' ? s.work : s.rest) * MIN_MS;
  return Math.min(Math.max(s.endsAt - now, 0), len);
}
/** 0..1 of the current phase that has passed */
export function progress(s: FocusState, now: number): number {
  if (s.phase !== 'running' && s.phase !== 'break') return s.phase === 'done' ? 1 : 0;
  const len = (s.phase === 'running' ? s.work : s.rest) * MIN_MS;
  return len ? 1 - remainingMs(s, now) / len : 1;
}
/** has the 90 % line been passed (the note under a running timer switches from «will not count» to «will count») */
export const countsNow = (s: FocusState, now: number): boolean => finish(s, now).counted;

/** 'MM:SS' of the time left, rounded up to the second (a fresh 25-minute session reads 25:00, not 24:59) */
export function clock(ms: number): string {
  const sec = Math.ceil(Math.max(ms, 0) / 1000);
  return `${String(Math.floor(sec / 60)).padStart(2, '0')}:${String(sec % 60).padStart(2, '0')}`;
}

/** a stored value -> a state that is consistent with the clock; anything unusable is idle (the chosen length is kept
    when it is readable). The end instants are recomputed from startedAt, never trusted. */
export function cleanState(raw: unknown, now: number): FocusState {
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return IDLE;
  const o = raw as Record<string, unknown>;
  const work = validWork(o.work) ? o.work : IDLE.work;
  const rest = validRest(o.rest) ? o.rest : validWork(o.work) ? restFor(work) : IDLE.rest;
  const subject = typeof o.subject === 'string' && o.subject.length <= 64 ? o.subject : '';
  const idle: FocusState = { ...IDLE, work, rest, subject };
  const phase = o.phase;
  if (phase !== 'running' && phase !== 'break' && phase !== 'done') return idle;
  const startedAt = o.startedAt;
  if (typeof startedAt !== 'number' || !Number.isFinite(startedAt) || startedAt <= 0 || startedAt > now + 24 * 3600_000) return idle;
  const workEnd = startedAt + work * MIN_MS;
  const restEnd = workEnd + rest * MIN_MS;
  const credited = typeof o.credited === 'number' && Number.isInteger(o.credited) && o.credited >= 0 && o.credited <= work ? o.credited : 0;
  if (phase === 'running') {
    if (now - workEnd > STALE_MS) return idle;
    return { phase, work, rest, subject, startedAt, endsAt: workEnd, credited: 0 };
  }
  if (now - restEnd > STALE_MS) return idle;
  return { phase, work, rest, subject, startedAt, endsAt: restEnd, credited };
}
