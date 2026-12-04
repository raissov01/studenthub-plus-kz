import assert from 'node:assert/strict';
import test from 'node:test';
import { isChunkLoadError, renderErrorText, reportClientError, safeBrowser, safeMessage, safeScreen, startClientErrorReporter } from './client-errors';

test('diagnostics cannot transmit free text, names, tokens, Unicode digits or object properties', () => {
  for (const secret of ['Alice Smith', 'a@example.com', '+7 777 123 45 67', '８７７７１２３４５６７', 'Bearer token', 'https://x/?secret=foo', '<script>alert(1)</script>']) {
    assert.equal(safeMessage(`Uncaught TypeError: ${secret}`), 'TypeError: [details redacted]');
    assert.equal(safeMessage(secret), 'Client error: [details redacted]');
    assert.equal(safeMessage(secret, true), 'UnhandledRejection: [details redacted]');
  }
  assert.equal(safeMessage({ get message() { throw new Error('Do not read me'); }, toString() { throw new Error('Do not stringify me'); } }, true), 'UnhandledRejection: [details redacted]');
  assert.equal(safeMessage('Failed to fetch'), 'Failed to fetch');
  assert.equal(safeMessage('Failed to fetch Alice'), 'Client error: [details redacted]');
});
test('screen excludes query, hash, identifiers and even slugs that look like route names', () => {
  for (const [path, expected] of [['/admin/health?token=foo', '/admin/health'], ['/p/Alice', '/p'], ['/p/profile', '/p'], ['/job/123#private', '/job'], ['#/market?email=alice', '/market'], ['/unknown/Alice', '/'], ['/admin/private', '/admin']]) assert.equal(safeScreen(path), expected);
});
test('only browser family and major version survive', () => {
  for (const [ua, expected] of [['Mozilla/5.0 Windows Chrome/131.1.2 Safari/537.36', 'Chrome/131'], ['Chrome/131.0 Edg/131.0', 'Edge/131'], ['Chrome/131.0 OPR/112.0', 'Opera/112'], ['Version/18.1 Safari/605.1', 'Safari/18'], ['FxiOS/129.4', 'Firefox/129'], ['Alice@example.com', 'Unknown']]) assert.equal(safeBrowser(ua), expected);
});
test('reporter is disabled outside production and safe in server rendering', () => {
  assert.doesNotThrow(() => startClientErrorReporter()());
});
test('a caught render error passes only its class name to the reporter', () => {
  const e = new TypeError('Alice a@example.com');
  assert.equal(renderErrorText(e), 'TypeError: ');
  assert.equal(safeMessage(renderErrorText(e)), 'TypeError: [details redacted]');
  assert.equal(safeMessage(renderErrorText({ name: 'TypeError', message: 'x' })), 'Client error: [details redacted]');
  const odd = new Error('x'); odd.name = 'Alice Smith <a@example.com>';
  assert.equal(renderErrorText(odd), '');
});
test('chunk load failures are recognised for a full reload', () => {
  const chunk = new Error('Loading chunk 123 failed.'); chunk.name = 'ChunkLoadError';
  assert.ok(isChunkLoadError(chunk));
  assert.ok(isChunkLoadError(new TypeError('Failed to fetch dynamically imported module: https://x/_next/a.js')));
  assert.ok(isChunkLoadError(new Error('Loading CSS chunk 7 failed')));
  assert.ok(!isChunkLoadError(new TypeError('Failed to fetch')));
  assert.ok(!isChunkLoadError('Loading chunk 1 failed'));
});
test('an error boundary report is posted to /api/client-errors in production', async () => {
  const g = globalThis as Record<string, unknown>;
  const saved = { env: process.env.NODE_ENV, window: g.window, fetch: g.fetch, navigator: Object.getOwnPropertyDescriptor(globalThis, 'navigator') };
  const calls: { url: string; init: RequestInit }[] = [];
  try {
    (process.env as Record<string, string>).NODE_ENV = 'production';
    g.window = { location: { hash: '', pathname: '/job/123' } };
    Object.defineProperty(globalThis, 'navigator', { value: { userAgent: 'Chrome/131.0' }, configurable: true });
    g.fetch = async (url: string, init: RequestInit) => { calls.push({ url, init }); return { ok: true }; };
    reportClientError(renderErrorText(new RangeError('secret')));
    await new Promise(r => setTimeout(r, 0));
    assert.equal(calls.length, 1);
    assert.equal(calls[0].url, '/api/client-errors');
    assert.equal(calls[0].init.method, 'POST');
    assert.equal(calls[0].init.credentials, 'omit');
    assert.deepEqual(JSON.parse(String(calls[0].init.body)), { message: 'RangeError: [details redacted]', screen: '/job', browser: 'Chrome/131' });
  } finally {
    (process.env as Record<string, string | undefined>).NODE_ENV = saved.env;
    g.window = saved.window; g.fetch = saved.fetch;
    if (saved.navigator) Object.defineProperty(globalThis, 'navigator', saved.navigator);
  }
});
