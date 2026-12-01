/* The focus timer: absolute end instants, the 90 % rule, the Almaty day line, a broken or missing storage.
   Run: npx tsx --test src/lib/focus.test.ts */
import { afterEach, beforeEach, test } from 'node:test';
import assert from 'node:assert/strict';
import { clock, cleanState, configure, finish, IDLE, MIN_MS, PRESETS, progress, remainingMs, restFor, settle, start, stop, toIdle, validWork } from './focus';
import { advance, dismiss, FOCUS_KEY, readFocus, resetFocusMemory, setPlan, startSession, stopSession } from './focus-store';
import { clearLog, fmtDuration, readLog, STUDYLOG_KEY } from './studylog';

// 2026-12-02 10:00 Almaty (UTC+5) = 05:00Z
const T0 = Date.UTC(2026, 11, 2, 5, 0, 0);
const at = (ms: number) => T0 + ms * MIN_MS;
const run25 = () => start(IDLE, T0);

class Fixture {
  private m = new Map<string, string>();
  failWrites = false;
  getItem(k: string) { return this.m.has(k) ? this.m.get(k)! : null; }
  setItem(k: string, v: string) { if (this.failWrites) throw new DOMException('fixture', 'QuotaExceededError'); this.m.set(k, String(v)); }
  removeItem(k: string) { this.m.delete(k); }
}
let ls: Fixture;
beforeEach(() => {
  ls = new Fixture();
  Object.defineProperty(globalThis, 'localStorage', { configurable: true, value: ls });
  resetFocusMemory(); clearLog();
});
afterEach(() => { Reflect.deleteProperty(globalThis, 'localStorage'); resetFocusMemory(); });

test('a session is an absolute interval: what is left comes from endsAt, not from counting', () => {
  const s = run25();
  assert.equal(s.phase, 'running');
  assert.equal(s.endsAt, at(25));
  assert.equal(remainingMs(s, at(0)), 25 * MIN_MS);
  assert.equal(clock(remainingMs(s, at(0))), '25:00');
  // the page was closed for 10 minutes and looked at again: the same instants give the right time
  assert.equal(clock(remainingMs(s, at(10) + 30_000)), '14:30');
  assert.equal(clock(remainingMs(s, at(24) + 59_100)), '00:01');
  assert.equal(remainingMs(s, at(40)), 0);
  assert.ok(Math.abs(progress(s, at(5)) - 0.2) < 1e-9);
});

test('a clock set back cannot show more than the phase is long', () => {
  const s = run25();
  assert.equal(remainingMs(s, T0 - 3 * 3600_000), 25 * MIN_MS);
});

test('the work part ends once: rest follows, then done; the credit is yielded a single time', () => {
  const s = run25();
  assert.equal(settle(s, at(24)).credit, null);
  const a = settle(s, at(25));
  assert.equal(a.state.phase, 'break');
  assert.equal(a.state.endsAt, at(30));
  assert.deepEqual(a.credit, { day: '2026-12-02', minutes: 25, subject: '' });
  assert.equal(settle(a.state, at(26)).credit, null, 'settling the rest again gives nothing');
  assert.equal(settle(a.state, at(26)).state, a.state);
  const b = settle(a.state, at(31));
  assert.equal(b.state.phase, 'done');
  assert.equal(b.state.credited, 25);
  // looked at only after everything is over: running -> done in one step, still one credit
  const late = settle(s, at(500));
  assert.equal(late.state.phase, 'done');
  assert.equal(late.credit?.minutes, 25);
});

test('no rest: the work part goes straight to done', () => {
  const s = start(configure(IDLE, { work: 30, rest: 0 }), T0);
  assert.equal(settle(s, at(30)).state.phase, 'done');
});

test('stopping: 90 % of the work part counts the minutes passed, less counts nothing', () => {
  const s = run25();
  assert.deepEqual(finish(s, at(22)), { counted: false, minutes: 0, elapsedMin: 22 }, '22 of 25 is 88 %');
  const f = finish(s, at(22) + 30_000); // 22.5 min = exactly 90 %
  assert.equal(f.counted, true);
  assert.equal(f.minutes, 22);
  const early = stop(s, at(5));
  assert.equal(early.counted, false);
  assert.equal(early.credit, null);
  assert.equal(early.state.phase, 'idle');
  assert.equal(early.state.work, 25, 'the chosen length is kept');
  const late = stop(s, at(23));
  assert.deepEqual(late.credit, { day: '2026-12-02', minutes: 23, subject: '' });
  // a stop after the end is a normal end
  assert.equal(stop(s, at(26)).credit?.minutes, 25);
  // stopping the rest gives nothing new
  const inRest = settle(s, at(26)).state;
  assert.equal(stop(inRest, at(27)).credit, null);
  assert.equal(stop(IDLE, at(1)).credit, null);
});

test('the day of a session is the Almaty day it ended: 23:50 + 25 min lands on the next day', () => {
  const start2350 = Date.UTC(2026, 8, 30, 18, 50, 0); // 23:50 on 30 Sep, UTC+5
  const s = start(configure(IDLE, { subject: 's1' }), start2350);
  const c = settle(s, start2350 + 25 * MIN_MS).credit;
  assert.deepEqual(c, { day: '2026-10-01', minutes: 25, subject: 's1' });
  // the same instants an hour earlier stay on the same day
  const s2 = start(IDLE, Date.UTC(2026, 8, 30, 17, 0, 0));
  assert.equal(settle(s2, Date.UTC(2026, 8, 30, 17, 25, 0)).credit?.day, '2026-09-30');
  // UTC date is not the Almaty date: 19:30Z on 30 Sep is already 1 Oct in Almaty
  assert.equal(settle(start(IDLE, Date.UTC(2026, 8, 30, 19, 0, 0)), Date.UTC(2026, 8, 30, 19, 25, 0)).credit?.day, '2026-10-01');
});

test('lengths: presets, own 5–120, the rest follows a fifth of the work', () => {
  assert.deepEqual(PRESETS.map(p => [p.work, p.rest]), [[25, 5], [50, 10]]);
  assert.equal(restFor(25), 5);
  assert.equal(restFor(50), 10);
  assert.equal(restFor(5), 1);
  assert.equal(restFor(120), 24);
  assert.ok(validWork(5) && validWork(120));
  assert.ok(!validWork(4) && !validWork(121) && !validWork(7.5) && !validWork('25'));
  const c = configure(IDLE, { work: 40 });
  assert.deepEqual([c.work, c.rest], [40, 8]);
  assert.equal(configure(IDLE, { work: 3 }).work, 25, 'an out-of-range length is ignored');
  assert.equal(configure(run25(), { work: 50 }).work, 25, 'no change while running');
});

test('cleanState: junk is idle, the end instants are recomputed, an old session is dropped', () => {
  for (const bad of [null, undefined, 5, 'x', [], {}, { phase: 'running' }, { phase: 'running', startedAt: 'x' }, { phase: 'nope', startedAt: T0 }]) {
    assert.equal(cleanState(bad, T0).phase, 'idle');
  }
  const s = cleanState({ phase: 'running', work: 25, rest: 5, subject: 'a', startedAt: T0, endsAt: 1 }, at(3));
  assert.equal(s.endsAt, at(25), 'endsAt is derived from startedAt, not trusted');
  assert.equal(cleanState({ phase: 'running', work: 9999, rest: 5, startedAt: T0 }, at(1)).work, 25);
  assert.equal(cleanState({ phase: 'running', work: 25, rest: 5, startedAt: T0 }, at(25 + 24 * 60 + 1)).phase, 'idle', 'ended more than a day ago');
  assert.equal(cleanState({ phase: 'running', work: 25, rest: 5, startedAt: T0 }, at(25 + 60)).phase, 'running', 'ended an hour ago: still credited when looked at');
  assert.equal(cleanState({ phase: 'running', work: 25, rest: 5, startedAt: T0 + 3 * 24 * 3600_000 }, T0).phase, 'idle', 'started days in the future');
  assert.equal(toIdle(s).subject, 'a');
});

test('the store: a reload sees the same end time; the finished session is logged once', () => {
  setPlan({ work: 25, subject: 'math' }, T0);
  startSession(T0);
  assert.ok(ls.getItem(FOCUS_KEY));
  // «the page is closed and opened again 12 minutes later»: nothing but storage survives
  resetFocusMemory();
  const back = readFocus(at(12));
  assert.equal(back.phase, 'running');
  assert.equal(clock(remainingMs(back, at(12))), '13:00');
  // reopened after the end: caught up, logged once, even if looked at several times and from a second «tab»
  resetFocusMemory();
  assert.equal(advance(at(26)).phase, 'break');
  assert.equal(advance(at(26)).phase, 'break');
  resetFocusMemory();
  assert.equal(advance(at(27)).phase, 'break');
  const day = readLog(at(27))['2026-12-02'];
  assert.equal(day.focusMin, 25);
  assert.deepEqual(day.bySubject, { math: 25 });
  assert.equal(advance(at(40)).phase, 'done');
  assert.equal(readLog(at(40))['2026-12-02'].focusMin, 25);
  assert.equal(dismiss(at(41)).phase, 'idle');
});

test('the store: stopping below 90 % leaves the log alone, above it adds the minutes', () => {
  startSession(T0);
  const r = stopSession(at(10));
  assert.equal(r.counted, false);
  assert.deepEqual(readLog(at(10)), {});
  startSession(at(11));
  const r2 = stopSession(at(11 + 24));
  assert.equal(r2.counted, true);
  assert.equal(readLog(at(40))['2026-12-02'].focusMin, 24);
});

test('a broken stored value reads as idle; the next start overwrites it', () => {
  ls.setItem(FOCUS_KEY, '{not json');
  assert.equal(readFocus(T0).phase, 'idle');
  ls.setItem(STUDYLOG_KEY, '[1,2');
  assert.deepEqual(readLog(T0), {});
  startSession(T0);
  assert.equal(readFocus(T0).phase, 'running');
});

test('no usable storage: the timer and the log work from memory', () => {
  Reflect.deleteProperty(globalThis, 'localStorage');
  resetFocusMemory(); clearLog();
  startSession(T0);
  assert.equal(readFocus(at(5)).phase, 'running');
  assert.equal(stopSession(at(24)).counted, true);
  assert.equal(readLog(at(24))['2026-12-02'].focusMin, 24);
});

test('a write that fails (quota) keeps the state in memory', () => {
  startSession(T0);
  ls.failWrites = true;
  const out = stopSession(at(24));
  assert.equal(out.counted, true);
  assert.equal(readFocus(at(24)).phase, 'idle');
  assert.equal(readLog(at(24))['2026-12-02'].focusMin, 24);
});

test('durations in the totals line: minutes, hours and minutes, whole hours', () => {
  const kk = (a: string) => a, ru = (_a: string, b: string) => b;
  assert.deepEqual([0, 45, 80, 120, 380].map(m => fmtDuration(m, kk)), ['0 мин', '45 мин', '1 сағ 20 мин', '2 сағ', '6 сағ 20 мин']);
  assert.equal(fmtDuration(80, ru), '1 ч 20 мин');
});
