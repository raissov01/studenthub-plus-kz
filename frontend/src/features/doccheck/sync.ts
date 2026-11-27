/* «Құжаттарды дайындау»: the server copy of a signed-in student's checklists (backend internal/doccheck,
   GET /api/me/doc-checklists, PUT/DELETE /api/me/doc-checklists/{key}). The device list is the working copy
   (AppState.docChecks); on sign-in, after a change and back online the two are merged by the later change
   (logic.ts mergeChecks) and the lists the server lacks are sent. A list removed on the device is told to the server
   (a failed call is retried on the next sync, and the server copy is not merged back meanwhile). */
import { useEffect } from 'react';
import { api, ApiError, useAccount } from '@/lib/account';
import { getState, update } from '@/lib/store';
import { checkPuts, checkSig, cleanOne, mergeChecks, type DocCheck } from './logic';

const KEY = 'studenthub.doccheck';
type Synced = Record<string, string>; // list key -> signature the server holds, or 'gone' (removed here, not yet there)
function readSynced(uid: number): Synced {
  try {
    const v = JSON.parse(window.localStorage.getItem(`${KEY}.${uid}`) || '{}');
    return v && typeof v === 'object' && !Array.isArray(v) ? v : {};
  } catch { return {}; }
}
function writeSynced(uid: number, m: Synced) {
  try { window.localStorage.setItem(`${KEY}.${uid}`, JSON.stringify(m)); } catch { /* resent next time */ }
}

const body = (c: DocCheck) => ({ title: { kk: c.title.kk, ru: c.title.ru }, done: c.done, total: c.total, deadline: c.deadline, at: c.at });
const path = (key: string) => `/api/me/doc-checklists/${encodeURIComponent(key)}`;

/** the student removed a list on this device */
export async function sendChecklistGone(uid: number, key: string): Promise<void> {
  const synced = readSynced(uid);
  synced[key] = 'gone';
  writeSynced(uid, synced);
  try {
    await api(path(key), { method: 'DELETE' });
    delete synced[key];
    writeSynced(uid, synced);
  } catch { /* offline: retried on the next sync */ }
}

let running: Promise<void> | null = null;
/** pull the server's lists, merge them into the device state, push what the server lacks */
export async function syncChecklists(uid: number): Promise<void> {
  const getLocal = () => getState().docChecks;
  if (running) return running;
  running = (async () => {
    const synced = readSynced(uid);
    let server: DocCheck[];
    try {
      const r = await api<{ items: unknown[] }>('/api/me/doc-checklists', { cache: 'no-store' });
      server = (r.items ?? []).map(cleanOne).filter((c): c is DocCheck => !!c);
    } catch { return; } // offline or signed out: nothing to merge
    const gone = new Set(Object.keys(synced).filter(k => synced[k] === 'gone'));
    for (const k of gone) {
      try { await api(path(k), { method: 'DELETE' }); delete synced[k]; } catch (e) { if (e instanceof ApiError && e.status === 401) return; }
    }
    // what the server holds now counts as synced
    for (const s of server) if (!gone.has(s.key)) synced[s.key] = checkSig(s);
    const merged = mergeChecks(getLocal(), server, gone);
    const before = getLocal();
    if (merged.length !== before.length || merged.some((c, i) => checkSig(c) !== checkSig(before[i] ?? c) || c.key !== before[i]?.key)) {
      update(s => { s.docChecks = mergeChecks(s.docChecks, server, gone); });
    }
    for (const c of checkPuts(merged, synced)) {
      try {
        await api(path(c.key), { method: 'PUT', body: body(c) });
        synced[c.key] = checkSig(c);
      } catch (e) {
        if (e instanceof ApiError && e.status === 400) synced[c.key] = checkSig(c); // refused for good (too many, invalid)
        else if (e instanceof ApiError && e.status === 401) break;
      }
    }
    writeSynced(uid, synced);
  })();
  try { await running; } finally { running = null; }
}

/** mounted once in the app shell: on sign-in, after a change of the lists and back online */
export function useChecklistSync(list: DocCheck[]) {
  const acc = useAccount();
  const uid = acc.user ? acc.user.id : 0;
  useEffect(() => {
    if (!uid) return;
    const run = () => { void syncChecklists(uid); };
    const t = setTimeout(run, 1200);
    window.addEventListener('online', run);
    return () => { clearTimeout(t); window.removeEventListener('online', run); };
  }, [uid, list]);
}
