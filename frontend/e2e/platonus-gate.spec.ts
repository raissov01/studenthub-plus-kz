/* Night 2, unit U1: the signed-out Platonus link leads to sign-in (and back), a failed gradebook load is an error with
   «retry» (not the manual form), «Бүгін» does not claim what it does not know, and a subject is «added» only once kept.
   Mocked API; runs in CI only. */
import type { Page } from '@playwright/test';
import { test, expect, label, onboard } from './fixtures';
import { config } from './content';
import type { Lang } from '../src/lib/types';

const user = (lang: Lang) => ({ id: 616, name: 'Дана Ерлан', role: 'student', lang, consentAt: '2026-01-01', isAdult: true, university: 'Сейфуллин университеті', faculty: 'business', course: 2, platonusLinked: true });
const UNIS = [{ id: 'kazatu', name: 'KATU', names: { kk: 'ҚАТУ', ru: 'КАТУ' } }];

async function offerPlatonus(page: Page) {
  await page.route('**/api/config', route => route.fulfill({ json: { ...config, platonusConnect: true, platonusUniversities: UNIS } }));
}

test('guest: Профиль → Platonus opens sign-in, and after signing in lands on the Platonus tab', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await offerPlatonus(page);
  let signedIn = false;
  await page.route('**/api/me', route => route.fulfill({ json: signedIn ? { user: user(lang), needsConsent: false, inboxUnread: 0 } : { user: null, needsConsent: false } }));
  await page.route('**/api/me/notifications**', route => route.fulfill({ json: { items: [], unread: 0 } }));
  await page.route('**/api/me/platonus', route => route.fulfill({ json: { connected: true, status: 'active', university: 'kazatu', loginMask: 'b.***li' } }));
  await page.route('**/api/me/platonus/data', route => route.fulfill({ json: { status: 'active', manualEvery: 600, sync: { dailyAt: null, semesterAt: null, semesterKey: '', status: 'ok', error: null, running: false }, data: {} } }));
  await page.route('**/api/me/platonus/certificates**', route => route.fulfill({ json: { items: [], perDay: 3, usedToday: 0, institute: 'business', serviceId: 73, cached: false } }));
  await page.goto('/grades?t=platonus');
  // not the manual form: the sign-in dialog opens at once
  const dlg = page.getByRole('dialog');
  await expect(dlg.getByRole('heading', { name: new RegExp(t('кіру', 'Вход|Войти')) })).toBeVisible();
  // signing in elsewhere (the Telegram widget is mocked out) flips the account; the same URL then shows the tab
  signedIn = true;
  await page.reload();
  await expect(page.getByRole('tab', { name: 'Platonus', selected: true })).toBeVisible();
});

test('grades: a failed gradebook load is an error with «retry», not the manual form', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await offerPlatonus(page);
  await page.route('**/api/me', route => route.fulfill({ json: { user: user(lang), needsConsent: false, inboxUnread: 0 } }));
  await page.route('**/api/me/notifications**', route => route.fulfill({ json: { items: [], unread: 0 } }));
  await page.route('**/api/me/platonus', route => route.fulfill({ json: { connected: true, status: 'active', university: 'kazatu', loginMask: 'b.***li' } }));
  let calls = 0;
  await page.route('**/api/me/platonus/data', route => {
    calls++;
    return route.fulfill({ status: 503, json: { error: { code: 'unavailable', message: 'down' } } });
  });
  await page.goto('/grades');
  const err = page.locator('#gradesLoadError');
  await expect(err).toBeVisible();
  await expect(err.getByRole('button')).toBeVisible();
  // no calculator invitation and no add-subject form while the answer is missing
  await expect(page.locator('#gradeNew')).toHaveCount(0);
  await expect(page.getByText(t('Пәнді төменнен өзіңіз қосыңыз', 'Добавьте предмет ниже сами'))).toHaveCount(0);
  const before = calls;
  await err.getByRole('button').click();
  await expect.poll(() => calls).toBeGreaterThan(before);
});

test('home: with no timetable «Бүгін» says it does not know, never «free»; with no course the stage is not named', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await onboard(page, lang);
  // the course is not known: clear it in the device state
  await page.evaluate(() => {
    const st = JSON.parse(localStorage.getItem('studenthub.v1') || '{}');
    st.profile = { ...st.profile, course: null };
    localStorage.setItem('studenthub.v1', JSON.stringify(st));
  });
  await page.goto('/');
  const row = page.locator('#homeToday #todayEmpty');
  await expect(row).toContainText(t('Бүгінгі сабақтар белгісіз', 'Пары на сегодня неизвестны'));
  await expect(page.locator('#homeToday')).not.toContainText(t('Бүгін бос', 'Сегодня свободно'));
  await expect(page.locator('#homeStage')).toContainText(t('Курсың белгісіз', 'Курс не указан'));
  await expect(page.locator('#homeStage')).not.toContainText(/1 курс|1-курс/);
});

test('subjects: «added» is said only when the subject was kept on the device', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await onboard(page, lang);
  // no IndexedDB: the subject lives in memory only
  await page.addInitScript(() => { Object.defineProperty(window, 'indexedDB', { value: undefined, configurable: true }); });
  await page.goto('/subjects');
  await page.locator('#subjNew').fill('Экология-2');
  await page.getByRole('button', { name: t('Қосу', 'Добавить') }).click();
  await expect(page.getByText(t('Пән тек осы сессияда қалды', 'Предмет остался только в этой сессии'))).toBeVisible();
  await expect(page.getByText(t('Пән қосылды', 'Предмет добавлен'), { exact: true })).toHaveCount(0);
});
