/* Review screenshots of «Студент ағыны» (/feed) with realistic data from backend/data/social_seed.json: the hot feed,
   a topic, «Сен үшін», a post with 30+ threaded comments, the composer, an empty topic and both reaction variants,
   at the project's phone width and at 1280. Runs only when SOCIAL_SHOTS points at a folder; SOCIAL_TAG names the set.
     SOCIAL_SHOTS=/tmp/shots SOCIAL_TAG=after npx playwright test social-shots --project=kk-390 --workers=1 */
import fs from 'node:fs';
import path from 'node:path';
import type { Page, Route } from '@playwright/test';
import { test, expect, onboard } from './fixtures';
import { config } from './content';

const SHOTS = process.env.SOCIAL_SHOTS || '';
const TAG = process.env.SOCIAL_TAG || 'shot';
test.skip(!SHOTS, 'SOCIAL_SHOTS not set');

type SeedPost = { channel: string; topic: string; title: string; body: string; source_url: string; link_url: string | null; deadline: string | null };
type SeedChannel = { handle: string; name: string; avatar_url: string | null };
const seed = (() => {
  if (!SHOTS) return { channels: [] as SeedChannel[], posts: [] as SeedPost[] };
  return JSON.parse(fs.readFileSync(path.join(__dirname, '../../backend/data/social_seed.json'), 'utf8')) as { channels: SeedChannel[]; posts: SeedPost[] };
})();

const TOPICS = [
  ['grants', 'Гранттар', 'Гранты', 51], ['internships', 'Тағылымдама мен жұмыс', 'Стажировки и работа', 26], ['events', 'Іс-шаралар', 'События', 47],
  ['exams', 'IELTS, SAT, NUET', 'IELTS, SAT, NUET', 28], ['ubt', 'ҰБТ', 'ЕНТ', 3], ['materials', 'Материалдар', 'Материалы', 40],
  ['lifehacks', 'Лайфхактар', 'Лайфхаки', 360], ['katu', 'ҚАТУ жаңалықтары', 'Новости КАТУ', 0], ['qa', 'Сұрақ-жауап', 'Вопросы и ответы', 14],
  ['general', 'Жалпы', 'Общее', 9],
].map(([slug, kk, ru, n]) => ({ slug: slug as string, title_kk: kk as string, title_ru: ru as string, icon: 'x', followed: slug === 'grants', post_count: n as number }));
const tref = (slug: string) => { const t = TOPICS.find(x => x.slug === slug)!; return { slug, title_kk: t.title_kk, title_ru: t.title_ru }; };
const ago = (min: number) => new Date(Date.now() - min * 60_000).toISOString();
const ymd = (days: number) => new Date(Date.now() + 5 * 3600_000 + days * 86_400_000).toISOString().slice(0, 10);
const my = (o: Record<string, unknown> = {}) => ({ vote: 0, liked: false, saved: false, is_author: false, ...o });
const student = (name: string, verified = false) => ({ type: 'user', name, handle: null, avatar_url: null, verified });

function channelPost(id: string, title: string, min: number, counts: [number, number, number, number], over: Record<string, unknown> = {}) {
  const s = seed.posts.find(p => p.title === title)!;
  const ch = seed.channels.find(c => c.handle === s.channel);
  const link = s.link_url ? { url: s.link_url, title: s.title, domain: new URL(s.link_url).hostname.replace(/^www\./, '') } : null;
  return {
    id, kind: 'channel', author: { type: 'channel', name: ch?.name ?? s.channel, handle: s.channel, avatar_url: ch?.avatar_url ?? null, verified: true },
    topic: tref(s.topic), title: s.title, body: s.body, images: [], link, source_url: s.source_url, deadline: s.deadline ? ymd(Math.max(0, Math.round((Date.parse(s.deadline) - Date.now()) / 86_400_000))) : null,
    created_at: ago(min), counts: { up: counts[0], down: counts[1], likes: counts[2], comments: counts[3] }, my: my(), status: 'published', ...over,
  };
}
function studentPost(id: string, name: string, topic: string, body: string, min: number, counts: [number, number, number, number], over: Record<string, unknown> = {}) {
  return { id, kind: 'student', author: student(name, name.startsWith('А')), topic: tref(topic), title: null, body, images: [], link: null, source_url: null, deadline: null,
    created_at: ago(min), counts: { up: counts[0], down: counts[1], likes: counts[2], comments: counts[3] }, my: my(), status: 'published', ...over };
}

const posts = () => [
  channelPost('p1', 'Christmas Hackathon с призовым фондом 1 млн', 50, [48, 3, 41, 36], { deadline: ymd(2), also_in: [{ name: 'Hackathon KZ', handle: 'hackathon_kz', url: 'https://t.me/hackathon_kz/91' }, { name: 'The Tech', handle: 'thetechkz', url: null }] }),
  studentPost('p2', 'Дана К.', 'qa', 'IELTS-ке қалай дайындалдыңыздар? 6.5 керек, қаңтарда тапсырамын. Қандай ресурс көмектесті — Cambridge кітаптары ма, әлде курс па?', 75, [23, 1, 19, 12]),
  channelPost('p3', 'Стажировка CCP Fellowships 2027 в Германии', 180, [112, 6, 97, 18], { images: [{ url: '/landing/scene-2.webp', w: 1200, h: 800 }] }),
  studentPost('p4', 'Ержан М.', 'general', 'Кітапханаға қай уақытта барған ыңғайлы? Сессия алдында орын табу қиын.', 240, [9, 0, 7, 4], {
    poll: { options: [{ id: 1, text: 'Таңертең, 8–10', votes: null }, { id: 2, text: 'Түстен кейін', votes: null }, { id: 3, text: 'Кешке, 18-ден кейін', votes: null }],
      total: null, my_choice: null, closes_at: new Date(Date.now() + 2 * 86_400_000).toISOString(), closed: false },
  }),
  channelPost('p5', 'Стипендии на магистратуру в Оксфорде', 420, [76, 2, 64, 9]),
  studentPost('p6', 'Аружан Тест', 'qa', 'Жатақханаға орын қашан бөлінеді? Деканатқа өтініш бердім, жауап жоқ.', 3, [0, 0, 0, 0], { my: my({ is_author: true }), status: 'pending' }),
  channelPost('p7', 'Скидка 10% на билеты КТЖ', 900, [210, 14, 188, 27]),
  channelPost('p8', 'Neurasmus: полная стипендия на нейронауки', 1500, [54, 1, 49, 3]),
];

const NAMES = ['Айбек С.', 'Дана К.', 'Ержан М.', 'Мадина Т.', 'Нұрсұлтан Б.', 'Әлия Ж.', 'Тимур А.', 'Аружан Тест', 'Санжар Е.', 'Камила О.'];
const TEXTS = [
  'Былтыр қатыстым, ұйымдастыру жақсы. Командаңызды алдын ала жинап алыңыз.', 'Тіркеу қашанға дейін? Сайтта көрсетілмеген сияқты.',
  'Мерзімі 6 желтоқсан, бүгін-ертең тіркеліп үлгеру керек.', 'Біз үш адамбыз, дизайнер іздеп жүрміз — қосыласыз ба?', 'Tomorrow School студенттері ғана ма, әлде бәріне ашық па?',
  'Бәріне ашық, ережесінде жазылған.', 'Призовой фонд реально 1 млн или это на всех?', 'На всех командах-победителях делят, обычно 500/300/200.', 'Ноутбук міндетті ме?',
  'Иә, өз ноутбугыңызбен келесіз. Тамақ береді.', 'Кешке дейін ме, түнде де қалуға бола ма?', 'Түнде Terricon ашық болады дейді.', 'Рақмет, тіркелдім!',
  'Мен былтыр тапсырдым, сұраңыз.', 'Мотивациялық хатты қалай жаздыңыз?', 'Онлайн форматта бола ма?',
];
function comments() {
  const out: unknown[] = [];
  let n = 0;
  const add = (parent: string | null, depth: number) => {
    n += 1;
    const id = 'c' + n;
    out.push({ id, post_id: 'p1', parent_id: parent, depth, author: student(NAMES[n % NAMES.length], n % 4 === 0), body: TEXTS[n % TEXTS.length] + (n % 5 === 0 ? ' Тағы бір сұрақ: команда құрамы қанша адамнан болуы керек? Ережеде 2–4 деп тұр, бірақ нақтылап алайын.' : ''),
      created_at: ago(45 - n), counts: { up: 30 - n, down: n % 7 === 0 ? 2 : 0, likes: 28 - n }, my: { vote: n === 2 ? 1 : 0, liked: n === 2, is_author: false }, status: 'published' });
    return id;
  };
  for (let r = 0; r < 8; r++) {
    const root = add(null, 0);
    const kids = r % 3 === 0 ? 3 : r % 3 === 1 ? 1 : 0;
    for (let k = 0; k < kids; k++) {
      const child = add(root, 1);
      if (k === 0 && r < 6) { const g = add(child, 2); if (r < 2) add(g, 3); }
    }
  }
  return out;
}

async function setup(page: Page, variant: 'votes' | 'likes', rec = false) {
  await page.route('**/api/config', route => route.fulfill({ json: { ...config, socialWrite: true, features: { ...config.features, social_feed: true, social_rec: rec } } }));
  await page.route('**/api/me', route => route.fulfill({ json: { user: { id: 501, name: 'Аружан Тест', role: 'student', lang: 'kk', consentAt: '2026-01-01', isAdult: true, university: 'KATU', faculty: 'IT', username: 'aru_test' }, needsConsent: false, inboxUnread: 0 } }));
  const all = posts();
  const cs = comments();
  await page.route('**/api/social/**', async (route: Route) => {
    const url = new URL(route.request().url());
    const p = url.pathname;
    if (p === '/api/social/topics') return route.fulfill({ json: { topics: TOPICS } });
    if (p === '/api/social/me') return route.fulfill({ json: { trust_level: 1, limits: { posts_per_day: 5, posts_left: 4, comments_per_day: 50, comments_left: 50, links: true, images: true }, next_level_hint: null, demoted_until: null, posts_held: false } });
    if (p === '/api/social/feed') {
      const topic = url.searchParams.get('topic');
      if (topic === 'foryou') {
        const why = { code: 'follow_topic', text_kk: 'сіз «Гранттар» тақырыбына жазылғансыз', text_ru: 'вы подписаны на тему «Гранты»' };
        return route.fulfill({ json: { posts: [{ ...all[4], why }, all[1], { ...all[2], why: { ...why, code: 'popular', text_kk: 'курстастарыңыз арасында танымал', text_ru: 'популярно у однокурсников' } }, all[0], all[6]], next_cursor: null, reaction_variant: variant, personalized: true, session_id: '11111111-1111-4111-8111-111111111111' } });
      }
      const list = topic === 'all' || topic === 'following' ? all : all.filter(x => x.topic.slug === topic);
      return route.fulfill({ json: { posts: list, next_cursor: null, reaction_variant: variant } });
    }
    if (p === '/api/social/impressions') return route.fulfill({ status: 204, body: '' });
    const m = p.match(/^\/api\/social\/posts\/(p\d)(\/.*)?$/);
    if (m) {
      const post = all.find(x => x.id === m[1])!;
      if (!m[2]) return route.fulfill({ json: { post, reaction_variant: variant } });
      if (m[2].startsWith('/comments')) return route.fulfill({ json: { comments: m[1] === 'p1' ? cs : [], reaction_variant: variant } });
    }
    return route.fulfill({ status: 501, json: { error: { code: 'unmocked_social' } } });
  });
}

const shot = async (page: Page, name: string, full = false) => {
  await page.addStyleTag({ content: '.skip-link { display: none !important; }' });
  await page.waitForTimeout(500);
  await page.screenshot({ path: `${SHOTS}/${TAG}-${page.viewportSize()!.width}-${name}.png`, fullPage: full });
};

for (const width of [0, 1280]) {
  test(`social feed shots @${width || 'phone'}`, async ({ page, lang }) => {
    test.skip(lang !== 'kk', 'Kazakh only');
    test.setTimeout(240_000);
    await setup(page, 'votes');
    await onboard(page, lang);
    if (width) await page.setViewportSize({ width, height: 900 });
    await page.goto('/feed');
    await expect(page.locator('article.sf-card').first()).toBeVisible();
    await shot(page, '01-feed-hot');
    await shot(page, '01-feed-hot-full', true);
    // the dark theme
    await page.evaluate(() => document.documentElement.setAttribute('data-theme', 'dark'));
    await shot(page, '02-feed-dark');
    await page.evaluate(() => document.documentElement.setAttribute('data-theme', 'light'));
    // a topic
    await page.getByRole('button', { name: 'Гранттар', exact: true }).first().click();
    await page.waitForTimeout(600);
    await shot(page, '03-topic-grants');
    // an empty topic
    await page.getByRole('button', { name: 'ҚАТУ жаңалықтары', exact: true }).first().click();
    await page.waitForTimeout(600);
    await shot(page, '04-topic-empty');
    // the post with its comments
    await page.goto('/feed?id=p1');
    await expect(page.locator('.sf-thread')).toBeVisible();
    await shot(page, '05-post');
    await shot(page, '05-post-full', true);
    await page.locator('.sf-thread').scrollIntoViewIfNeeded();
    await shot(page, '06-comments');
    // the composer
    await page.goto('/feed');
    await page.getByRole('button', { name: 'Пост жазу' }).first().click();
    await expect(page.getByRole('dialog')).toBeVisible();
    await shot(page, '07-composer');
  });

  test(`social feed shots, likes + for you @${width || 'phone'}`, async ({ page, lang }) => {
    test.skip(lang !== 'kk', 'Kazakh only');
    test.setTimeout(240_000);
    await setup(page, 'likes', true);
    await onboard(page, lang);
    if (width) await page.setViewportSize({ width, height: 900 });
    await page.goto('/feed');
    await expect(page.locator('article.sf-card').first()).toBeVisible();
    await shot(page, '08-foryou-likes');
    await page.getByRole('button', { name: 'Ортақ', exact: true }).first().click();
    await page.waitForTimeout(600);
    await shot(page, '09-feed-likes');
    await page.goto('/feed?id=p1');
    await expect(page.locator('.sf-thread')).toBeVisible();
    await page.locator('.sf-thread').scrollIntoViewIfNeeded();
    await shot(page, '10-comments-likes');
  });
}
