/* Navigator state, resume merge and inputs of the module runner. Run: npx tsx --test src/lib/sim/runner.test.ts */
import { test } from 'node:test';
import assert from 'node:assert/strict';
import type { Item, Op } from '@/lib/exam-api';
import { applyOp, cells, counts, isAnswered, mergeResponses, moveIndex, sprInput, startIndex, toggleEliminated, toggleMulti, wordCount, type Responses } from './runner';
import { DEFAULT_DISPLAY, fromApi, toApi } from './settings';

const item = (id: number, number: number): Item => ({ id, group_id: 1, position: number, number, number_span: 1, type: 'mcq', stem: '', data: {}, stimulus_id: null, points: 1 });
const items = [item(10, 1), item(11, 2), item(12, 3), item(13, 4)];
const op = (seq: number, run: number, type: Op['type'], payload: Record<string, unknown>): Op => ({ seq, run_id: run, type, payload, elapsed_ms: 0, client_at: '' });

test('answered means a non-blank value', () => {
  assert.equal(isAnswered(null), false);
  assert.equal(isAnswered(''), false);
  assert.equal(isAnswered('  '), false);
  assert.equal(isAnswered([]), false);
  assert.equal(isAnswered('A'), true);
  assert.equal(isAnswered(['B']), true);
});

test('cells: answered / unanswered / current / flagged combine; counts line', () => {
  let r: Responses = {};
  r = applyOp(r, { type: 'answer', payload: { item_id: 10, value: 'A' } });
  r = applyOp(r, { type: 'mark', payload: { item_id: 10, on: true } });
  r = applyOp(r, { type: 'mark', payload: { item_id: 12, on: true } });
  r = applyOp(r, { type: 'answer', payload: { item_id: 11, value: 'B' } });
  r = applyOp(r, { type: 'answer', payload: { item_id: 11, value: null } });
  const c = cells(items, r, 2);
  assert.deepEqual(c.map(x => [x.number, x.answered, x.flagged, x.current]), [
    [1, true, true, false], [2, false, false, false], [3, false, true, true], [4, false, false, false],
  ]);
  assert.deepEqual(counts(items, r), { answered: 1, flagged: 2, unanswered: 3, total: 4 });
});

test('eliminate keeps a sorted set; ops for no item change nothing', () => {
  let r: Responses = {};
  r = applyOp(r, { type: 'eliminate', payload: { item_id: 10, ids: ['C', 'A', 'C'] } });
  assert.deepEqual(r[10].eliminated, ['A', 'C']);
  assert.equal(applyOp(r, { type: 'answer', payload: { value: 'A' } }), r);
  assert.deepEqual(toggleEliminated(['C'], 'A'), ['A', 'C']);
  assert.deepEqual(toggleEliminated(['A', 'C'], 'A'), ['C']);
});

test('resume: server rows of this run, then queued ops past last_seq win', () => {
  const server = [
    { item_id: 10, run_id: 5, value: 'A', marked: false, eliminated: ['D'], time_spent_ms: 0 },
    { item_id: 11, run_id: 5, value: 'C', marked: true, eliminated: null, time_spent_ms: 0 },
    { item_id: 99, run_id: 4, value: 'B', marked: false, eliminated: [], time_spent_ms: 0 },
  ];
  const queued = [
    op(8, 5, 'answer', { item_id: 10, value: 'B' }), // after the server's last_seq: wins
    op(3, 5, 'answer', { item_id: 11, value: 'D' }), // already applied on the server (≤ last_seq): ignored
    op(9, 4, 'answer', { item_id: 99, value: 'A' }), // another run
    op(7, 5, 'mark', { item_id: 12, on: true }),
  ];
  const r = mergeResponses(server, 5, queued, 6);
  assert.equal(r[10].value, 'B');
  assert.deepEqual(r[10].eliminated, ['D']);
  assert.equal(r[11].value, 'C');
  assert.equal(r[11].marked, true);
  assert.equal(r[12].marked, true);
  assert.equal(r[99], undefined);
});

test('a resumed module opens at the saved question, else the first unanswered', () => {
  const r: Responses = { 10: { value: 'A', marked: false, eliminated: [] } };
  assert.equal(startIndex(items, r, 3), 3);
  assert.equal(startIndex(items, r, 9), 1, 'out of range → first unanswered');
  assert.equal(startIndex(items, r, null), 1);
  const all: Responses = Object.fromEntries(items.map(i => [i.id, { value: 'A', marked: false, eliminated: [] }]));
  assert.equal(startIndex(items, all, null), 0);
});

test('arrow keys move in a grid of rows', () => {
  assert.equal(moveIndex(0, 'ArrowRight', 27, 5), 1);
  assert.equal(moveIndex(0, 'ArrowLeft', 27, 5), 0);
  assert.equal(moveIndex(2, 'ArrowDown', 27, 5), 7);
  assert.equal(moveIndex(24, 'ArrowDown', 27, 5), 26);
  assert.equal(moveIndex(7, 'ArrowUp', 27, 5), 2);
  assert.equal(moveIndex(3, 'ArrowUp', 27, 5), 0);
  assert.equal(moveIndex(9, 'End', 27, 5), 26);
  assert.equal(moveIndex(9, 'Home', 27, 5), 0);
  assert.equal(moveIndex(9, 'x', 27, 5), 9);
});

test('choose-N and grid-in inputs', () => {
  assert.deepEqual(toggleMulti(null, 'B', 2), ['B']);
  assert.deepEqual(toggleMulti(['B'], 'A', 2), ['A', 'B']);
  assert.deepEqual(toggleMulti(['A', 'B'], 'C', 2), ['A', 'B'], 'never more than n');
  assert.deepEqual(toggleMulti(['A', 'B'], 'A', 2), ['B']);
  assert.equal(sprInput('3.5'), '3.5');
  assert.equal(sprInput('-12/7'), '-12/7');
  assert.equal(sprInput('1.2.3'), '1.23');
  assert.equal(sprInput('1/2/3'), '1/23');
  assert.equal(sprInput('4-5'), '45');
  assert.equal(sprInput('abc7'), '7');
  assert.equal(sprInput('123456'), '12345');
  assert.equal(sprInput('-123456'), '-12345');
  assert.equal(wordCount('  the  steppe '), 2);
});

test('display settings map between the API and the CSS names', () => {
  assert.deepEqual(toApi({ contrast: 'yob', text: 'xl' }), { contrast: 'yb', text_size: 'xlarge' });
  assert.deepEqual(toApi({ text: 'l' }), { text_size: 'large' });
  assert.deepEqual(fromApi({ contrast: 'wb' }), { contrast: 'wob', text: 'm' });
  assert.deepEqual(fromApi(null, { contrast: 'yob', text: 'l' }), { contrast: 'yob', text: 'l' });
  assert.deepEqual(fromApi({ contrast: 'zz' as never }), DEFAULT_DISPLAY);
});
