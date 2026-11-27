/* «Platonus» tab of «Бағалар»: cached data, expired session and the certificate flow, mocked API. */
import type { Page } from '@playwright/test';
import { test, expect, fits, label } from './fixtures';
import { config } from './content';
import type { Lang } from '../src/lib/types';

const user = (lang: Lang) => ({ id: 616, name: 'Дана Ерлан', role: 'student', lang, consentAt: '2026-01-01', isAdult: true, university: 'Сейфуллин университеті', faculty: 'business', course: 2, platonusLinked: true });
const sub = (name: string, credits: number, percentage: number | null, letter: string) => ({ name, code: '', credits, ects: credits, percentage, points: null, letter, traditional: '', retake: false, passed: false });
const SNAP = '2026-11-23T05:00:00Z';
const DATA = (status: 'active' | 'expired') => ({
  status, manualEvery: 600,
  sync: { dailyAt: SNAP, semesterAt: SNAP, semesterKey: '2026-1', status: 'ok', error: null, running: false },
  data: {
    card: { fetchedAt: SNAP, data: { studentId: 1, status: 'ok', course: 0, facultyId: 7, cafedraId: 31, professionId: 215, groupId: 5, academicGpa: 3.1, integralGpa: 2.9, scientificGpa: 3.5, socialGpa: 1, terms: [] } },
    transcript: { fetchedAt: SNAP, data: { gpa: 3.12, creditsTotal: 240, creditsEarned: 60, ectsEarned: 60, ectsTotal: 240, currentCourse: 2, courses: [
      { number: 1, name: '1 курс', gpa: 3.35, terms: [
        { name: 'дополнительный академический период 1', gpa: 0, credits: 0, sequence: 1.5, subjects: [] },
        { name: 'Академический период 1', gpa: 3.54, credits: 30, sequence: 1, subjects: [sub('Алгоритмы и структуры', 4, 80, 'B')] }] },
      { number: 2, name: '2 курс', gpa: 0, terms: [
        { name: 'Академический период 3', gpa: 0, credits: 28, sequence: 1, subjects: [sub('Философия', 5, null, 'F')] }] }] } },
    exams: { fetchedAt: SNAP, data: { year: 2026, term: 1, exams: [] } },
    gradebook: { fetchedAt: SNAP, data: { year: 2026, term: 1, subjects: [{ name: 'Математика', groups: [{ code: 'G1', teacher: 'П.', weeks: { '1': '90' }, tk1: '88', tk2: '' }], tk1: '88', rk1: '90', r1: '89', tk2: '', rk2: '', r2: '', admission: '', finalControl: '', finalPercent: '', finalLetter: '', coursework: '', practice: '', research: '', columns: {} }] } },
    iup: { fetchedAt: SNAP, data: { warnings: [], periods: [] } },
    calendar: { fetchedAt: SNAP, data: { title: 't', yearFrom: 2026, yearTo: 2027, events: [
      { semester: 'Осенний семестр', section: '', name: 'Давно прошедшее событие', kind: 'other', raw: '', start: '2020-09-01', end: '2020-09-05' },
      { semester: 'Осенний семестр', section: '', name: 'Сессия будущего года', kind: 'exam_session', raw: '', start: '2099-12-14', end: '2099-12-25' }] } },
    applications: { fetchedAt: SNAP, data: { items: [] } },
  },
});

async function mock(page: Page, lang: Lang, status: 'active' | 'expired' = 'active') {
  // the device language (the Russian project): what onboarding's language tab used to set
  await page.addInitScript(l => { try { if (!sessionStorage.getItem('langSeed')) { sessionStorage.setItem('langSeed', '1'); localStorage.setItem('studenthub.v1', JSON.stringify({ v: 1, lang: l })); } } catch { /* ignore */ } }, lang);
  await page.route('**/api/config', route => route.fulfill({ json: { ...config, platonusConnect: true, platonusUniversities: [{ id: 'kazatu', name: 'KATU', names: { kk: 'ҚАТУ', ru: 'КАТУ' } }] } }));
  await page.route('**/api/me', route => route.fulfill({ json: { user: user(lang), needsConsent: false, inboxUnread: 0 } }));
  await page.route('**/api/me/platonus', route => route.fulfill({ json: { connected: true, status, university: 'kazatu', loginMask: 'b.***li' } }));
  await page.route('**/api/me/notifications**', route => route.fulfill({ json: { items: [], unread: 0 } }));
  await page.route('**/api/me/platonus/data', route => route.fulfill({ json: DATA(status) }));
}

test('Platonus tab: GPA, transcript without empty periods, current semester, empty exams, upcoming events, no timetable', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await mock(page, lang);
  await page.route('**/api/me/platonus/certificates', route => route.fulfill({ json: { items: [], perDay: 3, usedToday: 0, institute: 'business', serviceId: 73, cached: false } }));
  await page.goto('/grades?t=platonus');
  await expect(page.locator('[data-tile="academic"]')).toContainText('3.10');
  await expect(page.locator('[data-tile="transcript"]')).toContainText('3.12');
  await expect(page.locator('#pltFacts')).toContainText('60');
  await expect(page.locator('#pltLast')).toContainText(t('Соңғы жаңарту', 'Последнее обновление'));
  await expect(page.locator('#pltLast')).toContainText('23.11.2026 10:00');
  const tr = page.locator('#pltTranscript');
  await expect(tr.locator('.plt-term')).toHaveCount(2);
  await expect(tr).not.toContainText('дополнительный');
  await expect(tr.locator('.plt-term[data-state="current"]')).toContainText(t('ағымдағы семестр', 'текущий семестр'));
  await expect(tr.locator('.plt-term[data-state="current"]')).toContainText('Философия');
  await expect(page.locator('#pltExamsEmpty')).toHaveText(t('Емтихандар әлі қойылмаған', 'Экзамены ещё не назначены'));
  await expect(page.locator('#pltBook')).toContainText('Математика');
  await expect(page.locator('#pltCal')).toContainText('Сессия будущего года');
  await expect(page.locator('#pltCal')).not.toContainText('Давно прошедшее');
  await expect(page.locator('body')).not.toContainText(/Сабақ кестесі|Расписание занятий/);
  await fits(page);
});

test('Platonus tab: an expired session shows the saved data and «Қайта кіру», no refresh', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await mock(page, lang, 'expired');
  await page.goto('/grades?t=platonus');
  await expect(page.locator('#pltExpired')).toContainText(t('Platonus сессиясы аяқталды', 'Сессия Platonus истекла'));
  await expect(page.locator('#pltRelogin')).toHaveText(t('Қайта кіру', 'Войти снова'));
  await expect(page.locator('#pltSync')).toHaveCount(0);
  await expect(page.locator('#pltCerts')).toHaveCount(0);
  await expect(page.locator('[data-tile="academic"]')).toContainText('3.10');
  await page.locator('#pltRelogin').click();
  await expect(page).toHaveURL(/\/settings/);
});

test('certificate: form, region search, summary, explicit confirm, pending, polling, ready and PDF', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await page.clock.install();
  await mock(page, lang);
  let items: Record<string, unknown>[] = [];
  const posts: unknown[] = [];
  const keys: string[] = [];
  const app = (state: string) => ({ id: 900777, serviceId: 73, service: 'СПРАВКА', created: '23-11-2026 10:11', statusId: state === 'ready' ? 5 : 4, status: '', state, languages: [2], certificate: true, downloadable: state === 'ready' });
  await page.route('**/api/me/platonus/certificates', async route => {
    if (route.request().method() === 'POST') {
      posts.push(route.request().postDataJSON());
      keys.push(route.request().headers()['idempotency-key'] ?? '');
      items = [app('pending')];
      return route.fulfill({ status: 201, json: { application: app('pending'), state: 'pending' } });
    }
    return route.fulfill({ json: { items, perDay: 3, usedToday: posts.length, institute: 'business', serviceId: 73, cached: false } });
  });
  await page.route('**/api/me/platonus/regions**', route => route.fulfill({ json: { items: [{ id: 1889, name: '710000000 г.Астана' }] } }));
  await page.route('**/api/me/platonus/certificates/900777/pdf**', route => route.fulfill({ contentType: 'application/pdf', body: '%PDF-1.4\n%%EOF' }));
  await page.goto('/grades?t=platonus');
  await page.locator('#certStart').click();
  const form = page.locator('#certForm');
  await expect(form).toContainText(t('SIVA ресми емес', 'SIVA неофициальна'));
  await expect(form.locator('#certNext')).toBeDisabled();
  await form.getByLabel(t('Анықтама қайда беріледі?', 'Куда предоставляется справка?')).fill('Halyk Bank');
  await form.getByLabel(t('Аймақ (қала, ауыл)', 'Регион (город, село)')).fill('Аст');
  await page.clock.runFor(500);
  await form.getByRole('button', { name: '710000000 г.Астана' }).click();
  const kz = form.getByLabel(t('Қазақша', 'Казахский'));
  await kz.evaluate(e => e.scrollIntoView({ block: 'center' }));
  await kz.check({ force: true });
  await fits(page);
  await form.locator('#certNext').click();
  const review = page.locator('#certReview');
  await expect(review).toContainText('Halyk Bank');
  await expect(review).toContainText('710000000 г.Астана');
  expect(posts, 'nothing is sent before «Растау»').toEqual([]);
  await expect(review.locator('#certConfirm'), 'disabled until «ознакомлен» is ticked').toBeDisabled();
  await review.locator('#certAgree').check();
  await review.locator('#certConfirm').click();
  await expect(page.locator('.plt-cert[data-state="pending"]')).toBeVisible();
  expect(posts).toEqual([{ languages: ['kz'], orgName: 'Halyk Bank', regionCatoID: 1889, regionName: '710000000 г.Астана', agree: true, confirm: true }]);
  expect(keys[0]).toMatch(/^[A-Za-z0-9_-]{8,64}$/);
  // KATU issued it: the next poll (20 s) shows «Дайын» and the PDF button
  items = [app('ready')];
  await page.clock.runFor(20_500);
  const row = page.locator('.plt-cert[data-state="ready"]');
  await expect(row.locator('.badge')).toHaveText(t('Дайын', 'Готово'));
  const dl = page.waitForEvent('download');
  await row.getByRole('button', { name: t('PDF жүктеу', 'Скачать PDF') }).click();
  expect((await dl).suggestedFilename()).toBe('spravka-900777-kz.pdf');
  await fits(page);
});

test('«Анықтама»: the ЦОО catalog grouped, online vs Platonus/ЦОО, «маңызды», denied ones only named with a link; other applications tracked', async ({ page, lang }) => {
  await mock(page, lang);
  const svc = (id: number, group: string, tier: number, online: boolean, family?: string) => ({ id, group, tier, online, delivery: online ? 'pdf' : 'unknown', days: 0, fields: null, verified: online, family,
    name: { kk: `Қызмет ${id}`, ru: `Услуга ${id}`, en: `Service ${id}` }, purpose: { kk: `Не үшін ${id}`, ru: `Зачем ${id}`, en: `Why ${id}` } });
  await page.route('**/api/me/platonus/services', r => r.fulfill({ json: { perDay: 3, platonusUrl: 'https://platonus.kazatu.kz',
    services: [svc(72, 'general', 1, true, 'region'), svc(73, 'general', 1, true, 'region'), svc(10, 'general', 1, false), svc(9, 'military', 1, false), svc(1, 'study', 1, false), svc(29, 'important', 2, false)],
    denied: [{ id: 45, name: { kk: 'Оқудан шығу', ru: 'Отчисление', en: 'Withdrawal' } }] } }));
  await page.route('**/api/me/platonus/certificates', r => r.fulfill({ json: { perDay: 3, usedToday: 0, institute: 'business', serviceId: 73, cached: false,
    items: [{ id: 501, serviceId: 1, service: 'Транскрипт', created: '20-11-2026 09:00', statusId: 4, status: 'В работе', state: 'pending', languages: [], certificate: false, downloadable: false, plannedDate: '27-11-2026 18:00', delivery: 'unknown', tier: 1, group: 'study' }] } }));
  await page.goto('/certificates');
  await expect(page.locator('#pltServices')).toBeVisible();
  await expect(page.locator('#pltServices [data-service="72"]')).toHaveCount(1); // the 72-78 family once
  await expect(page.locator('#pltServices [data-service="73"]')).toHaveCount(0);
  await expect(page.locator('[data-group]')).toHaveCount(4);
  await page.locator('[data-group="important"] summary').click();
  await expect(page.locator('[data-service="29"] .badge')).toBeVisible();
  await expect(page.locator('#pltDenied a')).toHaveAttribute('href', 'https://platonus.kazatu.kz');
  await expect(page.locator('#pltDenied')).toContainText(lang === 'ru' ? 'Отчисление' : 'Оқудан шығу');
  // a staff-processed application: status + planned date, no PDF button
  const row = page.locator('.plt-cert').filter({ hasText: '#501' });
  await expect(row).toContainText('В работе');
  await expect(row).toContainText('27-11-2026');
  await expect(row.locator('button')).toHaveCount(0);
  await fits(page);
});

test('«Анықтама»: an online service by its schema (no region, «бета»), tier 2 with a second confirmation, closed and «құжатпен ЦОО» rows', async ({ page, lang }) => {
  await mock(page, lang);
  const svc = (id: number, group: string, tier: number, extra: Record<string, unknown>) => ({ id, group, tier, online: false, delivery: 'pdf', days: 0, fields: ['languages'], verified: false,
    name: { kk: `Қызмет ${id}`, ru: `Услуга ${id}`, en: `Service ${id}` }, purpose: { kk: 'п', ru: 'п', en: 'p' }, ...extra });
  await page.route('**/api/me/platonus/services', r => r.fulfill({ json: { perDay: 3, platonusUrl: 'https://platonus.kazatu.kz', denied: [],
    services: [svc(36, 'contracts', 1, { online: true }), svc(29, 'important', 2, { online: true }), svc(-1, 'important', 2, { closed: 'Период подачи на услугу с 13.04.2026 по 19.06.2026', fields: null }), svc(9, 'military', 1, { needsDocs: true })] } }));
  const posts: Record<string, unknown>[] = [];
  await page.route('**/api/me/platonus/certificates', async r => {
    if (r.request().method() === 'POST') {
      posts.push(r.request().postDataJSON());
      return r.fulfill({ status: 201, json: { state: 'pending', application: { id: 700 + posts.length, serviceId: 36, service: 'x', created: '', statusId: 2, status: 'Подана', state: 'pending', languages: [1], certificate: false, downloadable: false } } });
    }
    return r.fulfill({ json: { perDay: 3, usedToday: 0, institute: 'business', serviceId: 73, cached: false, items: [] } });
  });
  await page.goto('/certificates');
  await page.locator('[data-group="contracts"] summary').click();
  await expect(page.locator('[data-service="36"] .badge')).toContainText(lang === 'ru' ? 'бета' : 'бета');
  await page.locator('[data-pick="36"]').click();
  const form = page.locator('#certForm');
  await expect(form).toBeVisible();
  await expect(form.locator('input[placeholder]')).toHaveCount(0); // no organisation / region block for this service
  await form.locator('.plt-langs label').first().click();
  await form.locator('#certNext').click();
  await page.locator('#certAgree').check();
  await page.locator('#certConfirm').click();
  await expect.poll(() => posts.length).toBe(1);
  expect(posts[0]).toMatchObject({ serviceId: 36, confirm: true, agree: true });
  expect(posts[0]).not.toHaveProperty('orgName');
  // tier 2: «Растау» opens the second sheet; nothing is sent until the tick
  await page.locator('[data-group="important"] summary').click();
  await expect(page.locator('[data-service="-1"]')).toContainText('19.06.2026');
  await page.locator('[data-pick="29"]').click();
  await page.locator('#certForm .plt-langs label').first().click();
  await page.locator('#certNext').click();
  await page.locator('#certAgree').check();
  await page.locator('#certConfirm').click();
  await expect(page.locator('#certImportant')).toBeVisible();
  await expect(page.locator('#certConfirmImportant')).toBeDisabled();
  expect(posts.length).toBe(1);
  await page.locator('#certSure').check();
  await page.locator('#certConfirmImportant').click();
  await expect.poll(() => posts.length).toBe(2);
  expect(posts[1]).toMatchObject({ serviceId: 29, confirmImportant: true });
  await page.locator('[data-group="military"] summary').click();
  await expect(page.locator('[data-service="9"]')).toHaveAttribute('data-state', 'docs');
  await expect(page.locator('[data-pick="9"]')).toHaveCount(0);
  await fits(page);
});
