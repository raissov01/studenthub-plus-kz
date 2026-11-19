import { test } from 'node:test';
import assert from 'node:assert/strict';
import { ACADEMIC_BONUS, URGENCY_BONUS, feedCounts, feedItems, feedKind, filterFeed, JOB_SHARE, oppGroup, type FeedInput, type FeedItem } from './feed';
import type { ForYouInput } from './foryou';
import { jobFull, jobPy, oppGrant, oppIntern } from './alerts.fixtures.test';
import type { ContentEvent, Job, Opportunity } from './types';

const TODAY = '2026-11-14';
const opp = (id: string, o: Partial<Opportunity> = {}): Opportunity => ({ ...oppIntern, id, deadline: '2026-12-30', posted_at: '2026-10-01', ...o });
const job = (id: string, o: Partial<Job> = {}): Job => ({ ...jobFull, id, deadline: '2026-12-30', posted_at: '2026-10-01', ...o });
const ev = (id: number, starts: string, o: Partial<ContentEvent> = {}): ContentEvent => ({
  id, title_kk: 'Іс-шара', title_ru: 'Событие', desc_kk: null, desc_ru: null, cat: 'conf', starts_at: starts, ends_at: starts, university: 'seu', place_text: null, building_id: null, ...o,
});
const rank: ForYouInput = { profile: { spec: 'it', course: 3, skills: ['python'], city: 'astana' }, saved: {}, savedItems: [], searches: [], today: TODAY };
const input = (p: Partial<FeedInput> = {}): FeedInput => ({ opportunities: [], jobs: [], events: [], today: TODAY, rank: null, ...p });
const ids = (l: FeedItem[]) => l.map(x => x.key);

test('grouping: academic types and subtypes, intern, events (hackathon), jobs', () => {
  assert.equal(oppGroup({ type: 'grant' }), 'academic');
  assert.equal(oppGroup({ type: 'mobility' }), 'academic');
  assert.equal(oppGroup({ type: 'intl' }), 'academic');
  assert.equal(oppGroup({ type: 'company', subtype: 'research' }), 'academic');
  assert.equal(oppGroup({ type: 'company', subtype: 'scholarship' }), 'academic');
  assert.equal(oppGroup({ type: 'company', subtype: 'exchange' }), 'academic');
  assert.equal(oppGroup({ type: 'company', subtype: 'competition' }), 'academic');
  assert.equal(oppGroup({ type: 'company' }), 'intern');
  assert.equal(oppGroup({ type: 'company', subtype: 'camp' }), 'intern');
  assert.equal(oppGroup({ type: 'company', subtype: 'summit' }), 'intern');
  assert.equal(oppGroup({ type: 'grant', subtype: 'workandtravel' }), 'intern');
  assert.equal(oppGroup({ type: 'company', subtype: 'hackathon' }), 'events');
  assert.equal(oppGroup({ type: 'grant', subtype: 'hackathon' }), 'events');
  const f = feedItems(input({ opportunities: [oppGrant, oppIntern], jobs: [jobPy], events: [ev(7, '2026-11-20T10:00:00')] }));
  const g = Object.fromEntries(f.map(x => [x.key, x.group]));
  assert.deepEqual(g, { 'opp:o1': 'academic', 'opp:o2': 'intern', 'job:j1': 'jobs', 'event:7': 'events' });
  assert.equal(f.find(x => x.key === 'event:7')!.go, 'event:7');
  assert.equal(f.find(x => x.key === 'opp:o1')!.go, 'opp:o1');
});

test('academic outranks a non-academic job and an internship of equal match', () => {
  const f = feedItems(input({ rank, opportunities: [opp('i1', { spec: ['it'] }), opp('g1', { type: 'grant', spec: ['it'] })], jobs: [job('x1', { spec: ['it'] })] }));
  assert.equal(f[0].key, 'opp:g1');
  assert.ok(f[0].score - f.find(x => x.key === 'opp:i1')!.score === ACADEMIC_BONUS);
  assert.ok(f.find(x => x.key === 'opp:g1')!.score > f.find(x => x.key === 'job:x1')!.score);
});

test('a near deadline lifts an item; a farther one does not; ties go to the nearer deadline, then id', () => {
  const f = feedItems(input({ opportunities: [opp('a', { deadline: '2026-12-30' }), opp('b', { deadline: '2026-11-20' }), opp('c', { deadline: '2026-11-28' })] }));
  assert.deepEqual(ids(f), ['opp:b', 'opp:c', 'opp:a']);
  assert.ok(f[0].score > f[2].score);
  assert.equal(f[1].score, f[0].score, '14 days is still urgent (the boundary)');
  const tie = feedItems(input({ opportunities: [opp('z', { deadline: '2026-12-30' }), opp('y', { deadline: '2026-12-30' }), opp('n', { deadline: null })] }));
  assert.deepEqual(ids(tie), ['opp:y', 'opp:z', 'opp:n']);
});

test('past deadlines and finished events are out; today still counts; no deadline is kept', () => {
  const f = feedItems(input({
    opportunities: [opp('old', { deadline: '2026-11-13' }), opp('today', { deadline: TODAY }), opp('open', { deadline: null })],
    jobs: [job('oldj', { deadline: '2026-01-01' }), job('okj', { deadline: null })],
    events: [ev(1, '2026-11-10T10:00:00'), ev(2, '2026-11-12T10:00:00', { ends_at: '2026-11-14T23:00:00' }), ev(3, '2026-12-01T10:00:00')],
  }));
  assert.deepEqual(ids(f).sort(), ['event:2', 'event:3', 'job:okj', 'opp:open', 'opp:today']);
});

test('courses and discounts never come in (the input has no way to carry them)', () => {
  const f = feedItems({ ...input({ opportunities: [oppGrant] }), courses: [{ id: 'c1' }], discounts: [{ id: 'd1' }] } as unknown as FeedInput);
  assert.deepEqual(ids(f), ['opp:o1']);
});

test('the job quota: never two jobs in a window of four while other items remain; at most JOB_SHARE', () => {
  assert.equal(JOB_SHARE, 0.25);
  const opps = Array.from({ length: 12 }, (_, i) => opp('o' + String(i).padStart(2, '0'), { deadline: null }));
  // every job is urgent and matches: by score they would lead
  const jobs = Array.from({ length: 8 }, (_, i) => job('j' + i, { spec: ['it'], city: 'astana', deadline: '2026-11-16' }));
  const f = feedItems(input({ rank, opportunities: opps, jobs }));
  const isJob = f.map(x => x.group === 'jobs');
  const kept = isJob.slice(0, 12 + 3); // while other items remain
  for (let i = 0; i + 4 <= kept.length; i++) assert.ok(kept.slice(i, i + 4).filter(Boolean).length <= 1, `window at ${i}: ${kept.slice(i, i + 4)}`);
  for (let n = 1; n <= 12; n++) assert.ok(isJob.slice(0, n).filter(Boolean).length <= Math.ceil(n * JOB_SHARE), `prefix ${n}`);
  assert.equal(f.length, 20, 'leftover jobs still come, at the end');
  assert.ok(isJob.slice(-5).every(Boolean), 'the rest of the jobs close the list');
  // jobs alone: all of them
  assert.equal(feedItems(input({ jobs })).length, 8);
});

test('the quota with a low-ranked job: it is not pulled up, and later jobs keep the gap', () => {
  const opps = Array.from({ length: 10 }, (_, i) => opp('o' + i, { deadline: null }));
  const f = feedItems(input({ opportunities: opps, jobs: [job('a', { deadline: null }), job('b', { deadline: null })] }));
  const pos = f.map((x, i) => (x.group === 'jobs' ? i : -1)).filter(i => i >= 0);
  assert.ok(pos.every((p, i) => i === 0 || p - pos[i - 1] >= 4), `job places ${pos}`);
});

test('filterFeed: a chip shows its group in rank order, without the quota; counts per chip', () => {
  const opps = [opp('g1', { type: 'grant', deadline: '2026-11-30' }), opp('i1'), opp('h1', { subtype: 'hackathon' })];
  const jobs = [job('j1'), job('j2'), job('j3')];
  const f = feedItems(input({ opportunities: opps, jobs, events: [ev(5, '2026-12-05T10:00:00')] }));
  assert.equal(filterFeed(f, 'all'), f);
  assert.deepEqual(ids(filterFeed(f, 'academic')), ['opp:g1']);
  assert.deepEqual(ids(filterFeed(f, 'jobs')), ['job:j1', 'job:j2', 'job:j3']);
  assert.deepEqual(ids(filterFeed(f, 'events')).sort(), ['event:5', 'opp:h1']);
  assert.deepEqual(filterFeed(f, 'intern').map(x => x.key), ['opp:i1']);
  assert.deepEqual(feedCounts(f), { all: 7, academic: 1, intern: 1, events: 2, jobs: 3 });
});

test('an empty profile (rank null) still ranks: academic first, then the nearer deadline', () => {
  const f = feedItems(input({ opportunities: [opp('i1', { deadline: '2026-11-20' }), opp('g1', { type: 'grant', deadline: '2026-12-30' })], jobs: [job('j1')] }));
  assert.equal(f[0].key, 'opp:g1');
  assert.ok(f.every(x => x.reason === null));
  assert.deepEqual(feedItems(input()), []);
});

test('with a profile the reason of the match travels with the item', () => {
  const f = feedItems(input({ rank, opportunities: [opp('i1', { spec: ['it'] })] }));
  assert.deepEqual(f[0].reason, ['Факультетіңізге сай', 'Подходит вашему факультету']);
});

test('seen + quota: hiding seen items happens before the job quota, so jobs do not bunch up', () => {
  const opps = Array.from({ length: 8 }, (_, i) => opp('o' + i, { deadline: null }));
  const jobs = Array.from({ length: 3 }, (_, i) => job('j' + i, { deadline: null }));
  const seen = Object.fromEntries(opps.slice(0, 5).map(o => [o.id, 1]));
  const f = feedItems(input({ opportunities: opps, jobs, seen, hideSeen: true }));
  assert.deepEqual(ids(f).filter(k => k.startsWith('opp:')), ['opp:o5', 'opp:o6', 'opp:o7']);
  assert.equal(f.length, 6);
  // 3 other items remain: the quota keeps jobs out of the first 3 places, the rest follows at the end
  assert.deepEqual(f.slice(0, 3).map(x => x.group === 'jobs'), [false, false, false]);
  assert.equal(feedItems(input({ opportunities: opps, jobs, seen, hideSeen: false })).length, 11);
});

test('a close deadline counts once with a profile: URGENCY_BONUS replaces the deadline signal', () => {
  const near = feedItems(input({ rank, opportunities: [opp('n', { deadline: '2026-11-20', spec: ['all'], city: 'x', posted_at: '2020-01-01' })] }))[0];
  const far = feedItems(input({ rank, opportunities: [opp('f', { deadline: '2026-12-30', spec: ['all'], city: 'x', posted_at: '2020-01-01' })] }))[0];
  assert.equal(near.score - far.score, URGENCY_BONUS);
});

test('kind: subtype, then the feed category, then the type; vacancies are jobs; contest events are contests', () => {
  const k = (o: Partial<Opportunity>) => feedKind({ kind: 'opp', opp: opp('k', o) });
  assert.equal(k({ type: 'grant', subtype: 'competition' }), 'contest');
  assert.equal(k({ type: 'grant', subtype: 'scholarship' }), 'scholarship');
  assert.equal(k({ type: 'grant', subtype: undefined }), 'grant');
  assert.equal(k({ type: 'company', subtype: undefined }), 'internship');
  assert.equal(k({ type: 'intl', subtype: undefined }), 'mobility');
  assert.equal(k({ type: 'grant', subtype: undefined, feed: { category: 'olympiad' } as Opportunity['feed'] }), 'contest');
  assert.equal(k({ type: 'grant', subtype: undefined, feed: { category: 'scholarship' } as Opportunity['feed'] }), 'scholarship');
  assert.equal(feedKind({ kind: 'job' }), 'job');
  assert.equal(feedKind({ kind: 'event', event: ev(1, '2026-12-01T06:00:00Z', { cat: 'hackathon' }) }), 'contest');
  assert.equal(feedKind({ kind: 'event', event: ev(2, '2026-12-01T06:00:00Z', { cat: 'conf' }) }), 'event');
});
