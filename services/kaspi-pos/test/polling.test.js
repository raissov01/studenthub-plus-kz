import assert from 'node:assert/strict';
import crypto from 'node:crypto';
import { once } from 'node:events';
import fs from 'node:fs';
import http from 'node:http';
import https from 'node:https';
import os from 'node:os';
import path from 'node:path';
import { after, before, beforeEach, it, mock } from 'node:test';

const dataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'kaspi-webhook-test-'));
const trackedFile = path.join(dataDir, 'tracked-payments.json');
const legacyFile = path.join(dataDir, 'webhook-retries.json');
const hooksFile = path.join(dataDir, 'webhooks.json');
const archiveDir = path.join(dataDir, 'webhook-deadletters');
const secret = 'fixture-secret';
const sivaPath = '/api/cafe/kaspi/webhook';
const providerStatuses = new Map();
const providerCreations = new Map();
const providerRequests = [];
const deliveries = [];
let baseUrl, server, session, now, reply;
let importCount = 0;

const json = (res, status, body) => {
  res.writeHead(status, { 'Content-Type': 'application/json' });
  res.end(JSON.stringify(body));
};

before(async () => {
  server = http.createServer(async (req, res) => {
    const url = new URL(req.url, 'http://localhost');
    if (req.method === 'GET' && ['/v02/kaspi-qr/status', '/v02/remote/details'].includes(url.pathname)) {
      const id = url.searchParams.get('qrOperationId') ?? url.searchParams.get('operationId');
      providerRequests.push({ id, profile: req.headers['x-pi'] });
      const status = providerStatuses.get(id);
      if (typeof status === 'string') {
        res.writeHead(200, { 'Content-Type': 'application/json' });
        res.end(status);
      } else {
        const pending = url.pathname === '/v02/remote/details' ? 'RemotePaymentCreated' : 'Wait';
        json(res, 200, { Data: status ?? { Status: pending } });
      }
      return;
    }
    if (req.method === 'POST' && providerCreations.has(url.pathname)) {
      req.resume();
      res.writeHead(200, { 'Content-Type': 'application/json' });
      res.end(providerCreations.get(url.pathname));
      return;
    }
    const chunks = [];
    for await (const chunk of req) chunks.push(chunk);
    const body = Buffer.concat(chunks).toString();
    deliveries.push({ route: url.pathname, body, signature: req.headers['x-webhook-signature'] });
    reply(res, url);
  });
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  const port = server.address().port;
  baseUrl = `http://127.0.0.1:${port}`;
  mock.method(https, 'request', (options, callback) => {
    assert.equal(options.hostname, 'qrpay.kaspi.kz');
    return http.request({ ...options, hostname: '127.0.0.1', protocol: 'http:', port }, callback);
  });
  mock.method(Date, 'now', () => now);
  process.env.DATA_DIR = dataDir;
  process.env.TOKEN_SECRET_KEY = 'ab'.repeat(32);
  process.env.WEBHOOKS_FILE = hooksFile;
  process.env.WEBHOOK_URL = baseUrl + sivaPath;
  process.env.WEBHOOK_SECRET = secret;
  process.env.WEBHOOK_EVENTS = '';
  const { encryptSecret } = await import('../src/crypto.js');
  session = {
    tokenSN: 'fixture-token',
    vtokenSecret: encryptSecret(Buffer.from('fixture-vtoken')),
    profileId: 'merchant-a',
  };
});

after(async () => {
  mock.restoreAll();
  await new Promise((resolve) => server.close(resolve));
  fs.rmSync(dataDir, { recursive: true, force: true });
});

beforeEach(() => {
  for (const file of [trackedFile, legacyFile, hooksFile]) fs.rmSync(file, { force: true });
  fs.rmSync(archiveDir, { recursive: true, force: true });
  providerStatuses.clear();
  providerCreations.clear();
  providerRequests.length = 0;
  deliveries.length = 0;
  now = Date.parse('2026-12-01T00:00:00Z');
  reply = (res) => json(res, 200, { ok: true, outcome: 'paid' });
});

const freshPoller = () => import(`../src/polling.js?test=${importCount++}`);

const restartPoller = async () => {
  const poller = await freshPoller();
  poller.startPolling();
  poller.stopPolling();
  return poller;
};

const persisted = () => JSON.parse(fs.readFileSync(trackedFile, 'utf8'));
const payloads = () => deliveries.map((delivery) => JSON.parse(delivery.body));
const settle = (id, amount = 500) => providerStatuses.set(id, { Status: 'Processed', Amount: amount });

it('retries a rejected delivery and retires it only after SIVA confirms receipt', async () => {
  const poller = await freshPoller();
  poller.trackPayment('100', 'qr', session);
  settle('100');
  reply = (res) => json(res, 503, { ok: true, outcome: 'paid' });
  await poller.pollOnce();
  assert.equal(persisted()['100'].deliveries[0].attempts, 1);

  now += 4999;
  await poller.pollOnce();
  assert.equal(deliveries.length, 1);
  now++;
  reply = (res) => json(res, 200, { ok: true, outcome: 'duplicate', previousOutcome: 'paid' });
  await poller.pollOnce();
  assert.deepEqual(persisted(), {});
  assert.equal(deliveries.length, 2);
  assert.deepEqual(deliveries[0], deliveries[1]);
  assert.equal(
    deliveries[0].signature,
    'sha256=' + crypto.createHmac('sha256', secret).update(deliveries[0].body).digest('hex'),
  );
  assert.deepEqual(providerRequests, [{ id: '100', profile: 'merchant-a' }]);
});

it('joins an in-flight delivery after the stored retry time and a stop/start', async (t) => {
  const poller = await restartPoller();
  t.after(() => poller.stopPolling());
  poller.trackPayment('109', 'qr', session);
  settle('109');
  let receive, release;
  const received = new Promise((resolve) => {
    receive = resolve;
  });
  reply = (res) => {
    release = () => json(res, 200, { ok: true, outcome: 'paid' });
    receive();
  };
  const originalCycle = poller.pollOnce();
  await received;
  now += 6000;
  poller.startPolling();
  poller.stopPolling();
  poller.startPolling();
  const overlappingCycle = poller.pollOnce();
  release();
  await originalCycle;
  assert.equal(overlappingCycle, originalCycle);
  assert.equal(deliveries.length, 1);
  assert.deepEqual(persisted(), {});
});

it('restores a committed terminal notification when the process stopped before sending it', async (t) => {
  const poller = await freshPoller();
  poller.trackPayment('101', 'qr', session, { amount: 900 });
  settle('101', 950);
  const rename = fs.renameSync;
  let writes = 0;
  const fault = t.mock.method(fs, 'renameSync', (src, dst) => {
    if (++writes === 2) throw new Error('fixture interrupted before sending');
    rename(src, dst);
  });
  await assert.rejects(poller.pollOnce(), /fixture interrupted/);
  fault.mock.restore();
  const queued = persisted()['101'].deliveries[0];
  assert.equal(queued.attempts, 0);
  assert.equal(deliveries.length, 0);

  await (await restartPoller()).pollOnce();
  assert.equal(deliveries.length, 1);
  assert.equal(deliveries[0].body, queued.body);
  assert.equal(payloads()[0].amount, 950);
  assert.deepEqual(persisted(), {});
  assert.equal(providerRequests.length, 1);
});

it('delivers each operation once despite duplicate tracking and subscription setup', async () => {
  fs.writeFileSync(
    hooksFile,
    JSON.stringify([{ url: baseUrl + sivaPath, secret: 'duplicate-subscription', events: ['payment.success'] }]),
  );
  const poller = await freshPoller();
  poller.trackPayment('102', 'qr', session, { orderNumber: 'same-order' });
  poller.trackPayment('102', 'qr', { ...session, profileId: 'different-profile' });
  poller.trackPayment('103', 'qr', session, { orderNumber: 'same-order' });
  settle('102');
  settle('103');
  await poller.pollOnce();
  assert.deepEqual(
    payloads().map(({ paymentId, orderNumber }) => [paymentId, orderNumber]),
    [
      ['102', 'same-order'],
      ['103', 'same-order'],
    ],
  );
  assert.deepEqual(providerRequests, [
    { id: '102', profile: 'merchant-a' },
    { id: '103', profile: 'merchant-a' },
  ]);
  assert.deepEqual(persisted(), {});
});

it('continues checking an expired QR with its original merchant after a replacement', async () => {
  const poller = await freshPoller();
  poller.trackPayment('104', 'qr', session, { expireDate: new Date(now - 1000).toISOString() });
  await poller.pollOnce();
  assert.equal(payloads()[0].event, 'payment.expired');
  // worked out from the sidecar's clock while Kaspi still said «Wait»: marked, so the receiver re-checks it
  assert.equal(payloads()[0].status, 'Expired');
  assert.equal(payloads()[0].synthetic, true);
  assert.ok(persisted()['104'].reconcileUntil > now);

  const restored = await restartPoller();
  restored.trackPayment('105', 'qr', { ...session, profileId: 'merchant-b' });
  settle('105');
  await restored.pollOnce();
  settle('104');
  await restored.pollOnce();
  assert.deepEqual(
    payloads().map(({ event, paymentId }) => [event, paymentId]),
    [
      ['payment.expired', '104'],
      ['payment.success', '105'],
      ['payment.success', '104'],
    ],
  );
  assert.deepEqual(providerRequests, [
    { id: '104', profile: 'merchant-a' },
    { id: '104', profile: 'merchant-a' },
    { id: '105', profile: 'merchant-b' },
    { id: '104', profile: 'merchant-a' },
  ]);
  assert.deepEqual(persisted(), {});
});

it('bounds reconciliation polling for a QR that remains expired', async () => {
  const poller = await freshPoller();
  poller.trackPayment('106', 'qr', session);
  providerStatuses.set('106', { Status: 'QrTokenDiscarded' });
  await poller.pollOnce();
  assert.equal(payloads()[0].status, 'QrTokenDiscarded');
  // read from Kaspi itself: not synthetic
  assert.equal(payloads()[0].event, 'payment.expired');
  assert.equal(payloads()[0].synthetic, false);
  now = persisted()['106'].reconcileUntil;
  await poller.pollOnce();
  assert.equal(providerRequests.length, 2);
  assert.equal(deliveries.length, 1);
  assert.deepEqual(persisted(), {});
});

it('rejects redirects and invalid receipts, then retains one exhausted delivery across restart', async () => {
  let poller = await freshPoller();
  poller.trackPayment('107', 'qr', session);
  settle('107');
  reply = (res) => {
    res.writeHead(307, { Location: baseUrl + '/would-accept' });
    res.end();
  };
  await poller.pollOnce();
  assert.deepEqual(
    deliveries.map((delivery) => delivery.route),
    [sivaPath],
  );

  now += 5000;
  poller = await restartPoller();
  reply = (res) => {
    res.writeHead(200, { 'Content-Type': 'text/html' });
    res.end('<html>ok</html>');
  };
  await poller.pollOnce();
  assert.equal(persisted()['107'].deliveries[0].executeAfter, now + 30000);
  now += 29999;
  await poller.pollOnce();
  assert.equal(deliveries.length, 2);
  now++;
  reply = (res) => json(res, 200, { ok: true });
  await poller.pollOnce();
  assert.deepEqual(persisted(), {});
  const [archive] = fs.readdirSync(archiveDir);
  const record = JSON.parse(fs.readFileSync(path.join(archiveDir, archive), 'utf8'));
  assert.equal(record.attempts, 3);
  assert.equal(record.profileId, 'merchant-a');
  assert.equal(record.body, deliveries[0].body);
  now += 60_000;
  reply = (res) => json(res, 200, { ok: true, outcome: 'paid' });
  await (await restartPoller()).pollOnce();
  assert.equal(deliveries.length, 3);
  assert.deepEqual(fs.readdirSync(archiveDir), [archive]);
  assert.deepEqual(persisted(), {});
});

it('prunes archived deliveries to the configured age, count and byte bounds', async () => {
  const { pruneWebhookArchive } = await import('../src/webhookArchive.js');
  fs.mkdirSync(archiveDir);
  const createFixture = (id, age, bytes = 1) => {
    const file = path.join(archiveDir, id.toString(16).padStart(64, '0') + '.json');
    fs.writeFileSync(file, 'x');
    fs.truncateSync(file, bytes);
    fs.utimesSync(file, (now - age) / 1000, (now - age) / 1000);
    return file;
  };
  const expired = createFixture(1, 15 * 24 * 60 * 60_000);
  const oversized = createFixture(2, 3000, 9 * 1024 * 1024);
  const oldest = createFixture(3, 2000);
  for (let i = 4; i <= 131; i++) createFixture(i, 1000);
  assert.equal(pruneWebhookArchive(), 128);
  for (const file of [expired, oversized, oldest]) assert.equal(fs.existsSync(file), false);
  assert.equal(fs.readdirSync(archiveDir).length, 128);
});

it('marks a still-pending operation as unresolved after the tracking age limit', async () => {
  const poller = await freshPoller();
  poller.trackPayment('110', 'qr', session);
  now += 24 * 60 * 60_000;
  await poller.pollOnce();
  assert.equal(payloads()[0].event, 'payment.lost');
  assert.deepEqual(persisted(), {});
});

it('reserves bounded tracking capacity across parallel payment creation', async () => {
  const poller = await freshPoller();
  const reservations = [];
  for (let i = 1; i <= 128; i++) {
    const release = poller.reservePaymentTracking();
    assert.equal(typeof release, 'function');
    reservations.push(release);
  }
  assert.equal(poller.reservePaymentTracking(), null);
  reservations.pop()();
  const release = poller.reservePaymentTracking();
  assert.equal(typeof release, 'function');
  release();
  for (const done of reservations) done();
});

it('rejects legacy unknown and ambiguous duplicate receipts until SIVA confirms the outcome', async () => {
  const poller = await freshPoller();
  poller.trackPayment('111', 'qr', session);
  settle('111');
  reply = (res) => json(res, 200, { ok: true, outcome: 'unknown_operation' });
  await poller.pollOnce();
  assert.equal(persisted()['111'].deliveries[0].attempts, 1);
  now += 5000;
  reply = (res) => json(res, 200, { ok: true, outcome: 'duplicate' });
  await poller.pollOnce();
  assert.equal(persisted()['111'].deliveries[0].attempts, 2);
  now += 30_000;
  reply = (res) => json(res, 200, { ok: true, outcome: 'duplicate', previousOutcome: 'paid' });
  await poller.pollOnce();
  assert.deepEqual(persisted(), {});
});

it("resumes legacy retries and accepts a generic subscriber's empty 204", async () => {
  const payload = { paymentId: '108', type: 'qr', event: 'payment.success', status: 'Processed' };
  const hook = { url: baseUrl + '/generic-hook', secret };
  fs.writeFileSync(legacyFile, JSON.stringify([{ hook, payload, attempt: 2, executeAfter: now + 1000 }]));
  const poller = await restartPoller();
  assert.equal(fs.existsSync(legacyFile), false);
  assert.equal(persisted()['108'].deliveries[0].attempts, 1);
  reply = (res) => {
    res.writeHead(204);
    res.end();
  };
  await poller.pollOnce();
  assert.equal(deliveries.length, 0);
  now += 1000;
  await poller.pollOnce();
  assert.deepEqual(payloads(), [payload]);
  assert.deepEqual(persisted(), {});
});

it('validates operation IDs and saves tracking before returning a payable QR or invoice', async (t) => {
  const { createApp } = await import('../server.js');
  const app = createApp({ apiKey: 'test-sidecar-key' }).listen(0, '127.0.0.1');
  t.after(() => new Promise((resolve) => app.close(resolve)));
  await once(app, 'listening');
  const entrypoint = `http://127.0.0.1:${app.address().port}`;
  const hasRawSource = JSON.parse('1', (_key, _value, context) => context?.source) === '1';
  const create = (route) =>
    fetch(`${entrypoint}/api/${route}/create`, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        'X-Internal-Api-Key': 'test-sidecar-key',
        'X-Token-SN': session.tokenSN,
        'X-Vtoken-Secret': session.vtokenSecret,
        'X-Profile-Id': session.profileId,
      },
      body: JSON.stringify({ amount: 500, phoneNumber: '77000000000' }),
    });
  for (const [route, providerRoute, op] of [
    ['qr', '/v01/qr-token/create', '9007199254740993'],
    ['invoice', '/v01/remote/create', '9007199254740995'],
  ]) {
    providerCreations.set(
      providerRoute,
      `{"StatusCode":0,"Data":{"QrOperationId":${op},"QrToken":"https://qr.kaspi.kz/fixture"}}`,
    );
    const response = await create(route);
    if (hasRawSource) {
      assert.equal(response.status, 200);
      assert.equal((await response.json()).Data.QrOperationId, op);
      assert.equal(persisted()[op].paymentId, op);
    } else {
      assert.equal(response.status, 500);
      assert.match((await response.json()).error, /could not be preserved/);
      assert.equal(fs.existsSync(trackedFile) && Object.hasOwn(persisted(), op), false);
    }

    for (const rawId of ['', 'null', '0', '-4', '3.5', '"0"', '"-9"', '"with spaces"', 'true', '{}']) {
      const property = rawId ? `"QrOperationId":${rawId},` : '';
      providerCreations.set(
        providerRoute,
        `{"StatusCode":0,"Data":{${property}"QrToken":"https://qr.kaspi.kz/fixture"}}`,
      );
      const before = fs.existsSync(trackedFile) ? persisted() : null;
      const invalid = await create(route);
      assert.equal(invalid.status, 500, `${route}, ID ${rawId || 'missing'}`);
      assert.equal((await invalid.json()).Data, undefined);
      assert.deepEqual(fs.existsSync(trackedFile) ? persisted() : null, before);
    }

    const businessError = { StatusCode: -101001, Message: 'fixture session ended' };
    providerCreations.set(providerRoute, JSON.stringify(businessError));
    const error = await create(route);
    assert.equal(error.status, 200);
    assert.deepEqual(await error.json(), businessError);

    const opaqueId = `opaque_${route}-1`;
    providerCreations.set(providerRoute, JSON.stringify({ StatusCode: 0, Data: { QrOperationId: opaqueId } }));
    const valid = await create(route);
    assert.equal(valid.status, 200);
    assert.equal((await valid.json()).Data.QrOperationId, opaqueId);
    assert.equal(persisted()[opaqueId].paymentId, opaqueId);
  }

  const unsavedOperation = 'fixture-unsaved';
  providerCreations.set('/v01/qr-token/create', JSON.stringify({ Data: { QrOperationId: unsavedOperation } }));
  const rename = fs.renameSync;
  const fault = t.mock.method(fs, 'renameSync', (src, dst) => {
    if (dst === trackedFile) throw new Error('fixture state write failed');
    rename(src, dst);
  });
  const unsaved = await create('qr');
  assert.equal(unsaved.status, 500);
  assert.equal((await unsaved.json()).Data, undefined);
  assert.equal(Object.hasOwn(persisted(), unsavedOperation), false);
  fault.mock.restore();
  const active = await import('../src/polling.js');
  await active.pollOnce();
  assert.equal(persisted()[unsavedOperation].paymentId, unsavedOperation);

  if (hasRawSource) {
    const op = '9007199254740993';
    providerStatuses.set(op, `{"Data":{"Status":"Processed","Amount":500,"QrOperationId":${op}}}`);
    await (await restartPoller()).pollOnce();
    const [payload] = payloads();
    assert.equal(payload.paymentId, op);
    assert.equal(payload.data.QrOperationId, op);
  }
});

// ─── Student Hub patch (audit 2026-12-04 M5): unknown or unreadable is never «failed» ───

it('keeps polling a status it does not know and never reports it as failed', async () => {
  const poller = await freshPoller();
  poller.trackPayment('120', 'qr', session, { expireDate: new Date(now + 60_000).toISOString() });
  providerStatuses.set('120', { Status: 'SomethingKaspiAdded' });
  await poller.pollOnce();
  await poller.pollOnce();
  assert.equal(deliveries.length, 0);
  assert.equal(persisted()['120'].status, 'SomethingKaspiAdded');
  assert.ok(!persisted()['120'].pollComplete);

  // the customer had in fact paid: the next readable answer still settles the payment
  settle('120');
  await poller.pollOnce();
  assert.deepEqual(
    payloads().map(({ event, paymentId }) => [event, paymentId]),
    [['payment.success', '120']],
  );
  assert.deepEqual(persisted(), {});
});

it('hands an unknown status over as unresolved once the QR is past its reconciliation window', async () => {
  const poller = await freshPoller();
  poller.trackPayment('121', 'qr', session, { expireDate: new Date(now + 60_000).toISOString() });
  providerStatuses.set('121', { Status: 'SomethingKaspiAdded' });
  await poller.pollOnce();
  now += 60_000; // the QR's own lifetime ends: no expiry is invented for an unknown status
  await poller.pollOnce();
  assert.equal(deliveries.length, 0);
  now += 10 * 60_000;
  await poller.pollOnce();
  assert.deepEqual(
    payloads().map(({ event, status }) => [event, status]),
    [['payment.lost', 'UnknownStatus']],
  );
  assert.match(payloads()[0].statusDesc, /SomethingKaspiAdded/);
  assert.deepEqual(persisted(), {});
});

it('does not invent an expiry while Kaspi cannot be read', async () => {
  const poller = await freshPoller();
  poller.trackPayment('122', 'qr', session, { expireDate: new Date(now - 1000).toISOString() });
  providerStatuses.set('122', 'this is not JSON');
  await poller.pollOnce();
  await poller.pollOnce();
  assert.equal(deliveries.length, 0);
  assert.ok(!persisted()['122'].reconcileUntil);

  // readable again and Kaspi still waits: now our clock may expire the QR, and a late payment still lands
  providerStatuses.delete('122');
  await poller.pollOnce();
  settle('122');
  await poller.pollOnce();
  assert.deepEqual(
    payloads().map(({ event, synthetic }) => [event, synthetic]),
    [
      ['payment.expired', true],
      ['payment.success', false],
    ],
  );
});

it('does not invent an expiry from failed polls, however many, and hands the payment over as unresolved', async () => {
  const poller = await freshPoller();
  poller.trackPayment('125', 'qr', session, { expireDate: new Date(now - 60 * 60_000).toISOString() });
  providerStatuses.set('125', 'this is not JSON');
  for (let i = 0; i < 11; i++) await poller.pollOnce();
  assert.deepEqual(
    payloads().map(({ event, status, synthetic }) => [event, status, synthetic]),
    [['payment.lost', 'PollingFailed', false]],
  );
});

it('reports a payment whose session can no longer be read as unresolved, not failed', async () => {
  const poller = await freshPoller();
  poller.trackPayment('123', 'qr', { ...session, vtokenSecret: 'not-a-valid-secret' });
  for (let i = 0; i < 4; i++) await poller.pollOnce();
  assert.deepEqual(
    payloads().map(({ event, status }) => [event, status]),
    [['payment.lost', 'SessionExpired']],
  );
  assert.equal(providerRequests.length, 0);
});

it('still fails a payment on an explicit refusal from Kaspi', async () => {
  const poller = await freshPoller();
  poller.trackPayment('124', 'qr', session);
  providerStatuses.set('124', { Status: 'CancelledByUser' });
  await poller.pollOnce();
  assert.deepEqual(
    payloads().map(({ event, status }) => [event, status]),
    [['payment.failed', 'CancelledByUser']],
  );
  assert.deepEqual(persisted(), {});
});
