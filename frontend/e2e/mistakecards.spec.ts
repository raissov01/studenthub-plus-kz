import type { Page, Route } from '@playwright/test';
import { test, expect, onboard, label, deviceState } from './fixtures';
import { config } from './content';
import type { Lang } from '../src/lib/types';

/* FEATURE_MISTAKECARDS with the quiz API mocked: a finished attempt's wrong answers become one deck (2 mcq cards, the
   matching question is skipped and said so), pressing again adds nothing, the cards show up as new in /review,
   a switched-off flag and a guest result (no attempt id) show no button. */

const signedIn = (lang: Lang) => ({ user: { id: 501, name: 'Аружан Тест', role: 'student', lang, consentAt: '2026-01-01', isAdult: true, university: 'KATU', faculty: 'IT', username: 'aru_test' }, needsConsent: false, inboxUnread: 0 });

const attempt = (attemptId: number | null) => {
  const base = { type: 'mcq', view: { options: ['Митохондрия', 'Хлоропласт', 'Ядро'] }, credit: 0, graded: true, timeSpent: 4 };
  return {
    attemptId, quizId: 77, quizTitle: 'Фотосинтез', mode: 'practice', score: 2, maxScore: 5, percentage: 40, correctCount: 2, total: 5,
    wrongCount: 3, timeSpent: 20, createdAt: '2026-11-14T05:00:00Z',
    answers: [
      { ...base, position: 1, questionId: 901, prompt: 'Фотосинтез қайда жүреді?', given: 0, correct: 1, isCorrect: false },
      { ...base, position: 2, questionId: 902, prompt: 'ДНК қайда сақталады?', given: 0, correct: 2, isCorrect: false, explanation: 'Ядрода.' },
      { position: 3, questionId: 903, type: 'matching', prompt: 'Сәйкестендіріңіз', view: { lefts: ['a'], rights: ['b'] }, given: { a: 'x' }, correct: { a: 'b' }, credit: 0, isCorrect: false, graded: true, timeSpent: 5 },
      { ...base, position: 4, questionId: 904, prompt: 'Дұрыс 1', given: 1, correct: 1, credit: 1, isCorrect: true },
      { ...base, position: 5, questionId: 905, prompt: 'Дұрыс 2', given: 1, correct: 1, credit: 1, isCorrect: true },
    ],
  };
};

async function setup(page: Page, lang: Lang, on: boolean, attemptId: number | null = 55) {
  await page.route('**/api/config', route => route.fulfill({ json: { ...config, features: { ...config.features, quiz: true, mistakecards: on } } }));
  await page.route('**/api/me', route => route.fulfill({ json: signedIn(lang) }));
  await page.route('**/api/quiz/**', (route: Route) => {
    const path = new URL(route.request().url()).pathname;
    if (path === '/api/quiz/attempts/55') return route.fulfill({ json: attempt(attemptId) });
    return route.fulfill({ status: 501, json: { error: { code: 'unmocked_quiz' } } });
  });
}

test('mistakes to cards: 2 cards, 1 skipped, pressing twice keeps 2, cards are new in /review', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await setup(page, lang, true);
  await onboard(page, lang);
  await page.goto('/quiz/77/play?attempt=55');
  const block = page.getByRole('region', { name: t('Қателерді карточкаға', 'Ошибки в карточки') });
  await expect(block).toContainText(t('Қателер: 3. Карточкаға қосуға болады: 2.', 'Ошибок: 3. Можно добавить в карточки: 2.'));
  await expect(block).toContainText(t('Өткізілді: 1', 'Пропущено: 1'));
  const btn = block.getByRole('button', { name: t('Қателерді карточкаға (2)', 'Ошибки в карточки (2)') });
  await btn.click();
  await btn.click();
  const deck = (await deviceState(page)).decks.find((d: { id: string }) => d.id === 'dk-qz77');
  expect(deck.cards).toEqual([
    { q: 'Фотосинтез қайда жүреді?', a: 'Хлоропласт' },
    { q: 'ДНК қайда сақталады?', a: 'Ядро\nЯдрода.' },
  ]);
  expect((await deviceState(page)).decks.filter((d: { id: string }) => d.id === 'dk-qz77')).toHaveLength(1);
  await expect(block.getByRole('button', { name: t('Колоданы ашу', 'Открыть набор') })).toBeVisible();
  await page.goto('/review');
  await expect(page.getByText('Фотосинтез қайда жүреді?').first()).toBeVisible();
});

test('mistakes to cards: flag off and guest results show no button', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await setup(page, lang, false);
  await onboard(page, lang);
  await page.goto('/quiz/77/play?attempt=55');
  await expect(page.getByRole('heading', { name: t('Нәтиже', 'Результат') })).toBeVisible();
  await expect(page.getByRole('button', { name: /Қателерді карточкаға|Ошибки в карточки/ })).toHaveCount(0);
  await page.unroute('**/api/config');
  await page.unroute('**/api/quiz/**');
  await setup(page, lang, true, null);
  await page.goto('/quiz/77/play?attempt=55');
  await expect(page.getByRole('heading', { name: t('Нәтиже', 'Результат') })).toBeVisible();
  await expect(page.getByRole('button', { name: /Қателерді карточкаға|Ошибки в карточки/ })).toHaveCount(0);
});
