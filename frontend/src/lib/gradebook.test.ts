/* Run: npx tsx --test src/lib/gradebook.test.ts */
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { absences, averageRating, band, cellOf, currentResult, mark, nextBoundary, teacherLine, termParts, totalAbsences, weekStrip } from './gradebook';
import type { GradeSubject } from './platonus-view';
import { GRADING } from './scores';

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

import { groupAbsences, groupKind, groupTeacher, sortedGroups } from './gradebook';
test('group type from the code suffix', () => {
  assert.deepEqual(groupKind('PYaP 112252-16-L'), { kind: 'lecture', suffix: 'L' });
  assert.equal(groupKind('PYaP 112252-35-Lab').kind, 'lab');
  assert.equal(groupKind('PYaP 112252-15-SRSP').kind, 'srsp');
  assert.equal(groupKind('X-1-СРСП').kind, 'srsp');
  assert.equal(groupKind('X-2-P').kind, 'practice');
  assert.equal(groupKind('X-2-Pr').kind, 'practice');
  assert.equal(groupKind('X-2-S').kind, 'practice');
  assert.deepEqual(groupKind('X-2-Zz'), { kind: 'other', suffix: 'Zz' });
  assert.deepEqual(groupKind('112252-16'), { kind: 'other', suffix: '' });
  assert.deepEqual(groupKind(''), { kind: 'other', suffix: '' });
});

test('groups: sorted lecture → practice → lab → СРСП, a strip and the absences per group', () => {
  const python = [
    grp({ '7': '85', '9': 'н.п.', '10': 'н.п.', '11': '90' }, { code: 'PYaP 112252-15-SRSP' }),
    grp({ '2': '90', '3': 'н', '11': '95', '12': '95' }, { code: 'PYaP 112252-35-Lab' }),
    grp({ '2': '90', '11': '95', '4': 'н', '5': 'н' }, { code: 'PYaP 112252-16-L' }),
  ];
  const sorted = sortedGroups(python);
  assert.deepEqual(sorted.map(g => groupKind(g.code).kind), ['lecture', 'lab', 'srsp']);
  // each group keeps its own marks: nothing is merged away
  assert.deepEqual(weekStrip([sorted[0]]).filter(c => c.kind === 'num').map(c => c.week), [2, 11]);
  assert.deepEqual(weekStrip([sorted[1]]).filter(c => c.kind === 'num').map(c => c.week), [2, 11, 12]);
  assert.deepEqual(weekStrip([sorted[2]]).map(c => c.kind).slice(6, 11), ['num', 'empty', 'np', 'np', 'num']);
  assert.deepEqual(sorted.map(groupAbsences), [2, 1, 0]);
  assert.equal(totalAbsences([sub({ groups: python })]), 3);
});

test('teacher is printed beside a group only when it differs from the lead one', () => {
  const gs = [{ teacher: 'А.' }, { teacher: 'А.' }, { teacher: 'Б.' }, { teacher: '' }];
  assert.deepEqual(gs.map(g => groupTeacher(gs, g)), ['', '', 'Б.', '']);
});

import { examBad, examText, resultValue, subjectStatus, subjectView } from './gradebook';
const st = (p: Partial<GradeSubject>) => { const v = subjectView(sub(p)); return v.status ? { status: v.status, why: v.why } : null; };

test('subjectView: both ratings in → the admission rating decides, not the latest rating (card and sheet share it)', () => {
  // R1=20, R2=75: the admission rating 47.5 is below 50 → not admitted, whatever Р2 says
  const low = subjectView(sub({ r1: '20', r2: '75' }));
  assert.deepEqual([low.status, low.why, low.admission], ['risk', 'adm-below', 47.5]);
  assert.deepEqual(low.result, { kind: 'admission', value: 47.5 });
  // R1=80, R2=44.9: the admission rating 62.45 → shown 62.5, admitted, at the edge (50–74)
  const ok = subjectView(sub({ r1: '80', r2: '44.9' }));
  assert.deepEqual([ok.status, ok.why, ok.admission], ['edge', 'adm-ok', 62.5]);
  assert.equal(resultValue(ok.result), 62.5);
  assert.deepEqual(st({ r1: '80', r2: '90' }), { status: 'good', why: 'adm-ok' });
  assert.deepEqual(st({ r1: '75', r2: '75' }), { status: 'good', why: 'adm-ok' });
});

test('subjectView: Platonus\' own «Рейтинг допуска» wins over (Р1 + Р2) / 2', () => {
  const v = subjectView(sub({ r1: '75', r2: '64.5', admission: '69.8' }));
  assert.deepEqual([v.status, v.why, v.admission], ['edge', 'adm-ok', 69.8]);
  assert.deepEqual(st({ r1: '60', r2: '60', admission: '45' }), { status: 'risk', why: 'adm-below' });
  // with only Р1 in, Platonus\' partial «admission» (= Р1) is not an admission rating yet
  const one = subjectView(sub({ r1: '80.67', admission: '80.67' }));
  assert.deepEqual([one.why, one.admission, one.result.kind], ['one-ok', null, 'rating']);
  // the РК columns stand in for a missing rating, as in the sheet\'s exam maths
  assert.deepEqual(subjectView(sub({ rk1: '40', rk2: '50' })).admission, 45);
});

test('subjectView: rounding edge — compared as shown, with the scores.ts EPS', () => {
  // 49.95 is shown as «50»: not «below 50»
  const edge = subjectView(sub({ r1: '49.9', r2: '50' }));
  assert.deepEqual([edge.admission, edge.status, edge.why], [50, 'edge', 'adm-ok']);
  assert.deepEqual(st({ admission: '49.95', r1: '49.9', r2: '50' }), { status: 'edge', why: 'adm-ok' }); // Platonus «49.95» → 50
  assert.deepEqual(st({ r1: '49.8', r2: '50' }), { status: 'risk', why: 'adm-below' }); // 49.9
  assert.deepEqual(st({ r1: '50', r2: '50' }), { status: 'edge', why: 'adm-ok' }); // exactly the threshold passes
  assert.deepEqual(st({ r1: '74.9', r2: '75' }), { status: 'good', why: 'adm-ok' }); // 74.95 is shown as «75»: good, as shown
  assert.deepEqual(st({ r1: '74.8', r2: '75' }), { status: 'edge', why: 'adm-ok' }); // 74.9
});

test('subjectView: only Р1 in — the same bands, and the Р2 needed for admission', () => {
  assert.equal(subjectView(sub({})).status, null);
  const a = subjectView(sub({ r1: '40' }));
  assert.deepEqual([a.status, a.why, a.need, a.other], ['risk', 'one-below', 60, 'Р2']);
  assert.deepEqual(a.result, { kind: 'rating', label: 'Р1', value: 40 });
  const b = subjectView(sub({ r1: '31.25' })); // shown 31.3 → Р2 ≥ 68.7 makes (31.3 + 68.7) / 2 = 50
  assert.deepEqual([b.why, b.need], ['one-below', 68.7]);
  assert.deepEqual([subjectView(sub({ r1: '74.9' })).status, subjectView(sub({ r1: '74.9' })).need], ['edge', 25.1]);
  assert.deepEqual([subjectView(sub({ r1: '50' })).status, subjectView(sub({ r1: '50' })).why], ['edge', 'one-ok']);
  assert.deepEqual([subjectView(sub({ r1: '80.67' })).status, subjectView(sub({ r1: '80.67' })).need], ['good', 19.3]);
  assert.equal(subjectView(sub({ r1: '100' })).need, 0);
  assert.equal(subjectView(sub({ r1: '0' })).need, 100); // still reachable: 100 on Р2
  // a policy where Р2 alone cannot lift it (weights from GRADING, not hard-coded)
  const g = { ...GRADING, rk1: 0.8, rk2: 0.2 };
  const c = subjectView(sub({ r1: '30' }), g);
  assert.deepEqual([c.status, c.why, c.need], ['risk', 'one-unreachable', null]);
});

test('subjectView: a finished subject is «Өтті» (passed) whatever the letter, or a risk when it failed', () => {
  assert.deepEqual(st({ r2: '40', finalControl: '92', finalPercent: '96', finalLetter: 'A' }), { status: 'passed', why: 'final-pass' });
  assert.deepEqual(st({ r1: '60', r2: '62', finalControl: '60', finalPercent: '62', finalLetter: 'C-' }), { status: 'passed', why: 'final-pass' });
  assert.deepEqual(subjectView(sub({ r1: '60', r2: '62', finalControl: '60', finalPercent: '62', finalLetter: 'C-' })).result, { kind: 'final', percent: 62, letter: 'C-' });
  assert.deepEqual(st({ finalControl: '30', finalPercent: '45', finalLetter: 'F' }), { status: 'risk', why: 'exam-below' });
  assert.deepEqual(st({ finalControl: '55', finalPercent: '45', finalLetter: 'F' }), { status: 'risk', why: 'final-fail' });
  assert.deepEqual(st({ finalControl: '55', finalPercent: '52', finalLetter: 'F' }), { status: 'risk', why: 'final-fail' }); // Platonus\' «F» counts
  // scores.ts exam_failed: an exam below GRADING.minExam fails even with a passing final
  assert.deepEqual(st({ r1: '90', r2: '90', finalControl: '40', finalPercent: '70', finalLetter: 'C+' }), { status: 'risk', why: 'exam-below' });
  assert.deepEqual(st({ finalControl: '50', finalPercent: '50', finalLetter: 'D' }), { status: 'passed', why: 'final-pass' });
  assert.deepEqual(st({ finalControl: 'зачет', finalPercent: '100', finalLetter: 'A' }), { status: 'passed', why: 'final-pass' });
});

test('subjectView: «недоп.», and a fail word in the exam column is a risk with its own reason', () => {
  assert.deepEqual(st({ finalControl: 'недоп.', finalPercent: '0', finalLetter: 'F', admission: '40' }), { status: 'risk', why: 'not-admitted' });
  for (const w of ['незачет', 'Незачёт', 'не зачтено', 'Не зачтено', 'неявка', 'не явился', 'fail', 'сынақтан өтпеді'])
    assert.deepEqual(st({ r1: '90', r2: '90', finalControl: w }), { status: 'risk', why: 'exam-fail' }, w);
  // even with a final percent printed
  assert.deepEqual(st({ finalControl: 'незачет', finalPercent: '100', finalLetter: 'A' }), { status: 'risk', why: 'exam-fail' });
  // a pass word mid-term: the ratings still decide
  assert.deepEqual(st({ r1: '90', r2: '90', finalControl: 'зачет' }), { status: 'good', why: 'adm-ok' });
});

test('examText / examBad: one pass/fail rule for the card, the sheet and the table', () => {
  const cases: [string, ReturnType<typeof examText>, boolean][] = [
    ['зачет', 'pass', false], ['Зачёт', 'pass', false], ['зачтено', 'pass', false], ['сынақ', 'pass', false], ['сынақтан өтті', 'pass', false], ['pass', 'pass', false],
    ['незачет', 'fail', true], ['незачёт', 'fail', true], ['не зачтено', 'fail', true], ['не зачет', 'fail', true], ['неявка', 'fail', true], ['не явился', 'fail', true],
    ['сынақтан өтпеді', 'fail', true], ['fail', 'fail', true],
    ['недоп.', 'not-admitted', true], ['Недопуск', 'not-admitted', true],
    ['отл', 'other', true],
    ['85', null, false], ['', null, false], ['  ', null, false],
  ];
  for (const [raw, kind, bad] of cases) {
    assert.equal(examText(raw), kind, raw);
    assert.equal(examBad(raw), bad, raw);
  }
  assert.equal(examText(undefined), null);
});

test('subjectStatus: the status of subjectView alone', () => {
  assert.equal(subjectStatus(sub({})), null);
  assert.deepEqual(subjectStatus(sub({ r1: '20', r2: '75' })), { status: 'risk', why: 'adm-below' });
});
