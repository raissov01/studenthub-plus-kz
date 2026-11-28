import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  cachedOwner, clearReadCache, dropCached, failKind, isTransient, READ_MAX_DAYS, READ_PREFIX, readCacheable, readCached, savedAccount,
  updatedLabel, writeCached, type KV,
} from './offline';

/** a Map-backed localStorage */
function mem(): KV & { m: Map<string, string> } {
  const m = new Map<string, string>();
  return {
    m,
    getItem: k => (m.has(k) ? m.get(k)! : null),
    setItem: (k, v) => { m.set(k, String(v)); },
    removeItem: k => { m.delete(k); },
    get length() { return m.size; },
    key: i => [...m.keys()][i] ?? null,
  };
}
const DAY = 86_400_000;

test('failKind tells offline, network, timeout, server, session and client apart', () => {
  assert.equal(failKind(0, 'offline'), 'offline');
  assert.equal(failKind(0, 'timeout'), 'timeout');
  assert.equal(failKind(0, 'network'), 'network');
  assert.equal(failKind(0, 'aborted'), 'network');
  assert.equal(failKind(401, 'unauthorized'), 'session');
  assert.equal(failKind(408), 'timeout');
  assert.equal(failKind(504), 'timeout');
  assert.equal(failKind(500, 'internal'), 'server');
  assert.equal(failKind(502), 'server');
  assert.equal(failKind(503, 'unavailable'), 'server');
  assert.equal(failKind(400, 'bad_request'), 'client');
  assert.equal(failKind(403), 'client');
  assert.equal(failKind(404), 'client');
  assert.equal(failKind(429), 'client');
  // only the way to the server failing shows a saved copy; a 401 / 403 / 404 never does
  assert.deepEqual(['offline', 'network', 'timeout', 'server', 'session', 'client'].map(k => isTransient(k as never)), [true, true, true, true, false, false]);
});

test('only the essential GET endpoints are kept, exactly', () => {
  for (const p of ['/api/me', '/api/groups/7', '/api/card/token', '/api/me/platonus/data']) assert.ok(readCacheable(p), p);
  for (const p of ['/api/me/export', '/api/me/platonus/gradebook', '/api/me/platonus/certificates', '/api/me/platonus/data?x=1', '/api/groups/mine', '/api/groups/7/members', '/api/groups/x', '/api/card/check', '/api/me?x=1', '/api/content', '/api/auth/logout', '/api/groups/1234567890123'])
    assert.ok(!readCacheable(p), p);
});

test('the Platonus snapshot (grades) may be bigger than the other saved answers, still within a limit', () => {
  const ls = mem();
  const big = 'x'.repeat(300_000);
  writeCached(ls, '/api/me/platonus/data', 42, { big }, 1000);
  assert.equal(readCached<{ big: string }>(ls, '/api/me/platonus/data', 42, 2000)?.data.big.length, 300_000);
  writeCached(ls, '/api/card/token', 42, { big }, 1000);
  assert.equal(readCached(ls, '/api/card/token', 42, 2000), null);
  dropCached(ls, '/api/me/platonus/data'); // Platonus disconnected
  assert.equal(readCached(ls, '/api/me/platonus/data', 42, 2000), null);
  writeCached(ls, '/api/me/platonus/data', 42, { big: 'x'.repeat(700_000) }, 1000);
  assert.equal(readCached(ls, '/api/me/platonus/data', 42, 2000), null, 'too big: dropped, not a stale copy');
});

test('a saved answer comes back only for the same account, and not when too old', () => {
  const ls = mem();
  writeCached(ls, '/api/groups/7', 42, { group: { id: 7 } }, 1000);
  assert.deepEqual(readCached(ls, '/api/groups/7', 42, 2000), { data: { group: { id: 7 } }, at: 1000 });
  // another account on the device never sees it (and the foreign copy is dropped)
  assert.equal(readCached(ls, '/api/groups/7', 43, 2000), null);
  assert.equal(ls.m.size, 0);
  writeCached(ls, '/api/groups/7', 42, { ok: 1 }, 0);
  assert.equal(readCached(ls, '/api/groups/7', 42, READ_MAX_DAYS * DAY + 1), null);
  assert.equal(ls.m.size, 0);
  // not cacheable, bad ids: nothing is written
  writeCached(ls, '/api/me/export', 42, { all: 'data' }, 1);
  writeCached(ls, '/api/me', 0, { user: null }, 1);
  writeCached(ls, '/api/me', -1, { user: null }, 1);
  writeCached(ls, '/api/me', 1.5, { user: null }, 1);
  assert.equal(ls.m.size, 0);
});

test('a new account signing in drops the previous account\'s answers', () => {
  const ls = mem();
  writeCached(ls, '/api/me', 42, { user: { id: 42 } }, 1);
  writeCached(ls, '/api/groups/7', 42, { group: { id: 7 } }, 1);
  assert.equal(cachedOwner(ls), 42);
  writeCached(ls, '/api/me', 43, { user: { id: 43 } }, 2);
  assert.equal(cachedOwner(ls), 43);
  assert.deepEqual([...ls.m.keys()], [READ_PREFIX + '/api/me']);
  assert.equal(readCached(ls, '/api/groups/7', 42, 3), null);
});

test('savedAccount opens the app offline with the last signed-in account; clearReadCache forgets everything', () => {
  const ls = mem();
  assert.equal(savedAccount(ls, 1), null);
  ls.setItem('studenthub.v1', '{"keep":true}');
  writeCached(ls, '/api/me', 42, { user: { id: 42, name: 'Аружан' } }, 100);
  writeCached(ls, '/api/card/token', 42, { token: 't' }, 100);
  assert.deepEqual(savedAccount(ls, 200), { data: { user: { id: 42, name: 'Аружан' } }, at: 100 });
  clearReadCache(ls);
  assert.equal(savedAccount(ls, 200), null);
  assert.deepEqual([...ls.m.keys()], ['studenthub.v1']); // the device profile is not touched
});

test('unreadable, forged or huge entries are ignored', () => {
  const ls = mem();
  ls.setItem(READ_PREFIX + '/api/me', '{not json');
  assert.equal(readCached(ls, '/api/me', 42, 1), null);
  ls.setItem(READ_PREFIX + '/api/me', JSON.stringify({ v: 1, uid: '42', at: 1, data: {} }));
  assert.equal(readCached(ls, '/api/me', 42, 1), null);
  assert.equal(cachedOwner(ls), 0);
  ls.setItem(READ_PREFIX + '/api/me', JSON.stringify({ v: 2, uid: 42, at: 1, data: {} }));
  assert.equal(readCached(ls, '/api/me', 42, 1), null);
  ls.m.clear();
  writeCached(ls, '/api/groups/7', 42, { big: 'x'.repeat(300_000) }, 1);
  assert.equal(ls.m.size, 0);
  // a full or blocked storage never throws
  const full: KV = { ...mem(), setItem: () => { throw new Error('QuotaExceededError'); } };
  assert.doesNotThrow(() => writeCached(full, '/api/me', 42, { user: { id: 42 } }, 1));
  const blocked: KV = { getItem: () => { throw new Error('SecurityError'); }, setItem: () => { throw new Error('x'); }, removeItem: () => { throw new Error('x'); }, length: 1, key: () => { throw new Error('x'); } };
  assert.equal(readCached(blocked, '/api/me', 42, 1), null);
  assert.equal(cachedOwner(blocked), 0);
  assert.doesNotThrow(() => clearReadCache(blocked));
});

test('updatedLabel: «08:42» today, «12.11 08:42» another day, empty when unknown', () => {
  const at = new Date(2026, 10, 14, 8, 42).getTime();
  assert.equal(updatedLabel(at, new Date(2026, 10, 14, 21, 0).getTime()), '08:42');
  assert.equal(updatedLabel(at, new Date(2026, 10, 15, 0, 5).getTime()), '14.11 08:42');
  assert.equal(updatedLabel(0, at), '');
  assert.equal(updatedLabel(Number.NaN, at), '');
});
