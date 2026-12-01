/* Certificate form, region search: a failed search is an error with «Қайталау», not «nothing found»;
   a finished SIVA session opens the sign-in layer and keeps what was typed. Mocked API. */
import { test, expect, label } from './fixtures';
import { config } from './content';

const user = (lang: string) => ({ id: 616, name: 'Дана Ерлан', role: 'student', lang, consentAt: '2026-01-01', isAdult: true, university: 'Сейфуллин университеті', faculty: 'business', course: 2, platonusLinked: true });

async function open(page: import('@playwright/test').Page, lang: string, regions: (n: number) => { status: number; json: unknown }) {
  await page.addInitScript(l => { try { if (!sessionStorage.getItem('langSeed')) { sessionStorage.setItem('langSeed', '1'); localStorage.setItem('studenthub.v1', JSON.stringify({ v: 1, lang: l })); } } catch { /* ignore */ } }, lang);
  await page.route('**/api/config', route => route.fulfill({ json: { ...config, platonusConnect: true, platonusUniversities: [{ id: 'kazatu', name: 'KATU', names: { kk: 'ҚАТУ', ru: 'КАТУ' } }] } }));
  await page.route('**/api/me', route => route.fulfill({ json: { user: user(lang), needsConsent: false, inboxUnread: 0 } }));
  await page.route('**/api/me/platonus', route => route.fulfill({ json: { connected: true, status: 'active', university: 'kazatu', loginMask: 'b.***li' } }));
  await page.route('**/api/me/notifications**', route => route.fulfill({ json: { items: [], unread: 0 } }));
  await page.route('**/api/me/platonus/data', route => route.fulfill({ json: { status: 'active', manualEvery: 600, sync: { dailyAt: null, semesterAt: null, semesterKey: null, status: null, error: null, running: false }, data: {} } }));
  await page.route('**/api/me/platonus/certificates**', route => route.fulfill({ json: { items: [], perDay: 3, usedToday: 0, institute: 'business', serviceId: 73, cached: false } }));
  let n = 0;
  const terms: string[] = [];
  await page.route('**/api/me/platonus/regions**', route => {
    terms.push(new URL(route.request().url()).searchParams.get('q') ?? '');
    return route.fulfill(regions(n++));
  });
  await page.goto('/grades?t=platonus');
  await page.locator('#certStart').click();
  return { terms };
}

test('region search failure: error and retry with the same word, not «nothing found»', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await page.clock.install();
  const { terms } = await open(page, lang, n => n === 0
    ? { status: 503, json: { error: { code: 'unavailable', message: 'down' } } }
    : { status: 200, json: { items: [{ id: 1889, name: '710000000 г.Астана' }] } });
  const form = page.locator('#certForm');
  await form.getByLabel(t('Аймақ (қала, ауыл)', 'Регион (город, село)')).fill('Аст');
  await page.clock.runFor(500);
  await expect(form.locator('#certRegionErr')).toBeVisible();
  await expect(form).not.toContainText(t('Ештеңе табылмады.', 'Ничего не найдено.'));
  await form.locator('#certRegionRetry').click();
  await page.clock.runFor(500);
  await expect(form.getByRole('button', { name: '710000000 г.Астана' })).toBeVisible();
  await expect(form.locator('#certRegionErr')).toHaveCount(0);
  expect(terms).toEqual(['Аст', 'Аст']);
});

test('region search 401: sign-in layer opens, the form keeps its values', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await page.clock.install();
  await open(page, lang, () => ({ status: 401, json: { error: { code: 'unauthorized', message: 'no session' } } }));
  const form = page.locator('#certForm');
  const org = form.getByLabel(t('Анықтама қайда беріледі?', 'Куда предоставляется справка?'));
  await org.fill('Halyk Bank');
  await form.getByLabel(t('Аймақ (қала, ауыл)', 'Регион (город, село)')).fill('Аст');
  await page.clock.runFor(500);
  await expect(page.getByRole('dialog')).toBeVisible();
  await expect(org).toHaveValue('Halyk Bank');
});
