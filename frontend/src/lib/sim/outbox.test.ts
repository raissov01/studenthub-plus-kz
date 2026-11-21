/* Offline answer queue: seq order, persistence, ack, server last_seq. Run: npx tsx --test src/lib/sim/outbox.test.ts */
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { memoryStore, Outbox } from './outbox';

test('seq is monotonic per attempt and survives a new Outbox on the same store (reload)', async () => {
  const store = memoryStore();
  const a = new Outbox(store, 7);
  await a.init(0);
  const o1 = await a.push(1, 'answer', { item_id: 10, value: 'A' }, 1200, 0);
  const o2 = await a.push(1, 'mark', { item_id: 10, on: true }, 1300, 0);
  assert.deepEqual([o1.seq, o2.seq], [1, 2]);
  assert.equal(o1.elapsed_ms, 1200);
  assert.equal(o1.client_at, new Date(0).toISOString());
  const b = new Outbox(store, 7);
  await b.init(0);
  assert.equal(b.lastSeq, 2);
  assert.equal((await b.push(1, 'answer', { item_id: 11, value: 'B' }, 1, 0)).seq, 3);
  assert.deepEqual((await b.pending()).map(o => o.seq), [1, 2, 3]);
  // another attempt has its own counter
  const c = new Outbox(store, 8);
  await c.init(0);
  assert.equal((await c.push(5, 'answer', { item_id: 1, value: 'C' }, 0, 0)).seq, 1);
});

test('ack drops what the server applied; pending keeps seq order and the batch limit', async () => {
  const box = new Outbox(memoryStore(), 1);
  await box.init(0);
  for (let i = 0; i < 5; i++) await box.push(1, 'answer', { item_id: i, value: 'A' }, i);
  assert.deepEqual((await box.pending(3)).map(o => o.seq), [1, 2, 3]);
  await box.ack(3);
  assert.deepEqual((await box.pending()).map(o => o.seq), [4, 5]);
  assert.equal(await box.count(), 2);
  await box.ack(5);
  assert.equal(await box.count(), 0);
  assert.equal((await box.push(1, 'answer', { item_id: 9, value: 'D' }, 0)).seq, 6, 'ack never resets the counter');
});

test('the counter starts past the server last_seq (takeover from another device) and resent ops are dropped', async () => {
  const store = memoryStore();
  const box = new Outbox(store, 3);
  await box.init(0);
  await box.push(1, 'answer', { item_id: 1, value: 'A' }, 0);
  await box.push(1, 'answer', { item_id: 2, value: 'B' }, 0);
  // reload: the server already has seq 1, and later another device went on to 40
  const again = new Outbox(store, 3);
  await again.init(1);
  assert.deepEqual((await again.pending()).map(o => o.seq), [2]);
  await again.init(40);
  assert.equal(await again.count(), 0, 'seq 2 ≤ 40 is already decided on the server');
  assert.equal((await again.push(1, 'mark', { item_id: 1, on: true }, 0)).seq, 41);
});

test('an applied_seq above the local counter moves the counter', async () => {
  const box = new Outbox(memoryStore(), 4);
  await box.init(0);
  await box.ack(12);
  assert.equal(box.lastSeq, 12);
  assert.equal((await box.push(1, 'answer', { item_id: 1, value: 'A' }, 0)).seq, 13);
});

test('elapsed_ms is > 0 and never decreases within a run, also after a reload', async () => {
  const store = memoryStore();
  const box = new Outbox(store, 5);
  await box.init(0);
  assert.equal((await box.push(1, 'time', { item_id: 1, ms: 10 }, -40)).elapsed_ms, 1, 'the server refuses 0 and below');
  assert.equal((await box.push(1, 'answer', { item_id: 1, value: 'A' }, 5000)).elapsed_ms, 5000);
  // a new offset made the clock look 30 ms earlier: the op keeps the run's last value
  assert.equal((await box.push(1, 'answer', { item_id: 1, value: 'B' }, 4970)).elapsed_ms, 5000);
  assert.equal((await box.push(2, 'answer', { item_id: 9, value: 'C' }, 100)).elapsed_ms, 100, 'each run has its own clock');
  const reloaded = new Outbox(store, 5);
  await reloaded.init(0);
  assert.equal((await reloaded.push(1, 'mark', { item_id: 1, on: true }, 4990)).elapsed_ms, 5000);
  assert.equal((await reloaded.push(1, 'mark', { item_id: 1, on: false }, 6200.4)).elapsed_ms, 6200);
});

test('ack of applied_seq also drops ops the server refused for good (stale / bad_elapsed)', async () => {
  const box = new Outbox(memoryStore(), 6);
  await box.init(0);
  for (let i = 1; i <= 3; i++) await box.push(1, 'answer', { item_id: 1, value: 'A' }, i * 1000);
  // the server answered applied_seq 3 with rejected [{seq:2, code:'stale'}]: nothing is resent
  await box.ack(3);
  assert.equal(await box.count(), 0);
});

test('a reconnect sends the whole outbox: consecutive batches in seq order, `more` on all but the last', async () => {
  const box = new Outbox(memoryStore(), 9);
  await box.init(0);
  for (let i = 1; i <= 230; i++) await box.push(1, 'answer', { item_id: i, value: 'A' }, i);
  const sent: [number, number, boolean][] = [];
  for (let b = await box.batch(100); b.ops.length; b = await box.batch(100)) {
    sent.push([b.ops[0].seq, b.ops[b.ops.length - 1].seq, b.more]);
    await box.ack(b.ops[b.ops.length - 1].seq);
  }
  assert.deepEqual(sent, [[1, 100, true], [101, 200, true], [201, 230, false]]);
});

test('time ops of one item are coalesced before sending; the ack covers the merged ones', async () => {
  const box = new Outbox(memoryStore(), 10);
  await box.init(0);
  await box.push(1, 'time', { item_id: 7, ms: 1500 }, 1000);
  await box.push(1, 'answer', { item_id: 7, value: 'B' }, 2000);
  await box.push(1, 'time', { item_id: 8, ms: 900 }, 3000);
  await box.push(1, 'time', { item_id: 7, ms: 2500 }, 4000);
  const { ops, more } = await box.batch(500);
  assert.equal(more, false);
  assert.deepEqual(ops.map(o => [o.seq, o.type, o.payload, o.elapsed_ms]), [
    [2, 'answer', { item_id: 7, value: 'B' }, 2000],
    [3, 'time', { item_id: 8, ms: 900 }, 3000],
    [4, 'time', { item_id: 7, ms: 4000 }, 4000],
  ]);
  await box.ack(ops[ops.length - 1].seq);
  assert.equal(await box.count(), 0, 'seq 1 went inside seq 4');
});

test('module content is cached per run', async () => {
  const store = memoryStore();
  assert.equal(await store.getContent(5), null);
  const c = { module_id: 1, groups: [], stimuli: [], items: [], assets: {} };
  await store.putContent(5, c);
  assert.deepEqual(await store.getContent(5), c);
});
