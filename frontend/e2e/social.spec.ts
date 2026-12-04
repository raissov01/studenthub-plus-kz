import type { Page, Route } from '@playwright/test';
import { test, expect, onboard, fits, label, openFromHub } from './fixtures';
import { config } from './content';
import type { Lang } from '../src/lib/types';

/* «Студент ағыны» (docs/api/social.md) with every /api/social call mocked by route interception: the menu entry only
   while the API answers, the feed in both A/B reaction variants (▲▼ votes, ♥ likes) with optimistic updates and the
   next cursor page, a post with its threaded comments (collapse, reply), the composer's checks and the moderation note,
   hiding a channel (undo, the hidden list), a merged duplicate («Тағы N арнада») and a muted student's comment. */

type Call = { method: string; path: string; body: unknown };
const ymd = (days: number) => new Date(Date.now() + 5 * 3600_000 + days * 86_400_000).toISOString().slice(0, 10);
const ago = (min: number) => new Date(Date.now() - min * 60_000).toISOString();

const TOPICS = [
  { slug: 'grants', title_kk: 'Гранттар', title_ru: 'Гранты', icon: 'award', followed: false, post_count: 12 },
  { slug: 'qa', title_kk: 'Сұрақ-жауап', title_ru: 'Вопросы', icon: 'qa', followed: false, post_count: 3 },
];
const channel = { type: 'channel', name: 'StudyGrants', handle: 'studygrants', avatar_url: 'https://cdn.example.org/a.png', verified: true };
const student = { type: 'user', name: 'Дана К.', handle: null, avatar_url: null, verified: false };
const my = (over: Record<string, unknown> = {}) => ({ vote: 0, liked: false, saved: false, is_author: false, ...over });
const P1 = () => ({
  id: 'p1', kind: 'channel', author: channel, topic: { slug: 'grants', title_kk: 'Гранттар', title_ru: 'Гранты' }, title: 'DAAD магистратура гранты',
  body: 'Германияда тегін магистратура. Толығы: https://daad.de/kz', images: [{ url: '/icons/icon-192.png', w: 192, h: 192 }],
  link: { url: 'https://daad.de/kz', title: 'DAAD Kazakhstan', domain: 'daad.de' }, source_url: 'https://t.me/studygrants/7673', deadline: ymd(5),
  created_at: ago(90), counts: { up: 10, down: 2, likes: 7, comments: 3 }, my: my(), status: 'published',
  also_in: [{ name: 'GrantsKZ', handle: 'grantskz', url: 'https://t.me/grantskz/12' }],
});
const P2 = () => ({
  id: 'p2', kind: 'student', author: student, topic: { slug: 'qa', title_kk: 'Сұрақ-жауап', title_ru: 'Вопросы' }, title: null,
  body: 'IELTS-ке қалай дайындалдыңыздар? Кеңес беріңіздерші.', images: [], link: null, source_url: null, deadline: null,
  created_at: ago(5), counts: { up: 1, down: 0, likes: 2, comments: 0 }, my: my(), status: 'published',
});
const P3 = () => ({ ...P2(), id: 'p3', body: 'Екінші беттегі жазба: стипендия туралы сұрақ.', created_at: ago(600) });
const comment = (id: string, parent: string | null, body: string, depth = 0) => ({
  id, post_id: 'p1', parent_id: parent, depth, author: { ...student, name: id === 'c1' ? 'Айбек' : 'Дана К.' }, body, created_at: ago(30),
  counts: { up: 2, down: 0, likes: 1 }, my: { vote: 0, liked: false, is_author: false }, status: 'published',
});

const WHY = { code: 'follow_topic', text_kk: 'сен «Гранттар» тақырыбына жазылғансың', text_ru: 'вы подписаны на тему «Гранты»' };
const REC_SESSION = '11111111-1111-4111-8111-111111111111';

async function setup(page: Page, lang: Lang, variant: 'votes' | 'likes', opts: { off?: boolean; switchOff?: boolean; rec?: boolean; readOnly?: boolean } = {}) {
  // `features.social_feed` of /api/config is the first switch (docs/api/social.md, Deviation 1); `socialWrite` the kill switch
  await page.route('**/api/config', route => route.fulfill({ json: { ...config, socialWrite: !opts.readOnly, features: { ...config.features, social_feed: !opts.switchOff, social_rec: !!opts.rec } } }));
  await page.route('**/api/me', route => route.fulfill({ json: { user: { id: 501, name: 'Аружан Тест', role: 'student', lang, consentAt: '2026-01-01', isAdult: true, university: 'KATU', faculty: 'IT', username: 'aru_test' }, needsConsent: false, inboxUnread: 0 } }));
  const calls: Call[] = [];
  const posts: Record<string, ReturnType<typeof P1> | ReturnType<typeof P2>> = { p1: P1(), p2: P2(), p3: P3() };
  const comments = [comment('c1', null, 'Мен былтыр тапсырдым, сұраңыз.'), comment('c2', 'c1', 'Мотивациялық хатты қалай жаздыңыз?', 1)];
  let mutes: unknown[] = [];
  await page.route('**/api/social/**', async (route: Route) => {
    const req = route.request();
    const url = new URL(req.url());
    const method = req.method(), path = url.pathname;
    const body = req.postData() ? req.postDataJSON() : null;
    calls.push({ method, path: path + url.search, body });
    if (opts.off) return route.fulfill({ status: 404, json: { error: { code: 'not_found', message: 'not found' } } });
    if (path === '/api/social/topics') return route.fulfill({ json: { topics: TOPICS } });
    if (/^\/api\/social\/topics\/[a-z]+\/follow$/.test(path)) return route.fulfill({ json: { followed: method === 'POST' } });
    if (path === '/api/social/feed') {
      const cursor = url.searchParams.get('cursor');
      if (cursor === 'c2') return route.fulfill({ json: { posts: [posts.p3], next_cursor: null, reaction_variant: variant } });
      const topic = url.searchParams.get('topic');
      // «Сен үшін» (docs/SOCIAL_REC.md): the server's ranking with its reason and the session the impressions go under
      if (topic === 'foryou') return route.fulfill({ json: { posts: [{ ...posts.p1, why: WHY }, posts.p2], next_cursor: null, reaction_variant: variant, personalized: true, session_id: REC_SESSION } });
      const list = [posts.p1, posts.p2].filter(p => topic === 'all' || topic === 'following' || p.topic.slug === topic);
      return route.fulfill({ json: { posts: list, next_cursor: topic === 'all' ? 'c2' : null, reaction_variant: variant } });
    }
    if (path === '/api/social/impressions') return route.fulfill({ status: 204, body: '' });
    const m = path.match(/^\/api\/social\/posts\/(p\d)(\/.*)?$/);
    if (m) {
      const p = posts[m[1]];
      if (method === 'GET' && !m[2]) return route.fulfill({ json: { post: p, reaction_variant: variant } });
      if (m[2] === '/vote') { p.my = { ...p.my, vote: body.value }; p.counts = { ...p.counts, up: 10 + (body.value === 1 ? 1 : 0), down: 2 + (body.value === -1 ? 1 : 0) }; return route.fulfill({ json: { counts: p.counts, my: p.my } }); }
      if (m[2] === '/like') { p.my = { ...p.my, liked: body.liked }; p.counts = { ...p.counts, likes: P1().counts.likes + (body.liked ? 1 : 0) }; return route.fulfill({ json: { counts: p.counts, my: p.my } }); }
      if (m[2] === '/hide') return route.fulfill({ json: { hidden: method === 'POST' } });
      if (m[2] === '/save') { p.my = { ...p.my, saved: body.saved }; return route.fulfill({ json: { counts: p.counts, my: p.my } }); }
      if (m[2]?.startsWith('/comments') && method === 'GET') return route.fulfill({ json: { comments, reaction_variant: variant } });
      if (m[2] === '/comments' && method === 'POST') {
        const c = { ...comment('c' + (comments.length + 1), body.parent_id ?? null, body.body), author: { ...student, name: 'Аружан Тест' }, my: { vote: 0, liked: false, is_author: true } };
        comments.push(c);
        return route.fulfill({ status: 201, json: { comment: c } });
      }
    }
    if (path === '/api/social/mutes') {
      if (method === 'GET') return route.fulfill({ json: { mutes } });
      if (method === 'POST') {
        const m = { id: '7', type: 'channel', name: 'StudyGrants', handle: 'studygrants', avatar_url: null, created_at: ago(0) };
        mutes = [m];
        return route.fulfill({ status: 201, json: { mute: m } });
      }
      if (method === 'DELETE') { mutes = []; return route.fulfill({ status: 204, body: '' }); }
    }
    if (path === '/api/social/posts' && method === 'POST') {
      const p = { ...P2(), id: 'p9', topic: { slug: body.topic, title_kk: 'Сұрақ-жауап', title_ru: 'Вопросы' }, body: body.body, author: { ...student, name: 'Аружан Тест' }, my: my({ is_author: true }), status: 'pending' };
      return route.fulfill({ status: 201, json: { post: p } });
    }
    return route.fulfill({ status: 501, json: { error: { code: 'unmocked_social' } } });
  });
  return { calls };
}

/** the notification settings of Параметрлер (components/views/notify.tsx), with the feed's category on */
async function notifyPrefs(page: Page) {
  await page.route('**/api/me/notifications', route => route.fulfill({ json: { prefs: {
    categories: { deadlines: true, digest: true, events: true, mentors: true, market: true, jobs: true, community: true, moderation: true, groups: true, grades: true, social: true },
    quietHours: { enabled: false, start: '22:00', end: '08:00', timezone: 'Asia/Almaty' }, dailyCap: 3, locked: [] } } }));
}

test('social feed, «votes» variant: menu entry, cards, optimistic ▲, topic chip, next page', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const { calls } = await setup(page, lang, 'votes');
  await onboard(page, lang);
  await openFromHub(page, 'campus-life', t('Студент ағыны', 'Студенческая лента'));
  await expect(page).toHaveURL(/\/feed$/);

  const card = page.locator('article.sf-card').filter({ hasText: 'DAAD магистратура гранты' });
  await expect(card).toBeVisible();
  await expect(card.getByRole('img', { name: t('Расталған арна', 'Проверенный канал') })).toBeVisible();
  await expect(card.locator('.sf-deadline')).toContainText(t('5 күн қалды', 'осталось 5 дн.'));
  await expect(card.getByRole('link', { name: 't.me/studygrants/7673' })).toHaveAttribute('href', 'https://t.me/studygrants/7673');
  await expect(card.locator('.sf-body a[href="https://daad.de/kz"]')).toBeVisible();
  await expect(card.locator('.sf-linkcard')).toContainText('DAAD Kazakhstan');
  await expect(card.locator('.sf-imgs img')).toHaveCount(1);
  // the channel avatar is on another origin (CSP img-src 'self'): its letter is shown instead
  await expect(card.locator('img.sf-ava')).toHaveCount(0);
  await expect(page.getByRole('button', { name: t('Ұнату, 7', 'Нравится, 7') })).toHaveCount(0);

  const up = card.getByRole('button', { name: t('Жоғары дауыс', 'Голос за') });
  await expect(up).toHaveAttribute('aria-pressed', 'false');
  await expect(card.locator('.sf-score')).toHaveText('8');
  await up.click();
  await expect(up).toHaveAttribute('aria-pressed', 'true');
  await expect(card.locator('.sf-score')).toHaveText('9');
  expect(calls.find(c => c.path === '/api/social/posts/p1/vote')?.body).toEqual({ value: 1 });
  await card.getByRole('button', { name: t('Сақтау', 'Сохранить') }).click();
  await expect(card.getByRole('button', { name: t('Сақталғаннан алу', 'Убрать из сохранённых') })).toHaveAttribute('aria-pressed', 'true');
  await fits(page);

  // the next cursor page comes in at the end of the list (on a short list it loads as soon as the end is near)
  await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
  await expect(page.getByText('Екінші беттегі жазба')).toBeVisible();
  await expect(page.getByRole('button', { name: t('Тағы көрсету', 'Показать ещё') })).toHaveCount(0);
  expect(calls.some(c => c.path.includes('cursor=c2'))).toBe(true);

  // a topic chip filters, and its bar follows the topic
  await page.getByRole('group', { name: t('Тақырыптар', 'Темы') }).getByRole('button', { name: t('Сұрақ-жауап', 'Вопросы') }).click();
  await expect(card).toHaveCount(0);
  await page.getByRole('button', { name: t('Жазылу', 'Подписаться') }).click();
  await expect(page.getByRole('button', { name: t('Жазылдыңыз', 'Вы подписаны') })).toHaveAttribute('aria-pressed', 'true');
  expect(calls.some(c => c.method === 'POST' && c.path === '/api/social/topics/qa/follow')).toBe(true);

  // «Үздік» asks for a period
  await page.getByRole('button', { name: t('Үздік', 'Лучшее') }).click();
  await expect(page.getByLabel(t('Кезең', 'Период'))).toBeVisible();
  await expect.poll(() => calls.some(c => c.path.includes('sort=top&period=week'))).toBe(true);
});

test('social feed, «likes» variant: ♥ with an optimistic count, no vote arrows', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const { calls } = await setup(page, lang, 'likes');
  await onboard(page, lang);
  await page.goto('/feed');
  const card = page.locator('article.sf-card').filter({ hasText: 'DAAD магистратура гранты' });
  await expect(card).toBeVisible();
  await expect(card.getByRole('button', { name: t('Жоғары дауыс', 'Голос за') })).toHaveCount(0);
  const heart = card.getByRole('button', { name: t('Ұнату, 7', 'Нравится, 7') });
  await expect(heart).toHaveAttribute('aria-pressed', 'false');
  await heart.click();
  await expect(card.getByRole('button', { name: t('Ұнату, 8', 'Нравится, 8') })).toHaveAttribute('aria-pressed', 'true');
  expect(calls.find(c => c.path === '/api/social/posts/p1/like')?.body).toEqual({ liked: true });
  await fits(page);
});

test('social post: threaded comments collapse, a reply and a new comment are sent', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const { calls } = await setup(page, lang, 'votes');
  await onboard(page, lang);
  await page.goto('/feed');
  await page.locator('article.sf-card').filter({ hasText: 'DAAD магистратура гранты' }).getByRole('link', { name: 'DAAD магистратура гранты' }).click();
  await expect(page).toHaveURL(/\/feed\?id=p1$/);
  await expect(page.getByRole('heading', { level: 1, name: 'DAAD магистратура гранты' })).toBeVisible();

  const thread = page.locator('.sf-thread');
  await expect(thread.getByText('Мен былтыр тапсырдым, сұраңыз.')).toBeVisible();
  const reply = thread.getByText('Мотивациялық хатты қалай жаздыңыз?');
  await expect(reply).toBeVisible();
  const toggle = thread.getByRole('button', { name: t('Жауаптарды жасыру (1)', 'Скрыть ответы (1)') });
  await expect(toggle).toHaveAttribute('aria-expanded', 'true');
  await toggle.click();
  await expect(reply).toHaveCount(0);
  await thread.getByRole('button', { name: t('1 жауапты көрсету', 'Показать ответы (1)') }).click();
  await expect(reply).toBeVisible();

  // a reply under the first comment
  await thread.locator('.sf-comment.d0 > article').getByRole('button', { name: t('Жауап беру', 'Ответить') }).first().click();
  await page.locator('#sfReply-c1').fill('Рақмет, сұрайын!');
  await page.locator('.sf-thread form').getByRole('button', { name: t('Жауап беру', 'Ответить') }).click();
  await expect(thread.getByText('Рақмет, сұрайын!')).toBeVisible();
  expect(calls.find(c => c.method === 'POST' && c.path === '/api/social/posts/p1/comments')?.body).toEqual({ body: 'Рақмет, сұрайын!', parent_id: 'c1' });

  // a new top-level comment
  await page.locator('#sfCommentBox').fill('Мерзімі қашан аяқталады?');
  await page.locator('.sf-comments > form').getByRole('button', { name: t('Жіберу', 'Отправить') }).click();
  await expect(thread.getByText('Мерзімі қашан аяқталады?')).toBeVisible();
  expect(calls.filter(c => c.method === 'POST' && c.path === '/api/social/posts/p1/comments').at(-1)?.body).toEqual({ body: 'Мерзімі қашан аяқталады?' });
  await expect(page.getByRole('heading', { name: t('Пікірлер (5)', 'Комментарии (5)') })).toBeVisible();
  await fits(page);
});

test('social composer: topic, body length and link are checked; a flagged post shows «модерацияда»', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const { calls } = await setup(page, lang, 'likes');
  await onboard(page, lang);
  await page.goto('/feed');
  await page.getByRole('button', { name: t('Пост жазу', 'Написать пост') }).first().click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByRole('heading', { name: t('Жаңа пост', 'Новый пост') })).toBeVisible();
  const publish = dialog.getByRole('button', { name: t('Жариялау', 'Опубликовать') });

  await publish.click();
  await expect(dialog.getByText(t('Тақырыпты таңдаңыз', 'Выберите тему'))).toBeVisible();
  await expect(dialog.getByText(t('Мәтін кемінде 10 таңба болсын', 'Текст не короче 10 символов'))).toBeVisible();
  await dialog.getByLabel(t('Тақырып', 'Тема'), { exact: true }).selectOption('qa');
  await dialog.getByLabel(t('Мәтін', 'Текст'), { exact: true }).fill('Қысқа');
  await dialog.getByLabel(t('Сілтеме (міндетті емес)', 'Ссылка (необязательно)')).fill('daad.de');
  await expect(dialog.getByText(t('Сілтеме https:// деп басталып, кодталған түрі 500 таңбадан аспауы керек (кирилл әріптері ұзартады)', 'Ссылка должна начинаться с https://, а в закодированном виде быть не длиннее 500 символов (кириллица удлиняет)'))).toBeVisible();
  await publish.click();
  expect(calls.some(c => c.method === 'POST' && c.path === '/api/social/posts')).toBe(false);

  await dialog.getByLabel(t('Мәтін', 'Текст'), { exact: true }).fill('Кім IELTS-ке бірге дайындалғысы келеді?');
  await dialog.getByLabel(t('Сілтеме (міндетті емес)', 'Ссылка (необязательно)')).fill('');
  await publish.click();
  await expect(dialog.getByRole('heading', { name: t('Жазба модерацияда', 'Запись на модерации') })).toBeVisible();
  expect(calls.find(c => c.method === 'POST' && c.path === '/api/social/posts')?.body).toEqual({ topic: 'qa', body: 'Кім IELTS-ке бірге дайындалғысы келеді?' });
  await dialog.getByRole('button', { name: t('Түсінікті', 'Понятно') }).click();
  const mine = page.locator('article.sf-card').filter({ hasText: 'Кім IELTS-ке бірге дайындалғысы келеді?' });
  await expect(mine.getByText(t('Модерацияда', 'На модерации'))).toBeVisible();
});

test('social feed off (404): no menu entry, /feed is the neutral not-found screen', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await setup(page, lang, 'votes', { off: true });
  await onboard(page, lang);
  await page.goto('/campus-life');
  await expect(page.locator('.hub .hub-sec').first()).toBeVisible();
  await expect(page.locator('.hub').getByText(t('Студент ағыны', 'Студенческая лента'))).toHaveCount(0);
  await page.goto('/feed');
  await expect(page.getByRole('heading', { name: t('Мұндай бет жоқ.', 'Такой страницы нет.') })).toBeVisible();
});

test('social switch off in /api/config: no /api/social request anywhere, /feed is not found', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const { calls } = await setup(page, lang, 'votes', { switchOff: true });
  await notifyPrefs(page);
  const asked: string[] = [];
  page.on('request', r => { const p = new URL(r.url()).pathname; if (p.startsWith('/api/social')) asked.push(p); });
  await onboard(page, lang);
  for (const path of ['/campus-life', '/all', '/search', '/settings']) {
    await page.goto(path);
    await expect(page.locator('main#main')).toBeVisible();
    await page.waitForTimeout(300);
  }
  // Параметрлер → Хабарламалар: no row for the feed's replies
  await expect(page.locator('#notify-settings')).toContainText(t('Тыныш уақыт', 'Тихие часы'));
  await expect(page.locator('#notify-settings')).not.toContainText(t('Студент ағыны: жауаптар', 'Студенческая лента: ответы'));
  await page.goto('/feed');
  await expect(page.getByRole('heading', { name: t('Мұндай бет жоқ.', 'Такой страницы нет.') })).toBeVisible();
  expect(asked).toEqual([]);
  expect(calls).toEqual([]);
});

test('social switch on, the account outside the preview (probe 404): Параметрлер asks /api/social nothing and shows no feed rows', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await setup(page, lang, 'votes', { off: true, rec: true });
  await notifyPrefs(page);
  await onboard(page, lang);
  // a fresh tab: no answer of the probe is cached, so a request would show here
  await page.evaluate(() => sessionStorage.clear());
  const asked: string[] = [];
  page.on('request', r => { const p = new URL(r.url()).pathname; if (p.startsWith('/api/social')) asked.push(p); });
  await page.goto('/settings');
  await expect(page.locator('#notify-settings')).toContainText(t('Тыныш уақыт', 'Тихие часы'));
  await page.waitForTimeout(500);
  await expect(page.locator('#notify-settings')).not.toContainText(t('Студент ағыны: жауаптар', 'Студенческая лента: ответы'));
  await expect(page.getByText(t('Жекелендірілген ұсыныстар', 'Персональные рекомендации'))).toHaveCount(0);
  expect(asked).toEqual([]);
});

test('social open to the account: after the feed answered, Параметрлер shows the replies row', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await setup(page, lang, 'votes');
  await notifyPrefs(page);
  await onboard(page, lang);
  await page.goto('/feed');
  await expect(page.locator('article.sf-card').first()).toBeVisible();
  await page.goto('/settings');
  await expect(page.locator('#notify-settings')).toContainText(t('Студент ағыны: жауаптар', 'Студенческая лента: ответы'));
});

test('social kill switch (socialWrite false): counts without buttons, no vote in a poll, no composer', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await setup(page, lang, 'votes', { readOnly: true });
  const poll = { ...P2(), id: 'p4', body: 'Кітапханаға қай уақытта барған ыңғайлы?',
    poll: { options: [{ id: 1, text: 'Таңертең', votes: null }, { id: 2, text: 'Кешке', votes: null }], total: null, closes_at: new Date(Date.now() + 86_400_000).toISOString(), closed: false, my_choice: null } };
  await page.route(u => u.pathname === '/api/social/feed', route => route.fulfill({ json: { posts: [P1(), poll], next_cursor: null, reaction_variant: 'votes' } }));
  await onboard(page, lang);
  await page.goto('/feed');
  await expect(page.locator('.sf-paused')).toBeVisible();
  await expect(page.getByRole('button', { name: t('Пост жазу', 'Написать пост') })).toHaveCount(0);
  const card = page.locator('article.sf-card').filter({ hasText: 'DAAD магистратура гранты' });
  await expect(card.locator('.sf-score')).toHaveText('8');
  await expect(card.getByRole('button', { name: t('Жоғары дауыс', 'Голос за') })).toHaveCount(0);
  const pc = page.locator('article.sf-card').filter({ hasText: 'Кітапханаға қай уақытта барған ыңғайлы?' });
  await expect(pc.getByRole('radio')).toHaveCount(2);
  await expect(pc.getByRole('button', { name: t('Дауыс беру', 'Проголосовать'), exact: true })).toHaveCount(0);
});

test('social «Сен үшін» answering 404 (personalization switched off meanwhile): the common feed, not the not-found screen', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await setup(page, lang, 'votes', { rec: true });
  await page.route(u => u.pathname === '/api/social/feed' && u.searchParams.get('topic') === 'foryou', route => route.fulfill({ status: 404, json: { error: { code: 'not_found', message: 'not found' } } }));
  await onboard(page, lang);
  await page.goto('/feed');
  await expect(page.getByRole('group', { name: t('Лента', 'Лента') }).getByRole('button', { name: t('Ортақ', 'Общая') })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('article.sf-card').filter({ hasText: 'DAAD магистратура гранты' })).toBeVisible();
  await expect(page.getByRole('heading', { name: t('Мұндай бет жоқ.', 'Такой страницы нет.') })).toHaveCount(0);
});

test('social: a failed reaction puts the count back; a failed next page does not load again by itself', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const { calls } = await setup(page, lang, 'votes');
  await page.route('**/api/social/posts/p1/vote', route => route.fulfill({ status: 500, json: { error: { code: 'internal', message: 'x' } } }));
  let pageCalls = 0;
  await page.route(u => u.pathname === '/api/social/feed' && u.searchParams.get('cursor') === 'c2', route => { pageCalls++; return route.fulfill({ status: 500, json: { error: { code: 'internal', message: 'x' } } }); });
  await onboard(page, lang);
  await page.goto('/feed');
  const card = page.locator('article.sf-card').filter({ hasText: 'DAAD магистратура гранты' });
  await expect(card.locator('.sf-score')).toHaveText('8');
  await card.getByRole('button', { name: t('Жоғары дауыс', 'Голос за') }).click();
  await expect(card.locator('.sf-score')).toHaveText('8');
  await expect(card.getByRole('button', { name: t('Жоғары дауыс', 'Голос за') })).toHaveAttribute('aria-pressed', 'false');

  await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
  const more = page.getByRole('button', { name: t('Тағы көрсету', 'Показать ещё') });
  await expect(more).toBeEnabled();
  await expect.poll(() => pageCalls).toBe(1);
  await page.waitForTimeout(1500);
  expect(pageCalls).toBe(1);
  await more.click();
  await expect.poll(() => pageCalls).toBe(2);
  expect(calls.some(c => c.path.includes('limit=1'))).toBe(false);
});

test('social: post text with markup stays text, links carry the UGC rel, an unsafe link is not rendered', async ({ page, lang }) => {
  await setup(page, lang, 'likes');
  const evil = {
    ...P2(), id: 'p7', body: '<script>window.__x=1</script> javascript:alert(1) https://ok.kz/a',
    link: { url: 'javascript:alert(1)', title: 'Жалған', domain: 'evil' }, kind: 'channel', author: channel, source_url: 'javascript:alert(2)',
  };
  await page.route(u => u.pathname === '/api/social/feed', route => route.fulfill({ json: { posts: [evil], next_cursor: null, reaction_variant: 'likes' } }));
  await onboard(page, lang);
  await page.goto('/feed');
  const card = page.locator('article.sf-card').first();
  await expect(card.locator('.sf-body')).toContainText('<script>window.__x=1</script> javascript:alert(1)');
  expect(await page.evaluate(() => (window as unknown as { __x?: number }).__x)).toBeUndefined();
  await expect(card.locator('.sf-body a')).toHaveCount(1);
  await expect(card.locator('.sf-body a')).toHaveAttribute('rel', 'noopener noreferrer nofollow ugc');
  await expect(card.locator('.sf-linkcard')).toHaveCount(0);
  await expect(card.locator('.sf-source')).toHaveCount(0);
  await expect(card.locator('a[href^="javascript:"]')).toHaveCount(0);
});

test('social composer: the daily limit and a missing consent say so in words', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await setup(page, lang, 'likes');
  let answer = { status: 429, code: 'daily_limit' };
  await page.route('**/api/social/posts', route => route.request().method() === 'POST'
    ? route.fulfill({ status: answer.status, json: { error: { code: answer.code, message: 'server text' } } }) : route.fallback());
  await onboard(page, lang);
  await page.goto('/feed');
  await page.getByRole('button', { name: t('Пост жазу', 'Написать пост') }).first().click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel(t('Тақырып', 'Тема'), { exact: true }).selectOption('qa');
  await dialog.getByLabel(t('Мәтін', 'Текст'), { exact: true }).fill('Күндік шекті тексеретін жазба');
  await dialog.getByRole('button', { name: t('Жариялау', 'Опубликовать') }).click();
  await expect(dialog.getByText(t('Бүгінгі пост шегіне жеттіңіз. Ертең тағы жаза аласыз.', 'Лимит постов на сегодня исчерпан. Завтра можно написать снова.'))).toBeVisible();
  answer = { status: 403, code: 'consent_required' };
  await dialog.getByRole('button', { name: t('Жариялау', 'Опубликовать') }).click();
  await expect(page.getByRole('dialog').getByRole('heading', { name: t('Аккаунт және деректеріңіз', 'Аккаунт и ваши данные') })).toBeVisible();
});

test('social: hide a channel with undo, the hidden list, a merged post, a muted comment collapsed', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const { calls } = await setup(page, lang, 'votes');
  await onboard(page, lang);
  await page.goto('/feed');
  const card = page.locator('article.sf-card').filter({ hasText: 'DAAD магистратура гранты' });
  await expect(card).toHaveCount(1);

  // the same opportunity from another channel
  await card.getByRole('button', { name: t('Тағы 1 арнада', 'Ещё в каналах: 1') }).click();
  await expect(card.getByRole('link', { name: 'GrantsKZ' })).toHaveAttribute('href', 'https://t.me/grantskz/12');

  // hide the channel, then undo from the toast
  const hide = async () => {
    await card.getByRole('button', { name: t('Тағы әрекеттер', 'Ещё действия') }).click();
    await page.getByRole('dialog').getByRole('button', { name: t('Бұл арнаны жасыру', 'Скрыть канал') }).click();
    await expect(card).toHaveCount(0);
  };
  await hide();
  expect(calls.filter(c => c.method === 'POST' && c.path === '/api/social/mutes').map(c => c.body)).toEqual([{ post_id: 'p1' }]);
  await page.locator('.toast').getByRole('button', { name: t('Қайтару', 'Вернуть') }).click();
  await expect(card).toHaveCount(1);
  expect(calls.filter(c => c.method === 'DELETE' && c.path === '/api/social/mutes').map(c => c.body)).toEqual([{ id: '7' }]);

  // hide again and bring it back from «Жасырылғандар»
  await hide();
  await page.getByRole('button', { name: t('Жасырылғандар', 'Скрытые') }).click();
  const sheet = page.getByRole('dialog');
  await expect(sheet.getByText('StudyGrants')).toBeVisible();
  await sheet.getByRole('button', { name: t('StudyGrants — қайтару', 'StudyGrants — вернуть') }).click();
  await expect(sheet.getByText(t('Жасырылған арна не пайдаланушы жоқ. Оны жазбаның ⋯ мәзірінен жасауға болады.', 'Скрытых каналов и пользователей нет. Скрыть можно в меню ⋯ у записи.'))).toBeVisible();
  await sheet.getByRole('button', { name: t('Жабу', 'Закрыть') }).click();
  await expect(card).toHaveCount(1);

  // a muted student's comment is collapsed until opened
  await page.route(u => u.pathname === '/api/social/posts/p1/comments', route => route.request().method() !== 'GET' ? route.fallback() : route.fulfill({ json: {
    comments: [{ ...comment('c5', null, 'Жасырылған студенттің пікірі'), muted: true }, comment('c6', null, 'Ашық пікір')], reaction_variant: 'votes',
  } }));
  await page.goto('/feed?id=p1');
  const thread = page.locator('.sf-thread');
  await expect(thread.getByText('Ашық пікір')).toBeVisible();
  await expect(thread.getByText(t('Жасырылған пайдаланушы', 'Скрытый пользователь'))).toBeVisible();
  await expect(thread.getByText('Жасырылған студенттің пікірі')).toHaveCount(0);
  await thread.getByRole('button', { name: t('Көрсету', 'Показать'), exact: true }).click();
  await expect(thread.getByText('Жасырылған студенттің пікірі')).toBeVisible();
});

test('social poll: a radio group (arrow keys) and a final vote show the results; a closed poll shows the final ones; the composer adds a poll', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const { calls } = await setup(page, lang, 'votes');
  const opts = (votes: (number | null)[]) => ['Таңертең', 'Кешке', 'Түнде'].map((text, i) => ({ id: i + 1, text, votes: votes[i] }));
  const open = { ...P2(), id: 'p4', body: 'Кітапханаға қай уақытта барған ыңғайлы?',
    poll: { options: opts([null, null, null]), total: null, closes_at: new Date(Date.now() + 3 * 86_400_000 + 3_600_000).toISOString(), closed: false, my_choice: null } };
  const closed = { ...P2(), id: 'p5', body: 'Жатақхана ма, пәтер ме?',
    poll: { options: [{ id: 7, text: 'Жатақхана', votes: 3 }, { id: 8, text: 'Пәтер', votes: 1 }], total: 4, closes_at: ago(60), closed: true, my_choice: null } };
  await page.route(u => u.pathname === '/api/social/feed', route => route.fulfill({ json: { posts: [open, closed], next_cursor: null, reaction_variant: 'votes' } }));
  const votes: unknown[] = [];
  await page.route('**/api/social/posts/p4/poll', route => {
    votes.push(route.request().postDataJSON());
    return route.fulfill({ json: { poll: { ...open.poll, options: opts([1, 2, 0]), total: 3, my_choice: 2 } } });
  });
  await onboard(page, lang);
  await page.goto('/feed');

  const card = page.locator('article.sf-card').filter({ hasText: 'Кітапханаға қай уақытта барған ыңғайлы?' });
  const group = card.getByRole('group', { name: t('Сауалнама', 'Опрос') });
  await expect(group.getByRole('radio')).toHaveCount(3);
  await expect(card.getByText('%')).toHaveCount(0);
  const vote = card.getByRole('button', { name: t('Дауыс беру', 'Проголосовать'), exact: true });
  await expect(vote).toBeDisabled();
  await group.getByRole('radio', { name: 'Таңертең' }).check();
  await page.keyboard.press('ArrowDown');
  await expect(group.getByRole('radio', { name: 'Кешке' })).toBeChecked();
  await vote.click();
  await expect(card.getByText('67%')).toBeVisible();
  // the focus moves to the results and the vote is announced
  await expect(card.locator('section.sf-poll')).toBeFocused();
  await expect(card.getByRole('status')).toHaveText(t('Дауысыңыз қабылданды', 'Ваш голос принят'));
  await expect(card.getByText(t('3 дауыс', 'Голосов: 3'))).toBeVisible();
  await expect(card.getByRole('radio')).toHaveCount(0);
  await expect(card.locator('.sf-poll-row.mine')).toContainText('Кешке');
  expect(votes).toEqual([{ option_id: 2 }]);

  const done = page.locator('article.sf-card').filter({ hasText: 'Жатақхана ма, пәтер ме?' });
  await expect(done.getByText('75%')).toBeVisible();
  await expect(done.locator('.sf-poll-done')).toHaveText(t('Аяқталды', 'Завершён'));
  await expect(done.getByRole('radio')).toHaveCount(0);
  await fits(page);

  // the composer: «Сауалнама қосу», options with add / remove, the duration
  await page.getByRole('button', { name: t('Пост жазу', 'Написать пост') }).first().click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel(t('Тақырып', 'Тема'), { exact: true }).selectOption('qa');
  await dialog.getByLabel(t('Мәтін', 'Текст'), { exact: true }).fill('Сессияға қалай дайындаласыздар?');
  await dialog.getByRole('button', { name: t('Сауалнама қосу', 'Добавить опрос') }).click();
  await expect(dialog.getByLabel(t('1-нұсқа', 'Вариант 1'), { exact: true })).toBeFocused();
  await dialog.getByLabel(t('1-нұсқа', 'Вариант 1'), { exact: true }).fill('Топпен');
  await dialog.getByRole('button', { name: t('Жариялау', 'Опубликовать') }).click();
  await expect(dialog.getByText(t('Кемінде екі нұсқа жазыңыз', 'Заполните хотя бы два варианта'))).toBeVisible();
  await dialog.getByLabel(t('2-нұсқа', 'Вариант 2'), { exact: true }).fill('Жалғыз');
  await dialog.getByRole('button', { name: t('Нұсқа қосу', 'Добавить вариант') }).click();
  await dialog.getByLabel(t('3-нұсқа', 'Вариант 3'), { exact: true }).fill('Мүлде дайындалмаймын');
  await dialog.getByRole('button', { name: t('3-нұсқаны алып тастау', 'Убрать вариант 3') }).click();
  await expect(dialog.getByLabel(t('3-нұсқа', 'Вариант 3'), { exact: true })).toHaveCount(0);
  await dialog.getByLabel(t('Ұзақтығы', 'Длительность')).selectOption('7');
  await dialog.getByRole('button', { name: t('Жариялау', 'Опубликовать') }).click();
  await expect(dialog.getByRole('heading', { name: t('Жазба модерацияда', 'Запись на модерации') })).toBeVisible();
  expect(calls.find(c => c.method === 'POST' && c.path === '/api/social/posts')?.body).toEqual({
    topic: 'qa', body: 'Сессияға қалай дайындаласыздар?', poll: { options: ['Топпен', 'Жалғыз'], days: 7 },
  });
});

test('social «Сен үшін»: the first tab with a reason line and no sort bar, «Қызық емес» with an undo, impressions in a batch', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const { calls } = await setup(page, lang, 'votes', { rec: true });
  await onboard(page, lang);
  await openFromHub(page, 'campus-life', t('Студент ағыны', 'Студенческая лента'));

  // a signed-in student starts in the personalized tab; the server orders it, so there is nothing to sort
  // the tabs «Сен үшін / Ортақ / Жазылғандар» are their own group above the topic chips
  const chips = page.getByRole('group', { name: t('Лента', 'Лента') });
  await expect(chips.getByRole('button', { name: t('Сен үшін', 'Для вас') })).toHaveAttribute('aria-pressed', 'true');
  const card = page.locator('article.sf-card').filter({ hasText: 'DAAD магистратура гранты' });
  await expect(card).toBeVisible();
  expect(calls.some(c => c.path.startsWith('/api/social/feed?topic=foryou') && !c.path.includes('sort='))).toBe(true);
  await expect(page.getByRole('button', { name: t('Ыстық', 'Горячее') })).toHaveCount(0);
  await expect(card.locator('.sf-why')).toContainText(lang === 'kk' ? WHY.text_kk : lang === 'ru' ? WHY.text_ru : 'you follow this topic');
  // a post without a reason shows no line
  const second = page.locator('article.sf-card').filter({ hasText: 'IELTS-ке қалай дайындалдыңыздар' });
  await expect(second.locator('.sf-why')).toHaveCount(0);
  await fits(page);

  // «Қызық емес»: the post gives way to a line with «Қайтару», and comes back
  await second.getByRole('button', { name: t('Тағы әрекеттер', 'Ещё действия') }).click();
  await page.getByRole('button', { name: t('Қызық емес', 'Не интересно') }).click();
  await expect(second).toHaveCount(0);
  await expect.poll(() => calls.some(c => c.method === 'POST' && c.path === '/api/social/posts/p2/hide')).toBe(true);
  await page.getByRole('button', { name: t('Қайтару', 'Вернуть'), exact: true }).click();
  await expect(second).toBeVisible();
  expect(calls.some(c => c.method === 'DELETE' && c.path === '/api/social/posts/p2/hide')).toBe(true);

  // what was on screen for a second goes to the server in one batch, under the session of this ranking
  await page.waitForTimeout(1300);
  await chips.getByRole('button', { name: t('Ортақ', 'Общая') }).click();
  await expect.poll(() => calls.some(c => c.path === '/api/social/impressions')).toBe(true);
  const batch = calls.find(c => c.path === '/api/social/impressions')!.body as { session_id: string; items: { post_id: string; dwell_ms: number; opened: boolean }[] };
  expect(batch.session_id).toBe(REC_SESSION);
  const seen = batch.items.find(i => i.post_id === 'p1');
  expect(seen && seen.dwell_ms >= 1000 && seen.opened === false).toBe(true);
  // the common feed keeps its sort controls and carries no reason line
  await expect(page.getByRole('button', { name: t('Ыстық', 'Горячее') })).toBeVisible();
  await expect(page.locator('.sf-why')).toHaveCount(0);
});
