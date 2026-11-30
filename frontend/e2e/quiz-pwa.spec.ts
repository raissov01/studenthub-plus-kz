import type { Page, WebSocketRoute } from '@playwright/test';
import type { AnswerInput, LiveMessage, PlayQuestion } from '../src/lib/quiz-api';
import type { Homework } from '../src/lib/quizhw';
import { config } from './content';
import { expect, label, onboard, test, type E2ELang } from './fixtures';

const questions: PlayQuestion[] = [101, 102, 103].map((id, i) => ({
  id, position: i + 1, type: 'mcq', prompt: `Update test question ${i + 1}?`,
  options: ['One', 'Two', 'Three'], timeLimit: 60,
}));
const quiz = {
  id: 71, title: 'Quiz update test', description: '', visibility: 'public',
  questionCount: questions.length, timePerQuestion: 60, shuffle: false, isDraft: false, plays: 0,
};
const updateName = 'quiz-e2e-update';
const code = '123456';
const leaderboard = [{ rank: 1, id: 'player', nickname: 'Player', score: 100, correct: 1 }];

async function signInFixture(page: Page, lang: E2ELang) {
  await page.route('**/api/me', route => route.fulfill({ json: {
    user: { id: 501, name: 'Quiz student', role: 'student', lang, consentAt: '2026-01-01', isAdult: true, university: 'KATU', faculty: 'IT', username: 'quiz_test' },
    needsConsent: false, inboxUnread: 0,
  } }));
}

async function setup(page: Page, lang: E2ELang) {
  const submitted: AnswerInput[][] = [];
  await page.route('**/api/config', route => route.fulfill({ json: { ...config, features: { ...config.features, quiz: true } } }));
  await page.route('**/api/quiz/**', route => {
    const url = new URL(route.request().url());
    const path = url.pathname;
    if (path === '/api/quiz/quizzes') return route.fulfill({ json: { quizzes: [quiz], hasMore: false } });
    if (path.endsWith('/play') || path === '/api/quiz/guest/guest-test') {
      return route.fulfill({ json: { quiz, questions } });
    }
    if (path.endsWith('/feedback')) {
      const { questionId, answer } = route.request().postDataJSON();
      const question = questions.find(q => q.id === questionId)!;
      return route.fulfill({ json: { answer: {
        questionId, position: question.position, prompt: question.prompt, type: question.type,
        view: { options: question.options }, given: answer, correct: answer, isCorrect: true,
        graded: true, credit: 1, explanation: 'Update test feedback', timeSpent: 0,
      } } });
    }
    if (path.endsWith('/attempts') && route.request().method() === 'POST') {
      const { answers } = route.request().postDataJSON();
      submitted.push(answers);
      return route.fulfill({ json: {
        attemptId: null, quizId: quiz.id, quizTitle: quiz.title, mode: 'practice',
        percentage: 100, correctCount: answers.length, wrongCount: 0, maxScore: answers.length, answers: [],
      } });
    }
    const wsUrl = `ws://${url.host}/api/quiz/live/ws`;
    if (path.endsWith('/live/join')) return route.fulfill({ json: { token: 'player', rejoinKey: 'test', wsUrl } });
    if (path.endsWith('/host-token')) return route.fulfill({ json: { hostToken: 'host', wsUrl } });
    throw new Error(`Unexpected quiz API request ${path}`);
  });
  await page.addInitScript(() => {
    const send = ServiceWorker.prototype.postMessage;
    ServiceWorker.prototype.postMessage = function (...args: [unknown, (Transferable[] | StructuredSerializeOptions)?]) {
      Reflect.apply(send, this, args);
      const [message] = args;
      if ((message as { type?: string } | null)?.type === 'SKIP_WAITING') {
        sessionStorage.setItem('quiz-pwa-test-request', JSON.stringify({ path: location.pathname, script: this.scriptURL }));
      }
    };
  });
  await onboard(page, lang);
  await expect.poll(() => page.evaluate(() => navigator.serviceWorker.controller?.state), { timeout: 20_000 }).toBe('activated');
  return submitted;
}

async function installUpdate(page: Page) {
  // Changing the script URL on the same registration runs the real install/updatefound lifecycle.
  await page.evaluate(name => navigator.serviceWorker.register(
    `/sw.js?v=${name}&t=${Number.MAX_SAFE_INTEGER}`, { scope: '/', updateViaCache: 'none' },
  ).then(() => undefined), updateName);
}

const controllerVersion = (page: Page) => page.evaluate(() =>
  new URL(navigator.serviceWorker.controller!.scriptURL).searchParams.get('v'));

async function expectWaiting(page: Page) {
  await expect.poll(() => page.evaluate(async () => {
    const worker = (await navigator.serviceWorker.getRegistration())?.waiting;
    return worker?.state === 'installed' ? new URL(worker.scriptURL).searchParams.get('v') : null;
  }), { timeout: 20_000 }).toBe(updateName);
  expect(await controllerVersion(page)).not.toBe(updateName);
  expect(await page.evaluate(() => sessionStorage.getItem('quiz-pwa-test-request'))).toBeNull();
}

async function expectActivationRequestOnExit(page: Page, name: string, path: string) {
  await page.getByRole('link', { name, exact: true }).click();
  await expect.poll(() => page.evaluate(() => JSON.parse(sessionStorage.getItem('quiz-pwa-test-request') ?? 'null'))
    .catch(() => null)).toEqual({ path, script: expect.stringContaining(`v=${updateName}&`) });
}

async function expectReloadOnExit(page: Page, name: string, path: string) {
  await page.evaluate(() => { document.documentElement.dataset.quizUpdateTest = 'before-exit'; });
  await page.getByRole('link', { name, exact: true }).click();
  await expect(page).toHaveURL(url => url.pathname === path);
  await expect.poll(() => page.evaluate(async () => {
    const registration = await navigator.serviceWorker.getRegistration();
    return {
      sameDocument: document.documentElement.dataset.quizUpdateTest === 'before-exit',
      navigationType: (performance.getEntriesByType('navigation')[0] as PerformanceNavigationTiming | undefined)?.type,
      controller: navigator.serviceWorker.controller?.scriptURL,
      waiting: registration?.waiting?.scriptURL,
      focus: document.activeElement?.tagName,
    };
  }).catch(() => null)).toMatchObject({
    sameDocument: false,
    navigationType: 'reload',
    controller: expect.stringContaining(`v=${updateName}&`),
  });
}

test('practice keeps selected answers and time through an update and result review', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const submitted = await setup(page, lang);
  const start = Date.now();
  await page.clock.setFixedTime(start);
  await page.goto('/quiz/71/play');
  const next = page.getByRole('button', { name: t('Келесі', 'Далее'), exact: true });
  for (const [i, elapsed] of [3000, 8000].entries()) {
    await expect(page.getByRole('heading', { name: questions[i].prompt })).toBeFocused();
    await page.getByRole('radio', { name: questions[i].options![i] }).check();
    await page.clock.setFixedTime(start + elapsed);
    await next.click();
  }
  await expect(page.getByRole('heading', { name: questions[2].prompt })).toBeFocused();
  const choice = page.getByRole('radio', { name: 'Three' });
  await choice.check();
  const finish = page.getByRole('button', { name: t('Аяқтау', 'Завершить'), exact: true });
  await finish.focus();

  await installUpdate(page);
  await expectWaiting(page);
  await expect(finish).toBeFocused();
  await expect(choice).toBeChecked();
  await page.clock.setFixedTime(start + 15_000);
  await finish.click();
  await expect(page.getByText('100%', { exact: true })).toBeVisible();
  await expectWaiting(page);
  expect(submitted).toEqual([[
    { questionId: 101, answer: 0, timeSpent: 3 },
    { questionId: 102, answer: 1, timeSpent: 5 },
    { questionId: 103, answer: 2, timeSpent: 7 },
  ]]);
  await expectActivationRequestOnExit(page, t('Квизге оралу', 'К квизу'), '/quiz/71');
});

test('homework keeps earlier and selected answers through its submission and result', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await setup(page, lang);
  await signInFixture(page, lang);
  await page.route('**/api/config', route => route.fulfill({ json: { ...config, features: { ...config.features, quiz: true, quizhw: true } } }));
  await page.route('**/api/quiz/homework/mine', route => route.fulfill({ json: { assigned: [], created: [] } }));
  const homework: Homework = {
    id: 71, code: 'PWA-HOMEWORK', title: 'Update test homework', subject: '', note: '',
    dueAt: new Date(Date.now() + 86400_000).toISOString(), maxAttempts: 2, groupId: 4,
    questionCount: 2, timePerQuestion: 60, shuffle: false, closed: false, isOwner: false,
    attemptsUsed: 0, bestPercentage: null, createdAt: new Date().toISOString(),
  };
  let submitted: AnswerInput[] = [];
  await page.route(/\/api\/quiz\/hw\/PWA-HOMEWORK(?:\/attempts)?(?:\?|$)/, route => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { homework, questions: questions.slice(0, 2) } });
    submitted = route.request().postDataJSON().answers;
    return route.fulfill({ json: {
      attemptId: 1, score: 2, maxScore: 2, percentage: 100, correctCount: 2, total: 2, attemptsLeft: 1, answers: [],
    } });
  });
  await page.goto('/quiz/hw/PWA-HOMEWORK');
  await page.getByRole('button', { name: t('Бастау', 'Начать'), exact: true }).click();
  await page.getByRole('radio', { name: 'One', exact: true }).check();
  await page.getByRole('button', { name: t('Келесі', 'Далее'), exact: true }).click();
  await expect(page.getByRole('heading', { name: questions[1].prompt })).toBeVisible();
  const choice = page.getByRole('radio', { name: 'Two', exact: true });
  await choice.check();
  const submit = page.getByRole('button', { name: t('Тапсыру', 'Сдать'), exact: true });
  await submit.focus();
  await installUpdate(page);
  await expectWaiting(page);
  await expect(choice).toBeChecked();
  await expect(submit).toBeFocused();
  await submit.click();
  await expect(page.getByText('100%', { exact: true })).toBeVisible();
  await expectWaiting(page);
  expect(submitted.map(({ questionId, answer }) => ({ questionId, answer }))).toEqual([
    { questionId: 101, answer: 0 }, { questionId: 102, answer: 1 },
  ]);
  await expectActivationRequestOnExit(page, t('Барлық тапсырмалар', 'Все задания'), '/quiz');
});

for (const guest of [false, true]) {
  test(`${guest ? 'guest' : 'solo'} game defers the update throughout feedback and until exit`, async ({ page, lang }) => {
    const t = (kk: string, ru: string) => label(lang, kk, ru);
    const submitted = await setup(page, lang);
    await page.goto(guest ? '/quiz/guest/guest-test?from=1&limit=2' : '/quiz/71/game?from=1&limit=2');
    await page.getByRole('checkbox', { name: t('Таймермен ойнау', 'Играть с таймером') }).uncheck();
    await page.getByRole('button', { name: t('Ойынды бастау', 'Начать игру') }).click();
    const answer = page.getByRole('button', { name: t('Жауап беру', 'Ответить'), exact: true });
    await page.getByRole('radio', { name: 'One' }).check();
    await answer.click();
    const advance = page.getByRole('button', { name: t('Келесі сұрақ', 'Следующий вопрос') });
    // Feedback focuses the question heading on the next animation frame.
    await expect(page.getByRole('heading', { name: questions[0].prompt, exact: true })).toBeFocused();
    await expect(advance).toBeEnabled();
    await advance.focus();
    await expect(advance).toBeFocused();
    await installUpdate(page);
    await expectWaiting(page);
    await expect(advance).toBeFocused();
    await expect(page.getByText('Update test feedback')).toBeVisible();
    await advance.click();

    await page.getByRole('radio', { name: 'Three' }).check();
    await answer.click();
    await page.getByRole('button', { name: t('Нәтижені көру', 'Посмотреть результат') }).click();
    await expect(page.getByRole('heading', { name: t('Ойын нәтижесі', 'Результат игры') })).toBeFocused();
    await expectWaiting(page);
    expect(submitted.map(answers => answers.map(({ questionId, answer }) => ({ questionId, answer })))).toEqual([[
      { questionId: 101, answer: 0 }, { questionId: 102, answer: 2 },
    ]]);
    await expectActivationRequestOnExit(page, t('Квизге оралу', 'К квизу'), guest ? '/quiz' : '/quiz/71');
  });
}

const send = (socket: WebSocketRoute, message: LiveMessage) => socket.send(JSON.stringify(message));
const hello = (socket: WebSocketRoute, status: string) =>
  send(socket, { type: 'hello', data: { code, title: quiz.title, status, total: 2, index: 0 } });
function question(socket: WebSocketRoute) {
  const now = Date.now();
  send(socket, { type: 'question', data: { index: 0, total: 2, question: questions[0], deadline: now + 60_000, serverTime: now, timeLimitMs: 60_000 } });
}
const reveal = (socket: WebSocketRoute) => send(socket, {
  type: 'reveal', data: { index: 0, correct: 1, explanation: 'Update test reveal', leaderboard, last: false },
});
const end = (socket: WebSocketRoute) => send(socket, { type: 'ended', data: { reason: 'done', leaderboard } });

test('a live player keeps the selected answer if another tab activates the update', async ({ page, context, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await setup(page, lang);
  await page.addInitScript(() => {
    sessionStorage.setItem('studenthub.quiz.live.player.123456', JSON.stringify({ role: 'player', code: '123456', nickname: 'Player', rejoinKey: 'test' }));
  });
  const commands: unknown[] = [];
  let room!: WebSocketRoute;
  await page.routeWebSocket('**/api/quiz/live/ws**', socket => {
    room = socket;
    hello(socket, 'question');
    question(socket);
    socket.onMessage(message => commands.push(JSON.parse(String(message))));
  });
  await page.goto(`/quiz/live/${code}`);
  const choice = page.getByRole('radio', { name: 'Two' });
  await choice.check();
  const answer = page.getByRole('button', { name: t('Жауап беру', 'Ответить') });
  await answer.focus();
  await installUpdate(page);
  await expectWaiting(page);
  const otherTab = await context.newPage();
  await otherTab.goto(new URL('/offline.html', page.url()).href);
  await otherTab.evaluate(async () => {
    const waiting = (await navigator.serviceWorker.getRegistration())?.waiting;
    if (!waiting) throw new Error('The update must be waiting before another tab activates it');
    waiting.postMessage({ type: 'SKIP_WAITING' });
  });
  await expect.poll(() => controllerVersion(page)).toBe(updateName);
  await expect(answer).toBeFocused();
  await expect(choice).toBeChecked();
  await answer.click();
  await expect.poll(() => commands).toEqual([{ type: 'answer', index: 0, answer: 1 }]);
  reveal(room);
  await expect(page.getByText('Update test reveal')).toBeVisible();
  end(room);
  await expect(page.getByRole('heading', { name: t('Қорытынды орындар', 'Итоговый пьедестал') })).toBeVisible();
  await expect(page.getByText('1. Player')).toBeVisible();
  await expectReloadOnExit(page, t('Квиздерге оралу', 'К квизам'), '/quiz');
  await otherTab.close();
});

test('the live host defers activation from the lobby through reveal and final rankings', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await setup(page, lang);
  await signInFixture(page, lang);
  await page.addInitScript(() => {
    sessionStorage.setItem('studenthub.quiz.host.71', '123456');
    sessionStorage.setItem('studenthub.quiz.live.host.123456', JSON.stringify({ role: 'host', code: '123456' }));
  });
  let room!: WebSocketRoute;
  await page.routeWebSocket('**/api/quiz/live/ws**', socket => {
    room = socket;
    hello(socket, 'lobby');
    send(socket, { type: 'lobby', data: { count: 1, max: 10, players: [{ id: 'player', nickname: 'Player', online: true }] } });
    socket.onMessage(raw => {
      if (JSON.parse(String(raw)).type === 'start') question(socket);
      if (JSON.parse(String(raw)).type === 'next') reveal(socket);
    });
  });
  await page.goto('/quiz/71/host');
  const start = page.getByRole('button', { name: t('Бастау', 'Начать'), exact: true });
  await expect(start).toBeEnabled();
  await start.focus();
  await installUpdate(page);
  await expectWaiting(page);
  await start.click();
  await expect(page.getByRole('heading', { name: questions[0].prompt })).toBeVisible();
  await page.getByRole('button', { name: t('Жауаптарды көрсету', 'Показать ответы') }).click();
  await expect(page.getByText('Update test reveal')).toBeVisible();
  await expectWaiting(page);
  end(room);
  await expect(page.getByText('1. Player')).toBeVisible();
  await expectWaiting(page);
  await expectActivationRequestOnExit(page, t('Квиздерге оралу', 'К квизам'), '/quiz');
});
