/* The focus timer on this device: lib/focus.ts state in localStorage "studenthub.focus.v1" (so a closed tab, a reload or
   a second tab all see the same absolute end time) and the opt-in switch of the end-of-session notification in
   "studenthub.focus.notify". Device-only, nothing goes to the server. A finished work part is put into the study
   log (lib/studylog.ts) exactly once: the new state is written first, then the minutes, so a crash in between can
   lose a session but never counts one twice. Where localStorage is unavailable the state lives in memory. */
import { useSyncExternalStore } from 'react';
import { bump } from '@/lib/studylog';
import { cleanState, configure, IDLE, settle, start, stop, toIdle, type FocusState, type Stopped } from '@/lib/focus';

export const FOCUS_KEY = 'studenthub.focus.v1';
export const NOTIFY_KEY = 'studenthub.focus.notify';

function ls(): Storage | null {
  try { return globalThis.localStorage ?? null; } catch { return null; }
}

let cache: { raw: string | null; state: FocusState } = { raw: null, state: IDLE };
let memOnly = false;
let mem: FocusState = IDLE;
const listeners = new Set<() => void>();

/** the stored state against the clock; the same object while the stored text is unchanged */
export function readFocus(now: number = Date.now()): FocusState {
  if (memOnly) return mem;
  let raw: string | null;
  try { raw = ls()?.getItem(FOCUS_KEY) ?? null; } catch { return mem; }
  if (raw === cache.raw) return cache.state;
  let parsed: unknown = null;
  if (raw) { try { parsed = JSON.parse(raw); } catch { parsed = null; } }
  cache = { raw, state: cleanState(parsed, now) };
  mem = cache.state;
  return cache.state;
}

function write(s: FocusState) {
  mem = s;
  try {
    const raw = JSON.stringify(s);
    ls()?.setItem(FOCUS_KEY, raw);
    memOnly = ls() === null;
    cache = { raw, state: s };
  } catch { memOnly = true; }
  listeners.forEach(l => l());
}

/** look at the timer at `now`: a work part that has ended is closed (state first, then its minutes into the log) */
export function advance(now: number = Date.now()): FocusState {
  const cur = readFocus(now);
  const { state, credit } = settle(cur, now);
  if (state === cur) return cur;
  write(state);
  if (credit) bump(credit.day, { focusMin: credit.minutes, subject: credit.subject }, now);
  return state;
}

/** length / subject while idle */
export function setPlan(patch: { work?: number; rest?: number; subject?: string }, now: number = Date.now()): FocusState {
  const cur = advance(now);
  const next = configure(cur, patch);
  if (next !== cur) write(next);
  return next;
}

export function startSession(now: number = Date.now()): FocusState {
  const cur = advance(now);
  const next = start(cur, now);
  if (next !== cur) write(next);
  return next;
}

/** «Тоқтату» (or leaving the rest): idle again; a running session below 90 % leaves no record */
export function stopSession(now: number = Date.now()): Stopped {
  const cur = readFocus(now);
  const out = stop(cur, now);
  write(out.state);
  if (out.credit) bump(out.credit.day, { focusMin: out.credit.minutes, subject: out.credit.subject }, now);
  return out;
}

/** «Жаңа сессия» after done */
export function dismiss(now: number = Date.now()): FocusState {
  const next = toIdle(advance(now));
  write(next);
  return next;
}

/* ---------- the notification switch ---------- */
export function readNotify(): boolean {
  try { return ls()?.getItem(NOTIFY_KEY) === '1'; } catch { return false; }
}
export function writeNotify(on: boolean) {
  try { if (on) ls()?.setItem(NOTIFY_KEY, '1'); else ls()?.removeItem(NOTIFY_KEY); } catch { /* kept for this visit only */ }
  listeners.forEach(l => l());
}

function subscribe(l: () => void) {
  listeners.add(l);
  const onStorage = (e: StorageEvent) => { if (e.key === FOCUS_KEY || e.key === NOTIFY_KEY || e.key === null) l(); };
  if (typeof window !== 'undefined') window.addEventListener('storage', onStorage);
  return () => { listeners.delete(l); if (typeof window !== 'undefined') window.removeEventListener('storage', onStorage); };
}
/** React: the timer state (idle on the server and until hydrated) */
export const useFocusState = (): FocusState => useSyncExternalStore(subscribe, () => readFocus(), () => IDLE);
export const useNotifyOn = (): boolean => useSyncExternalStore(subscribe, readNotify, () => false);

/** tests: forget everything held in memory */
export function resetFocusMemory() {
  cache = { raw: null, state: IDLE }; memOnly = false; mem = IDLE;
}
