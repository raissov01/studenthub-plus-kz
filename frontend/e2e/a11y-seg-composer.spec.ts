import { test, expect, onboard, label } from './fixtures';
import { signedIn, none } from './admin-helpers';

/* Night 2 / U5: segmented tabs (role=tab, aria-selected, roving tabindex, arrows/Home/End), the AI composer's name,
   a single owner of Ctrl/⌘K on the console, the 404 screen. */

test('Seg: a tablist with one tab stop, aria-selected, ←/→/Home/End', async ({ page, lang }) => {
  await onboard(page, lang);
  await page.goto('/map');
  const list = page.getByRole('tablist').first();
  const tabs = list.getByRole('tab');
  await expect(tabs).toHaveCount(2);
  await expect(list.getByRole('tab', { selected: true })).toHaveCount(1);
  await expect(tabs.first()).toHaveAttribute('tabindex', '0');
  await expect(tabs.nth(1)).toHaveAttribute('tabindex', '-1');
  await tabs.first().focus();
  await page.keyboard.press('ArrowRight');
  await expect(tabs.nth(1)).toBeFocused();
  await expect(tabs.nth(1)).toHaveAttribute('aria-selected', 'true');
  await page.keyboard.press('Home');
  await expect(tabs.first()).toBeFocused();
  await expect(tabs.first()).toHaveAttribute('aria-selected', 'true');
  await page.keyboard.press('End');
  await expect(tabs.nth(1)).toBeFocused();
  // a tab is at least a 24px target
  for (const b of await tabs.all()) expect((await b.boundingBox())!.height).toBeGreaterThanOrEqual(24);
});

test('AI composer: the field has an accessible name that stays while typing', async ({ page, lang }) => {
  await onboard(page, lang);
  await page.goto('/ai');
  const box = page.locator('#chatIn');
  await expect(box).toHaveAccessibleName(label(lang, 'Сұрақ', 'Вопрос'));
  await box.fill('test');
  await expect(box).toHaveAccessibleName(label(lang, 'Сұрақ', 'Вопрос'));
});

test('404: a named heading and the way home', async ({ page, lang }) => {
  await onboard(page, lang);
  await page.goto('/event/abc');
  await expect(page.getByRole('heading', { level: 1, name: label(lang, 'Мұндай бет жоқ.', 'Такой страницы нет.') })).toBeVisible();
  await expect(page.getByRole('button', { name: label(lang, 'Басты бетке', 'На главную') })).toBeVisible();
});

test.describe('console Ctrl/⌘K', () => {
  test.use({ viewport: { width: 1280, height: 800 } });
  test('one owner: a single palette opens and toggles', async ({ page, lang }) => {
    await signedIn(page, lang, 'admin', []);
    await page.route('**/api/console/me', route => route.fulfill({ json: { ...none, admin: true } }));
    await onboard(page, lang);
    await page.goto('/admin');
    await page.keyboard.press('Control+k');
    const dialog = page.getByRole('dialog', { name: label(lang, 'Бөлімге өту', 'Перейти к разделу') });
    await expect(dialog).toBeVisible();
    await expect(page.getByRole('dialog')).toHaveCount(1);
    await page.keyboard.press('Control+k');
    await expect(page.getByRole('dialog')).toHaveCount(0);
  });
});

test('unknown path: a real 404 status, no onboarding sheet over it, <main> is not a live region', async ({ page, lang }) => {
  const res = await page.goto('/no-such-page-xyz');
  expect(res?.status()).toBe(404);
  await expect(page.getByRole('heading', { level: 1, name: label(lang, 'Мұндай бет жоқ.', 'Такой страницы нет.') })).toBeVisible();
  await page.waitForTimeout(3000);
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(page.locator('main#main')).not.toHaveAttribute('aria-live', /.*/);
});
