import { test } from 'node:test';
import assert from 'node:assert/strict';
import { acceptUpdate, deferPwaReload, isOlderThanController, registerServiceWorker } from './pwa';

test('a stale page (older build than the running worker) does not register its worker', () => {
  assert.equal(isOlderThanController('100', 'https://x.test/sw.js?v=new&t=200'), true);
});
test('a newer or the same build registers', () => {
  assert.equal(isOlderThanController('300', 'https://x.test/sw.js?v=new&t=200'), false);
  assert.equal(isOlderThanController('200', 'https://x.test/sw.js?v=new&t=200'), false);
});
test('no worker yet, or a worker from before build times existed, never blocks', () => {
  assert.equal(isOlderThanController('100', undefined), false);
  assert.equal(isOlderThanController('100', 'https://x.test/sw.js?v=old'), false);
  assert.equal(isOlderThanController('0', 'https://x.test/sw.js?v=new&t=200'), false);
});

test('a waiting update respects editing and active work even after activation was requested', async t => {
  t.mock.timers.enable({ apis: ['setTimeout', 'setInterval'] });
  class WorkerFixture extends EventTarget {
    readonly scriptURL = 'http://localhost/sw.js?v=fixture&t=0';
    state = 'installing';
    messages: unknown[] = [];
    postMessage(message: unknown) { this.messages.push(message); }
  }
  const next = new WorkerFixture();
  const registration = Object.assign(new EventTarget(), {
    waiting: null as WorkerFixture | null,
    installing: next,
  });
  const container = Object.assign(new EventTarget(), {
    controller: null as WorkerFixture | null,
    register: async () => registration,
    getRegistration: async () => registration,
  });
  const doc = Object.assign(new EventTarget(), {
    activeElement: null as { tagName: string } | null,
    visibilityState: 'visible',
  });
  const reload = t.mock.fn();
  for (const [name, value] of Object.entries({
    document: doc,
    navigator: { onLine: true, serviceWorker: container },
    window: { location: { protocol: 'http:', hostname: 'localhost', origin: 'http://localhost', reload } },
  })) {
    const previous = Object.getOwnPropertyDescriptor(globalThis, name);
    Object.defineProperty(globalThis, name, { value, configurable: true });
    t.after(() => {
      if (previous) Object.defineProperty(globalThis, name, previous);
      else Reflect.deleteProperty(globalThis, name);
    });
  }
  const previousEnv = process.env.NODE_ENV;
  Reflect.set(process.env, 'NODE_ENV', 'production');
  t.after(() => {
    if (previousEnv === undefined) Reflect.deleteProperty(process.env, 'NODE_ENV');
    else Reflect.set(process.env, 'NODE_ENV', previousEnv);
  });
  registerServiceWorker();
  await Promise.resolve();

  container.controller = new WorkerFixture();
  container.dispatchEvent(new Event('controllerchange'));
  assert.equal(reload.mock.callCount(), 0, 'the first worker claim keeps the document');

  doc.activeElement = { tagName: 'TEXTAREA' };
  registration.dispatchEvent(new Event('updatefound'));
  next.state = 'installed';
  next.dispatchEvent(new Event('statechange'));
  assert.deepEqual(next.messages, [], 'the ordinary editor guard defers activation');

  const releaseFirst = deferPwaReload();
  const releaseSecond = deferPwaReload();
  doc.visibilityState = 'hidden';
  doc.dispatchEvent(new Event('visibilitychange'));
  assert.deepEqual(next.messages, [], 'hiding the tab preserves active work');
  doc.visibilityState = 'visible';
  doc.activeElement = null;
  doc.dispatchEvent(new Event('focusout'));
  t.mock.timers.tick(300);
  releaseFirst();
  acceptUpdate();
  assert.deepEqual(next.messages, [], 'one active deferral is enough to keep the update waiting');
  next.state = 'redundant';
  next.dispatchEvent(new Event('statechange'));
  const replacement = new WorkerFixture();
  replacement.state = 'installed';
  registration.waiting = replacement;
  releaseSecond();
  t.mock.timers.tick(1);
  await Promise.resolve();
  acceptUpdate();
  assert.deepEqual(replacement.messages, [{ type: 'SKIP_WAITING' }], 'the current waiting worker is found and requested once');

  const releaseLatest = deferPwaReload();
  replacement.state = 'activated';
  container.controller = replacement;
  container.dispatchEvent(new Event('controllerchange'));
  assert.equal(reload.mock.callCount(), 0, 'a screen can become protected while activation is in flight');

  doc.activeElement = { tagName: 'INPUT' };
  releaseLatest();
  t.mock.timers.tick(1);
  assert.equal(reload.mock.callCount(), 0, 'the editor guard still applies after the protected screen exits');
  doc.activeElement = null;
  doc.dispatchEvent(new Event('focusout'));
  t.mock.timers.tick(300);
  assert.equal(reload.mock.callCount(), 1);
});
