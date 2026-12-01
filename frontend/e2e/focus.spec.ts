/* «Фокус» (FEATURE_FOCUS) and «Оқу белсенділігі» (FEATURE_STUDYLOG): the timer is an absolute end instant (survives a
   reload, a late look), 90 % rule, minutes into the device log, nothing leaves the device, switches off cleanly.
   Mocked API: an unmocked call fails the test through the shared fixture. Runs on CI only. */
import type { Page } from '@playwright/test';
import { test, expect, onboard, label, seedTimetable, fits } from './fixtures';
import { config } from './content';

const FOCUS_KEY = 'studenthub.focus.v1';
const LOG_KEY = 'studenthub.studylog.v1';
const MIN = 60_000;
const almaty = (ms: number) => new Date(ms + 5 * 3600_000).toISOString().slice(0, 10);

async function flags(page: Page, features: Record<string, boolean>) {
  await page.route('**/api/config', route => route.fulfill({ json: { ...config, features: { ...config.features, ...features } } }));
}
/** a session of `work` minutes that started `agoMin` minutes ago, written the way the app writes it */
async function seedSession(page: Page, agoMin: number, work = 25, rest = 5, subject = '') {
  const startedAt = Date.now() - agoMin * MIN;
  await page.evaluate(([k, v]) => localStorage.setItem(k, JSON.stringify(v)), [FOCUS_KEY, { phase: 'running', work, rest, subject, startedAt, endsAt: startedAt + work * MIN, credited: 0 }] as const);
  return startedAt;
}
const seconds = (text: string | null) => { const m = /^(\d+):(\d\d)$/.exec((text ?? '').trim()); return m ? Number(m[1]) * 60 + Number(m[2]) : NaN; };
const logOf = (page: Page) => page.evaluate(k => JSON.parse(localStorage.getItem(k) || '{}'), LOG_KEY);

test('focus: a session started 10 minutes ago shows the time from its end instant, also after a reload', async ({ page, lang }) => {
  await flags(page, { focus: true });
  await onboard(page, lang);
  await page.goto('/focus');
  await expect(page.locator('#focusClock')).toHaveText('25:00');
  await seedSession(page, 10);
  await page.reload();
  const clock = page.locator('#focusClock');
  await expect(clock).toHaveAttribute('data-phase', 'running');
  const first = seconds(await clock.textContent());
  expect(first).toBeLessThanOrEqual(15 * 60);
  expect(first).toBeGreaterThan(14 * 60 + 30);
  // «the page was closed and opened later»: only storage remains, the time still comes from endsAt
  await page.goto('/');
  await page.waitForTimeout(1500);
  await page.goto('/focus');
  const second = seconds(await clock.textContent());
  expect(second).toBeLessThan(first);
  expect(first - second).toBeLessThan(15);
  await expect(page).toHaveTitle(/^\d\d:\d\d · /);
  await fits(page);
});

test('focus: a finished session is caught up on return: rest started, 25 minutes in today\'s log once', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await flags(page, { focus: true });
  await onboard(page, lang);
  await page.goto('/focus');
  const startedAt = await seedSession(page, 26);
  await page.reload();
  await expect(page.locator('#focusClock')).toHaveAttribute('data-phase', 'break');
  await expect(page.locator('#focusPhase')).toContainText(t('Үзіліс', 'Перерыв'));
  const day = almaty(startedAt + 25 * MIN);
  await expect.poll(async () => (await logOf(page))[day]?.focusMin).toBe(25);
  await page.reload();
  await page.reload();
  expect((await logOf(page))[day].focusMin).toBe(25);
  await expect(page.locator('#focusTotals')).toContainText(label(lang, '25 мин', '25 мин'));
});

test('focus: stopping early is not counted and says so; the screen never talks to the server', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const writes: string[] = [];
  // anything that is not a read, apart from the app's own usage counters (shared by every screen)
  page.on('request', r => {
    const path = new URL(r.url()).pathname;
    if (path.startsWith('/api/') && r.method() !== 'GET' && !/^\/api\/(events|analytics|client-errors)/.test(path)) writes.push(`${r.method()} ${path}`);
  });
  await flags(page, { focus: true });
  await onboard(page, lang);
  await page.goto('/focus');
  await page.getByRole('button', { name: t('Бастау', 'Начать') }).click();
  await expect(page.locator('#focusClock')).toHaveAttribute('data-phase', 'running');
  await expect(page.locator('#focusRule')).toContainText(t('сессия есептелмейді', 'сессия не засчитается'));
  await page.locator('#focusStop').click();
  await expect(page.locator('#focusNote')).toContainText(t('есептелмеді', 'не засчитана'));
  expect(await logOf(page)).toEqual({});
  await expect(page.locator('#focusClock')).toHaveAttribute('data-phase', 'idle');
  expect(writes).toEqual([]);
});

test('focus: 90 % passed counts the minutes of the stop', async ({ page, lang }) => {
  await flags(page, { focus: true });
  await onboard(page, lang);
  await page.goto('/focus');
  const startedAt = await seedSession(page, 23);
  await page.reload();
  await expect(page.locator('#focusRule')).toContainText(label(lang, 'өткен минуттар есептеледі', 'пройденные минуты засчитаются'));
  await page.locator('#focusStop').click();
  const day = almaty(Date.now());
  expect((await logOf(page))[day]?.focusMin).toBe(23);
  expect(startedAt).toBeGreaterThan(0);
});

test('focus: a broken stored state opens as idle, an own length is kept', async ({ page, lang }) => {
  await flags(page, { focus: true });
  await onboard(page, lang);
  await page.evaluate(([a, b]) => { localStorage.setItem(a, '{broken'); localStorage.setItem(b, '[1'); }, [FOCUS_KEY, LOG_KEY]);
  await page.goto('/focus');
  await expect(page.locator('#focusClock')).toHaveText('25:00');
  await page.getByRole('button', { name: label(lang, 'Өз уақытым', 'Своё время') }).click();
  await page.locator('#focusOwn').fill('40');
  await expect(page.locator('#focusClock')).toHaveText('40:00');
  await page.reload();
  await expect(page.locator('#focusClock')).toHaveText('40:00');
});

test('focus: the switch is off: /focus is not found and the subject page has no button; on: the button opens it with the subject', async ({ page, lang }) => {
  await onboard(page, lang);
  await seedTimetable(page);
  await page.goto('/focus');
  await expect(page.locator('#focusScreen')).toHaveCount(0);
  await expect(page.getByText(label(lang, 'Мұндай бет жоқ.', 'Такой страницы нет.'))).toBeVisible();
  await page.goto('/subjects');
  await page.getByText('Микроэкономика').first().click();
  await expect(page.locator('#subjTitle')).toBeVisible();
  await expect(page.locator('#subjFocus')).toHaveCount(0);

  await page.unroute('**/api/config');
  await flags(page, { focus: true });
  await page.reload();
  await page.locator('#subjFocus').click();
  await expect(page).toHaveURL(/\/focus\?id=/);
  await expect(page.locator('#focusSubject option:checked')).toHaveText('Микроэкономика');
});
