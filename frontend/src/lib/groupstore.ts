/* The signed-in student's groups (GET /api/groups/mine) shared by home, the calendar, the timetable and the group screens.
   The last answer is kept on the device so today's classes show offline; it is dropped on sign-out or when the
   switch is off. Pure logic lives in lib/groups.ts. */
import { useEffect, useSyncExternalStore } from 'react';
import { api, getAccount, useAccount } from '@/lib/account';
import { useConfig } from '@/lib/config';
import { cleanMine, packSnapshot, readSnapshot, snapshotFor, type Mine } from '@/lib/groups';

const KEY = 'siva.groups.v1';
let data: Mine | null = null;
/** the account the copy was fetched for (null: a copy from before owners were recorded) and when */
let owner: number | null = null;
let savedAt: number | null = null;
/** the last refresh failed: what is shown is the device copy (or nothing) */
let failed = false;
let restored = false;
let inflight: Promise<void> | null = null;
let loadedFor = 0;
const listeners = new Set<() => void>();
const subscribe = (l: () => void) => { listeners.add(l); return () => { listeners.delete(l); }; };
const emit = () => listeners.forEach(l => l());

function restore() {
  if (restored || typeof window === 'undefined') return;
  restored = true;
  try {
    const raw = window.localStorage.getItem(KEY);
    const snap = raw ? readSnapshot(JSON.parse(raw)) : null;
    if (snap) { data = snap.mine; owner = snap.uid; savedAt = snap.savedAt; }
  } catch { /* no storage */ }
}

/** `uid`: the account the answer is for (it is kept with the copy, so another account on this device never sees it) */
export function setGroups(m: Mine | null, uid = 0) {
  data = m;
  owner = m && uid ? uid : null;
  savedAt = m ? Date.now() : null;
  try {
    if (m && uid) window.localStorage.setItem(KEY, JSON.stringify(packSnapshot(m, uid, savedAt ?? Date.now())));
    else window.localStorage.removeItem(KEY);
  } catch { /* no storage */ }
  emit();
}

/** fetch the student's groups again (after a change on the group screen) */
export function reloadGroups(): Promise<void> {
  if (inflight) return inflight;
  const uid = getAccount().user?.id ?? 0;
  inflight = api<unknown>('/api/groups/mine', { cache: 'no-store' })
    .then(j => {
      if ((getAccount().user?.id ?? 0) !== uid) return; // another account signed in meanwhile: this answer is not theirs
      failed = false;
      setGroups(cleanMine(j), uid);
    })
    .catch(() => { failed = true; emit(); /* offline or the API is down: keep the cached copy, and say it is one */ })
    .finally(() => { inflight = null; });
  return inflight;
}

/** the student's groups, null while unknown (signed out, switch off, never loaded) */
export function useMyGroups(): Mine | null {
  const acc = useAccount();
  const on = !!useConfig().features.groups;
  const uid = acc.user && !acc.needsConsent ? acc.user.id : 0;
  const m = useSyncExternalStore(subscribe, () => { restore(); return data; }, () => null);
  const mine = uid && snapshotFor(owner, uid) ? m : null;
  useEffect(() => {
    if (!acc.loaded) return;
    if (!uid) { if (data) setGroups(null); failed = false; loadedFor = 0; return; }
    if (!on) return;
    if (data && !snapshotFor(owner, uid)) setGroups(null); // the copy is another account's: drop it
    if (loadedFor !== uid) { loadedFor = uid; failed = false; void reloadGroups(); }
  }, [acc.loaded, uid, on]);
  return uid && on ? mine : null;
}

/** the last refresh of the groups failed (what the screens show is the device copy, or nothing) */
export function useGroupsFailed(): boolean {
  return useSyncExternalStore(subscribe, () => failed, () => false);
}
/** when the device copy was fetched (ms), null: unknown (an old copy) or none */
export function useGroupsSavedAt(): number | null {
  return useSyncExternalStore(subscribe, () => { restore(); return savedAt; }, () => null);
}
