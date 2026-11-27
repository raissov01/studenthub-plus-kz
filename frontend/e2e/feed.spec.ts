/* «Сен үшін / Для тебя» (FEATURE_FEED, lib/feed.ts): the hub preview, /foryou with its chips in ?f=, kk and ru, mocked API. */
import type { Page } from '@playwright/test';
import { test, expect, onboard, fits, label, openTab, withContent } from './fixtures';
import { config, contestOpp, event } from './content';

async function feedOn(page: Page, on = true) {
  await page.route('**/api/config', route => route.fulfill({ json: { ...config, features: { ...config.features, feed: on } } }));
  await withContent(page, { events: [event] });
}

test('hub preview -> /foryou -> «Академиялық» chip in the URL -> open a card -> back keeps the chip', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await feedOn(page);
  await onboard(page, lang);
  await openTab(page, 'opportunities', { more: false });

  // the top of the feed above the module list, with a link to everything
  const preview = page.locator('#hubFeed');
  await expect(preview).toBeVisible();
  await expect(preview.getByRole('heading')).toContainText(t('Саған сай', 'Подобрано для тебя'));
  expect(await preview.locator('.row').count()).toBeGreaterThan(0);
  expect(await preview.locator('.row').count()).toBeLessThanOrEqual(5);
  // the academic item (a contest) leads the preview
  await expect(preview.locator('.row').first()).toContainText(t('Ғылыми жобалар байқауы', 'Конкурс научных проектов'));
  await fits(page);
  await preview.getByRole('button', { name: t('Барлығын көру', 'Смотреть все') }).click();
  await expect(page).toHaveURL(/\/foryou$/);
  await expect(page.locator('#title')).toHaveText(t('Саған сай', 'Подобрано для тебя'));
  await expect(page.locator('#feedList .card').first()).toBeVisible();
  // no profile data worth ranking yet: the hint row sends to the profile
  await expect(page.locator('#feedHint')).toBeVisible();
  await fits(page);

  const academic = page.locator('#feed').getByRole('button', { name: t('Академиялық', 'Учёба'), exact: true });
  await expect(page.locator('#feed').getByRole('button', { name: t('Барлығы', 'Все'), exact: true })).toHaveAttribute('aria-pressed', 'true');
  await academic.click();
  await expect(page).toHaveURL(/\/foryou\?f=academic$/);
  await expect(academic).toHaveAttribute('aria-pressed', 'true');
  const cards = page.locator('#feedList .card');
  await expect(cards).toHaveCount(1);
  await expect(cards.first()).toContainText(t('Ғылыми жобалар байқауы', 'Конкурс научных проектов'));

  await cards.first().click();
  await expect(page).toHaveURL(new RegExp(`/opportunity/${contestOpp.id}$`));
  await page.goBack();
  await expect(page).toHaveURL(/\/foryou\?f=academic$/);
  await expect(page.locator('#feed').getByRole('button', { name: t('Академиялық', 'Учёба'), exact: true })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('#feedList .card')).toHaveCount(1);

  // a reload keeps the chip too
  await page.reload();
  await expect(page.locator('#feed').getByRole('button', { name: t('Академиялық', 'Учёба'), exact: true })).toHaveAttribute('aria-pressed', 'true');
  await fits(page);
});

test('an empty chip offers the way back to everything; «events» holds the upcoming event', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await feedOn(page);
  await onboard(page, lang);
  await page.goto('/foryou?f=events');
  await expect(page.locator('#feedList .card')).toHaveCount(1);
  await expect(page.locator('#feedList .card').first()).toContainText(t('Мансап күні', 'День карьеры'));
  // jobs: the fixture has some, so make the chip empty with a content without vacancies
  await page.route('**/api/content', route => route.fulfill({ json: { jobs: [], opportunities: [], discounts: [], events: [], places: [], source: 'e2e', updated_at: '2026-01-02' } }));
  await page.goto('/foryou?f=jobs');
  await expect(page.locator('#feedList')).toHaveCount(0);
  await page.getByRole('button', { name: t('Барлығына қайту', 'Вернуться ко всем'), exact: true }).click();
  await expect(page).toHaveURL(/\/foryou$/);
  await expect(page.locator('#feed').getByRole('button', { name: t('Барлығы', 'Все'), exact: true })).toHaveAttribute('aria-pressed', 'true');
});

test('switched off (the default): no preview on the hub, /foryou is not found', async ({ page, lang }) => {
  await feedOn(page, false);
  await onboard(page, lang);
  await openTab(page, 'opportunities', { more: false });
  await expect(page.locator('.hub .hub-sec').first()).toBeVisible();
  await expect(page.locator('#hubFeed')).toHaveCount(0);
  await expect(page.locator('.hub .row-title').filter({ hasText: /^(Саған сай|Подобрано для тебя)$/ })).toHaveCount(0);
  await page.goto('/foryou');
  await expect(page.locator('#feed')).toHaveCount(0);
  await expect(page.getByText(label(lang, 'Мұндай бет жоқ.', 'Такой страницы нет.'))).toBeVisible();
});

test('more than 20 items: «Показать ещё» adds the next 20', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await feedOn(page);
  const many = Array.from({ length: 25 }, (_, i) => ({ ...contestOpp, id: 'e2e-many-' + String(i).padStart(2, '0'), title: { kk: 'Байқау ' + i, ru: 'Конкурс ' + i } }));
  await page.route('**/api/content', route => route.fulfill({ json: { jobs: [], opportunities: many, discounts: [], events: [], places: [], source: 'e2e', updated_at: '2026-01-02' } }));
  await onboard(page, lang);
  await page.goto('/foryou');
  await expect(page.locator('#feedList .card')).toHaveCount(20);
  await page.getByRole('button', { name: t('Тағы көрсету', 'Показать ещё') }).click();
  await expect(page.locator('#feedList .card')).toHaveCount(25);
  await expect(page.locator('#feedMore')).toHaveCount(0);
  await fits(page);
});
