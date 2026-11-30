import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { test } from 'node:test';
import express from 'express';
import { Response } from 'node-fetch';

const dataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'kaspi-refund-test-'));
process.env.DATA_DIR = dataDir;
process.env.TOKEN_SECRET_KEY = 'a'.repeat(64);
const { encryptSecret } = await import('../src/crypto.js');
const { createRefundRouter } = await import('../src/routes/refund.js');

test('refund route preserves upstream errors and requires a positive acknowledgement', async (t) => {
  t.after(() => fs.rmSync(dataDir, { recursive: true, force: true }));
  let respond;
  const calls = [];
  const app = express();
  app.use(express.json());
  app.use('/api/refund', createRefundRouter((url, options) => {
    calls.push({ url, options });
    return respond();
  }));
  const server = app.listen(0, '127.0.0.1');
  await new Promise((resolve) => server.once('listening', resolve));
  t.after(() => server.close());

  const headers = {
    'Content-Type': 'application/json',
    'X-Token-SN': 'test-token',
    'X-Vtoken-Secret': encryptSecret(Buffer.from('test-secret')),
  };
  const post = (body, h = headers) => fetch(`http://127.0.0.1:${server.address().port}/api/refund/create`, {
    method: 'POST',
    headers: h,
    body: JSON.stringify(body),
  });
  const operation = { qrOperationId: '9007199254740993', returnAmount: 500 };

  const outcomes = [
    ['acknowledgement', 200, '{"StatusCode":0,"Data":{}}', 200, 'confirmed', 0],
    ['undocumented code', 200, '{"StatusCode":391}', 502, 'unknown'],
    ['response reports an error', 200, '{"StatusCode":-7,"Message":"Нет прав"}', 502, 'unknown'],
    ['session eviction during refund', 200, '{"StatusCode":-101001}', 502, 'unknown'],
    ['server error', 500, '{"error":"unavailable"}', 500, 'unknown'],
    ['server error despite success code', 503, '{"StatusCode":0}', 503, 'unknown'],
    ['provider auth HTTP error', 401, '{"error":"unauthorized"}', 401, 'unknown'],
    ['provider HTTP redirect', 307, '', 307, 'unknown'],
    ['provider accepted but unconfirmed', 202, '{"StatusCode":0}', 502, 'unknown'],
    ['empty success', 200, '', 502, 'unknown'],
    ['no content', 204, '', 502, 'unknown'],
    ['malformed JSON', 200, '{', 502, 'unknown'],
    ['trailing JSON', 200, '{"StatusCode":0}{}', 502, 'unknown'],
    ['error JSON on 200', 200, '{"error":"unavailable"}', 502, 'unknown'],
    ['conflicting error field', 200, '{"StatusCode":0,"error":"unavailable"}', 502, 'unknown'],
    ['nested error field', 200, '{"StatusCode":0,"Data":{"Error":"unavailable"}}', 502, 'unknown'],
    ['conflicting success flag', 200, '{"StatusCode":0,"Success":false}', 502, 'unknown'],
    ['duplicate success flag', 200, '{"StatusCode":0,"Success":false,"Success":true}', 502, 'unknown'],
    ['string zero', 200, '{"StatusCode":"0"}', 502, 'unknown'],
    ['fractional code', 200, '{"StatusCode":0.1}', 502, 'unknown'],
    ['rounded code', 200, '{"StatusCode":1e-400}', 502, 'unknown'],
    ['duplicate code', 200, '{"StatusCode":-7,"StatusCode":0}', 502, 'unknown'],
    ['escaped duplicate code', 200, '{"\\u0053tatusCode":-7,"StatusCode":0}', 502, 'unknown'],
    ['nested duplicate code', 200, '{"Data":{"StatusCode":0},"StatusCode":1e-400}', 502, 'unknown'],
  ];
  for (const [name, upstreamStatus, raw, status, outcome, code] of outcomes) {
    await t.test(name, async () => {
      respond = () => new Response(raw, { status: upstreamStatus });
      const before = calls.length;
      const res = await post(operation);
      const body = await res.json();
      assert.equal(res.status, status);
      assert.equal(body.refundOutcome, outcome);
      assert.equal(body.StatusCode, code);
      assert.equal(calls.length, before + 1);
      const { options } = calls.at(-1);
      assert.equal(options.body, '{"ReturnAmount":500,"QrOperationId":9007199254740993,"DeviceInterface":"Pos"}');
      assert.equal(options.redirect, 'manual');
    });
  }

  await t.test('connection loss stays unknown', async () => {
    respond = () => Promise.reject(new Error('provider response lost'));
    const res = await post(operation);
    assert.equal(res.status, 502);
    const body = await res.json();
    assert.equal(body.refundOutcome, 'unknown');
    assert.doesNotMatch(body.error, /provider response lost/);
  });

  await t.test('local validation errors are known before dispatch', async () => {
    const before = calls.length;
    const missingSession = await post(operation, { 'Content-Type': 'application/json' });
    assert.equal(missingSession.status, 401);
    assert.equal((await missingSession.json()).refundOutcome, 'not_sent');
    const roundedID = await post({ ...operation, qrOperationId: 9007199254740992 });
    assert.equal(roundedID.status, 400);
    assert.equal((await roundedID.json()).refundOutcome, 'not_sent');
    assert.equal(calls.length, before);
  });
});
