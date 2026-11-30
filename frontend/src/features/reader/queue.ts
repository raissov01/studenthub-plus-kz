/* The reader's offline queue: every change to a mark is queued per book and sent in batches to
   POST /api/reader/books/<file>/sync when the student is signed in and online. The queue survives reloads (a KV
   store: IndexedDB in the browser, a Map in tests).
   - Coalescing: a later change of the same mark replaces the queued one (only the newest revision is sent).
   - A batch holds at most MAX_BATCH upserts and MAX_BATCH deletions (the API's limits).
   - Success removes exactly what was sent; a change made while the batch was in flight stays queued.
   - The server's copy of every sent id comes back; the caller merges it (a newer copy from another device wins).
   - Network / server errors and 429 keep the queue and back off; 401 keeps it and waits for a sign-in; a 400 batch is
     retried one mark at a time once, and a mark the server still refuses is dropped (a poison item must not block
     the rest); 409 (too many marks in this book) keeps the queue and reports it. */
import type { Mark } from './types';

export const MAX_BATCH = 100;

export interface KV {
  get<T>(key: string): Promise<T | undefined>;
  set(key: string, value: unknown): Promise<void>;
  del(key: string): Promise<void>;
  /** Atomic read/modify/write, including across browser tabs. An undefined result removes the key. */
  update<T>(key: string, change: (old: T | undefined) => T | undefined): Promise<T | undefined>;
  keys(prefix: string): Promise<string[]>;
}

export type Op = { op: 'up'; mark: Mark } | { op: 'del'; id: string; rev: number };
const revOf = (o: Op) => (o.op === 'up' ? o.mark.rev : o.rev);
const idOf = (o: Op) => (o.op === 'up' ? o.mark.id : o.id);

export interface Batch { upserts: Mark[]; deletes: { id: string; rev: number }[] }
/** what a send can end in */
export type SendError = 'network' | 'server' | 'auth' | 'invalid' | 'limit' | 'rate';
export class SyncError extends Error {
  constructor(public kind: SendError, public retryAfter = 0) { super(kind); }
}
export type Send = (file: string, batch: Batch) => Promise<Mark[]>;

export interface FlushResult { sent: number; dropped: number; server: Mark[]; error?: SendError; retryAfter?: number; left: number }

/** an in-memory KV (tests; and the fallback when IndexedDB is unavailable, e.g. a private window) */
export function memoryKV(): KV & { clear(): Promise<void> } {
  const m = new Map<string, unknown>();
  return {
    get: async <T,>(k: string) => (m.has(k) ? (structuredClone(m.get(k)) as T) : undefined),
    set: async (k, v) => { m.set(k, structuredClone(v)); },
    del: async k => { m.delete(k); },
    async update<T>(k: string, change: (old: T | undefined) => T | undefined) {
      const value = change(structuredClone(m.get(k)) as T | undefined);
      if (value === undefined) m.delete(k); else m.set(k, structuredClone(value));
      return value;
    },
    clear: async () => { m.clear(); },
    keys: async p => [...m.keys()].filter(k => k.startsWith(p)),
  };
}

const qkey = (file: string) => 'q:' + file;

export class Queue {
  /** one flush per book at a time */
  private busy = new Map<string, Promise<FlushResult>>();
  constructor(private kv: KV) {}

  async pending(file: string): Promise<Op[]> {
    return (await this.kv.get<Op[]>(qkey(file))) ?? [];
  }

  /** queue a change; an older one of the same mark is replaced, an older revision never replaces a newer one */
  async push(file: string, op: Op): Promise<void> {
    await this.kv.update<Op[]>(qkey(file), (ops = []) => {
      const i = ops.findIndex(o => idOf(o) === idOf(op));
      if (i < 0) ops.push(op);
      else if (revOf(ops[i]) < revOf(op)) ops[i] = op;
      return ops;
    });
  }

  /** the books with queued changes */
  async books(): Promise<string[]> {
    const out: string[] = [];
    for (const k of await this.kv.keys('q:')) if ((await this.pending(k.slice(2))).length) out.push(k.slice(2));
    return out;
  }

  private async removeSent(file: string, sent: Op[]): Promise<number> {
    const done = new Map(sent.map(o => [idOf(o), revOf(o)]));
    const left = await this.kv.update<Op[]>(qkey(file), (ops = []) => {
      const keep = ops.filter(o => !(done.has(idOf(o)) && revOf(o) <= done.get(idOf(o))!));
      return keep.length ? keep : undefined;
    });
    return left?.length ?? 0;
  }

  private static batch(ops: Op[]): Batch {
    return {
      upserts: ops.filter((o): o is Extract<Op, { op: 'up' }> => o.op === 'up').map(o => o.mark),
      deletes: ops.filter((o): o is Extract<Op, { op: 'del' }> => o.op === 'del').map(o => ({ id: o.id, rev: o.rev })),
    };
  }

  /** send this book's queue, batch after batch, until it is empty or a send fails */
  flush(file: string, send: Send): Promise<FlushResult> {
    const cur = this.busy.get(file);
    if (cur) return cur;
    const p = this.run(file, send).finally(() => this.busy.delete(file));
    this.busy.set(file, p);
    return p;
  }

  private async run(file: string, send: Send): Promise<FlushResult> {
    const res: FlushResult = { sent: 0, dropped: 0, server: [], left: 0 };
    for (let guard = 0; guard < 1000; guard++) {
      const ops = await this.pending(file);
      if (!ops.length) break;
      const ups = ops.filter(o => o.op === 'up').slice(0, MAX_BATCH);
      const dels = ops.filter(o => o.op === 'del').slice(0, MAX_BATCH);
      const chunk = [...ups, ...dels];
      try {
        res.server.push(...await send(file, Queue.batch(chunk)));
        res.sent += chunk.length;
        await this.removeSent(file, chunk);
      } catch (e) {
        const err = e instanceof SyncError ? e : new SyncError('network');
        if (err.kind !== 'invalid') {
          res.error = err.kind;
          res.retryAfter = err.retryAfter;
          break;
        }
        // find the refused marks one by one; the rest go through
        for (const op of chunk) {
          try {
            res.server.push(...await send(file, Queue.batch([op])));
            res.sent++;
          } catch (e2) {
            const k = e2 instanceof SyncError ? e2.kind : 'network';
            if (k !== 'invalid') { res.error = k; res.retryAfter = e2 instanceof SyncError ? e2.retryAfter : 0; res.left = (await this.pending(file)).length; return res; }
            res.dropped++;
          }
          await this.removeSent(file, [op]);
        }
      }
    }
    res.left = (await this.pending(file)).length;
    return res;
  }
}

/** seconds to wait before the n-th retry (1, 2, 4 … 300), or the server's Retry-After */
export const backoff = (attempt: number, retryAfter = 0) => Math.max(retryAfter, Math.min(300, 2 ** Math.max(0, attempt)));
