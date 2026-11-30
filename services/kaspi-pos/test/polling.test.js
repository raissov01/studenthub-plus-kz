import assert from 'node:assert/strict';
import crypto from 'node:crypto';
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
const secret = 'fixture-secret';
const sivaPath = '/api/cafe/kaspi/webhook';
const providerStatuses = new Map();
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
    if (req.method === 'GET' && url.pathname === '/v02/kaspi-qr/status') {
      const id = url.searchParams.get('qrOperationId');
      providerRequests.push({ id, profile: req.headers['x-pi'] });
      json(res, 200, { Data: providerStatuses.get(id) ?? { Status: 'Wait' } });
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
  providerStatuses.clear();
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
  reply = (res) => json(res, 200, { ok: true, outcome: 'duplicate' });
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
  assert.equal(persisted()['107'].deliveries[0].attempts, 3);
  now += 60_000;
  reply = (res) => json(res, 200, { ok: true, outcome: 'paid' });
  await (await restartPoller()).pollOnce();
  assert.equal(deliveries.length, 3);
  assert.equal(persisted()['107'].deliveries.length, 1);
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
