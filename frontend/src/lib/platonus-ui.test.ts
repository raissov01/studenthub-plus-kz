/* Run: npx tsx --test src/lib/platonus-ui.test.ts */
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { dismiss, nudgeMode, pausedNotice, platonusErrorText, readDismissal, universityName, universityOffered, NUDGE_KEY, SNOOZE_MS } from './platonus-ui';

const tt = (kk: string, ru: string) => `${kk}|${ru}`;
const KATU = { id: 'kazatu', name: 'KATU', names: { kk: 'ҚАТУ', ru: 'КАТУ' } };

test('every server code has its own message, unknown ones keep the server text', () => {
  const codes = ['platonus_invalid', 'platonus_unavailable', 'platonus_unexpected', 'rate_limited', 'platonus_taken', 'platonus_mismatch', 'platonus_not_configured', 'platonus_university'];
  const texts = codes.map(c => platonusErrorText({ code: c, message: 'server' }, tt));
  assert.equal(new Set(texts).size, codes.length);
  for (const t of texts) assert.notEqual(t, 'server');
  assert.match(platonusErrorText({ code: 'platonus_invalid' }, tt), /email/);
  assert.equal(platonusErrorText({ code: 'weird', message: 'Серверде ақау' }, tt), 'Серверде ақау');
  assert.equal(platonusErrorText(new Error('x'), tt), 'x');
  assert.equal(platonusErrorText(null, tt), 'Болмады|Не получилось');
});

test('university name by language with fallback', () => {
  assert.equal(universityName(KATU, 'ru'), 'КАТУ');
  assert.equal(universityName(KATU, 'en'), 'ҚАТУ');
  assert.equal(universityName({ id: 'x', name: 'X', names: {} }, 'ru'), 'X');
  assert.equal(universityName(undefined, 'kk'), '');
});

test('universityOffered: empty profile passes, KATU aliases pass, another university does not', () => {
  assert.equal(universityOffered('', [KATU]), true);
  assert.equal(universityOffered(null, [KATU]), true);
  assert.equal(universityOffered('Сейфуллин университеті', [KATU]), true);
  assert.equal(universityOffered('ҚАТУ', [KATU]), true);
  assert.equal(universityOffered('Astana IT University', [KATU]), false);
  assert.equal(universityOffered('Сейфуллин университеті', []), false);
});

function mem() {
  const m = new Map<string, string>();
  return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => { m.set(k, v); } };
}

test('dismissal: 7 days, counted; the third hides home for good but Бағалар keeps an entry', () => {
  const ls = mem();
  const t0 = 1_000_000;
  assert.equal(nudgeMode(readDismissal(ls), t0, 'home'), 'card');
  dismiss(ls, t0);
  assert.equal(nudgeMode(readDismissal(ls), t0 + 1000, 'home'), 'hidden');
  assert.equal(nudgeMode(readDismissal(ls), t0 + 1000, 'grades'), 'hidden');
  assert.equal(nudgeMode(readDismissal(ls), t0 + SNOOZE_MS + 1, 'home'), 'card');
  dismiss(ls, t0 + SNOOZE_MS + 1);
  dismiss(ls, t0 + 2 * SNOOZE_MS + 2);
  const d = readDismissal(ls);
  assert.equal(d.count, 3);
  const later = t0 + 10 * SNOOZE_MS;
  assert.equal(nudgeMode(d, later, 'home'), 'hidden');
  assert.equal(nudgeMode(d, later, 'grades'), 'entry');
});

test('storage trouble never throws', () => {
  assert.deepEqual(readDismissal(null), { until: 0, count: 0 });
  const bad = { getItem: () => { throw new Error('denied'); }, setItem: () => { throw new Error('denied'); } };
  assert.deepEqual(readDismissal(bad), { until: 0, count: 0 });
  assert.equal(dismiss(bad, 5).count, 1);
  const junk = mem(); junk.setItem(NUDGE_KEY, '{oops');
  assert.deepEqual(readDismissal(junk), { until: 0, count: 0 });
});

import { gradesEmptyKind } from './platonus-ui';
test('gradesEmptyKind: connected-empty, connect offer, manual', () => {
  const base = { offered: true, signedIn: true, gradebookSubjects: 0 };
  assert.equal(gradesEmptyKind({ ...base, status: 'active' }), 'gradebook-empty');
  assert.equal(gradesEmptyKind({ ...base, status: 'expired' }), 'gradebook-empty');
  assert.equal(gradesEmptyKind({ ...base, status: 'none' }), 'connect');
  assert.equal(gradesEmptyKind({ ...base, status: null }), 'manual');
  assert.equal(gradesEmptyKind({ ...base, offered: false, status: 'none' }), 'manual');
  assert.equal(gradesEmptyKind({ ...base, signedIn: false, status: 'none' }), 'manual');
  // the first load failed: a retry, never the manual calculator
  assert.equal(gradesEmptyKind({ ...base, status: null, failed: true }), 'error');
  assert.equal(gradesEmptyKind({ ...base, offered: false, status: null, failed: true }), 'error');
  assert.equal(gradesEmptyKind({ ...base, status: 'active', failed: true }), 'gradebook-empty', 'an answer exists: the error flag is ignored');
});

test('pausedNotice: only a loaded server config says «off»; «saved on this device» only with Platonus rows', () => {
  const pl = [{ pl: { rk1: 80, rk2: null, exam: null } }], none = [{}];
  assert.equal(pausedNotice({ linked: true, source: 'unknown', platonusConnect: false, scores: pl }), null); // the default before the config loads
  assert.equal(pausedNotice({ linked: true, source: 'unavailable', platonusConnect: false, scores: pl }), null); // the config failed to load
  assert.equal(pausedNotice({ linked: true, source: 'cache', platonusConnect: false, scores: pl }), null);
  assert.equal(pausedNotice({ linked: true, source: 'server', platonusConnect: true, scores: pl }), null);
  assert.equal(pausedNotice({ linked: false, source: 'server', platonusConnect: false, scores: pl }), null);
  assert.equal(pausedNotice({ linked: true, source: 'server', platonusConnect: false, scores: pl }), 'saved');
  assert.equal(pausedNotice({ linked: true, source: 'server', platonusConnect: false, scores: none }), 'plain');
  assert.equal(pausedNotice({ linked: true, source: 'server', platonusConnect: false, scores: [] }), 'plain');
});
