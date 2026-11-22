/* The public landing /welcome: it renders, nothing overflows a phone, the first visit on «/» is sent there, the CTA
   remembers the choice, reduced motion shows the static frames. */
import { test, expect, label } from './fixtures';

const FLAG = 'studenthub.landing';
const flag = (page: import('@playwright/test').Page) => page.evaluate(k => window.localStorage.getItem(k), FLAG);

/** the device language is Kazakh until chosen; the Russian project picks it on the landing itself */
const pick = async (page: import('@playwright/test').Page, lang: string) => { if (lang === 'ru') await page.getByRole('button', { name: 'Русский', exact: true }).click(); };

/** the fixtures mark the landing as seen so the app specs start in the app; a first visit clears that once per tab */
async function firstVisit(page: import('@playwright/test').Page) {
  await page.addInitScript(k => {
    try {
      if (!window.sessionStorage.getItem('e2e.first')) { window.sessionStorage.setItem('e2e.first', '1'); window.localStorage.removeItem(k); }
    } catch { /* ignore */ }
  }, FLAG);
}

test('the landing renders with the honest copy and no horizontal scroll', async ({ page, lang }) => {
  await page.goto('/welcome');
  await pick(page, lang);
  const h1 = page.getByRole('heading', { level: 1 });
  await expect(h1).toContainText(label(lang, 'бір қосымшада', 'в одном приложении'));
  await expect(page.getByText(label(lang, 'Студенттер жасаған · Ресми емес · Тегін', 'Сделано студентами · Неофициально · Бесплатно'))).toBeVisible();
  for (const id of ['inside', 'lp-nums-h', 'lp-who-h', 'lp-faq-h', 'lp-final-h']) await expect(page.locator(`#${id}`)).toBeAttached();
  await expect(page.locator('details.lp-q')).toHaveCount(6);
  // the real numbers are in the page (the count-up ends on them)
  await page.locator('.lp-nums').scrollIntoViewIfNeeded();
  await expect(page.locator('[data-count]').first()).toHaveText('219');
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
  expect(overflow).toBeLessThanOrEqual(0);
  // the app chrome (tab bar, onboarding) is not on the landing
  await expect(page.getByRole('dialog')).toHaveCount(0);
});

test('the language switch works on the landing', async ({ page }) => {
  await page.goto('/welcome');
  await page.getByRole('button', { name: 'English', exact: true }).click();
  await expect(page.getByText('Made by students · Unofficial · Free')).toBeVisible();
  await expect(page.locator('html')).toHaveAttribute('lang', 'en');
});

test('a first visit on / goes to the landing, «Бастау» remembers it', async ({ page, lang }) => {
  await firstVisit(page);
  await page.goto('/');
  await expect(page).toHaveURL(/\/welcome$/);
  await pick(page, lang);
  await page.getByRole('button', { name: label(lang, 'Бастау', 'Начать'), exact: true }).first().click();
  await expect(page).toHaveURL(/\/$/);
  expect(await flag(page)).toBe('1');
  // the app (onboarding) is what opens now, and a reload stays there
  await expect(page.getByRole('dialog')).toBeVisible();
  await page.reload();
  await expect(page).toHaveURL(/\/$/);
});

test('a deep link and a link with a query are not redirected, even on a first visit', async ({ page }) => {
  await firstVisit(page);
  await page.goto('/jobs');
  await expect(page).toHaveURL(/\/jobs$/);
  await page.goto('/?ref=x');
  // the app itself tidies ?ref= out of the address; what matters is that it opened and did not go to the landing
  await expect(page.getByRole('dialog')).toBeVisible();
  await expect(page).not.toHaveURL(/welcome/);
});

test('a signed-in user who opens /welcome on purpose stays there', async ({ page }) => {
  await page.route('**/api/me', route => route.fulfill({ json: {
    user: { id: 1, telegramId: null, email: 'a@example.org', emailVerified: true, username: null, name: 'Test', lang: 'kk', university: null, faculty: null, course: null, city: null, role: 'student', consentAt: '2026-01-01T00:00:00Z', isAdult: true, createdAt: '2026-01-01T00:00:00Z' },
    needsConsent: false,
  } }));
  await page.goto('/welcome');
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
  await page.waitForTimeout(1500);
  await expect(page).toHaveURL(/\/welcome$/);
});

test('reduced motion: four still frames with the captions, no pinned film', async ({ page, lang }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.goto('/welcome');
  await pick(page, lang);
  const frames = page.locator('.lp-film-static li');
  await expect(frames).toHaveCount(4);
  await expect(frames.first()).toBeVisible();
  await expect(frames.first()).toContainText(label(lang, 'Кестең әрқашан қолыңда', 'Расписание всегда под рукой'));
  await expect(page.locator('.lp-film-stage')).toBeHidden();
});

test('the footer links to the privacy policy', async ({ page, lang }) => {
  await page.goto('/welcome');
  await pick(page, lang);
  await expect(page.getByRole('link', { name: label(lang, 'Құпиялылық саясаты', 'Политика конфиденциальности') })).toHaveAttribute('href', '/privacy');
});
