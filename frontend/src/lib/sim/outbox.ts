/* Offline answer queue (architecture §5 «Offline outbox», docs/exam-sim.md «API changes after review»). Every
   student action is an op with one per-attempt seq; it is applied to the screen at once and kept here until a sync
   answers applied_seq ≥ seq (applied, or refused for good: stale / bad_elapsed / deadline codes). The server decides
   idempotency per item field, so a replay is harmless; the seq counter never goes below the server's last_seq (a
   takeover from another device starts past what that device sent).
   elapsed_ms (ms since the module's started_at on the server-offset clock) is required: > 0 and never decreasing
   within a module, also across a reload — the last value per run is kept with the counter.
   Storage is an interface: IndexedDB in the browser (idbStore), a Map in the tests (memoryStore). */
import type { Content, Op, OpType } from '@/lib/exam-api';

export interface OutboxStore {
  /** all queued ops of an attempt, any order */
  ops(attemptId: number): Promise<Op[]>;
  put(attemptId: number, op: Op): Promise<void>;
  /** drop the ops with seq ≤ upTo */
  drop(attemptId: number, upTo: number): Promise<void>;
  getSeq(attemptId: number): Promise<number>;
  setSeq(attemptId: number, seq: number): Promise<void>;
  /** the highest elapsed_ms handed out in a run */
  getElapsed(runId: number): Promise<number>;
  setElapsed(runId: number, ms: number): Promise<void>;
  /** module content cached at start, so a reload without internet still renders the module */
  getContent(runId: number): Promise<Content | null>;
  putContent(runId: number, c: Content): Promise<void>;
  /** the last attempt state this tab saw (a reload without internet starts from it) */
  getSnapshot<T>(attemptId: number): Promise<T | null>;
  putSnapshot<T>(attemptId: number, s: T): Promise<void>;
}

export class Outbox {
  private seq = 0;
  private elapsed = new Map<number, number>();
  private loaded: Promise<void> | null = null;
  constructor(private store: OutboxStore, readonly attemptId: number) {}

  private load() {
    return (this.loaded ??= this.store.getSeq(this.attemptId).then(s => { this.seq = Math.max(this.seq, s); }));
  }

  /** load the counter and line it up with the server: serverLastSeq = attempts.last_seq of the state answer */
  async init(serverLastSeq: number): Promise<void> {
    await this.load();
    if (serverLastSeq > this.seq) { this.seq = serverLastSeq; await this.store.setSeq(this.attemptId, serverLastSeq); }
    // anything the server already has is not resent
    await this.store.drop(this.attemptId, serverLastSeq);
  }

  /** the highest seq handed out */
  get lastSeq() { return this.seq; }

  /** queue an action; returns the op with its seq */
  async push(runId: number, type: OpType, payload: Record<string, unknown>, elapsed: number, now = Date.now()): Promise<Op> {
    await this.load();
    // > 0 and never below an earlier op of the run (a new clock offset after a reload may shift by a few ms)
    const before = this.elapsed.get(runId) ?? (await this.store.getElapsed(runId));
    const ms = Math.max(1, Math.round(elapsed), before);
    this.elapsed.set(runId, ms);
    const op: Op = { seq: ++this.seq, run_id: runId, type, payload, elapsed_ms: ms, client_at: new Date(now).toISOString() };
    // the counter first: a crash between the two writes skips a number, never reuses one
    await this.store.setSeq(this.attemptId, this.seq);
    await this.store.setElapsed(runId, ms);
    await this.store.put(this.attemptId, op);
    return op;
  }

  /** queued ops in seq order, at most `limit` */
  async pending(limit = Number.MAX_SAFE_INTEGER): Promise<Op[]> {
    const all = await this.store.ops(this.attemptId);
    return all.sort((a, b) => a.seq - b.seq).slice(0, limit);
  }

  /** the next sync request: coalesced ops, at most `size` of them and `maxBytes` serialized, and whether more follows */
  async batch(size: number, maxBytes = Number.MAX_SAFE_INTEGER): Promise<{ ops: Op[]; more: boolean }> {
    return takeBatch(coalesce(await this.pending()), size, maxBytes);
  }

  async count(): Promise<number> { return (await this.store.ops(this.attemptId)).length; }

  /** the server applied (or refused for good) every op up to appliedSeq */
  async ack(appliedSeq: number): Promise<void> {
    if (appliedSeq > this.seq) { this.seq = appliedSeq; await this.store.setSeq(this.attemptId, appliedSeq); }
    await this.store.drop(this.attemptId, appliedSeq);
  }
}

/** before sending: «answer» ops of one item keep only the latest value; «time» ops of one item are merged (summed ms)
    into the latest one. The op kept is the group's highest seq, so an ack of applied_seq still drops every op it
    stands for. Other ops (mark, eliminate, event) go as they are. */
export function coalesce(ops: Op[]): Op[] {
  const sorted = [...ops].sort((a, b) => a.seq - b.seq);
  const lastAnswer = new Map<string, number>();
  for (const op of sorted) if (op.type === 'answer') lastAnswer.set(`${op.run_id}:${(op.payload as { item_id?: number }).item_id}`, op.seq);
  return coalesceTime(sorted.filter(op => op.type !== 'answer' || lastAnswer.get(`${op.run_id}:${(op.payload as { item_id?: number }).item_id}`) === op.seq));
}

/** the first ops in seq order that fit `maxOps` and `maxBytes` (JSON size of the ops array); never fewer than one op,
    so a single oversized op still goes and the server decides */
export function takeBatch(ops: Op[], maxOps: number, maxBytes: number): { ops: Op[]; more: boolean } {
  const out: Op[] = [];
  let bytes = 2; // []
  for (const op of ops) {
    if (out.length >= Math.max(1, maxOps)) break;
    const size = new TextEncoder().encode(JSON.stringify(op)).length + (out.length ? 1 : 0);
    if (out.length > 0 && bytes + size > maxBytes) break;
    out.push(op);
    bytes += size;
  }
  return { ops: out, more: ops.length > out.length };
}

/** after a 413 body_too_large: the next request carries half as many ops (at least one) */
export const halveBatch = (sent: number) => Math.max(1, Math.floor(sent / 2));

export function coalesceTime(ops: Op[]): Op[] {
  const sorted = [...ops].sort((a, b) => a.seq - b.seq);
  const groups = new Map<string, Op[]>();
  for (const op of sorted) {
    if (op.type !== 'time') continue;
    const k = `${op.run_id}:${(op.payload as { item_id?: number }).item_id}`;
    const g = groups.get(k);
    if (g) g.push(op); else groups.set(k, [op]);
  }
  const out: Op[] = [];
  for (const op of sorted) {
    if (op.type !== 'time') { out.push(op); continue; }
    const g = groups.get(`${op.run_id}:${(op.payload as { item_id?: number }).item_id}`)!;
    if (op !== g[g.length - 1]) continue;
    const ms = g.reduce((n, x) => n + (Number((x.payload as { ms?: number }).ms) || 0), 0);
    out.push(g.length === 1 ? op : { ...op, payload: { ...op.payload, ms: Math.min(ms, 4 * 3600_000) } });
  }
  return out;
}

/** a Map-backed store: unit tests, and the fallback when IndexedDB is not available (private mode in some browsers) */
export function memoryStore(): OutboxStore {
  const ops = new Map<number, Map<number, Op>>();
  const seqs = new Map<number, number>();
  const elapsed = new Map<number, number>();
  const content = new Map<number, Content>();
  const snaps = new Map<number, unknown>();
  const of = (a: number) => { let m = ops.get(a); if (!m) ops.set(a, (m = new Map())); return m; };
  return {
    async ops(a) { return [...of(a).values()].map(o => ({ ...o })); },
    async put(a, op) { of(a).set(op.seq, { ...op }); },
    async drop(a, upTo) { for (const s of [...of(a).keys()]) if (s <= upTo) of(a).delete(s); },
    async getSeq(a) { return seqs.get(a) ?? 0; },
    async setSeq(a, s) { seqs.set(a, s); },
    async getElapsed(r) { return elapsed.get(r) ?? 0; },
    async setElapsed(r, ms) { elapsed.set(r, ms); },
    async getContent(r) { return content.get(r) ?? null; },
    async putContent(r, c) { content.set(r, c); },
    async getSnapshot<T>(a: number) { return (snaps.get(a) as T | undefined) ?? null; },
    async putSnapshot(a, x) { snaps.set(a, structuredClone(x)); },
  };
}

/* ---------- IndexedDB ---------- */
const DB = 'siva-sim', VERSION = 1;
function openDb(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const r = indexedDB.open(DB, VERSION);
    r.onupgradeneeded = () => {
      const db = r.result;
      if (!db.objectStoreNames.contains('ops')) db.createObjectStore('ops', { keyPath: ['attempt', 'seq'] });
      if (!db.objectStoreNames.contains('meta')) db.createObjectStore('meta');
      if (!db.objectStoreNames.contains('content')) db.createObjectStore('content');
    };
    r.onsuccess = () => resolve(r.result);
    r.onerror = () => reject(r.error);
  });
}
function req<T>(r: IDBRequest<T>): Promise<T> {
  return new Promise((resolve, reject) => { r.onsuccess = () => resolve(r.result); r.onerror = () => reject(r.error); });
}

export function idbStore(): OutboxStore {
  let db: Promise<IDBDatabase> | null = null;
  const tx = async (stores: string[], mode: IDBTransactionMode) => (await (db ??= openDb())).transaction(stores, mode);
  const range = (a: number, upTo = Number.MAX_SAFE_INTEGER) => IDBKeyRange.bound([a, 0], [a, upTo]);
  return {
    async ops(a) {
      const rows = await req((await tx(['ops'], 'readonly')).objectStore('ops').getAll(range(a)));
      return (rows as (Op & { attempt: number })[]).map(({ attempt: _a, ...op }) => { void _a; return op; });
    },
    async put(a, op) { await req((await tx(['ops'], 'readwrite')).objectStore('ops').put({ ...op, attempt: a })); },
    async drop(a, upTo) { if (upTo > 0) await req((await tx(['ops'], 'readwrite')).objectStore('ops').delete(range(a, upTo))); },
    async getSeq(a) { return Number(await req((await tx(['meta'], 'readonly')).objectStore('meta').get('seq:' + a))) || 0; },
    async setSeq(a, s) { await req((await tx(['meta'], 'readwrite')).objectStore('meta').put(s, 'seq:' + a)); },
    async getElapsed(r) { return Number(await req((await tx(['meta'], 'readonly')).objectStore('meta').get('elapsed:' + r))) || 0; },
    async setElapsed(r, ms) { await req((await tx(['meta'], 'readwrite')).objectStore('meta').put(ms, 'elapsed:' + r)); },
    async getContent(r) { return ((await req((await tx(['content'], 'readonly')).objectStore('content').get(r))) as Content | undefined) ?? null; },
    async putContent(r, c) { await req((await tx(['content'], 'readwrite')).objectStore('content').put(c, r)); },
    async getSnapshot<T>(a: number) { return ((await req((await tx(['meta'], 'readonly')).objectStore('meta').get('state:' + a))) as T | undefined) ?? null; },
    async putSnapshot(a, x) { await req((await tx(['meta'], 'readwrite')).objectStore('meta').put(x, 'state:' + a)); },
  };
}

/** IndexedDB when the browser has it, else memory (answers then live only while the tab is open) */
export function browserStore(): OutboxStore {
  try { if (typeof indexedDB !== 'undefined') return idbStore(); } catch { /* blocked */ }
  return memoryStore();
}
