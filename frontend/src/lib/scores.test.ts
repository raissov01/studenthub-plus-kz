import assert from 'node:assert/strict';
import test from 'node:test';
import {
  absenceState, admission, admissionShortfall, cleanScores, emptyEntry, fillGpa, final, GRADING, letter, needFor,
  needTable, nextReachable, parseScore, scoreState, mergeGradebook, plScore, type ScoreEntry,
} from './scores';

const e = (p: Partial<ScoreEntry>): ScoreEntry => ({ ...emptyEntry('s1', 'Экология', 1), ...p });

test('RK1 78, RK2 85 → R 81.5; exam 85 → F 82.9 → B', () => {
  const x = e({ rk1: 78, rk2: 85 });
  assert.equal(admission(x), 81.5);
  const f = final({ ...x, exam: 85 })!;
  assert.ok(Math.abs(f - 82.9) < 1e-9);
  assert.equal(letter(f), 'B');
  assert.equal(scoreState({ ...x, exam: 85 }), 'passed');
});

test('letter bounds are inclusive at the lower end and compared unrounded', () => {
  assert.equal(letter(84.99), 'B');
  assert.equal(letter(85), 'B+');
  assert.equal(letter(94.999), 'A-');
  assert.equal(letter(49.99), 'F');
  assert.equal(letter(100), 'A');
});

test('needFor A with R 81.5 is out of reach and the next reachable letter is offered', () => {
  const x = e({ rk1: 78, rk2: 85 });
  assert.equal(needFor(x, 'A'), null);
  assert.equal(needFor(x, 'A-'), null);
  assert.equal(needFor(x, 'B+'), 90.3);
  assert.deepEqual(nextReachable(x), { letter: 'B+', need: 90.3 });
  // never above 100, never below the exam minimum
  for (const row of needTable(x)) assert.ok(row.need == null || (row.need >= GRADING.minExam && row.need <= 100));
  assert.equal(needFor(e({ rk1: 100, rk2: 100 }), 'D'), 50);
});

test('R 45 → not admitted, 5 points short; no exam advice', () => {
  const x = e({ rk1: 40, rk2: 50 });
  assert.equal(scoreState(x), 'not_admitted');
  assert.equal(admissionShortfall(x), 5);
  assert.equal(nextReachable(x), null);
});

test('one RK only is a partial rating; exam failed and retake', () => {
  const x = e({ rk1: 70 });
  assert.equal(scoreState(x), 'partial');
  assert.equal(admission(x), 70);
  assert.equal(needFor(x, 'B'), null);
  const y = e({ rk1: 70, rk2: 70, exam: 40 });
  assert.equal(scoreState(y), 'exam_failed');
  assert.equal(scoreState({ ...y, retake: 75 }), 'passed');
  assert.equal(final({ ...y, retake: 75 }), 72);
});

test('scores: input validation and stored data', () => {
  assert.equal(parseScore(''), null);
  assert.equal(parseScore('78,5'), 78.5);
  assert.equal(parseScore('100'), 100);
  assert.equal(parseScore('101'), 'invalid');
  assert.equal(parseScore('7.55'), 'invalid');
  assert.equal(parseScore('-1'), 'invalid');
  assert.deepEqual(cleanScores(undefined), []);
  assert.deepEqual(cleanScores({}), []);
  const c = cleanScores([{ subject: 'a', rk1: 150, rk2: 80, absences: -2, absenceLimit: 0 }, { subject: 'a' }, null, { name: 'no id' }]);
  assert.equal(c.length, 1);
  assert.deepEqual([c[0].rk1, c[0].rk2, c[0].absences, c[0].absenceLimit, c[0].source], [null, 80, 0, null, 'self']);
});

test('absences: no warning without a limit', () => {
  assert.equal(absenceState({ absences: 9, absenceLimit: null }), 'none');
  assert.equal(absenceState({ absences: 3, absenceLimit: 6 }), 'ok');
  assert.equal(absenceState({ absences: 5, absenceLimit: 6 }), 'near');
  assert.equal(absenceState({ absences: 6, absenceLimit: 6 }), 'limit');
});

test('GPA fill sets letters for subjects with finals and leaves the others alone', () => {
  const plan = [{ n: 'Экология', cr: 5, g: 'C' }, { n: 'Философия', cr: 3, g: 'A' }];
  const scores = [e({ rk1: 78, rk2: 85, exam: 85 }), e({ subject: 's2', name: 'Тарих', rk1: 90, rk2: 90, exam: 100 }), e({ subject: 's3', name: 'Философия', rk1: 60 })];
  const r = fillGpa(plan, scores, x => [x.name]);
  assert.deepEqual(r.plan, [{ n: 'Экология', cr: 5, g: 'B' }, { n: 'Философия', cr: 3, g: 'A' }, { n: 'Тарих', cr: 5, g: 'A-' }]);
  assert.equal(r.changed, 2);
  assert.deepEqual(plan[0], { n: 'Экология', cr: 5, g: 'C' }, 'input not mutated');
});

/* ---------- Platonus gradebook → scores ---------- */
const idOf = (n: string) => 'p:' + n.toLowerCase();
const row = (name: string, rk1 = '', rk2 = '', finalControl = '') => ({ name, rk1, rk2, finalControl });

test('plScore: only plain 0-100 numbers count', () => {
  assert.equal(plScore('88'), 88);
  assert.equal(plScore('88,5'), 88.5);
  assert.equal(plScore('н.п.'), null);
  assert.equal(plScore('недоп.'), null);
  assert.equal(plScore(''), null);
  assert.equal(plScore('120'), null);
  assert.equal(plScore('80.67'), 80.7);
});

test('gradebook: adds a missing subject with the marks Platonus has, nothing else', () => {
  const r = mergeGradebook([], [row('Математика', '90', '', ''), row('Физика')], [], idOf, 5);
  assert.equal(r.changed, true);
  assert.equal(r.scores.length, 2);
  const m = r.scores.find(x => x.subject === 'p:математика')!;
  assert.deepEqual([m.rk1, m.rk2, m.exam, m.name, m.source], [90, null, null, 'Математика', 'self']);
  assert.deepEqual(m.pl, { rk1: 90, rk2: null, exam: null });
  assert.equal(r.scores.find(x => x.subject === 'p:физика')!.rk1, null);
});

test('gradebook: never deletes or renames rows the gradebook does not mention', () => {
  const own = e({ subject: 'c1', name: 'Моя пән', rk1: 70 });
  const r = mergeGradebook([own], [row('Математика', '90')], [{ id: 'c1', names: ['Моя пән'] }], idOf);
  assert.ok(r.scores.some(x => x.subject === 'c1' && x.rk1 === 70 && x.name === 'Моя пән'));
  assert.equal(r.scores.length, 2);
});

test('gradebook: a subject already known by name keeps its id (no duplicate)', () => {
  const own = e({ subject: 'c1', name: 'Экология', rk1: null });
  const r = mergeGradebook([own], [row('экология', '77')], [{ id: 'c1', names: ['Экология'] }], idOf);
  assert.equal(r.scores.length, 1);
  assert.equal(r.scores[0].rk1, 77);
});

test('gradebook: a manual entry that differs is kept, the Platonus value sits beside it', () => {
  const typed = e({ subject: 'c1', name: 'Экология', rk1: 60 });
  const r = mergeGradebook([typed], [row('Экология', '88', '75')], [{ id: 'c1', names: ['Экология'] }], idOf);
  const x = r.scores[0];
  assert.equal(x.rk1, 60, 'what the student typed stays');
  assert.equal(x.rk2, 75, 'an empty field takes Platonus');
  assert.deepEqual(x.pl, { rk1: 88, rk2: 75, exam: null });
});

test('gradebook: a Platonus-driven field follows Platonus, a later manual edit stops it', () => {
  const known = [{ id: 'p:экология', names: ['Экология'] }];
  let s = mergeGradebook([], [row('Экология', '70')], known, idOf).scores;
  assert.equal(s[0].rk1, 70);
  s = mergeGradebook(s, [row('Экология', '72')], known, idOf).scores;
  assert.equal(s[0].rk1, 72, 'untouched field updated');
  s = s.map(x => ({ ...x, rk1: 50 }));
  s = mergeGradebook(s, [row('Экология', '80')], known, idOf).scores;
  assert.equal(s[0].rk1, 50, 'manual value wins');
  assert.equal(s[0].pl?.rk1, 80);
});

test('gradebook: a non-number mark never clears a value, and a second run changes nothing', () => {
  const known = [{ id: 'p:экология', names: ['Экология'] }];
  const a = mergeGradebook([], [row('Экология', '70', '', '80')], known, idOf, 1);
  const b = mergeGradebook(a.scores, [row('Экология', 'н.п.', '', '')], known, idOf, 2);
  assert.equal(b.changed, false);
  assert.deepEqual([b.scores[0].rk1, b.scores[0].exam], [70, 80]);
  const c = mergeGradebook(a.scores, [row('Экология', '70', '', '80')], known, idOf, 3);
  assert.equal(c.changed, false);
  assert.equal(c.scores, a.scores);
});

test('gradebook marks feed the existing «what do I need» maths and survive cleanScores', () => {
  const r = mergeGradebook([], [row('Экология', '78', '85')], [], idOf);
  assert.equal(admission(r.scores[0]), 81.5);
  assert.ok(needFor(r.scores[0], 'B') != null);
  assert.deepEqual(cleanScores(JSON.parse(JSON.stringify(r.scores)))[0].pl, { rk1: 78, rk2: 85, exam: null });
});

test('mergeGradebook: Platonus’ ratings Р1/Р2 win over the РК columns (admission = (Р1 + Р2) / 2), РК is the fallback', () => {
  const r = mergeGradebook([], [{ name: 'Экология', rk1: '75', r1: '75.4', rk2: '77', r2: '78.57', finalControl: '' }, { name: 'Физика', rk1: '70', r1: '', rk2: '', finalControl: '' }], [], n => n);
  assert.deepEqual([r.scores[0].rk1, r.scores[0].rk2], [75.4, 78.6]);
  assert.equal(r.scores[1].rk1, 70);
});
