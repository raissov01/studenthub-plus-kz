import type { Page, Route } from '@playwright/test';
import { test, expect, onboard, fits, label } from './fixtures';
import { config } from './content';
import type { Lang } from '../src/lib/types';

/* Quiz homework (FEATURE_QUIZHW), polls in starosta announcements and the starosta verifier, against an in-memory
   mock. The Go side (permissions, the deadline edge, attempts under a lock, the report aggregation, notify dedup, no
   answer keys to players) is covered by backend/internal/quiz/homework_test.go, internal/groups/polls_test.go and
   internal/server/verify_starosta_test.go. */

const pad = (n: number) => String(n).padStart(2, '0');
const almaty = (d: Date) => new Date(d.toLocaleString('en-US', { timeZone: 'Asia/Almaty' })); // the app's «today» is Almaty's, the runner's clock is UTC
const ymd = (d: Date) => { const a = almaty(d); return `${a.getFullYear()}-${pad(a.getMonth() + 1)}-${pad(a.getDate())}`; };
const inDays = (n: number) => { const d = new Date(); d.setDate(d.getDate() + n); return ymd(d); };

function mock(lang: Lang) {
  const STAROSTA = { id: 601, name: 'Дана Староста', role: 'student', lang, consentAt: '2026-01-01', isAdult: true, university: 'Сейфуллин университеті', faculty: 'IT' };
  const MEMBER = { ...STAROSTA, id: 602, name: 'Аружан Тест' };
  const quiz = {
    id: 5, title: 'Жасуша биологиясы', description: 'Үй тапсырмасы', subject: 'Биология', visibility: 'private', isDraft: false,
    shareCode: 'Q5SHARE', timePerQuestion: 30, shuffle: false, source: 'manual', questionCount: 2, plays: 0, version: 1,
    createdAt: '2026-11-01T00:00:00Z', updatedAt: '2026-11-01T00:00:00Z', isMine: true,
  };
  const questions = [
    { id: 91, position: 1, type: 'mcq', prompt: 'Жасушаның энергия станциясы?', timeLimit: 30, options: ['Ядро', 'Митохондрия', 'Рибосома'] },
    { id: 92, position: 2, type: 'true_false', prompt: 'Өсімдік жасушасында хлоропласт бар', timeLimit: 30 },
  ];
  const s = {
    user: STAROSTA as typeof STAROSTA,
    hw: null as null | Record<string, unknown>,
    attempts: 0,
    submitted: [] as unknown[],
    created: null as null | Record<string, unknown>,
    broadcasts: [] as Record<string, unknown>[],
    votes: {} as Record<number, number>,
    decided: [] as Record<string, unknown>[],
    requests: [{ id: 41, user_id: 602, name: 'Аружан Тест', note: 'ВТ-21-1, 2 курс', created_at: '2026-11-13T05:00:00Z' }],
    calls: [] as string[],
  };
  const group = () => ({ id: 7, university: 'Сейфуллин университеті', name: 'ВТ-21-1', join_code: 'ABCDEFGH', semester_start: null, role: s.user.id === 601 ? 'starosta' : 'member', members: 2 });
  const hwView = () => ({ ...s.hw!, isOwner: s.user.id === 601, attemptsUsed: s.user.id === 601 ? 0 : s.attempts, bestPercentage: s.user.id === 601 || !s.attempts ? null : 50 });
  const pollView = (b: Record<string, unknown>) => {
    const p = b.poll as { question: string; options: string[]; closes_at: string } | undefined;
    if (!p) return b;
    const mine = s.votes[s.user.id];
    const show = mine != null || s.user.id === 601;
    const counts = p.options.map((_, i) => Object.values(s.votes).filter(v => v === i).length);
    return { ...b, poll: { question: p.question, closes_at: p.closes_at, closed: false, my_vote: mine ?? null,
      total: show ? Object.keys(s.votes).length : null, options: p.options.map((label, i) => ({ idx: i, label, votes: show ? counts[i] : null })) } };
  };
  const handle = async (route: Route) => {
    const req = route.request();
    const p = new URL(req.url()).pathname, m = req.method();
    const body = req.postData() ? req.postDataJSON() : null;
    s.calls.push(`${m} ${p}`);
    if (p === '/api/config') return route.fulfill({ json: { ...config, features: { ...config.features, quiz: true, quizhw: true, groups: true, verify: true } } });
    if (p === '/api/me') return route.fulfill({ json: { user: s.user, needsConsent: false, inboxUnread: 0 } });
    if (p === '/api/me/verification') return route.fulfill({ json: { status: 'none' } });
    if (p === '/api/groups/mine') return route.fulfill({ json: { groups: [group()], entries: [], overrides: [], broadcasts: s.broadcasts.map(pollView), today: ymd(new Date()) } });
    if (p === '/api/groups/7' && m === 'GET') return route.fulfill({ json: { group: group(), entries: [], overrides: [], broadcasts: s.broadcasts.map(pollView), members: s.user.id === 601 ? [] : undefined } });
    if (p === '/api/groups/7/broadcasts' && m === 'POST') {
      const b = { id: 300 + s.broadcasts.length, group_id: 7, body: body.body || body.poll?.question, due_date: null, link_url: null, created_at: new Date().toISOString(),
        poll: body.poll ? { question: body.poll.question, options: body.poll.options, closes_at: `${body.poll.closes_on}T19:00:00Z` } : undefined };
      s.broadcasts.unshift(b);
      return route.fulfill({ status: 201, json: { broadcast: pollView(b) } });
    }
    const vote = /^\/api\/groups\/7\/broadcasts\/(\d+)\/vote$/.exec(p);
    if (vote) {
      if (s.votes[s.user.id] != null) return route.fulfill({ status: 409, json: { error: { code: 'already_voted', message: 'voted' } } });
      s.votes[s.user.id] = body.option;
      return route.fulfill({ json: { broadcast: pollView(s.broadcasts.find(b => b.id === Number(vote[1]))!) } });
    }
    if (p === '/api/groups/7/verifications') {
      return route.fulfill({ json: { can_verify: true, used: s.decided.length, limit: 60, requests: s.requests } });
    }
    const dec = /^\/api\/console\/verifications\/(\d+)$/.exec(p);
    if (dec && m === 'POST') {
      s.decided.push({ id: Number(dec[1]), ...body });
      s.requests = s.requests.filter(r => r.id !== Number(dec[1]));
      return route.fulfill({ json: { ok: true, status: body.approve ? 'verified' : 'rejected' } });
    }
    if (p === '/api/quiz/quizzes/5/play') return route.fulfill({ json: { quiz, questions } });
    if (p === '/api/quiz/quizzes/5/homework' && m === 'POST') {
      s.created = body;
      s.hw = { id: 11, code: 'HWCODE2345', title: quiz.title, subject: body.subject, note: body.note, dueAt: body.dueAt, maxAttempts: body.maxAttempts,
        groupId: body.groupId, groupName: 'ВТ-21-1', questionCount: 2, timePerQuestion: 30, shuffle: false, closed: false, createdAt: new Date().toISOString() };
      return route.fulfill({ status: 201, json: { homework: { ...hwView(), quizId: 5 }, url: 'http://127.0.0.1/quiz/hw/HWCODE2345' } });
    }
    if (p === '/api/quiz/homework/mine') {
      if (!s.hw) return route.fulfill({ json: { assigned: [], created: [] } });
      return route.fulfill({ json: s.user.id === 601 ? { assigned: [], created: [{ ...hwView(), completed: s.attempts ? 1 : 0, assigned: 1 }] } : { assigned: [hwView()], created: [] } });
    }
    if (p === '/api/quiz/hw/HWCODE2345' && m === 'GET') {
      const v = hwView();
      return route.fulfill({ json: { homework: v, questions: !v.isOwner && s.attempts < 2 ? questions : [] } });
    }
    if (p === '/api/quiz/hw/HWCODE2345/attempts' && m === 'POST') {
      s.submitted.push(body);
      s.attempts++;
      // right / wrong only — never a key, an explanation or the given answer
      return route.fulfill({ status: 201, json: { attemptId: 1, score: 1, maxScore: 2, percentage: 50, correctCount: 1, total: 2, attemptsLeft: 2 - s.attempts,
        answers: [{ position: 1, questionId: 91, graded: true, isCorrect: true, credit: 1 }, { position: 2, questionId: 92, graded: true, isCorrect: false, credit: 0 }] } });
    }
    if (p === '/api/quiz/homework/11/report') {
      return route.fulfill({ json: { homework: hwView(), assigned: 1, completed: 1, average: 50, distribution: [0, 0, 1, 0, 0],
        hardest: [{ questionId: 92, position: 2, prompt: 'Өсімдік жасушасында хлоропласт бар', correct: 0, answered: 1, rate: 0 }],
        students: [{ name: 'Аружан Тест', attempts: 1, best: 50, lastAt: new Date().toISOString() }] } });
    }
    return route.fallback();
  };
  return { s, handle, STAROSTA, MEMBER };
}

async function setup(page: Page, lang: Lang) {
  const m = mock(lang);
  await page.route('**/api/**', m.handle);
  return m;
}

test('quiz homework: the starosta assigns a quiz to the group; a member plays it before the deadline, it is in their assignments; the owner reads the report', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const m = await setup(page, lang);
  await onboard(page, lang);

  // the owner's quiz page → «assign as homework» → the group, a deadline, 2 attempts
  await page.goto('/quiz/5');
  await page.getByRole('button', { name: t('Үй тапсырмасы ретінде беру', 'Выдать как домашнее задание') }).click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByLabel(t('Кімге', 'Кому'))).toHaveValue('7');
  await dialog.getByLabel(t('Мерзімі: күні', 'Срок: дата')).fill(inDays(3));
  await dialog.getByLabel(t('Мерзімі: уақыты (Алматы)', 'Срок: время (Алматы)')).fill('18:30');
  await dialog.getByLabel(t('Әрекет саны', 'Число попыток')).fill('2');
  await fits(page);
  await dialog.getByRole('button', { name: t('Тапсырма беру', 'Выдать задание') }).click();
  await expect(dialog.getByText(t('«ВТ-21-1» тобының мүшелеріне хабарлама жіберілді.', 'Участникам группы «ВТ-21-1» отправлено уведомление.'))).toBeVisible();
  expect(m.s.created).toMatchObject({ groupId: 7, maxAttempts: 2, subject: 'Биология', dueAt: `${inDays(3)}T18:30:00+05:00` });

  // a member: the homework tab, then solo play
  m.s.user = m.MEMBER;
  await page.goto('/quiz?tab=homework');
  await expect(page.getByRole('link', { name: /Жасуша биологиясы/ })).toBeVisible();
  await page.goto('/quiz/hw/HWCODE2345');
  await expect(page.getByRole('heading', { name: 'Жасуша биологиясы' })).toBeVisible();
  await expect(page.getByText(t('Әрекет: 0 / 2', 'Попытки: 0 / 2'))).toBeVisible();
  await page.getByRole('button', { name: t('Бастау', 'Начать'), exact: true }).click();
  await page.getByText('Митохондрия').click();
  await page.getByRole('button', { name: t('Келесі', 'Далее'), exact: true }).click();
  await page.getByRole('button', { name: t('Тапсыру', 'Сдать'), exact: true }).click();
  const result = page.locator('section.card', { hasText: t('Нәтиже', 'Результат') });
  await expect(result).toContainText('50%');
  await expect(result).toContainText(t('1-сұрақ', 'Вопрос 1'));
  await expect(result).toContainText(t('дұрыс', 'верно'));
  await expect(result).toContainText(t('қате', 'неверно'));
  expect(m.s.submitted[0]).toMatchObject({ answers: [{ questionId: 91, answer: 1 }, { questionId: 92, answer: null }] });
  await fits(page);

  // it is an assignment on the device (with the subject and the link), marked submitted after the attempt
  const savedTask = () => page.evaluate(uid => {
    const tasks = JSON.parse(localStorage.getItem('studenthub.homework.v1.' + uid) || '[]') as { id: string; status: string; date: string; time: string; link: string }[];
    return tasks.find(d => d.id === 'qhw-11');
  }, m.s.user.id);
  await expect.poll(savedTask).toMatchObject({ status: 'submitted', date: inDays(3), time: '18:30', link: expect.stringMatching(/\/quiz\/hw\/HWCODE2345$/) });
  await page.goto('/calendar');
  await page.getByRole('button', { name: t('Тапсырмалар', 'Задачи'), exact: true }).click();
  await expect(page.locator('details.task-g-done .task-title')).toHaveText(['Жасуша биологиясы']);

  // the owner's report: completed, distribution, hardest questions, who completed
  m.s.user = m.STAROSTA;
  await page.goto('/quiz/homework/11');
  await expect(page.getByText(t('Орындағандар: 1 / 1', 'Выполнили: 1 / 1'))).toBeVisible();
  await expect(page.getByRole('heading', { name: t('Ең қиын сұрақтар', 'Самые трудные вопросы') })).toBeVisible();
  await expect(page.locator('.quiz-hw-hard')).toContainText(t('0% дұрыс (0 / 1)', '0% верно (0 / 1)'));
  await expect(page.locator('.quiz-hw-students')).toContainText('Аружан Тест');
  await fits(page);
});

test('group: a poll in a starosta announcement (vote once, then results) and the starosta confirms a member\'s student status', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const m = await setup(page, lang);
  await onboard(page, lang);

  // the starosta: «Растау сұраулары» → confirm
  await page.goto('/group?id=7');
  const verify = page.locator('#groupVerify');
  await expect(verify).toContainText(t('Растау сұраулары', 'Запросы на подтверждение'));
  await expect(verify).toContainText('0 / 60');
  await verify.getByRole('button', { name: t('Растау', 'Подтвердить'), exact: true }).click();
  await page.getByRole('dialog').getByRole('button', { name: t('Растау', 'Подтвердить'), exact: true }).click();
  await expect.poll(() => m.s.decided).toEqual([{ id: 41, approve: true, reason: '' }]);
  await expect(verify).toContainText('1 / 60');
  await expect(verify).not.toContainText('ВТ-21-1, 2 курс');

  // a poll alone (the question is the announcement)
  await page.locator('#gbPollOn').check();
  await page.locator('#gpQ').fill(t('Консультация қашан?', 'Когда консультация?'));
  await page.locator('#gpO0').fill(t('Сейсенбі', 'Вторник'));
  await page.locator('#gpO1').fill(t('Жұма', 'Пятница'));
  await page.locator('#gpAdd').click();
  await page.locator('#gpO2').fill(t('жұма', 'пятница'));
  await page.getByRole('button', { name: t('Топқа жіберу', 'Отправить группе') }).click();
  await expect(page.locator('#groupBroadcast')).toContainText(t('2–6 әртүрлі нұсқа керек', 'Нужно 2–6 разных вариантов'));
  await page.getByRole('button', { name: t('3-нұсқаны алып тастау', 'Убрать вариант 3') }).click();
  await page.locator('#gpCloses').fill(inDays(2));
  await fits(page);
  await page.getByRole('button', { name: t('Топқа жіберу', 'Отправить группе') }).click();
  await expect(page.locator('#groupNews .group-poll')).toContainText(t('Консультация қашан?', 'Когда консультация?'));
  expect(m.s.broadcasts[0]).toMatchObject({ poll: { options: [t('Сейсенбі', 'Вторник'), t('Жұма', 'Пятница')] } });

  // a member: no totals before voting, one vote, then the results
  m.s.user = m.MEMBER;
  await page.goto('/group?id=7');
  const poll = page.locator('#groupNews .group-poll');
  await expect(poll.locator('progress')).toHaveCount(0);
  await expect(page.locator('#groupVerify')).toHaveCount(0);
  await poll.getByLabel(t('Жұма', 'Пятница')).check();
  await poll.getByRole('button', { name: t('Дауыс беру', 'Проголосовать') }).click();
  await expect(poll.locator('progress')).toHaveCount(2);
  await expect(poll).toContainText(t('сіздің таңдауыңыз', 'ваш выбор'));
  await expect(poll).toContainText('100% (1)');
  expect(m.s.votes).toEqual({ 602: 1 });
  await fits(page);
});
