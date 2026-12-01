/* The study log: per-day counters on the device, levels of the activity grid, the 120-day cut, broken storage,
   contrast of the grid's colour tokens. Run: npx tsx --test src/lib/studylog.test.ts */
import { afterEach, beforeEach, test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { addDays } from './calendar';
import { applyPatch, bump, clearLog, cleanLog, dayUnits, gridWeeks, isEmptyLog, KEEP_DAYS, lastDays, levelOf, periodTotals, quizDays, quizzesThisWeek, readLog, STUDYLOG_KEY, todayTotals, weekStart, weekTotals } from './studylog';

const TODAY = '2026-12-02'; // Wednesday
const NOW = Date.UTC(2026, 11, 2, 5, 0, 0);

class Fixture {
  private m = new Map<string, string>();
  getItem(k: string) { return this.m.has(k) ? this.m.get(k)! : null; }
  setItem(k: string, v: string) { this.m.set(k, String(v)); }
  removeItem(k: string) { this.m.delete(k); }
}
let ls: Fixture;
beforeEach(() => { ls = new Fixture(); Object.defineProperty(globalThis, 'localStorage', { configurable: true, value: ls }); clearLog(); });
afterEach(() => { Reflect.deleteProperty(globalThis, 'localStorage'); clearLog(); });

test('a new device has an empty log', () => {
  assert.deepEqual(readLog(NOW), {});
  assert.ok(isEmptyLog(readLog(NOW)));
  assert.equal(weekTotals(readLog(NOW), TODAY).days, 0);
});

test('levels: 0, 1–2, 3–5, 6–9, 10+ units; a unit is a card or 5 minutes of focus', () => {
  const l = [0, 1, 2, 3, 5, 6, 9, 10, 40].map(levelOf);
  assert.deepEqual(l, [0, 1, 1, 2, 2, 3, 3, 4, 4]);
  assert.equal(dayUnits({ cards: 3, focusMin: 14 }), 5);
  assert.equal(dayUnits(undefined), 0);
});

test('5 reviewed cards put today into level 2', () => {
  for (let i = 0; i < 5; i++) bump(TODAY, { cards: 1 }, NOW);
  const cell = gridWeeks(readLog(NOW), TODAY).flat().find(c => c.ymd === TODAY)!;
  assert.equal(cell.cards, 5);
  assert.equal(cell.level, 2);
});

test('bump adds up, keeps minutes by subject, ignores junk', () => {
  bump(TODAY, { focusMin: 25, subject: 'a' }, NOW);
  bump(TODAY, { focusMin: 50, subject: 'b' }, NOW);
  bump(TODAY, { focusMin: 25, subject: 'a' }, NOW);
  bump(TODAY, { cards: 3 }, NOW);
  assert.deepEqual(readLog(NOW)[TODAY], { cards: 3, focusMin: 100, bySubject: { a: 50, b: 50 } });
  const before = readLog(NOW);
  bump('not-a-day', { cards: 1 }, NOW);
  bump(TODAY, { cards: -4, focusMin: NaN }, NOW);
  bump(TODAY, {}, NOW);
  assert.equal(readLog(NOW), before, 'nothing changed, nothing rewritten');
  assert.equal(applyPatch({}, TODAY, { cards: 1.9 })[TODAY].cards, 1);
});

test('days older than 120 are cut on write and ignored on read', () => {
  const old = addDays(TODAY, -KEEP_DAYS), keep = addDays(TODAY, -(KEEP_DAYS - 1));
  ls.setItem(STUDYLOG_KEY, JSON.stringify({ [old]: { cards: 5, focusMin: 0, bySubject: {} }, [keep]: { cards: 2, focusMin: 0, bySubject: {} } }));
  assert.deepEqual(Object.keys(readLog(NOW)), [keep]);
  bump(TODAY, { cards: 1 }, NOW);
  assert.deepEqual(Object.keys(JSON.parse(ls.getItem(STUDYLOG_KEY)!)).sort(), [keep, TODAY]);
});

test('a broken stored value is an empty log, without an error', () => {
  for (const raw of ['{oops', 'null', '[1]', '"x"', '{"2026-12-02":5}', '{"2026-12-02":{"cards":"many"}}', '{"junk":{"cards":1}}']) {
    ls.setItem(STUDYLOG_KEY, raw);
    clearLog(); ls.setItem(STUDYLOG_KEY, raw);
    assert.deepEqual(readLog(NOW), {}, raw);
  }
  assert.deepEqual(cleanLog({ [TODAY]: { cards: 2, focusMin: 'x', bySubject: { a: 'x', '': 5 } } }, TODAY), { [TODAY]: { cards: 2, focusMin: 0, bySubject: {} } });
});

test('the grid: 12 weeks of 7 days, Monday first, the current week last, days after today flagged', () => {
  const g = gridWeeks({}, TODAY);
  assert.equal(g.length, 12);
  assert.ok(g.every(w => w.length === 7));
  assert.equal(weekStart(TODAY), '2026-11-30');
  assert.equal(g[11][0].ymd, '2026-11-30');
  assert.equal(g[11][2].ymd, TODAY);
  assert.deepEqual(g[11].map(c => c.future), [false, false, false, true, true, true, true]);
  assert.equal(g[0][0].ymd, addDays('2026-11-30', -77));
});

test('week and period totals', () => {
  bump('2026-11-30', { cards: 10, focusMin: 25 }, NOW);
  bump('2026-11-29', { cards: 7 }, NOW); // Sunday of the previous week
  bump(TODAY, { focusMin: 50 }, NOW);
  const log = readLog(NOW);
  assert.deepEqual(weekTotals(log, TODAY), { cards: 10, focusMin: 75, days: 2 });
  assert.deepEqual(todayTotals(log, TODAY), { cards: 0, focusMin: 50, days: 1 });
  assert.deepEqual(periodTotals(log, 7, TODAY), { cards: 17, focusMin: 75, days: 3 });
  assert.equal(lastDays(log, 3, TODAY).map(d => d.ymd).join(), '2026-11-30,2026-12-01,2026-12-02');
});

test('quiz attempts are counted per Almaty day and per week', () => {
  const d = quizDays([{ createdAt: '2026-12-01T20:30:00Z' }, { createdAt: '2026-12-02T01:00:00Z' }, { createdAt: '2026-11-20T10:00:00Z' }, { createdAt: 'x' }]);
  // 20:30Z on 1 Dec is 01:30 on 2 Dec in Almaty
  assert.deepEqual(d, { '2026-12-02': 2, '2026-11-20': 1 });
  assert.equal(quizzesThisWeek(d, TODAY), 2);
});

/* ---------- colours of the grid (app/globals.css) ---------- */
const css = readFileSync(new URL('../app/globals.css', import.meta.url), 'utf8');
const lum = (hex: string) => {
  const c = [1, 3, 5].map(i => parseInt(hex.slice(i, i + 2), 16) / 255).map(v => (v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
  return 0.2126 * c[0] + 0.7152 * c[1] + 0.0722 * c[2];
};
const ratio = (a: string, b: string) => { const x = lum(a), y = lum(b); return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05); };
const block = (head: RegExp) => css.match(new RegExp(head.source + '\\s*\\{([^}]*)\\}', 's'))![1];
const tok = (b: string, name: string) => b.match(new RegExp(`--${name}:\\s*(#[0-9A-Fa-f]{6})`))![1];

test('every filled level of the grid keeps 3:1 against the card in both themes, and levels differ', () => {
  for (const [theme, head] of [['light', /:root:not\(\[data-theme="dark"\]\)/], ['dark', /:root\[data-theme="dark"\]/]] as const) {
    const b = block(head);
    const surface = tok(b, 'surface');
    const levels = [1, 2, 3, 4].map(n => tok(b, `act-${n}`));
    for (const [i, c] of levels.entries()) assert.ok(ratio(c, surface) >= 3, `${theme} level ${i + 1} ${c} on ${surface}: ${ratio(c, surface).toFixed(2)}`);
    assert.equal(new Set(levels).size, 4, `${theme}: four different fills`);
    // each step is easier to see against the card than the one before it (darker in light, lighter in dark)
    for (let i = 1; i < levels.length; i++) assert.ok(ratio(levels[i], surface) > ratio(levels[i - 1], surface), `${theme}: level ${i + 1} is stronger than ${i}`);
  }
});
