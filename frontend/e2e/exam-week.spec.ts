import type { BrowserContext, Page, Route } from '@playwright/test';
import { test, expect, onboard, label, seedTimetable, fits } from './fixtures';
import { config, opportunity } from './content';
import type { E2ELang } from './fixtures';

/* «Works during exam week» (docs/PWA.md → «Емтихан аптасы»): every essential screen opens from the service worker and
   the device copy when the network is gone — with the «Офлайн · жаңартылды HH:MM» line, never a blank page — and a server
   that answers 500 / 401 gets an honest, friendly state with a way forward. Phone width 390 in kk and ru. */
test.beforeEach(({}, info) => { test.skip(!info.project.name.endsWith('-390'), 'exam-week flows run at 390 px'); });

const pad = (n: number) => String(n).padStart(2, '0');
const almaty = (d: Date) => new Date(d.toLocaleString('en-US', { timeZone: 'Asia/Almaty' })); // the app's «today» is Almaty's, the runner's clock is UTC
const ymd = (d: Date) => { const a = almaty(d); return `${a.getFullYear()}-${pad(a.getMonth() + 1)}-${pad(a.getDate())}`; };
const todayWd = () => (almaty(new Date()).getDay() + 6) % 7;

const USER = { id: 701, telegramId: 70100, email: null, emailVerified: false, username: null, name: 'Аружан Тест', lang: 'kk', university: 'Сейфуллин университеті', faculty: 'IT', course: 2, city: null, role: 'student', consentAt: '2026-01-01T00:00:00Z', isAdult: true, createdAt: '2026-01-01T00:00:00Z', scopes: [], blocked: false };
const GROUP = { id: 7, university: 'Сейфуллин университеті', name: 'ВТ-21-1', join_code: 'ABCDEFGH', semester_start: null, role: 'member', members: 24 };
const ENTRY = { id: 31, group_id: 7, wd: todayWd(), t: '09:00', end: '09:50', subject: 'Дискретті математика', room: '4-214', teacher: '', kind: 'lecture', parity: 'every' };
const detail = () => ({
  group: GROUP, entries: [ENTRY],
  overrides: [{ entry_id: 31, group_id: 7, date: ymd(new Date()), cancelled: false, room: '5-201', t: null, end: null, note: 'Рубежка' }],
  broadcasts: [],
});
const mine = () => ({ ...detail(), groups: [GROUP], today: ymd(new Date()) });

/** a signed-in student with a group and the live card; `over` may answer a path differently (true = it answered) */
async function signedIn(page: Page, lang: E2ELang, over: Record<string, (r: Route) => Promise<boolean>> = {}) {
  await page.route('**/api/**', async route => {
    const p = new URL(route.request().url()).pathname;
    if (over[p] && await over[p](route)) return;
    if (p === '/api/config') return route.fulfill({ json: { ...config, features: { ...config.features, groups: true, verify: true, offline: true } } });
    if (p === '/api/me') return route.fulfill({ json: { user: { ...USER, lang }, needsConsent: false, inboxUnread: 0, studentVerified: true, verifiedUntil: '2027-06-30T00:00:00Z' } });
    if (p === '/api/me/inbox') return route.fulfill({ json: { items: [], unread: 0, nextBefore: null } });
    if (p === '/api/groups/mine') return route.fulfill({ json: mine() });
    if (p === '/api/groups/7') return route.fulfill({ json: detail() });
    if (p === '/api/card/token') {
      const until = new Date(Date.now() + 10 * 60_000).toISOString();
      return route.fulfill({ json: { token: 'tok-701', url: 'https://siva.example/v/tok-701', validUntil: until, secondsLeft: 600, windowSec: 600, verified: true, verifiedUntil: '2027-06-30T00:00:00Z' } });
    }
    if (p === '/api/me/tasks') return route.fulfill({ json: { reminders: [] } });
    return route.fallback();
  });
}

/** wait until the worker controls the page and keeps `path`, then cut the network and reload from the worker */
async function reloadOffline(page: Page, context: BrowserContext, path: string) {
  await expect.poll(() => page.evaluate(async () => (await navigator.serviceWorker.getRegistration())?.active?.state), { timeout: 20_000 }).toBe('activated');
  if (!(await page.evaluate(() => !!navigator.serviceWorker.controller))) await page.reload();
  await expect.poll(() => page.evaluate(() => !!navigator.serviceWorker.controller), { timeout: 20_000 }).toBe(true);
  await expect.poll(() => page.evaluate(async p => !!(await caches.match(location.origin + p)), path), { timeout: 20_000 }).toBe(true);
  await context.setOffline(true);
  const res = await page.reload();
  expect(res?.fromServiceWorker()).toBe(true);
}

/** the line on top: no internet + the time of the last answer from the server */
async function expectOfflineBanner(page: Page, lang: E2ELang) {
  const bar = page.locator('.offline-bar[data-net="offline"]');
  // one thin line: «Офлайн · жаңартылды 08:42»
  await expect(bar).toContainText(new RegExp('Офлайн · ' + label(lang, 'жаңартылды', 'обновлено') + ' \\d\\d:\\d\\d'));
}

const deviceSet = (page: Page, patch: Record<string, unknown>) => page.evaluate(p => {
  const s = JSON.parse(localStorage.getItem('studenthub.v1') || '{}');
  localStorage.setItem('studenthub.v1', JSON.stringify({ ...s, ...p }));
}, patch);

test('timetable opens offline with the group link and the last-update line', async ({ page, context, lang }) => {
  await signedIn(page, lang);
  await onboard(page, lang);
  await seedTimetable(page);
  await page.goto('/timetable');
  await expect(page.getByText('Микроэкономика').first()).toBeVisible();
  await expect(page.locator('#ttGroups')).toContainText('ВТ-21-1');
  await reloadOffline(page, context, '/timetable');
  await expectOfflineBanner(page, lang);
  await expect(page.getByText('Микроэкономика').first()).toBeVisible();
  // the account and its groups come from the device copy: the group link stays
  await expect(page.locator('#ttGroups')).toContainText('ВТ-21-1');
  await fits(page);
  await context.setOffline(false);
});

test('group timetable with today\'s change opens offline from the saved copy', async ({ page, context, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await signedIn(page, lang);
  await onboard(page, lang);
  await page.goto('/group?id=7');
  await expect(page.locator('#groupHead')).toContainText('ВТ-21-1');
  await expect(page.getByText('5-201').first()).toBeVisible();
  await expect(page.locator('.saved-note')).toHaveCount(0); // a live answer has no «saved copy» line
  await reloadOffline(page, context, '/group');
  await expectOfflineBanner(page, lang);
  await expect(page.locator('#groupHead')).toContainText('ВТ-21-1');
  await expect(page.getByText('5-201').first()).toBeVisible();
  await expect(page.getByText('Дискретті математика').first()).toBeVisible();
  await expect(page.locator('.saved-note')).toContainText(new RegExp(t('Сақталған көшірме', 'Сохранённая копия') + ' · ' + t('соңғы жаңарту', 'последнее обновление') + ' \\d\\d:\\d\\d'));
  // only this account's essentials are on the device, nothing else from the API
  const keys = await page.evaluate(() => Object.keys(localStorage).filter(k => k.startsWith('siva.read.')).sort());
  expect(keys).toEqual(['siva.read./api/groups/7', 'siva.read./api/me']);
  await fits(page);
  await context.setOffline(false);
});

test('assignments (calendar) open offline', async ({ page, context, lang }) => {
  await signedIn(page, lang);
  await onboard(page, lang);
  // today: the week view shows it without paging
  await deviceSet(page, { deadlines: [{ id: 'dlx1', title: 'Статистика: есеп 4', date: ymd(new Date()), time: '', note: '', created: 1, prio: 'mid', done: 0, end: '', place: '', color: 0, status: 'todo', subject: '', grade: null, link: '', remind: false }] });
  await page.goto('/calendar');
  await expect(page.getByText('Статистика: есеп 4').first()).toBeVisible();
  await reloadOffline(page, context, '/calendar');
  await expectOfflineBanner(page, lang);
  await expect(page.getByText('Статистика: есеп 4').first()).toBeVisible();
  await fits(page);
  await context.setOffline(false);
});

test('grades open offline', async ({ page, context, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await signedIn(page, lang);
  await onboard(page, lang);
  await page.goto('/grades');
  await page.getByLabel(t('Пән қосу', 'Добавить предмет')).fill('Экология негіздері');
  await page.getByRole('button', { name: t('Қосу', 'Добавить'), exact: true }).click();
  await expect(page.locator('#gradeList')).toContainText('Экология негіздері');
  await reloadOffline(page, context, '/grades');
  await expectOfflineBanner(page, lang);
  await expect(page.locator('#gradeList')).toContainText('Экология негіздері');
  await fits(page);
  await context.setOffline(false);
});

test('student card offline: the saved QR while its window lasts, with the honest expiry', async ({ page, context, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await signedIn(page, lang);
  await onboard(page, lang);
  await page.goto('/discounts');
  await page.getByRole('button', { name: new RegExp(t('Цифрлық студенттік', 'Цифровой студенческий')) }).click();
  await expect(page.locator('#liveCard')).toBeVisible();
  await expect(page.locator('#liveCard .saved-note')).toHaveCount(0);
  await page.keyboard.press('Escape');
  await reloadOffline(page, context, '/discounts');
  await expectOfflineBanner(page, lang);
  await page.getByRole('button', { name: new RegExp(t('Цифрлық студенттік', 'Цифровой студенческий')) }).click();
  const card = page.locator('#liveCard');
  await expect(card.locator('svg, canvas, img').first()).toBeVisible();
  await expect(card.locator('.saved-note')).toContainText(t('Сақталған көшірме', 'Сохранённая копия'));
  await expect(card).toContainText(new RegExp(t('QR \\d+ с кейін жаңарады', 'QR обновится через \\d+ с')));
  await expect(card).toContainText(t('Расталған студент', 'Подтверждённый студент'));
  // the window ends: no QR the cashier could not check, an honest note instead
  await page.evaluate(() => {
    const k = 'siva.read./api/card/token';
    const s = JSON.parse(localStorage.getItem(k)!);
    s.data.validUntil = new Date(Date.now() - 1000).toISOString();
    localStorage.setItem(k, JSON.stringify(s));
  });
  await page.keyboard.press('Escape');
  await page.getByRole('button', { name: new RegExp(t('Цифрлық студенттік', 'Цифровой студенческий')) }).click();
  await expect(card).toContainText(t('Интернет жоқ — кассир картаны тексере алмайды', 'Нет интернета — кассир не сможет проверить карту'));
  await expect(card).toContainText(t('QR ескірді', 'QR устарел'));
  await context.setOffline(false);
});

test('saved opportunities open offline', async ({ page, context, lang }) => {
  await signedIn(page, lang);
  await onboard(page, lang);
  await deviceSet(page, { saved: { [opportunity.id]: Date.now() } });
  await page.goto('/saved');
  await expect(page.getByText(label(lang, opportunity.title.kk, opportunity.title.ru)).first()).toBeVisible();
  await reloadOffline(page, context, '/saved');
  await expectOfflineBanner(page, lang);
  await expect(page.getByText(label(lang, opportunity.title.kk, opportunity.title.ru)).first()).toBeVisible();
  await context.setOffline(false);
});

test('notes open offline', async ({ page, context, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await signedIn(page, lang);
  await onboard(page, lang);
  await seedTimetable(page);
  await page.goto('/notes');
  await page.getByRole('button', { name: t('Жаңа конспект', 'Новый конспект') }).click();
  const sheet = page.getByRole('dialog');
  await sheet.getByLabel(t('Пән', 'Предмет')).selectOption({ label: 'Статистика' });
  await sheet.getByRole('button', { name: new RegExp('^' + t('Лекция', 'Лекция')) }).click();
  await expect(page).toHaveURL(/\/notes\?id=/);
  const main = page.getByRole('region', { name: t('Конспект мәтіні', 'Текст конспекта'), exact: true });
  await main.getByRole('textbox').nth(1).fill('Медиана — реттелген қатардың ортасы');
  await expect(page.locator('#noteStatus')).toHaveText(new RegExp('^' + t('Сақталды', 'Сохранено')));
  await page.goto('/notes');
  await expect(page.locator('#noteList .row')).toHaveCount(1);
  await reloadOffline(page, context, '/notes');
  await expectOfflineBanner(page, lang);
  await expect(page.locator('#noteList .row')).toHaveCount(1);
  await context.setOffline(false);
});

/* ---------- the server is down, slow or the session ended (online) ---------- */

test('API 500: the friendly state with «Қайталау», and the saved copy when there is one', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  let down = true;
  const fail = async (r: Route) => { if (down) await r.fulfill({ status: 500, json: { error: { code: 'internal', message: 'Серверде қате шықты. Кейінірек қайталаңыз.' } } }); return down; };
  await signedIn(page, lang, { '/api/groups/7': fail });
  await onboard(page, lang);
  // nothing saved yet: a clear state, not a blank page or a raw error
  await page.goto('/group?id=7');
  const state = page.locator('.net-state[data-kind="server"]');
  await expect(state).toContainText(t('Сервер уақытша істемей тұр', 'Сервер временно не работает'));
  await expect(state).toContainText(t('интернетіңіз дұрыс', 'с вашим интернетом всё в порядке'));
  await expect(page.locator('.offline-bar[data-net="server"]')).toBeVisible();
  // «Қайталау» after the server is back loads the group
  down = false;
  await state.getByRole('button', { name: t('Қайталау', 'Повторить') }).click();
  await expect(page.locator('#groupHead')).toContainText('ВТ-21-1');
  await expect(page.locator('.offline-bar')).toHaveCount(0);
  // down again: the saved copy with its time, and the line says it is the server, not the internet
  down = true;
  await page.reload();
  await expect(page.locator('#groupHead')).toContainText('ВТ-21-1');
  await expect(page.locator('.saved-note')).toContainText(t('Сақталған көшірме', 'Сохранённая копия'));
  const bar = page.locator('.offline-bar[data-net="server"]');
  await expect(bar).toContainText(t('Сервер уақытша істемей тұр — сақталған деректер көрсетілуде', 'Сервер временно не работает — показаны сохранённые данные'));
  await expect(bar).not.toContainText(t('Интернет жоқ', 'Нет интернета'));
  await fits(page);
});

test('API 502 from the proxy on start: the app opens with the saved account, not «signed out»', async ({ page, lang }) => {
  let down = false;
  const me = async (r: Route) => { if (down) await r.fulfill({ status: 502, contentType: 'text/html', body: '<html>Bad Gateway</html>' }); return down; };
  await signedIn(page, lang, { '/api/me': me, '/api/groups/mine': async r => { if (down) await r.fulfill({ status: 502, body: '' }); return down; } });
  await onboard(page, lang);
  await seedTimetable(page);
  await page.goto('/timetable');
  await expect(page.locator('#ttGroups')).toContainText('ВТ-21-1');
  down = true;
  await page.reload();
  await expect(page.locator('#ttGroups')).toContainText('ВТ-21-1');
  await expect(page.locator('.offline-bar[data-net="server"]')).toContainText(new RegExp(label(lang, 'соңғы жаңарту', 'последнее обновление') + ' \\d\\d:\\d\\d'));
});

test('session ended (401) while typing: the form keeps the text, sign-in opens over it', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await signedIn(page, lang, {
    '/api/groups/mine': async r => { await r.fulfill({ json: { groups: [], entries: [], overrides: [], broadcasts: [], today: ymd(new Date()) } }); return true; },
    '/api/groups': async r => { await r.fulfill({ status: 401, json: { error: { code: 'unauthorized', message: 'Алдымен аккаунтқа кіріңіз (Telegram не email).' } } }); return true; },
  });
  await onboard(page, lang);
  await page.goto('/group');
  const name = page.getByLabel(t('Топ атауы', 'Название группы'));
  await name.fill('ВТ-21-1');
  await page.getByRole('button', { name: t('Топ құру', 'Создать группу') }).click();
  // the sign-in layer is open over the page; the page behind it still has the typed name
  const dialog = page.getByRole('dialog');
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole('heading').first()).toContainText(/Telegram|аккаунт|Вход/i);
  await expect(name).toHaveValue('ВТ-21-1');
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await expect(name).toHaveValue('ВТ-21-1');
  await expect(page.locator('.session-bar')).toContainText(t('Кіру мерзімі бітті', 'Сессия истекла'));
  await page.locator('.session-bar').getByRole('button', { name: t('Қайта кіру', 'Войти снова') }).click();
  await expect(page.getByRole('dialog')).toBeVisible();
});
