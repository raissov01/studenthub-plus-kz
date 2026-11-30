import type { Page } from '@playwright/test';
import { config } from './content';
import { expect, label, test, type E2ELang } from './fixtures';

test.use({ serviceWorkers: 'block' });

const quizTitle = 'Configuration recovery quiz';
const quizLink = '/quiz/71?from=1#practice=1';
const withQuiz = (quiz: boolean) => ({ ...config, features: { ...config.features, quiz } });
const quizHeading = (page: Page) => page.getByRole('heading', { name: quizTitle, exact: true });
const retryButton = (page: Page, lang: E2ELang) => page.getByRole('button', {
  name: label(lang, 'Қайта көру', 'Попробовать снова'), exact: true,
});
const missingMessage = (page: Page, lang: E2ELang) => page.getByText(
  label(lang, 'Мұндай бет жоқ.', 'Такой страницы нет.'), { exact: true },
);

async function seedDevice(page: Page, lang: E2ELang, saved?: ReturnType<typeof withQuiz>) {
  await page.addInitScript(({ locale, cache }) => {
    localStorage.setItem('studenthub.v1', JSON.stringify({ lang: locale, onboarded: true }));
    if (cache) localStorage.setItem('studenthub.config', JSON.stringify(cache));
  }, { locale: lang, cache: saved });
}

async function quizFixture(page: Page, lang: E2ELang, saved?: ReturnType<typeof withQuiz>) {
  await seedDevice(page, lang, saved);
  let reads = 0;
  await page.route('**/api/quiz/quizzes/71/play**', route => {
    reads++;
    return route.fulfill({ json: {
      quiz: { id: 71, title: quizTitle, questionCount: 1, timePerQuestion: 30, visibility: 'public' },
      questions: [],
    } });
  });
  return () => reads;
}

test('retry restores feature navigation when only config fails on Learn', async ({ page, lang }) => {
  await seedDevice(page, lang);
  let configReads = 0;
  await page.route('**/api/config', route => ++configReads === 1
    ? route.fulfill({ status: 503, json: {} })
    : route.fulfill({ json: withQuiz(true) }));

  await page.goto('/learn');
  const tool = page.locator('#learnTools [data-mod="quiz"]');
  const retry = retryButton(page, lang);
  await expect(retry).toBeVisible();
  await expect(tool).toHaveCount(0);

  await retry.click();
  await expect(tool).toBeVisible();
  await expect(retry).toHaveCount(0);
  await expect(page).toHaveURL(/\/learn$/);
  expect(configReads).toBe(2);
});

test('a failed first config read can be retried at the original quiz link', async ({ page, lang }) => {
  const quizReads = await quizFixture(page, lang);
  let configReads = 0;
  await page.route('**/api/config', route => ++configReads === 1
    ? route.fulfill({ status: 503, json: {} })
    : route.fulfill({ json: withQuiz(true) }));

  expect((await page.goto(quizLink))?.status()).toBe(200);
  await expect(page).toHaveURL(quizLink);
  const originalUrl = page.url();
  const timeOrigin = await page.evaluate(() => performance.timeOrigin);
  const retry = retryButton(page, lang);
  await expect(retry).toBeVisible();
  const status = label(lang, 'Қызметтер тізімі жүктелмеді', 'Не удалось загрузить список сервисов');
  await expect(page.getByRole('status').filter({ hasText: status })).toBeVisible();
  await expect(missingMessage(page, lang)).toHaveCount(0);
  expect(quizReads()).toBe(0);

  await retry.press('Enter');
  await expect(quizHeading(page)).toBeVisible();
  expect(configReads).toBe(2);
  expect(page.url()).toBe(originalUrl);
  expect(await page.evaluate(() => performance.timeOrigin)).toBe(timeOrigin);
});

test('an explicitly disabled quiz uses the missing-page state', async ({ page, lang }) => {
  const quizReads = await quizFixture(page, lang);
  await page.route('**/api/config', route => route.fulfill({ json: withQuiz(false) }));

  await page.goto(quizLink);
  await expect(missingMessage(page, lang)).toBeVisible();
  await expect(retryButton(page, lang)).toHaveCount(0);
  expect(quizReads()).toBe(0);
});

test('a failed config refresh preserves a saved enabled feature', async ({ page, lang }) => {
  const saved = withQuiz(true);
  await quizFixture(page, lang, saved);
  await page.route('**/api/config', route => route.fulfill({ status: 503, json: {} }));

  await page.goto(quizLink);
  await expect(quizHeading(page)).toBeVisible();
  await expect(missingMessage(page, lang)).toHaveCount(0);
  await expect(retryButton(page, lang)).toHaveCount(0);
  expect(await page.evaluate(() => JSON.parse(localStorage.getItem('studenthub.config')!))).toEqual(saved);
});

test('reconnecting replaces a provisional cached switch in the same tab', async ({ page, context, lang }) => {
  await quizFixture(page, lang, withQuiz(false));
  let configReads = 0;
  await page.route('**/api/config', route => ++configReads === 1
    ? route.fulfill({ status: 503, json: {} })
    : route.fulfill({ json: withQuiz(true) }));

  await page.goto(quizLink);
  await expect(page).toHaveURL(quizLink);
  const originalUrl = page.url();
  const timeOrigin = await page.evaluate(() => performance.timeOrigin);
  await expect(retryButton(page, lang)).toBeVisible();
  await expect(missingMessage(page, lang)).toHaveCount(0);

  await context.setOffline(true);
  await expect.poll(() => page.evaluate(() => navigator.onLine)).toBe(false);
  await context.setOffline(false);
  await expect(quizHeading(page)).toBeVisible();
  expect(configReads).toBe(2);
  expect(page.url()).toBe(originalUrl);
  expect(await page.evaluate(() => performance.timeOrigin)).toBe(timeOrigin);
  expect(await page.evaluate(() => JSON.parse(localStorage.getItem('studenthub.config')!))).toEqual(withQuiz(true));
});
