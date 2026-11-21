/* The reader's marks and position: always saved on the device first (works signed out and offline), queued, and
   synced with the API while the student is signed in (backend/internal/reader). */
import { api, ApiError, getAccount } from '@/lib/account';
import type { Lang } from '@/lib/types';
import { backoff, Queue, SyncError, type Batch, type FlushResult } from './queue';
import { deviceKV } from './storage';
import { mergeMarks, type Mark, type Progress } from './types';

export interface Recent { file: string; at: number; page: number; pages?: number }

let queue: Queue | null = null;
async function q(): Promise<Queue> {
  queue ??= new Queue(await deviceKV());
  return queue;
}

export async function localMarks(file: string): Promise<Mark[]> {
  return (await (await deviceKV()).get<Mark[]>('m:' + file)) ?? [];
}
async function saveLocal(file: string, marks: Mark[]) {
  await (await deviceKV()).set('m:' + file, marks);
}
export async function localProgress(file: string): Promise<Progress | undefined> {
  return (await deviceKV()).get<Progress>('p:' + file);
}

/** «Менің кітаптарым» on this device, newest first */
export async function recentBooks(): Promise<Recent[]> {
  return (await (await deviceKV()).get<Recent[]>('recent')) ?? [];
}

/** a change of one mark (a tombstone for a deletion): stored and queued */
export async function putMark(file: string, m: Mark): Promise<void> {
  const all = mergeMarks(await localMarks(file), [m]);
  await saveLocal(file, all);
  await (await q()).push(file, m.deleted ? { op: 'del', id: m.id, rev: m.rev } : { op: 'up', mark: m });
}

function syncErr(e: unknown): SyncError {
  if (e instanceof ApiError) {
    if (e.status === 400) return new SyncError('invalid');
    if (e.status === 401 || e.status === 403) return new SyncError('auth');
    if (e.status === 409) return new SyncError('limit');
    if (e.status === 429) return new SyncError('rate', e.retryAfter);
    if (e.status >= 500) return new SyncError('server');
  }
  return new SyncError('network');
}

const send = (lang: Lang) => async (file: string, b: Batch): Promise<Mark[]> => {
  try {
    const r = await api<{ items: Mark[] }>(`/api/reader/books/${file}/sync`, { method: 'POST', body: b, lang });
    return r.items ?? [];
  } catch (e) { throw syncErr(e); }
};

const signedIn = () => !!getAccount().user && !getAccount().needsConsent;

/** send the queue of this book (signed in only), merge the server's copies; the merged marks */
export async function flush(file: string, lang: Lang): Promise<{ marks: Mark[]; result?: FlushResult }> {
  if (!signedIn()) return { marks: await localMarks(file) };
  const result = await (await q()).flush(file, send(lang));
  let marks = await localMarks(file);
  if (result.server.length) {
    marks = mergeMarks(marks, result.server);
    await saveLocal(file, marks);
  }
  return { marks, result };
}

/** pull the server's marks and position for this book, merge with the device's, then push what the server lacks */
export async function pull(file: string, lang: Lang): Promise<{ marks: Mark[]; progress?: Progress; error?: string }> {
  let marks = await localMarks(file);
  let progress = await localProgress(file);
  if (!signedIn()) return { marks, progress };
  try {
    const r = await api<{ items: (Mark & { updatedAt?: string })[]; progress: { page: number; pages: number | null; zoom: number; mode: 'page' | 'text'; updatedAt: string } | null }>(`/api/reader/books/${file}`, { lang });
    const server = (r.items ?? []).map(m => { const c: Mark & { updatedAt?: string } = { ...m }; delete c.updatedAt; return c as Mark; });
    // device marks the server has never seen (made signed out, or offline) go up with the next flush
    const known = new Map(server.map(m => [m.id, m.rev]));
    const queue_ = await q();
    for (const m of marks) if (!known.has(m.id) || known.get(m.id)! < m.rev) await queue_.push(file, m.deleted ? { op: 'del', id: m.id, rev: m.rev } : { op: 'up', mark: m });
    marks = mergeMarks(marks, server);
    await saveLocal(file, marks);
    if (r.progress) {
      const at = Date.parse(r.progress.updatedAt) || 0;
      if (!progress || at > progress.at) {
        progress = { page: r.progress.page, pages: r.progress.pages ?? undefined, zoom: r.progress.zoom, mode: r.progress.mode, at };
        await (await deviceKV()).set('p:' + file, progress);
      }
    }
    const f = await flush(file, lang);
    return { marks: f.marks, progress, error: f.result?.error };
  } catch (e) {
    return { marks, progress, error: syncErr(e).kind };
  }
}

const timers = new Map<string, ReturnType<typeof setTimeout>>();
/** the position: on the device at once, to the server a few seconds after the student stops moving */
export async function saveProgress(file: string, p: Progress, lang: Lang): Promise<void> {
  const kv = await deviceKV();
  await kv.set('p:' + file, p);
  const recent = (await recentBooks()).filter(r => r.file !== file);
  recent.unshift({ file, at: p.at, page: p.page, pages: p.pages });
  await kv.set('recent', recent.slice(0, 30));
  clearTimeout(timers.get(file));
  timers.set(file, setTimeout(() => {
    if (!signedIn()) return;
    void api(`/api/reader/books/${file}/progress`, { method: 'PUT', body: { page: p.page, pages: p.pages, zoom: Math.round(p.zoom * 100) / 100, mode: p.mode }, lang }).catch(() => undefined);
  }, 4000));
}

/** the server's «Менің кітаптарым» (signed in), merged with this device's list */
export async function allRecent(lang: Lang): Promise<Recent[]> {
  const local = await recentBooks();
  if (!signedIn()) return local;
  try {
    const r = await api<{ items: { fileId: string; page: number; pages: number | null; updatedAt: string }[] }>('/api/reader/books', { lang });
    const by = new Map(local.map(x => [x.file, x]));
    for (const s of r.items ?? []) {
      const at = Date.parse(s.updatedAt) || 0;
      const cur = by.get(s.fileId);
      if (!cur || at > cur.at) by.set(s.fileId, { file: s.fileId, at, page: s.page, pages: s.pages ?? undefined });
    }
    return [...by.values()].sort((a, b) => b.at - a.at);
  } catch {
    return local;
  }
}

/** keep trying the queue in the background: on reconnect and with back-off after a failure */
export function autoSync(file: string, lang: Lang, onMarks: (m: Mark[]) => void, onState: (s: 'synced' | 'pending' | 'offline' | 'signedout' | 'limit') => void): { stop: () => void; kick: () => void } {
  let attempt = 0, timer: ReturnType<typeof setTimeout> | undefined, stopped = false;
  const run = async () => {
    if (stopped) return;
    if (!signedIn()) { onState((await (await q()).pending(file)).length ? 'signedout' : 'synced'); return; }
    const { marks, result } = await flush(file, lang);
    if (stopped) return;
    if (result?.server.length) onMarks(marks);
    if (!result?.error) { attempt = 0; onState(result?.left ? 'pending' : 'synced'); return; }
    onState(result.error === 'limit' ? 'limit' : result.error === 'network' ? 'offline' : 'pending');
    if (result.error === 'auth' || result.error === 'limit') return;
    timer = setTimeout(run, backoff(attempt++, result.retryAfter) * 1000);
  };
  const kick = () => { clearTimeout(timer); attempt = 0; void run(); };
  window.addEventListener('online', kick);
  const iv = setInterval(() => { void run(); }, 20_000);
  void run();
  return { stop: () => { stopped = true; clearTimeout(timer); clearInterval(iv); window.removeEventListener('online', kick); }, kick };
}
