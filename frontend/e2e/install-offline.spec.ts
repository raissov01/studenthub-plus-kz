/* Install hint, offline app and «Сабақ пен баға» settings (docs/PWA.md → «Орнату туралы белгі», docs/PUSH.md →
   «Сабақ пен баға»), mocked API. Android: a mocked beforeinstallprompt; iOS: the iPhone Safari user agent; the
   installed app offline: context.setOffline after one online visit. Phone width 390, kk and ru. */
import type { BrowserContext, Page, Route } from '@playwright/test';
import { test, expect, label, seedTimetable, fits } from './fixtures';
import { config } from './content';
import type { E2ELang } from './fixtures';

test.beforeEach(({}, info) => { test.skip(!info.project.name.endsWith('-390'), 'these flows run at 390 px'); });

const ANDROID = 'Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36';
const IPHONE = 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_4 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.4 Mobile/15E148 Safari/604.1';
const TELEGRAM = 'Mozilla/5.0 (Linux; Android 14; SM-A546E Build/UP1A; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/131.0 Mobile Safari/537.36 Telegram-Android/11.4.2';
const DAY = 86_400_000;

/** an onboarded student on this device (no first-run dialog) */
async function onDevice(page: Page, lang: E2ELang) {
  await page.addInitScript(l => {
    if (!localStorage.getItem('studenthub.v1')) localStorage.setItem('studenthub.v1', JSON.stringify({ v: 1, onboarded: true, lang: l, profile: { name: 'Аружан Тест', spec: 'business', course: 2 } }));
  }, lang);
}

/** what Chrome on Android does when the site is installable: fires beforeinstallprompt (here: a recorder) */
const firePrompt = (page: Page, outcome: 'accepted' | 'dismissed' = 'accepted') => page.evaluate(o => {
  const w = window as unknown as { __prompted: number };
  w.__prompted = 0;
  const ev = new Event('beforeinstallprompt', { cancelable: true }) as Event & { prompt: () => Promise<void>; userChoice: Promise<{ outcome: string }> };
  ev.prompt = async () => { w.__prompted++; };
  ev.userChoice = Promise.resolve({ outcome: o });
  window.dispatchEvent(ev);
}, outcome);
const prompted = (page: Page) => page.evaluate(() => (window as unknown as { __prompted: number }).__prompted);
const stored = (page: Page) => page.evaluate(() => JSON.parse(localStorage.getItem('siva.installHint') || 'null') as { at: number; n: number } | null);
const chipText = (lang: E2ELang) => label(lang, 'Жүктеп алыңыз — интернетсіз де ашылады', 'Установите — откроется и без интернета');

test.describe('Android Chrome', () => {
  test.use({ userAgent: ANDROID });

  test('install chip: one tap opens the browser install dialog, then never again', async ({ page, lang }) => {
    await onDevice(page, lang);
    await page.goto('/');
    await expect(page.locator('#homeToday')).toBeVisible();
    await expect(page.locator('#installHint')).toHaveCount(0); // nothing until the browser says the app is installable
    await firePrompt(page);
    const chip = page.locator('#installHint');
    await expect(chip).toHaveAttribute('data-kind', 'android');
    await expect(chip).toContainText(chipText(lang));
    await fits(page);
    await chip.locator('.install-chip-main').click();
    await expect.poll(() => prompted(page)).toBe(1);
    await expect(chip).toHaveCount(0);
    expect((await stored(page))?.n).toBe(2); // installed: never asked again
    await page.reload();
    await firePrompt(page);
    await expect(page.locator('#homeToday')).toBeVisible();
    await expect(page.locator('#installHint')).toHaveCount(0);
  });

  test('install chip: «×» hides it for 14 days, it comes back once, never after the second «×»', async ({ page, lang }) => {
    await onDevice(page, lang);
    await page.goto('/');
    await firePrompt(page);
    await page.locator('#installHintClose').click();
    await expect(page.locator('#installHint')).toHaveCount(0);
    expect(await prompted(page)).toBe(0); // «×» never opens the dialog
    expect((await stored(page))?.n).toBe(1);
    await page.reload();
    await firePrompt(page);
    await expect(page.locator('#homeToday')).toBeVisible();
    await expect(page.locator('#installHint')).toHaveCount(0);
    // 15 days later: once more
    await page.evaluate(d => localStorage.setItem('siva.installHint', JSON.stringify({ at: Date.now() - 15 * d, n: 1 })), DAY);
    await page.reload();
    await firePrompt(page);
    await expect(page.locator('#installHint')).toBeVisible();
    await page.locator('#installHintClose').click();
    expect((await stored(page))?.n).toBe(2);
    await page.evaluate(d => localStorage.setItem('siva.installHint', JSON.stringify({ at: Date.now() - 400 * d, n: 2 })), DAY);
    await page.reload();
    await firePrompt(page);
    await expect(page.locator('#homeToday')).toBeVisible();
    await expect(page.locator('#installHint')).toHaveCount(0);
  });
});

test.describe('iPhone Safari', () => {
  test.use({ userAgent: IPHONE });

  test('install chip opens the «Бөлісу → Басты экранға қосу» sheet', async ({ page, lang }) => {
    await onDevice(page, lang);
    await page.goto('/');
    const chip = page.locator('#installHint');
    await expect(chip).toHaveAttribute('data-kind', 'ios');
    await expect(chip).toContainText(chipText(lang));
    await chip.locator('.install-chip-main').click();
    const sheet = page.locator('#iosInstall');
    await expect(sheet).toBeVisible();
    await expect(sheet).toContainText(label(lang, '«Бөлісу»', '«Поделиться»'));
    await expect(sheet).toContainText(label(lang, '«Басты экранға қосу»', '«На экран „Домой“»'));
    await expect(sheet).toContainText('iOS 16.4');
    await fits(page);
  });

  test('installed on the home screen (standalone): no chip', async ({ page, lang }) => {
    await page.addInitScript(() => { Object.defineProperty(Navigator.prototype, 'standalone', { configurable: true, get: () => true }); });
    await onDevice(page, lang);
    await page.goto('/');
    await expect(page.locator('#homeToday')).toBeVisible();
    await expect(page.locator('#installHint')).toHaveCount(0);
  });
});

test.describe('Telegram in-app browser', () => {
  test.use({ userAgent: TELEGRAM });
  test('says «open in the browser» instead of an install that cannot work', async ({ page, lang }) => {
    await onDevice(page, lang);
    await page.goto('/');
    await firePrompt(page); // even if a WebView fired it, installing from there does not work
    const chip = page.locator('#installHint');
    await expect(chip).toHaveAttribute('data-kind', 'open-browser');
    await expect(chip).toContainText(label(lang, 'Браузерде ашыңыз — орнатуға болады', 'Откройте в браузере — можно установить'));
    await chip.locator('.install-chip-main').click();
    await expect(page.locator('#openInBrowser')).toBeVisible();
    expect(await prompted(page)).toBe(0);
  });
});

test('a laptop browser shows no install chip', async ({ page, lang }) => {
  await onDevice(page, lang);
  await page.goto('/');
  await firePrompt(page);
  await expect(page.locator('#homeToday')).toBeVisible();
  await expect(page.locator('#installHint')).toHaveCount(0);
});

/* ---------- the installed app without internet ---------- */

const pad = (n: number) => String(n).padStart(2, '0');
const almaty = (d: Date) => new Date(d.toLocaleString('en-US', { timeZone: 'Asia/Almaty' })); // the app's «today» is Almaty's, the runner's clock is UTC
const ymd = (d: Date) => { const a = almaty(d); return `${a.getFullYear()}-${pad(a.getMonth() + 1)}-${pad(a.getDate())}`; };
const USER = { id: 702, telegramId: 70200, email: null, name: 'Аружан Тест', lang: 'kk', university: 'Сейфуллин университеті', faculty: 'business', course: 2, role: 'student', consentAt: '2026-01-01T00:00:00Z', isAdult: true, scopes: [], platonusLinked: true };
const GROUP = { id: 7, university: 'Сейфуллин университеті', name: 'ВТ-21-1', join_code: 'ABCDEFGH', semester_start: null, role: 'member', members: 24 };
const SNAP = '2026-11-23T05:00:00Z';
const PLATONUS = {
  status: 'active', manualEvery: 600,
  sync: { dailyAt: SNAP, semesterAt: SNAP, semesterKey: '2026-1', status: 'ok', error: null, running: false },
  data: {
    gradebook: { fetchedAt: SNAP, data: { year: 2026, term: 1, subjects: [{ name: 'Офлайн математика', groups: [{ code: 'G1', teacher: 'П.', weeks: { '1': '90' }, tk1: '88', tk2: '' }], tk1: '88', rk1: '90', r1: '89', tk2: '', rk2: '', r2: '', admission: '', finalControl: '', finalPercent: '', finalLetter: '', coursework: '', practice: '', research: '', columns: {} }] } },
  },
};

async function signedIn(page: Page, lang: E2ELang, calls: { method: string; path: string; body: unknown }[] = [], webPush = false) {
  await page.route('**/api/**', async (route: Route) => {
    const req = route.request();
    const p = new URL(req.url()).pathname;
    if (p.startsWith('/api/me/lesson-reminders') || (p === '/api/me/notifications' && req.method() === 'PUT')) {
      calls.push({ method: req.method(), path: p, body: req.postData() ? req.postDataJSON() : null });
    }
    if (p === '/api/config') return route.fulfill({ json: { ...config, platonusConnect: true, features: { ...config.features, groups: true, offline: true }, ...(webPush ? { webPush: { enabled: true, publicKey: 'BPQroD0GsjFfmjLuYgh0efIK24mn5QVCKTLpNdJf5eu-WZ70lNIw73L3hysAuM55xiqAAHzooivhzto0ZtzQfbE' } } : {}) } });
    if (p === '/api/me') return route.fulfill({ json: { user: { ...USER, lang }, needsConsent: false, inboxUnread: 0 } });
    if (p === '/api/me/inbox') return route.fulfill({ json: { items: [], unread: 0, nextBefore: null } });
    if (p === '/api/me/doc-checklists') return route.fulfill({ json: { items: [] } });
    if (p === '/api/groups/mine') return route.fulfill({ json: { groups: [GROUP], entries: [], overrides: [], broadcasts: [], today: ymd(new Date()) } });
    if (p === '/api/me/platonus') return route.fulfill({ json: { connected: true, status: 'active', university: 'kazatu', loginMask: 'b.***li' } });
    if (p === '/api/me/platonus/data') return route.fulfill({ json: PLATONUS });
    if (p === '/api/me/platonus/certificates') return route.fulfill({ json: { items: [], perDay: 3, usedToday: 0, institute: 'business', serviceId: 73, cached: false } });
    if (p === '/api/me/notifications') {
      const body = req.method() === 'PUT' ? req.postDataJSON() : {};
      return route.fulfill({ json: { prefs: {
        categories: { deadlines: true, digest: false, events: true, mentors: true, market: true, jobs: true, community: true, moderation: true, groups: true, grades: true, ...(body.categories ?? {}) },
        quietHours: { enabled: true, start: '22:00', end: '08:00', timezone: 'Asia/Almaty' }, dailyCap: 3, locked: [] } } });
    }
    if (p === '/api/me/lesson-reminders') {
      const body = req.method() === 'PUT' ? req.postDataJSON() : {};
      return route.fulfill({ json: { enabled: true, minutes: 15, choices: [10, 15, 30], ownCount: 0, ownSyncedAt: null, ...body, own: undefined } });
    }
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

const thinLine = (page: Page, lang: E2ELang) =>
  expect(page.locator('.offline-bar.offline-thin[data-net="offline"]')).toContainText(new RegExp('Офлайн · ' + label(lang, 'жаңартылды', 'обновлено') + ' \\d\\d:\\d\\d'));

test('offline: «Бүгін», the timetable and the Platonus grades open from the last data, writes say «интернет керек»', async ({ page, context, lang }) => {
  await signedIn(page, lang);
  await onDevice(page, lang);
  // the student has already seen an older mark for this subject, so the saved one is new («Жаңа баға» compares with what was seen)
  await page.addInitScript(() => { try { if (!localStorage.getItem('siva.today.marks.v1')) localStorage.setItem('siva.today.marks.v1', JSON.stringify({ uid: 702, marks: { 'Офлайн математика': '70' } })); } catch { /* ignore */ } });
  await page.goto('/');
  await seedTimetable(page, [0, 1, 2, 3, 4, 5, 6]);
  // online once: the grades snapshot is kept for this account, the shell by the worker
  await page.goto('/grades?t=platonus');
  await expect(page.locator('#pltBook')).toContainText('Офлайн математика');
  await page.goto('/');
  await expect(page.locator('#nextClass')).toBeVisible();
  const next = (await page.locator('#nextClass').innerText()).split('\n')[0]; // «13:00 · Статистика» (the minutes move)
  await reloadOffline(page, context, '/');
  await thinLine(page, lang);
  await expect(page.locator('#nextClass')).toContainText(next);
  // the new mark row of «Бүгін» comes from the saved Platonus snapshot
  await expect(page.locator('#homeToday')).toContainText('Офлайн математика');
  await fits(page);
  // the other screens open offline too (the worker serves the shell, the device the data)
  await page.goto('/timetable');
  await thinLine(page, lang);
  await expect(page.getByText('Микроэкономика').first()).toBeVisible();
  await expect(page.locator('#ttGroups')).toContainText('ВТ-21-1');
  await page.goto('/grades?t=platonus');
  await thinLine(page, lang);
  await expect(page.locator('#pltBook')).toContainText('Офлайн математика');
  await fits(page);
  // the campus map is one of the offline screens: its code must come with the shell (sw.js caches only the HTML's chunks)
  await page.goto('/map');
  await thinLine(page, lang);
  await expect(page.locator('#citySites').getByRole('heading', { name: label(lang, 'Қаладағы басқа ғимараттар', 'Другие здания в городе') })).toBeVisible();
  await context.setOffline(false);
});

test('offline: a change in the settings says it needs the internet', async ({ page, context, lang }) => {
  await signedIn(page, lang);
  await onDevice(page, lang);
  await page.goto('/settings');
  const toggle = page.locator('#notify-settings input[type="checkbox"]').last();
  await expect(toggle).toBeEnabled();
  await context.setOffline(true);
  await toggle.click();
  await expect(page.locator('#notify-settings')).toContainText(label(lang, 'Интернет жоқ — бұл әрекетке интернет керек.', 'Нет интернета — для этого нужно подключение.'));
  await context.setOffline(false);
});

/* ---------- Settings → «Сабақ пен баға» ---------- */

test('settings: lesson reminder (+ minutes) and new marks are separate switches, on by default', async ({ page, lang }) => {
  const calls: { method: string; path: string; body: unknown }[] = [];
  await signedIn(page, lang, calls, true);
  await onDevice(page, lang);
  // this browser has a push subscription (notifications allowed earlier)
  await page.addInitScript(() => {
    const sub = { endpoint: 'https://push.example.test/send/abc', options: { applicationServerKey: null }, toJSON: () => ({}), unsubscribe: async () => true };
    if (!('PushManager' in window)) Object.assign(window, { PushManager: function PushManager() {} });
    Object.defineProperty(window, 'Notification', { configurable: true, value: class { static get permission() { return 'granted'; } static async requestPermission() { return 'granted'; } } });
    if (navigator.serviceWorker) navigator.serviceWorker.getRegistration = async () => ({ pushManager: { getSubscription: async () => sub } } as unknown as ServiceWorkerRegistration);
  });
  await page.goto('/');
  await seedTimetable(page, [0, 2]);
  await page.goto('/settings');
  const box = page.locator('#study-alerts');
  await expect(box).toContainText(label(lang, 'Сабақ туралы еске салу', 'Напоминание о паре'));
  await expect(box).toContainText(label(lang, 'Жаңа бағалар', 'Новые оценки'));
  await expect(page.locator('#lessonToggle')).toBeChecked();
  await expect(page.locator('#gradesToggle')).toBeChecked();
  await expect(page.locator('#lessonMinutes')).toHaveValue('15');
  await fits(page);
  // the device timetable is copied for the reminders (6 classes on two weekdays)
  await expect.poll(() => calls.filter(c => c.method === 'PUT' && (c.body as { own?: unknown[] })?.own?.length === 6).length).toBe(1);

  await page.locator('#lessonMinutes').selectOption('30');
  await expect.poll(() => calls.some(c => c.method === 'PUT' && JSON.stringify(c.body) === '{"minutes":30}')).toBe(true);
  await page.locator('#lessonToggle').click();
  await expect(page.locator('#lessonToggle')).not.toBeChecked();
  await expect(page.locator('#lessonMinutes')).toHaveCount(0);
  await expect.poll(() => calls.some(c => c.method === 'PUT' && JSON.stringify(c.body) === '{"enabled":false}')).toBe(true);
  await page.locator('#gradesToggle').click();
  await expect(page.locator('#gradesToggle')).not.toBeChecked();
  await expect.poll(() => calls.some(c => c.path === '/api/me/notifications' && JSON.stringify(c.body) === '{"categories":{"grades":false}}')).toBe(true);
  // no counters anywhere in the settings
  await expect(page.locator('#notify-settings .count, #notify-settings .badge')).toHaveCount(0);
});

test('the device timetable is not uploaded from a browser without a push subscription', async ({ page, lang }) => {
  const calls: { method: string; path: string; body: unknown }[] = [];
  await signedIn(page, lang, calls, true);
  await onDevice(page, lang);
  await page.goto('/');
  await seedTimetable(page, [0, 2]);
  await page.goto('/settings');
  await expect(page.locator('#lessonToggle')).toBeChecked();
  await page.waitForTimeout(3000); // the shell's sync runs 2 s after load
  expect(calls.filter(c => c.method === 'PUT')).toEqual([]);
});

test('settings: without Web Push on the server only «Жаңа бағалар» shows', async ({ page, lang }) => {
  await signedIn(page, lang);
  await onDevice(page, lang);
  await page.goto('/settings');
  await expect(page.locator('#gradesToggle')).toBeChecked();
  await expect(page.locator('#lessonToggle')).toHaveCount(0);
});
