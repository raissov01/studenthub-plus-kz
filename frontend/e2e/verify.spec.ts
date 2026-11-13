/* Verified student status (FEATURE_VERIFY): the profile section (Google first, email code second, dean's office
   third), the public card check page /v and the console queue — at the phone widths, kk and ru, mocked API. */
import type { Page } from '@playwright/test';
import { test, expect, onboard, fits, label } from './fixtures';
import { config } from './content';
import type { Lang } from '../src/lib/types';

const KAZATU = 'Сейфуллин университеті';
const user = (lang: Lang, role = 'student') => ({ id: 777, name: 'Аружан Тест', role, lang, consentAt: '2026-01-01', isAdult: true, university: KAZATU, faculty: 'IT', googleLinked: false });
const TOKEN = 'sc' + 'A'.repeat(32);

async function signedIn(page: Page, lang: Lang, role = 'student') {
  await page.route('**/api/config', route => route.fulfill({ json: { ...config, googleLogin: true, features: { ...config.features, verify: true } } }));
  await page.route('**/api/me', route => route.fulfill({ json: { user: user(lang, role), needsConsent: false, inboxUnread: 0, studentVerified: false, verifiedUntil: null } }));
}

const none = { status: 'none', method: null, university: null, verifiedAt: null, verifiedUntil: null, expiringSoon: false, reason: null, hasPhoto: false, domains: { [KAZATU]: ['kazatu.edu.kz', 'kazatu.kz'] } };

test('profile: Google first, then email code → verified', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await signedIn(page, lang);
  let state: Record<string, unknown> = none;
  const sent: unknown[] = [];
  await page.route('**/api/me/verification**', async route => {
    const req = route.request();
    const path = new URL(req.url()).pathname;
    if (path === '/api/me/verification') return route.fulfill({ json: { verification: state, mailEnabled: true, googleLogin: true } });
    if (path === '/api/me/verification/email') { sent.push(req.postDataJSON()); return route.fulfill({ status: 202, json: { sent: true, email: 'a***@kazatu.edu.kz', expiresInSec: 900 } }); }
    if (path === '/api/me/verification/email/confirm') {
      if (req.postDataJSON().code !== '123456') return route.fulfill({ status: 400, json: { error: { code: 'invalid_code', message: t('Код қате не мерзімі өткен. Жаңа код сұраңыз.', 'Код неверный или устарел. Запросите новый.') } } });
      state = { ...none, status: 'verified', method: 'email', university: KAZATU, verifiedAt: '2026-11-14T05:00:00Z', verifiedUntil: '2027-08-31T19:00:00Z' };
      return route.fulfill({ json: { verification: state } });
    }
    return route.fallback();
  });
  await onboard(page, lang);
  await page.goto('/profile');
  const section = page.locator('#verify');
  await expect(section.getByRole('heading', { name: t('Студент мәртебесі', 'Статус студента') })).toBeVisible();
  const methods = section.locator('#verifyMethods > *');
  await expect(methods).toHaveCount(3);
  await expect(methods.nth(0)).toContainText(t('Университет Google аккаунтымен кіру', 'Войти через Google-аккаунт университета'));
  await expect(methods.nth(0)).toContainText(t('Ұсынылады', 'Рекомендуем'));
  await expect(methods.nth(0)).toHaveAttribute('href', /\/api\/auth\/google\/start\?.*link=1/);
  await expect(methods.nth(1)).toContainText(t('Университет поштасына код', 'Код на университетскую почту'));
  await expect(methods.nth(2)).toContainText(t('Деканат не әкімші растауы', 'Подтверждение деканатом или администратором'));
  await fits(page);

  await methods.nth(1).click();
  const form = page.locator('#verifyEmail');
  await form.getByLabel(t('Университет поштасы', 'Университетская почта')).fill('me@gmail.com');
  await form.getByRole('button', { name: t('Код жіберу', 'Отправить код') }).click();
  await expect(form.getByRole('alert')).toContainText('kazatu.edu.kz');
  expect(sent).toEqual([]);
  await form.getByLabel(t('Университет поштасы', 'Университетская почта')).fill('25b78922@kazatu.edu.kz');
  await form.getByRole('button', { name: t('Код жіберу', 'Отправить код') }).click();
  const code = page.locator('#verifyCode');
  await code.getByLabel(t('Хаттағы код', 'Код из письма')).fill('000000');
  await code.getByRole('button', { name: t('Растау', 'Подтвердить') }).click();
  await expect(code.getByRole('alert')).toContainText(t('Код қате', 'Код неверный'));
  await code.getByLabel(t('Хаттағы код', 'Код из письма')).fill('123456');
  await code.getByRole('button', { name: t('Растау', 'Подтвердить') }).click();
  await expect(section.getByRole('status')).toContainText(t('Расталған', 'Подтверждён'));
  await expect(section.getByRole('status')).toContainText(KAZATU);
  await expect(section.locator('#verifyMethods')).toHaveCount(0);
  expect(sent).toEqual([{ university: KAZATU, email: '25b78922@kazatu.edu.kz' }]);
  await fits(page);
});

test('card check page: valid, expired and a malformed QR', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await signedIn(page, lang);
  const checks: unknown[] = [];
  await page.route('**/api/card/check', async route => {
    const body = route.request().postDataJSON();
    checks.push(body);
    if (body.token === TOKEN) return route.fulfill({ json: { result: 'valid', verified: true, name: 'Аружан Т.', university: KAZATU, verifiedUntil: '2027-08-31T19:00:00Z', checkedAt: '2026-11-14T05:00:00Z' } });
    return route.fulfill({ json: { result: 'expired', verified: false, checkedAt: '2026-11-14T05:00:00Z' } });
  });
  await onboard(page, lang); // the page speaks the device's language (a cashier's phone keeps its own)
  await page.goto(`/v?t=${TOKEN}&d=kofe-10`);
  const card = page.locator('#cardCheck');
  await expect(card.getByRole('heading')).toContainText(t('Расталған студент', 'Подтверждённый студент'));
  await expect(card).toContainText('Аружан Т.');
  await expect(card).toContainText(KAZATU);
  await expect(card).not.toContainText('Тест');
  expect(checks).toEqual([{ token: TOKEN, purpose: 'discount', ref: 'kofe-10' }]);
  await fits(page);

  await page.goto(`/v?t=sc${'B'.repeat(32)}`);
  await expect(page.locator('#cardCheck').getByRole('heading')).toContainText(t('QR-дың мерзімі өткен', 'Срок QR истёк'));
  await expect(page.locator('#cardCheck')).not.toContainText('Аружан');

  await page.goto('/v?t=garbage');
  await expect(page.locator('#cardCheck').getByRole('heading')).toContainText(t('Жарамсыз QR', 'Недействительный QR'));
  expect(checks).toHaveLength(2);
});

test('console: university staff approve and reject from the queue', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await signedIn(page, lang, 'university_staff');
  let items = [
    { id: 1, status: 'pending', university: KAZATU, name: 'Дана Ерлан', faculty: 'IT', course: 2, note: 'ВТ-21', hasPhoto: false, photoUrl: null, reason: null, createdAt: '2026-11-13T05:00:00Z' },
    { id: 2, status: 'pending', university: KAZATU, name: 'Ерлан Дана', faculty: null, course: null, note: null, hasPhoto: false, photoUrl: null, reason: null, createdAt: '2026-11-13T06:00:00Z' },
  ];
  const decisions: unknown[] = [];
  await page.route('**/api/console/**', async route => {
    const req = route.request();
    const path = new URL(req.url()).pathname;
    if (path === '/api/console/verifications') return route.fulfill({ json: { items, scope: KAZATU } });
    const m = path.match(/^\/api\/console\/verifications\/(\d+)$/);
    if (m && req.method() === 'POST') {
      decisions.push({ id: Number(m[1]), ...req.postDataJSON() });
      items = items.filter(i => i.id !== Number(m[1]));
      return route.fulfill({ json: { ok: true } });
    }
    if (path === '/api/console/me') return route.fulfill({ json: { admin: false, moderator: false, blocked: false, moderation: null, cafes: [], printShops: [], clubs: [], university: { name: KAZATU, drafts: 0, published: 0 }, feedback: [], employer: null, ambassador: false, mentor: false } });
    return route.fallback();
  });
  await onboard(page, lang);
  await page.goto('/admin/verify');
  const queue = page.locator('#verifyQueue');
  await expect(queue.locator('.verify-item')).toHaveCount(2);
  const first = queue.locator('.verify-item').first();
  await first.getByRole('button', { name: t('Бас тарту', 'Отклонить') }).click();
  expect(decisions).toEqual([]);
  await first.getByRole('button', { name: t('Растау', 'Подтвердить') }).click();
  await expect(queue.locator('.verify-item')).toHaveCount(1);
  const last = queue.locator('.verify-item').first();
  await last.getByLabel(t('Бас тарту себебі', 'Причина отказа')).fill('Фото анық емес');
  await last.getByRole('button', { name: t('Бас тарту', 'Отклонить') }).click();
  await expect(queue.getByText(t('Қаралатын өтініш жоқ', 'Нет заявок на рассмотрение'))).toBeVisible();
  expect(decisions).toEqual([{ id: 1, approve: true, reason: '' }, { id: 2, approve: false, reason: 'Фото анық емес' }]);
  await fits(page);
});
