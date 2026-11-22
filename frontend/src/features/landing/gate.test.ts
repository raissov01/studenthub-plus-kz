import { test } from 'node:test';
import assert from 'node:assert/strict';
import { landingGateScript, LANDING_KEY } from './gate';

function run(opts: { path?: string; hash?: string; search?: string; ua?: string; store?: Record<string, string>; throws?: boolean }) {
  const store = { ...(opts.store ?? {}) };
  let to = '';
  const ls = {
    get length() { return Object.keys(store).length; },
    key: (i: number) => Object.keys(store)[i] ?? null,
    getItem: (k: string) => { if (opts.throws) throw new Error('denied'); return k in store ? store[k] : null; },
  };
  const location = { pathname: opts.path ?? '/', hash: opts.hash ?? '', search: opts.search ?? '', replace: (u: string) => { to = u; } };
  new Function('location', 'localStorage', 'navigator', landingGateScript)(location, ls, { userAgent: opts.ua ?? 'Mozilla/5.0 Chrome/130' });
  return to;
}

test('a first visit on / goes to /welcome', () => assert.equal(run({}), '/welcome'));
test('the dismissed flag stops it', () => assert.equal(run({ store: { [LANDING_KEY]: '1' } }), ''));
test('an onboarded device profile stops it, an unfinished one does not', () => {
  assert.equal(run({ store: { 'studenthub.v1': JSON.stringify({ onboarded: true }) } }), '');
  assert.equal(run({ store: { 'studenthub.v1': JSON.stringify({ onboarded: false }) } }), '/welcome');
  assert.equal(run({ store: { 'studygo.v1': JSON.stringify({ onboarded: true }) } }), '');
  assert.equal(run({ store: { 'studenthub.v1': '{broken' } }), '/welcome');
});
test('a saved account answer (signed-in user) stops it', () => assert.equal(run({ store: { 'siva.read./api/me': '{}' } }), ''));
test('other paths, hashes, queries and bots are left alone', () => {
  assert.equal(run({ path: '/jobs' }), '');
  assert.equal(run({ hash: '#tgWebAppData=x' }), '');
  assert.equal(run({ search: '?ref=abc' }), '');
  assert.equal(run({ ua: 'Googlebot/2.1' }), '');
});
test('storage that throws never redirects and never throws', () => assert.equal(run({ throws: true }), ''));
