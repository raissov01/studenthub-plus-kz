import type { Page, Route } from '@playwright/test';
import { test, expect, onboard, fits, label } from './fixtures';
import { config } from './content';
import type { Lang } from '../src/lib/types';

/* «Кампус сұрақтары» (FEATURE_CAMPUS) with every API call mocked: the feed with topic chips and the post of the day,
   a poll vote, the composer with the rule card and the anonymous mode, the unverified reader and the empty feed. */

type Call = { method: string; path: string; body: unknown };

const me = (over: Record<string, unknown> = {}) => ({
  signedIn: true, university: 'KATU', member: true, verified: true, canPost: true, block: '', rulesAccepted: false, recent: 2,
  pinned: { id: 5, title: 'Асхана сенбіде жұмыс істей ме?' }, limits: { postsPerDay: 5, answersPerHour: 10 }, ...over,
});
const post = (over: Record<string, unknown> = {}) => ({
  id: 5, kind: 'question', topic: 'food', title: 'Асхана сенбіде жұмыс істей ме?', body: '', anonymous: true, author: null, status: 'active',
  bestAnswerId: null, answers: 1, score: 4, voted: false, mine: false, editedByMod: false, createdAt: '2026-11-13T05:00:00Z', poll: null, ...over,
});
const poll = (voted: boolean) => ({
  options: [{ idx: 0, label: 'Иә', votes: voted ? 3 : null }, { idx: 1, label: 'Жоқ', votes: voted ? 1 : null }],
  total: voted ? 4 : null, myVote: voted ? 0 : null, closesAt: '2030-11-20T05:00:00Z', closed: false,
});
const pollPost = (voted: boolean) => post({ id: 6, kind: 'poll', topic: 'dorm', title: 'Жатақханада кір жуу бөлмесі керек пе?', author: { name: 'Дана К.' }, anonymous: false, score: 1, answers: 0, poll: poll(voted) });

async function setup(page: Page, lang: Lang, opts: { me?: Record<string, unknown>; empty?: boolean } = {}) {
  await page.route('**/api/config', route => route.fulfill({ json: { ...config, features: { ...config.features, campus: true } } }));
  await page.route('**/api/me', route => route.fulfill({ json: { user: { id: 501, name: 'Аружан Тест', role: 'student', lang, consentAt: '2026-01-01', isAdult: true, university: 'KATU', faculty: 'IT', username: 'aru_test' }, needsConsent: false, inboxUnread: 0 } }));
  const calls: Call[] = [];
  let voted = false;
  let created: Record<string, unknown> | null = null;
  await page.route('**/api/campus/**', async (route: Route) => {
    const req = route.request();
    const url = new URL(req.url());
    const method = req.method(), path = url.pathname;
    calls.push({ method, path: path + url.search, body: req.postData() ? req.postDataJSON() : null });
    if (path === '/api/campus/me') return route.fulfill({ json: me(opts.me) });
    if (method === 'GET' && path === '/api/campus/posts') {
      if (opts.empty) return route.fulfill({ json: { posts: [], pinned: null, topics: {}, total: 0, university: 'KATU' } });
      const topic = url.searchParams.get('topic');
      const all = [post(), pollPost(voted), ...(created ? [created] : [])];
      const list = topic ? all.filter(p => p.topic === topic) : all;
      return route.fulfill({ json: { posts: list, pinned: topic ? null : post(), topics: { food: 1, dorm: 1 }, total: 2, university: 'KATU' } });
    }
    if (method === 'GET' && path === '/api/campus/posts/6') return route.fulfill({ json: { post: pollPost(voted), answers: [] } });
    if (method === 'POST' && path === '/api/campus/posts/6/poll') { voted = true; return route.fulfill({ json: { poll: poll(true) } }); }
    if (method === 'POST' && path === '/api/campus/posts') {
      const b = req.postDataJSON();
      created = post({ id: 9, topic: b.topic, title: b.title, anonymous: b.anonymous, author: null, mine: true, score: 0, answers: 0 });
      return route.fulfill({ status: 201, json: { post: created } });
    }
    if (method === 'GET' && path === '/api/campus/posts/9') return route.fulfill({ json: { post: created, answers: [] } });
    if (method === 'GET' && path === '/api/campus/posts/5') {
      return route.fulfill({ json: { post: post(), answers: [{ id: 11, body: 'Иә, 10:00-ден 15:00-ге дейін.', anonymous: true, author: null, score: 2, voted: false, mine: false, best: false, editedByMod: false, createdAt: '2026-11-13T06:00:00Z' }] } });
    }
    return route.fulfill({ status: 501, json: { error: { code: 'unmocked_campus' } } });
  });
  return { calls };
}

test('campus feed: menu entry, topic chips, post of the day, poll vote', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await setup(page, lang);
  await onboard(page, lang);
  await page.getByRole('button', { name: t('Мәзір', 'Меню'), exact: true }).click();
  await page.getByRole('dialog', { name: t('Мәзір', 'Меню') }).getByRole('button', { name: t('Кампус сұрақтары', 'Вопросы кампуса'), exact: true }).click();
  await expect(page).toHaveURL(/\/campus$/);
  const pinned = page.getByRole('region', { name: t('Күн посты', 'Пост дня') });
  await expect(pinned).toContainText('Асхана сенбіде жұмыс істей ме?');
  await expect(pinned).toContainText(t('Аноним студент', 'Анонимный студент'));
  const topics = page.getByRole('group', { name: t('Тақырыптар', 'Темы') });
  await expect(topics.getByRole('button', { name: t('Жатақхана', 'Общежитие') + ' 1' })).toBeVisible();
  await fits(page);

  await topics.getByRole('button', { name: t('Жатақхана', 'Общежитие') + ' 1' }).click();
  await expect(pinned).toHaveCount(0);
  await expect(page.getByText('Асхана сенбіде жұмыс істей ме?')).toHaveCount(0);
  await page.getByRole('button', { name: /Жатақханада кір жуу бөлмесі керек пе\?/ }).click();
  await expect(page).toHaveURL(/\/campus\?id=6$/);
  await expect(page.getByText('Дана К.')).toBeVisible();
  await page.getByRole('button', { name: 'Иә', exact: true }).click();
  await expect(page.getByText('75%')).toBeVisible();
  await expect(page.getByText('25%')).toBeVisible();
  await expect(page.getByText(t('сіздің таңдауыңыз', 'ваш выбор'), { exact: false })).toBeVisible();
  await fits(page);
});

test('campus composer: the rule card is required, anonymous post shows as «Аноним студент»', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const { calls } = await setup(page, lang);
  await onboard(page, lang);
  await page.goto('/campus');
  await page.getByRole('button', { name: t('Сұрақ қою', 'Задать вопрос'), exact: true }).first().click();
  const sheet = page.getByRole('dialog');
  await expect(sheet.getByText(t('Кампус ережелері', 'Правила кампуса'))).toBeVisible();
  await sheet.getByLabel(t('Тақырып', 'Тема'), { exact: true }).selectOption('teachers');
  await expect(sheet.getByText(t('Оқытушы туралы тек сабақ беру', 'О преподавателе пишите только о преподавании'), { exact: false })).toBeVisible();
  await sheet.getByLabel(t('Тақырыбы', 'Заголовок'), { exact: true }).fill('Мат. анализ дәрістері қай аудиторияда?');
  await sheet.getByLabel(t('Аноним жариялау', 'Опубликовать анонимно')).check();
  await expect(sheet.getByText(t('Модераторлар авторды көреді', 'Модераторы видят автора'), { exact: false })).toBeVisible();
  const publish = sheet.getByRole('button', { name: t('Жариялау', 'Опубликовать'), exact: true });
  await expect(publish).toBeDisabled();
  // contacts are refused before sending
  await sheet.getByLabel(t('Толығырақ (міндетті емес)', 'Подробнее (необязательно)')).fill('жазыңыз @dana_k');
  await expect(sheet.locator('p[role=alert]')).toBeVisible();
  await sheet.getByLabel(t('Толығырақ (міндетті емес)', 'Подробнее (необязательно)')).fill('');
  await sheet.getByLabel(t('Ережелермен келісемін', 'Согласен с правилами')).check();
  await fits(page);
  await publish.click();
  await expect(page).toHaveURL(/\/campus\?id=9$/);
  await expect(page.getByRole('heading', { name: 'Мат. анализ дәрістері қай аудиторияда?' })).toBeVisible();
  await expect(page.getByText(t('Аноним студент', 'Анонимный студент'))).toBeVisible();
  const sent = calls.find(c => c.method === 'POST' && c.path === '/api/campus/posts')!.body as Record<string, unknown>;
  expect(sent).toMatchObject({ kind: 'question', topic: 'teachers', title: 'Мат. анализ дәрістері қай аудиторияда?', anonymous: true, rules: true, body: '' });
});

test('campus: an unverified student reads but gets the verify note instead of the composer', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const { calls } = await setup(page, lang, { me: { verified: false, canPost: false, block: 'unverified' } });
  await onboard(page, lang);
  await page.goto('/campus');
  await expect(page.getByText(t('Жазу үшін студент мәртебесін растаңыз', 'Чтобы писать, подтвердите статус студента'), { exact: false })).toBeVisible();
  await expect(page.getByRole('button', { name: t('Сұрақ қою', 'Задать вопрос'), exact: true })).toHaveCount(0);
  await page.goto('/campus?id=5');
  await expect(page.getByText('Иә, 10:00-ден 15:00-ге дейін.')).toBeVisible();
  await expect(page.getByLabel(t('Сіздің жауабыңыз', 'Ваш ответ'))).toHaveCount(0);
  await expect(page.getByText(t('Жазу үшін студент мәртебесін растаңыз', 'Чтобы писать, подтвердите статус студента'), { exact: false })).toBeVisible();
  expect(calls.filter(c => c.method !== 'GET')).toHaveLength(0);
  await fits(page);
});

test('campus: an empty feed invites the first question', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await setup(page, lang, { empty: true, me: { recent: 0, pinned: null } });
  await onboard(page, lang);
  await page.goto('/campus');
  await expect(page.getByText(t('Әзірге ешкім сұрамады', 'Пока никто не спрашивал'), { exact: false })).toBeVisible();
  await page.getByRole('button', { name: t('Бірінші сұрақты қою', 'Задать первый вопрос'), exact: true }).click();
  await expect(page.getByRole('dialog').getByText(t('Жаңа жазба', 'Новая запись'))).toBeVisible();
  await fits(page);
});
