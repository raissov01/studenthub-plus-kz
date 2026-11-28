/* «Works during exam week» (docs/PWA.md → «Емтихан аптасы»): the pure part of the offline read cache and of the
   honest error states. No React, no window: storage and the clock are arguments, so it is tested without a DOM
   (offline.test.ts). The browser wiring lives in lib/account.ts (api(), apiRead()) and lib/netstate.ts.

   Read cache: the last answer of a few GET endpoints the student needs at the desk — their account (to open the app offline),
   a group's timetable with today's changes, the student card token and their Platonus grades — is kept in localStorage
   under the signed-in account's id. It is read only for that same account, only when the network or the server
   failed, and is dropped on sign-out, account deletion, «delete all data», a definite «signed out» answer from the
   server, or when another account signs in on this device. Writes are never cached or replayed. */

/** why a request failed, as the student should hear it */
export type FailKind = 'offline' | 'network' | 'timeout' | 'server' | 'session' | 'client';

/** the kinds after which a saved copy is shown instead of an error: the data is fine, the way to it is not */
export const TRANSIENT: readonly FailKind[] = ['offline', 'network', 'timeout', 'server'];
export const isTransient = (k: FailKind) => TRANSIENT.includes(k);

/** status 0 = the request never got an answer (code tells offline / timeout / network) */
export function failKind(status: number, code = ''): FailKind {
  if (status === 0) return code === 'offline' ? 'offline' : code === 'timeout' ? 'timeout' : 'network';
  if (status === 401) return 'session';
  if (status === 408 || status === 504) return 'timeout';
  if (status >= 500) return 'server';
  return 'client';
}

/** a GET this long without an answer is a timeout (the shared VPS under the 9:00 rush answers well below it) */
export const READ_TIMEOUT_MS = 15_000;

/* ---------- the read cache ---------- */
export const READ_PREFIX = 'siva.read.';
/** an answer older than this is not shown any more (a group timetable can change during the semester) */
export const READ_MAX_DAYS = 30;
/** a bigger answer is not kept (localStorage is ~5 MB for the whole site); the Platonus snapshot (gradebook,
    transcript, exams, calendar) may be larger than the others */
const MAX_CHARS = 200_000;
const MAX_CHARS_PLATONUS = 600_000;
const maxChars = (path: string) => path === '/api/me/platonus/data' ? MAX_CHARS_PLATONUS : MAX_CHARS;

/** the endpoints whose answer may be kept, exactly (no query string): the account, a group, the card token and the
    Platonus snapshot behind «Бағалар» (gradebook, transcript, exams) */
/** (GET /api/groups/mine has its own device copy, lib/groupstore.ts) */
const CACHEABLE = /^\/api\/(?:me|groups\/\d{1,12}|card\/token|me\/platonus\/data)$/;
export const readCacheable = (path: string) => CACHEABLE.test(path);

export interface KV { getItem(k: string): string | null; setItem(k: string, v: string): void; removeItem(k: string): void; readonly length: number; key(i: number): string | null }
interface Stored { v: 1; uid: number; at: number; data: unknown }
export interface Saved<T> { data: T; at: number }

const validUid = (uid: unknown): uid is number => typeof uid === 'number' && Number.isSafeInteger(uid) && uid > 0;

function parse(raw: string | null): Stored | null {
  if (!raw) return null;
  try {
    const s = JSON.parse(raw) as Stored | null;
    if (!s || s.v !== 1 || !validUid(s.uid) || typeof s.at !== 'number' || !('data' in s)) return null;
    return s;
  } catch { return null; }
}

/** the saved answer of `path` for account `uid`, or null (none, another account's, too old, unreadable) */
export function readCached<T>(ls: KV, path: string, uid: number, now: number): Saved<T> | null {
  if (!readCacheable(path) || !validUid(uid)) return null;
  try {
    const s = parse(ls.getItem(READ_PREFIX + path));
    if (!s) return null;
    if (s.uid !== uid || now - s.at > READ_MAX_DAYS * 86_400_000) { ls.removeItem(READ_PREFIX + path); return null; }
    return { data: s.data as T, at: s.at };
  } catch { return null; }
}

/** keeps the answer of `path` for account `uid`; another account's saved answers are dropped first */
export function writeCached(ls: KV, path: string, uid: number, data: unknown, now: number): void {
  if (!readCacheable(path) || !validUid(uid)) return;
  try {
    const json = JSON.stringify({ v: 1, uid, at: now, data } satisfies Stored);
    if (json.length > maxChars(path)) { ls.removeItem(READ_PREFIX + path); return; }
    if (cachedOwner(ls) !== uid) clearReadCache(ls);
    ls.setItem(READ_PREFIX + path, json);
  } catch { /* storage full or blocked: the next answer comes from the network again */ }
}

/** the account the saved answers belong to (0 = none) */
export function cachedOwner(ls: KV): number {
  try {
    for (let i = 0; i < ls.length; i++) {
      const k = ls.key(i);
      if (!k?.startsWith(READ_PREFIX)) continue;
      const s = parse(ls.getItem(k));
      if (s) return s.uid;
    }
  } catch { /* no storage */ }
  return 0;
}

/** the last GET /api/me of whoever was signed in here (for opening the app offline), or null */
export function savedAccount<T>(ls: KV, now: number): Saved<T> | null {
  const uid = cachedOwner(ls);
  return uid ? readCached<T>(ls, '/api/me', uid, now) : null;
}

/** forget one saved answer (Platonus disconnected: its grades) */
export function dropCached(ls: KV, path: string): void {
  try { ls.removeItem(READ_PREFIX + path); } catch { /* ignore */ }
}

/** sign-out, account deletion, «delete all data», a definite «nobody» from the server */
export function clearReadCache(ls: KV): void {
  try {
    const keys: string[] = [];
    for (let i = 0; i < ls.length; i++) { const k = ls.key(i); if (k?.startsWith(READ_PREFIX)) keys.push(k); }
    for (const k of keys) ls.removeItem(k);
  } catch { /* ignore */ }
}

/* ---------- «соңғы жаңарту 08:42» ---------- */
const pad = (n: number) => String(n).padStart(2, '0');
/** when the saved data was fetched, in the device's time: «08:42» today, «12.11 08:42» another day, '' unknown */
export function updatedLabel(at: number, now: number): string {
  if (!Number.isFinite(at) || at <= 0) return '';
  const d = new Date(at), n = new Date(now);
  const hm = `${pad(d.getHours())}:${pad(d.getMinutes())}`;
  const sameDay = d.getFullYear() === n.getFullYear() && d.getMonth() === n.getMonth() && d.getDate() === n.getDate();
  return sameDay ? hm : `${pad(d.getDate())}.${pad(d.getMonth() + 1)} ${hm}`;
}
