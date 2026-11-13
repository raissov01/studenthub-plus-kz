import { test } from 'node:test';
import assert from 'node:assert/strict';
import { canMove, codeFor, docTitle, isOpen, NEXT, STATUS_LABEL, stepOf, validTypes, type DocStatus } from './docreq';

const ALL: DocStatus[] = ['requested', 'in_progress', 'ready', 'collected', 'rejected', 'cancelled'];

test('the status machine is the server one (backend/internal/docreq TestCanMove)', () => {
  const legal = [['requested', 'in_progress'], ['requested', 'rejected'], ['in_progress', 'ready'], ['in_progress', 'rejected'], ['ready', 'collected']];
  for (const from of ALL) for (const to of ALL) {
    assert.equal(canMove(from, to), legal.some(([a, b]) => a === from && b === to), `${from} → ${to}`);
  }
  for (const s of ALL) assert.ok(STATUS_LABEL[s][0] && STATUS_LABEL[s][1]);
  assert.deepEqual(NEXT.collected, []);
});

test('steps, open states and titles', () => {
  assert.deepEqual(ALL.map(stepOf), [0, 1, 2, 3, -1, -1]);
  assert.deepEqual(ALL.filter(isOpen), ['requested', 'in_progress', 'ready']);
  const r = { titleKk: 'Анықтама', titleRu: 'Справка' };
  assert.equal(docTitle(r, 'kk'), 'Анықтама');
  assert.equal(docTitle(r, 'ru'), 'Справка');
  assert.equal(docTitle(r, 'en'), 'Справка');
});

test('validTypes mirrors PUT /api/console/doc-types', () => {
  const t = (code: string, kk = 'а', ru = 'б') => ({ code, titleKk: kk, titleRu: ru, active: true });
  assert.equal(validTypes([t('study'), t('dorm_1')]), true);
  assert.equal(validTypes([]), true);
  assert.equal(validTypes([t('Study')]), false);
  assert.equal(validTypes([t('a')]), false);
  assert.equal(validTypes([t('aa'), t('aa')]), false);
  assert.equal(validTypes([t('aa', ' ')]), false);
  assert.equal(validTypes([t('aa', 'a'.repeat(121))]), false);
  assert.equal(validTypes(Array.from({ length: 21 }, (_, i) => t('d' + i))), false);
});

test('codeFor makes a free latin code', () => {
  assert.equal(codeFor('', []), 'doc');
  assert.equal(codeFor('', ['doc']), 'doc_2');
  assert.equal(codeFor('', ['doc', 'doc_2']), 'doc_3');
  assert.equal(codeFor('Dorm certificate', []), 'dorm_certificate');
});
