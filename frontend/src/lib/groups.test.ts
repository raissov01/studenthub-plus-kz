import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  catalogMatches, catalogTree, classesForDate, cleanMine, cleanSubgroup, ddmm, entryTitle, officialName, pickedSubgroup, subgroupLabel, officialWeek, type CatalogGroup, type Official, fromManual, groupDay, guessKind, joinLinks, nextOf, occurs, pollInput, pollShare, parseDay, parsePaste, parseTimes, repeatOn,
  packSnapshot, readSnapshot, snapshotFor,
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

/* ---------- the official KATU timetable ---------- */

const OFF: Official = {
  group_id: 9, code: '06-057-26-01', base_code: '06-057-26-01', institute: 'Институт бизнеса', course: 1, programme: 'В057', lang: 'kk',
  valid_from: '2026-09-01', valid_to: '2026-12-12', updated_at: '2026-11-20', checked_at: '2026-11-27',
  source_url: 'https://kazatu.edu.kz/x.zip', stale: false, active: true, auto: true, notify: false,
};
const withOfficial = (): Mine => ({
  groups: [{ id: 9, university: 'Институт бизнеса', name: '06-057-26-01', join_code: '', semester_start: null, role: 'official', members: 0 }],
  entries: [
    { id: 91, group_id: 9, wd: 4, t: '08:00', end: '09:50', subject: 'Алгоритмдер', room: '2405', teacher: 'Оқытушы 1', kind: 'lab', parity: 'every' },
    { id: 92, group_id: 9, wd: 4, t: '12:00', end: '12:50', subject: 'Шетел тілі', room: '3110', teacher: '', kind: 'practice', parity: 'every' },
  ],
  overrides: [], broadcasts: [], today: '2026-11-13', official: OFF,
});

test('official classes: shown with the flag; an own entry that overlaps wins, a non-overlapping one does not hide it', () => {
  const m = cleanMine(JSON.parse(JSON.stringify(withOfficial())));
  assert.equal(m.official?.code, '06-057-26-01');
  let day = classesForDate([], m, '2026-11-13');
  assert.deepEqual(day.map(c => [c.t, c.official]), [['08:00', true], ['12:00', true]]);
  // own «Алгоритмы» 09:00–10:20 overlaps the official 08:00–09:50: the own entry stays, the official one goes
  day = classesForDate([{ id: 'o1', wd: 4, t: '09:00', end: '10:20', name: 'Алгоритмы', room: '', kind: '' }], m, '2026-11-13');
  assert.deepEqual(day.map(c => [c.t, c.name, !!c.official]), [['09:00', 'Алгоритмы', false], ['12:00', 'Шетел тілі', true]]);
  // own entry on another weekday: both official classes stay
  assert.equal(classesForDate([{ id: 'o2', wd: 3, t: '08:00', end: '09:00', name: 'X', room: '', kind: '' }], m, '2026-11-13').length, 2);
  assert.deepEqual(officialWeek(m).map(e => e.id), [91, 92]);
  assert.deepEqual(officialWeek(EMPTY_LIKE), []);
});
const EMPTY_LIKE: Mine = { groups: [], entries: [], overrides: [], broadcasts: [], today: '' };

test('official helpers: dates, names, the picker tree and Platonus matches', () => {
  assert.equal(ddmm('2026-11-20'), '20.11');
  assert.equal(ddmm(null), '');
  assert.equal(officialName('06-057-26-01'), '06-057-26-01');
  assert.equal(officialName('01-077-23-01 а'), '01-077-23-01 · а');
  assert.equal(officialName('02-076-24-29 ru', l => (l === 'ru' ? 'орыс тобы' : l)), '02-076-24-29 · орыс тобы');
  const list: CatalogGroup[] = [
    { group_id: 1, code: '06-057-26-02', institute: 'Б', course: 1, programme: '', lang: 'kk', stale: false },
    { group_id: 2, code: '06-057-26-01', institute: 'Б', course: 1, programme: '', lang: 'kk', stale: false },
    { group_id: 3, code: '06-057-23-01', institute: 'Б', course: 4, programme: '', lang: 'ru', stale: false },
    { group_id: 4, code: '01-077-23-01 а', institute: 'А', course: null, programme: '', lang: 'ru', stale: false },
    { group_id: 5, code: '01-077-23-01 б', institute: 'А', course: null, programme: '', lang: 'ru', stale: false },
  ];
  const tree = catalogTree(list);
  assert.deepEqual(tree.map(t => t.institute), ['А', 'Б']);
  assert.deepEqual(tree[1].courses.map(c => c.course), [1, 4]);
  assert.deepEqual(tree[1].courses[0].groups.map(g => g.code), ['06-057-26-01', '06-057-26-02']);
  assert.deepEqual(catalogMatches(list, '01-077-23-01').map(g => g.group_id), [4, 5]);
  assert.deepEqual(catalogMatches(list, ''), []);
});

/* ---------- subgroups (backend/internal/groups/subgroup.go filters; the client tags and offers the chooser) ---------- */

test('subgroup labels and titles: A/B are written in Cyrillic as on the sheets, a plain class has no tag', () => {
  assert.deepEqual(['A', 'B', 'C', '1', '2'].map(subgroupLabel), ['А', 'Б', 'В', '1', '2']);
  assert.equal(entryTitle({ subject: 'Python тілінде программалау' }), 'Python тілінде программалау');
  assert.equal(entryTitle({ subject: 'Python тілінде программалау', subgroup: 'A' }), 'Python тілінде программалау (А)');
});

test('a class that stays without a choice reaches «Бүгін» tagged; one the choice kept is plain', () => {
  const off = { ...OFF, group_id: 9 };
  const entry = (id: number, subject: string, subgroup?: string): GroupEntry => ({ ...E(id, 4, '08:00', subject), group_id: 9, ...(subgroup ? { subgroup } : {}) });
  const m: Mine = { ...withOfficial(), entries: [entry(1, 'Python', 'A'), entry(2, 'Python', 'B'), entry(3, 'Физика')], official: off };
  assert.deepEqual(classesForDate([], m, '2026-11-13').map(c => c.name), ['Python (А)', 'Python (Б)', 'Физика']);
  const chosen: Mine = { ...m, entries: [entry(1, 'Python'), entry(3, 'Физика')] };
  assert.deepEqual(classesForDate([], chosen, '2026-11-13').map(c => c.name), ['Python', 'Физика']);
});

test('cleanSubgroup: a cached answer from before the field existed, or a broken one, never breaks the screen', () => {
  assert.equal(cleanSubgroup(undefined), null);
  assert.equal(cleanSubgroup({ options: [] }), null);
  assert.equal(cleanSubgroup('x'), null);
  const info = cleanSubgroup({ options: ['A', 'B', 3], subjects: [{ key: 'py', name: 'Python', subs: ['A', 'B'] }, { key: 1 }, null], choice: { all: 'A', subjects: { py: 'B', bad: 7, empty: '' } } });
  assert.deepEqual(info, { options: ['A', 'B'], subjects: [{ key: 'py', name: 'Python', subs: ['A', 'B'] }], choice: { all: 'A', subjects: { py: 'B' } } });
  assert.equal(pickedSubgroup(info!, 'py'), 'B');
  assert.equal(pickedSubgroup(info!, 'other'), 'A');
  assert.equal(pickedSubgroup(info!), 'A');
  assert.equal(pickedSubgroup(cleanSubgroup({ options: ['A'] })!, 'py'), '');
  const m = cleanMine({ groups: [], entries: [], overrides: [], broadcasts: [], today: '', official: { ...OFF, group_id: 9, subgroup: { options: ['A', 'B'], subjects: [], choice: { all: '', subjects: {} } } } });
  assert.deepEqual(m.official?.subgroup?.options, ['A', 'B']);
  assert.equal(cleanMine({ groups: [], entries: [], overrides: [], broadcasts: [], today: '', official: { ...OFF, group_id: 9 } }).official?.subgroup, null);
});

test('device copy of the groups: the owner and the date are kept, an old copy is still read, another account never sees it', () => {
  const snap = packSnapshot(mine, 701, 1_700_000_000_000);
  assert.equal(snap.uid, 701);
  const back = readSnapshot(JSON.parse(JSON.stringify(snap)));
  assert.ok(back);
  assert.equal(back.uid, 701);
  assert.equal(back.savedAt, 1_700_000_000_000);
  assert.deepEqual(back.mine.groups, mine.groups);
  assert.ok(snapshotFor(back.uid, 701));
  assert.ok(!snapshotFor(back.uid, 702), 'another account');
  // the first format: the bare answer, no owner and no date
  const old = readSnapshot(JSON.parse(JSON.stringify(mine)));
  assert.ok(old);
  assert.equal(old.uid, null);
  assert.equal(old.savedAt, null);
  assert.equal(old.mine.entries.length, mine.entries.length);
  assert.ok(snapshotFor(old.uid, 702), 'an unowned copy is read until the first fresh answer replaces it');
  // junk
  assert.equal(readSnapshot(null), null);
  assert.equal(readSnapshot('x'), null);
  assert.equal(readSnapshot({ v: 2, uid: 5 }), null);
  assert.equal(readSnapshot({ foo: 1 }), null);
  assert.equal(readSnapshot({ v: 2, uid: -3, savedAt: 'x', mine: {} })?.uid, null);
});
