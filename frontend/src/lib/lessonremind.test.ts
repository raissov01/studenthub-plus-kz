/* The device timetable copy for lesson reminders (lib/lessonremind.ts). Run: npx tsx --test src/lib/lessonremind.test.ts */
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { ownClasses, ownSignature } from './lessonremind';

const e = (over: Partial<{ id: string; name: string; wd: number; t: string; end: string; room: string; kind: string }>) =>
  ({ id: 'x', name: 'Алгебра', wd: 0, t: '08:00', end: '08:50', room: ' 305 ', kind: '', ...over });

test('only rows the server accepts are sent, trimmed and in a stable order', () => {
  const got = ownClasses([e({ wd: 2, t: '10:00', end: '10:50', name: '  Физика   1 ' }), e({}), e({ wd: 9 }), e({ t: '9:00' }), e({ end: '07:00' }), e({ name: '  ' })]);
  assert.deepEqual(got, [
    { wd: 0, t: '08:00', end: '08:50', name: 'Алгебра', room: '305' },
    { wd: 2, t: '10:00', end: '10:50', name: 'Физика 1', room: '305' },
  ]);
});

test('the signature changes with the timetable, not with the order or the device ids', () => {
  const a = ownClasses([e({ id: '1' }), e({ id: '2', wd: 1 })]);
  const b = ownClasses([e({ id: '9', wd: 1 }), e({ id: '8' })]);
  assert.equal(ownSignature(a), ownSignature(b));
  assert.notEqual(ownSignature(a), ownSignature(ownClasses([e({ room: '306' }), e({ wd: 1 })])));
  assert.equal(ownSignature([]), '0:' + ownSignature([]).split(':')[1]);
});

test('at most 120 classes', () => {
  assert.equal(ownClasses(Array.from({ length: 130 }, (_, i) => e({ name: 'P' + i }))).length, 120);
});

/* the upload decision: no subscription, an account switch, an unchanged timetable never reach the network */
function fakeStorage() {
  const m = new Map<string, string>();
  const ls = { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => { m.set(k, v); }, removeItem: (k: string) => { m.delete(k); } };
  (globalThis as unknown as { window: unknown }).window = { localStorage: ls, dispatchEvent: () => true };
  return m;
}

test('no upload without a push subscription in this browser; the timetable stays unsent for later', async () => {
  const { syncLessonTimetable } = await import('./lessonremind');
  const m = fakeStorage();
  m.set('siva.lessonsync.device', '5');
  assert.equal(await syncLessonTimetable(5, [e({})], async () => false), 'skipped');
  assert.equal(m.get('siva.lessonsync.5'), undefined, 'not marked as sent');
});

test('after another account signed in on this device, its timetable is a baseline, not an upload', async () => {
  const { syncLessonTimetable } = await import('./lessonremind');
  const m = fakeStorage();
  m.set('siva.lessonsync.device', '5'); // A used this device
  let asked = 0;
  assert.equal(await syncLessonTimetable(6, [e({})], async () => { asked++; return true; }), 'switched');
  assert.equal(asked, 0, 'nothing checked or sent');
  assert.equal(m.get('siva.lessonsync.device'), '6');
  // the same timetable on the next look: still nothing to send
  assert.equal(await syncLessonTimetable(6, [e({})], async () => { asked++; return true; }), 'same');
  assert.equal(asked, 0);
});

test('turning the reminder off forgets what was sent, so turning it on sends the timetable again', async () => {
  const { clearLessonSig } = await import('./lessonremind');
  const m = fakeStorage();
  m.set('siva.lessonsync.6', '1:abc');
  clearLessonSig(6);
  assert.equal(m.get('siva.lessonsync.6'), undefined);
});
