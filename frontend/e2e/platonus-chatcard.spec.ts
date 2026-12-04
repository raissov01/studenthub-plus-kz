/* AI chat certificate card: «sent» only after the server accepted the request; every error keeps the card editable.
   The «Анықтама» screen shows the same list and form. Mocked API. */
import type { Page } from '@playwright/test';
import { test, expect, label } from './fixtures';
import { config } from './content';

const user = (lang: string) => ({ id: 616, name: 'Дана Ерлан', role: 'student', lang, consentAt: '2026-01-01', isAdult: true, university: 'Сейфуллин университеті', faculty: 'business', course: 2, platonusLinked: true });
const app = { id: 900777, serviceId: 73, service: 'СПРАВКА', created: '24-11-2026 10:11', statusId: 4, status: '', state: 'pending', languages: [2], certificate: true, downloadable: false };

async function base(page: Page, lang: string) {
  // a Platonus-linked account skips onboarding (its profile is filled from Platonus): set the device language directly
  await page.addInitScript(l => { try { if (!sessionStorage.getItem('langSeed')) { sessionStorage.setItem('langSeed', '1'); localStorage.setItem('studenthub.v1', JSON.stringify({ v: 1, lang: l })); } } catch { /* ignore */ } }, lang);
  await page.route('**/api/me/platonus/services', route => route.fulfill({ json: { services: [], denied: [], platonusUrl: 'https://platonus.kazatu.kz', perDay: 3 } }));
  await page.route('**/api/config', route => route.fulfill({ json: { ...config, platonusConnect: true, platonusUniversities: [{ id: 'kazatu', name: 'KATU', names: { kk: 'ҚАТУ', ru: 'КАТУ' } }] } }));
  await page.route('**/api/me', route => route.fulfill({ json: { user: user(lang), needsConsent: false, inboxUnread: 0 } }));
  await page.route('**/api/me/platonus', route => route.fulfill({ json: { connected: true, status: 'active', university: 'kazatu', loginMask: 'b.***li' } }));
  await page.route('**/api/me/notifications**', route => route.fulfill({ json: { items: [], unread: 0 } }));
  await page.route('**/api/me/platonus/data', route => route.fulfill({ json: { status: 'active', manualEvery: 600, sync: { dailyAt: null, semesterAt: null, semesterKey: null, status: null, error: null, running: false }, data: {} } }));
  await page.route('**/api/me/platonus/regions**', route => route.fulfill({ json: { items: [{ id: 1889, name: '710000000 г.Астана' }] } }));
}

test('chat card: errors keep the draft editable and an unconfirmed application stays pending', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await page.clock.install();
  await base(page, lang);
  await page.route('**/api/chat', route => route.fulfill({ json: { text: 'Draft ready', action: { type: 'platonus_certificate', draft: { languages: [2], orgName: 'Halyk Bank', orgType: 3, regionQuery: 'Астана' } } } }));
  const replies: { status: number; json: unknown }[] = [
    { status: 409, json: { error: { code: 'platonus_expired', message: 'expired' } } },
    { status: 409, json: { error: { code: 'cert_in_progress', message: 'another request is running' } } },
    { status: 202, json: { state: 'unknown' } }, // no application id: not proof of anything
    { status: 202, json: { applicationId: app.id, state: 'unknown', trackingRef: 'original-provider-reference' } },
  ];
  let posts = 0;
  let observed = { ...app, statusId: 0, state: 'unknown' };
  let trackingRef = 'original-provider-reference';
  await page.route('**/api/me/platonus/certificates**', async route => {
    if (route.request().method() === 'POST') { const r = replies[Math.min(posts++, replies.length - 1)]; return route.fulfill(r); }
    return route.fulfill({ json: { items: [observed], trackingRef, perDay: 3, usedToday: 0, institute: 'business', serviceId: 73, cached: false } });
  });
  await page.goto('/chat');
  await page.locator('#chatIn').fill('справка');
  await page.locator('#composer button[type=submit]').click();
  const card = page.locator('#certChatCard');
  await expect(card).toBeVisible();
  await expect(card.locator('#certOrgShown')).toHaveText('Halyk Bank');
  await page.clock.runFor(500);
  await card.getByRole('button', { name: '710000000 г.Астана' }).click();
  const confirm = card.locator('#certConfirm');
  await expect(confirm, 'disabled until «ознакомлен» is ticked').toBeDisabled();
  await card.locator('#certAgree').check();
  await expect(confirm).toBeEnabled();

  await confirm.click();
  await expect(card.getByRole('alert').filter({ hasText: t('Platonus сессиясы аяқталды', 'Сессия Platonus истекла') })).toBeVisible();
  await expect(card.getByRole('alert').first()).toContainText('expired');

  await expect(card.locator('#certRelogin')).toBeVisible();
  await expect(page.locator('#certChatDone')).toHaveCount(0);
  await expect(confirm).toBeEnabled();

  await confirm.click();
  await expect(card).toContainText('another request is running');
  await expect(page.locator('#certChatDone')).toHaveCount(0);

  await confirm.click();
  await expect(card).toContainText(t('Сервер өтінімді қабылдағанын растамады', 'Сервер не подтвердил приём заявки'));
  await expect(page.locator('#certChatDone')).toHaveCount(0);
  expect(posts).toBe(3);

  await confirm.click();
  const tracking = page.locator('#certChatDone');
  const sent = t('Анықтама өтінімі жіберілді', 'Заявка на справку отправлена');
  await expect(tracking).toContainText(t('Өтінімнің күйі тексерілуде', 'Статус заявки проверяется'));
  await expect(tracking.locator('.plt-cert')).toHaveCount(1);
  await expect(tracking).not.toContainText(sent);

  observed = app;
  trackingRef = 'other-provider-reference';
  await page.clock.runFor(20_500);
  await expect(tracking.locator('.plt-cert')).toHaveCount(0);
  await expect(tracking).not.toContainText(sent);

  trackingRef = 'original-provider-reference';
  await page.clock.runFor(20_500);
  await expect(tracking).toContainText(sent);
  expect(posts).toBe(4);
});

test('«Анықтама» screen: the certificate list and form on their own page', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await base(page, lang);
  await page.route('**/api/me/platonus/certificates', route => route.fulfill({ json: { items: [app], perDay: 3, usedToday: 1, institute: 'business', serviceId: 73, cached: false } }));
  await page.goto('/certificates');
  await expect(page.locator('#pltCerts')).toBeVisible();
  await expect(page.locator('.plt-cert')).toHaveCount(1);
  await expect(page.locator('#certStart')).toHaveText(new RegExp(t('Анықтама алу', 'Получить справку')));
});
