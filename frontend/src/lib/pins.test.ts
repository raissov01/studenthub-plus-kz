import assert from 'node:assert/strict';
import test from 'node:test';
import { CONFIG, type FeatureName } from './config';
import { cleanIds, DEFAULT_PINS, PIN_MAX, pushRecent, RECENT_MAX, resolveIds, togglePin } from './pins';
import { moduleById } from './nav';

test('pins: toggle, at most eight, the list is not changed by a refused pin', () => {
  let l: string[] = [];
  for (const id of DEFAULT_PINS) l = togglePin(l, id).list;
  assert.equal(l.length, PIN_MAX);
  const r = togglePin(l, 'cafe');
  assert.equal(r.ok, false);
  assert.deepEqual(r.list, l);
  assert.deepEqual(togglePin(l, 'grades').list, l.filter(x => x !== 'grades'));
});

test('recents: newest first, no duplicates, the oldest falls off', () => {
  let l: string[] = [];
  for (const id of ['map', 'cafe', 'grades', 'map']) l = pushRecent(l, id);
  assert.deepEqual(l, ['map', 'grades', 'cafe']);
  for (let i = 0; i < 20; i++) l = pushRecent(l, ['map', 'cafe', 'grades', 'notes', 'cards', 'review', 'timetable', 'saved', 'settings', 'edit'][i % 10]);
  assert.equal(l.length, RECENT_MAX);
});

test('stored ids are cleaned; switched-off modules are not shown', () => {
  assert.deepEqual(cleanIds(['map', 'nope', 'map', 3, 'cafe'], 8), ['map', 'cafe']);
  assert.deepEqual(cleanIds('x', 8), []);
  assert.ok(DEFAULT_PINS.every(id => moduleById(id)), 'every default pin is a module');
  const on = { features: Object.fromEntries(Object.keys(CONFIG.features).map(k => [k, true])) as Record<FeatureName, boolean> };
  assert.deepEqual(resolveIds(['cafe', 'map'], on).map(x => x.id), ['cafe', 'map']);
  assert.deepEqual(resolveIds(['cafe', 'map'], { features: {} }).map(x => x.id), ['map']);
});
