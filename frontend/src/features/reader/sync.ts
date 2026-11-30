/* Device annotations and their offline queue belong to one reader. Legacy, unscoped keys have no
   provable owner and are never read or uploaded. Settings can still erase them. */
import { ApiError, deviceApi, getDeviceSession, type DeviceSession } from '@/lib/account';
import type { Lang } from '@/lib/types';
import { backoff, Queue, SyncError, type Batch, type FlushResult, type KV } from './queue';
import { deviceKV } from './storage';
import { mergeMarks, type Mark, type Progress } from './types';

export interface Recent { file: string; at: number; page: number; pages?: number }
type SyncState = 'synced' | 'pending' | 'offline' | 'signedout' | 'limit';

function syncErr(e: unknown): SyncError {
  if (e instanceof ApiError) {
    if (e.status === 400) return new SyncError('invalid');
    if ([401, 403, 412].includes(e.status)) return new SyncError('auth');
    if (e.status === 409) return new SyncError('limit');
    if (e.status === 429) return new SyncError('rate', e.retryAfter);
    if (e.status >= 500) return new SyncError('server');
  }
  return new SyncError('network');
}

/** Bind every read and write, including a Queue retry after an await, to its originating session. */
function scopedKV(session: DeviceSession): KV {
  const prefix = session.uid ? `user:${session.uid}:` : 'guest:';
  const current = () => session.ready && getDeviceSession() === session;
  return {
    async get<T>(k: string) {
      const db = await deviceKV();
      const value = current() ? await db.get<T>(prefix + k) : undefined;
      return current() ? value : undefined;
    },
    async set(k, v) { const db = await deviceKV(); if (current()) await db.set(prefix + k, v); },
    async del(k) { const db = await deviceKV(); if (current()) await db.del(prefix + k); },
    async update<T>(key: string, change: (old: T | undefined) => T | undefined) {
      const db = await deviceKV();
      return current() ? db.update<T>(prefix + key, change) : undefined;
    },
    async keys(k) {
      const db = await deviceKV();
      const keys = current() ? await db.keys(prefix + k) : [];
      return current() ? keys.map(key => key.slice(prefix.length)) : [];
    },
  };
}

class ReaderData {
  private kv: KV;
  private queue: Queue;
  private timers = new Map<string, ReturnType<typeof setTimeout>>();

  constructor(readonly session: DeviceSession) {
    this.kv = scopedKV(session);
    this.queue = new Queue(this.kv);
  }

  private current() { return this.session === getDeviceSession(); }
  private async marks(file: string) { return (await this.kv.get<Mark[]>('m:' + file)) ?? []; }
  private async merge(file: string, incoming: Mark[]) {
    return (await this.kv.update<Mark[]>('m:' + file, (old = []) => mergeMarks(old, incoming))) ?? [];
  }
  private async recent() { return (await this.kv.get<Recent[]>('recent')) ?? []; }
  private queueMark(file: string, m: Mark) {
    return this.queue.push(file, m.deleted ? { op: 'del', id: m.id, rev: m.rev } : { op: 'up', mark: m });
  }

  async putMark(file: string, m: Mark) {
    await this.merge(file, [m]);
    if (this.session.canSync) await this.queueMark(file, m);
  }

  private async flush(file: string, lang: Lang): Promise<{ marks: Mark[]; result: FlushResult }> {
    const send = async (book: string, body: Batch) => {
      try {
        const r = await deviceApi<{ items: Mark[] }>(this.session, `/api/reader/books/${book}/sync`, { method: 'POST', body, lang });
        return r.items ?? [];
      } catch (e) { throw syncErr(e); }
    };
    const result = await this.queue.flush(file, send);
    const marks = result.server.length ? await this.merge(file, result.server) : await this.marks(file);
    return { marks, result };
  }

  async pull(file: string, lang: Lang) {
    let marks = await this.marks(file);
    let progress = await this.kv.get<Progress>('p:' + file);
    if (!this.session.canSync) return { marks, progress };
    try {
      const r = await deviceApi<{ items: (Mark & { updatedAt?: string })[]; progress: { page: number; pages: number | null; zoom: number; mode: 'page' | 'text'; updatedAt: string } | null }>(this.session, `/api/reader/books/${file}`, { lang });
      const server = (r.items ?? []).map(m => { const c = { ...m }; delete c.updatedAt; return c; });
      const known = new Map(server.map(m => [m.id, m.rev]));
      marks = await this.merge(file, server);
      for (const m of marks) if (!known.has(m.id) || known.get(m.id)! < m.rev) await this.queueMark(file, m);
      if (r.progress) {
        const at = Date.parse(r.progress.updatedAt) || 0;
        if (!progress || at > progress.at) {
          progress = { page: r.progress.page, pages: r.progress.pages ?? undefined, zoom: r.progress.zoom, mode: r.progress.mode, at };
          await this.kv.set('p:' + file, progress);
        }
      }
      marks = (await this.flush(file, lang)).marks;
    } catch { /* offline or a retired session: keep the scoped working copy */ }
    return this.current() ? { marks, progress } : { marks: [], progress: undefined };
  }

  async saveProgress(file: string, p: Progress, lang: Lang) {
    await this.kv.set('p:' + file, p);
    await this.kv.update<Recent[]>('recent', (old = []) =>
      [{ file, at: p.at, page: p.page, pages: p.pages }, ...old.filter(r => r.file !== file)].slice(0, 30));
    if (!this.session.canSync || !this.current()) return;
    clearTimeout(this.timers.get(file));
    this.timers.set(file, setTimeout(() => {
      this.timers.delete(file);
      void deviceApi(this.session, `/api/reader/books/${file}/progress`, { method: 'PUT', body: { page: p.page, pages: p.pages, zoom: Math.round(p.zoom * 100) / 100, mode: p.mode }, lang }).catch(() => undefined);
    }, 4000));
  }

  async allRecent(lang: Lang): Promise<Recent[]> {
    const local = await this.recent();
    if (!this.session.canSync) return local;
    try {
      const r = await deviceApi<{ items: { fileId: string; page: number; pages: number | null; updatedAt: string }[] }>(this.session, '/api/reader/books', { lang });
      const by = new Map(local.map(x => [x.file, x]));
      for (const s of r.items ?? []) {
        const at = Date.parse(s.updatedAt) || 0;
        const cur = by.get(s.fileId);
        if (!cur || at > cur.at) by.set(s.fileId, { file: s.fileId, at, page: s.page, pages: s.pages ?? undefined });
      }
      return [...by.values()].sort((a, b) => b.at - a.at);
    } catch { return this.current() ? local : []; }
  }

  autoSync(file: string, lang: Lang, onMarks: (m: Mark[]) => void, onState: (s: SyncState) => void) {
    let attempt = 0, timer: ReturnType<typeof setTimeout> | undefined, stopped = false;
    const run = async () => {
      if (stopped || !this.current()) return;
      if (!this.session.canSync) { onState('signedout'); return; }
      const { marks, result } = await this.flush(file, lang);
      if (stopped || !this.current()) return;
      if (result.server.length) onMarks(marks);
      if (!result.error) { attempt = 0; onState(result.left ? 'pending' : 'synced'); return; }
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
}

const readers = new WeakMap<DeviceSession, ReaderData>();
export function readerData(session: DeviceSession) {
  let reader = readers.get(session);
  if (!reader) { reader = new ReaderData(session); readers.set(session, reader); }
  return reader;
}
