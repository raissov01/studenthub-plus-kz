import type { Page, Route } from '@playwright/test';
import { test, expect, onboard, fits, label } from './fixtures';
import { config } from './content';
import type { Lang } from '../src/lib/types';

/* The official KATU timetable (FEATURE_KATU_TIMETABLE) against a mock of /api/groups/mine and /api/katu-timetable/*. The
   importer, the parser, idempotency, change alerts, precedence and RLS are covered by backend/internal/katutt tests. */

const pad = (n: number) => String(n).padStart(2, '0');
// The browser's clock starts on a Wednesday morning in Almaty inside the term the mocks describe, so «today», the
// next class and «no more classes today» do not depend on when CI runs (an evening run used to find no class left).
// The helpers below read the same moment; the app's «today» is Almaty's (the browser runs in that zone).
const NOW = new Date('2026-11-25T05:00:00Z'); // Wed 25.11.2026 10:00 Asia/Almaty
const now = () => new Date(NOW);
const almaty = (d: Date) => new Date(d.toLocaleString('en-US', { timeZone: 'Asia/Almaty' }));
const ymd = (d: Date) => { const a = almaty(d); return `${a.getFullYear()}-${pad(a.getMonth() + 1)}-${pad(a.getDate())}`; };
const todayWd = () => (almaty(now()).getDay() + 6) % 7;
// install(): the page starts at NOW and its time keeps flowing (a frozen Date.now would stall the app's own debounces)
test.beforeEach(async ({ page }) => { await page.clock.install({ time: NOW }); });

const G1 = { group_id: 901, code: '06-057-26-01', institute: 'Институт бизнеса и цифровых технологий', course: 1, programme: 'В057 "Бағдарламалық инженерия"', lang: 'kk', stale: false };
const G2 = { group_id: 902, code: '06-057-26-02', institute: 'Институт бизнеса и цифровых технологий', course: 1, programme: 'В057 "Бағдарламалық инженерия"', lang: 'kk', stale: false };
const G3 = { group_id: 903, code: '01-077-23-01', institute: 'Институт сельского и лесного хозяйства', course: 4, programme: '“Агрономия”В077', lang: 'kk', stale: false };

function mock(lang: Lang, studyGroup: string | null) {
  const user = { id: 701, name: 'Аружан Тест', role: 'student', lang, consentAt: '2026-01-01', isAdult: true, university: 'Сейфуллин университеті', faculty: 'IT' };
  const s = { follow: null as null | { mode: string; group_id?: number; notify?: boolean }, notify: false, calls: [] as string[] };
  // a class late today, so «Бүгін» always has it as the next one
  const entry = (gid: number, subject: string) => ({ id: gid * 10, group_id: gid, wd: todayWd(), t: '23:00', end: '23:50', subject, room: '2419', teacher: 'Оқытушы 1.Т.', kind: 'lecture', parity: 'every' });
  const mine = () => {
    const today = ymd(now());
    const base = { groups: [] as unknown[], entries: [] as unknown[], overrides: [], broadcasts: [], today };
    let g: typeof G1 | null = null, auto = false;
    if (s.follow?.mode === 'hidden') g = null;
    else if (s.follow?.mode === 'group') g = [G1, G2, G3].find(x => x.group_id === s.follow!.group_id) ?? null;
    else if (studyGroup === G1.code) { g = G1; auto = true; }
    if (!g) return base;
    return {
      ...base,
      groups: [{ id: g.group_id, university: g.institute, name: g.code, join_code: '', semester_start: null, role: 'official', members: 0 }],
      entries: [entry(g.group_id, g.group_id === 901 ? 'Ақпараттық технологиялар' : 'Агрономия негіздері')],
      official: {
        group_id: g.group_id, code: g.code, base_code: g.code, institute: g.institute, course: g.course, programme: g.programme, lang: g.lang,
        valid_from: '2026-09-01', valid_to: '2026-12-12', updated_at: '2026-11-20', checked_at: today,
        source_url: 'https://kazatu.edu.kz/webroot/js/kcfinder/upload/files/x.zip', stale: false, active: true, auto, notify: s.notify,
      },
    };
  };
  const handle = async (route: Route) => {
    const req = route.request();
    const p = new URL(req.url()).pathname, m = req.method();
    s.calls.push(`${m} ${p}`);
    if (p === '/api/config') return route.fulfill({ json: { ...config, features: { ...config.features, groups: true, katu_timetable: true } } });
    if (p === '/api/me') return route.fulfill({ json: { user: { ...user, studyGroup }, needsConsent: false, inboxUnread: 0 } });
    if (p === '/api/groups/mine') return route.fulfill({ json: mine() });
    if (p.startsWith('/api/me/doc-checklists')) return route.fulfill({ json: { items: [] } });
    if (p === '/api/katu-timetable/catalog') return route.fulfill({ json: { groups: [G1, G2, G3], updated_at: '2026-11-20T10:00:00Z', source: 'https://kazatu.edu.kz/ru/pages/obucenie/bakalavriat' } });
    if (p === '/api/katu-timetable/follow' && m === 'PUT') {
      const b = req.postDataJSON();
      s.follow = b;
      if (typeof b.notify === 'boolean') s.notify = b.notify;
      return route.fulfill({ json: { ok: true } });
    }
    return route.fallback();
  };
  return { s, handle };
}

async function setup(page: Page, lang: Lang, studyGroup: string | null) {
  const m = mock(lang, studyGroup);
  await page.route('**/api/**', m.handle);
  return m;
}

test('official timetable: a Platonus-linked student sees their own group on «Бүгін» and «Сабақ кестесі», turns alerts on', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const m = await setup(page, lang, '06-057-26-01');
  await onboard(page, lang);

  await page.goto('/');
  await expect(page.locator('#nextClass')).toContainText('Ақпараттық технологиялар');
  await expect(page.locator('#nextClass')).toContainText(t('Ресми кесте', 'Официальное расписание'));
  await expect(page.locator('#nextClass')).toContainText('20.11');
  await expect(page.locator('#todaySource a')).toHaveAttribute('href', /kazatu\.edu\.kz/);
  await fits(page);

  await page.goto('/timetable');
  await expect(page.locator('#officialCode')).toHaveText('06-057-26-01');
  await expect(page.locator('#officialStamp')).toContainText(t('жаңартылды 20.11', 'обновлено 20.11'));
  await expect(page.locator('#officialStamp')).toContainText(t('Platonus тобыңыз бойынша', 'по вашей группе в Platonus'));
  await expect(page.locator('#officialWeek .tt-row', { hasText: 'Ақпараттық технологиялар' })).toHaveCount(1);
  // the official group is not listed as a membership
  await expect(page.locator('#ttGroups')).toHaveCount(0);
  // alerts: off until the student turns them on (no badge, opt-in)
  await expect(page.locator('#officialNotify')).not.toBeChecked();
  await page.locator('#officialNotify').check();
  await expect(page.locator('#officialNotify')).toBeChecked();
  expect(m.s.follow).toEqual({ mode: 'auto', notify: true });
  await fits(page);
});

test('official timetable: without a Platonus group the student picks institute → course → group', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const m = await setup(page, lang, null);
  await onboard(page, lang);

  await page.goto('/timetable');
  await expect(page.locator('#officialPicker')).toBeVisible();
  await page.locator('#offInst').selectOption('Институт сельского и лесного хозяйства');
  await page.locator('#offCourse').selectOption('4');
  await page.locator('#offGroup').selectOption('903');
  await page.locator('#officialSave').click();
  await expect(page.locator('#officialCode')).toHaveText('01-077-23-01');
  expect(m.s.follow).toEqual({ mode: 'group', group_id: 903 });
  await expect(page.locator('#officialWeek')).toContainText('Агрономия негіздері');

  await page.goto('/');
  await expect(page.locator('#nextClass')).toContainText('Агрономия негіздері');

  // hide it again
  await page.goto('/timetable');
  await page.locator('#officialHide').click();
  await expect(page.locator('#officialPicker')).toBeVisible();
  expect(m.s.follow).toEqual({ mode: 'hidden' });
  await expect(page.getByText(t('Ресми сабақ кестесі', 'Официальное расписание')).first()).toBeVisible();
  await fits(page);
});

/* Subgroups (А / Б): the group's lab classes are split on the sheets; the student picks one on the timetable. The mock
   filters like backend/internal/groups.FilterSubgroup (covered for real by backend/internal/katutt tests). */
function subgroupMock(lang: Lang) {
  const user = { id: 702, name: 'Айдана Тест', role: 'student', lang, consentAt: '2026-01-01', isAdult: true, university: 'Сейфуллин университеті', faculty: 'IT' };
  const s = { all: '', subjects: {} as Record<string, string>, puts: [] as Record<string, unknown>[] };
  // the week's days relative to today, so «Бүгін» only ever sees the two classes meant for it (the real data: Python (А) on Tuesday, (Б) on Thursday)
  const day = (n: number) => (todayWd() + n) % 7;
  const PY = 'python тілінде программалау', CPP = 'c / c ++ машиналық - бағытталған бағдарламалау';
  const base = { group_id: 905, room: '2406', teacher: 'Оқытушы 2.Т.', kind: 'lab', parity: 'every' };
  const all = [
    { ...base, id: 1, wd: day(1), t: '10:00', end: '11:50', subject: 'Python тілінде программалау', subgroup: 'A' },      // «Tuesday»
    { ...base, id: 2, wd: day(2), t: '10:00', end: '11:50', subject: 'Python тілінде программалау', subgroup: 'B' },      // «Thursday»
    { ...base, id: 3, wd: day(3), t: '11:00', end: '13:50', subject: 'C / C ++ машиналық - бағытталған бағдарламалау', subgroup: 'A' },
    { ...base, id: 4, wd: day(4), t: '13:00', end: '15:50', subject: 'C / C ++ машиналық - бағытталған бағдарламалау', subgroup: 'B' },
    { ...base, id: 5, wd: day(5), t: '08:00', end: '08:50', subject: 'Ақпараттық технологиялардың математикалық негіздері', kind: 'lecture' },
    // «Бүгін»: both subgroups have a class later today
    { ...base, id: 6, wd: todayWd(), t: '23:00', end: '23:20', subject: 'Операциялық жүйелер', subgroup: 'A' },
    { ...base, id: 7, wd: todayWd(), t: '23:30', end: '23:50', subject: 'Программалау технологиясы', subgroup: 'B' },
  ];
  const subjects = [
    { key: PY, name: 'Python тілінде программалау', subs: ['A', 'B'] }, { key: CPP, name: 'C / C ++ машиналық - бағытталған бағдарламалау', subs: ['A', 'B'] },
    { key: 'операциялық жүйелер', name: 'Операциялық жүйелер', subs: ['A'] }, { key: 'программалау технологиясы', name: 'Программалау технологиясы', subs: ['B'] },
  ];
  const mine = () => {
    const today = ymd(now());
    const entries = all.flatMap(e => {
      if (!('subgroup' in e)) return [e];
      const mineSub = s.subjects[e.subject.toLowerCase().replace(/\s+/g, ' ')] || s.all;
      if (!mineSub) return [e];                       // not chosen: both, tagged
      if (mineSub !== e.subgroup) return [];
      const { subgroup: _drop, ...plain } = e; void _drop;
      return [plain];
    });
    return {
      groups: [{ id: 905, university: 'Институт бизнеса', name: '06-057-25-02', join_code: '', semester_start: null, role: 'official', members: 0 }],
      entries, overrides: [], broadcasts: [], today,
      official: {
        group_id: 905, code: '06-057-25-02', base_code: '06-057-25-02', institute: 'Институт бизнеса', course: 2, programme: 'В057', lang: 'kk',
        valid_from: '2026-09-01', valid_to: '2026-12-12', updated_at: '2026-11-20', checked_at: today,
        source_url: 'https://kazatu.edu.kz/x.zip', stale: false, active: true, auto: true, notify: false,
        subgroup: { options: ['A', 'B'], subjects, choice: { all: s.all, subjects: s.subjects } },
      },
    };
  };
  const handle = async (route: Route) => {
    const req = route.request();
    const p = new URL(req.url()).pathname;
    if (p === '/api/config') return route.fulfill({ json: { ...config, features: { ...config.features, groups: true, katu_timetable: true } } });
    if (p === '/api/me') return route.fulfill({ json: { user: { ...user, studyGroup: '06-057-25-02' }, needsConsent: false, inboxUnread: 0 } });
    if (p === '/api/groups/mine') return route.fulfill({ json: mine() });
    if (p.startsWith('/api/me/doc-checklists')) return route.fulfill({ json: { items: [] } });
    if (p === '/api/katu-timetable/subgroup' && req.method() === 'PUT') {
      const b = req.postDataJSON() as { subject: string; subgroup: string };
      s.puts.push(b);
      if (b.subject) { if (b.subgroup) s.subjects[b.subject] = b.subgroup; else delete s.subjects[b.subject]; } else s.all = b.subgroup;
      return route.fulfill({ json: { ok: true } });
    }
    return route.fallback();
  };
  return { s, handle };
}

test('subgroups: choosing А keeps only the (А) classes on the week and «Бүгін»; «білмеймін» shows both again, tagged', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const m = subgroupMock(lang);
  await page.route('**/api/**', m.handle);
  await onboard(page, lang);

  await page.goto('/timetable');
  // not chosen: both Tuesday's (А) and Thursday's (Б) show, tagged, with the hint
  const week = page.locator('#officialWeek');
  await expect(page.locator('#subgroupChooser')).toContainText(t('Сіз қай кіші топтасыз?', 'В какой вы подгруппе?'));
  await expect(page.locator('#subgroup-none')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('#subgroupHint')).toBeVisible();
  await expect(week.locator('.tt-row', { hasText: 'Python тілінде программалау (А)' })).toHaveCount(1);
  await expect(week.locator('.tt-row', { hasText: 'Python тілінде программалау (Б)' })).toHaveCount(1);
  await fits(page);

  // А: Tuesday stays, Thursday goes; no tags; the hint goes
  await page.locator('#subgroup-A').click();
  await expect(page.locator('#subgroup-A')).toHaveAttribute('aria-pressed', 'true');
  expect(m.s.puts.at(-1)).toEqual({ group_id: 905, subject: '', subgroup: 'A' });
  await expect(week.locator('.tt-row', { hasText: 'Python тілінде программалау' })).toHaveCount(1);
  await expect(week.getByText('(А)')).toHaveCount(0);
  await expect(week.getByText('(Б)')).toHaveCount(0);
  await expect(page.locator('#subgroupHint')).toHaveCount(0);
  await expect(week.locator('.tt-row', { hasText: 'Ақпараттық технологиялардың' })).toHaveCount(1); // a class without a subgroup stays

  // «Бүгін»: the (А) class is next, the (Б) one is not offered
  await page.goto('/');
  await expect(page.locator('#nextClass')).toContainText('Операциялық жүйелер');
  await expect(page.locator('#nextClass')).not.toContainText('(А)');

  // back to «білмеймін»: both again, tagged
  await page.goto('/timetable');
  await page.locator('#subgroup-none').click();
  expect(m.s.puts.at(-1)).toEqual({ group_id: 905, subject: '', subgroup: '' });
  await expect(week.locator('.tt-row', { hasText: 'Python тілінде программалау (Б)' })).toHaveCount(1);
  await expect(page.locator('#subgroupHint')).toBeVisible();
  await page.goto('/');
  await expect(page.locator('#nextClass')).toContainText('Операциялық жүйелер (А)');
});

test('subgroups: one subject can differ from the default (Б overall, Python as А)', async ({ page, lang }) => {
  const m = subgroupMock(lang);
  await page.route('**/api/**', m.handle);
  await onboard(page, lang);
  await page.goto('/timetable');
  await page.locator('#subgroup-B').click();
  const week = page.locator('#officialWeek');
  await expect(week.locator('.tt-row', { hasText: 'C / C ++' })).toHaveCount(1);   // Friday (Б)
  await page.locator('#subgroupSubjects summary').click();
  const pythonA = page.getByRole('button', { name: /^Python тілінде программалау: А$/ });
  const [saved] = await Promise.all([
    page.waitForResponse(response =>
      new URL(response.url()).pathname === '/api/katu-timetable/subgroup' && response.request().method() === 'PUT'),
    pythonA.click(),
  ]);
  expect(saved.ok()).toBe(true);
  expect(m.s.puts.at(-1)).toEqual({ group_id: 905, subject: 'python тілінде программалау', subgroup: 'A' });
  await expect(pythonA).toHaveAttribute('aria-pressed', 'true');
  // Python is now the (А) one; C / C ++ stays the (Б) one
  await expect(week.locator('.tt-row', { hasText: 'Python тілінде программалау' })).toHaveCount(1);
  await expect(week.locator('.tt-row', { hasText: 'C / C ++' })).toHaveCount(1);
  await fits(page);
});
