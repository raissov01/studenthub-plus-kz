/* «Пәндерге пікір» pure helpers (lib/subject-reviews.ts). Run: npx tsx --test src/lib/subject-reviews.test.ts */
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { codeFor, draftOf, draftProblem, emptyDraft, fmtAvg, parseTerm, termStarted, termYears, tipLooksPersonal } from './subject-reviews';
import type { SubjectNames } from './platonus-view';

const NAMES: SubjectNames = {
  byCode: { 'PHIL 1101': { ru: 'Философия', kk: 'Философия' }, 'PYaP 112252': { ru: 'Программирование на языке Python', kk: 'Python тілінде бағдарламалау', shortRu: 'Python' } },
  byName: { 'философия': 'PHIL 1101', 'программирование на языке python': 'PYaP 112252' },
};

test('codeFor: by the Russian name map, a group code in parentheses, other languages and short names', () => {
  assert.equal(codeFor(NAMES, 'Философия'), 'PHIL 1101');
  assert.equal(codeFor(NAMES, 'Философия (PHIL-201-L)'), 'PHIL 1101');
  assert.equal(codeFor(NAMES, 'Python  тілінде бағдарламалау'), 'PYaP 112252');
  assert.equal(codeFor(NAMES, 'Python'), 'PYaP 112252');
  assert.equal(codeFor(NAMES, 'Химия'), '');
  assert.equal(codeFor(null, 'Философия'), '');
});

test('terms: academic years start in September, the term format matches the server', () => {
  assert.deepEqual(termYears(new Date(2026, 10, 27)).slice(0, 2), [2026, 2025]);
  assert.deepEqual(termYears(new Date(2026, 4, 10)).slice(0, 1), [2025]);
  assert.equal(termYears(new Date(2026, 10, 27)).length, 7);
  assert.deepEqual(parseTerm('2025-1'), { year: 2025, term: '1' });
  assert.deepEqual(parseTerm('2025--1'), { year: 2025, term: '-1' });
  assert.equal(parseTerm('2025-3'), null);
  assert.equal(parseTerm('25-1'), null);
  const now = new Date(2026, 10, 27);
  assert.equal(termStarted(2026, '1', now), true);
  assert.equal(termStarted(2026, '2', now), false, 'term 2 of 2026–2027 starts in January 2027');
  assert.equal(termStarted(2026, '-1', now), false);
  assert.equal(termStarted(2025, '-1', now), true);
  assert.equal(draftProblem({ term: '2026-2', difficulty: 3, usefulness: 3, workload: 3, tip: '' }, now), 'term');
  assert.equal(draftProblem({ term: '2026-1', difficulty: 3, usefulness: 3, workload: 3, tip: '' }, now), null);
});

test('draftProblem: three ratings 1–5, a term, a tip of at most 500 characters', () => {
  const now = new Date(2026, 10, 27);
  const d = emptyDraft(now);
  assert.equal(d.term, '2026-1');
  assert.equal(draftProblem(d), 'ratings');
  assert.equal(draftProblem({ ...d, difficulty: 3, usefulness: 4, workload: 6 }), 'ratings');
  assert.equal(draftProblem({ ...d, difficulty: 3, usefulness: 4, workload: 2 }), null);
  assert.equal(draftProblem({ ...d, difficulty: 3, usefulness: 4, workload: 2, term: 'x' }), 'term');
  assert.equal(draftProblem({ ...d, difficulty: 3, usefulness: 4, workload: 2, tip: 'а'.repeat(501) }), 'tip_long');
  assert.equal(draftProblem({ ...d, difficulty: 3, usefulness: 4, workload: 2, tip: '  ' + 'а'.repeat(500) + '  ' }), null);
  const m = { term: '2024-2', difficulty: 2, usefulness: 5, workload: 3, tip: 'x', tipStatus: 'pending' as const, tipReason: null, updatedAt: '' };
  assert.deepEqual(draftOf(m, now), { term: '2024-2', difficulty: 2, usefulness: 5, workload: 3, tip: 'x' });
});

test('tipLooksPersonal mirrors the server contact / ID-number rule', () => {
  for (const t of ['+7 701 234 56 78', 'test@example.kz', 'ИИН 990101300123', 't.me/channel', 'https://x.kz', 'жаз @someone_kz']) assert.ok(tipLooksPersonal(t), t);
  for (const t of ['Семинарға дайындалыңыз', '2025 жылы емтихан тест болды', 'Python 3.12']) assert.equal(tipLooksPersonal(t), false, t);
});

test('fmtAvg: one decimal, comma in kk/ru', () => {
  assert.equal(fmtAvg(3.25, 'kk'), '3,3');
  assert.equal(fmtAvg(4, 'ru'), '4,0');
  assert.equal(fmtAvg(3.25, 'en'), '3.3');
});
