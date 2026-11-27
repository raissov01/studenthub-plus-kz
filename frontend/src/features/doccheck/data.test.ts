/* Content of «Құжаттарды дайындау»: every filled programme item has a name in three languages, an https source on the
   programme's official site and a checked date; keys are stable and unique; the light key list matches the data.
   Run: npx tsx --test src/features/doccheck/data.test.ts */
import assert from 'node:assert/strict';
import test from 'node:test';
import { PROGRAMMES } from './data';
import { TOPICS, TYPE_GUIDES, PROG_TYPES } from './guide';
import { CAVEATS, GUIDE_PROGRAMMES, PROGRAMME_KEYS } from './meta';
import { SCHOLARSHIPS } from '../journey/data/scholarships';
import { GRAD_INTERNSHIPS } from '../journey/data/grad-internships';
import { GUIDES } from '../journey/data/guides';

const YMD = /^\d{4}-\d{2}-\d{2}$/;
const TODAY = new Date().toISOString().slice(0, 10);
const KIND = new Set(['passport', 'id_card', 'study_cert', 'transcript', 'transcript_en', 'diploma', 'language_cert', 'cv', 'motivation',
  'recommendation', 'research_plan', 'photo', 'medical', 'bank', 'offer', 'visa', 'form', 'other']);
/** official hosts only: programme operators, governments, embassies, the official legal database */
const OFFICIAL = /^(bolashak\.gov\.kz|www\.chevening\.org|www2\.daad\.de|www\.gatescambridge\.org|stipendiumhungaricum\.hu|www\.esteri\.it|www\.studyinkorea\.go\.kr|www\.studyinjapan\.go\.jp|(www\.)?turkiyeburslari\.gov\.tr|knight-hennessy\.stanford\.edu|j1visa\.state\.gov|www\.un\.org|careers\.un\.org|erasmus-plus\.ec\.europa\.eu|kasachstan\.diplo\.de|old\.adilet\.zan\.kz|egov\.kz|www\.ielts\.org|ais\.usvisa-info\.com|www\.gov\.uk)$/;

const nonEmpty = (s: string | undefined, what: string) => assert.ok(s && s.trim().length > 1, `${what}: empty`);
function checkUrl(u: string, what: string) {
  assert.ok(u.startsWith('https://'), `${what}: not https: ${u}`);
  assert.match(new URL(u).host, OFFICIAL, `${what}: not an official host: ${u}`);
}
function checkDate(d: string, what: string) {
  assert.match(d, YMD, `${what}: bad checked date ${d}`);
  assert.ok(d >= '2026-01-01' && d <= TODAY, `${what}: checked date out of range ${d}`);
}

test('every filled programme item has a name, a source URL and a checked date', () => {
  assert.ok(PROGRAMMES.length >= 10, 'too few programmes');
  for (const p of PROGRAMMES) {
    assert.ok(p.docs.length > 0, `${p.key}: filled programme without documents`);
    checkUrl(p.url, p.key);
    nonEmpty(p.name, p.key + ' name');
    const keys = new Set<string>();
    for (const d of p.docs) {
      const w = `${p.key}/${d.key}`;
      assert.match(d.key, /^[a-z0-9_]{1,40}$/, `${w}: key`);
      assert.ok(!keys.has(d.key), `${w}: duplicate key`);
      keys.add(d.key);
      assert.ok(KIND.has(d.kind), `${w}: kind ${d.kind}`);
      nonEmpty(d.name.kk, w + ' name.kk'); nonEmpty(d.name.ru, w + ' name.ru'); nonEmpty(d.name.en, w + ' name.en');
      assert.doesNotMatch(d.name.en!, /[ӘҒҚҢӨҰҮҺІәғқңөұүһі]/, `${w}: Kazakh letters in English`);
      if (d.note) { nonEmpty(d.note.kk, w + ' note.kk'); nonEmpty(d.note.ru, w + ' note.ru'); nonEmpty(d.note.en, w + ' note.en'); }
      checkUrl(d.url, w);
      checkDate(d.checked, w);
    }
    for (const [i, s] of p.steps.entries()) {
      const w = `${p.key}/step ${i}`;
      nonEmpty(s.text.kk, w); nonEmpty(s.text.ru, w); nonEmpty(s.text.en, w);
      checkUrl(s.url, w);
      checkDate(s.checked, w);
    }
  }
});

test('programme keys are unique, point to a real scholarship / internship / guide, and match the light list', () => {
  const keys = PROGRAMMES.map(p => p.key);
  assert.equal(new Set(keys).size, keys.length, 'duplicate programme');
  assert.deepEqual([...keys].sort(), [...PROGRAMME_KEYS].sort());
  const sch = new Set(SCHOLARSHIPS.map(s => 'sch-' + s.id));
  const gi = new Set(GRAD_INTERNSHIPS.map(g => 'gi-' + g.id));
  const guideProg = new Set(Object.values(GUIDE_PROGRAMMES).flat());
  for (const p of PROGRAMMES) {
    if (p.key.startsWith('sch-')) { assert.ok(sch.has(p.key), p.key); assert.equal(p.type, 'masters'); }
    else if (p.key.startsWith('gi-')) { assert.ok(gi.has(p.key), p.key); assert.equal(p.type, 'internship'); }
    else assert.ok(p.key.startsWith('g-') && guideProg.has(p.key), p.key);
  }
  for (const g of Object.keys(GUIDE_PROGRAMMES)) assert.ok(GUIDES.some(x => x.key === g), 'guide ' + g);
  for (const k of Object.keys(CAVEATS)) assert.ok(keys.includes(k), 'caveat for unknown ' + k);
});

test('the general guide: every topic has where, a checked date and official links; each type lists known topics', () => {
  const keys = new Set(TOPICS.map(t => t.key));
  assert.equal(keys.size, TOPICS.length);
  for (const t of TOPICS) {
    nonEmpty(t.name.kk, t.key); nonEmpty(t.where.kk, t.key); nonEmpty(t.where.ru, t.key); nonEmpty(t.where.en, t.key);
    checkDate(t.checked, t.key);
    // a stated duration needs an official source; SIVA's own flows link inside the app
    if (t.time) assert.ok(t.links.length > 0, `${t.key}: a duration without a source`);
    assert.ok(t.links.length > 0 || t.siva || t.key === 'bank', `${t.key}: no official source`);
    for (const l of t.links) { checkUrl(l.url, t.key); nonEmpty(l.label, t.key); }
  }
  for (const type of PROG_TYPES) {
    const g = TYPE_GUIDES[type];
    assert.ok(g.topics.length >= 3, type);
    for (const k of g.topics) assert.ok(keys.has(k), `${type}: unknown topic ${k}`);
  }
  // the two documents SIVA can order from Platonus
  assert.equal(TOPICS.find(t => t.key === 'study_cert')?.siva, 'certificates');
  assert.equal(TOPICS.find(t => t.key === 'transcript_en')?.siva, 'certificates');
});
