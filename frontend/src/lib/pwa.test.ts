import { createRequire } from 'node:module';
import { test, type TestContext } from 'node:test';
import assert from 'node:assert/strict';
import { isOlderThanController } from './pwa';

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

class WorkerFixture extends EventTarget {
  readonly scriptURL = 'http://localhost/sw.js?v=fixture&t=0';
  state: ServiceWorkerState = 'installing';
  messages: unknown[] = [];
  postMessage(message: unknown) { this.messages.push(message); }
}

const loadModule = createRequire(import.meta.url);
async function setup(t: TestContext) {
  t.mock.timers.enable({ apis: ['setTimeout', 'setInterval'] });
  const registration = Object.assign(new EventTarget(), {
    waiting: null as WorkerFixture | null,
    installing: null as WorkerFixture | null,
    async update(): Promise<void> {},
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
  // A test represents a fresh document, with its own client-side update state.
  const path = loadModule.resolve('./pwa');
  delete loadModule.cache[path];
  const pwa = loadModule(path) as typeof import('./pwa');
  pwa.registerServiceWorker();
  await Promise.resolve();

  const control = (worker: WorkerFixture) => {
    worker.state = 'activated';
    container.controller = worker;
    container.dispatchEvent(new Event('controllerchange'));
  };
  const finishInstall = (worker: WorkerFixture) => {
    registration.installing = null;
    registration.waiting = worker;
    worker.state = 'installed';
    worker.dispatchEvent(new Event('statechange'));
  };
  control(new WorkerFixture());
  return { pwa, registration, doc, reload, control, finishInstall };
}

test('a waiting update respects editing and active work even after activation was requested', async t => {
  const { pwa, registration, doc, reload, control, finishInstall } = await setup(t);
  const { acceptUpdate, deferPwaReload } = pwa;
  assert.equal(reload.mock.callCount(), 0, 'the first worker claim keeps the document');

  doc.activeElement = { tagName: 'TEXTAREA' };
  const next = new WorkerFixture();
  registration.installing = next;
  registration.dispatchEvent(new Event('updatefound'));
  finishInstall(next);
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
  releaseSecond();
  t.mock.timers.tick(1);
  acceptUpdate();
  assert.deepEqual(next.messages, [{ type: 'SKIP_WAITING' }], 'activation is requested once');

  const releaseLatest = deferPwaReload();
  registration.waiting = null;
  control(next);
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

test('leaving a protected screen observes an installation with a missed updatefound event', async t => {
  const { pwa, registration, finishInstall } = await setup(t);
  const release = pwa.deferPwaReload();
  const next = new WorkerFixture();
  registration.installing = next;
  release();
  t.mock.timers.tick(1);
  assert.deepEqual(next.messages, []);
  finishInstall(next);
  assert.deepEqual(next.messages, [{ type: 'SKIP_WAITING' }]);
});

test('a rediscovered waiting worker can be superseded by an unobserved update', async t => {
  const { pwa, registration, finishInstall } = await setup(t);
  const release = pwa.deferPwaReload();
  const first = new WorkerFixture();
  finishInstall(first);
  release();
  t.mock.timers.tick(1);
  assert.deepEqual(first.messages, [{ type: 'SKIP_WAITING' }]);

  const releaseAgain = pwa.deferPwaReload();
  registration.waiting = null;
  first.state = 'redundant';
  first.dispatchEvent(new Event('statechange'));
  const next = new WorkerFixture();
  finishInstall(next);
  assert.deepEqual(next.messages, []);
  releaseAgain();
  t.mock.timers.tick(1);
  assert.deepEqual(next.messages, [{ type: 'SKIP_WAITING' }]);
});

test('a replacement controller in the release window waits through a new deferral', async t => {
  const { pwa, control, reload } = await setup(t);
  const release = pwa.deferPwaReload();
  release();
  control(new WorkerFixture());
  assert.equal(reload.mock.callCount(), 0);

  const releaseAgain = pwa.deferPwaReload();
  t.mock.timers.tick(1);
  assert.equal(reload.mock.callCount(), 0);
  releaseAgain();
  t.mock.timers.tick(1);
  assert.equal(reload.mock.callCount(), 1);
});

test('an observed worker activated by another tab still waits for a focused editor', async t => {
  const { registration, doc, control, reload, finishInstall } = await setup(t);
  doc.activeElement = { tagName: 'TEXTAREA' };
  const next = new WorkerFixture();
  finishInstall(next);
  registration.dispatchEvent(new Event('updatefound'));
  assert.deepEqual(next.messages, []);

  registration.waiting = null;
  next.state = 'activating';
  next.dispatchEvent(new Event('statechange'));
  control(next);
  assert.equal(reload.mock.callCount(), 0);
  doc.activeElement = null;
  doc.dispatchEvent(new Event('focusout'));
  t.mock.timers.tick(300);
  assert.equal(reload.mock.callCount(), 1);
});
