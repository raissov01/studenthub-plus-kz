/* «Құжаттарды дайындау»: the server copy of a signed-in student's checklists (backend internal/doccheck,
   GET /api/me/doc-checklists, PUT /api/me/doc-checklists/{key}). The device list is the working copy
   (AppState.docChecks); on sign-in, after a change and back online the two are merged by the later change
   (logic.ts mergeChecks) and the lists the server lacks are sent. A cleared list is an empty copy with a fresh change
   time (logic.ts clearList): it wins the merge on every device and leaves the device once the server holds it.
   A change made while a sync runs is not lost: the sync runs once more when the current one ends. */
import { useEffect } from 'react';
import { api, ApiError, useAccount } from '@/lib/account';
import { getState, update } from '@/lib/store';
import { checkPuts, checkSig, cleanOne, mergeChecks, pruneSynced, serialRunner, type DocCheck } from './logic';

const KEY = 'studenthub.doccheck';
type Synced = Record<string, string>; // list key -> signature the server holds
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
const same = (a: DocCheck[], b: DocCheck[]) => a.length === b.length && a.every((c, i) => c.key === b[i].key && checkSig(c) === checkSig(b[i]));

/** one pass: pull the server's lists, merge them into the device state, push what the server lacks, drop the
    empty (cleared) lists the server holds */
async function syncOnce(uid: number): Promise<void> {
  const synced = readSynced(uid);
  let server: DocCheck[];
  try {
    const r = await api<{ items: unknown[] }>('/api/me/doc-checklists', { cache: 'no-store' });
    server = (r.items ?? []).map(cleanOne).filter((c): c is DocCheck => !!c);
  } catch { return; } // offline or signed out: nothing to merge
  for (const s of server) synced[s.key] = checkSig(s);
  if (!same(mergeChecks(getState().docChecks, server), getState().docChecks)) {
    update(s => { s.docChecks = mergeChecks(s.docChecks, server); });
  }
  for (const c of checkPuts(getState().docChecks, synced)) {
    try {
      await api(path(c.key), { method: 'PUT', body: body(c) });
      synced[c.key] = checkSig(c);
    } catch (e) {
      if (e instanceof ApiError && e.status === 400) synced[c.key] = checkSig(c); // refused for good (too many, invalid)
      else if (e instanceof ApiError && e.status === 401) break;
    }
  }
  writeSynced(uid, synced);
  const pruned = pruneSynced(getState().docChecks, synced);
  if (pruned.length !== getState().docChecks.length) update(s => { s.docChecks = pruneSynced(s.docChecks, synced); });
}

const runners = new Map<number, () => Promise<void>>();
/** run a sync; called while one runs, it starts one more pass when the current one ends (logic.ts serialRunner) */
export function syncChecklists(uid: number): Promise<void> {
  let r = runners.get(uid);
  if (!r) { r = serialRunner(() => syncOnce(uid)); runners.set(uid, r); }
  return r();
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
