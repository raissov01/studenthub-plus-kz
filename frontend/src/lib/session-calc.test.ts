/* Run: npx tsx --test src/lib/session-calc.test.ts */
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { cleanTyped, clearSubject, emptySlots, emptyWeeks, fillRemaining, groupId, groupMarks, groupWeights, halfOf, minAvgForAdmission, parseTyped, predict, roundPl, setTyped, slotKey, STATUS_RANK, storageKey, subjectStatus, uniformAvg, weeksLeft } from './session-calc';
import { mark } from './gradebook';
import type { GradeSubject } from './platonus-view';

const sub = (p: Partial<GradeSubject>): GradeSubject => ({ name: 'X', groups: [], tk1: '', rk1: '', r1: '', tk2: '', rk2: '', r2: '', admission: '', finalControl: '', finalPercent: '', finalLetter: '', coursework: '', practice: '', research: '', columns: {}, ...p });
const grp = (code: string, weeks: Record<string, string>) => ({ code, teacher: '', tk1: '', tk2: '', weeks });
/** a finished term: every week not given is «н.п.» (no empty cell left) */
const done = (weeks: Record<string, string>) => Object.fromEntries(Array.from({ length: 15 }, (_, i) => [String(i + 1), weeks[String(i + 1)] ?? 'н.п.']));
const near = (a: number | null | undefined, b: number, eps: number, msg: string) => assert.ok(a != null && Math.abs(a - b) <= eps, `${msg}: ${a} vs ${b}`);

// generated from two real KazATU gradebook pages, names / teachers / stream codes removed
const REAL: Pick<GradeSubject, 'name' | 'groups' | 'tk1' | 'rk1' | 'r1' | 'tk2' | 'rk2' | 'r2' | 'admission' | 'finalControl' | 'finalPercent' | 'finalLetter'>[] = [
  {"name": "Пән 1", "groups": [{"code": "S1 1000-1-L", "teacher": "", "weeks": {"1": "н.п.", "2": "н.п.", "3": "н.п.", "4": "н.п.", "5": "н.п.", "6": "93", "7": "н.п.", "8": "н.п.", "9": "н.п.", "10": "н.п.", "11": "н.п.", "12": "н.п.", "13": "н.п.", "14": "94", "15": "н.п."}, "tk1": "93.0", "tk2": "94.0"}, {"code": "S1 1000-2-Lab", "teacher": "", "weeks": {"1": "90", "2": "90", "3": "95", "4": "95", "5": "95", "6": "95", "7": "90", "8": "95", "9": "95", "10": "90", "11": "70", "12": "80", "13": "90", "14": "90", "15": "90"}, "tk1": "92.86", "tk2": "87.5"}, {"code": "S1 1000-3-SRSP", "teacher": "", "weeks": {"1": "н.п.", "2": "н.п.", "3": "н.п.", "4": "н.п.", "5": "н.п.", "6": "93", "7": "90", "8": "н.п.", "9": "н.п.", "10": "н.п.", "11": "н.п.", "12": "н.п.", "13": "н.п.", "14": "90", "15": "н.п."}, "tk1": "91.5", "tk2": "90.0"}], "tk1": "92.48", "rk1": "92", "r1": "92.47", "tk2": "89.55", "rk2": "90", "r2": "90.03", "admission": "91", "finalControl": "85.00", "finalPercent": "89.00", "finalLetter": "B+"},
  {"name": "Пән 2", "groups": [{"code": "S2 1000-1-P", "teacher": "", "weeks": {"1": "90", "2": "90", "3": "90", "4": "90", "5": "90", "6": "90", "7": "90", "8": "95", "9": "95", "10": "90", "11": "90", "12": "90", "13": "90", "14": "90", "15": "95"}, "tk1": "90.0", "tk2": "91.88"}, {"code": "S2 1000-2-SRSP", "teacher": "", "weeks": {"1": "н.п.", "2": "н.п.", "3": "н.п.", "4": "н.п.", "5": "н.п.", "6": "н.п.", "7": "90", "8": "н.п.", "9": "н.п.", "10": "н.п.", "11": "н.п.", "12": "н.п.", "13": "н.п.", "14": "н.п.", "15": "90"}, "tk1": "90.0", "tk2": "90.0"}], "tk1": "90.0", "rk1": "90", "r1": "90.0", "tk2": "91.31", "rk2": "90", "r2": "91.13", "admission": "91", "finalControl": "100.00", "finalPercent": "94.00", "finalLetter": "A-"},
  {"name": "Пән 3", "groups": [{"code": "S3 1000-1-L", "teacher": "", "weeks": {"1": "90", "2": "90", "3": "90", "4": "90", "5": "н.п.", "6": "н.п.", "7": "90", "8": "н.п.", "9": "90", "10": "100", "11": "н.п.", "12": "85", "13": "н.п.", "14": "100", "15": "90"}, "tk1": "90.0", "tk2": "93.0"}, {"code": "S3 1000-2-SRSP", "teacher": "", "weeks": {"1": "н.п.", "2": "90", "3": "90", "4": "н.п.", "5": "н.п.", "6": "н.п.", "7": "90", "8": "н.п.", "9": "90", "10": "н.п.", "11": "н.п.", "12": "90", "13": "н.п.", "14": "90", "15": "90"}, "tk1": "90.0", "tk2": "90.0"}, {"code": "S3 1000-3-Lab", "teacher": "", "weeks": {"1": "н.п.", "2": "89", "3": "87", "4": "90", "5": "90", "6": "91", "7": "93", "8": "92", "9": "91", "10": "91", "11": "90", "12": "90", "13": "91", "14": "90", "15": "92"}, "tk1": "90.0", "tk2": "90.88"}], "tk1": "90.0", "rk1": "90", "r1": "90.0", "tk2": "91.04", "rk2": "91", "r2": "91.16", "admission": "91", "finalControl": "90.00", "finalPercent": "90.00", "finalLetter": "A-"},
  {"name": "Пән 4", "groups": [{"code": "S4 1000-1-P", "teacher": "", "weeks": {"1": "н.п.", "2": "н.п.", "3": "н.п.", "4": "н.п.", "5": "78", "6": "74", "7": "75", "8": "н.п.", "9": "80", "10": "80", "11": "90", "12": "80", "13": "89", "14": "85", "15": "86"}, "tk1": "75.67", "tk2": "84.29"}, {"code": "S4 1000-2-SRSP", "teacher": "", "weeks": {"1": "н.п.", "2": "н.п.", "3": "н.п.", "4": "н.п.", "5": "н.п.", "6": "75", "7": "75", "8": "н.п.", "9": "н.п.", "10": "н.п.", "11": "н.п.", "12": "н.п.", "13": "70", "14": "70", "15": "н.п."}, "tk1": "75.0", "tk2": "70.0"}], "tk1": "75.47", "rk1": "75", "r1": "75.4", "tk2": "80.0", "rk2": "77", "r2": "78.57", "admission": "77", "finalControl": "90.00", "finalPercent": "82.00", "finalLetter": "B"},
  {"name": "Пән 5", "groups": [{"code": "S5 1000-1-L", "teacher": "", "weeks": {"1": "100", "2": "100", "3": "100", "4": "100", "5": "100", "6": "100", "7": "100", "8": "н.п.", "9": "н.п.", "10": "н.п.", "11": "н.п.", "12": "100", "13": "н.п.", "14": "100", "15": "н.п."}, "tk1": "100.0", "tk2": "100.0"}, {"code": "S5 1000-2-P", "teacher": "", "weeks": {"1": "90", "2": "88", "3": "70", "4": "80", "5": "70", "6": "90", "7": "90", "8": "85", "9": "н.п.", "10": "н.п.", "11": "92", "12": "93", "13": "90", "14": "91", "15": "95"}, "tk1": "82.57", "tk2": "91.0"}, {"code": "S5 1000-3-SRSP", "teacher": "", "weeks": {"1": "н.п.", "2": "н.п.", "3": "н.п.", "4": "н.п.", "5": "85", "6": "н.п.", "7": "85", "8": "н.п.", "9": "н.п.", "10": "н.п.", "11": "н.п.", "12": "90", "13": "н.п.", "14": "100", "15": "н.п."}, "tk1": "85.0", "tk2": "95.0"}], "tk1": "86.79", "rk1": "89", "r1": "87.99", "tk2": "94.0", "rk2": "95", "r2": "94.67", "admission": "91", "finalControl": "92.00", "finalPercent": "92.00", "finalLetter": "A-"},
  {"name": "Пән 6", "groups": [{"code": "S6 1000-1-L", "teacher": "", "weeks": {"1": "н.п.", "2": "н.п.", "3": "н.п.", "4": "н.п.", "5": "н.п.", "6": "90", "7": "н.п.", "8": "н.п.", "9": "н.п.", "10": "н.п.", "11": "н.п.", "12": "н.п.", "13": "н.п.", "14": "95", "15": "н.п."}, "tk1": "90.0", "tk2": "95.0"}, {"code": "S6 1000-2-P", "teacher": "", "weeks": {"1": "н.п.", "2": "н.п.", "3": "н.п.", "4": "н.п.", "5": "60", "6": "62", "7": "91", "8": "76", "9": "85", "10": "80", "11": "90", "12": "80", "13": "н.п.", "14": "85", "15": "н.п."}, "tk1": "71.0", "tk2": "82.67"}, {"code": "S6 1000-3-SRSP", "teacher": "", "weeks": {"1": "н.п.", "2": "н.п.", "3": "н.п.", "4": "н.п.", "5": "н.п.", "6": "90", "7": "н.п.", "8": "н.п.", "9": "н.п.", "10": "н.п.", "11": "н.п.", "12": "н.п.", "13": "н.п.", "14": "90", "15": "н.п."}, "tk1": "90.0", "tk2": "90.0"}], "tk1": "80.5", "rk1": "83", "r1": "82.08", "tk2": "87.33", "rk2": "89", "r2": "88.28", "admission": "85", "finalControl": "100.00", "finalPercent": "91.00", "finalLetter": "A-"},
  {"name": "Пән 7", "groups": [{"code": "S7 1000-1-P", "teacher": "", "weeks": {"1": "н.п.", "2": "н.п.", "3": "100", "4": "н.п.", "5": "100", "6": "100", "7": "н.п.", "8": "н.п.", "9": "н.п.", "10": "100", "11": "н.п.", "12": "н.п.", "13": "100", "14": "н.п.", "15": "90"}, "tk1": "100.0", "tk2": "96.67"}, {"code": "S7 1000-2-SRSP", "teacher": "", "weeks": {"1": "н.п.", "2": "н.п.", "3": "н.п.", "4": "н.п.", "5": "н.п.", "6": "н.п.", "7": "100", "8": "н.п.", "9": "н.п.", "10": "н.п.", "11": "н.п.", "12": "н.п.", "13": "н.п.", "14": "99", "15": "н.п."}, "tk1": "100.0", "tk2": "99.0"}], "tk1": "100.0", "rk1": "100", "r1": "100.0", "tk2": "97.37", "rk2": "97", "r2": "97.6", "admission": "99", "finalControl": "90.00", "finalPercent": "95.00", "finalLetter": "A"},
  {"name": "Пән 8", "groups": [{"code": "S8 1000-1-P", "teacher": "", "weeks": {"1": "90", "2": "90", "3": "90", "4": "90", "5": "95", "6": "95", "7": "95", "8": "90", "9": "90", "10": "н.п.", "11": "95", "12": "90", "13": "90", "14": "90", "15": "90"}, "tk1": "92.14", "tk2": "90.71"}, {"code": "S8 1000-2-SRSP", "teacher": "", "weeks": {"1": "н.п.", "2": "н.п.", "3": "н.п.", "4": "н.п.", "5": "н.п.", "6": "н.п.", "7": "90", "8": "н.п.", "9": "н.п.", "10": "н.п.", "11": "н.п.", "12": "н.п.", "13": "н.п.", "14": "н.п.", "15": "90"}, "tk1": "90.0", "tk2": "90.0"}], "tk1": "91.5", "rk1": "91", "r1": "91.29", "tk2": "90.5", "rk2": "90", "r2": "90.43", "admission": "91", "finalControl": "95.00", "finalPercent": "93.00", "finalLetter": "A-"},
  {"name": "Пән 9", "groups": [{"code": "S9 1000-1-L", "teacher": "", "weeks": {"1": "н.п.", "2": "80", "3": "80", "4": "100", "5": "100", "6": "80", "7": "н", "8": "80", "9": "н.п.", "10": "н.п.", "11": "85", "12": "80", "13": "85", "14": "85", "15": "90"}, "tk1": "73.33", "tk2": "84.17"}, {"code": "S9 1000-2-P", "teacher": "", "weeks": {"1": "70", "2": "70", "3": "80", "4": "80", "5": "75", "6": "65", "7": "60", "8": "н.п.", "9": "75", "10": "75", "11": "80", "12": "80", "13": "90", "14": "100", "15": "80"}, "tk1": "71.43", "tk2": "82.86"}, {"code": "S9 1000-3-SRSP", "teacher": "", "weeks": {"1": "н.п.", "2": "н.п.", "3": "н.п.", "4": "н.п.", "5": "н.п.", "6": "н.п.", "7": "75", "8": "н.п.", "9": "н.п.", "10": "н.п.", "11": "н.п.", "12": "н.п.", "13": "н.п.", "14": "н.п.", "15": "80"}, "tk1": "75.0", "tk2": "80.0"}], "tk1": "72.88", "rk1": "73", "r1": "73.07", "tk2": "82.26", "rk2": "82", "r2": "82.3", "admission": "78", "finalControl": "85.00", "finalPercent": "81.00", "finalLetter": "B"},
  {"name": "Пән 10", "groups": [{"code": "S10 1000-1-P", "teacher": "", "weeks": {"1": "н.п.", "2": "н.п.", "3": "78", "4": "н.п.", "5": "69", "6": "78", "7": "79", "8": "н.п.", "9": "80", "10": "н.п.", "11": "80", "12": "н.п.", "13": "85", "14": "85", "15": "85"}, "tk1": "76.0", "tk2": "83.0"}, {"code": "S10 1000-2-SRSP", "teacher": "", "weeks": {"1": "н.п.", "2": "н.п.", "3": "н.п.", "4": "н.п.", "5": "н.п.", "6": "80", "7": "80", "8": "н.п.", "9": "н.п.", "10": "н.п.", "11": "н.п.", "12": "н.п.", "13": "80", "14": "н.п.", "15": "85"}, "tk1": "80.0", "tk2": "82.5"}], "tk1": "77.2", "rk1": "78", "r1": "77.6", "tk2": "82.85", "rk2": "82", "r2": "82.8", "admission": "80", "finalControl": "85.00", "finalPercent": "82.00", "finalLetter": "B"},
  {"name": "Пән 11", "groups": [{"code": "S11 1000-1-L", "teacher": "", "weeks": {"1": "80", "2": "100", "3": "100", "4": "100", "5": "100", "6": "85", "7": "н.п.", "8": "н.п.", "9": "100", "10": "н.п.", "11": "100", "12": "100", "13": "100", "14": "100", "15": "н.п."}, "tk1": "94.17", "tk2": "100.0"}, {"code": "S11 1000-2-Lab", "teacher": "", "weeks": {"1": "90", "2": "90", "3": "70", "4": "90", "5": "60", "6": "80", "7": "80", "8": "90", "9": "80", "10": "80", "11": "70", "12": "90", "13": "90", "14": "80", "15": "85"}, "tk1": "80.0", "tk2": "83.13"}, {"code": "S11 1000-3-SRSP", "teacher": "", "weeks": {"1": "н.п.", "2": "н.п.", "3": "60", "4": "н.п.", "5": "н.п.", "6": "н.п.", "7": "н.п.", "8": "н.п.", "9": "н.п.", "10": "н.п.", "11": "н.п.", "12": "н.п.", "13": "н.п.", "14": "75", "15": "н.п."}, "tk1": "60.0", "tk2": "75.0"}], "tk1": "76.83", "rk1": "78", "r1": "77.44", "tk2": "84.06", "rk2": "86", "r2": "85.05", "admission": "81", "finalControl": "67.00", "finalPercent": "75.00", "finalLetter": "B-"},
  {"name": "Пән 12", "groups": [{"code": "S12 1000-1-L", "teacher": "", "weeks": {"1": "н.п.", "2": "н.п.", "3": "80", "4": "н.п.", "5": "н.п.", "6": "н.п.", "7": "80", "8": "н.п.", "9": "н.п.", "10": "н.п.", "11": "н.п.", "12": "н.п.", "13": "н.п.", "14": "90", "15": "85"}, "tk1": "80.0", "tk2": "87.5"}, {"code": "S12 1000-2-SRSP", "teacher": "", "weeks": {"1": "н.п.", "2": "н.п.", "3": "90", "4": "н.п.", "5": "н.п.", "6": "90", "7": "90", "8": "н.п.", "9": "н.п.", "10": "н.п.", "11": "н.п.", "12": "н.п.", "13": "н.п.", "14": "85", "15": "85"}, "tk1": "90.0", "tk2": "85.0"}, {"code": "S12 1000-3-P", "teacher": "", "weeks": {"1": "н.п.", "2": "85", "3": "н.п.", "4": "70", "5": "70", "6": "90", "7": "н.п.", "8": "90", "9": "85", "10": "85", "11": "85", "12": "н.п.", "13": "90", "14": "100", "15": "н.п."}, "tk1": "78.75", "tk2": "89.17"}], "tk1": "82.38", "rk1": "82", "r1": "82.65", "tk2": "87.58", "rk2": "87", "r2": "87.4", "admission": "85", "finalControl": "85.00", "finalPercent": "85.00", "finalLetter": "B+"},
  {"name": "Пән 13", "groups": [{"code": "S13 1000-1-P", "teacher": "", "weeks": {"1": "н.п.", "2": "н.п.", "3": "90", "4": "н.п.", "5": "н.п.", "6": "100", "7": "80", "8": "н.п.", "9": "95", "10": "90", "11": "н.п.", "12": "н.п.", "13": "90", "14": "н.п.", "15": "95"}, "tk1": "90.0", "tk2": "92.5"}, {"code": "S13 1000-2-SRSP", "teacher": "", "weeks": {"1": "н.п.", "2": "н.п.", "3": "н.п.", "4": "н.п.", "5": "н.п.", "6": "80", "7": "н.п.", "8": "н.п.", "9": "н.п.", "10": "н.п.", "11": "н.п.", "12": "н.п.", "13": "н.п.", "14": "85", "15": "н.п."}, "tk1": "80.0", "tk2": "85.0"}], "tk1": "87.0", "rk1": "85", "r1": "86.0", "tk2": "90.25", "rk2": "88", "r2": "89.5", "admission": "88", "finalControl": "95.00", "finalPercent": "91.00", "finalLetter": "A-"},
];

test('real pages, no typed marks: our rule gives Platonus’ own group ТК, ТК ОБЩ., РК, Р, admission and final', () => {
  assert.equal(REAL.length, 13);
  for (const r of REAL) {
    const s = sub(r);
    for (const half of [1, 2] as const) {
      const h = halfOf(s, half);
      assert.ok(h, `${r.name} half ${half}`);
      s.groups.forEach((g, i) => near(h.groups[i], mark(half === 1 ? g.tk1 : g.tk2)!, 0.006, `${r.name} ${g.code} ТК${half}`));
      near(h.tk, mark(half === 1 ? r.tk1 : r.tk2)!, 0.006, `${r.name} ТК${half} ОБЩ.`);
      assert.equal(h.rk, mark(half === 1 ? r.rk1 : r.rk2), `${r.name} РК${half}`);
      near(h.r, mark(half === 1 ? r.r1 : r.r2)!, 0.006, `${r.name} Р${half}`);
    }
    const p = predict(s);
    assert.equal(roundPl(p.admission!), mark(r.admission), `${r.name} admission`);
    assert.equal(p.admitted, true);
    near(roundPl(p.final!), mark(r.finalPercent)!, 1, `${r.name} final`); // 12 of 13 exact, one is 1 off in Platonus' own rounding
    assert.equal(p.need, null); // the exam is in
    assert.equal(p.typedCount, 0);
  }
});

test('group ТК: numbers count, «н» is 0, «н.п.» and empty are skipped, a typed mark fills an empty cell only', () => {
  const g = grp('A-1-L', { '1': '80', '2': 'н', '3': 'н.п.', '4': '100', '9': '90' });
  assert.deepEqual(groupMarks(g, 'A-1-L', 1), [80, 0, 100]);
  assert.deepEqual(groupMarks(g, 'A-1-L', 1, { 'A-1-L|5': 70, 'A-1-L|1': 10, 'A-1-L|3': 50 }), [80, 0, 100, 70]);
  assert.deepEqual(groupMarks(g, 'A-1-L', 2), [90]);
  assert.deepEqual(emptyWeeks(g), [5, 6, 7, 8, 10, 11, 12, 13, 14, 15]);
  assert.ok(!emptyWeeks(g).includes(3), '«н.п.» is read-only: no input slot');
});

test('weights: lecture 0.2, СРСП 0.3, practical groups share the rest; one group is 1', () => {
  const r = (xs: number[]) => xs.map(x => Math.round(x * 1000) / 1000);
  assert.deepEqual(r(groupWeights(['lecture', 'lab', 'srsp'])), [0.2, 0.5, 0.3]);
  assert.deepEqual(r(groupWeights(['practice', 'srsp'])), [0.7, 0.3]);
  assert.deepEqual(r(groupWeights(['lecture', 'practice', 'lab', 'srsp'])), [0.2, 0.25, 0.25, 0.3]);
  assert.deepEqual(r(groupWeights(['lecture', 'srsp'])), [0.4, 0.6]);
  assert.deepEqual(groupWeights(['practice']), [1]);
});

test('partial typed marks: only the touched half is recomputed, the other keeps Platonus’ printed values', () => {
  // first half graded and printed, second half empty in the lecture and practice
  const s = sub({
    groups: [grp('B-1-L', { '1': '90', '8': '80' }), grp('B-2-P', { '1': '70', '2': '80' }), grp('B-3-SRSP', { '7': '60', '15': '100' })],
    tk1: '74', rk1: '73', r1: '73.9',
  });
  const base = predict(s);
  assert.equal(base.h1!.r, 73.9); // printed value wins while untouched
  near(base.h2!.r, (0.4 * 80 + 0.6 * 100 + (80 + 100) / 2) / 2, 1e-9, 'Р2 from real marks only (no practice mark yet → lecture + СРСП)');
  const typed = { 'B-2-P#1|9': 60, 'B-2-P#1|10': 80 };
  const p = predict(s, typed);
  assert.equal(p.h1!.r, 73.9);
  const tk2 = 0.2 * 80 + 0.5 * 70 + 0.3 * 100, rk2 = (80 + 70 + 100) / 3;
  near(p.h2!.tk, tk2, 1e-9, 'ТК2'); near(p.h2!.rkRaw, rk2, 1e-9, 'РК2'); assert.equal(p.h2!.rk, 83);
  near(p.admission, (73.9 + (tk2 + rk2) / 2) / 2, 1e-9, 'admission');
  // weeks are still empty in this term: no «admitted» verdict and no exam table yet
  assert.equal(p.complete, false); assert.ok(p.open > 0); assert.equal(p.admitted, null); assert.equal(p.need, null);
  assert.equal(p.typedCount, 2);
});

test('admission below 50: not admitted, no exam table', () => {
  const s = sub({ groups: [grp('C-1-P', done({ '1': '40', '8': '30', '2': '', '9': '', '10': '', '11': '' }))] });
  assert.equal(predict(s).admitted, null, 'four empty weeks left: no verdict');
  const p = predict(sub({ groups: [grp('C-1-P', done({ '1': '40', '8': '30' }))] }));
  assert.equal(p.admitted, false);
  assert.equal(p.need, null);
  const q = predict(s, { 'C-1-P#0|9': 100, 'C-1-P#0|10': 100, 'C-1-P#0|11': 100, 'C-1-P#0|2': 100 });
  assert.equal(q.admitted, true);
});

test('empty subjects: no groups or no marks give no prediction; one half only is partial', () => {
  for (const s of [sub({}), sub({ groups: [grp('D-1-L', {})] }), sub({ groups: [grp('D-1-L', { '1': 'н.п.' })] })]) {
    const p = predict(s);
    assert.equal(p.h1, null); assert.equal(p.h2, null); assert.equal(p.admission, null); assert.equal(p.admitted, null); assert.equal(p.need, null);
  }
  const one = predict(sub({ groups: [grp('D-1-L', {})] }), { 'D-1-L#0|3': 80 });
  assert.equal(one.partial, true); assert.equal(one.admission, 80); assert.equal(one.admitted, null);
});

test('typed marks: parse, set, clear, store key, damaged storage', () => {
  assert.equal(parseTyped(''), null); assert.equal(parseTyped('85'), 85); assert.equal(parseTyped('88,5'), 88.5);
  assert.equal(parseTyped('101'), 'invalid'); assert.equal(parseTyped('-1'), 'invalid'); assert.equal(parseTyped('abc'), 'invalid');
  let t = setTyped({}, 'Пән', slotKey('A', 9), 80);
  t = setTyped(t, 'Пән', slotKey('A', 10), 90);
  t = setTyped(t, 'Басқа', slotKey('B', 2), 70);
  assert.deepEqual(t, { 'Пән': { 'A|9': 80, 'A|10': 90 }, 'Басқа': { 'B|2': 70 } });
  t = setTyped(t, 'Басқа', 'B|2', null);
  assert.deepEqual(Object.keys(t), ['Пән']);
  assert.deepEqual(clearSubject(t, 'Пән'), {});
  assert.equal(storageKey(7, 2026, 1), 'siva.sesscalc.v1:7:2026:1');
  assert.equal(storageKey(null, 2026, -1), 'siva.sesscalc.v1:guest:2026:-1');
  assert.deepEqual(cleanTyped(null), {}); assert.deepEqual(cleanTyped([1]), {});
  assert.deepEqual(cleanTyped({ a: { 'x|3': 50, 'x|4': 150, bad: 3, 'x|5': '9' }, b: 'no', c: {} }), { a: { 'x|3': 50 } });
});

test('admitted on the printed (rounded) admission: 49.6 → 50 admitted with an exam table, 49.4 → 49 not', () => {
  // one practice group: Р = ТК = РК, so the admission is the mean of the two halves' marks
  const at = (a: number, b: number) => predict(sub({ groups: [grp('E-1-P', done({ '1': String(a), '8': String(b) }))] }));
  const yes = at(49.2, 50);
  assert.ok(Math.abs(yes.admission! - 49.6) < 1e-9);
  assert.equal(roundPl(yes.admission!), 50);
  assert.equal(yes.admitted, true);
  assert.ok(yes.need && yes.need.some(n => n.need != null), 'the exam table is shown and reachable');
  const no = at(48.8, 50);
  assert.ok(Math.abs(no.admission! - 49.4) < 1e-9);
  assert.equal(roundPl(no.admission!), 49);
  assert.equal(no.admitted, false);
  assert.equal(no.need, null);
});

test('two groups with the same code keep their own slots; a stale typed key (cell since graded) changes nothing', () => {
  const s = sub({ groups: [grp('F-1-P', { '1': '80' }), grp('F-1-P', { '1': '60' })], r1: '70', tk1: '70', rk1: '70' });
  assert.notEqual(groupId(s.groups[0], 0), groupId(s.groups[1], 1));
  const p = predict(s, { [slotKey(groupId(s.groups[0], 0), 2)]: 100 });
  assert.deepEqual(p.h1!.groups, [90, 60]);
  assert.equal(p.typedCount, 1);
  // a key for week 1, already graded: ignored, Platonus' printed Р1 stays
  const q = predict(s, { [slotKey(groupId(s.groups[0], 0), 1)]: 0 });
  assert.equal(q.h1!.r, 70);
  assert.equal(q.typedCount, 0);
});

test('the term is still running: Р2 started but empty weeks left → no «admitted», only after every empty week has a mark', () => {
  // the owner's case (2026-11-27): weeks 1–7 graded, 8–10 graded, 11–15 not yet
  const w: Record<string, string> = {};
  for (let i = 1; i <= 10; i++) w[String(i)] = '90';
  const s = sub({ groups: [grp('F-1-P', w)] });
  const p = predict(s);
  assert.ok(p.h2 != null, 'Р2 is computed from the marks so far');
  assert.equal(p.open, 5); assert.equal(p.complete, false); assert.equal(p.admitted, null); assert.equal(p.need, null);
  const typed: Record<string, number> = {};
  for (let i = 11; i <= 15; i++) typed[`F-1-P#0|${i}`] = 70;
  const q = predict(s, typed);
  assert.equal(q.open, 0); assert.equal(q.complete, true); assert.equal(q.admitted, true); assert.ok(q.need);
  // a finished past term with Platonus' printed admission is complete even if a cell stayed empty
  const past = predict(sub({ groups: [grp('F-1-P', { '1': '90', '8': '90' })], admission: '90' }));
  assert.equal(past.complete, true); assert.equal(past.admitted, true);
});

/* ---------- the main path: one average for the remaining weeks ---------- */
// a term in its 10th week: one practice group graded in weeks 1–10, weeks 11–15 empty
const mid = (marks: number[]) => sub({ groups: [grp('M-1-P', Object.fromEntries(marks.map((m, i) => [String(i + 1), String(m)])))] });

test('fill remaining weeks: every empty cell of every group gets the average, graded cells untouched; null clears', () => {
  const s = sub({ groups: [grp('A-1-L', { '1': '80', '2': 'н', '3': 'н.п.' }), grp('A-2-P', done({ '1': '70', '9': '' }))] });
  const slots = emptySlots(s);
  assert.equal(slots.length, 12 + 1);
  assert.ok(!slots.includes('A-1-L#0|1') && !slots.includes('A-1-L#0|3'));
  const t = fillRemaining(s, 70);
  assert.deepEqual(Object.keys(t).sort(), [...slots].sort());
  assert.ok(Object.values(t).every(v => v === 70));
  assert.deepEqual(fillRemaining(s, null), {});
  assert.equal(fillRemaining(s, 150)['A-2-P#1|9'], 100, 'clamped to 0–100');
  // filling every remaining week closes the term: a verdict appears
  assert.equal(predict(s).admitted, null);
  const p = predict(s, t);
  assert.equal(p.open, 0); assert.equal(p.complete, true); assert.equal(p.admitted, true);
  assert.equal(uniformAvg(s, t), 70);
  assert.equal(uniformAvg(s, {}), null);
  assert.equal(uniformAvg(s, { ...t, 'A-2-P#1|9': 90 }), 'mixed');
  assert.equal(uniformAvg(s, { 'A-2-P#1|9': 90 }), 'mixed', 'only some weeks filled');
  assert.equal(weeksLeft(s), 12);
  assert.equal(weeksLeft(s, t), 0);
  // a gap before the last graded week is not «ahead»: weeks 11–15 are
  const gap = sub({ groups: [grp('G-1-P', { '1': '80', '10': '70' }), grp('G-2-L', { '3': '90' })] });
  assert.equal(weeksLeft(gap), 5);
});

test('minimum average for admission: the lowest whole average that is admitted, the one below is not', () => {
  // weeks 1–7 at 40, 8–10 at 40, weeks 11–15 empty: Р1 = 40, Р2 = (3·40 + 5·x) / 8 → (40 + Р2) / 2 ≥ 49.5 → Р2 ≥ 59 → x ≥ 70.4 → 71
  const s = mid([40, 40, 40, 40, 40, 40, 40, 40, 40, 40]);
  const x = minAvgForAdmission(s);
  assert.equal(x, 71);
  assert.equal(predict(s, fillRemaining(s, x)).admitted, true);
  assert.equal(predict(s, fillRemaining(s, x! - 1)).admitted, false);
  // already safe: 0 is enough; hopeless: null
  assert.equal(minAvgForAdmission(mid([90, 90, 90, 90, 90, 90, 90, 90, 90, 90])), 0);
  assert.equal(minAvgForAdmission(mid([0, 0, 0, 0, 0, 0, 0, 0, 0, 0])), null);
  // nothing left to fill
  assert.equal(minAvgForAdmission(sub({ groups: [grp('C-1-P', done({ '1': '40', '8': '30' }))] })), null);
});

test('subject status in words: admitted, not admitted, risky, open, exam in, nothing; risky first', () => {
  const st = (s: GradeSubject) => subjectStatus(s);
  const open = st(mid([80, 80, 80, 80, 80, 80, 80, 80, 80, 80]));
  assert.equal(open.kind, 'open'); assert.equal(open.weeksLeft, 5); assert.equal(open.admission, 80); assert.equal(open.minAvg, 0);
  const risky = st(mid([40, 40, 40, 40, 40, 40, 40, 40, 40, 40]));
  assert.equal(risky.kind, 'risky'); assert.equal(risky.admission, 40); assert.equal(risky.minAvg, 71);
  assert.equal(st(mid([0, 0, 0, 0, 0, 0, 0, 0, 0, 0])).kind, 'risky');
  assert.equal(st(sub({ groups: [grp('C-1-P', done({ '1': '40', '8': '30' }))] })).kind, 'not-admitted');
  assert.equal(st(sub({ groups: [grp('C-1-P', done({ '1': '80', '8': '70' }))] })).kind, 'admitted');
  assert.equal(st(sub(REAL[0])).kind, 'exam');
  assert.equal(st(sub({})).kind, 'none');
  // a closed term with an exam mark: Platonus' printed admission is shown while nothing is typed
  const examIn = sub({ groups: [grp('P-1-L', done({ '1': '90', '9': '95' }))], admission: '81', finalControl: '35' });
  assert.deepEqual([st(examIn).kind, st(examIn).admission], ['exam', 81]);
  // the student's own answer changes the status: 75 in the remaining weeks admits the risky subject
  const s = mid([40, 40, 40, 40, 40, 40, 40, 40, 40, 40]);
  assert.equal(subjectStatus(s, fillRemaining(s, 75)).kind, 'admitted');
  assert.equal(subjectStatus(s, fillRemaining(s, 30)).kind, 'not-admitted');
  const order = (['admitted', 'open', 'none', 'risky', 'exam', 'not-admitted'] as const).slice().sort((a, b) => STATUS_RANK[a] - STATUS_RANK[b]);
  assert.deepEqual(order, ['not-admitted', 'risky', 'open', 'admitted', 'exam', 'none']);
});

test('Platonus «недоп.»: with empty weeks it only means the marks are incomplete; with none left it is final', async () => {
  const { examWord, forCalc, pendingNotAdmitted } = await import('./session-calc');
  assert.equal(examWord(' недоп. '), 'not-admitted'); assert.equal(examWord('Недопуск'), 'not-admitted');
  assert.equal(examWord('н'), 'no-show'); assert.equal(examWord('85'), null); assert.equal(examWord(''), null);
  // «недоп.» + 62 printed, weeks 11–15 still empty: open, the forecast decides (62 is not a verdict)
  const running = sub({ groups: [grp('N-1-P', Object.fromEntries([1, 2, 3, 4, 5, 6, 7, 8, 9, 10].map(w => [String(w), '62'])))], admission: '62', finalControl: 'недоп.' });
  assert.equal(pendingNotAdmitted(running), true);
  assert.equal(forCalc(running).finalControl, '');
  const r = subjectStatus(running);
  assert.equal(r.kind, 'open'); assert.equal(r.platonus, 'not-admitted'); assert.equal(r.weeksLeft, 5);
  assert.equal(subjectStatus(running, fillRemaining(forCalc(running), 70)).kind, 'admitted');
  // the same «недоп.» + 62 with no empty week left: Platonus' verdict stands, the admission number is kept
  const final = sub({ groups: [grp('N-1-P', done({ '1': '62', '8': '62' }))], admission: '62', finalControl: 'недоп.' });
  assert.equal(pendingNotAdmitted(final), false);
  const f = subjectStatus(final);
  assert.deepEqual([f.kind, f.admission, f.platonus], ['not-admitted', 62, 'not-admitted']);
  // «н» in the exam column: did not come to the exam, never «admitted»
  const absent = sub({ groups: [grp('N-1-P', done({ '1': '80', '8': '80' }))], admission: '80', finalControl: 'н' });
  assert.equal(subjectStatus(absent).kind, 'no-show');
  assert.equal(STATUS_RANK['no-show'], STATUS_RANK['not-admitted']);
});

test('a half with only «н.п.» never closes: no «unreachable», the status stays open, not risky', async () => {
  const { admissionUnreachable } = await import('./session-calc');
  // weeks 1–5 at 90, 6–7 empty, 8–15 «н.п.»: the second half has no mark, so no verdict can come
  const weeks: Record<string, string> = { '1': '90', '2': '90', '3': '90', '4': '90', '5': '90' };
  for (let w = 8; w <= 15; w++) weeks[String(w)] = 'н.п.';
  const s = sub({ groups: [grp('H-1-P', weeks)] });
  assert.equal(minAvgForAdmission(s), null);
  assert.equal(admissionUnreachable(s), false);
  const st = subjectStatus(s);
  assert.equal(st.kind, 'open'); assert.equal(st.unreachable, false);
  // a really hopeless subject is still «unreachable»
  const zero = mid([0, 0, 0, 0, 0, 0, 0, 0, 0, 0]);
  assert.equal(admissionUnreachable(zero), true);
  assert.equal(subjectStatus(zero).kind, 'risky');
});
