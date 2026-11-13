import { readFile } from 'node:fs/promises';
import type { Page, Route } from '@playwright/test';
import { test, expect, onboard, fits, label, deviceState, seedTimetable } from './fixtures';
import { config } from './content';
import type { Lang } from '../src/lib/types';

/* FEATURE_STUDYAI with every API call mocked: «Файлдан оқу» (one upload → cards with «б. 3», a summary note, a practice
   quiz), «Неге қате?» in a quiz result (one request, then toggled locally) and the autosaved draft of a long form. */

const signedIn = (lang: Lang) => ({ user: { id: 501, name: 'Аружан Тест', role: 'student', lang, consentAt: '2026-01-01', isAdult: true, university: 'KATU', faculty: 'IT', username: 'aru_test' }, needsConsent: false, inboxUnread: 0 });

async function setup(page: Page, lang: Lang) {
  await page.route('**/api/config', route => route.fulfill({ json: { ...config, features: { ...config.features, quiz: true, studyai: true } } }));
  await page.route('**/api/me', route => route.fulfill({ json: signedIn(lang) }));
  const calls: { method: string; path: string; body: string }[] = [];
  await page.route('**/api/quiz/**', async (route: Route) => {
    const req = route.request();
    const path = new URL(req.url()).pathname;
    calls.push({ method: req.method(), path, body: req.postData() ?? '' });
    if (path === '/api/quiz/generate/study-from-files') {
      return route.fulfill({ json: {
        files: [{ name: 'lecture.pdf', kind: 'pdf', pages: 4, chars: 4000 }], truncated: false, lang,
        cards: [
          { q: 'Калвин циклі қайда жүреді?', a: 'Стромада', sourceQuote: 'The Calvin cycle happens in the stroma', page: 3, file: 1 },
          { q: 'Фотосинтез қайда жүреді?', a: 'Хлоропластта', sourceQuote: 'It takes place in the chloroplasts', page: 1, file: 1 },
        ],
        summary: { title: 'Фотосинтез', points: [
          { text: 'Өсімдік жарық энергиясын химиялық энергияға айналдырады.', sourceQuote: 'convert light energy', page: 1, file: 1 },
          { text: 'Глюкоза стромада түзіледі.', sourceQuote: 'build glucose', page: 3, file: 1 },
        ] },
        quiz: { id: 77, generated: 5, dropped: 0, quiz: { id: 77, title: 'Фотосинтез' } },
        dropped: {},
      } });
    }
    if (path === '/api/quiz/attempts/55') {
      const base = { type: 'mcq', view: { options: ['Митохондрия', 'Хлоропласт', 'Ядро'] }, credit: 0, graded: true, timeSpent: 4 };
      return route.fulfill({ json: {
        attemptId: 55, quizId: 77, quizTitle: 'Фотосинтез', mode: 'practice', score: 1, maxScore: 2, percentage: 50, correctCount: 1, total: 2,
        wrongCount: 1, timeSpent: 9, createdAt: '2026-11-14T05:00:00Z',
        answers: [
          { ...base, position: 1, questionId: 901, prompt: 'Фотосинтез қайда жүреді?', given: 0, correct: 1, isCorrect: false,
            sourceQuote: 'It takes place in the chloroplasts', sourcePage: 3, sourceFile: 'lecture.pdf' },
          { ...base, position: 2, questionId: 902, prompt: 'Глюкоза қайда түзіледі?', given: 1, correct: 1, credit: 1, isCorrect: true },
        ],
      } });
    }
    if (path === '/api/quiz/attempts/55/explain') {
      return route.fulfill({ json: { text: '1. Материалда процесс хлоропластта жүреді делінген.\n2. Митохондрия бұл жерде аталмайды.\nДұрыс жауап: Хлоропласт.', cached: false, sourcePage: 3, sourceFile: 'lecture.pdf' } });
    }
    return route.fulfill({ status: 501, json: { error: { code: 'unmocked_quiz' } } });
  });
  return { calls };
}

test('study from a file: cards with page citations go to an SRS deck, the summary becomes a note, the quiz opens', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const { calls } = await setup(page, lang);
  await onboard(page, lang);
  await seedTimetable(page);
  await page.goto('/notes');
  await page.getByRole('button', { name: t('Файлдан: карточка, конспект, тест', 'Из файла: карточки, конспект, тест') }).click();
  const sheet = page.getByRole('dialog');
  await expect(sheet.getByRole('heading', { name: t('Файлдан оқу', 'Учёба по файлу') })).toBeVisible();
  // the output language follows the UI and can be changed
  await expect(sheet.getByLabel(t('Нәтиже тілі', 'Язык результата'))).toHaveValue(lang);
  await sheet.getByLabel(t('Файлдар (5-ке дейін)', 'Файлы (до 5)')).setInputFiles({ name: 'lecture.pdf', mimeType: 'application/pdf', buffer: await readFile('e2e/files/certificate.pdf') });
  await fits(page);
  await sheet.getByRole('button', { name: t('Жасау', 'Сделать'), exact: true }).click();

  const page3 = t('б. 3', 'с. 3');
  const cards = sheet.getByRole('region', { name: t('Карточкалар', 'Карточки') });
  await expect(cards.getByText('Калвин циклі қайда жүреді?')).toBeVisible();
  await expect(cards.getByText(page3, { exact: true })).toBeVisible();
  await expect(cards.getByText(t('б. 1', 'с. 1'), { exact: true })).toBeVisible();
  const summary = sheet.getByRole('region', { name: t('Қысқаша конспект', 'Краткий конспект') });
  await expect(summary.getByText(page3, { exact: true })).toBeVisible();
  await fits(page);

  const req = calls.find(c => c.path === '/api/quiz/generate/study-from-files')!;
  expect(req.method).toBe('POST');
  for (const field of ['outputs', 'quizCount', 'lang']) expect(req.body).toContain(`name="${field}"`);
  expect(req.body).toContain('cards,summary,quiz');

  await cards.getByRole('button', { name: t('Жиынға сақтау', 'Сохранить в набор') }).click();
  await expect(cards.getByRole('button', { name: new RegExp('^' + t('Жиынды ашу', 'Открыть набор')) })).toBeVisible();
  const deck = (await deviceState(page)).decks.at(-1);
  expect(deck.cards).toEqual([
    { q: 'Калвин циклі қайда жүреді?', a: 'Стромада', src: page3 },
    { q: 'Фотосинтез қайда жүреді?', a: 'Хлоропластта', src: t('б. 1', 'с. 1') },
  ]);

  await expect(sheet.getByRole('link', { name: t('Тестті бастау', 'Начать тест') })).toHaveAttribute('href', '/quiz/77/play');

  await summary.getByRole('button', { name: t('Конспект ретінде сақтау', 'Сохранить как конспект') }).click();
  await summary.getByRole('button', { name: new RegExp('^' + t('Конспектіні ашу', 'Открыть конспект')) }).click();
  await expect(page).toHaveURL(/\/notes\?id=n[0-9a-z]+$/);
  await expect.poll(() => page.$$eval('textarea', els => els.map(e => (e as HTMLTextAreaElement).value))).toContain(`Глюкоза стромада түзіледі. (${page3})`);
  await fits(page);
});

test('«Неге қате?»: a step-by-step explanation of a wrong answer with its page, asked once', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const { calls } = await setup(page, lang);
  await onboard(page, lang);
  await page.goto('/quiz/77/play?attempt=55');
  const wrong = page.getByRole('article').filter({ hasText: 'Фотосинтез қайда жүреді?' });
  await expect(wrong.getByText(`(lecture.pdf, ${t('б. 3', 'с. 3')})`)).toBeVisible();
  // a correct answer has nothing to explain
  await expect(page.getByRole('article').filter({ hasText: 'Глюкоза қайда түзіледі?' }).getByRole('button')).toHaveCount(0);
  const why = wrong.getByRole('button', { name: t('Неге қате?', 'Почему неверно?') });
  await expect(why).toHaveAttribute('aria-expanded', 'false');
  await why.click();
  await expect(wrong.getByText(/1\. Материалда процесс хлоропластта/)).toBeVisible();
  await expect(why).toHaveAttribute('aria-expanded', 'true');
  await fits(page);
  // closing and opening again does not ask the server again
  await why.click();
  await expect(wrong.getByText(/1\. Материалда процесс/)).toHaveCount(0);
  await why.click();
  await expect(wrong.getByText(/1\. Материалда процесс/)).toBeVisible();
  const asked = calls.filter(c => c.path.endsWith('/explain'));
  expect(asked).toHaveLength(1);
  expect(JSON.parse(asked[0].body)).toEqual({ position: 1, lang });
});

test('autosave: pasted lecture text survives leaving the page and can be discarded', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await setup(page, lang);
  await onboard(page, lang);
  await page.goto('/quiz/new');
  await page.getByRole('button', { name: t('Мәтінді қою', 'Вставить текст') }).click();
  const text = 'Фотосинтез — жасыл өсімдіктер жарық энергиясын химиялық энергияға айналдыратын процесс. '.repeat(3);
  const box = page.getByLabel(t('Дәріс мәтіні', 'Текст лекции'));
  await box.fill(text);
  await page.waitForTimeout(600); // the debounced write
  await page.goto('/');
  await page.goto('/quiz/new');
  await page.getByRole('button', { name: t('Мәтінді қою', 'Вставить текст') }).click();
  await expect(box).toHaveValue(text);
  const note = page.getByRole('status').filter({ hasText: t('Жіберілмеген мәтін қалпына келтірілді.', 'Неотправленный текст восстановлен.') });
  await expect(note).toBeVisible();
  await fits(page);
  await note.getByRole('button', { name: t('Тазалау', 'Очистить') }).click();
  await expect(box).toHaveValue('');
  await page.reload();
  await page.getByRole('button', { name: t('Мәтінді қою', 'Вставить текст') }).click();
  await expect(box).toHaveValue('');
  expect(await page.evaluate(() => Object.keys(localStorage).filter(k => k.startsWith('studenthub.draft.')))).toEqual([]);
});
