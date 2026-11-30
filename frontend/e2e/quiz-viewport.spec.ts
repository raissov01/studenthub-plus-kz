import { test, expect, onboard, label } from './fixtures';
import { config } from './content';

const meta = { id: 71, title: 'Language game', description: '', visibility: 'public', questionCount: 4, timePerQuestion: 30, shuffle: false, isDraft: false };
const questions = [
  { id: 100, position: 1, type: 'mcq', prompt: 'Question 1?', options: ['One', 'Two', 'Three', 'Four', 'Five'], timeLimit: 30 },
  { id: 101, position: 2, type: 'mcq', prompt: 'A long question: Which explanation best describes how a careful reader should evaluate a complicated claim when several details matter?', options: ['A deliberately long choice that should remain readable and available without shrinking into tiny text.', 'Two', 'Three', 'Four', 'Five'], timeLimit: 30 },
  { id: 102, position: 3, type: 'mcq', prompt: 'Question 3?', options: ['One', 'Two', 'Three', 'Four'], timeLimit: 30 },
  { id: 103, position: 4, type: 'mcq', prompt: 'Question 4?', options: ['One', 'Two', 'Three', 'Four'], timeLimit: 30 },
];

async function mockQuiz(page: import('@playwright/test').Page) {
  const submitted: { answers: { questionId: number; answer: number }[] }[] = [];
  await page.route('**/api/config', route => route.fulfill({ json: { ...config, features: { ...config.features, quiz: true } } }));
  await page.route('**/api/quiz/**', async route => {
    const path = new URL(route.request().url()).pathname;
    if (path.endsWith('/play')) return route.fulfill({ json: { quiz: meta, questions } });
    const body = route.request().postDataJSON();
    if (path.endsWith('/feedback')) return route.fulfill({ json: { answer: {
      questionId: body.questionId, position: body.questionId - 99, type: 'mcq', prompt: questions.find(q => q.id === body.questionId)?.prompt,
      view: { options: questions.find(q => q.id === body.questionId)?.options }, given: body.answer, correct: 1,
      credit: body.answer === 1 ? 1 : 0, isCorrect: body.answer === 1, graded: true, explanation: 'Explanation', timeSpent: 0,
    } } });
    submitted.push(body);
    return route.fulfill({ json: { attemptId: null, quizId: 71, quizTitle: meta.title, mode: 'practice', percentage: 100, correctCount: body.answers.length, wrongCount: 0, maxScore: body.answers.length, answers: [] } });
  });
  return submitted;
}

async function inViewport(locator: import('@playwright/test').Locator, width: number, height: number) {
  const box = await locator.boundingBox();
  expect(box, 'control has a rendered box').not.toBeNull();
  expect(box!.x).toBeGreaterThanOrEqual(0);
  expect(box!.y).toBeGreaterThanOrEqual(0);
  expect(box!.x + box!.width).toBeLessThanOrEqual(width + 1);
  expect(box!.y + box!.height).toBeLessThanOrEqual(height + 1);
}

test('mobile game keeps question, every choice, submit and compact controls in one viewport', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await mockQuiz(page);
  await onboard(page, lang);
  await page.goto('/quiz/71/game?from=1&limit=1');
  await page.getByRole('button', { name: t('Ойынды бастау', 'Начать игру'), exact: true }).click();

  for (const viewport of [{ width: 360, height: 640 }, { width: 390, height: 844 }, { width: 844, height: 390 }]) {
    await page.setViewportSize(viewport);
    const prompt = page.getByRole('heading', { name: questions[0].prompt, exact: true });
    const choices = page.getByRole('radio');
    await expect(prompt).toBeVisible();
    await expect(choices).toHaveCount(5);
    await expect(page.getByRole('button', { name: t('Жауап беру', 'Ответить'), exact: true })).toBeVisible();
    await expect(page.getByRole('group', { name: t('Дыбыс баптаулары', 'Настройки звука') })).toBeVisible();
    await expect(page.getByRole('region', { name: t('Күшейткіштер', 'Усиления') })).toBeVisible();
    await inViewport(prompt, viewport.width, viewport.height);
    for (let i = 0; i < 5; i++) await inViewport(choices.nth(i), viewport.width, viewport.height);
    const ordinaryStage = page.locator('.quiz-stage-scroll');
    const ordinaryFit = await ordinaryStage.evaluate(element => {
      const area = element.getBoundingClientRect();
      const rows = [...element.querySelectorAll('input[type="radio"]')].map(input => input.closest('label')!.getBoundingClientRect());
      return {
        area: { top: area.top, bottom: area.bottom, height: area.height, scrollHeight: element.scrollHeight, clientHeight: element.clientHeight },
        rows: rows.map(row => ({ top: row.top, bottom: row.bottom, height: row.height })),
        scrollExcess: element.scrollHeight - element.clientHeight,
        allChoicesVisible: rows.every(row => row.top >= area.top && row.bottom <= area.bottom),
      };
    });
    expect(ordinaryFit.allChoicesVisible, `ordinary five-choice question geometry at ${viewport.width}x${viewport.height}: ${JSON.stringify(ordinaryFit)}`).toBe(true);
    expect(ordinaryFit.scrollExcess, `ordinary five-choice questions need no stage scroll; measured excess ${ordinaryFit.scrollExcess}px`).toBeLessThanOrEqual(4);
    await inViewport(page.getByRole('button', { name: t('Жауап беру', 'Ответить'), exact: true }), viewport.width, viewport.height);
    const compactControl = page.getByRole('button', { name: /50\/50/ });
    await inViewport(compactControl, viewport.width, viewport.height);
    const fontSizes = await choices.evaluateAll(nodes => nodes.map(node => Number.parseFloat(getComputedStyle(node.closest('label')?.querySelector('span') || node).fontSize)));
    expect(fontSizes.every(size => size >= 14), 'choice text remains readable').toBe(true);
    expect(await page.locator('body').innerText()).toContain(questions[0].prompt);
  }

  await page.goto('/quiz/71/game?from=2&limit=1');
  await page.getByRole('button', { name: t('Ойынды бастау', 'Начать игру'), exact: true }).click();
  const longPrompt = page.getByRole('heading', { name: questions[1].prompt, exact: true });
  const longChoices = page.getByRole('radio');
  for (const viewport of [{ width: 360, height: 640 }, { width: 390, height: 844 }, { width: 844, height: 390 }]) {
    await page.setViewportSize(viewport);
    await expect(longPrompt).toBeVisible();
    await expect(longChoices).toHaveCount(5);
    await expect(page.getByText(questions[1].options[0], { exact: true })).toBeVisible();
    const scroll = page.locator('.quiz-stage-scroll');
    await scroll.evaluate(element => { element.scrollTop = element.scrollHeight; });
    const lastChoiceInsideScroll = await longChoices.nth(4).evaluate(node => {
      const item = node.closest('label')!.getBoundingClientRect();
      const area = node.closest('.quiz-stage-scroll')!.getBoundingClientRect();
      return item.top >= area.top && item.bottom <= area.bottom;
    });
    expect(lastChoiceInsideScroll, 'the final answer can be fully read inside the stage scroll area').toBe(true);
    const canScrollInsideStage = await scroll.evaluate(element => element.scrollHeight > element.clientHeight + 1);
    if (canScrollInsideStage) {
      expect(await scroll.evaluate(element => element.scrollTop), 'overflow stays inside the stage').toBeGreaterThan(0);
    }
    await inViewport(page.getByRole('button', { name: t('Жауап беру', 'Ответить'), exact: true }), viewport.width, viewport.height);
    expect(await page.locator('body').innerText()).toContain(questions[1].prompt);
  }
});

test('selected question range is exact, gameplay advances and keyboard focus returns to quiz navigation', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const submitted = await mockQuiz(page);
  await onboard(page, lang);
  await page.goto('/quiz/71/game?from=2&limit=2');
  const start = page.getByRole('button', { name: t('Ойынды бастау', 'Начать игру'), exact: true });
  await expect(start).toBeVisible();
  await page.getByRole('link', { name: t('Квизге оралу', 'К квизу'), exact: true }).click();
  await expect(page).toHaveURL(/\/quiz\/71$/);

  await page.goto('/quiz/71/game?from=2&limit=2');
  await start.click();
  await expect(page.getByRole('heading', { name: questions[1].prompt, exact: true })).toBeFocused();
  for (const q of questions.slice(1, 3)) {
    await page.getByRole('radio', { name: 'Two', exact: true }).check();
    await page.getByRole('button', { name: t('Жауап беру', 'Ответить'), exact: true }).click();
    await expect(page.getByRole('heading', { name: t('Дұрыс!', 'Верно!'), exact: true })).toBeVisible();
    const continueButton = page.getByRole('button', { name: q.id === 102 ? t('Нәтижені көру', 'Посмотреть результат') : t('Келесі сұрақ', 'Следующий вопрос'), exact: true });
    await continueButton.click();
    if (q.id === 101) await expect(page.getByRole('heading', { name: questions[2].prompt, exact: true })).toBeFocused();
  }
  await expect(page.getByRole('heading', { name: t('Ойын нәтижесі', 'Результат игры'), exact: true })).toBeFocused();
  await expect(page.getByText('100%', { exact: true })).toBeVisible();
  expect(submitted[0]?.answers.map(answer => answer.questionId)).toEqual([101, 102]);
  expect(submitted[0]?.answers.map(answer => answer.answer)).toEqual([1, 1]);
  await page.getByRole('link', { name: t('Квизге оралу', 'К квизу'), exact: true }).click();
  await expect(page).toHaveURL(/\/quiz\/71$/);
  await expect.poll(() => page.evaluate(() => ({
    mainInert: document.querySelector('main')?.inert ?? false,
    bodyOverflow: document.body.style.overflow,
    rootOverflow: document.documentElement.style.overflow,
  }))).toEqual({ mainInert: false, bodyOverflow: '', rootOverflow: '' });
});
