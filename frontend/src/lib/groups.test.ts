import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  classesForDate, cleanMine, fromManual, groupDay, guessKind, joinLinks, nextOf, occurs, pollInput, pollShare, parseDay, parsePaste, parseTimes, repeatOn,
  weekParity, weekdayYmd, type GroupEntry, type Mine,
} from './groups';

test('week parity: the start week is numerator, weeks alternate both ways, across the year end and a leap day', () => {
  const cases: [string, string, 'num' | 'den'][] = [
    ['2026-09-01', '2026-08-31', 'num'], ['2026-09-01', '2026-09-06', 'num'], ['2026-09-01', '2026-09-07', 'den'],
    ['2026-09-01', '2026-08-30', 'den'], ['2026-09-01', '2026-08-17', 'num'], ['2026-09-06', '2026-08-31', 'num'],
    ['2026-09-01', '2026-12-28', 'den'], ['2026-09-01', '2027-01-03', 'den'], ['2026-09-01', '2027-01-04', 'num'],
    ['2027-01-12', '2027-01-05', 'den'], ['2027-01-12', '2026-12-28', 'num'], ['2028-02-28', '2028-02-29', 'num'], ['2028-02-28', '2028-03-06', 'den'],
  ];
  for (const [start, day, want] of cases) assert.equal(weekParity(start, day), want, `${start} ${day}`);
  assert.equal(weekdayYmd('2026-11-13'), 4); // Friday
  assert.equal(occurs({ wd: 4, parity: 'den' }, '2026-11-13', null), true); // unknown parity: every week
  assert.equal(occurs({ wd: 4, parity: 'den' }, '2026-11-13', '2026-09-01'), false);
  assert.equal(occurs({ wd: 3, parity: 'every' }, '2026-11-13', '2026-09-01'), false);
});

const E = (id: number, wd: number, t: string, subject: string, parity: GroupEntry['parity'] = 'every'): GroupEntry =>
  ({ id, group_id: 1, wd, t, end: t.replace(/^(\d\d)/, h => String(Number(h) + 1).padStart(2, '0')), subject, room: '305', teacher: 'T', kind: 'lecture', parity });

const mine: Mine = {
  groups: [{ id: 1, university: 'U', name: 'ВТ-21-1', join_code: 'ABCDEFGH', semester_start: '2026-09-01', role: 'member', members: 20 }],
  entries: [E(1, 4, '10:00', 'Математика'), E(2, 4, '08:00', 'Физика', 'num'), E(3, 4, '08:00', 'Химия', 'den')],
  overrides: [
    { entry_id: 1, group_id: 1, date: '2026-11-13', cancelled: false, room: '412', t: null, end: null, note: null },
    { entry_id: 2, group_id: 1, date: '2026-11-13', cancelled: true, room: null, t: null, end: null, note: 'ауырып қалды' },
    { entry_id: 1, group_id: 1, date: '2026-11-20', cancelled: false, room: null, t: '11:30', end: '12:50', note: null },
  ],
  broadcasts: [], today: '2026-11-13',
};

test('override precedence: the date\'s override replaces room / time; cancelled stays listed; other dates untouched', () => {
  const fri = groupDay(mine, '2026-11-13');
  assert.deepEqual(fri.map(o => [o.subject, o.room, o.t, o.cancelled, o.changed]), [['Физика', '305', '08:00', true, true], ['Математика', '412', '10:00', false, true]]);
  const next = groupDay(mine, '2026-11-20');
  assert.deepEqual(next.map(o => [o.subject, o.room, o.t, o.end]), [['Химия', '305', '08:00', '09:00'], ['Математика', '305', '11:30', '12:50']]);
  assert.equal(groupDay(mine, '2026-11-27').find(o => o.subject === 'Математика')?.changed, false);
  assert.deepEqual(groupDay({ ...mine, groups: [] }, '2026-11-13'), []); // entries of a group the student left
});

test('the group and the own timetable merge; the same class is shown once; cancelled classes are not «next»', () => {
  const own = [
    { id: 'a', name: 'математика', wd: 4, t: '10:00', end: '11:20', room: '1', kind: '' },
    { id: 'b', name: 'Ағылшын', wd: 4, t: '13:00', end: '14:20', room: '2', kind: 'Практика' },
    { id: 'c', name: 'Other day', wd: 3, t: '13:00', end: '14:20', room: '2', kind: '' },
  ];
  const day = classesForDate(own, mine, '2026-11-13');
  assert.deepEqual(day.map(c => c.name), ['Физика', 'Математика', 'Ағылшын']);
  assert.equal(day[1].room, '412');
  assert.equal(nextOf(day, 7 * 60)?.name, 'Математика'); // Physics is cancelled
  assert.equal(nextOf(day, 12 * 60)?.name, 'Ағылшын');
  assert.equal(nextOf(day, 15 * 60), null);
  assert.deepEqual(classesForDate(own, null, '2026-11-13').map(c => c.name), ['математика', 'Ағылшын']);
});

test('paste / CSV import: tabs, semicolons, quotes, a header, bad lines reported', () => {
  const text = 'Күн\tУақыт\tПән\n' +
    'Дүйсенбі\t8:00-9:20\tМатематика\t305\tАхметов\tДәріс\n' +
    'Пт;10.00–11.20;Физика;2-214;;Лаб;знам\n' +
    'wed,13:00,"Тарих, Қазақстан",101,,практика,числ\n' +
    'Funday\t10:00\tX\n' +
    '\n';
  const { rows, errors } = parsePaste(text);
  assert.deepEqual(rows.map(r => [r.wd, r.t, r.end, r.subject, r.room, r.kind, r.parity]), [
    [0, '08:00', '09:20', 'Математика', '305', 'lecture', 'every'],
    [4, '10:00', '11:20', 'Физика', '2-214', 'lab', 'den'],
    [2, '13:00', '14:20', 'Тарих, Қазақстан', '101', 'practice', 'num'],
  ]);
  assert.deepEqual(errors, [5]);
  assert.deepEqual(parseTimes('10:00'), ['10:00', '11:20']);
  assert.equal(parseTimes('11:00-10:00'), null);
  assert.equal(parseDay('Сенбі'), 5);
  assert.equal(guessKind('Зертханалық'), 'lab');
});

test('own timetable to group rows, repeat on days, join links, cleaning cached data', () => {
  const rows = fromManual([{ id: 'a', name: 'Физика', wd: 1, t: '09:00', end: '09:50', room: '1', kind: 'Семинар' }]);
  assert.deepEqual(rows, [{ wd: 1, t: '09:00', end: '09:50', subject: 'Физика', room: '1', teacher: '', kind: 'practice', parity: 'every' }]);
  assert.deepEqual(repeatOn(rows[0], [1, 3, 4, 9]).map(r => r.wd), [3, 4]);
  assert.deepEqual(joinLinks('ABCDEFGH', 'https://siva.kz', 'siva_bot'), { web: 'https://siva.kz/group?join=ABCDEFGH', tg: 'https://t.me/siva_bot?start=group_ABCDEFGH' });
  assert.equal(joinLinks('ABCDEFGH', 'https://siva.kz', '').tg, null);
  const c = cleanMine({ groups: [mine.groups[0], { id: 'x' }], entries: [...mine.entries, { id: 9, wd: 1, t: '8:00' }], overrides: 'junk', broadcasts: null });
  assert.equal(c.groups.length, 1);
  assert.equal(c.entries.length, 3);
  assert.deepEqual(c.overrides, []);
  assert.deepEqual(cleanMine(null).groups, []);
});

test('poll input: the same rules as the server (question, 2–6 different options, closing day ≤ 60 days ahead)', () => {
  const today = '2026-11-14';
  assert.deepEqual(pollInput('  Қашан  жиналамыз? ', [' Дс ', '', 'Сс'], '2026-11-20', today), { question: 'Қашан жиналамыз?', options: ['Дс', 'Сс'], closes_on: '2026-11-20' });
  assert.equal(pollInput('', ['a', 'b'], '2026-11-20', today), 'question');
  assert.equal(pollInput('q'.repeat(201), ['a', 'b'], '2026-11-20', today), 'question');
  assert.equal(pollInput('q', ['a'], '2026-11-20', today), 'options');
  assert.equal(pollInput('q', ['a', 'A'], '2026-11-20', today), 'options');
  assert.equal(pollInput('q', ['1', '2', '3', '4', '5', '6', '7'], '2026-11-20', today), 'options');
  assert.equal(pollInput('q', ['a', 'b'.repeat(81)], '2026-11-20', today), 'options');
  assert.equal(pollInput('q', ['a', 'b'], '2026-11-13', today), 'date');
  assert.equal(pollInput('q', ['a', 'b'], '2027-01-14', today), 'date');
  assert.notEqual(pollInput('q', ['a', 'b'], '2027-01-13', today), 'date');
  assert.notEqual(pollInput('q', ['a', 'b'], today, today), 'date');
});

test('poll share: whole percent, 0 without votes or results', () => {
  assert.equal(pollShare(1, 3), 33);
  assert.equal(pollShare(2, 3), 67);
  assert.equal(pollShare(0, 3), 0);
  assert.equal(pollShare(null, null), 0);
});
