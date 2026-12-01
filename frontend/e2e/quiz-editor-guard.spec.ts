/* Quiz editor: a hand-written new quiz survives a tab switch inside the app (local draft); the catalog shows a failed
   search as an error with «Қайталау», never old cards or «no quizzes found». Mocked API. */
import type { Page } from '@playwright/test';
import { test, expect, onboard, label } from './fixtures';
import { config } from './content';
import type { Lang } from '../src/lib/types';

async function setup(page: Page, lang: Lang) {
  await page.route('**/api/config', route => route.fulfill({ json: { ...config, features: { ...config.features, quiz: true } } }));
  await page.route('**/api/me', route => route.fulfill({ json: { user: { id: 501, name: 'Аружан Тест', role: 'student', lang, consentAt: '2026-01-01', isAdult: true, university: 'KATU', faculty: 'IT', username: 'aru_test' }, needsConsent: false, inboxUnread: 0 } }));
}

test('new quiz: a typed question is back after switching the bottom tab and returning', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await setup(page, lang);
  await page.route('**/api/quiz/**', route => route.fulfill({ status: 501 }));
  await onboard(page, lang);
  await page.goto('/quiz/new');
  const q = page.getByLabel(t('Сұрақ', 'Вопрос'), { exact: true }).first();
  await q.fill('Астана қай жылы астана болды?');
  await page.locator('#tab-home').click();
  await expect(page).not.toHaveURL(/\/quiz\/new/);
  await page.goBack();
  await expect(page).toHaveURL(/\/quiz\/new/);
  await expect(page.getByLabel(t('Сұрақ', 'Вопрос'), { exact: true }).first()).toHaveValue('Астана қай жылы астана болды?');
  await expect(page.locator('.draft-note')).toBeVisible();
});

test('catalog: a failed search is an error with retry, the old cards and «not found» are gone', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await setup(page, lang);
  const card = { id: 5, title: 'Old card quiz', description: '', subject: '', visibility: 'public', shareCode: 'oldcard', questionCount: 3, plays: 1, timePerQuestion: 30, shuffle: false, isMine: false, isDraft: false };
  let failing = false;
  await page.route('**/api/quiz/quizzes**', route => failing
    ? route.fulfill({ status: 503, json: { error: { code: 'unavailable', message: 'down' } } })
    : route.fulfill({ json: { quizzes: [card], hasMore: false } }));
  await onboard(page, lang);
  await page.goto('/quiz');
  await expect(page.getByText('Old card quiz')).toBeVisible();
  failing = true;
  await page.getByRole('searchbox').or(page.locator('form[role=search] input')).first().fill('химия');
  await page.locator('form[role=search]').evaluate(f => (f as HTMLFormElement).requestSubmit());
  await expect(page.locator('#quiz-catalog-retry')).toBeVisible();
  await expect(page.getByText('Old card quiz')).toHaveCount(0);
  await expect(page.getByText(t('Квиз табылмады. Басқа сөзбен іздеп көріңіз.', 'Квизы не найдены. Попробуйте другое слово.'))).toHaveCount(0);
  failing = false;
  await page.locator('#quiz-catalog-retry').click();
  await expect(page.getByText('Old card quiz')).toBeVisible();
  await expect(page.locator('#quiz-catalog-retry')).toHaveCount(0);
});
