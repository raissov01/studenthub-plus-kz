/* Sign-in and the Platonus link through WhatsApp (docs/WA_SIGNUP.md). The bot dialog and the server rules run in Go
   tests against a real Postgres; here the browser side with a mocked API: the «WhatsApp арқылы кіру» button exists only
   while the feature is on, the number/code form answers the same whatever the account, and the one-time link page spends
   its token only on the button, keeps it out of the address bar and moves on to the Platonus tab. */
import type { Page } from '@playwright/test';
import { test, expect, label, onboard, openSignIn } from './fixtures';
import { config } from './content';

const TOKEN = 'Zx9_-' + 'A'.repeat(38);
const on = { ...config, botNumber: '77011234567', features: { ...config.features, whatsapp: true, whatsapp_private: true, wa_signup: true } };

const user = (lang: string) => ({
  id: 902, telegramId: null, email: null, emailVerified: false, name: 'Данияр WA', lang, role: 'student', university: 'KATU', faculty: 'IT',
  course: 2, city: null, consentAt: '2026-12-01T00:00:00Z', isAdult: null, createdAt: '2026-12-01T00:00:00Z', scopes: [], blocked: false,
});

async function enable(page: Page) {
  await page.route('**/api/config', route => route.fulfill({ json: on }));
}

test('the WhatsApp button is hidden while the feature is off', async ({ page, lang }) => {
  await onboard(page, lang);
  await openSignIn(page);
  await expect(page.getByRole('dialog').locator('#waSignIn')).toHaveCount(0);
});

test('number, code, signed in: the same screen whatever the number', async ({ page, lang }) => {
  await enable(page);
  let signedIn = false;
  await page.route('**/api/me', route => route.fulfill({ json: signedIn ? { user: user(lang), needsConsent: false, inboxUnread: 0 } : { user: null, needsConsent: false } }));
  const requests: unknown[] = [];
  await page.route('**/api/auth/whatsapp/request', route => { requests.push(route.request().postDataJSON()); return route.fulfill({ json: { ok: true, ttlSeconds: 300 } }); });
  let tries = 0;
  await page.route('**/api/auth/whatsapp/verify', route => {
    const body = route.request().postDataJSON();
    if (body.code !== '12345678' || ++tries > 5) return route.fulfill({ status: 400, json: { error: { code: 'invalid_code', message: 'Код қате немесе мерзімі өткен.' } } });
    signedIn = true;
    return route.fulfill({ json: { user: user(lang), needsConsent: false } });
  });
  await onboard(page, lang);
  await openSignIn(page);
  const dialog = page.getByRole('dialog');
  await dialog.locator('#waSignIn').click();
  const send = dialog.getByRole('button', { name: label(lang, 'Код алу', 'Получить код') });
  await expect(send).toBeDisabled();
  await dialog.locator('#waPhone').fill('+7 701 123 45 67');
  await send.click();
  expect(requests).toEqual([{ phone: '+7 701 123 45 67' }]);
  // it does not say whether the number has an account
  await expect(dialog.locator('#waCodeNote')).toContainText(label(lang, 'Егер бұл нөмірге', 'Если к этому номеру'));
  await expect(dialog.locator('#waResend')).toBeDisabled();
  const go = dialog.getByRole('button', { name: label(lang, 'Кіру', 'Войти'), exact: true });
  await expect(go).toBeDisabled();
  await dialog.locator('#waCode').fill('00000000');
  await go.click();
  await expect(dialog.getByRole('alert')).toBeVisible();
  await expect(dialog.locator('#waCode')).toHaveValue('');
  await dialog.locator('#waCode').fill('1234 5678');
  await go.click();
  await expect(page.locator('.toast')).toHaveText(label(lang, 'Кірдіңіз', 'Вы вошли'));
  await expect(dialog).toHaveCount(0);
});

test('a malformed number never leaves the browser', async ({ page, lang }) => {
  await enable(page);
  let calls = 0;
  await page.route('**/api/auth/whatsapp/request', route => { calls++; return route.fulfill({ json: { ok: true } }); });
  await onboard(page, lang);
  await openSignIn(page);
  const dialog = page.getByRole('dialog');
  await dialog.locator('#waSignIn').click();
  await dialog.locator('#waPhone').fill('12345');
  await expect(dialog.getByRole('button', { name: label(lang, 'Код алу', 'Получить код') })).toBeDisabled();
  expect(calls).toBe(0);
});

async function seedLang(page: Page, lang: string) {
  // the link page has no onboarding: the device language comes from the saved state
  await page.addInitScript(l => { try { localStorage.setItem('studenthub.v1', JSON.stringify({ v: 1, lang: l })); } catch { /* ignore */ } }, lang);
}

const peek = { name: 'Данияр WA', tail: '67', userId: 902 };

test('the one-time link: whose account, a code from the chat, then the token is spent', async ({ page, lang }) => {
  await seedLang(page, lang);
  await enable(page);
  const calls: string[] = [];
  let link: unknown = null;
  await page.route('**/api/auth/whatsapp/link/peek', route => { calls.push('peek'); return route.fulfill({ json: peek }); });
  await page.route('**/api/auth/whatsapp/link/code', route => { calls.push('code'); return route.fulfill({ json: { ok: true, ttlSeconds: 300 } }); });
  await page.route('**/api/auth/whatsapp/link', route => { calls.push('link'); link = route.request().postDataJSON(); return route.fulfill({ json: { ok: true, redirect: '/grades?t=platonus' } }); });
  await page.goto('/wa-link#t=' + TOKEN);
  const go = page.locator('#waLinkGo');
  await expect(page.locator('#waLinkWho')).toContainText('Данияр WA');
  await expect(page.locator('#waLinkWho')).toContainText('67');
  await expect(go).toBeEnabled();
  // opening the page spent nothing and asked for no code; the token left the address bar
  expect(calls).toEqual(['peek']);
  await expect(page).toHaveURL(/\/wa-link$/);
  expect(await page.evaluate(() => window.location.hash)).toBe('');
  await go.click();
  await expect(page.locator('#waLinkCodeForm')).toBeVisible();
  expect(calls).toEqual(['peek', 'code']);
  await expect(page.locator('#waLinkConfirm')).toBeDisabled();
  await page.locator('#waLinkCode').fill('1234 5678');
  await page.locator('#waLinkConfirm').click();
  await expect(page.locator('#waLinkDone')).toContainText(label(lang, 'WhatsApp-қа оралыңыз', 'вернитесь в WhatsApp'));
  expect(link).toEqual({ token: TOKEN, code: '12345678', replace: false });
  expect(await page.locator('#waLinkNext').getAttribute('href')).toBe('/grades?t=platonus');
  expect(await page.evaluate(() => window.sessionStorage.getItem('siva.waReturn'))).toBe('1');
});

test('a wrong code keeps the form; a spent link, a missing token and an off-site redirect', async ({ page, lang }) => {
  await seedLang(page, lang);
  await enable(page);
  await page.route('**/api/auth/whatsapp/link/peek', route => route.fulfill({ json: peek }));
  await page.route('**/api/auth/whatsapp/link/code', route => route.fulfill({ json: { ok: true, ttlSeconds: 300 } }));
  let tries = 0;
  await page.route('**/api/auth/whatsapp/link', route => {
    if (++tries === 1) return route.fulfill({ status: 400, json: { error: { code: 'invalid_code', message: 'Код қате немесе мерзімі өткен.' } } });
    return route.fulfill({ json: { ok: true, redirect: '//evil.example/x' } });
  });
  await page.goto('/wa-link?a=1#t=' + TOKEN);
  await page.locator('#waLinkGo').click();
  await page.locator('#waLinkCode').fill('00000000');
  await page.locator('#waLinkConfirm').click();
  await expect(page.locator('#waLinkCodeForm [role=alert]')).toBeVisible(); // not getByRole: Next's route announcer is an alert too
  await expect(page.locator('#waLinkCodeForm')).toBeVisible();
  await page.locator('#waLinkCode').fill('12345678');
  await page.locator('#waLinkConfirm').click();
  expect(await page.locator('#waLinkNext').getAttribute('href')).toBe('/grades?t=platonus');

  // an unknown or spent link
  await page.unroute('**/api/auth/whatsapp/link/peek');
  await page.route('**/api/auth/whatsapp/link/peek', route => route.fulfill({ status: 400, json: { error: { code: 'invalid_link', message: 'Сілтеме жарамсыз.' } } }));
  await page.goto('/wa-link?b=1#t=' + TOKEN);
  await expect(page.locator('#waLinkBad')).toBeVisible();
  await expect(page.locator('#waLinkGo')).toHaveCount(0);
  // no token at all
  await page.goto('/wa-link?c=1');
  await expect(page.locator('#waLinkBad')).toBeVisible();
});

test('another account open in this browser: switching needs an explicit tick', async ({ page, lang }) => {
  await seedLang(page, lang);
  await enable(page);
  await page.route('**/api/me', route => route.fulfill({ json: { user: { ...user(lang), id: 1, name: 'Басқа аккаунт' }, needsConsent: false, inboxUnread: 0 } }));
  await page.route('**/api/auth/whatsapp/link/peek', route => route.fulfill({ json: peek }));
  await page.route('**/api/auth/whatsapp/link/code', route => route.fulfill({ json: { ok: true, ttlSeconds: 300 } }));
  let body: unknown = null;
  await page.route('**/api/auth/whatsapp/link', route => { body = route.request().postDataJSON(); return route.fulfill({ json: { ok: true, redirect: '/grades?t=platonus' } }); });
  await page.goto('/wa-link#t=' + TOKEN);
  const tick = page.locator('#waLinkReplace');
  await expect(tick).toBeVisible();
  await expect(page.locator('#waLinkGo')).toBeDisabled();
  await tick.check();
  await expect(page.locator('#waLinkGo')).toBeEnabled();
  await page.locator('#waLinkGo').click();
  await page.locator('#waLinkCode').fill('12345678');
  await page.locator('#waLinkConfirm').click();
  await expect(page.locator('#waLinkDone')).toBeVisible();
  expect(body).toEqual({ token: TOKEN, code: '12345678', replace: true });
});
