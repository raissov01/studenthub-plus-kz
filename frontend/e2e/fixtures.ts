import { test as base, expect, type Page } from '@playwright/test';
import { config, content } from './content';
import type { Content } from '../src/lib/types';
import type { Lang } from '../src/lib/types';

/** the projects run in Kazakh and Russian; English has its own spec (i18n-en.spec.ts) */
export type E2ELang = Exclude<Lang, 'en'>;
export const test = base.extend<{ lang: E2ELang }>({
  lang: async ({}, run, info) => { await run(info.project.metadata.lang as E2ELang); },
  page: async ({ page }, run) => {
    const failures: string[] = [];
    page.on('pageerror', err => failures.push(err.message));
    // Enforced CSP violations are test failures, including late loads and service worker registration.
    await page.exposeFunction('__reportCspViolation', (message: string) => failures.push(`CSP: ${message}`));
    // a first visit on «/» is sent to the public landing /welcome (features/landing/gate.ts); the app specs start in the app
    await page.addInitScript(() => { try { window.localStorage.setItem('studenthub.landing', '1'); } catch { /* ignore */ } });
    await page.addInitScript(() => {
      const violations: string[] = [];
      Object.assign(window, { __cspViolations: violations });
      document.addEventListener('securitypolicyviolation', e => {
        if (e.disposition === 'enforce') {
          const message = `${e.effectiveDirective}: ${e.blockedURI}`;
          violations.push(message);
          void (window as unknown as { __reportCspViolation: (m: string) => Promise<void> }).__reportCspViolation(message);
        }
      });
    });
    if (process.env.E2E_REAL_API !== '1') {
      await page.route('**/api/**', async route => {
        const path = new URL(route.request().url()).pathname;
        let json: unknown;
        if (path === '/api/config') json = config;
        else if (path === '/api/content') json = content;
        else if (path === '/api/me') json = { user: null, needsConsent: false };
        // the edge Caddy's session check for /files/* (docs/READER.md), asked before a signed-in cookie download
        else if (path === '/api/auth/files') { await route.fulfill({ status: 204 }); return; }
        else if (path === '/api/chat') {
          const body = route.request().postDataJSON();
          expect(body.messages.at(-1)?.role).toBe('user');
          expect(body.profile.gpa).toBeNull();
          json = { text: body.lang === 'ru' ? 'Начните с короткого резюме и выберите стажировку.' : 'Қысқа түйіндемеден бастап, тағылымдама таңдаңыз.' };
        } else if (/^\/api\/(events|analytics|client-errors)/.test(path)) json = { ok: true };
        else if (/^\/api\/discounts\//.test(path)) json = { worked: 0, failed: 0, mine: null };
        // home asks which cafés / print shops are real (components/views/shops.tsx); none unless a spec says so
        else if (path === '/api/cafes') json = { cafes: [] };
        else if (path === '/api/print/shops') json = { shops: [] };
        // «Бүгін» shows the newest official announcement (views/today.tsx); none unless a spec says so
        else if (path === '/api/announcements') json = { announcements: [] };
        // signed-in students' document checklists (features/doccheck/sync.ts): none unless a spec says so
        else if (path === '/api/me/doc-checklists') json = { items: [] };
        // «Сабақ туралы еске салу» (lib/lessonremind.ts): the defaults; a PUT (the device timetable copy) is accepted
        else if (path === '/api/me/lesson-reminders') json = { enabled: true, minutes: 15, choices: [10, 15, 30], ownCount: 0, ownSyncedAt: null };
        // the campus map's moderators' corrections (lib/campus-map.ts applyFixes); none unless a spec says so
        else if (path === '/api/campus-map/fixes') json = { fixes: [] };
        // «Студент ағыны» (docs/api/social.md) is off unless a spec says so: the API answers 404, the entry stays hidden
        else if (path.startsWith('/api/social/')) {
          await route.fulfill({ status: 404, json: { error: { code: 'not_found', message: 'not found' } } });
          return;
        }
        else {
          failures.push(`Unmocked API request: ${route.request().method()} ${path}`);
          await route.fulfill({ status: 501, json: { error: { code: 'unmocked' } } });
          return;
        }
        await route.fulfill({ json });
      });
    }
    // External services are isolated in the deterministic suite. A separate test loads the real widget source.
    await page.route('https://fonts.googleapis.com/**', route => route.fulfill({ contentType: 'text/css', body: '' }));
    await page.route('https://telegram.org/js/**', route => route.fulfill({ contentType: 'application/javascript', body: '' }));
    // the campus map's base tiles: blocked, so /map shows its offline plan deterministically; map.spec.ts mocks them
    await page.route('https://tiles.openfreemap.org/**', route => route.abort('blockedbyclient'));
    await run(page);
    if (!page.isClosed()) {
      const violations = await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations ?? []).catch(() => []);
      expect(violations, 'CSP violations').toEqual([]);
    }
    expect(failures, 'Browser errors / unexpected API calls').toEqual([]);
  },
});
export { expect };

export const label = (lang: Lang, kk: string, ru: string) => lang === 'ru' ? ru : kk;
export async function onboard(page: Page, lang: Lang, course = '2') {
  await page.goto('/');
  const dialog = page.getByRole('dialog');
  await expect(dialog).toBeVisible();
  await expect(page.locator('body')).not.toContainText(/Құралай|Куралай/);
  if (lang === 'ru') await dialog.getByRole('tab', { name: 'Русский', exact: true }).click();
  await dialog.locator('#fName').fill('Аружан Тест');
  await dialog.locator('#fInst').selectOption('business');
  await dialog.locator('#fCourse').selectOption(course);
  await expect(dialog.locator('#fGpa')).not.toHaveAttribute('required');
  await dialog.getByRole('button', { name: label(lang, 'Бастау', 'Начать'), exact: true }).click();
  await expect(dialog).not.toBeVisible();
  expect(await deviceState(page)).toMatchObject({ onboarded: true, lang, profile: { name: 'Аружан Тест', gpa: null, phone: '', skills: [] } });
  expect((await deviceState(page)).profile).not.toHaveProperty('demo');
}
export async function deviceState(page: Page) {
  return page.evaluate(() => JSON.parse(localStorage.getItem('studenthub.v1') || '{}'));
}
/** «Мерзімді еске сал» switched on for these opportunities on this device (the calendar and the home strips show only those) */
export async function remindOpps(page: Page, ...ids: string[]) {
  await page.evaluate(list => {
    const s = JSON.parse(localStorage.getItem('studenthub.v1') || '{}');
    s.remind = { ...(s.remind || {}), ...Object.fromEntries(list.map(id => [id, true])) };
    localStorage.setItem('studenthub.v1', JSON.stringify(s));
  }, ids);
  await page.reload();
}
export async function fits(page: Page) {
  const overflow = await page.evaluate(() => ({ width: innerWidth, scroll: document.documentElement.scrollWidth }));
  expect(overflow.scroll).toBeLessThanOrEqual(overflow.width);
}

/** this page's /api/content answers with `over` merged into the fixture (a later route wins over the default one) */
export async function withContent(page: Page, over: Partial<Content>) {
  await page.route('**/api/content', route => route.fulfill({ json: { ...content, ...over } }));
}

/** a student's own timetable (the «Сабақ кестесі» screen's data) on the given weekdays, Monday = 0 */
export const timetable = (days: number[] = [0, 1, 2, 3, 4]) => days.flatMap(wd => [
  { id: `m${wd}`, name: 'Микроэкономика', wd, t: '09:00', end: '09:50', room: '4-214', kind: 'Дәріс' },
  { id: `e${wd}`, name: 'Ағылшын тілі', wd, t: '10:50', end: '11:40', room: '4-305', kind: 'Практика' },
  { id: `s${wd}`, name: 'Статистика', wd, t: '13:00', end: '13:50', room: '4-108', kind: 'Семинар' },
]);
/** store that timetable on the device (after onboarding) and reload */
export async function seedTimetable(page: Page, days?: number[]) {
  await page.evaluate(tt => {
    const s = JSON.parse(localStorage.getItem('studenthub.v1') || '{}');
    s.timetable = tt;
    localStorage.setItem('studenthub.v1', JSON.stringify(s));
  }, timetable(days));
  await page.reload();
}

/** sample-content markers that must not appear anywhere for a real student: «үлгі», a standalone «пример», «demo» */
export const DEMO_TEXT = /үлгі|(?<![а-яё])пример(?![а-яё])|demo/i;

/* ---------- the four tabs, the avatar, «Барлығы» and the category pages (src/lib/nav.ts) ---------- */
/** a tab of the bottom bar, or a category page opened from «Барлығы» («Мүмкіндіктер», «Кампус») */
export type TabId = 'home' | 'learn' | 'ai' | 'all' | 'profile' | 'opportunities' | 'campus-life';
/** tap a tab of the bottom bar; the profile: the header avatar; a category page: «Барлығы» tab -> its «Тізім» link */
export async function openTab(page: Page, tab: TabId, opts: { more?: boolean } = {}) {
  if (tab === 'profile') {
    if (!(await page.locator('#me-btn').isVisible())) await page.locator('nav.tabbar #tab-home').click();
    await page.locator('#me-btn').click();
  } else if (tab === 'opportunities' || tab === 'campus-life') {
    await page.locator('nav.tabbar #tab-all').click();
    await expect(page).toHaveURL(/\/all$/);
    await page.locator(`#all-cat-${tab} .all-cat-open`).click();
  } else {
    await page.locator(`nav.tabbar #tab-${tab}`).click();
  }
  await expect(page).toHaveURL(new RegExp(`/${tab === 'home' ? '' : tab}$`));
  if (opts.more !== false && (tab === 'opportunities' || tab === 'campus-life')) await openMore(page);
}
/** open the sign-in sheet as a signed-out student does on a phone: the header avatar -> «Мен» -> «Кіру» */
export async function openSignIn(page: Page) {
  if (!(await page.locator('#me-btn').isVisible())) await page.locator('nav.tabbar #tab-home').click();
  await page.locator('#me-btn').click();
  await page.locator('#meSignIn').click();
}
/** unfold the hub page's collapsed «Тағы» group. The hub renders on the client once the config is in, so wait for it
    first; `required`: the group must exist (a module is expected inside it), else it is only opened when there is one. */
export async function openMore(page: Page, opts: { required?: boolean } = {}) {
  await expect(page.locator('.hub .hub-sec').first()).toBeVisible();
  const b = page.locator('.hub .nav-more-btn').first();
  if (opts.required) await expect(b).toBeVisible();
  if (await b.count() && (await b.getAttribute('aria-expanded')) === 'false') await b.click();
}

/** a module on the current hub page by its exact full title: a row of a list page, or a tile / shortcut of «Оқу» and
    «Барлығы» (they show a short name and carry the full one in data-name) */
export function hubRow(page: Page, title: string) {
  return page.locator('.hub .row', { has: page.locator('.row-title', { hasText: new RegExp(`^${title.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}$`) }) })
    .or(page.locator(`.hub [data-name=${JSON.stringify(title)}]`));
}
/** open a module through its tab: tab -> hub row */
export async function openFromHub(page: Page, tab: TabId, title: string) {
  await openTab(page, tab);
  await hubRow(page, title).click();
}
