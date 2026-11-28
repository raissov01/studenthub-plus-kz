/* Saved searches with new-match alerts, «Сізге сәйкес» and «Көрілгенді жасыру» (FEATURE_ALERTS), kk and ru, mocked API. */
import type { Page } from '@playwright/test';
import { test, expect, onboard, fits, label, withContent, deviceState } from './fixtures';
import { config, content, opportunity, watOpp } from './content';
import type { Lang, Opportunity } from '../src/lib/types';

const user = (lang: Lang) => ({ id: 515, name: 'Аружан Тест', role: 'student', lang, consentAt: '2026-01-01', isAdult: true, university: 'Сейфуллин университеті', faculty: 'Экономика' });

async function alertsOn(page: Page, lang: Lang, signed = true) {
  await page.route('**/api/config', route => route.fulfill({ json: { ...config, features: { ...config.features, alerts: true } } }));
  if (signed) {
    await page.route('**/api/me', route => route.fulfill({ json: { user: user(lang), needsConsent: false, inboxUnread: 0 } }));
    await page.route('**/api/applications/my', route => route.fulfill({ json: { applications: [] } }));
  }
}

/** a stateful mock of /api/me/saved-searches; returns the bodies it received */
async function savedApi(page: Page) {
  let items: Record<string, unknown>[] = [];
  let next = 1;
  const calls: { method: string; path: string; body: unknown }[] = [];
  await page.route('**/api/me/saved-searches**', async route => {
    const req = route.request();
    const path = new URL(req.url()).pathname;
    const body = req.postData() ? req.postDataJSON() : null;
    calls.push({ method: req.method(), path, body });
    if (path === '/api/me/saved-searches' && req.method() === 'GET') return route.fulfill({ json: { items, max: 10 } });
    if (path === '/api/me/saved-searches' && req.method() === 'POST') {
      const item = { id: next++, alerts: true, lastAlertAt: null, createdAt: '2026-11-14T05:00:00Z', ...body };
      items = [...items, item];
      return route.fulfill({ status: 201, json: { item } });
    }
    const m = path.match(/\/(\d+)$/);
    const id = m ? Number(m[1]) : 0;
    if (req.method() === 'PATCH') {
      items = items.map(x => (x.id === id ? { ...x, ...body } : x));
      return route.fulfill({ json: { item: items.find(x => x.id === id) } });
    }
    if (req.method() === 'DELETE') { items = items.filter(x => x.id !== id); return route.fulfill({ json: { ok: true } }); }
    return route.fallback();
  });
  return calls;
}

test('save a search from /internships, find it in /alerts, open its results, switch alerts off, delete', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await alertsOn(page, lang);
  const calls = await savedApi(page);
  await onboard(page, lang);
  await page.goto('/internships');
  await page.locator('#sq').fill(t('зерттеу тағылымдамасы', 'исследовательская стажировка'));
  await page.locator('#saveSearch').click();
  await expect(page.locator('#searchSaved')).toBeVisible();
  const post = calls.find(c => c.method === 'POST');
  expect(post?.body).toEqual({ name: t('зерттеу тағылымдамасы', 'исследовательская стажировка'), query: t('зерттеу тағылымдамасы', 'исследовательская стажировка'), scope: 'opps', filters: {} });
  await fits(page);

  await page.getByRole('button', { name: new RegExp(t('Сақталған іздеулер', 'Сохранённые поиски')) }).click();
  await expect(page).toHaveURL(/\/alerts$/);
  const list = page.locator('#savedSearches .saved-search');
  await expect(list).toHaveCount(1);
  await expect(list.first()).toContainText(t('Мүмкіндіктер', 'Возможности'));
  await fits(page);

  // the digest's deep link: the search's results
  await list.first().locator('.link-row').click();
  await expect(page).toHaveURL(/\/alerts\?id=1$/);
  await expect(page.locator('#savedHead')).toContainText(t('зерттеу тағылымдамасы', 'исследовательская стажировка'));
  await expect(page.locator('p[role=status]')).toContainText(t('Табылды: 1', 'Найдено: 1'));
  await expect(page.getByRole('heading', { name: t('Зерттеу тағылымдамасы', 'Исследовательская стажировка') })).toBeVisible();
  await fits(page);

  await page.goto('/alerts');
  await list.first().getByRole('checkbox').click();
  await expect(list.first().getByRole('checkbox')).not.toBeChecked();
  await expect.poll(() => calls.some(c => c.method === 'PATCH' && JSON.stringify(c.body) === '{"alerts":false}')).toBe(true);
  await list.first().getByRole('button', { name: new RegExp(t('Өшіру', 'Удалить')) }).click();
  await expect(list).toHaveCount(0);
  await expect(page.getByText(t('Сақталған іздеу жоқ.', 'Сохранённых поисков нет.'), { exact: false })).toBeVisible();
});

test('signed out: saving asks to sign in and sends nothing', async ({ page, lang }) => {
  await alertsOn(page, lang, false);
  const calls = await savedApi(page);
  await onboard(page, lang);
  await page.goto('/jobs');
  await page.locator('#saveSearch').click();
  await expect(page.getByRole('dialog')).toBeVisible();
  expect(calls.filter(c => c.method !== 'GET')).toEqual([]);
});

const econ: Opportunity = { ...watOpp, id: 'e2e-econ', type: 'company', subtype: undefined, deadline: null, spec: ['econ'], city: 'almaty',
  title: { kk: 'Экономика тағылымдамасы', ru: 'Стажировка по экономике' } };

async function fillProfile(page: Page) {
  await page.evaluate(() => {
    const s = JSON.parse(localStorage.getItem('studenthub.v1') || '{}');
    Object.assign(s.profile, { email: 'a@example.kz', about: 'Экономика студенті', exp: 'Кітапханада көмекші', skills: ['excel', 'english', 'sql'] });
    localStorage.setItem('studenthub.v1', JSON.stringify(s));
  });
  await page.reload();
}

test('«Сізге сәйкес» waits for half a profile, then ranks with a one-line reason; «Көрілгенді жасыру» hides opened items', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await alertsOn(page, lang);
  await savedApi(page);
  await withContent(page, { opportunities: [opportunity, econ] });
  await onboard(page, lang);
  await page.goto('/internships');
  const forYou = page.getByRole('button', { name: t('Сізге сәйкес', 'Подходит вам'), exact: true });
  await expect(page.locator('#forYouHint')).toContainText('50%');
  await expect(forYou).toHaveCount(0);
  // no «matches you» badge on cards while the profile says too little
  await expect(page.locator('.fav-card').first()).not.toContainText(t('Сізге сәйкес', 'Подходите'));

  await fillProfile(page);
  await expect(page.locator('#forYouHint')).toHaveCount(0);
  const titles = page.locator('#sList .fav-card h3');
  await expect(titles.first()).toHaveText(t('Зерттеу тағылымдамасы', 'Исследовательская стажировка')); // the list's own order: deadline first
  await forYou.click();
  await expect(forYou).toHaveAttribute('aria-pressed', 'true');
  await expect(titles.first()).toHaveText(t('Экономика тағылымдамасы', 'Стажировка по экономике'));
  await expect(page.locator('#sList .fav-card').first().locator('.foryou-why')).toHaveText(t('Факультетіңізге сай', 'Подходит вашему факультету'));
  await fits(page);

  // open the research internship (served by the mocked server too), come back, hide what was seen
  await page.goto('/opportunity/e2e-intern');
  await expect(page.getByRole('heading', { name: t('Зерттеу тағылымдамасы', 'Исследовательская стажировка') })).toBeVisible();
  expect(Object.keys((await deviceState(page)).seen ?? {})).toEqual(['e2e-intern']);
  await page.goto('/internships');
  await page.getByRole('button', { name: t('Көрілгенді жасыру', 'Скрыть просмотренное') }).click();
  await expect(titles).toHaveCount(1);
  await expect(titles.first()).toHaveText(t('Экономика тағылымдамасы', 'Стажировка по экономике'));
});

test('jobs: the «evening» filter appears when a vacancy has it', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await alertsOn(page, lang);
  await savedApi(page);
  const evening = { ...content.jobs[0], id: 'job-eve', tags: ['noexp', 'evening'], title: { kk: 'Кешкі кассир', ru: 'Вечерний кассир' } };
  await withContent(page, { jobs: [...content.jobs, evening] });
  await onboard(page, lang);
  await page.goto('/jobs');
  await page.getByRole('button', { name: new RegExp(t('Сүзгілер', 'Фильтры')) }).click();
  await page.getByRole('dialog').getByRole('button', { name: t('Кешке, сабақтан кейін', 'Вечером, после пар') }).click();
  await page.getByRole('dialog').getByRole('button', { name: t('Көрсету', 'Показать') }).click();
  // the section's own link row («Сұхбатқа дайындық», #sectionLinks) sits inside #sList too; it is not a vacancy
  await expect(page.locator('#sList .row-title:not(#sectionLinks *)')).toHaveText([t('Кешкі кассир', 'Вечерний кассир')]);
});
