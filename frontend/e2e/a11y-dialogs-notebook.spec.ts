/* Night 2 / U6: the «Сұрау» dialog of «Менің кітаптарым» traps Tab, closes on Escape and returns focus to its button;
   a failed refresh of the upload list keeps the list (and says so) instead of showing an empty one. Mocked API, 390 px. */
import { test, expect, onboard, label } from './fixtures';
import { config } from './content';

const state = { book: 'u5', kind: 'upload', title: 'My lecture', status: 'ready', pages: 3, donePages: 3, chunks: 4, bytes: 100, createdAt: '2026-11-27T10:00:00Z' };

async function setup(page: import('@playwright/test').Page, lang: 'kk' | 'ru', items: Record<string, unknown>[], onGet?: () => number) {
  await page.route('**/api/config', route => route.fulfill({ json: { ...config, features: { ...config.features, reader: true, notebook: true } } }));
  await page.route('**/api/me', route => route.fulfill({ json: { user: { id: 717, name: 'Аружан Тест', role: 'student', lang, consentAt: '2026-01-01', isAdult: true, university: 'Сейфуллин университеті' }, needsConsent: false, inboxUnread: 0 } }));
  await page.route('**/api/applications/my', route => route.fulfill({ json: { applications: [] } }));
  await page.route('**/api/reader/books', route => route.fulfill({ json: { items: [] } }));
  await page.route('**/api/notebook/uploads', route => {
    const status = onGet?.() ?? 200;
    return status === 200 ? route.fulfill({ json: { items, max: 10, maxMB: 20, maxPages: 300 } }) : route.fulfill({ status, json: { error: { code: 'server' } } });
  });
  await onboard(page, lang);
  await page.goto('/tools?t=books');
  await expect(page.locator('#nbUploads')).toBeVisible();
}

test.beforeEach(async ({}, info) => { test.skip(info.project.name.endsWith('-360'), 'checked at 390 px'); });

test('Ask dialog: Tab wraps inside, Escape closes, focus returns to «Сұрау»', async ({ page, lang }) => {
  await setup(page, lang, [state]);
  const opener = page.locator('.nb-up-row[data-book="u5"]').getByRole('button', { name: label(lang, 'Сұрау', 'Спросить') });
  await opener.click();
  const dialog = page.getByRole('dialog');
  await expect(dialog).toBeVisible();
  await expect(dialog).toHaveAccessibleName(/My lecture/);
  // Tab through every control: focus never leaves the dialog
  for (let i = 0; i < 25; i++) {
    await page.keyboard.press('Tab');
    expect(await page.evaluate(() => !!document.activeElement?.closest('[role="dialog"]'))).toBe(true);
  }
  for (let i = 0; i < 25; i++) {
    await page.keyboard.press('Shift+Tab');
    expect(await page.evaluate(() => !!document.activeElement?.closest('[role="dialog"]'))).toBe(true);
  }
  // Escape, even from the question field
  await page.locator('#nbQ').focus();
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await expect(opener).toBeFocused();
});

test('upload list: a failed refresh keeps the list and says when it was last updated', async ({ page, lang }) => {
  let calls = 0;
  await setup(page, lang, [{ ...state, status: 'indexing', donePages: 1 }], () => (++calls === 1 ? 200 : 500));
  const row = page.locator('.nb-up-row[data-book="u5"]');
  await expect(row).toContainText('My lecture');
  // the background refresh (3 s) fails with 500: the row stays, a status line appears
  await expect(page.getByRole('status').filter({ hasText: label(lang, 'Тізімді жаңарту мүмкін болмады', 'Не удалось обновить список') })).toBeVisible({ timeout: 10_000 });
  await expect(row).toContainText('My lecture');
});
