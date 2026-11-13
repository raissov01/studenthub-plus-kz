import { test } from 'node:test';
import assert from 'node:assert/strict';
import { forYouAvailable, hideSeen, pruneSeen, rankForYou, REASONS, scoreItem, type ForYouInput } from './foryou';
import { jobFull, jobPy, oppGrant, oppIntern } from './alerts.fixtures.test';
import type { Matchable } from './alerts';

const J = (item: typeof jobPy): Matchable => ({ kind: 'jobs', item });
const O = (item: typeof oppGrant): Matchable => ({ kind: 'opportunities', item });
const base: ForYouInput = { profile: { spec: 'it', course: 3, skills: ['python', 'sql'], city: 'astana' }, saved: {}, savedItems: [], searches: [], today: '2026-11-14' };

test('the ranking is offered only from half a profile (P0)', () => {
  assert.equal(forYouAvailable(49), false);
  assert.equal(forYouAvailable(50), true);
  assert.equal(forYouAvailable(100), true);
});

test('score and the one-line reason: the strongest signal explains it', () => {
  const s = scoreItem(J(jobPy), base);
  // faculty 30 + city 15 + skills 8 + fresh 8 (posted 4 days ago) + deadline 6 (6 days left)
  assert.equal(s.score, 67);
  assert.deepEqual(s.signals, ['faculty', 'city', 'skills', 'fresh', 'deadline']);
  assert.deepEqual(s.reason, ['Факультетіңізге сай', 'Подходит вашему факультету']);
  // another faculty: the city speaks first
  const other = scoreItem(J(jobPy), { ...base, profile: { ...base.profile, spec: 'econ' } });
  assert.deepEqual(other.reason, REASONS.city);
  // nothing in common: no reason, no claim
  const none = scoreItem(J(jobFull), { ...base, profile: { spec: 'econ', course: 1, skills: [], city: 'shymkent' } });
  assert.deepEqual(none, { score: 0, signals: [], reason: null });
  // remote counts when the city does not; the course requirement counts only when met
  const g = scoreItem(O(oppGrant), { ...base, profile: { ...base.profile, spec: 'econ', city: 'shymkent' } });
  assert.deepEqual(g.signals, ['course', 'fresh', 'remote']);
  assert.equal(scoreItem(O(oppGrant), { ...base, profile: { ...base.profile, course: 1 } }).signals.includes('course'), false);
});

test('a saved search and saved items add their signal', () => {
  const s = scoreItem(J(jobFull), { ...base, searches: [{ query: 'бухгалтер', scope: 'all', filters: {} }] });
  assert.deepEqual(s.reason, REASONS.search);
  const like = scoreItem(O(oppIntern), { ...base, profile: { spec: 'econ', course: 1, skills: [], city: 'x' }, savedItems: [O({ ...oppIntern, id: 'o7' })] });
  assert.deepEqual(like.signals, ['similar', 'fresh']);
  // the item itself saved: not «like what you saved»
  const self = scoreItem(O(oppIntern), { ...base, saved: { o2: 1 }, savedItems: [O(oppIntern)] });
  assert.equal(self.signals.includes('similar'), false);
});

test('rankForYou is deterministic: score, then closer deadline, then id', () => {
  const items = [J(jobFull), O(oppGrant), O(oppIntern), J(jobPy), O({ ...oppIntern, id: 'o0' })];
  const a = rankForYou(items, base).map(r => r.item.id);
  const b = rankForYou([...items].reverse(), base).map(r => r.item.id);
  assert.deepEqual(a, b);
  // the Python internship (faculty, course, skills, city, fresh: 71) beats the evening job (67); equal scores fall back to id
  assert.deepEqual(a, ['o0', 'o2', 'j1', 'o1', 'j2']);
  for (let i = 0; i < 5; i++) assert.deepEqual(rankForYou(items, base).map(r => [r.item.id, r.score, r.reason]), rankForYou(items, base).map(r => [r.item.id, r.score, r.reason]));
});

test('hideSeen and pruneSeen', () => {
  const list = [{ id: 'a' }, { id: 'b' }];
  assert.deepEqual(hideSeen(list, { a: 1 }, true), [{ id: 'b' }]);
  assert.deepEqual(hideSeen(list, { a: 1 }, false), list);
  assert.deepEqual(hideSeen(list, undefined, true), list);
  const many = Object.fromEntries(Array.from({ length: 510 }, (_, i) => ['x' + i, i]));
  const kept = pruneSeen(many);
  assert.equal(Object.keys(kept).length, 500);
  assert.equal(kept.x0, undefined);
  assert.equal(kept.x509, 509);
});
