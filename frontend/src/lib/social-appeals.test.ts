/* The admins' appeals screen: request bodies, links, the item's state, report reasons and the decision's outcome.
   Run: npx tsx --test src/lib/social-appeals.test.ts */
import assert from 'node:assert/strict';
import test from 'node:test';
import {
  APPEAL_NOTE_MAX, appealLink, appealTime, appealsPath, canReverse, decisionBody, decisionOutcome, decisionPath, itemState, reasonCounts, withoutAppeal, type AdminAppeal,
} from './social-appeals';

const base: AdminAppeal = {
  id: 7, target: 'post', item_id: 'p1', post_id: 'p1', title: 'Тақырып', body: 'Мәтін', status: 'pending', mod_reason: 'bullying',
  removed_by_admin: false, hold_reason: 'reports', deleted: false, note: 'Әзіл еді', author_user_id: 3, author_name: 'Аружан Тестова',
  reports: 2, reasons: { bullying: 1, spam: 1 }, notes: [], created_at: '2026-12-04T08:00:00Z', appeal_status: 'open',
  decided_at: null, decided_by_name: null, decision_note: null,
};

test('paths and the request body', () => {
  assert.equal(appealsPath('open'), '/api/admin/social/appeals?status=open');
  assert.equal(appealsPath('decided'), '/api/admin/social/appeals?status=decided');
  assert.equal(decisionPath(12), '/api/admin/social/appeals/12/decision');
  assert.deepEqual(decisionBody('uphold', '   '), { action: 'uphold' });
  assert.deepEqual(decisionBody('reverse', '  Ереже бұзылмаған \n'), { action: 'reverse', note: 'Ереже бұзылмаған' });
  // cut by characters, not UTF-16 units (Kazakh letters and emoji stay whole)
  assert.equal(Array.from(decisionBody('uphold', 'ә'.repeat(APPEAL_NOTE_MAX + 20)).note!).length, APPEAL_NOTE_MAX);
});

test('the link opens the post, scrolled to a comment', () => {
  assert.equal(appealLink(base), '/feed?id=p1');
  assert.equal(appealLink({ target: 'comment', post_id: 'p1', item_id: 'c9' }), '/feed?id=p1#c-c9');
});

test('the item state and whether it can be published again', () => {
  assert.equal(itemState(base), 'hidden');
  assert.equal(itemState({ ...base, status: 'removed' }), 'removed');
  assert.equal(itemState({ ...base, status: 'removed', removed_by_admin: true }), 'removed_admin');
  assert.equal(itemState({ ...base, status: 'published' }), 'published');
  assert.equal(itemState({ ...base, status: 'removed', deleted: true }), 'deleted');
  assert.equal(canReverse(base), true);
  assert.equal(canReverse({ ...base, deleted: true }), false);
  assert.equal(canReverse({ ...base, appeal_status: 'upheld' }), false);
});

test('report reasons: most first, then the sheet order, zeros dropped', () => {
  assert.deepEqual(reasonCounts({ spam: 1, bullying: 3, other: 0, abuse: 1 }), [['bullying', 3], ['spam', 1], ['abuse', 1]]);
  assert.deepEqual(reasonCounts({}), []);
});

test('the outcome of a decision and the open list after it', () => {
  assert.equal(decisionOutcome({ status: 'reversed', item_status: 'published' }, 'removed'), 'restored');
  assert.equal(decisionOutcome({ status: 'upheld', item_status: 'removed' }, 'pending'), 'removed');
  assert.equal(decisionOutcome({ status: 'upheld', item_status: 'removed' }, 'removed'), 'kept_removed');
  assert.deepEqual(withoutAppeal([base, { ...base, id: 8 }], 7).map(a => a.id), [8]);
});

test('times in Kazakhstan time', () => {
  assert.equal(appealTime('2026-12-04T08:05:00Z'), '2026-12-04 13:05');
  assert.equal(appealTime('2026-12-04T22:30:00Z'), '2026-12-05 03:30');
  assert.equal(appealTime(null), '');
  assert.equal(appealTime('жоқ'), '');
});
