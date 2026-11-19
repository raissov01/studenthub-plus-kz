import { test } from 'node:test';
import assert from 'node:assert/strict';
import type { FeedItem } from '@/lib/feed';
import type { Opportunity } from '@/lib/types';
import { emptyRoadmap, completeStep } from '../roadmap/logic';
import { ITEMS, ITEM_BY_KEY } from '../roadmap/items';
import { GUIDES, STAGE_INTRO, type Guide } from './data/guides';
import type { Scholarship } from './data/scholarships';
import { SCHOLARSHIPS } from './data/scholarships';
import { GRAD_INTERNSHIPS } from './data/grad-internships';
import { COUNTRIES, SHEET_PROGRAMS, UNIVERSITIES, type University } from './data/universities';
import { GUIDE_CORE, STAGE_INTRO as CORE_INTRO } from './data/guide-core';
import { coreOf } from '../../../tools/journey-core';
import {
  assessScholarship, assessUniversity, feedMatches, filterScholarships, filterUniversities, gpa4From100, guideProgress, hookScore,
  closingMonths, monthStrip, nearestDeadline, nextClosingMonth, nextGuides, nextOccurrence, scholarshipNextDeadline, stageOfCourse, stageProgress, STAGES, toGpa4,
  upcomingDeadlines, type Applicant,
} from './logic';

const now = new Date('2026-11-19T06:00:00Z');
const L = (t: string) => ({ kk: t, ru: t });
const guide = (key: string, over: Partial<Guide> = {}): Guide => ({ key, cat: 'study', stages: ['y1'], title: L(key), what: L(key), steps: [L('a'), L('b')], ...over });
const opp = (id: string, title: string, over: Partial<Opportunity> = {}): Opportunity => ({
  id, type: 'grant', funded: true, title: L(title), org: L('Org'), req: { course: 1 }, spec: [], desc: L(''), docs: [], steps: [],
  source_url: '', posted_at: '', verified_at: '', verified_by: '', contact: {}, is_demo: false, deadline: null, city: '', ...over,
});
const item = (o: Opportunity, left = Infinity, group: FeedItem['group'] = 'academic'): FeedItem => ({
  key: 'opp:' + o.id, kind: 'opp', id: o.id, go: 'opp:' + o.id, group, left, deadline: null, score: 0, signals: [], reason: null, opp: o,
});
const none: Applicant = { gpa: null, ielts: null, toefl: null, age: null, work: null, field: null };
const sch = (req: Scholarship['req'], over: Partial<Scholarship> = {}): Scholarship => ({
  id: 'x', name: 'X', country: L('UK'), level: ['master'], funding: 'full', covers: L(''), req, deadline: { months: [11], note: L('') }, url: '', sources: [], ...over,
});

test('data: every guide has kk/ru text, steps, known stages; keys are unique; every stage has an intro', () => {
  assert.equal(new Set(GUIDES.map((g) => g.key)).size, GUIDES.length);
  for (const g of GUIDES) {
    assert.ok(g.title.kk && g.title.ru && g.what.kk && g.what.ru, g.key);
    assert.ok(g.steps.length >= 1 && g.steps.every((s) => s.kk && s.ru), g.key);
    assert.ok(g.stages.length >= 1 && g.stages.every((s) => STAGES.includes(s)), g.key);
  }
  for (const s of STAGES) assert.ok(STAGE_INTRO[s].title.kk && STAGE_INTRO[s].lead.ru, s);
  for (const s of SCHOLARSHIPS) assert.ok(s.deadline.months.every((m) => m >= 1 && m <= 12) && /^https?:\/\//.test(s.url), s.id);
  for (const g of GRAD_INTERNSHIPS) assert.ok(g.duration.max >= (g.duration.min ?? 0) && /^https?:\/\//.test(g.url), g.id);
  for (const u of UNIVERSITIES) assert.ok(u.levels.length && COUNTRIES[u.country], u.id);
});

test('data: every link is https; the university texts carry their own English; the light guide file matches guides.ts', () => {
  const urls = [
    ...GUIDES.flatMap((g) => (g.sources ?? []).map((s) => s.url)),
    ...SCHOLARSHIPS.flatMap((s) => [s.url, ...s.sources.map((x) => x.url)]),
    ...GRAD_INTERNSHIPS.flatMap((g) => [g.url, ...g.sources.map((x) => x.url)]),
    ...UNIVERSITIES.flatMap((u) => Object.values(u.links)),
    ...SHEET_PROGRAMS.flatMap((p) => (p.url ? [p.url] : [])),
  ];
  assert.deepEqual(urls.filter((u) => !/^https:\/\/\S+$/.test(u ?? '')), []);
  const texts = [
    ...UNIVERSITIES.flatMap((u) => [u.tuitionNote, u.aid, u.masterReq, u.bachelorReq, u.essay, u.deadlines?.note]),
    ...SHEET_PROGRAMS.flatMap((p) => [p.summary, p.deadline]), ...Object.values(COUNTRIES),
  ].filter((x): x is { kk: string; ru: string; en?: string } => !!x);
  assert.deepEqual(texts.filter((x) => !x.en || /[ӘәҒғҚқҢңӨөҰұҮүҺһІі]/.test(x.en)).map((x) => x.kk), []);
  // tools/journey-core.ts regenerates guide-core.ts after guides.ts changes
  assert.deepEqual(GUIDE_CORE, GUIDES.map(coreOf));
  assert.deepEqual(CORE_INTRO, STAGE_INTRO);
});

test('roadmap keeps its 24 picker items; every guide is a plan item with the guide\'s steps', () => {
  assert.equal(ITEMS.length, 24);
  for (const g of GUIDES) assert.deepEqual(ITEM_BY_KEY[g.key]?.steps, g.steps, g.key);
});

test('course -> stage', () => {
  assert.equal(stageOfCourse(1), 'y1');
  assert.equal(stageOfCourse(4), 'y4');
  assert.equal(stageOfCourse(0), null);
  assert.equal(stageOfCourse(5), 'y4', '5–6-year programmes stay in the last study stage');
  assert.equal(stageOfCourse(6), 'y4');
});

test('progress comes from the shared plan state; next guides: started first, finished left out', () => {
  const list = [guide('a'), guide('b'), guide('c'), guide('d', { stages: ['y2'] })];
  let r = emptyRoadmap();
  r = { ...r, done: { a: [0, 1], c: [1], d: [0, 7] } };
  assert.deepEqual(guideProgress(r, list[0]), { done: 2, total: 2, state: 'done' });
  assert.deepEqual(guideProgress(r, list[2]), { done: 1, total: 2, state: 'started' });
  assert.deepEqual(guideProgress(r, list[3]), { done: 1, total: 2, state: 'started' }, 'an index past the end is ignored');
  assert.deepEqual(stageProgress(r, 'y1', list), { done: 1, total: 3 });
  assert.deepEqual(nextGuides(r, 'y1', 3, list).map((g) => g.key), ['c', 'b']);
  // a real guide ticked through the plan logic shows on the journey
  const g = GUIDES[0];
  const r2 = completeStep(emptyRoadmap(), g.key, 0, now);
  assert.equal(guideProgress(r2, g).done, 1);
});

test('feed hook: categories alone match tags; keywords narrow and a category hit ranks higher', () => {
  const wat = item(opp('w', 'Summer program', { subtype: 'workandtravel' }), 30, 'intern');
  const watText = item(opp('w2', 'Work and Travel USA 2027', { type: 'company' }), 10, 'intern');
  const grant = item(opp('g', 'Research grant', { subtype: 'research' }), 5);
  assert.equal(hookScore(wat, { categories: ['workandtravel'] }), 1);
  assert.equal(hookScore(grant, { categories: ['workandtravel'] }), 0);
  assert.equal(hookScore(wat, undefined), 0);
  const hook = { categories: ['workandtravel'], keywords: ['work and travel'] };
  assert.equal(hookScore(wat, hook), 0, 'keywords required when given');
  assert.equal(hookScore(watText, hook), 1);
  assert.equal(hookScore(item(opp('w3', 'WORK AND TRAVEL', { subtype: 'workandtravel' })), hook), 2);
  const many = Array.from({ length: 8 }, (_, i) => item(opp('r' + i, 'Grant ' + i, { subtype: 'research' })));
  assert.equal(feedMatches([grant, ...many], { categories: ['research'] }).length, 5);
  assert.deepEqual(feedMatches([wat, grant], { categories: ['academic'] }).map((x) => x.id), ['g']);
  // the nearest open deadline over a stage's guides
  const gs = [guide('wt', { feed: { categories: ['intern'] } }), guide('rs', { feed: { categories: ['research'] } })];
  assert.equal(nearestDeadline([wat, watText, grant], gs)?.item.id, 'g');
  assert.equal(nearestDeadline([item(opp('n', 'n'), Infinity, 'intern')], gs), null);
  // the content's words read as the feed vocabulary: a company internship is an «internship»
  assert.equal(hookScore(item(opp('c', 'c', { type: 'company' }), 3, 'intern'), { categories: ['internship'] }), 1);
});

test('GPA: 100-point average -> 4.0 by the national letter table; invalid input -> null', () => {
  assert.equal(gpa4From100(96), 4.0);
  assert.equal(gpa4From100(90), 3.67);
  assert.equal(gpa4From100(84.9), 3.0, 'below 85 is B');
  assert.equal(gpa4From100(80), 3.0);
  assert.equal(gpa4From100(40), 0);
  assert.equal(toGpa4('3,4', '4'), 3.4);
  assert.equal(toGpa4('85', '100'), 3.33);
  assert.equal(toGpa4('85', '4'), null);
  assert.equal(toGpa4('120', '100'), null);
  assert.equal(toGpa4('', '4'), null);
});

test('chance: fit / short with the missing requirement / unknown when something is not given', () => {
  const s = sch({ minGpa: 3.0, ielts: 6.5, maxAge: 30, workYears: 2 });
  const me: Applicant = { gpa: 3.3, ielts: 7, toefl: null, age: 25, work: 2, field: null };
  assert.deepEqual(assessScholarship(s, me), { status: 'fit', gaps: [], unknown: [] });
  const low = assessScholarship(s, { ...me, ielts: 6 });
  assert.equal(low.status, 'short');
  assert.deepEqual(low.gaps, [{ k: 'lang', ielts: 6.5, toefl: undefined }]);
  assert.equal(assessScholarship(s, { ...me, age: 31, work: 1 }).gaps.length, 2);
  const unk = assessScholarship(s, { ...me, work: null });
  assert.deepEqual([unk.status, unk.unknown], ['unknown', ['work']]);
  assert.equal(assessScholarship(s, none).status, 'unknown');
  // a failed requirement wins over unknown ones
  assert.equal(assessScholarship(s, { ...none, gpa: 2.5 }).status, 'short');
  // TOEFL accepted instead of IELTS; only TOEFL given for an IELTS-only one -> unknown
  assert.equal(assessScholarship(sch({ ielts: 6.5, toefl: 90 }), { ...none, toefl: 95 }).status, 'fit');
  assert.equal(assessScholarship(sch({ ielts: 6.5 }), { ...none, toefl: 95 }).status, 'unknown');
  // a 100-point minimum
  assert.equal(assessScholarship(sch({ minGpa: 85 }), { ...none, gpa: 3.33 }).status, 'fit');
  // fields
  const f = sch({}, { fields: ['engineering'] });
  assert.equal(assessScholarship(f, { ...none, field: 'Engineering' }).status, 'fit');
  assert.equal(assessScholarship(f, { ...none, field: 'law' }).status, 'short');
  assert.equal(assessScholarship(f, none).status, 'unknown');
  assert.equal(assessScholarship(sch({ ielts: 6 }, { fields: ['any'] }), { ...none, ielts: 6 }).status, 'fit');
  assert.equal(assessScholarship(sch({}), me).status, 'unknown', 'nothing checkable: no promise');
  // «by the priority list»: never decided here
  assert.equal(assessScholarship(sch({}, { fields: ['priority'] }), { ...none, field: 'law' }).status, 'unknown');
  assert.equal(assessScholarship(sch({}, { fields: ['priority'] }), none).status, 'unknown');
  // universities: language only
  const u: University = { id: 'u', name: 'U', country: 'US', levels: ['master'], links: {}, ielts: 7 };
  assert.equal(assessUniversity(u, { ...none, ielts: 6.5 }).status, 'short');
  assert.equal(assessUniversity(u, { ...none, ielts: 7.5 }).status, 'fit');
  assert.equal(assessUniversity({ ...u, ielts: undefined }, me).status, 'unknown');
});

test('scholarship filters and the month strip', () => {
  const list = [
    sch({}, { id: 'a', country: L('UK'), funding: 'full', deadline: { months: [11], note: L('') } }),
    sch({}, { id: 'b', country: L('DE'), funding: 'partial', fields: ['engineering'], deadline: { months: [1], note: L('') } }),
    sch({}, { id: 'c', level: ['phd'] }),
  ];
  assert.deepEqual(filterScholarships(list, { country: '', funding: '', field: '' }).map((s) => s.id), ['a', 'b']);
  assert.deepEqual(filterScholarships(list, { country: 'DE', funding: '', field: '' }).map((s) => s.id), ['b']);
  assert.deepEqual(filterScholarships(list, { country: '', funding: 'full', field: '' }).map((s) => s.id), ['a']);
  assert.deepEqual(filterScholarships(list, { country: '', funding: '', field: 'law' }).map((s) => s.id), ['a'], 'no field list = any field');
  assert.deepEqual(filterScholarships([sch({}, { id: 'p', fields: ['priority'] })], { country: '', funding: '', field: 'law' }).map((s) => s.id), ['p']);
  // windows: a = Oct–Nov (closes in November), b = December–January (wraps, closes in January)
  const w = [sch({}, { id: 'a', deadline: { months: [10, 11], note: L('') } }), sch({}, { id: 'b', deadline: { months: [12, 1], note: L('') } }),
    sch({}, { id: 'all', deadline: { months: [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12], note: L('') } })];
  assert.deepEqual(closingMonths([10, 11]), [11]);
  assert.deepEqual(closingMonths([12, 1]), [1]);
  assert.deepEqual(closingMonths([3, 4, 9]), [4, 9]);
  assert.equal(nextClosingMonth([3, 4, 5, 6, 7, 8, 9, 10, 11, 12], 4), 12);
  assert.equal(nextClosingMonth([12, 1], 12), 1);
  assert.equal(nextClosingMonth([3, 4, 9], 9), 9);
  assert.equal(nextClosingMonth([1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12], 5), null);
  const strip = monthStrip(w);
  assert.equal(strip.length, 12);
  assert.deepEqual([strip[9].open.map((s) => s.id), strip[9].closing.map((s) => s.id)], [['a', 'all'], []]);
  assert.deepEqual(strip[10].closing.map((s) => s.id), ['a']);
  assert.deepEqual([strip[11].open.map((s) => s.id), strip[0].closing.map((s) => s.id)], [['b', 'all'], ['b']]);
  assert.deepEqual(strip[5].open.map((s) => s.id), ['all'], 'open all year: never closing');
});

test('recurring deadlines, university filters and the upcoming list', () => {
  assert.equal(nextOccurrence('15-01', '2026-11-19'), '2027-01-15');
  assert.equal(nextOccurrence('01-12', '2026-11-19'), '2026-12-01');
  assert.equal(nextOccurrence('19-11', '2026-11-19'), '2026-11-19');
  assert.equal(nextOccurrence('31-02', '2026-11-19'), '2027-02-28');
  assert.equal(nextOccurrence('2027-01-01', '2026-11-19'), null);
  const us: University[] = [
    { id: 'a', name: 'A', country: 'US', levels: ['master'], links: {}, acceptance: 0.1, tuitionUsd: 50000, fullGrant: true, deadlines: { main: '15-01' } },
    { id: 'b', name: 'B', country: 'DE', levels: ['master', 'bachelor'], links: {}, acceptance: 0.6, tuitionUsd: 0, deadlines: { early: '01-12', main: '01-03' } },
    { id: 'c', name: 'C', country: 'DE', levels: ['bachelor'], links: {} },
  ];
  const f = { country: '', level: 'master' as const, fullGrant: false, maxTuition: null, sort: 'deadline' as const };
  assert.deepEqual(filterUniversities(us, f, '2026-11-19').map((u) => u.id), ['b', 'a']);
  assert.deepEqual(filterUniversities(us, { ...f, sort: 'acceptance' }, '2026-11-19').map((u) => u.id), ['b', 'a']);
  assert.deepEqual(filterUniversities(us, { ...f, fullGrant: true }, '2026-11-19').map((u) => u.id), ['a']);
  assert.deepEqual(filterUniversities(us, { ...f, maxTuition: 10000 }, '2026-11-19').map((u) => u.id), ['b']);
  assert.deepEqual(filterUniversities(us, { ...f, level: 'bachelor', country: 'DE' }, '2026-11-19').map((u) => u.id), ['b', 'c']);
  const s1 = sch({}, { id: 's1', deadline: { months: [11, 12], note: L('') } });
  const s2 = sch({}, { id: 's2', deadline: { months: [5], note: L(''), next: '2026-12-10' } });
  assert.deepEqual(scholarshipNextDeadline(s1, '2026-11-19'), { date: '2026-12-31', approx: true });
  assert.deepEqual(scholarshipNextDeadline(s2, '2026-11-19'), { date: '2026-12-10', approx: false });
  assert.equal(scholarshipNextDeadline(sch({}, { deadline: { months: [], note: L('') } }), '2026-11-19'), null, 'no months: no date');
  const up = upcomingDeadlines([s1, s2], us, '2026-11-19', 45);
  assert.deepEqual(up.map((x) => `${x.kind === 'scholarship' ? x.s.id : x.u.id}:${x.date}:${x.days}`), ['b:2026-12-01:12', 's2:2026-12-10:21', 's1:2026-12-31:42']);
});
