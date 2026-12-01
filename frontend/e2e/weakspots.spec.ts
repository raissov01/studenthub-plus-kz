import type { Page, Route } from '@playwright/test';
import { test, expect, onboard, label, deviceState } from './fixtures';
import { config } from './content';
import type { Lang } from '../src/lib/types';

/* FEATURE_WEAKSPOTS with the quiz API mocked: the block in the quiz history lists subjects (a thin one without a
   percentage) and repeated-miss questions with «Қайталау» and «Карточкаға»; hidden when the flag is off or there is
   nothing to show. */

const signedIn = (lang: Lang) => ({ user: { id: 501, name: 'Аружан Тест', role: 'student', lang, consentAt: '2026-01-01', isAdult: true, university: 'KATU', faculty: 'IT', username: 'aru_test' }, needsConsent: false, inboxUnread: 0 });

const weak = {
  days: 60,
  subjects: [
    { subject: 'Биология', answered: 12, correct: 3, percent: 25, lastAt: '2026-12-01T10:00:00Z' },
    { subject: 'Химия', answered: 3, correct: 1, percent: null, lastAt: '2026-11-30T10:00:00Z' },
  ],
  questions: [{ quizId: 77, quizTitle: 'Фотосинтез', prompt: 'Фотосинтез қайда жүреді?', wrongCount: 3, lastAttemptId: 55, position: 1, lastAt: '2026-12-01T10:00:00Z' }],
};

async function setup(page: Page, lang: Lang, flags: { weakspots: boolean; mistakecards?: boolean }, body: unknown = weak) {
  await page.route('**/api/config', route => route.fulfill({ json: { ...config, features: { ...config.features, quiz: true, ...flags } } }));
  await page.route('**/api/me', route => route.fulfill({ json: signedIn(lang) }));
  const calls: string[] = [];
  await page.route('**/api/quiz/**', (route: Route) => {
    const url = new URL(route.request().url());
    calls.push(url.pathname + url.search);
    if (url.pathname === '/api/quiz/me/weak') return route.fulfill({ json: body });
    if (url.pathname === '/api/quiz/attempts') return route.fulfill({ json: { attempts: [] } });
    if (url.pathname === '/api/quiz/attempts/55') {
      return route.fulfill({ json: {
        attemptId: 55, quizId: 77, quizTitle: 'Фотосинтез', mode: 'practice', score: 0, maxScore: 1, percentage: 0, correctCount: 0, total: 1, wrongCount: 1, timeSpent: 3,
        createdAt: '2026-12-01T10:00:00Z',
        answers: [{ position: 1, questionId: 901, type: 'mcq', prompt: 'Фотосинтез қайда жүреді?', view: { options: ['Митохондрия', 'Хлоропласт'] }, given: 0, correct: 1, credit: 0, isCorrect: false, graded: true, timeSpent: 3 }],
      } });
    }
    return route.fulfill({ status: 501, json: { error: { code: 'unmocked_quiz' } } });
  });
  return calls;
}

test('weak spots: subjects, thin data, repeated-miss question with retry and a card', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const calls = await setup(page, lang, { weakspots: true, mistakecards: true });
  await onboard(page, lang);
  await page.goto('/quiz?tab=history');
  const block = page.getByRole('region', { name: t('Менің әлсіз жерлерім', 'Мои слабые места') });
  await expect(block).toBeVisible();
  await expect(block).toContainText(t('25% дұрыс · жауап: 12', '25% верно · ответов: 12'));
  await expect(block).toContainText(t('Әзірге аз дерек (жауап: 3)', 'Пока мало данных (ответов: 3)'));
  await expect(block.getByText('Фотосинтез қайда жүреді?')).toBeVisible();
  await expect(block.getByRole('link', { name: t('Қайталау', 'Повторить') })).toHaveAttribute('href', '/quiz/77/play?retry=55');
  const btn = block.getByRole('button', { name: t('Карточкаға', 'В карточки') });
  await btn.click();
  await btn.click();
  const decks = (await deviceState(page)).decks.filter((d: { id: string }) => d.id === 'dk-qz77');
  expect(decks).toHaveLength(1);
  expect(decks[0].cards).toEqual([{ q: 'Фотосинтез қайда жүреді?', a: 'Хлоропласт' }]);
  expect(calls.filter(c => c.startsWith('/api/quiz/me/weak'))).toEqual(['/api/quiz/me/weak?days=60']);
});

test('weak spots: hidden when the flag is off or there is nothing to show', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await setup(page, lang, { weakspots: false });
  await onboard(page, lang);
  await page.goto('/quiz?tab=history');
  await expect(page.getByText(t('Соңғы нәтижелер', 'Последние результаты'))).toBeVisible();
  await expect(page.getByRole('region', { name: t('Менің әлсіз жерлерім', 'Мои слабые места') })).toHaveCount(0);
  await page.unroute('**/api/config');
  await page.unroute('**/api/quiz/**');
  await setup(page, lang, { weakspots: true }, { days: 60, subjects: [], questions: [] });
  await page.goto('/quiz?tab=history');
  await expect(page.getByText(t('Соңғы нәтижелер', 'Последние результаты'))).toBeVisible();
  await expect(page.getByRole('region', { name: t('Менің әлсіз жерлерім', 'Мои слабые места') })).toHaveCount(0);
});
