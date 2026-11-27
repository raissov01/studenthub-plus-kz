/* Run: npx tsx --test src/lib/subject-short.test.ts */
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { parseOverrides, pickName, readOverrides, SHORT_KEY, SHORT_MAX, writeOverride } from './subject-short';
import { subjectShort, type SubjectNames } from './platonus-view';

const mem = () => { const m = new Map<string, string>(); return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => { m.set(k, v); } }; };

test('the name shown: own > generated short > full', () => {
  assert.equal(pickName({ override: 'Моё', short: 'Си/С++', full: 'Машинно-ориентированное программирование на Си/С++' }), 'Моё');
  assert.equal(pickName({ override: '', short: 'Си/С++', full: 'Полное' }), 'Си/С++');
  assert.equal(pickName({ override: undefined, short: '  ', full: 'Полное' }), 'Полное');
  assert.equal(pickName({ full: 'Полное' }), 'Полное');
});

test('own names: set, reset, limits, damaged data, blocked storage', () => {
  const ls = mem();
  assert.deepEqual(writeOverride(ls, 'MOP 1', '  Си   Плюс '), { 'MOP 1': 'Си Плюс' });
  assert.deepEqual(readOverrides(ls), { 'MOP 1': 'Си Плюс' });
  assert.deepEqual(writeOverride(ls, 'MOP 1', ''), {});
  assert.deepEqual(readOverrides(ls), {});
  assert.equal(writeOverride(ls, 'X', 'a'.repeat(100))['X'].length, SHORT_MAX);
  ls.setItem(SHORT_KEY, '{oops'); assert.deepEqual(readOverrides(ls), {});
  assert.deepEqual(parseOverrides('[1,2]'), {});
  assert.deepEqual(parseOverrides(JSON.stringify({ a: 5, b: 'ok', '': 'x' })), { b: 'ok' });
  const bad = { getItem: () => { throw new Error('denied'); }, setItem: () => { throw new Error('denied'); } };
  assert.deepEqual(readOverrides(bad), {});
  assert.deepEqual(writeOverride(bad, 'k', 'v'), { k: 'v' });
  assert.deepEqual(readOverrides(null), {});
});

const NAMES: SubjectNames = { byName: { 'машинно-ориентированное программирование на си/с++': 'MOP 1' }, byCode: {
  'MOP 1': { ru: 'Машинно-ориентированное программирование на Си/С++', kk: 'Си/С++ тілінде машина бағдарламалау', codeRu: 'MOP 1', shortRu: 'Си/С++', shortKk: 'Си/С++ (қаз)' },
  'PHY 2': { ru: 'Физическая культура', codeRu: 'PHY 2' },
} };

test('subjectShort gives the short name of the language the title came from, and a key for own names', () => {
  const ru = subjectShort(NAMES, 'Машинно-ориентированное программирование на Си/С++', undefined, 'ru');
  assert.equal(ru.short, 'Си/С++'); assert.equal(ru.key, 'MOP 1');
  assert.equal(subjectShort(NAMES, 'x', 'MOP 1', 'kk').short, 'Си/С++ (қаз)');
  // English has no name: the title falls back to Russian and so does the short name
  assert.equal(subjectShort(NAMES, 'x', 'MOP 1', 'en').short, 'Си/С++');
  // no short name: empty, the full name shows
  const phy = subjectShort(NAMES, 'Физическая культура', 'PHY 2', 'ru');
  assert.equal(phy.short, ''); assert.equal(phy.key, 'PHY 2');
  // unknown subject: key is the normalised raw name
  assert.equal(subjectShort(NAMES, 'Новая  Дисциплина', undefined, 'ru').key, 'новая дисциплина');
  assert.equal(subjectShort(null, 'Raw', undefined, 'ru').short, '');
});
