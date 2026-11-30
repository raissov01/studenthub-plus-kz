import assert from 'node:assert/strict';
import { test } from 'node:test';
import { readCronRuns } from './admin-health';

const current = { partial: false, failed: false };
const completion = '2026-12-01T01:49:35.623692123+05:00';
const attemptAt = '2026-12-01T02:49:35Z';

test('cron report preserves valid states and distinguishes a partial KATU attempt', () => {
  const katu = { endpoint: '/api/cron/katu-timetable', state: 'stale', lastSuccessAt: completion, lastAttempt: { state: 'partial', at: attemptAt } };
  const disabled = { endpoint: '/api/cron/platonus', state: 'disabled', lastSuccessAt: null };
  assert.deepEqual(readCronRuns([katu, disabled], current), [katu, { ...disabled, lastAttempt: null }]);
});

test('cron report treats future enum values and malformed rows as unavailable', () => {
  const row = { endpoint: '/api/cron/future-job', lastSuccessAt: completion };
  const attempt = { state: 'timed_out', at: attemptAt };
  assert.deepEqual(readCronRuns([null, 'tasks', {}, { endpoint: 'constructor' }, { ...row, state: 'toString', lastAttempt: attempt }], current), [
    { ...row, state: 'unknown', lastAttempt: { state: 'unknown', at: attemptAt } },
  ]);
  assert.deepEqual(readCronRuns([null, {}], current), []);
});

test('cron report rejects invalid completion and attempt timestamps', () => {
  const row = { endpoint: '/api/cron/katu-timetable', state: 'recent' };
  for (const value of ['invalid', '2026-02-30T04:00:00Z', '', 1796100000000, {}]) {
    assert.deepEqual(readCronRuns([{ ...row, lastSuccessAt: value, lastAttempt: { state: 'ok', at: value } }], current), [
      { ...row, state: 'unknown', lastSuccessAt: null, lastAttempt: { state: 'unknown', at: null } },
    ]);
  }
  assert.equal(readCronRuns([{ ...row, lastSuccessAt: null, lastAttempt: 'unavailable' }], current)[0].lastAttempt?.state, 'unknown');
});

test('legacy completion timestamps require a valid, current report', () => {
  const row = { endpoint: '/api/cron/feedback', lastSuccessAt: completion };
  assert.equal(readCronRuns([row], current)[0].state, 'recorded');
  assert.equal(readCronRuns([row], { ...current, partial: true })[0].state, 'unknown');
  assert.equal(readCronRuns([{ ...row, state: 'recent' }], { ...current, failed: true })[0].state, 'unknown');
  assert.equal(readCronRuns([{ ...row, state: 'no_success', lastSuccessAt: null }], current)[0].state, 'no_success');
  assert.equal(readCronRuns([{ ...row, state: 'no_success' }], current)[0].state, 'unknown');
});
