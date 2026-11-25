/* Run: npx tsx --test src/lib/gradebook.test.ts */
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { absences, averageRating, band, cellOf, currentResult, mark, nextBoundary, teacherLine, termParts, totalAbsences, weekStrip } from './gradebook';
import type { GradeSubject } from './platonus-view';

const sub = (p: Partial<GradeSubject>): GradeSubject => ({ name: 'X', groups: [], tk1: '', rk1: '', r1: '', tk2: '', rk2: '', r2: '', admission: '', finalControl: '', finalPercent: '', finalLetter: '', coursework: '', practice: '', research: '', columns: {}, ...p });
const grp = (weeks: Record<string, string>, extra: Partial<{ code: string; teacher: string }> = {}) => ({ code: '', teacher: '', tk1: '', tk2: '', weeks, ...extra });

test('band: the edges belong to the higher band', () => {
  assert.equal(band(100), 'a'); assert.equal(band(90), 'a'); assert.equal(band(89.9), 'b');
  assert.equal(band(75), 'b'); assert.equal(band(74.9), 'c'); assert.equal(band(50), 'c'); assert.equal(band(49.9), 'd'); assert.equal(band(0), 'd');
});

test('mark: plain numbers only', () => {
  assert.equal(mark('90.0'), 90); assert.equal(mark('80,67'), 80.67); assert.equal(mark('н.п.'), null);
  assert.equal(mark('недоп.'), null); assert.equal(mark(''), null); assert.equal(mark('101'), null); assert.equal(mark(undefined), null);
});

test('cells: number / н.п. / н / empty / other text', () => {
  assert.deepEqual(cellOf(6, '90'), { week: 6, kind: 'num', value: 90, raw: '90' });
  assert.equal(cellOf(1, 'н.п.').kind, 'np');
  assert.equal(cellOf(1, 'Н').kind, 'abs');
  assert.equal(cellOf(1, '').kind, 'empty');
  assert.equal(cellOf(1, undefined).kind, 'empty');
  assert.equal(cellOf(1, 'зачёт').kind, 'text');
});

test('week strip: 15 weeks, a number wins over «н» over «н.п.» across groups, empty stays empty', () => {
  const strip = weekStrip([grp({ '1': 'н.п.', '2': 'н', '3': '85', '4': 'н.п.' }), grp({ '1': 'н.п.', '2': '70', '3': 'н', '4': 'н' })]);
  assert.equal(strip.length, 15);
  assert.deepEqual(strip.slice(0, 4).map(c => [c.kind, c.value]), [['np', null], ['num', 70], ['num', 85], ['abs', null]]);
  assert.ok(strip.slice(4).every(c => c.kind === 'empty'));
  assert.equal(weekStrip([]).length, 15);
});

test('absences counts every «н» of every group', () => {
  assert.equal(absences([grp({ '1': 'н', '2': '90', '3': 'н' }), grp({ '1': 'н', '2': 'н.п.' })]), 3);
  assert.equal(totalAbsences([sub({ groups: [grp({ '1': 'н' })] }), sub({ groups: [grp({ '5': 'н', '6': 'н' })] })]), 3);
  assert.equal(absences([]), 0);
});

test('current result: final once the exam is in, otherwise the latest rating', () => {
  assert.deepEqual(currentResult(sub({ r1: '85', r2: '', finalControl: '', finalPercent: '0', finalLetter: 'F' })), { kind: 'rating', label: 'Р1', value: 85 });
  assert.deepEqual(currentResult(sub({ r1: '85', r2: '70.5' })), { kind: 'rating', label: 'Р2', value: 70.5 });
  assert.deepEqual(currentResult(sub({ r1: '80', finalControl: '90', finalPercent: '84.5', finalLetter: 'B' })), { kind: 'final', percent: 84.5, letter: 'B' });
  // «недоп.» with a 0 % F is not a result: the rating stays
  assert.deepEqual(currentResult(sub({ r1: '80', finalControl: 'недоп.', finalPercent: '0', finalLetter: 'F' })), { kind: 'rating', label: 'Р1', value: 80 });
  // a final % above zero counts even without a numeric exam mark
  assert.equal(currentResult(sub({ finalControl: '', finalPercent: '61', finalLetter: 'C' })).kind, 'final');
  assert.deepEqual(currentResult(sub({})), { kind: 'none' });
});

test('average of the current results, subjects without one are skipped', () => {
  assert.equal(averageRating([sub({ r1: '80' }), sub({ r1: '90', r2: '71' }), sub({})]), 75.5);
  assert.equal(averageRating([sub({})]), null);
  assert.equal(averageRating([]), null);
});

test('teacher line and stream code', () => {
  assert.deepEqual(teacherLine({ groups: [grp({}, { code: 'A-L', teacher: 'Иванов И.' }), grp({}, { code: 'A-P', teacher: 'Иванов И.' }), grp({}, { code: 'A-S', teacher: 'Петров П.' })] }), { teacher: 'Иванов И., Петров П.', code: 'A-L +2' });
  assert.deepEqual(teacherLine({ groups: [] }), { teacher: '', code: '' });
});

test('next РК from the calendar, and the term label', () => {
  const ev = [
    { semester: '', section: '', name: 'a', kind: 'boundary', number: 1, raw: '', start: '2026-10-12', end: '2026-10-16' },
    { semester: '', section: '', name: 'b', kind: 'boundary', number: 2, raw: '', start: '2026-12-01', end: '2026-12-05' },
    { semester: '', section: '', name: 'c', kind: 'holiday', raw: '', start: '2026-11-25', end: '2026-11-25' },
  ];
  assert.equal(nextBoundary(ev, '2026-10-16')?.number, 1);
  assert.equal(nextBoundary(ev, '2026-10-17')?.number, 2);
  assert.equal(nextBoundary(ev, '2027-01-01'), null);
  assert.equal(nextBoundary(undefined, '2026-01-01'), null);
  assert.deepEqual(termParts({ year: 2026, term: 1 }), { years: '2026–2027', term: 1, additional: false });
  assert.deepEqual(termParts({ year: 2026, term: -2 }), { years: '2026–2027', term: 2, additional: true });
});
