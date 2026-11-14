/* What the app knows about the way to the server (docs/PWA.md → «Емтихан аптасы»): when the last API answer came
   («соңғы жаңарту 08:42») and whether reads are failing right now although the device is online (server down,
   timeout, unreachable). lib/account.ts api() reports every answer here; components/Pwa.tsx NetBanner shows it and
   its «Қайталау» runs the registered retries (account, groups, feed, the open screen's load). */
import { useSyncExternalStore } from 'react';
import type { FailKind } from '@/lib/offline';

const LAST_KEY = 'siva.lastsync';
/** the last-sync time is written to storage at most this often (every API answer reports it) */
const PERSIST_MS = 30_000;

export interface NetState { problem: Exclude<FailKind, 'session' | 'client' | 'offline'> | null; lastOk: number }
let snap: NetState = { problem: null, lastOk: 0 };
let restored = false;
let persistedAt = 0;
const listeners = new Set<() => void>();
const subscribe = (l: () => void) => { listeners.add(l); return () => { listeners.delete(l); }; };
const SERVER: NetState = snap;

function restore() {
  if (restored || typeof window === 'undefined') return;
  restored = true;
  try {
    const n = Number(window.localStorage.getItem(LAST_KEY));
    if (Number.isFinite(n) && n > 0 && n > snap.lastOk) snap = { ...snap, lastOk: n };
  } catch { /* no storage */ }
}
function set(next: NetState) {
  if (next.problem === snap.problem && next.lastOk === snap.lastOk) return;
  snap = next;
  listeners.forEach(l => l());
}

/** an API answer arrived (any status but 5xx / 408 / 504): the server is reachable */
export function reportOk(now = Date.now()) {
  restore();
  set({ problem: null, lastOk: now });
  if (now - persistedAt < PERSIST_MS) return;
  persistedAt = now;
  try { window.localStorage.setItem(LAST_KEY, String(now)); } catch { /* ignore */ }
}

/** a read failed although the device says it is online */
export function reportFail(kind: FailKind) {
  restore();
  if (kind === 'server' || kind === 'timeout' || kind === 'network') set({ ...snap, problem: kind });
}

export function getNetState(): NetState { restore(); return snap; }
export function useNetState(): NetState {
  return useSyncExternalStore(subscribe, getNetState, () => SERVER);
}

/* ---------- «Қайталау» ---------- */
const retries = new Set<() => void>();
/** register a reload to run when the student taps «Қайталау» on the banner; returns the unregister function */
export function onRetry(fn: () => void): () => void {
  retries.add(fn);
  return () => { retries.delete(fn); };
}
export function retryAll() {
  retries.forEach(fn => { try { fn(); } catch { /* one failing retry must not stop the others */ } });
}

/** sign-out / «delete all data»: the time of the last answer is about this device, but no reason to keep it */
export function clearNetState() {
  try { window.localStorage.removeItem(LAST_KEY); } catch { /* ignore */ }
  persistedAt = 0;
  set({ problem: null, lastOk: 0 });
}
