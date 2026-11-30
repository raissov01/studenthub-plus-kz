import assert from 'node:assert/strict';
import { test } from 'node:test';
import { readerData } from '@/features/reader/sync';
import { deviceKV } from '@/features/reader/storage';
import type { Mark } from '@/features/reader/types';
import { getDeviceSession, loadMe, signOut, unlinkGoogle } from './account';
import { pullHomework } from './homeworkstore';
import { getState, resetState, update } from './store';
import { syncTaskReminders } from './taskremind';

const mark = (id: string): Mark => ({ id, page: 1, kind: 'note', color: null, data: { x: 0, y: 0, text: id }, rev: 1 });
const assignment = { id: 9, code: 'SYNTHETIC', title: 'Shared synthetic task', groupName: 'Test', note: '', subject: '', dueAt: '2099-10-05T10:00:00Z', attemptsUsed: 0 };

class StorageFixture {
  [key: string]: unknown;
  get length() { return Object.keys(this).length; }
  key(i: number) { return Object.keys(this)[i] ?? null; }
  getItem(k: string) { return typeof this[k] === 'string' ? this[k] as string : null; }
  setItem(k: string, v: string) { this[k] = String(v); }
  removeItem(k: string) { delete this[k]; }
}

function deferred() {
  let resolve!: () => void;
  const promise = new Promise<void>(done => { resolve = done; });
  return { promise, resolve };
}

test('shared browser isolates guest, legacy and account data, including retired syncs and erase', async t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const ls = new StorageFixture();
  Object.defineProperty(globalThis, 'window', { configurable: true, value: { localStorage: ls, location: { origin: 'https://siva.example' } } });
  t.after(() => { Reflect.deleteProperty(globalThis, 'window'); });
  let user = 0, offline = false;
  let heldPath = '';
  const started = deferred(), complete = deferred();
  const readerStarted = deferred(), readerComplete = deferred();
  let holdReader = false;
  const calls: { uid: number; path: string; body: string }[] = [];
  t.mock.method(globalThis, 'fetch', async (url: string, init: RequestInit) => {
    if (offline) throw new Error('synthetic offline');
    if (url === '/api/me') return Response.json({ user: user ? { id: user } : null, needsConsent: false });
    if (url === '/api/auth/logout') return Response.json({});
    const uid = Number(new Headers(init.headers).get('X-Siva-Account'));
    assert.equal(uid, user);
    calls.push({ uid, path: url, body: String(init.body ?? '') });
    if (url === '/api/me/google') {
      assert.equal(init.method, 'DELETE');
      user = 0;
      return Response.json({ user: { id: uid }, signedOut: true });
    }
    if (url === heldPath) { started.resolve(); await complete.promise; }
    if (url === '/api/reader/books/148' && holdReader) {
      readerStarted.resolve();
      await readerComplete.promise;
      return Response.json({ items: [mark('late-first-account')] });
    }
    if (url.endsWith('homework/mine')) return Response.json({ assigned: [assignment], created: [] });
    return Response.json({ items: [] });
  });
  const login = async (uid: number) => {
    user = uid;
    await loadMe(true);
    return getDeviceSession();
  };
  // Before this release, open and completed homework shared storage with manual deadlines.
  ls.setItem('studenthub.v1', JSON.stringify({ deadlines: [
    { id: 'qhw-9', title: 'Unowned old task', date: '', done: 100 },
    { id: 'manual', title: 'Device task', date: '' },
  ] }));
  const db = await deviceKV();
  await db.set('m:148', [mark('legacy-note')]);
  await db.set('q:148', [{ op: 'up', mark: mark('legacy-note') }]);
  const guest = readerData(await login(0));
  assert.deepEqual((await guest.pull('148', 'kk')).marks, []);
  await guest.putMark('148', mark('guest-note'));
  assert.deepEqual(getState().deadlines.map(d => d.id), ['manual']);

  const a = await login(31);
  const aReader = readerData(a);
  assert.deepEqual((await aReader.pull('148', 'kk')).marks, []);
  offline = true;
  await aReader.putMark('148', mark('first-note'));
  await aReader.saveProgress('148', { page: 12, zoom: 1, mode: 'page', at: 100 }, 'kk');
  assert.deepEqual((await aReader.pull('148', 'kk')).marks, [mark('first-note')]);
  offline = false;
  await pullHomework(a);
  update(s => { Object.assign(s.deadlines.find(d => d.id === 'qhw-9')!, { done: 101, status: 'submitted', note: 'first student', remind: false }); });
  assert.deepEqual(JSON.parse(ls.getItem('studenthub.v1')!).deadlines.map((d: { id: string }) => d.id), ['manual']);
  heldPath = '/api/quiz/homework/mine';
  const late = pullHomework(a);
  holdReader = true;
  const lateReader = aReader.pull('148', 'kk');
  await Promise.all([started.promise, readerStarted.promise]);
  assert.equal(await unlinkGoogle('kk'), true);
  assert.equal(getDeviceSession().uid, 0);
  assert.deepEqual(getState().deadlines.map(d => d.id), ['manual']);

  const b = await login(42);
  holdReader = false;
  readerComplete.resolve();
  complete.resolve();
  t.mock.timers.tick(4500);
  assert.deepEqual((await lateReader).marks, []);
  assert.equal(calls.some(c => c.path.endsWith('/progress')), false);
  await assert.rejects(late, { code: 'account_changed' });
  assert.deepEqual(getState().deadlines.map(d => d.id), ['manual']);
  const bReader = readerData(b);
  assert.deepEqual((await bReader.pull('148', 'kk')).marks, []);
  assert.deepEqual(await bReader.allRecent('kk'), []);
  await bReader.putMark('148', mark('second-note'));
  await bReader.pull('148', 'kk');
  await pullHomework(b);
  const fresh = getState().deadlines.find(d => d.id === 'qhw-9');
  assert.deepEqual([fresh?.status, fresh?.done, fresh?.note, fresh?.remind], ['todo', 0, 'Test', true]);
  await syncTaskReminders(b, getState().deadlines);
  const bCalls = calls.filter(c => c.uid === 42);
  assert.ok(bCalls.some(c => c.body.includes('second-note')));
  assert.ok(bCalls.some(c => c.path.includes('task-reminders/qhw-9')));
  assert.ok(bCalls.every(c => !/guest-note|first-note|legacy-note/.test(c.body)));
  assert.deepEqual((await aReader.pull('148', 'kk')).marks, []);

  const again = await login(31);
  const restored = readerData(again);
  await aReader.putMark('148', mark('retired-before-reauth'));
  assert.deepEqual((await restored.pull('148', 'kk')).marks, [mark('first-note')]);
  assert.equal((await restored.allRecent('kk'))[0]?.page, 12);
  const own = getState().deadlines.find(d => d.id === 'qhw-9');
  assert.deepEqual([own?.status, own?.note, own?.remind], ['submitted', 'first student', false]);
  assert.ok(calls.some(c => c.uid === 31 && c.body.includes('first-note')));
  assert.ok(calls.every(c => !/guest-note|legacy-note/.test(c.body)));
  await signOut(false, 'kk');
  assert.deepEqual((await readerData(getDeviceSession()).pull('148', 'kk')).marks, [mark('guest-note')]);

  await resetState();
  await restored.putMark('148', mark('retired-note'));
  assert.deepEqual(await db.keys(''), []);
  assert.equal(Object.keys(ls).some(k => k.startsWith('studenthub.homework.') || k.startsWith('studenthub.taskrem.')), false);
});
