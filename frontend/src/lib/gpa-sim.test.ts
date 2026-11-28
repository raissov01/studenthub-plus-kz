import { test } from 'node:test';
import assert from 'node:assert/strict';
import { cleanGpaSim, clears, currentStanding, emptyGpaSim, fromTranscript, letterFor, pointsOf, project, retakeEffect, solveTarget, standingFromSubjects, toLetter, weighted, withTranscript } from './gpa-sim';

test('letters and scores map onto the app scale', () => {
  assert.equal(pointsOf('A'), 4);
  assert.equal(pointsOf('b+'), 3.33);
  assert.equal(pointsOf('B−'), 2.67);
  assert.equal(pointsOf('FX'), 0);
  assert.equal(toLetter('87'), 'B+');
  assert.equal(toLetter('95'), 'A');
  assert.equal(toLetter('49,9'), 'F');
  assert.equal(toLetter('101'), null);
  assert.equal(toLetter('zz'), null);
  assert.equal(pointsOf(''), null);
});

test('weighted average by credits, rounded to 2 decimals', () => {
  assert.deepEqual(weighted([{ cr: 5, g: 'A' }, { cr: 3, g: 'B' }]), { gpa: 3.63, credits: 8 });
  assert.deepEqual(weighted([{ cr: 5, g: 'F' }, { cr: 5, g: 'FX' }]), { gpa: 0, credits: 10 });
  assert.deepEqual(weighted([]), { gpa: null, credits: 0 });
  assert.deepEqual(weighted([{ cr: 0, g: 'A' }, { cr: 5, g: '??' }]), { gpa: null, credits: 0 });
});

test('projection: semester GPA, new cumulative, delta', () => {
  const p = project({ gpa: 3.0, credits: 60 }, [{ cr: 5, g: 'A' }, { cr: 5, g: 'A' }]);
  assert.equal(p.semGpa, 4);
  assert.equal(p.newCredits, 70);
  assert.equal(p.newGpa, 3.14);
  assert.equal(p.delta, 0.14);
  assert.equal(project({ gpa: 3.5, credits: 60 }, [{ cr: 5, g: 'F' }]).delta, -0.27);
});

test('projection edge cases: no credits, no plan, all F', () => {
  assert.deepEqual(project({ gpa: null, credits: 0 }, []), { semGpa: null, semCredits: 0, newGpa: null, newCredits: 0, delta: null });
  const first = project({ gpa: null, credits: 0 }, [{ cr: 4, g: 'B' }]);
  assert.equal(first.newGpa, 3); assert.equal(first.delta, null);
  assert.equal(project({ gpa: 3.2, credits: 40 }, []).newGpa, 3.2);
  assert.equal(project({ gpa: 3.2, credits: 0 }, [{ cr: 5, g: 'C' }]).newGpa, 2);
  assert.equal(project({ gpa: 4, credits: 10 }, [{ cr: 10, g: 'F' }]).newGpa, 2);
});

test('target: needed average, letter, subjects below it', () => {
  const t = solveTarget({ gpa: 3.0, credits: 60 }, 3.2, 30, [{ n: 'Math', cr: 5, g: 'B' }, { n: 'Eng', cr: 5, g: 'A' }]);
  assert.equal(t.status, 'ok');
  if (t.status === 'ok') { assert.equal(t.need, 3.6); assert.equal(t.letter, 'A-'); assert.deepEqual(t.below, ['Math']); }
});

test('target: already met, unreachable, no credits', () => {
  assert.deepEqual(solveTarget({ gpa: 3.8, credits: 100 }, 2.5, 30), { status: 'met', need: 0 });
  const u = solveTarget({ gpa: 2.0, credits: 100 }, 3.9, 10);
  assert.equal(u.status, 'unreachable');
  if (u.status === 'unreachable') { assert.equal(u.maxGpa, 2.18); assert.ok(u.need > 4); }
  assert.deepEqual(solveTarget({ gpa: 3, credits: 10 }, 3.5, 0), { status: 'nocredits' });
  const exact = solveTarget({ gpa: 3.0, credits: 30 }, 3.5, 30);
  assert.equal(exact.status, 'ok');
  if (exact.status === 'ok') assert.equal(exact.need, 4);
  const fresh = solveTarget({ gpa: null, credits: 0 }, 3.5, 20);
  assert.equal(fresh.status === 'ok' && fresh.need, 3.5);
});

test('letterFor picks the lowest sufficient letter', () => {
  assert.equal(letterFor(3.34), 'A-');
  assert.equal(letterFor(3.33), 'B+');
  assert.equal(letterFor(0.5), 'D');
  assert.equal(letterFor(4), 'A');
  assert.equal(letterFor(4.01), null);
});

test('retake replaces one past grade', () => {
  const past = [{ n: 'A', cr: 5, l: 'F' }, { n: 'B', cr: 5, l: 'A' }];
  assert.deepEqual(standingFromSubjects(past), { gpa: 2, credits: 10 });
  assert.deepEqual(retakeEffect(past, 0, 'B'), { before: 2, after: 3.5, delta: 1.5 });
  assert.deepEqual(retakeEffect(past, 0, '85'), { before: 2, after: 3.67, delta: 1.67 });
  assert.equal(retakeEffect(past, 5, 'B'), null);
  assert.equal(retakeEffect(past, 0, 'zz'), null);
});

test('threshold chip: user-defined, never assumed', () => {
  assert.equal(clears(3.5, null), null);
  assert.equal(clears(null, 3), null);
  assert.equal(clears(3.499, 3.5), true); // compared on the 2-decimal value shown
  assert.equal(clears(3.49, 3.5), false);
});

test('standing: typed values, profile fallback, computed from past subjects', () => {
  const sim = emptyGpaSim();
  assert.deepEqual(currentStanding(sim, { gpa: 3.1, credits: 40 }), { gpa: 3.1, credits: 40 });
  assert.deepEqual(currentStanding({ ...sim, gpa: 3.6, credits: 50 }, { gpa: 3.1, credits: 40 }), { gpa: 3.6, credits: 50 });
  assert.deepEqual(currentStanding({ ...sim, usePast: true, past: [{ n: 'x', cr: 4, l: 'A' }] }, { gpa: 1, credits: 1 }), { gpa: 4, credits: 4 });
  assert.deepEqual(currentStanding({ ...sim, usePast: true }, { gpa: null, credits: 0 }), { gpa: null, credits: 0 });
});

test('fromTranscript hook: overall numbers, or subjects when listed', () => {
  assert.deepEqual(fromTranscript({ gpa: 3.4, credits: 90 }).standing, { gpa: 3.4, credits: 90 });
  const r = fromTranscript({ gpa: 9, credits: 10, subjects: [{ n: 'a', cr: 5, l: 'a' }, { n: 'b', cr: 5, l: '70' }, { n: 'bad', cr: 5, l: 'q' }] });
  assert.deepEqual(r.standing, { gpa: 3.17, credits: 10 });
  assert.equal(r.sim.usePast, true);
  assert.equal(r.sim.gpa, 4);
});

test('cleanGpaSim drops malformed device data', () => {
  assert.deepEqual(cleanGpaSim(null), emptyGpaSim());
  assert.deepEqual(cleanGpaSim('x'), emptyGpaSim());
  const c = cleanGpaSim({ gpa: 7, credits: 'a', past: [{ n: 'ok', cr: 4, l: 'b' }, { n: 1, cr: 'z', l: 'A' }, null], usePast: true, threshold: 3.5, retake: { i: 3, l: 'A' } });
  assert.equal(c.gpa, 4);
  assert.equal(c.credits, null);
  assert.deepEqual(c.past, [{ n: 'ok', cr: 4, l: 'B' }]);
  assert.equal(c.usePast, true);
  assert.equal(c.threshold, 3.5);
  assert.equal(c.retake, null);
  assert.equal(cleanGpaSim({ usePast: true }).usePast, false);
});

test('withTranscript: the «Ағымдағы GPA» card and the simulator read the same standing (Platonus 3.12 / 30 credits)', () => {
  const profile = { gpa: null, credits: 0 };
  // the bug: the card read the empty device inputs only and showed «—, 0 кредит» beside a transcript with 3.12 / 30
  assert.deepEqual(currentStanding(emptyGpaSim(), profile), { gpa: null, credits: 0 });
  assert.deepEqual(currentStanding(withTranscript(emptyGpaSim(), { gpa: 3.12, credits: 30 }), profile), { gpa: 3.12, credits: 30 });
  // what the student typed wins; no transcript changes nothing
  const typed = { ...emptyGpaSim(), gpa: 2.5 };
  assert.deepEqual(currentStanding(withTranscript(typed, { gpa: 3.12, credits: 30 }), profile), { gpa: 2.5, credits: 30 });
  assert.equal(withTranscript(typed, null), typed);
  assert.equal(withTranscript(typed, { gpa: null, credits: 0 }), typed);
  // the transcript's subjects are used while the student listed none
  const subj = withTranscript(emptyGpaSim(), { gpa: 3, credits: 10, subjects: [{ n: 'A', cr: 5, l: 'A' }, { n: 'B', cr: 5, l: 'B' }] });
  assert.equal(subj.usePast, true);
  assert.deepEqual(currentStanding(subj, profile), { gpa: 3.5, credits: 10 });
});
