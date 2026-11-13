import { test } from 'node:test';
import assert from 'node:assert/strict';
import { describe, matchesSaved, sameSearch, savedResults, searchFromUi, type Matchable, type SavedSearch } from './alerts';
import type { Job, Opportunity } from './types';
import { jobFull, jobPy, oppGrant, oppIntern } from './alerts.fixtures.test';

const J = (item: Job): Matchable => ({ kind: 'jobs', item });
const O = (item: Opportunity): Matchable => ({ kind: 'opportunities', item });
const S = (p: Partial<SavedSearch>) => ({ query: '', scope: 'all' as const, filters: {}, ...p });
const today = '2026-11-14';

test('matchesSaved follows the server rules (backend/internal/alerts TestMatches)', () => {
  const cases: [string, ReturnType<typeof S>, Matchable, boolean][] = [
    ['empty search matches all', S({}), O(oppIntern), true],
    ['query words any language, case-insensitive', S({ query: 'PYTHON kaspi' }), J(jobPy), true],
    ['query word missing', S({ query: 'python java' }), J(jobPy), false],
    ['query in description', S({ query: 'кешкі' }), J(jobPy), true],
    ['scope jobs rejects opportunity', S({ query: 'python', scope: 'jobs' }), O(oppIntern), false],
    ['scope opps rejects job', S({ scope: 'opps' }), J(jobPy), false],
    ['job category defaults to parttime', S({ filters: { category: 'parttime' } }), J(jobPy), true],
    ['job category fulltime', S({ filters: { category: 'parttime' } }), J(jobFull), false],
    ['opp type', S({ filters: { category: 'grant' } }), O(oppGrant), true],
    ['opp subtype', S({ filters: { category: 'scholarship' } }), O(oppGrant), true],
    ['opp category miss', S({ filters: { category: 'mobility' } }), O(oppGrant), false],
    ['city', S({ filters: { city: 'astana' } }), J(jobPy), true],
    ['city miss', S({ filters: { city: 'almaty' } }), J(jobPy), false],
    ['paid job', S({ filters: { pay: 'paid' } }), J(jobPy), true],
    ['unpaid job', S({ filters: { pay: 'unpaid' } }), J(jobFull), true],
    ['funded opp is paid', S({ filters: { pay: 'paid' } }), O(oppGrant), true],
    ['unfunded opp is unpaid', S({ filters: { pay: 'paid' } }), O(oppIntern), false],
    ['no experience job', S({ filters: { noExp: true } }), J(jobPy), true],
    ['no experience job miss', S({ filters: { noExp: true } }), J(jobFull), false],
    ['no experience opp asks skills', S({ filters: { noExp: true } }), O(oppIntern), false],
    ['evening tag', S({ filters: { tags: ['evening'] } }), J(jobPy), true],
    ['evening + remote needs both', S({ filters: { tags: ['evening', 'remote'] } }), J(jobPy), false],
    ['remote opp by city', S({ filters: { tags: ['remote'] } }), O(oppGrant), true],
    ['evening never an opp', S({ filters: { tags: ['evening'] } }), O(oppGrant), false],
    ['deadline window in', S({ filters: { deadlineDays: 7 } }), J(jobPy), true],
    ['deadline window out', S({ filters: { deadlineDays: 5 } }), J(jobPy), false],
    ['deadline window needs a deadline', S({ filters: { deadlineDays: 30 } }), O(oppIntern), false],
  ];
  for (const [name, s, m, want] of cases) assert.equal(matchesSaved(s, m, today), want, name);
});

test('searchFromUi keeps what the student is looking at', () => {
  const ui = { sq: '  python   dev ', sk: 'all', jf: { noexp: true, evening: true, today: true, remote: false }, city: 'astana' };
  assert.deepEqual(searchFromUi('jobs', ui), { name: 'python dev', query: 'python dev', scope: 'jobs', filters: { city: 'astana', noExp: true, tags: ['evening'] } });
  assert.deepEqual(searchFromUi('intern', ui), { name: 'python dev', query: 'python dev', scope: 'opps', filters: {} });
  assert.equal(searchFromUi('all', { ...ui, sk: 'jobs' }).scope, 'jobs');
  assert.equal(searchFromUi('all', { ...ui, sk: 'intern' }).scope, 'opps');
  assert.equal(searchFromUi('all', { ...ui, sk: 'events' }).scope, 'all');
  assert.equal(searchFromUi('all', { ...ui, sq: 'x'.repeat(150) }).query.length, 100);
});

test('savedResults: matching items, newest first, then by id', () => {
  const s = { id: 1, name: 'p', query: 'python', scope: 'all' as const, filters: {}, alerts: true, lastAlertAt: null, createdAt: '' };
  const r = savedResults(s, { jobs: [jobPy, jobFull], opportunities: [oppIntern, oppGrant] }, today);
  assert.deepEqual(r.map(m => m.item.id), ['j1', 'o2']);
  const r2 = savedResults({ ...s, query: '' }, { jobs: [jobPy, jobFull], opportunities: [oppIntern, oppGrant] }, today);
  assert.deepEqual(r2.map(m => m.item.id), ['j1', 'o1', 'o2', 'j2']);
});

test('describe and sameSearch', () => {
  const tt = (kk: string) => kk;
  assert.deepEqual(describe({ scope: 'jobs', filters: { pay: 'paid', noExp: true, tags: ['remote', 'evening'], deadlineDays: 7 } }, tt),
    ['Вакансиялар', 'Ақылы', 'Тәжірибесіз', 'Кешке', 'Қашықтан', 'Мерзімі 7 күн ішінде']);
  assert.equal(sameSearch(S({ query: 'a', filters: { tags: ['remote', 'evening'], city: 'astana' } }), S({ query: 'a', filters: { city: 'astana', tags: ['evening', 'remote'] } })), true);
  assert.equal(sameSearch(S({ query: 'a' }), S({ query: 'a', scope: 'jobs' })), false);
  assert.equal(sameSearch(S({ query: 'a', filters: { city: 'astana' } }), S({ query: 'a' })), false);
});
