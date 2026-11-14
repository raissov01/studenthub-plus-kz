import { test } from 'node:test';
import assert from 'node:assert/strict';
import { attemptsLeft, dueInput, hwTaskId, isHomeworkTask, mergeHomework, type Homework } from './quizhw';
import { reminderOf } from './assignments';
import type { OwnDeadline } from './calendar';

const hw = (p: Partial<Homework> = {}): Homework => ({
  id: 7, code: 'ABCDEFGHJK', title: 'Биология: жасуша', subject: 'Биология', note: '', dueAt: '2026-11-20T18:00:00Z',
  maxAttempts: 2, groupId: 3, groupName: 'ВТ-21-1', questionCount: 5, timePerQuestion: 30, shuffle: true, closed: false,
  isOwner: false, attemptsUsed: 0, bestPercentage: null, createdAt: '2026-11-14T00:00:00Z', ...p,
});
const subjects = [{ id: 'bio', names: ['Биология'] }, { id: 'math', names: ['Математика'] }];
const NOW = Date.parse('2026-11-14T10:00:00+05:00');
const ORIGIN = 'https://siva.example';

test('due input: Almaty date + time → RFC 3339 with +05:00; malformed → empty', () => {
  assert.equal(dueInput('2026-11-20', '23:59'), '2026-11-20T23:59:00+05:00');
  assert.equal(dueInput('2026-11-20', '24:00'), '');
  assert.equal(dueInput('20.11.2026', '10:00'), '');
  assert.equal(dueInput('2026-11-20', ''), '');
});

test('attempts left: never negative, 0 once closed', () => {
  assert.equal(attemptsLeft({ maxAttempts: 2, attemptsUsed: 0, closed: false }), 2);
  assert.equal(attemptsLeft({ maxAttempts: 2, attemptsUsed: 3, closed: false }), 0);
  assert.equal(attemptsLeft({ maxAttempts: 2, attemptsUsed: 0, closed: true }), 0);
});

test('new homework becomes an assignment: Almaty due moment, subject, link, reminders on', () => {
  const out = mergeHomework([], [hw()], subjects, NOW, ORIGIN)!;
  assert.equal(out.length, 1);
  const d = out[0];
  assert.equal(d.id, hwTaskId(7));
  assert.ok(isHomeworkTask(d));
  assert.equal(d.date, '2026-11-20');
  assert.equal(d.time, '23:00'); // 18:00 UTC = 23:00 Almaty
  assert.equal(d.subject, 'bio');
  assert.equal(d.link, `${ORIGIN}/quiz/hw/ABCDEFGHJK`);
  assert.equal(d.status, 'todo');
  assert.equal(d.color, 0);
  assert.equal(d.note, 'ВТ-21-1');
  // it is an ordinary assignment: the server reminder copy follows
  assert.equal(reminderOf(d, NOW)?.key, 'qhw-7');
});

test('merge keeps the student\'s status and priority, takes title / due from the server, marks submitted after an attempt', () => {
  const first = mergeHomework([], [hw()], subjects, NOW, ORIGIN)!;
  first[0].prio = 'high';
  first[0].status = 'doing';
  assert.equal(mergeHomework(first, [hw()], subjects, NOW, ORIGIN), null, 'nothing changed');
  const moved = mergeHomework(first, [hw({ dueAt: '2026-11-21T18:00:00Z', title: 'Жаңа атау' })], subjects, NOW, ORIGIN)!;
  assert.equal(moved[0].date, '2026-11-21');
  assert.equal(moved[0].title, 'Жаңа атау');
  assert.equal(moved[0].prio, 'high');
  assert.equal(moved[0].status, 'doing');
  const done = mergeHomework(moved, [hw({ dueAt: '2026-11-21T18:00:00Z', title: 'Жаңа атау', attemptsUsed: 1 })], subjects, NOW + 1, ORIGIN)!;
  assert.equal(done[0].status, 'submitted');
  assert.equal(done[0].done, NOW + 1);
  // graded by the student stays graded
  done[0].status = 'graded';
  assert.equal(mergeHomework(done, [hw({ dueAt: '2026-11-21T18:00:00Z', title: 'Жаңа атау', attemptsUsed: 2 })], subjects, NOW, ORIGIN), null);
});

test('withdrawn homework leaves the list while open; own deadlines and finished homework stay', () => {
  const own: OwnDeadline = { ...mergeHomework([], [hw()], subjects, NOW, ORIGIN)![0], id: 'own-1', link: '' };
  const list = [own, ...mergeHomework([], [hw(), hw({ id: 8, code: 'BCDEFGHJKL' })], subjects, NOW, ORIGIN)!];
  list[2].status = 'submitted';
  list[2].done = NOW;
  const out = mergeHomework(list, [], subjects, NOW, ORIGIN)!;
  assert.deepEqual(out.map(d => d.id), ['own-1', 'qhw-8']);
  // the owner's own homework and malformed rows never become assignments
  assert.equal(mergeHomework([], [hw({ isOwner: true }), hw({ id: 9, dueAt: 'nope' })], subjects, NOW, ORIGIN), null);
});
