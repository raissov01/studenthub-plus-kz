/* The working copy lives on the device. Signed-in devices pull the account copy, merge by change time,
   then send local changes. Empty copies carry clears to other devices. */
import { useEffect, useSyncExternalStore } from 'react';
import { ApiError, deviceApi, getDeviceSession, useDeviceSession, type DeviceSession } from '@/lib/account';
import { getState, update } from '@/lib/store';
import { checkPuts, checkSig, cleanOne, isEmpty, mergeChecks, pruneSynced, serialRunner, type DocCheck } from './logic';

const KEY = 'studenthub.doccheck';
const PATH = '/api/me/doc-checklists';
type Synced = Record<string, string>;
interface Checkpoint {
  known: Synced;
  cleared: Record<string, number>;
  prunedThrough: number;
}
const checkpoints = new WeakMap<DeviceSession, Checkpoint>();

function readCheckpoint(session: DeviceSession): Checkpoint {
  const empty = { known: {}, cleared: {}, prunedThrough: 0 };
  if (!session.canSync) return empty;
  const current = checkpoints.get(session);
  if (current) return current;
  let checkpoint: Checkpoint = empty;
  try {
    const v = JSON.parse(window.localStorage.getItem(`${KEY}.${session.uid}`) || '{}');
    // The original flat map also recorded rejected writes, so it cannot prove a version was on the server.
    if (v?.version === 2) {
      const { known, cleared, prunedThrough } = v;
      checkpoint = { known: known ?? {}, cleared: cleared ?? {}, prunedThrough: Number.isSafeInteger(prunedThrough) ? prunedThrough : 0 };
    }
  } catch { /* unavailable storage */ }
  checkpoints.set(session, checkpoint);
  return checkpoint;
}

export function checklistChangeTime(key: string) {
  const { cleared, prunedThrough } = readCheckpoint(getDeviceSession());
  const clear = cleared[key];
  // Only explicit edits get a fresh version. Automatic sync preserves the original time of offline changes.
  return Math.max(Date.now(), Number.isSafeInteger(clear) ? clear + 1 : 0, prunedThrough + 1);
}

export function checklistWasCleared(key: string) {
  return key in readCheckpoint(getDeviceSession()).cleared;
}

const body = (c: DocCheck) => ({ title: c.title, done: c.done, total: c.total, deadline: c.deadline, at: c.at });
const same = (a: DocCheck[], b: DocCheck[]) => a.length === b.length && a.every((c, i) => c.key === b[i].key && checkSig(c) === checkSig(b[i]));

async function pull(session: DeviceSession, checkpoint: Checkpoint, known: Synced): Promise<Synced> {
  const r = await deviceApi<{ items: unknown[]; prunedThrough?: number }>(session, PATH, { cache: 'no-store' });
  if (session !== getDeviceSession()) return {};
  const server = (r.items ?? []).map(cleanOne).filter((c): c is DocCheck => !!c);
  const synced = Object.fromEntries(server.map(c => [c.key, checkSig(c)]));
  checkpoint.prunedThrough = Math.max(checkpoint.prunedThrough, r.prunedThrough ?? 0);
  checkpoint.cleared = Object.fromEntries(server.filter(isEmpty).map(c => [c.key, c.at]));
  const { docChecks } = getState();
  const present = new Set(server.map(c => c.key));
  const remaining = docChecks.filter(c => {
    if (c.at > checkpoint.prunedThrough || present.has(c.key)) return true;
    // A known copy predates a compacted clear. Preserve unknown progress so the user can resolve its rejection.
    return !isEmpty(c) && known[c.key] !== checkSig(c);
  });
  const next = pruneSynced(mergeChecks(remaining, server), synced);
  if (!same(docChecks, next)) update(s => { s.docChecks = next; });
  setStatus(session, { canImport: Number.isSafeInteger(r.prunedThrough) });
  return synced;
}

type Issue = 'too_many' | 'stale' | 'invalid' | 'retry';
interface Status { running: boolean; issue: Issue | null; canImport: boolean }
const IDLE: Status = { running: false, issue: null, canImport: false };
const statuses = new WeakMap<DeviceSession, Status>();
const listeners = new Set<() => void>();
const subscribe = (l: () => void) => { listeners.add(l); return () => { listeners.delete(l); }; };
function setStatus(session: DeviceSession, status: Partial<Status>) {
  if (session !== getDeviceSession()) return;
  statuses.set(session, { ...(statuses.get(session) ?? IDLE), ...status });
  listeners.forEach(l => l());
}

function issueFor(error: unknown): Issue {
  if (!(error instanceof ApiError)) return 'retry';
  if (error.code === 'too_many' || error.code === 'stale') return error.code;
  return error.status === 400 ? 'invalid' : 'retry';
}

async function syncOnce(session: DeviceSession): Promise<void> {
  if (session !== getDeviceSession()) return;
  setStatus(session, { running: true });
  const checkpoint = readCheckpoint(session);
  let synced: Synced;
  try {
    synced = await pull(session, checkpoint, checkpoint.known);
  } catch (error) {
    setStatus(session, { running: false, issue: issueFor(error) });
    return;
  }

  if (session !== getDeviceSession()) return;
  const failures = new Map<string, { signature: string; issue: Issue }>();
  let conflict = false;
  // Clears free capacity before any new active lists are sent.
  const pending = checkPuts(getState().docChecks, synced).sort((a, b) => Number(isEmpty(b)) - Number(isEmpty(a)));
  for (const c of pending) {
    const sig = checkSig(c);
    if (!getState().docChecks.some(current => current.key === c.key && checkSig(current) === sig)) continue;
    try {
      const r = await deviceApi<{ applied?: boolean }>(session, `${PATH}/${encodeURIComponent(c.key)}`, { method: 'PUT', body: body(c) });
      if (session !== getDeviceSession()) return;
      if (r?.applied !== true) {
        conflict = true;
        failures.set(c.key, { signature: sig, issue: 'retry' });
      } else {
        synced[c.key] = sig;
        if (isEmpty(c)) checkpoint.cleared[c.key] = c.at;
        else delete checkpoint.cleared[c.key];
      }
    } catch (error) {
      if (session !== getDeviceSession()) return;
      failures.set(c.key, { signature: sig, issue: issueFor(error) });
      if (error instanceof ApiError && (error.status === 0 || error.status === 401 || error.status === 429 || error.status >= 500)) break;
    }
  }

  if (session !== getDeviceSession()) return;
  let issue: Issue | null = null;
  if (conflict) {
    // A competing write landed after our GET. Only the subsequent server snapshot can settle that change.
    try { synced = await pull(session, checkpoint, { ...checkpoint.known, ...synced }); }
    catch (error) { issue = issueFor(error); }
  }
  if (session !== getDeviceSession()) return;
  const local = getState().docChecks;
  const pruned = pruneSynced(local, synced);
  if (pruned.length !== local.length) update(s => { s.docChecks = pruned; });
  checkpoint.known = Object.fromEntries(pruned.filter(c => synced[c.key] === checkSig(c)).map(c => [c.key, synced[c.key]]));
  try { window.localStorage.setItem(`${KEY}.${session.uid}`, JSON.stringify({ version: 2, ...checkpoint })); } catch { /* recheck next time */ }
  for (const c of pruned) {
    const failed = failures.get(c.key);
    if (failed?.signature === checkSig(c) && synced[c.key] !== failed.signature) {
      issue = failed.issue;
      break;
    }
  }
  setStatus(session, { running: false, issue });
}

const runners = new WeakMap<DeviceSession, () => Promise<void>>();
function syncChecklists(session: DeviceSession): Promise<void> {
  let run = runners.get(session);
  if (!run) { run = serialRunner(() => syncOnce(session)); runners.set(session, run); }
  return run();
}

/** Unowned device work may be copied by request. The server checks atomically that the key is still absent. */
export async function importDeviceChecklists(session: DeviceSession, lists: DocCheck[]): Promise<boolean> {
  if (session !== getDeviceSession() || !statuses.get(session)?.canImport) return false;
  let allCopied = true;
  for (const c of lists) {
    try {
      const r = await deviceApi<{ applied: boolean }>(session, `${PATH}/${encodeURIComponent(c.key)}`, {
        method: 'PUT', body: body(c), headers: { 'If-None-Match': '*' },
      });
      allCopied &&= r?.applied === true;
    } catch (error) {
      if (session !== getDeviceSession()) return false;
      if (error instanceof ApiError && error.code === 'already_exists') continue;
      allCopied = false;
      if (error instanceof ApiError && !['stale', 'invalid', 'bad_request'].includes(error.code)) break;
    }
  }
  await syncChecklists(session);
  return allCopied;
}

export function useChecklistSyncStatus() {
  const session = useDeviceSession();
  const status = useSyncExternalStore(subscribe, () => statuses.get(session) ?? IDLE, () => IDLE);
  return { ...status, retry: () => void syncChecklists(session) };
}

/** Mounted in the app shell: on sign-in, after a list change and when the device comes back online. */
export function useChecklistSync(list: DocCheck[]) {
  const session = useDeviceSession();
  useEffect(() => {
    if (!session.canSync) return;
    const run = () => { void syncChecklists(session); };
    const t = setTimeout(run, 1200);
    window.addEventListener('online', run);
    return () => { clearTimeout(t); window.removeEventListener('online', run); };
  }, [session, list]);
}
