/* A Platonus-linked student is not asked for the faculty, course and name SIVA already has: the account fills the
   device profile and the first-run sheet stays closed. Everyone else gets the sheet as before. Mocked API. */
import type { Page } from '@playwright/test';
import { test, expect, deviceState, label } from './fixtures';
import { config } from './content';
import type { Lang } from '../src/lib/types';

const user = (lang: Lang, linked: boolean) => ({
  id: 617, name: linked ? 'Дана Ерлан' : null, role: 'student', lang, consentAt: '2026-01-01', isAdult: true, university: 'Сейфуллин университеті',
  faculty: linked ? 'business' : null, course: linked ? 2 : null, speciality: linked ? 'B057' : null, platonusLinked: linked,
});

async function mock(page: Page, lang: Lang, linked: boolean) {
  // the device language (the Russian project): what onboarding's language tab used to set
  await page.addInitScript(l => { try { if (!sessionStorage.getItem('langSeed')) { sessionStorage.setItem('langSeed', '1'); localStorage.setItem('studenthub.v1', JSON.stringify({ v: 1, lang: l })); } } catch { /* ignore */ } }, lang);
  await page.route('**/api/config', route => route.fulfill({ json: { ...config, platonusConnect: true } }));
  await page.route('**/api/me', route => route.fulfill({ json: { user: user(lang, linked), needsConsent: false, inboxUnread: 0 } }));
  await page.route('**/api/me/notifications**', route => route.fulfill({ json: { items: [], unread: 0 } }));
  await page.route('**/api/me/platonus/data', route => route.fulfill({ json: { status: linked ? 'active' : 'none', manualEvery: 600, sync: { dailyAt: null, semesterAt: null, semesterKey: null, status: 'ok', error: null, running: false }, data: {} } }));
  await page.route('**/api/me/platonus', route => route.fulfill({ json: { connected: linked, status: linked ? 'active' : 'none' } }));
}

test('Platonus-linked account: no onboarding sheet, the profile has name, course and institute', async ({ page, lang }) => {
  await mock(page, lang, true);
  await page.goto('/');
  await expect(page.locator('#main')).toBeVisible();
  await expect.poll(async () => (await deviceState(page)).onboarded).toBe(true);
  await page.waitForTimeout(800);
  await expect(page.getByRole('dialog')).toHaveCount(0);
  const s = await deviceState(page);
  expect(s.profile).toMatchObject({ name: 'Дана Ерлан', course: 2, institute: 'business', programme: 'B057' });
  await page.goto('/profile');
  await expect(page.locator('.me-name')).toHaveText('Дана Ерлан');
  await expect(page.locator('.me')).toContainText(label(lang, '2-курс', '2 курс'));
  await expect(page.locator('.me')).toContainText(/B057/);
});

test('Platonus-linked account keeps what the student typed', async ({ page, lang }) => {
  await mock(page, lang, true);
  await page.addInitScript(() => {
    if (!sessionStorage.getItem('seeded')) {
      sessionStorage.setItem('seeded', '1');
      localStorage.setItem('studenthub.v1', JSON.stringify({ v: 1, lang: 'kk', onboarded: true, profile: { name: 'Өз атым', spec: 'agro', institute: 'agro', course: 4, gpa: null, credits: 0, en: '', city: '', skills: [], exp: '', about: '', phone: '', email: '' } }));
    }
  });
  await page.goto('/');
  await expect(page.locator('#main')).toBeVisible();
  await page.waitForTimeout(500);
  expect((await deviceState(page)).profile).toMatchObject({ name: 'Өз атым', course: 4, institute: 'agro' });
});

test('an account without Platonus still gets the onboarding sheet', async ({ page, lang }) => {
  await mock(page, lang, false);
  await page.goto('/');
  const dialog = page.getByRole('dialog');
  await expect(dialog).toBeVisible();
  await expect(dialog.locator('#fInst')).toBeVisible();
  await expect(dialog.locator('#fCourse')).toBeVisible();
});
