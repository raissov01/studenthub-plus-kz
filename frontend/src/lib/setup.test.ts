import assert from 'node:assert/strict';
import test from 'node:test';
import { ringDash, setupCount, setupDone } from './setup';

const acct = { university: 'Сейфуллин университеті', faculty: 'Экономика', course: 2, telegram: false, verified: false };

test('signed out: only the device profile counts', () => {
  const d = setupDone({ signedIn: false, account: null, device: { spec: 'econ', course: 2 } });
  assert.deepEqual(d, { university: false, study: true, trust: false });
  assert.equal(setupCount(d), 1);
  assert.equal(setupDone({ signedIn: false, account: null, device: { spec: '', course: 2 } }).study, false);
});

test('signed in: the account fields, as the server checks them', () => {
  assert.deepEqual(setupDone({ signedIn: true, account: acct, device: { spec: '', course: 0 } }), { university: true, study: true, trust: false });
  assert.equal(setupCount(setupDone({ signedIn: true, account: { ...acct, telegram: true }, device: { spec: '', course: 0 } })), 3);
  assert.equal(setupCount(setupDone({ signedIn: true, account: { ...acct, verified: true }, device: { spec: '', course: 0 } })), 3);
  assert.equal(setupDone({ signedIn: true, account: { ...acct, faculty: ' ' }, device: { spec: 'econ', course: 2 } }).study, false);
  assert.equal(setupDone({ signedIn: true, account: { ...acct, university: null }, device: { spec: '', course: 0 } }).university, false);
});

test('ring: the done share of the circumference', () => {
  const c = 2 * Math.PI * 10;
  assert.equal(ringDash(0, 3, 10), `0.00 ${c.toFixed(2)}`);
  assert.equal(ringDash(3, 3, 10), `${c.toFixed(2)} ${c.toFixed(2)}`);
  assert.equal(ringDash(5, 3, 10), `${c.toFixed(2)} ${c.toFixed(2)}`);
  assert.equal(ringDash(1, 0, 10), `0.00 ${c.toFixed(2)}`);
});
