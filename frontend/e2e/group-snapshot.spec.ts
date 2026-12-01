/* Night 2, unit U2: the device copy of the student's groups has an owner and a date; the official timetable block does
   not vanish when the groups request fails; a guest is told how to get the official timetable. Mocked API; runs in CI. */
import type { Page } from '@playwright/test';
import { test, expect, onboard, label } from './fixtures';
import { config } from './content';
import type { Lang } from '../src/lib/types';

const pad = (n: number) => String(n).padStart(2, '0');
const almaty = (d: Date) => new Date(d.toLocaleString('en-US', { timeZone: 'Asia/Almaty' })); // the app's «today» is Almaty's, the runner's clock is UTC
const ymd = (d: Date) => { const a = almaty(d); return `${a.getFullYear()}-${pad(a.getMonth() + 1)}-${pad(a.getDate())}`; };
const UID = 701;
const official = (code: string, gid: number) => ({
  group_id: gid, code, base_code: code, institute: 'Институт бизнеса и цифровых технологий', course: 1, programme: 'В057 "Бағдарламалық инженерия"', lang: 'kk',
  valid_from: '2026-09-01', valid_to: '2099-12-12', updated_at: '2026-11-20', checked_at: ymd(new Date()),
  source_url: 'https://kazatu.edu.kz/x.zip', stale: false, active: true, auto: false, notify: false,
});
const mineOf = (code: string, gid: number) => ({
  groups: [{ id: gid, university: 'KATU', name: code, join_code: '', semester_start: null, role: 'official', members: 0 }],
  entries: [{ id: gid * 10, group_id: gid, wd: 0, t: '09:00', end: '09:50', subject: 'Математика', room: '101', teacher: 'Т.', kind: 'lecture', parity: 'every' }],
  overrides: [], broadcasts: [], today: ymd(new Date()), official: official(code, gid),
});

async function setup(page: Page, lang: Lang, o: { groups: 'fail' | 'ok'; user?: boolean; seed?: unknown }) {
  const guest = o.user === false;
  const user = { id: UID, name: 'Аружан Тест', role: 'student', lang, consentAt: '2026-01-01', isAdult: true, university: 'Сейфуллин университеті', faculty: 'IT' };
  const state = { groups: o.groups, calls: 0 };
  await page.route('**/api/**', route => {
    const p = new URL(route.request().url()).pathname;
    if (p === '/api/config') return route.fulfill({ json: { ...config, features: { ...config.features, groups: true, katu_timetable: true } } });
    if (p === '/api/me') return route.fulfill({ json: guest ? { user: null, needsConsent: false } : { user, needsConsent: false, inboxUnread: 0 } });
    if (p === '/api/groups/mine') {
      state.calls++;
      return state.groups === 'fail' ? route.fulfill({ status: 503, json: { error: { code: 'unavailable', message: 'down' } } }) : route.fulfill({ json: mineOf('06-057-26-01', 901) });
    }
    if (p.startsWith('/api/me/doc-checklists')) return route.fulfill({ json: { items: [] } });
    if (p === '/api/katu-timetable/catalog') return route.fulfill({ json: { groups: [], updated_at: '2026-11-20T10:00:00Z', source: '' } });
    return route.fallback();
  });
  return state;
}
const seed = (page: Page, value: unknown) => page.addInitScript(v => {
  try { if (!sessionStorage.getItem('gSeed')) { sessionStorage.setItem('gSeed', '1'); localStorage.setItem('siva.groups.v1', JSON.stringify(v)); } } catch { /* ignore */ }
}, value);

test('groups request fails, no copy: the official block stays with «retry», and the retry brings the week', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const st = await setup(page, lang, { groups: 'fail' });
  await onboard(page, lang);
  await page.goto('/timetable');
  const box = page.locator('#officialUnavailable');
  await expect(box).toContainText(t('Ресми кесте қазір қолжетімсіз', 'Официальное расписание сейчас недоступно'));
  st.groups = 'ok';
  await page.locator('#officialRetry').click();
  await expect(page.locator('#officialCode')).toHaveText('06-057-26-01');
  await expect(page.locator('#officialUnavailable')).toHaveCount(0);
});

test('another account\'s copy on the device is never shown', async ({ page, lang }) => {
  await setup(page, lang, { groups: 'fail' });
  await seed(page, { v: 2, uid: 999, savedAt: Date.now() - 3600_000, mine: mineOf('99-999-99-99', 999) });
  await onboard(page, lang);
  await page.goto('/timetable');
  await expect(page.locator('#officialUnavailable')).toBeVisible();
  await expect(page.locator('body')).not.toContainText('99-999-99-99');
  expect(await page.evaluate(() => localStorage.getItem('siva.groups.v1'))).toBeNull();
});

test('own copy while the refresh fails: shown with its date, marked as a copy', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await setup(page, lang, { groups: 'fail' });
  await seed(page, { v: 2, uid: UID, savedAt: Date.now() - 3600_000, mine: mineOf('06-057-26-01', 901) });
  await onboard(page, lang);
  await page.goto('/timetable');
  await expect(page.locator('#officialCode')).toHaveText('06-057-26-01');
  await expect(page.locator('#officialCopy')).toContainText(t('құрылғыдағы көшірме', 'копия на устройстве'));
});

test('the first format of the copy (no owner) still reads, and a fresh answer rewrites it with the owner and date', async ({ page, lang }) => {
  await setup(page, lang, { groups: 'ok' });
  await seed(page, mineOf('06-057-26-01', 901));
  await onboard(page, lang);
  await page.goto('/timetable');
  await expect(page.locator('#officialCode')).toHaveText('06-057-26-01');
  await expect.poll(async () => JSON.parse((await page.evaluate(() => localStorage.getItem('siva.groups.v1'))) || '{}')).toMatchObject({ v: 2, uid: UID });
});

test('guest: the timetable says how to get the official one, and the button opens sign-in', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await setup(page, lang, { groups: 'ok', user: false });
  await onboard(page, lang);
  await page.goto('/timetable');
  await expect(page.locator('#officialGuest')).toContainText(t('Алдымен топты таңда', 'Сначала выбери группу'));
  await page.locator('#officialGuestSignIn').click();
  await expect(page.getByRole('dialog')).toBeVisible();
});
