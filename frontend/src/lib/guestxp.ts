/* Guest XP («endowed progress», docs/api/points.md «Қонақ XP»): a signed-out student earns a little XP on this device
   for the first useful actions — a class in the timetable, a task, a saved opportunity, a finished quiz — and sees it
   in the points chip. After sign-in the device sends only the action names once (POST /api/points/guest); the server
   decides the XP, pays each account at most once and never more than GUEST_CAP. Then the device copy is cleared and
   the device stops counting (one claim per device too). Pure helpers + a localStorage copy; tested in guestxp.test.ts. */
import type { AppState } from '@/lib/types';

export type GuestAction = 'class' | 'task' | 'save' | 'quiz';
export const GUEST_ACTIONS: GuestAction[] = ['class', 'task', 'save', 'quiz'];
/** what the screens show; the server keeps its own copy of the same table (points.GuestXP) and is the one that pays */
export const GUEST_XP: Record<GuestAction, number> = { class: 10, task: 10, save: 10, quiz: 15 };
export const GUEST_CAP = 100;

export interface GuestStore {
  v: 1;
  /** action -> when it was first done (ms) */
  actions: Partial<Record<GuestAction, number>>;
  /** idempotency key of the one claim request, made once per device copy and reused on retries */
  key: string;
  /** claimed (or refused for good): the device no longer counts */
  done?: boolean;
}

export const GUEST_KEY = 'studenthub.guestxp';
/** fired when the device copy changes, so the chip and the profile re-read it */
export const GUEST_CHANGED = 'studenthub:guestxp';

export const emptyStore = (key: string): GuestStore => ({ v: 1, actions: {}, key });

export const isGuestAction = (a: unknown): a is GuestAction => typeof a === 'string' && (GUEST_ACTIONS as string[]).includes(a);

/** a stored value back into shape; anything odd is dropped */
export function parseStore(raw: unknown, key: string): GuestStore {
  if (!raw || typeof raw !== 'object') return emptyStore(key);
  const r = raw as Record<string, unknown>;
  const actions: GuestStore['actions'] = {};
  if (r.actions && typeof r.actions === 'object') {
    for (const [k, v] of Object.entries(r.actions as Record<string, unknown>)) if (isGuestAction(k) && typeof v === 'number' && Number.isFinite(v)) actions[k] = v;
  }
  const k = typeof r.key === 'string' && /^[A-Za-z0-9_-]{8,64}$/.test(r.key) ? r.key : key;
  return { v: 1, actions, key: k, ...(r.done === true ? { done: true } : {}) };
}

/** the actions the device state already shows (so a class added on any screen counts, whatever screen it was) */
export function actionsInState(S: Pick<AppState, 'timetable' | 'deadlines' | 'saved' | 'fav'>): GuestAction[] {
  const out: GuestAction[] = [];
  if (S.timetable?.length) out.push('class');
  if (S.deadlines?.length) out.push('task');
  if (Object.keys(S.saved ?? {}).length || Object.keys(S.fav ?? {}).length) out.push('save');
  return out;
}

/** records new actions; `added` lists the ones that were not there yet (a done store never changes) */
export function addActions(s: GuestStore, acts: GuestAction[], now: number): { store: GuestStore; added: GuestAction[] } {
  if (s.done) return { store: s, added: [] };
  const added = [...new Set(acts)].filter(a => isGuestAction(a) && !s.actions[a]);
  if (!added.length) return { store: s, added };
  const actions = { ...s.actions };
  for (const a of added) actions[a] = now;
  return { store: { ...s, actions }, added };
}

/** XP shown for the device copy: the table, capped */
export function guestTotal(s: GuestStore | null | undefined): number {
  if (!s || s.done) return 0;
  const sum = (Object.keys(s.actions) as GuestAction[]).reduce((n, a) => n + (GUEST_XP[a] ?? 0), 0);
  return Math.min(sum, GUEST_CAP);
}

/** what the claim request carries: names only, never numbers */
export function claimBody(s: GuestStore): { key: string; actions: GuestAction[] } | null {
  if (s.done) return null;
  const actions = GUEST_ACTIONS.filter(a => s.actions[a]);
  return actions.length ? { key: s.key, actions } : null;
}

/** after the claim: nothing left to count or send */
export const claimedStore = (s: GuestStore): GuestStore => ({ v: 1, actions: {}, key: s.key, done: true });

/** how a failed claim leaves the device copy: kept for a retry (no network, rate limit, server trouble, the switch
    off) or closed for good (the server refused this claim: already paid, too old an account, nothing to pay) */
export function afterClaimError(status: number): 'retry' | 'close' {
  if (status === 0 || status === 404 || status === 429 || status >= 500) return 'retry';
  if (status === 401 || status === 403) return 'retry'; // signed out meanwhile, or consent still pending
  return 'close';
}

/* ---------- the device copy ---------- */
export function readGuest(newKey: () => string): GuestStore {
  try {
    const raw = window.localStorage.getItem(GUEST_KEY);
    return parseStore(raw ? JSON.parse(raw) : null, newKey());
  } catch {
    return emptyStore(newKey());
  }
}
export function writeGuest(s: GuestStore) {
  try { window.localStorage.setItem(GUEST_KEY, JSON.stringify(s)); } catch { /* private mode: nothing kept */ }
  try { window.dispatchEvent(new Event(GUEST_CHANGED)); } catch { /* ignore */ }
}
/** a signed-out screen reports an action the state cannot show (a finished quiz); kept even on a page outside the shell */
export function reportGuestAction(a: GuestAction, newKey: () => string) {
  const { store, added } = addActions(readGuest(newKey), [a], Date.now());
  if (added.length) writeGuest(store);
}
