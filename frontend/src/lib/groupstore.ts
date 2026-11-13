/* The signed-in student's groups (GET /api/groups/mine) shared by home, the calendar, the timetable and the group screens.
   The last answer is kept on the device so today's classes show offline; it is dropped on sign-out or when the
   switch is off. Pure logic lives in lib/groups.ts. */
import { useEffect, useSyncExternalStore } from 'react';
import { api, useAccount } from '@/lib/account';
import { useConfig } from '@/lib/config';
import { cleanMine, type Mine } from '@/lib/groups';

const KEY = 'siva.groups.v1';
let data: Mine | null = null;
let restored = false;
let inflight: Promise<void> | null = null;
let loadedFor = 0;
const listeners = new Set<() => void>();
const subscribe = (l: () => void) => { listeners.add(l); return () => { listeners.delete(l); }; };
const emit = () => listeners.forEach(l => l());

function restore() {
  if (restored || typeof window === 'undefined') return;
  restored = true;
  try { const raw = window.localStorage.getItem(KEY); if (raw) data = cleanMine(JSON.parse(raw)); } catch { /* no storage */ }
}

export function setGroups(m: Mine | null) {
  data = m;
  try {
    if (m) window.localStorage.setItem(KEY, JSON.stringify(m));
    else window.localStorage.removeItem(KEY);
  } catch { /* no storage */ }
  emit();
}

/** fetch the student's groups again (after a change on the group screen) */
export function reloadGroups(): Promise<void> {
  if (inflight) return inflight;
  inflight = api<unknown>('/api/groups/mine', { cache: 'no-store' })
    .then(j => setGroups(cleanMine(j)))
    .catch(() => { /* offline or the API is down: keep the cached copy */ })
    .finally(() => { inflight = null; });
  return inflight;
}

/** the student's groups, null while unknown (signed out, switch off, never loaded) */
export function useMyGroups(): Mine | null {
  const acc = useAccount();
  const on = !!useConfig().features.groups;
  const uid = acc.user && !acc.needsConsent ? acc.user.id : 0;
  const m = useSyncExternalStore(subscribe, () => { restore(); return data; }, () => null);
  useEffect(() => {
    if (!acc.loaded) return;
    if (!uid) { if (data) setGroups(null); loadedFor = 0; return; }
    if (!on) return;
    if (loadedFor !== uid) { loadedFor = uid; void reloadGroups(); }
  }, [acc.loaded, uid, on]);
  return uid && on ? m : null;
}
