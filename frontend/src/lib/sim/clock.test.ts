/* Exam clock: offset from server_now, remaining time from deadline_at, warnings. Run: npx tsx --test src/lib/sim/clock.test.ts */
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { canHideTimer, clockOffset, crossedThreshold, elapsedMs, formatClock, isWarning, remainingMs } from './clock';

const T0 = Date.parse('2026-11-21T10:00:00.000Z');

test('offset = server time minus the round-trip midpoint; a bad timestamp is 0', () => {
  // device clock 90 s behind: sent at T0-90s, answered 200 ms later, the server said T0+100ms
  assert.equal(clockOffset('2026-11-21T10:00:00.100Z', T0 - 90_000, T0 - 90_000 + 200), 90_000);
  assert.equal(clockOffset(T0, T0, T0), 0);
  assert.equal(clockOffset('nonsense', T0, T0), 0);
});

test('remaining time comes from deadline_at and the offset, never from the device clock alone', () => {
  const deadline = '2026-11-21T10:32:00.000Z';
  assert.equal(remainingMs(deadline, T0, 0), 32 * 60_000);
  // the device clock is 5 minutes fast: the offset brings it back
  assert.equal(remainingMs(deadline, T0 + 300_000, -300_000), 32 * 60_000);
  assert.equal(remainingMs(deadline, T0 + 40 * 60_000, 0), 0, 'never negative');
  assert.equal(remainingMs(null, T0, 0), null);
  assert.equal(remainingMs('bad', T0, 0), null);
});

test('elapsed_ms of an op is server time since started_at', () => {
  assert.equal(elapsedMs('2026-11-21T10:00:00.000Z', T0 + 61_500, 0), 61_500);
  assert.equal(elapsedMs('2026-11-21T10:00:00.000Z', T0 - 10, 0), 0);
  assert.equal(elapsedMs(null, T0, 0), 0);
});

test('mm:ss, h:mm:ss, seconds rounded up', () => {
  assert.equal(formatClock(41 * 60_000 + 26_000), '41:26');
  assert.equal(formatClock(1), '00:01');
  assert.equal(formatClock(0), '00:00');
  assert.equal(formatClock(-5), '00:00');
  assert.equal(formatClock(3_845_000), '1:04:05');
});

test('warnings: SAT at 5 min, IELTS at 10 and 5; one announcement per crossing', () => {
  assert.equal(isWarning(5 * 60_000, 'sat'), true);
  assert.equal(isWarning(5 * 60_000 + 1, 'sat'), false);
  assert.equal(isWarning(9 * 60_000, 'ielts_academic'), true);
  assert.equal(isWarning(null, 'sat'), false);
  assert.equal(crossedThreshold(300_500, 299_500, 'sat'), 5);
  assert.equal(crossedThreshold(299_500, 298_500, 'sat'), null, 'already below');
  assert.equal(crossedThreshold(null, 200_000, 'sat'), null, 'a reload below the line does not announce');
  assert.equal(crossedThreshold(600_200, 599_800, 'ielts_academic'), 10);
  assert.equal(crossedThreshold(600_200, 599_800, 'sat'), null);
  assert.equal(crossedThreshold(1000, 0, 'sat'), null, '00:00 is the time-up modal, not a warning');
  assert.equal(canHideTimer('sat'), true);
  assert.equal(canHideTimer('ielts_academic'), false);
});
