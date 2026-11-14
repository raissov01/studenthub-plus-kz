import assert from 'node:assert/strict';
import test from 'node:test';
import { GUEST_CAP, GUEST_XP, actionsInState, addActions, afterClaimError, claimBody, claimedStore, emptyStore, guestTotal, parseStore } from './guestxp';

const S0 = { timetable: [], deadlines: [], saved: {}, fav: {} };

test('first actions come from the device state', () => {
  assert.deepEqual(actionsInState(S0 as never), []);
  assert.deepEqual(actionsInState({ ...S0, timetable: [{}], saved: { o1: 1 } } as never), ['class', 'save']);
  assert.deepEqual(actionsInState({ ...S0, deadlines: [{}], fav: { j1: 1 } } as never), ['task', 'save']);
});

test('each action counts once; the total is capped; a claimed store never counts again', () => {
  let s = emptyStore('key00000001');
  let r = addActions(s, ['class', 'class', 'save'], 1);
  assert.deepEqual(r.added, ['class', 'save']);
  s = r.store;
  r = addActions(s, ['class'], 2);
  assert.deepEqual(r.added, []);
  assert.equal(r.store, s);
  assert.equal(guestTotal(s), GUEST_XP.class + GUEST_XP.save);
  s = addActions(s, ['task', 'quiz'], 3).store;
  assert.equal(guestTotal(s), Math.min(45, GUEST_CAP));
  const done = claimedStore(s);
  assert.equal(guestTotal(done), 0);
  assert.deepEqual(addActions(done, ['class'], 4).added, []);
  assert.equal(claimBody(done), null);
});

test('the claim carries names and the stored key, never numbers', () => {
  const s = addActions(emptyStore('key00000002'), ['quiz', 'class'], 1).store;
  assert.deepEqual(claimBody(s), { key: 'key00000002', actions: ['class', 'quiz'] });
  assert.equal(claimBody(emptyStore('key00000003')), null);
});

test('a stored copy is read defensively', () => {
  assert.deepEqual(parseStore(null, 'fresh000001'), emptyStore('fresh000001'));
  const p = parseStore({ actions: { class: 5, mint: 9, save: 'x' }, key: 'bad key!', done: 'yes' }, 'fresh000002');
  assert.deepEqual(p, { v: 1, actions: { class: 5 }, key: 'fresh000002' });
  assert.equal(parseStore({ actions: {}, key: 'kept0000001', done: true }, 'x').done, true);
});

test('a failed claim: retry on transient trouble, close on a refusal', () => {
  for (const s of [0, 401, 403, 404, 429, 500, 503]) assert.equal(afterClaimError(s), 'retry', String(s));
  for (const s of [400, 409]) assert.equal(afterClaimError(s), 'close', String(s));
});
