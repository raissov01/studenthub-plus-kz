/* «Құжаттарым»: справка request with status (FEATURE_DOCREQ) — the student's /docs and the staff console
   /admin/docs, kk and ru, mocked API. */
import type { Page } from '@playwright/test';
import { test, expect, onboard, fits, label } from './fixtures';
import { config } from './content';
import type { Lang } from '../src/lib/types';

const KAZATU = 'Сейфуллин университеті';
const user = (lang: Lang, role = 'student') => ({ id: 616, name: 'Дана Ерлан', role, lang, consentAt: '2026-01-01', isAdult: true, university: KAZATU, faculty: 'IT' });
const TYPES = [
  { code: 'study', titleKk: 'Оқу орнынан анықтама', titleRu: 'Справка с места учёбы', active: true },
  { code: 'military', titleKk: 'Әскери комиссариатқа анықтама', titleRu: 'Справка для военкомата', active: true },
];

async function signedIn(page: Page, lang: Lang, role = 'student') {
  await page.route('**/api/config', route => route.fulfill({ json: { ...config, features: { ...config.features, docreq: true } } }));
  await page.route('**/api/me', route => route.fulfill({ json: { user: user(lang, role), needsConsent: false, inboxUnread: 0, console: role !== 'student' } }));
}

test('student: request a справка, follow it to «ready» with the pickup place, history', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await signedIn(page, lang);
  let items: Record<string, unknown>[] = [];
  const posts: unknown[] = [];
  await page.route('**/api/me/doc-requests**', async route => {
    const req = route.request();
    if (req.method() === 'GET') return route.fulfill({ json: { items, types: TYPES, university: KAZATU, blocked: null, perDay: 5 } });
    const body = req.postDataJSON();
    posts.push(body);
    const item = { id: 9, university: KAZATU, type: body.type, titleKk: TYPES[1].titleKk, titleRu: TYPES[1].titleRu, purpose: body.purpose, copies: body.copies, status: 'requested',
      pickup: null, reason: null, createdAt: '2026-11-14T05:00:00Z', updatedAt: '2026-11-14T05:00:00Z', history: [{ status: 'requested', note: null, at: '2026-11-14T05:00:00Z' }] };
    items = [item];
    return route.fulfill({ status: 201, json: { item } });
  });
  await onboard(page, lang);
  await page.goto('/docs');
  const mine = page.locator('#myDocs');
  await expect(mine.getByRole('heading', { name: t('Құжаттарым', 'Мои документы') })).toBeVisible();
  await expect(mine).toContainText(t('Әзірге сұралған анықтама жоқ.', 'Заказанных справок пока нет.'));
  await mine.locator('#docRequestBtn').click();
  const form = page.locator('#docRequestForm');
  await form.getByRole('radio', { name: t('Әскери комиссариатқа анықтама', 'Справка для военкомата') }).check();
  await form.getByLabel(t('Қайда ұсынасыз (міндетті емес)', 'Куда предоставить (необязательно)')).fill(t('Әскери комиссариат', 'Военкомат'));
  await form.getByLabel(t('Дана саны', 'Количество экземпляров')).selectOption('2');
  await fits(page);
  await form.getByRole('button', { name: t('Жіберу', 'Отправить') }).click();
  expect(posts).toEqual([{ type: 'military', purpose: t('Әскери комиссариат', 'Военкомат'), copies: 2 }]);
  const card = mine.locator('.doc-request');
  await expect(card).toHaveCount(1);
  await expect(card.locator('.badge')).toHaveText(t('Сұралды', 'Запрошена'));

  // the staff marked it ready: the pickup place and the timeline
  items = [{ ...items[0], status: 'ready', pickup: '1-корпус, 105 каб., 10:00–17:00', history: [
    { status: 'requested', note: null, at: '2026-11-14T05:00:00Z' }, { status: 'in_progress', note: null, at: '2026-11-14T06:00:00Z' },
    { status: 'ready', note: '1-корпус, 105 каб., 10:00–17:00', at: '2026-11-15T04:00:00Z' }] }];
  await page.reload();
  await expect(card.locator('.badge')).toHaveText(t('Дайын, алуға болады', 'Готова, можно забрать'));
  await expect(card.locator('.doc-pickup')).toContainText('1-корпус, 105 каб., 10:00–17:00');
  await expect(card.locator('.doc-steps li.done')).toHaveCount(3);
  await expect(card.getByRole('button', { name: t('Өтінішті тоқтату', 'Отменить заявку') })).toHaveCount(0);
  await card.locator('summary').click();
  await expect(card.locator('.doc-history li')).toHaveCount(3);
  await fits(page);
});

test('student: an unverified student is sent to verification, not to the form', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await signedIn(page, lang);
  await page.route('**/api/me/doc-requests**', route => route.fulfill({ json: { items: [], types: TYPES, university: KAZATU, blocked: 'not_verified', perDay: 5 } }));
  await onboard(page, lang);
  await page.goto('/docs');
  await expect(page.locator('#myDocs')).toContainText(t('Анықтама сұрау үшін алдымен студент мәртебесін растаңыз.', 'Чтобы заказать справку, сначала подтвердите статус студента.'));
  await expect(page.locator('#docRequestBtn')).toHaveCount(0);
});

test('console: university staff take a request into work, refuse «ready» without the pickup place, then mark it ready', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await signedIn(page, lang, 'university_staff');
  let status = 'requested';
  const moves: unknown[] = [];
  await page.route('**/api/console/**', async route => {
    const req = route.request();
    const path = new URL(req.url()).pathname;
    if (path === '/api/console/doc-requests') {
      const open = ['requested', 'in_progress', 'ready'].includes(status);
      const want = new URL(req.url()).searchParams.get('status');
      const item = { id: 3, university: KAZATU, type: 'study', titleKk: TYPES[0].titleKk, titleRu: TYPES[0].titleRu, purpose: 'Жұмыс', copies: 1, status, pickup: null, reason: null,
        createdAt: '2026-11-14T05:00:00Z', updatedAt: '2026-11-14T05:00:00Z', history: [], name: 'Айгерім Бекова', faculty: 'IT', course: 2 };
      return route.fulfill({ json: { items: (want === 'open') === open ? [item] : [], scope: KAZATU } });
    }
    if (path === '/api/console/doc-requests/3') { const b = req.postDataJSON(); moves.push(b); status = b.status; return route.fulfill({ json: { ok: true, status } }); }
    if (path === '/api/console/doc-types') return route.fulfill({ json: { university: KAZATU, types: TYPES, custom: false } });
    if (path === '/api/console/me') return route.fulfill({ json: { admin: false, moderator: false, blocked: false, moderation: null, cafes: [], printShops: [], clubs: [], university: { name: KAZATU, drafts: 0, published: 0 }, feedback: [], employer: null, ambassador: false, mentor: false } });
    return route.fallback();
  });
  await onboard(page, lang);
  await page.goto('/admin/docs');
  const queue = page.locator('#docQueue');
  const item = queue.locator('.doc-item');
  await expect(item).toHaveCount(1);
  await expect(item).toContainText('Айгерім Бекова');
  await item.getByRole('button', { name: t('Жұмысқа алу', 'Взять в работу') }).click();
  await expect(item.locator('.badge')).toHaveText(t('Дайындалуда', 'Готовится'));
  await item.getByRole('button', { name: t('Дайын', 'Готово'), exact: true }).click();
  expect(moves).toEqual([{ status: 'in_progress' }]);
  await item.locator('input').fill('105 каб., ертең 10:00');
  await item.getByRole('button', { name: t('Дайын', 'Готово'), exact: true }).click();
  await expect.poll(() => moves.length).toBe(2);
  expect(moves[1]).toEqual({ status: 'ready', pickup: '105 каб., ертең 10:00' });
  await expect(page.locator('#docTypes')).toContainText(t('әзірге әдепкі тізім', 'пока стандартный список'));
  await fits(page);
});
