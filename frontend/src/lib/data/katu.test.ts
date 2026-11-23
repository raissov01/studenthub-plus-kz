import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  INSTITUTES, PROGRAMMES, facultyLabel, facultyValue, instituteOfProfile, instituteOfValue, programmeGroups, programmeLabel,
  programmeByCode, specCategory, structureFor, studyLabel, studyName,
} from './katu';
import { SEIFULLIN } from '../universities';
import { SPECS } from './static';
import { scoreItem, type ForYouInput } from '../foryou';
import { jobPy } from '../alerts.fixtures.test';

test('the data: 7 institutes, 96 programmes, every programme in a known institute and level', () => {
  assert.equal(INSTITUTES.length, 7);
  assert.equal(PROGRAMMES.length, 96);
  const keys = new Set(INSTITUTES.map(i => i.key));
  for (const p of PROGRAMMES) {
    assert.ok(keys.has(p.institute), p.code);
    assert.equal(p.level, { B: 'bachelor', M: 'master', D: 'doctoral' }[p.code[0] as 'B' | 'M' | 'D']);
  }
  assert.equal(new Set(PROGRAMMES.map(p => p.code)).size, 96, 'codes are unique');
  assert.ok(INSTITUTES.every(i => i.sscServiceID > 0 && /^[a-z]{1,40}$/.test(i.key)), 'keys fit the backend faculty pattern');
});

test('only KATU has a structure', () => {
  assert.ok(structureFor(SEIFULLIN));
  assert.equal(structureFor('Astana IT University'), null);
});

test('programmes of an institute are grouped bachelor, master, doctoral and labelled with the code', () => {
  const g = programmeGroups('business');
  assert.deepEqual(g.map(x => x.level), ['bachelor', 'master', 'doctoral']);
  assert.equal(programmeLabel(programmeByCode('B057')!, 'ru'), 'B057 Информационные технологии');
  assert.ok(programmeLabel(programmeByCode('B057')!, 'kk').startsWith('B057 '));
  assert.equal(programmeByCode('D007')!.name.ru.includes('  '), true, 'raw names keep Platonus double spaces');
  assert.ok(!programmeLabel(programmeByCode('D007')!, 'ru').includes('  '), 'labels do not');
});

test('the old matching category is derived from the programme', () => {
  assert.equal(specCategory('business', 'B057'), 'it');
  assert.equal(specCategory('business', 'M094'), 'it');
  assert.equal(specCategory('business', 'B045'), 'acc');
  assert.equal(specCategory('business', 'D073'), 'acc');
  assert.equal(specCategory('land', 'B073'), 'eng', 'B073 Architecture is not the audit code of D073');
  assert.equal(specCategory('business', 'B046'), 'econ');
  assert.equal(specCategory('business'), 'econ');
  assert.equal(specCategory('vet', 'B083'), 'vet');
  assert.equal(specCategory('agro', 'B077'), 'agro');
  assert.equal(specCategory('energy', 'B062'), 'energy');
  assert.equal(specCategory('humanities'), 'other');
  assert.equal(specCategory('other'), 'other');
  for (const p of PROGRAMMES) assert.ok(SPECS[specCategory(p.institute, p.code)], p.code);
});

test('recommendations keep working: a programme in IT still matches an IT job', () => {
  const spec = specCategory('business', 'B057');
  const input: ForYouInput = { profile: { spec, course: 3, skills: [], city: '' }, saved: {}, savedItems: [], searches: [], today: '2026-11-14' };
  assert.ok(scoreItem({ kind: 'jobs', item: jobPy }, input).signals.includes('faculty'));
});

test('old values: old SPECS keys and labels map to an institute only where certain', () => {
  assert.equal(instituteOfProfile({ spec: 'econ' }), 'business');
  assert.equal(instituteOfProfile({ spec: 'it' }), 'business');
  assert.equal(instituteOfProfile({ spec: 'vet' }), 'vet');
  assert.equal(instituteOfProfile({ spec: 'eng' }), '', 'Строительство и инженерия is split between two institutes');
  assert.equal(instituteOfProfile({ spec: 'other' }), '');
  assert.equal(instituteOfProfile({ spec: 'econ', institute: 'land' }), 'land');
  assert.equal(instituteOfValue('Экономика'), 'business');
  assert.equal(instituteOfValue('Есеп және аудит'), 'business');
  assert.equal(instituteOfValue('Power Engineering'), 'energy');
  assert.equal(instituteOfValue('Экономика факультеті'), 'business');
  assert.equal(instituteOfValue('Институт энергетики'), 'energy');
  assert.equal(instituteOfValue('agro'), 'agro');
  assert.equal(instituteOfValue('Құрылыс және инженерия'), null);
  assert.equal(instituteOfValue('Другая специальность'), null);
  assert.equal(instituteOfValue('Something typed'), null);
});

test('users.faculty: institute key (short, language independent), old labels and unknown text stay as they are', () => {
  assert.equal(facultyValue({ spec: 'it', institute: 'business', programme: 'B057' } as never), 'business');
  assert.equal(facultyValue({ spec: 'econ' }), 'business');
  assert.equal(facultyValue({ spec: 'eng' }), '');
  assert.equal(facultyValue({ spec: 'other', institute: 'other' }), '');
  assert.equal(facultyLabel('business', 'ru'), 'Институт бизнеса и цифровых технологий');
  assert.equal(facultyLabel('business', 'kk'), 'Бизнес және цифрлық технологиялар институты');
  assert.equal(facultyLabel('Құрылыс және инженерия', 'ru'), 'Құрылыс және инженерия');
  assert.equal(facultyLabel(null, 'ru'), '');
});

test('study line: programme, else institute, else the old specialty label', () => {
  assert.equal(studyLabel({ spec: 'it', institute: 'business', programme: 'B057' }, 'ru'), 'B057 Информационные технологии');
  assert.equal(studyName({ spec: 'it', institute: 'business', programme: 'B057' }, 'ru'), 'Информационные технологии');
  assert.equal(studyLabel({ spec: 'econ', institute: 'business' }, 'en'), 'Institute of Business and Digital Technologies');
  assert.equal(studyLabel({ spec: 'vet' }, 'ru'), 'Ветеринария');
  assert.equal(studyLabel({ spec: '' }, 'ru'), '');
});
