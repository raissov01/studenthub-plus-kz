/* University / dean's office dashboard (FEATURE_DEANDASH) at /admin/university: staff of one university, an admin
   picking another, «< 5» cells, the empty state, the CSV, a student and a switched-off flag — kk and ru, at the phone
   width of the project (360 / 390) and at 1280. Mocked API. */
import type { Page } from '@playwright/test';
import { test, expect, onboard, fits, label } from './fixtures';
import { config } from './content';
import type { Lang } from '../src/lib/types';

const KAZATU = 'Сейфуллин университеті';
const ENU = 'Л.Н. Гумилев атындағы ЕҰУ';
const user = (lang: Lang, role: string) => ({ id: 717, name: 'Деканат Қызметкері', role, lang, consentAt: '2026-01-01', isAdult: true, university: KAZATU });
const share = (num: number | '< 5', den: number | '< 5', rate: number | null) => ({ num, den, rate });
const weeks = ['2026-09-21', '2026-09-28', '2026-10-05', '2026-10-12', '2026-10-19', '2026-10-26', '2026-11-02', '2026-11-09'];

function dashboard(univ: string, extra: Record<string, unknown> = {}) {
  return {
    university: univ, weeks: 8, from: '2026-09-21', today: '2026-11-14', minGroup: 5, students: 412,
    weekly: weeks.map((start, i) => ({
      start, partial: i === weeks.length - 1, active: 120 + i * 10, planners: i === 0 ? '< 5' : 60 + i * 8, newStudents: i % 3 === 0 ? 0 : 12,
      groups: i === 2 ? 6 : 0, announcements: 10 + i, applications: i === 4 ? '< 5' : 9,
    })),
    engagement: {
      active: share(301, 412, 73.1), planners: share(188, 412, 45.6), newStudents: 64, day1: share(30, 64, 46.9), day7: share('< 5', 64, null),
      byFaculty: [{ key: 'Агрономия', students: 220, active: 170, planners: 101 }, { key: 'IT', students: 180, active: 120, planners: 80 }, { key: 'other', students: 12, active: 11, planners: '< 5' }],
      byCourse: [{ key: '1', students: 200, active: 150, planners: 90 }, { key: '2', students: 212, active: 151, planners: 98 }],
    },
    groups: { total: 23, created: 6, withTimetable: share(15, 23, 65.2), announcements: 108, announcementsPerWeek: 13.5, members: share(240, 412, 58.3), verified: share(97, 412, 23.5) },
    docreq: { open: 7, ready: '< 5', collected: 31, rejected: 0, medianHoursToReady: 26.5 },
    voice: {
      surveys: [{ id: 4, title: 'Асхана сапасы', status: 'published', responses: share(156, 412, 37.9) }, { id: 3, title: 'Жатақхана', status: 'closed', responses: share('< 5', 40, null) }],
      responses: share('< 5', 452, null),
      feedback: { tickets: 18, onTime: share('< 5', 18, null), overdue: '< 5', medianHoursToReply: 20, wellbeingRequests: '< 5' },
    },
    careers: { applications: 77, applicants: 41, responded14: share(39, 60, 65), fairVisits: 130, fairVisitors: 88 },
    ...extra,
  };
}

const empty = (univ: string) => dashboard(univ, {
  students: 0, weekly: weeks.map((start, i) => ({ start, partial: i === 7, active: 0, planners: 0, newStudents: 0, groups: 0, announcements: 0, applications: 0 })),
  engagement: { active: share(0, 0, null), planners: share(0, 0, null), newStudents: 0, day1: share(0, 0, null), day7: share(0, 0, null), byFaculty: [], byCourse: [] },
  groups: { total: 0, created: 0, withTimetable: share(0, 0, null), announcements: 0, announcementsPerWeek: null, members: share(0, 0, null), verified: share(0, 0, null) },
  docreq: null,
  voice: { surveys: [], responses: share(0, 0, null), feedback: { tickets: 0, onTime: share(0, 0, null), overdue: 0, medianHoursToReply: null, wellbeingRequests: 0 } },
  careers: { applications: 0, applicants: 0, responded14: share(0, 0, null), fairVisits: 0, fairVisitors: 0 },
});

async function signedIn(page: Page, lang: Lang, role: string, on = true) {
  await page.route('**/api/config', route => route.fulfill({ json: { ...config, features: { ...config.features, deandash: on, docreq: true } } }));
  await page.route('**/api/me', route => route.fulfill({ json: { user: user(lang, role), needsConsent: false, inboxUnread: 0, console: role !== 'student' } }));
}

/** mocks the dashboard; returns the query strings asked */
async function mockDash(page: Page, answer: (q: URLSearchParams) => unknown) {
  const asked: string[] = [];
  await page.route('**/api/console/university/**', async route => {
    const u = new URL(route.request().url());
    asked.push(u.pathname + u.search);
    if (u.pathname.endsWith('.csv')) {
      return route.fulfill({ headers: { 'content-type': 'text/csv; charset=utf-8', 'content-disposition': 'attachment; filename="university-dashboard.csv"' }, body: 'section,metric,key,value,of,rate_percent\nengagement,students,,412,,\n' });
    }
    return route.fulfill({ json: answer(u.searchParams) });
  });
  await page.route('**/api/console/me', route => route.fulfill({ json: { admin: false, moderator: false, blocked: false, moderation: null, cafes: [], printShops: [], clubs: [], university: { name: KAZATU, drafts: 0, published: 0 }, feedback: [], employer: null, ambassador: false, mentor: false } }));
  return asked;
}

for (const width of [0, 1280]) {
  test(`staff: the dashboard of their university, «< 5» cells, period and CSV${width ? ' at 1280' : ''}`, async ({ page, lang }) => {
    const t = (kk: string, ru: string) => label(lang, kk, ru);
    if (width) await page.setViewportSize({ width, height: 900 });
    await signedIn(page, lang, 'university_staff');
    const asked = await mockDash(page, q => ({ ...dashboard(KAZATU), weeks: Number(q.get('weeks') || 8) }));
    await onboard(page, lang);
    await page.goto('/admin/university');
    const dd = page.locator('#deanDash');
    await expect(dd.getByRole('heading', { name: t('Университет көрсеткіштері', 'Показатели университета'), level: 1 })).toBeVisible();
    await expect(dd.locator('.dd-univ')).toHaveText(KAZATU);
    await expect(page.locator('#ddUniversity')).toHaveCount(0); // staff cannot pick another university
    await expect(dd.locator('#ddStudents b')).toHaveText((412).toLocaleString('ru-RU'));
    await expect(dd.locator('#ddWps b')).toHaveText('45.6%');
    await expect(dd.locator('#ddD7 b')).toHaveText('< 5');
    await expect(dd.locator('#ddWellbeing b')).toHaveText('< 5');
    await expect(dd.locator('#ddResponses b')).toHaveText('< 5');
    await expect(dd.locator('#ddPrivacy')).toContainText(t('Тек жиынтық сандар', 'Только сводные числа'));
    // small faculties are one «other» row; the hidden planners count stays hidden
    const fac = dd.locator('#ddByFaculty tbody tr');
    await expect(fac).toHaveCount(3);
    await expect(fac.nth(2)).toContainText(t('Басқа (5-тен аз топтар)', 'Другие (группы меньше 5)'));
    await expect(fac.nth(2)).toContainText('< 5');
    await expect(dd.locator('#ddByCourse')).toContainText(t('2-курс', '2 курс'));
    // weekly charts: 8 bars, a dashed stub for the hidden first week, the current week marked
    const bars = dd.locator('#ddChartWps .dd-col i');
    await expect(bars).toHaveCount(8);
    await expect(bars.first()).toHaveClass(/hid/);
    await expect(bars.last()).toHaveClass(/partial/);
    await expect(dd.locator('#ddChartWps .dd-bars')).toHaveAttribute('aria-label', /< 5/);
    await dd.locator('#ddChartWps summary').click();
    await expect(dd.locator('#ddChartWps tbody tr')).toHaveCount(8);
    // flat: no gradients, no blur anywhere on the dashboard
    const fancy = await dd.evaluate(root => [...root.querySelectorAll('*')].filter(el => {
      const s = getComputedStyle(el);
      return s.backgroundImage.includes('gradient') || (s.filter && s.filter !== 'none') || (s.backdropFilter && s.backdropFilter !== 'none');
    }).length);
    expect(fancy).toBe(0);
    await expect(dd.locator('#ddDocreq')).toBeVisible();
    await expect(dd.locator('#ddSurveys tbody tr')).toHaveCount(2);
    await fits(page);
    // period
    await dd.locator('#ddWeeks').getByRole('button', { name: `13 ${t('апта', 'нед.')}` }).click();
    await expect.poll(() => asked.some(a => a.includes('weeks=13'))).toBe(true);
    expect(asked.every(a => !a.includes('university='))).toBe(true);
    // CSV of the same aggregates
    const dl = page.waitForEvent('download');
    await dd.locator('#ddCsv').click();
    expect((await dl).suggestedFilename()).toBe('siva-university-dashboard.csv');
    expect(asked.some(a => a.startsWith('/api/console/university/dashboard.csv?weeks=13'))).toBe(true);
    // never a personal name on the page
    await expect(dd).not.toContainText('Айгерім');
  });
}

test('admin: picks another university from the list', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await signedIn(page, lang, 'admin');
  const asked = await mockDash(page, q => ({ ...dashboard(q.get('university') || KAZATU), universities: [KAZATU, ENU] }));
  await page.route('**/api/admin/dashboard', route => route.fulfill({ status: 404, json: { error: { code: 'not_found', message: 'x' } } }));
  await onboard(page, lang);
  await page.goto('/admin/university');
  const pick = page.locator('#ddUniversity');
  await expect(pick).toHaveValue(KAZATU);
  await pick.selectOption(ENU);
  await expect(page.locator('.dd-univ')).toHaveText(ENU);
  expect(asked.some(a => a.includes('university=' + encodeURIComponent(ENU).replace(/%20/g, '+')) || decodeURIComponent(a.replace(/\+/g, ' ')).includes('university=' + ENU))).toBe(true);
  await expect(page.getByRole('heading', { name: t('Университет көрсеткіштері', 'Показатели университета'), level: 1 })).toBeVisible();
  await fits(page);
});

test('empty university: an empty state instead of rows of zeros', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await signedIn(page, lang, 'university_staff');
  await mockDash(page, () => empty(KAZATU));
  await onboard(page, lang);
  await page.goto('/admin/university');
  await expect(page.locator('#deanDash')).toContainText(t('Бұл университет бойынша әзірге дерек жоқ.', 'По этому университету пока нет данных.'));
  await expect(page.locator('#ddEngagement')).toHaveCount(0);
  await fits(page);
});

for (const who of ['student', 'forbidden', 'off'] as const) {
  test(`not-found screen: ${who}`, async ({ page, lang }) => {
    await signedIn(page, lang, who === 'student' ? 'student' : 'university_staff', who !== 'off');
    const asked = await mockDash(page, () => dashboard(KAZATU));
    if (who === 'forbidden') {
      await page.route('**/api/console/university/dashboard?**', route => route.fulfill({ status: 403, json: { error: { code: 'forbidden', message: 'Нет доступа' } } }));
    }
    await onboard(page, lang);
    await page.goto('/admin/university');
    await expect(page.getByText(label(lang, 'Мұндай бет жоқ.', 'Такой страницы нет.'))).toBeVisible();
    await expect(page.locator('#deanDash')).toHaveCount(0);
    if (who !== 'forbidden') expect(asked).toEqual([]); // a student or a switched-off flag makes no request at all
  });
}
