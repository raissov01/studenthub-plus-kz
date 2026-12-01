import assert from 'node:assert/strict';
import test from 'node:test';
import { freshMarks, isPersonal, MARKS_KEY, onToday, pinnedReminder, readSeenMarks, remindedDeadlines, writeSeenMarks, type DatedItem } from './today';

const it = (key: string, kind: DatedItem['kind'], date: string, extra: Partial<DatedItem> = {}): DatedItem => ({ key, kind, date, done: 0, ...extra });

test('«Бүгін»: own items always, catalogue items only when the student asked for a reminder', () => {
  assert.ok(isPersonal(it('own:1', 'own', '2026-11-24')));
  assert.ok(isPersonal(it('exam:1', 'exam', '2026-11-24')));
  assert.ok(isPersonal(it('follow:job:1', 'job', '2026-11-24')));
  assert.ok(isPersonal(it('gb:3', 'event', '2026-11-24')));
  assert.ok(!isPersonal(it('opp:1', 'opp', '2026-11-24')));
  assert.ok(!onToday(it('opp:1', 'opp', '2026-11-24'), pinnedReminder), 'the catalogue is not shown');
  assert.ok(onToday(it('opp:1', 'opp', '2026-11-24', { pin: {} }), pinnedReminder), 'pinned = reminded');
  assert.ok(onToday(it('opp:1', 'opp', '2026-11-24')), 'default: calItems filtered the catalogue already');
  assert.ok(onToday(it('job:2', 'job', '2026-11-24'), x => x.key === 'job:2'), 'a reminder source can be plugged in');
});

test('remindedDeadlines: own items within 7 days, reminded ones until the deadline, overdue own first, done and classes left out, at most 5', () => {
  const today = '2026-11-23';
  const list = [
    it('opp:a', 'opp', '2026-11-25'),
    it('opp:b', 'opp', '2026-11-26', { pin: {} }),
    it('own:late', 'own', '2026-11-20'),
    it('own:far', 'own', '2026-12-10'),
    it('own:done', 'own', '2026-11-24', { done: 1 }),
    it('class:x', 'class', '2026-11-23'),
    it('exam:1', 'exam', '2026-11-30'),
    it('job:old', 'job', '2026-11-20', { pin: {} }),
    it('opp:far', 'opp', '2026-12-20', { pin: {} }),
  ];
  // a reminded catalogue item stays until its deadline (the student asked); own items only within the week
  assert.deepEqual(remindedDeadlines(list, { today, reminded: pinnedReminder }).map(x => x.key), ['own:late', 'opp:b', 'exam:1', 'opp:far']);
  assert.deepEqual(remindedDeadlines(list, { today, reminded: () => false }).map(x => x.key), ['own:late', 'exam:1']);
  const many = Array.from({ length: 9 }, (_, i) => it('own:' + i, 'own', '2026-11-2' + (4 + (i % 5))));
  assert.equal(remindedDeadlines(many, { today }).length, 5);
});

function mem() {
  const m = new Map<string, string>();
  return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => { m.set(k, v); } };
}

test('new Platonus marks: nothing is new before a baseline, then only what differs from what was seen', () => {
  const rows = [{ name: 'Экология', mark: 'A' }, { name: 'Физика', mark: '70' }];
  const ls = mem();
  assert.equal(readSeenMarks(ls, 7), null);
  assert.deepEqual(freshMarks(rows, null), [], 'first look: no mark is called new');
  writeSeenMarks(ls, 7, rows);
  assert.deepEqual(freshMarks(rows, readSeenMarks(ls, 7)), []);
  const later = [{ name: 'Экология', mark: 'A' }, { name: 'Физика', mark: '85' }, { name: 'Химия', mark: 'B' }];
  assert.deepEqual(freshMarks(later, readSeenMarks(ls, 7)).map(r => r.name), ['Физика', 'Химия']);
  assert.equal(readSeenMarks(ls, 8), null, 'another account has its own baseline');
  writeSeenMarks(ls, 7, later);
  assert.deepEqual(freshMarks(later, readSeenMarks(ls, 7)), [], 'seen marks are not new again');
});

test('seen marks: damaged or unavailable storage means nothing is new', () => {
  const bad = { getItem: () => '{oops', setItem: () => { throw new Error('quota'); } };
  assert.equal(readSeenMarks(bad, 1), null);
  assert.doesNotThrow(() => writeSeenMarks(bad, 1, [{ name: 'a', mark: 'A' }]));
  assert.equal(readSeenMarks(null, 1), null);
  const ls = mem();
  ls.setItem(MARKS_KEY, JSON.stringify({ uid: 1, marks: { a: 5, b: 'B' } }));
  assert.deepEqual(readSeenMarks(ls, 1), { b: 'B' });
});
