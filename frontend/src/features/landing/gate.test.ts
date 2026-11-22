import { test } from 'node:test';
import assert from 'node:assert/strict';
import { landingGateScript, LANDING_KEY } from './gate';

function run(opts: { path?: string; hash?: string; search?: string; ua?: string; session?: Record<string, string>; tgProxy?: boolean; standalone?: boolean; iosStandalone?: boolean; store?: Record<string, string>; throws?: boolean }) {
  const store = { ...(opts.store ?? {}) };
  let to = '';
  const session: Record<string, string> = { ...(opts.session ?? {}) };
  const ss = { getItem: (k: string) => (k in session ? session[k] : null), setItem: (k: string, v: string) => { session[k] = v; } };
  const ls = {
    get length() { return Object.keys(store).length; },
    key: (i: number) => Object.keys(store)[i] ?? null,
    getItem: (k: string) => { if (opts.throws) throw new Error('denied'); return k in store ? store[k] : null; },
  };
  const location = { pathname: opts.path ?? '/', hash: opts.hash ?? '', search: opts.search ?? '', replace: (u: string) => { to = u; } };
  const win = { TelegramWebviewProxy: opts.tgProxy ? {} : undefined, matchMedia: () => ({ matches: !!opts.standalone }) };
  new Function('location', 'localStorage', 'sessionStorage', 'navigator', 'window', landingGateScript)(location, ls, ss, { userAgent: opts.ua ?? 'Mozilla/5.0 Chrome/130', standalone: opts.iosStandalone }, win);
  return { to, auto: session['studenthub.landing.auto'] };
}

test('a first visit on / goes to /welcome', () => assert.deepEqual(run({}), { to: '/welcome', auto: '1' }));
test('the dismissed flag stops it', () => assert.equal(run({ store: { [LANDING_KEY]: '1' } }).to, ''));
test('an onboarded device profile stops it, an unfinished one does not', () => {
  assert.equal(run({ store: { 'studenthub.v1': JSON.stringify({ onboarded: true }) } }).to, '');
  assert.equal(run({ store: { 'studenthub.v1': JSON.stringify({ onboarded: false }) } }).to, '/welcome');
  assert.equal(run({ store: { 'studygo.v1': JSON.stringify({ onboarded: true }) } }).to, '');
  assert.equal(run({ store: { 'studenthub.v1': '{broken' } }).to, '/welcome');
});
test('a saved account answer (signed-in user) stops it', () => assert.equal(run({ store: { 'siva.read./api/me': '{}' } }).to, ''));
test('other paths, hashes, queries and bots are left alone', () => {
  assert.equal(run({ path: '/jobs' }).to, '');
  assert.equal(run({ hash: '#tgWebAppData=x' }).to, '');
  assert.equal(run({ search: '?ref=abc' }).to, '');
  assert.equal(run({ ua: 'Googlebot/2.1' }).to, '');
});
test('storage that throws never redirects and never throws', () => assert.equal(run({ throws: true }).to, ''));
test('the Telegram Mini App and an installed PWA are left alone', () => {
  assert.equal(run({ session: { 'studenthub.inTelegram': '1' } }).to, '');
  assert.equal(run({ tgProxy: true }).to, '');
  assert.equal(run({ standalone: true }).to, '');
  assert.equal(run({ iosStandalone: true }).to, '');
  assert.equal(run({ ua: 'Chrome-Lighthouse' }).to, '');
  assert.equal(run({ ua: 'Mozilla/5.0 (compatible; Google-InspectionTool/1.0)' }).to, '');
});
test('no marker is set when nothing redirects', () => assert.equal(run({ path: '/jobs' }).auto, undefined));
