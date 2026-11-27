import type { Page, Route } from '@playwright/test';
import { test, expect, onboard, fits, label } from './fixtures';
import { config } from './content';
import type { Lang } from '../src/lib/types';

/* The official KATU timetable (FEATURE_KATU_TIMETABLE) against a mock of /api/groups/mine and /api/katu-timetable/*. The
   importer, the parser, idempotency, change alerts, precedence and RLS are covered by backend/internal/katutt tests. */

const pad = (n: number) => String(n).padStart(2, '0');
const ymd = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
const todayWd = () => (new Date().getDay() + 6) % 7;

const G1 = { group_id: 901, code: '06-057-26-01', institute: 'Институт бизнеса и цифровых технологий', course: 1, programme: 'В057 "Бағдарламалық инженерия"', lang: 'kk', stale: false };
const G2 = { group_id: 902, code: '06-057-26-02', institute: 'Институт бизнеса и цифровых технологий', course: 1, programme: 'В057 "Бағдарламалық инженерия"', lang: 'kk', stale: false };
const G3 = { group_id: 903, code: '01-077-23-01', institute: 'Институт сельского и лесного хозяйства', course: 4, programme: '“Агрономия”В077', lang: 'kk', stale: false };

function mock(lang: Lang, studyGroup: string | null) {
  const user = { id: 701, name: 'Аружан Тест', role: 'student', lang, consentAt: '2026-01-01', isAdult: true, university: 'Сейфуллин университеті', faculty: 'IT' };
  const s = { follow: null as null | { mode: string; group_id?: number; notify?: boolean }, notify: false, calls: [] as string[] };
  // a class late today, so «Бүгін» always has it as the next one
  const entry = (gid: number, subject: string) => ({ id: gid * 10, group_id: gid, wd: todayWd(), t: '23:00', end: '23:50', subject, room: '2419', teacher: 'Оқытушы 1.Т.', kind: 'lecture', parity: 'every' });
  const mine = () => {
    const today = ymd(new Date());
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
