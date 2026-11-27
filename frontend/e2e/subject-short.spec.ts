/* Short subject names in the Platonus gradebook: the generated short name in cards and table rows with the full name as
   title, the full name in the detail sheet, and the student's own name (device only) with reset. Mocked API. */
import type { Page } from '@playwright/test';
import { test, expect, onboard, label } from './fixtures';
import { config } from './content';

const FULL = 'Машинно-ориентированное программирование на Си/С++';
const OTHER = 'Физическая культура';
const user = (lang: string) => ({ id: 903, telegramId: null, email: null, emailVerified: false, platonusLinked: true, username: null, name: null, lang, role: 'student',
  university: 'Сейфуллин университеті', faculty: null, course: null, city: null, consentAt: '2026-10-01T00:00:00Z', isAdult: true, createdAt: '2026-10-01T00:00:00Z', scopes: [], blocked: false });
const subj = (name: string) => ({ name, groups: [{ code: 'MOP 1-L', teacher: 'Т.', weeks: { '1': '90' }, tk1: '', tk2: '' }], tk1: '', rk1: '88', r1: '88', tk2: '', rk2: '', r2: '', admission: '', finalControl: '', finalPercent: '', finalLetter: '', coursework: '', practice: '', research: '', columns: {} });
const DATA = { status: 'active', manualEvery: 600, sync: { dailyAt: '2026-11-23T05:00:00Z', semesterAt: null, semesterKey: '2026-1', status: 'ok', error: null, running: false },
  data: {
    gradebook: { fetchedAt: '2026-11-23T05:00:00Z', data: { year: 2026, term: 1, subjects: [subj(FULL), subj(OTHER)] } },
    names: { fetchedAt: '2026-11-23T05:00:00Z', data: {
      byName: { [FULL.toLowerCase()]: 'MOP 1', [OTHER.toLowerCase()]: 'PHY 2' },
      byCode: { 'MOP 1': { ru: FULL, kk: 'Си/С++ тілінде машиналық бағдарламалау', codeRu: 'MOP 1', shortRu: 'Си/С++', shortKk: 'Си/С++' }, 'PHY 2': { ru: OTHER, kk: 'Дене шынықтыру', codeRu: 'PHY 2' } },
    } },
  } };

async function mock(page: Page, lang: string) {
  await page.route('**/api/config', r => r.fulfill({ json: { ...config, platonusLogin: true, platonusConnect: true, platonusUniversities: [{ id: 'kazatu', name: 'KATU', names: { kk: 'ҚАТУ', ru: 'КАТУ' } }] } }));
  await page.route('**/api/me', r => r.fulfill({ json: { user: user(lang), needsConsent: false, inboxUnread: 0 } }));
  await page.route('**/api/me/platonus', r => r.fulfill({ json: { connected: true, status: 'active', university: 'kazatu', loginMask: '2***5', connectedAt: null, lastCheckedAt: null } }));
  await page.route('**/api/me/platonus/data', r => r.fulfill({ json: DATA }));
  await page.route('**/api/me/platonus/certificates', r => r.fulfill({ json: { items: [], perDay: 3, usedToday: 0, institute: 'business', serviceId: 73, cached: false } }));
  await page.route('**/api/me/notifications**', r => r.fulfill({ json: { items: [], unread: 0 } }));
}
const fullName = (lang: string) => (lang === 'kk' ? 'Си/С++ тілінде машиналық бағдарламалау' : FULL);

test('card: the short name is shown, the full one is the title; a subject without a short name shows in full', async ({ page, lang }) => {
  await mock(page, lang);
  await onboard(page, lang);
  await page.goto('/grades');
  const card = page.locator(`.gb-card[data-subject="${FULL}"]`);
  const name = card.locator('.gb-name').first();
  await expect(name).toContainText('Си/С++');
  await expect(name).not.toContainText('Машинно');
  await expect(name).toHaveAttribute('title', fullName(lang));
  await expect(page.locator(`.gb-card[data-subject="${OTHER}"] .gb-name`).first()).toContainText(label(lang, 'Дене шынықтыру', OTHER));
});

test('laptop table rows show the short name too', async ({ page, lang }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await mock(page, lang);
  await onboard(page, lang);
  await page.goto('/grades');
  const row = page.locator(`#gbTable tr[data-subject="${FULL}"] .gb-name`);
  await expect(row).toContainText('Си/С++');
  await expect(row).toHaveAttribute('title', fullName(lang));
});

test('detail sheet: full name, «Атауын өзгерту» sets an own name (device only), it survives a reload and resets', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await mock(page, lang);
  await onboard(page, lang);
  await page.goto('/grades');
  await page.locator(`.gb-card[data-subject="${FULL}"] .gb-head`).click();
  const sheet = page.getByRole('dialog');
  await expect(sheet.getByRole('heading').first()).toContainText(label(lang, 'Си/С++ тілінде машиналық', 'Машинно-ориентированное'));
  await expect(sheet.locator('#subjRename [data-shown]')).toHaveText('Си/С++');
  await sheet.locator('#subjRenameBtn').click();
  await expect(sheet.locator('#subjRenameIn')).toHaveValue('Си/С++');
  await sheet.locator('#subjRenameIn').fill('Си плюс');
  await sheet.getByRole('button', { name: t('Сақтау', 'Сохранить'), exact: true }).click();
  await expect(sheet.locator('#subjRename [data-shown]')).toHaveText('Си плюс');
  await page.keyboard.press('Escape');
  await expect(page.locator(`.gb-card[data-subject="${FULL}"] .gb-name`).first()).toContainText('Си плюс');
  await expect(page.locator(`.gb-card[data-subject="${OTHER}"] .gb-name`).first()).not.toContainText('Си плюс');
  // device-only: it is in localStorage and survives a reload
  expect(await page.evaluate(() => window.localStorage.getItem('studenthub.subjectShort'))).toContain('Си плюс');
  await page.reload();
  await expect(page.locator(`.gb-card[data-subject="${FULL}"] .gb-name`).first()).toContainText('Си плюс');
  // reset brings the generated short name back
  await page.locator(`.gb-card[data-subject="${FULL}"] .gb-head`).click();
  await page.locator('#subjRenameBtn').click();
  await page.locator('#subjRenameReset').click();
  await expect(page.locator('#subjRename [data-shown]')).toHaveText('Си/С++');
  await page.keyboard.press('Escape');
  await expect(page.locator(`.gb-card[data-subject="${FULL}"] .gb-name`).first()).toContainText('Си/С++');
});
