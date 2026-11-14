import { test } from 'node:test';
import assert from 'node:assert/strict';
import { csvHref, fmtCell, fmtHours, fmtRate, HIDDEN, isEmpty, lastFull, num, rowShare, shortDay, weekBars, type Dashboard, type Week } from './deandash';

const wk = (start: string, active: Week['active'], partial = false): Week =>
  ({ start, partial, active, planners: 0, newStudents: 0, groups: 0, announcements: 0, applications: 0 });

test('a suppressed cell never becomes a number', () => {
  assert.equal(num(HIDDEN), null);
  assert.equal(num(0), 0);
  assert.equal(fmtCell(HIDDEN), '< 5');
  assert.equal(fmtCell(1234), (1234).toLocaleString('ru-RU'));
});

test('rates: shown, hidden, nobody', () => {
  assert.equal(fmtRate({ num: 6, den: 12, rate: 50 }), '50%');
  assert.equal(fmtRate({ num: 5, den: 12, rate: 41.7 }), '41.7%');
  assert.equal(fmtRate({ num: HIDDEN, den: 20, rate: null }), '< 5');
  assert.equal(fmtRate({ num: 0, den: 0, rate: null }), '—');
  assert.equal(fmtHours(null), null);
  assert.equal(fmtHours(2), '2');
  assert.equal(fmtHours(2.25), '2.3');
});

test('week bars: suppressed and zero weeks are stubs, the tallest is 100', () => {
  const b = weekBars([wk('2026-11-02', 40), wk('2026-11-09', HIDDEN, true), wk('2026-10-26', 0), wk('2026-10-19', 1)], w => w.active);
  assert.deepEqual(b.map(x => x.h), [100, 0, 0, 3]);
  assert.equal(b[1].cell, HIDDEN);
  assert.equal(b[1].partial, true);
  assert.deepEqual(weekBars([], w => w.active), []);
});

test('breakdown share only from two visible numbers', () => {
  assert.equal(rowShare({ key: 'agro', students: 40, active: 30, planners: 20 }), 50);
  assert.equal(rowShare({ key: 'other', students: 12, active: 10, planners: HIDDEN }), null);
  assert.equal(rowShare({ key: 'x', students: 0, active: 0, planners: 0 }), null);
  assert.equal(rowShare({ key: 'agro', students: 40, active: 30, planners: 20 }, 'active'), 75);
});

test('helpers', () => {
  assert.equal(shortDay('2026-11-09'), '09.11');
  assert.equal(lastFull([wk('2026-11-02', 5), wk('2026-11-09', 5, true)])?.start, '2026-11-02');
  assert.equal(lastFull([wk('2026-11-09', 5, true)]), null);
  assert.equal(csvHref('Сейфуллин университеті', 8), '/api/console/university/dashboard.csv?university=%D0%A1%D0%B5%D0%B9%D1%84%D1%83%D0%BB%D0%BB%D0%B8%D0%BD+%D1%83%D0%BD%D0%B8%D0%B2%D0%B5%D1%80%D1%81%D0%B8%D1%82%D0%B5%D1%82%D1%96&weeks=8');
  assert.equal(csvHref('', 4), '/api/console/university/dashboard.csv?weeks=4');
  const share = { num: 0, den: 0, rate: null };
  const d = {
    university: 'U', weeks: 8, from: '', today: '', minGroup: 5, students: 0, weekly: [],
    engagement: { active: share, planners: share, newStudents: 0, day1: share, day7: share, byFaculty: [], byCourse: [] },
    groups: { total: 0, created: 0, withTimetable: share, announcements: 0, announcementsPerWeek: null, members: share, verified: share },
    docreq: null,
    voice: { surveys: [], responses: share, feedback: { tickets: 0, onTime: share, overdue: 0, medianHoursToReply: null, wellbeingRequests: 0 } },
    careers: { applications: 0, applicants: 0, responded14: share, fairVisits: 0, fairVisitors: 0 },
  } satisfies Dashboard;
  assert.equal(isEmpty(d), true);
  assert.equal(isEmpty({ ...d, students: HIDDEN }), false);
});
