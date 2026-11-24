import assert from 'node:assert/strict';
import test from 'node:test';
import { isPersonal, onToday, pinnedReminder, remindedDeadlines, type DatedItem } from './today';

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
