import type { Page } from '@playwright/test';
import { test, expect, onboard, fits, label } from './fixtures';
import { config } from './content';
import type { Lang } from '../src/lib/types';

async function setup(page: Page, lang: Lang) {
  await page.route('**/api/config', route => route.fulfill({ json: { ...config, features: { ...config.features, quiz: true } } }));
  await page.route('**/api/me', route => route.fulfill({ json: { user: { id: 501, name: 'Аружан Тест', role: 'student', lang, consentAt: '2026-01-01', isAdult: true, university: 'KATU', faculty: 'IT', username: 'aru_test' }, needsConsent: false, inboxUnread: 0 } }));
}
const meta = { id: 77, title: 'Original test', description: '', subject: '', visibility: 'unlisted', shareCode: 'testshare', questionCount: 475, timePerQuestion: 30, shuffle: false, isMine: true, isDraft: false };

test('ready test preview keeps 475 questions, selects a range and saves only checked questions', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await setup(page, lang);
  let saved: { questions: { prompt: string; correctIndex?: number }[] } | undefined;
  await page.route('**/api/quiz/**', async route => {
    const path = new URL(route.request().url()).pathname;
    if (path === '/api/quiz/import/ready') return route.fulfill({ json: { kind: 'pdf', pages: 53, items: Array.from({ length: 475 }, (_, i) => ({ number: i + 1, page: 1, question: { type: 'mcq', prompt: `Original question ${i + 1}?`, options: ['First', 'Second'], ...(i === 0 ? {} : { correctIndex: 1 }) }, issues: i === 0 ? ['missing_answer'] : [] })) } });
    if (path === '/api/quiz/quizzes') { saved = route.request().postDataJSON(); expect(route.request().url()).toContain('source=document'); return route.fulfill({ json: { quiz: meta } }); }
    if (path.endsWith('/play')) return route.fulfill({ json: { quiz: meta, questions: [] } });
    return route.fulfill({ status: 501 });
  });
  await onboard(page, lang);
  await page.goto('/quiz/new');
  await page.getByRole('button', { name: t('Дайын сұрақ-жауап', 'Готовые вопросы и ответы'), exact: true }).click();
  await page.getByLabel(t('Дайын тест файлы', 'Файл готового теста'), { exact: true }).setInputFiles({ name: 'test.pdf', mimeType: 'application/pdf', buffer: Buffer.from('fixture is parsed by the Go tests') });
  await expect(page.getByText(t('Табылды: 475. Таңдалды: 475.', 'Найдено: 475. Выбрано: 475.'), { exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: t('Таңдалған 475 сұрақты қосу', 'Добавить выбранные вопросы: 475') })).toBeDisabled();
  // Unknown correct answer must remain unchecked until explicitly reviewed.
  const first = page.locator('.ready-question').first();
  await first.locator('summary').click();
  await expect(first.locator('input[type=radio]:checked')).toHaveCount(0);
  await first.getByRole('radio', { name: t('Дұрыс 2', 'Верный 2'), exact: true }).check();
  await expect(page.getByRole('button', { name: t('Таңдалған 475 сұрақты қосу', 'Добавить выбранные вопросы: 475') })).toBeEnabled();
  await page.getByLabel(t('Бастапқы сұрақ', 'С вопроса'), { exact: true }).fill('51');
  await page.getByLabel(t('Соңғы сұрақ', 'По вопрос'), { exact: true }).fill('100');
  await page.getByRole('button', { name: t('Аралықты таңдау', 'Выбрать диапазон'), exact: true }).click();
  await page.getByRole('checkbox', { name: t('51-сұрақты таңдау', 'Выбрать вопрос 51'), exact: true }).uncheck();
  await fits(page);
  await page.getByRole('button', { name: t('Таңдалған 49 сұрақты қосу', 'Добавить выбранные вопросы: 49') }).click();
  const topSave = page.getByRole('button', { name: t('Сақтау', 'Сохранить'), exact: true }).first();
  await page.evaluate(() => window.scrollTo(0, 0));
  await expect(topSave).toBeInViewport();
  await topSave.click();
  await expect(page).toHaveURL(/\/quiz\/77$/);
  expect(saved?.questions).toHaveLength(49);
  expect(saved?.questions[0]).toMatchObject({ prompt: 'Original question 52?', correctIndex: 1 });
  expect(saved?.questions.at(-1)?.prompt).toBe('Original question 100?');
});

test('part links retain share access and submit only the selected question IDs', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await setup(page, lang);
  let submission: { questionIds: number[] } | undefined;
  await page.route('**/api/quiz/**', async route => {
    const path = new URL(route.request().url()).pathname;
    if (path.endsWith('/attempts')) {
      submission = route.request().postDataJSON();
      return route.fulfill({ json: { quizId: 77, quizTitle: meta.title, percentage: 0, correctCount: 0, maxScore: 2, wrongCount: 0, answers: [] } });
    }
    return route.fulfill({ json: { quiz: meta, questions: Array.from({ length: 475 }, (_, i) => ({ id: 1000 + i, type: 'mcq', prompt: `Original question ${i + 1}?`, options: ['First', 'Second'] })) } });
  });
  await onboard(page, lang);
  await page.goto('/quiz/s/testshare');
  await page.getByText(t('Бөліктерге бөлу және аралықпен жаттығу', 'Разделить на части и пройти диапазон'), { exact: true }).click();
  await expect(page.getByRole('link', { name: '51–100', exact: true })).toHaveAttribute('href', '/quiz/77/play?from=51&limit=50&share=testshare');
  await expect(page.getByRole('link', { name: '451–475', exact: true })).toBeVisible();
  await page.getByLabel(t('Бастапқы сұрақ', 'С вопроса'), { exact: true }).fill('51');
  await page.getByLabel(t('Соңғы сұрақ', 'По вопрос'), { exact: true }).fill('52');
  await page.getByRole('link', { name: t('Осы аралықты бастау', 'Начать этот диапазон'), exact: true }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Original question 51?', exact: true })).toBeVisible();
  await page.getByRole('button', { name: t('Келесі', 'Далее'), exact: true }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Original question 52?', exact: true })).toBeVisible();
  await page.getByRole('button', { name: t('Аяқтау', 'Завершить'), exact: true }).click();
  await expect(page.getByRole('heading', { name: t('Нәтиже', 'Результат'), exact: true })).toBeVisible();
  await expect(page.getByRole('heading', { name: t('Нәтиже', 'Результат'), exact: true })).toBeFocused();
  expect(submission?.questionIds).toEqual([1050, 1051]);
  await fits(page);
});

test('catalog keyboard tabs load the selected collection and ready shortcut opens file import', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await setup(page, lang);
  await page.route('**/api/quiz/**', route => {
    const path = new URL(route.request().url()).pathname;
    if (path.endsWith('/attempts')) return route.fulfill({ json: { attempts: [] } });
    return route.fulfill({ json: { quizzes: [], hasMore: false } });
  });
  await onboard(page, lang);
  await page.goto('/quiz');
  const browse = page.getByRole('tab', { name: t('Шолу', 'Обзор'), exact: true });
  const mine = page.getByRole('tab', { name: t('Менің квиздерім', 'Мои квизы'), exact: true });
  await browse.focus();
  await page.keyboard.press('ArrowRight');
  await expect(mine).toBeFocused();
  await expect(mine).toHaveAttribute('aria-selected', 'true');
  await expect(page.getByRole('tabpanel')).toHaveAttribute('aria-labelledby', 'quiz-tab-mine');
  await page.keyboard.press('Home');
  await expect(browse).toBeFocused();
  await expect(browse).toHaveAttribute('aria-selected', 'true');
  await page.getByRole('link', { name: /Word, PDF, Excel/ }).click();
  await expect(page).toHaveURL(/\/quiz\/new\?ready=1$/);
  await expect(page.getByLabel(t('Дайын тест файлы', 'Файл готового теста'), { exact: true })).toBeVisible();
  await fits(page);
});

test('a WhatsApp import link opens its owned preview without uploading again', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await setup(page, lang);
  await page.route('**/api/quiz/import/draft/owned-preview**', route => route.fulfill({ json: { kind: 'docx', name: 'WhatsApp test.docx', items: [{ number: 1, question: { type: 'mcq', prompt: 'Original from WhatsApp?', options: ['First', 'Second'], correctIndex: 1 }, issues: [] }] } }));
  await onboard(page, lang);
  await page.goto('/quiz/new?import=owned-preview');
  await expect(page.getByText('1. Original from WhatsApp?', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: t('Таңдалған 1 сұрақты қосу', 'Добавить выбранные вопросы: 1') }).click();
  await expect(page.getByLabel(t('Атауы', 'Название'), { exact: true })).toHaveValue('WhatsApp test');
  await fits(page);
});

test('a topic-generated draft asks to review AI answers without claiming a notes citation', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await setup(page, lang);
  await page.route('**/api/quiz/quizzes/88**', route => route.fulfill({ json: { quiz: { ...meta, id: 88, source: 'ai_topic', isDraft: true }, questions: [{ type: 'mcq', prompt: 'Topic question?', options: ['First', 'Second', 'Third', 'Fourth'], correctIndex: 1 }] } }));
  await onboard(page, lang);
  await page.goto('/quiz/88/edit');
  await expect(page.getByText(t('ЖИ құрастырған сұрақтар мен дұрыс жауаптарды тексеріп, қажет болса түзетіңіз.', 'Проверьте вопросы и правильные ответы ИИ, при необходимости исправьте.'), { exact: true })).toBeVisible();
  await expect(page.getByText(t('Әр жауапты конспект үзіндісімен салыстырыңыз. Сұрақтарды өзгертіп не жойып, содан кейін сақтаңыз.', 'Сверьте каждый ответ с цитатой из конспекта. Измените или удалите вопросы, затем сохраните.'), { exact: true })).toHaveCount(0);
});
