import assert from 'node:assert/strict';
import test from 'node:test';
import {
  checkPuts, checkSig, cleanDocChecks, daysLeft, doneOf, mergeChecks, oppItems, platonusShortcut, progressOf, setDeadline,
  startedLists, textKey, toggleItem, viewOfList, type DocCheck,
} from './logic';

const base = { title: { kk: 'Chevening', ru: 'Chevening' }, total: 4 };
const items = [{ key: 'passport' }, { key: 'essay' }, { key: 'refs' }, { key: 'diploma' }];

test('progress counts only ticks that are still items of the list', () => {
  assert.deepEqual(progressOf(items, []), { done: 0, total: 4, pct: 0 });
  assert.deepEqual(progressOf(items, ['passport', 'refs']), { done: 2, total: 4, pct: 50 });
  // a tick of an item the programme no longer asks for does not count
  assert.deepEqual(progressOf(items, ['passport', 'gone']), { done: 1, total: 4, pct: 25 });
  assert.deepEqual(progressOf(items, new Set(['passport', 'essay', 'refs'])), { done: 3, total: 4, pct: 75 });
  assert.deepEqual(progressOf([], ['x']), { done: 0, total: 0, pct: 0 });
});

test('days left are whole Almaty days; past is negative; no date is null', () => {
  assert.equal(daysLeft('2026-12-01', '2026-11-27'), 4);
  assert.equal(daysLeft('2026-11-27', '2026-11-27'), 0);
  assert.equal(daysLeft('2026-11-20', '2026-11-27'), -7);
  assert.equal(daysLeft('2027-03-01T00:00:00Z', '2027-02-27'), 2); // a date-time is cut to its day; February 2027 has 28 days
  assert.equal(daysLeft('2028-03-01', '2028-02-28'), 2); // leap year
  assert.equal(daysLeft(null, '2026-11-27'), null);
  assert.equal(daysLeft('', '2026-11-27'), null);
  assert.equal(daysLeft('2026-13-40', '2026-11-27'), null);
});

test('ticking creates the list on the first change, unticking keeps it, the date stays', () => {
  let l = toggleItem([], 'prog-sch-chevening', base, 'passport', true, 10);
  assert.deepEqual(l, [{ key: 'prog-sch-chevening', title: base.title, done: ['passport'], total: 4, deadline: '', at: 10 }]);
  l = setDeadline(l, 'prog-sch-chevening', base, '2027-01-15', 11);
  l = toggleItem(l, 'prog-sch-chevening', base, 'essay', true, 12);
  l = toggleItem(l, 'prog-sch-chevening', base, 'passport', false, 13);
  assert.equal(l.length, 1);
  assert.deepEqual(l[0].done, ['essay']);
  assert.equal(l[0].deadline, '2027-01-15');
  assert.equal(l[0].at, 13);
  assert.equal(setDeadline(l, 'prog-sch-chevening', base, 'bad', 14)[0].deadline, '');
});

test('free-text documents of a feed opportunity get stable keys; old index marks move onto them', () => {
  const docs = [{ kk: 'Түйіндеме', ru: 'Резюме' }, { kk: '  түйіндеме ', ru: 'x' }, { kk: 'Транскрипт', ru: 'Транскрипт' }, { kk: '', ru: '' }];
  const its = oppItems(docs);
  assert.equal(its.length, 2); // the duplicate and the empty line go
  assert.equal(its[0].key, textKey({ kk: 'Түйіндеме', ru: '' }));
  // a reorder keeps the keys
  assert.deepEqual(oppItems([docs[2], docs[0]]).map(i => i.key), [its[1].key, its[0].key]);
  // before the first tick the old {index: true} marks of the opportunity page count
  assert.deepEqual([...doneOf(undefined, its, { 1: true, 0: false, 9: true })], [its[1].key]);
  // once the list exists, only its own ticks count
  const c: DocCheck = { key: 'opp-o1', title: base.title, done: [its[0].key], total: 2, deadline: '', at: 1 };
  assert.deepEqual([...doneOf(c, its, { 1: true })], [its[0].key]);
});

test('stored lists are cleaned: junk keys, bad dates, duplicates and unknown item keys go', () => {
  const l = cleanDocChecks([
    { key: 'prog-sch-gks', title: { kk: 'GKS', ru: 'GKS' }, done: ['passport', 'passport', 'a b', 7], total: 3, deadline: '2027-02-30x', at: 5 },
    { key: 'prog-sch-gks', done: [] },
    { key: 'evil:1' }, null, 'x',
    { key: 'opp-adm-3', done: ['t1'], total: -2, at: -1 },
  ]);
  assert.deepEqual(l, [
    { key: 'prog-sch-gks', title: { kk: 'GKS', ru: 'GKS' }, done: ['passport'], total: 3, deadline: '', at: 5 },
    { key: 'opp-adm-3', title: { kk: '', ru: '' }, done: ['t1'], total: 0, deadline: '', at: 0 },
  ]);
  assert.deepEqual(cleanDocChecks(undefined), []);
});

test('device and server lists merge by the later change; a removed list does not come back', () => {
  const mk = (key: string, at: number, done: string[]): DocCheck => ({ key, title: base.title, done, total: 4, deadline: '', at });
  const local = [mk('prog-a', 10, ['x']), mk('prog-b', 30, ['y'])];
  const server = [mk('prog-a', 20, ['x', 'z']), mk('prog-b', 25, []), mk('prog-c', 5, ['q']), mk('prog-d', 7, [])];
  const m = mergeChecks(local, server, new Set(['prog-d']));
  assert.deepEqual(m.map(c => [c.key, c.at]), [['prog-a', 20], ['prog-b', 30], ['prog-c', 5]]);
  // what the server still needs: lists whose version it does not have
  const synced = { 'prog-a': checkSig(m[0]), 'prog-c': checkSig(m[2]) };
  assert.deepEqual(checkPuts(m, synced).map(c => c.key), ['prog-b']);
});

test('«Менің өтінімдерім» shows started lists, nearest upcoming date first', () => {
  const mk = (key: string, at: number, done: string[], deadline = ''): DocCheck => ({ key, title: base.title, done, total: 4, deadline, at });
  const rows = startedLists([
    mk('prog-none', 1, []), // not started: hidden
    mk('prog-late', 2, ['a'], '2026-11-01'), // passed
    mk('prog-far', 3, ['a'], '2027-01-10'),
    mk('prog-near', 4, [], '2026-12-01'), // a date alone counts as started
    mk('prog-nodate', 9, ['a']),
  ], '2026-11-27');
  assert.deepEqual(rows.map(r => [r.key, r.left]), [['prog-near', 4], ['prog-far', 44], ['prog-nodate', null], ['prog-late', -26]]);
  // the opportunity's own deadline is used when given
  const withOpp = startedLists([mk('opp-o1', 1, ['a'])], '2026-11-27', () => '2026-11-30');
  assert.equal(withOpp[0].left, 3);
});

test('list keys open their screens', () => {
  assert.equal(viewOfList('prog-sch-chevening'), 'prep:sch-chevening');
  assert.equal(viewOfList('opp-adm-3'), 'opp:adm-3');
});

test('Platonus shortcuts: the certificate of study and the transcript only', () => {
  assert.equal(platonusShortcut('study_cert'), 'study_cert');
  assert.equal(platonusShortcut('transcript_en'), 'transcript');
  assert.equal(platonusShortcut('passport'), null);
  // free text of a feed opportunity
  assert.equal(platonusShortcut(undefined, { kk: 'Транскрипт (ағылшынша)', ru: 'Транскрипт' }), 'transcript');
  assert.equal(platonusShortcut(undefined, { kk: 'Оқу орнынан анықтама', ru: 'Справка с места учёбы' }), 'study_cert');
  assert.equal(platonusShortcut(undefined, { kk: 'Түйіндеме', ru: 'Резюме' }), null);
  assert.equal(platonusShortcut(undefined, { kk: 'Медициналық анықтама', ru: 'Медицинская справка' }), null);
});
