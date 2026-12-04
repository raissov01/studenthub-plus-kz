/* «Platonus арқылы кіру» on the sign-in sheet, the password prompt after the consent screen of a new account, the
   «Бағаларың SIVA-да өзі көрінсін» nudge and the Бағалар list fed by the Platonus gradebook. Mocked API. */
import type { Page } from '@playwright/test';
import { test, expect, onboard, fits, label, openSignIn } from './fixtures';
import { config } from './content';

const UNIS = [{ id: 'kazatu', name: 'KATU', names: { kk: 'ҚАТУ', ru: 'КАТУ' } }];
const cfg = (extra: Record<string, unknown> = {}) => ({ ...config, platonusLogin: true, platonusConnect: true, platonusUniversities: UNIS, ...extra });
const user = (lang: string, extra: Record<string, unknown> = {}) => ({
  id: 901, telegramId: null, email: null, emailVerified: false, platonusLinked: true, username: null, name: null, lang, role: 'student',
  university: 'Сейфуллин университеті', faculty: null, course: null, city: null, consentAt: '2026-10-01T00:00:00Z', isAdult: true,
  createdAt: '2026-10-01T00:00:00Z', scopes: [], blocked: false, ...extra,
});
const LOGIN = '25B12345@kazatu.edu.kz';
const PASS = 'p@ss-w0rd-secret';

async function openPlatonus(page: Page) {
  await openSignIn(page);
  const dialog = page.getByRole('dialog');
  await dialog.locator('#platonusSignIn').click();
  return dialog;
}

test('sign-in sheet: Platonus button next to Google, form with the opted-in checkbox, 390px fits', async ({ page, lang }) => {
  await page.route('**/api/config', r => r.fulfill({ json: cfg({ googleLogin: true }) }));
  await onboard(page, lang);
  await openSignIn(page);
  const dialog = page.getByRole('dialog');
  await expect(dialog.locator('#platonusSignIn')).toContainText(label(lang, 'Platonus арқылы кіру', 'Войти через Platonus'));
  await expect(dialog.locator('.btn-google')).toBeVisible();
  await dialog.locator('#platonusSignIn').click();
  await expect(dialog.locator('#plSiUniOne')).toHaveText(label(lang, 'ҚАТУ', 'КАТУ'));
  await expect(dialog.getByLabel(label(lang, 'Университет email, мысалы 25B12345@kazatu.edu.kz', 'Email университета, например 25B12345@kazatu.edu.kz'))).toBeVisible();
  await expect(dialog.locator('#plSiKeep')).not.toBeChecked(); // connecting the data is an explicit choice
  await expect(dialog.locator('#plSiWhat')).toContainText(label(lang, 'университеттің оқу жүйесі', 'учебная система университета'));
  await expect(dialog.locator('#platonusSignInForm')).toContainText(label(lang, 'ресми емес', 'неофициальное'));
  await expect(dialog.getByRole('button', { name: label(lang, 'Кіру', 'Войти'), exact: true })).toBeDisabled();
  await fits(page);
});

test('sign-in button is hidden while platonusLogin is off', async ({ page, lang }) => {
  await page.route('**/api/config', r => r.fulfill({ json: cfg({ platonusLogin: false }) }));
  await onboard(page, lang);
  await openSignIn(page);
  await expect(page.getByRole('dialog').getByRole('heading')).toBeVisible();
  await expect(page.locator('#platonusSignIn')).toHaveCount(0);
});

test('new account: sign in, consent, the password once more, connected; the password is never stored', async ({ page, lang }) => {
  await page.route('**/api/config', r => r.fulfill({ json: cfg() }));
  let me: unknown = { user: null, needsConsent: false };
  await page.route('**/api/me', r => r.fulfill({ json: me }));
  const posts: Record<string, unknown>[] = [];
  await page.route('**/api/auth/platonus', r => {
    posts.push(r.request().postDataJSON());
    me = { user: user(lang, { consentAt: null }), needsConsent: true };
    return r.fulfill({ json: { ...(me as object), platonusImport: { status: 'skipped', reason: 'consent' } } });
  });
  await page.route('**/api/me/consent', r => { me = { user: user(lang), needsConsent: false }; return r.fulfill({ json: me }); });
  await page.route('**/api/me/platonus', r => {
    if (r.request().method() !== 'POST') return r.fulfill({ json: { connected: false, status: 'none', connectedAt: null, lastCheckedAt: null } });
    posts.push(r.request().postDataJSON());
    return r.fulfill({ json: { user: user(lang), platonusImport: { status: 'active', loginMask: '2***5' } } });
  });
  await onboard(page, lang);
  const dialog = await openPlatonus(page);
  await dialog.locator('#plSiKeep').check();
  await dialog.locator('#plSiLogin').fill(LOGIN);
  await dialog.locator('#plSiPass').fill(PASS);
  await dialog.getByRole('button', { name: label(lang, 'Кіру', 'Войти'), exact: true }).click();
  // consent first
  await expect(dialog.getByRole('heading', { name: label(lang, 'Аккаунт және деректеріңіз', 'Аккаунт и ваши данные') })).toBeVisible();
  expect(posts[0]).toMatchObject({ university: 'kazatu', login: LOGIN, password: PASS, import: ['session'] });
  await dialog.locator('input[name="adult"]').first().check();
  await dialog.locator('.consent ~ label.check input, label.check:has-text("' + label(lang, 'Келісемін', 'Согласен(на)') + '") input').first().check();
  await dialog.getByRole('button', { name: label(lang, 'Растау', 'Подтвердить'), exact: true }).click();
  // then the password again: login is shown, the password field is empty
  const re = dialog.locator('#platonusReenter');
  await expect(re).toBeVisible();
  await expect(re).toContainText(LOGIN);
  await expect(re.locator('#plRePass')).toHaveValue('');
  await re.locator('#plRePass').fill(PASS);
  await re.getByRole('button', { name: label(lang, 'Қосу', 'Подключить'), exact: true }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(page.locator('body')).toContainText(label(lang, 'Platonus қосылды', 'Platonus подключён'));
  expect(posts[1]).toMatchObject({ university: 'kazatu', login: LOGIN, password: PASS, import: ['session'] });
  // nothing on the device keeps the password
  const dump = await page.evaluate(() => JSON.stringify([{ ...localStorage }, { ...sessionStorage }]));
  expect(dump).not.toContain(PASS);
});

test('new account that did not opt in: no password prompt after consent', async ({ page, lang }) => {
  await page.route('**/api/config', r => r.fulfill({ json: cfg() }));
  let me: unknown = { user: null, needsConsent: false };
  await page.route('**/api/me', r => r.fulfill({ json: me }));
  let body: Record<string, unknown> = {};
  await page.route('**/api/auth/platonus', r => { body = r.request().postDataJSON(); me = { user: user(lang, { consentAt: null }), needsConsent: true }; return r.fulfill({ json: me }); });
  await page.route('**/api/me/consent', r => { me = { user: user(lang), needsConsent: false }; return r.fulfill({ json: me }); });
  await page.route('**/api/me/platonus', r => r.fulfill({ json: { connected: false, status: 'none', connectedAt: null, lastCheckedAt: null } }));
  await onboard(page, lang);
  const dialog = await openPlatonus(page);
  await dialog.locator('#plSiKeep').uncheck();
  await dialog.locator('#plSiLogin').fill(LOGIN);
  await dialog.locator('#plSiPass').fill(PASS);
  await dialog.getByRole('button', { name: label(lang, 'Кіру', 'Войти'), exact: true }).click();
  await expect(dialog.getByRole('heading', { name: label(lang, 'Аккаунт және деректеріңіз', 'Аккаунт и ваши данные') })).toBeVisible();
  expect(body).not.toHaveProperty('import');
  await dialog.locator('input[name="adult"]').first().check();
  await dialog.locator('label.check:has-text("' + label(lang, 'Келісемін', 'Согласен(на)') + '") input').check();
  await dialog.getByRole('button', { name: label(lang, 'Растау', 'Подтвердить'), exact: true }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(page.locator('#platonusReenter')).toHaveCount(0);
});

for (const keep of [false, true]) test(`existing account: sign-in with import ${keep ? 'selected' : 'cleared'}`, async ({ page, lang }) => {
  await page.route('**/api/config', r => r.fulfill({ json: cfg() }));
  let me: unknown = { user: null, needsConsent: false };
  await page.route('**/api/me', r => r.fulfill({ json: me }));
  let body: Record<string, unknown> = {};
  await page.route('**/api/auth/platonus', r => {
    body = r.request().postDataJSON();
    me = { user: user(lang), needsConsent: false, inboxUnread: 0 };
    return r.fulfill({ json: keep ? { ...(me as object), platonusImport: { status: 'active', loginMask: '2***5' } } : me });
  });
  await page.route('**/api/me/platonus', r => r.fulfill({ json: { connected: true, status: 'active', university: 'kazatu', loginMask: '2***5', connectedAt: null, lastCheckedAt: null } }));
  await page.route('**/api/me/notifications**', r => r.fulfill({ json: { items: [], unread: 0 } }));
  await onboard(page, lang);
  const dialog = await openPlatonus(page);
  if (keep) await dialog.locator('#plSiKeep').check();
  else {
    await dialog.locator('#plSiKeep').uncheck();
    await expect(dialog).toContainText(label(lang, 'тек кіру үшін', 'только для этого входа'));
  }
  await dialog.locator('#plSiLogin').fill(LOGIN);
  await dialog.locator('#plSiPass').fill(PASS);
  await dialog.getByRole('button', { name: label(lang, 'Кіру', 'Войти'), exact: true }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  expect(body).toMatchObject({ university: 'kazatu', login: LOGIN });
  if (keep) expect(body.import).toEqual(['session']);
  else expect(body).not.toHaveProperty('import');
  const note = keep ? label(lang, 'Кірдіңіз, Platonus қосылды', 'Вы вошли, Platonus подключён') : label(lang, 'Кірдіңіз', 'Вы вошли');
  await expect(page.getByText(note, { exact: true })).toBeVisible();
  await expect(page.locator('#platonusReenter')).toHaveCount(0);
});

test('invalid credentials: the message stays in the form and the password field is empty', async ({ page, lang }) => {
  await page.route('**/api/config', r => r.fulfill({ json: cfg() }));
  await page.route('**/api/auth/platonus', r => r.fulfill({ status: 401, json: { error: { code: 'platonus_invalid', message: 'server text' } } }));
  await onboard(page, lang);
  const dialog = await openPlatonus(page);
  await dialog.locator('#plSiLogin').fill(LOGIN);
  await dialog.locator('#plSiPass').fill('wrong');
  await dialog.getByRole('button', { name: label(lang, 'Кіру', 'Войти'), exact: true }).click();
  await expect(dialog.getByRole('alert')).toContainText(label(lang, 'Platonus логині немесе құпиясөзі қате', 'Неверный логин или пароль Platonus'));
  await expect(dialog.locator('#plSiPass')).toHaveValue('');
  await expect(dialog.locator('#platonusSignInForm')).toBeVisible();
});

/* ---------- the nudge ---------- */
const LINK = (status: string) => ({ connected: status === 'active', status, university: 'kazatu', loginMask: '2***5', connectedAt: null, lastCheckedAt: null });
async function signedIn(page: Page, lang: string, status: 'none' | 'active' | 'expired', uni = 'Сейфуллин университеті', data: unknown = { status, manualEvery: 600, sync: { dailyAt: null, semesterAt: null, semesterKey: null, status: null, error: null, running: false }, data: {} }) {
  await page.route('**/api/config', r => r.fulfill({ json: cfg() }));
  await page.route('**/api/me', r => r.fulfill({ json: { user: user(lang, { university: uni }), needsConsent: false, inboxUnread: 0 } }));
  await page.route('**/api/me/platonus', r => r.fulfill({ json: LINK(status) }));
  await page.route('**/api/me/platonus/data', r => r.fulfill({ json: data }));
  await page.route('**/api/me/notifications**', r => r.fulfill({ json: { items: [], unread: 0 } }));
}

test('nudge: shows on home and Бағалар for an unconnected KATU student; «Кейін» hides it for good on this device', async ({ page, lang }) => {
  await signedIn(page, lang, 'none');
  await onboard(page, lang);
  const card = page.locator('#pltNudge');
  await expect(card).toBeVisible();
  await expect(card).toContainText(label(lang, 'Бағаларың SIVA-да өзі көрінсін', 'Пусть оценки сами появляются в SIVA'));
  // on «Бүгін» it is the solid banner card with a white «Қосу» pill (owner's Figma)
  await expect(card.locator('#pltNudgeGo')).toHaveText(label(lang, 'Қосу', 'Подключить'));
  await expect(card).toHaveClass(/home-banner/);
  await fits(page);
  // the button opens the connect form in a sheet, no navigation to Settings
  await card.locator('#pltNudgeGo').click();
  await expect(page.locator('#platonusConnectForm')).toBeVisible();
  await expect(page).not.toHaveURL(/settings/);
  await page.locator('#platonusConnectForm').getByRole('button', { name: label(lang, 'Бас тарту', 'Отмена'), exact: true }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await page.goto('/grades');
  await expect(page.locator('#pltNudge')).toBeVisible();
  await page.locator('#pltNudgeLater').click();
  await expect(page.locator('#pltNudge')).toHaveCount(0);
  await page.goto('/');
  await expect(page.locator('#pltNudge')).toHaveCount(0);
});

test('nudge: expired session says so; a connected student or another university sees nothing', async ({ page, lang }) => {
  await signedIn(page, lang, 'expired');
  await onboard(page, lang);
  await expect(page.locator('#pltNudge')).toContainText(label(lang, 'Platonus сессиясы аяқталды', 'Сессия Platonus истекла'));
  await expect(page.locator('#pltNudgeGo')).toHaveText(label(lang, 'Қайта кіру', 'Войти снова'));
});

test('nudge: hidden when Platonus is connected', async ({ page, lang }) => {
  await signedIn(page, lang, 'active');
  await onboard(page, lang);
  await expect(page.locator('#homeToday')).toBeVisible();
  await expect(page.locator('#pltNudge')).toHaveCount(0);
});

test('nudge: hidden for a student of another university', async ({ page, lang }) => {
  await signedIn(page, lang, 'none', 'Astana IT University');
  await onboard(page, lang);
  await expect(page.locator('#homeToday')).toBeVisible();
  await expect(page.locator('#pltNudge')).toHaveCount(0);
});

test('nudge: after three «Кейін» the home stops, Бағалар keeps a small entry', async ({ page, lang }) => {
  await signedIn(page, lang, 'none');
  await page.addInitScript(() => { try { window.localStorage.setItem('studenthub.pltNudge', JSON.stringify({ until: 0, count: 3 })); } catch { /* ignore */ } });
  await onboard(page, lang);
  await expect(page.locator('#homeToday')).toBeVisible();
  await expect(page.locator('#pltNudge')).toHaveCount(0);
  await page.goto('/grades');
  await expect(page.locator('#pltNudge')).toHaveCount(0);
  await expect(page.locator('#pltNudgeEntry')).toBeVisible();
});

/* ---------- Бағалар fed by the gradebook ---------- */
const GB = (subjects: unknown[]) => ({ status: 'active', manualEvery: 600, sync: { dailyAt: null, semesterAt: null, semesterKey: null, status: 'ok', error: null, running: false },
  data: { gradebook: { fetchedAt: '2026-11-23T05:00:00Z', data: { year: 2026, term: 1, subjects } } } });
const subj = (name: string, rk1: string, rk2: string) => ({ name, groups: [], tk1: '', rk1, r1: '', tk2: '', rk2, r2: '', admission: '', finalControl: '', finalPercent: '', finalLetter: '', coursework: '', practice: '', research: '', columns: {} });

test('Бағалар: the gradebook adds its subjects with РК1/РК2 and keeps a typed value, the exam maths use them', async ({ page, lang }) => {
  await signedIn(page, lang, 'active', 'Сейфуллин университеті', GB([subj('Математика', '78', '85'), subj('Физика', '', '')]));
  await onboard(page, lang);
  await page.goto('/grades');
  // the gradebook is the main content; the device calculator folds under «Өз есептеуім»
  await expect(page.locator('#gradebook')).toContainText('Математика');
  await page.locator('#gradeOwn > summary').click();
  const list = page.locator('#gradeList');
  await expect(list).toContainText('Математика');
  await expect(list).toContainText('Физика');
  await expect(list.locator('.badge', { hasText: 'Platonus' }).first()).toBeVisible();
  await expect(list).toContainText(lang === 'ru' ? 'рейтинг допуска 81.5' : 'рұқсат рейтингі 81.5');
  await list.getByRole('button', { name: /Математика/ }).click();
  await expect(page.locator('#gRk1')).toHaveValue('78');
  await expect(page.locator('#gRk2')).toHaveValue('85');
  await expect(page.locator('#gradeNeedTable')).toBeVisible();
  // a typed value is kept and the Platonus one is shown beside it
  await page.locator('#gRk1').fill('60');
  await expect(page.locator('#gRk1Pl')).toContainText('Platonus: 78');
  await page.reload();
  await expect(page.locator('#gRk1')).toHaveValue('60');
  await expect(page.locator('#gRk2')).toHaveValue('85');
  await page.locator('#gRk1Pl button').click();
  await expect(page.locator('#gRk1')).toHaveValue('78');
});

test('Бағалар: «Жаңарту» refreshes Platonus now (POST /api/me/platonus/sync); the 10-minute limit says so', async ({ page, lang }) => {
  await signedIn(page, lang, 'active', 'Сейфуллин университеті', GB([subj('Математика', '78', '85')]));
  let calls = 0;
  await page.route('**/api/me/platonus/sync', r => {
    calls++;
    return calls === 1 ? r.fulfill({ status: 202, json: { running: true } })
      : r.fulfill({ status: 429, json: { error: { code: 'rate_limited', message: '' } } });
  });
  await onboard(page, lang);
  await page.goto('/grades');
  const btn = page.locator('#gradesSync');
  await expect(btn).toHaveText(label(lang, 'Жаңарту', 'Обновить'));
  await btn.click();
  await expect(page.locator('.toast')).toContainText(label(lang, 'Жаңартылуда…', 'Обновляем…'));
  expect(calls).toBe(1);
  await expect(btn).toBeEnabled({ timeout: 15_000 }); // the data says it is not running any more: done
  await btn.click();
  await expect(page.locator('#gradesSyncErr')).toContainText(label(lang, 'Жаңартуды 10 минутта бір рет қана жасауға болады.', 'Обновлять можно раз в 10 минут.'));
  await fits(page);
});

test('Бағалар: no «Жаңарту» without a Platonus link', async ({ page, lang }) => {
  await signedIn(page, lang, 'none');
  await onboard(page, lang);
  await page.goto('/grades');
  await expect(page.locator('#gradeList, #gradeEmptyPlt, .empty').first()).toBeVisible();
  await expect(page.locator('#gradesSync')).toHaveCount(0);
});

test('Бағалар empty states: gradebook empty, connect offer with the same form, manual text', async ({ page, lang }) => {
  await signedIn(page, lang, 'active', 'Сейфуллин университеті', GB([]));
  await onboard(page, lang);
  await page.goto('/grades');
  await expect(page.locator('#gradeEmptyPlt')).toContainText(label(lang, 'Platonus журналында бұл семестрге баға әлі жоқ', 'В журнале Platonus за этот семестр оценок пока нет'));
  await expect(page.locator('body')).not.toContainText(/сабақ кестесінен алынады|берутся из расписания/);
});

test('Бағалар empty state: not connected offers Platonus (inline form), not the timetable', async ({ page, lang }) => {
  await signedIn(page, lang, 'none');
  await onboard(page, lang);
  await page.goto('/grades');
  await expect(page.locator('#gradeEmptyPlt')).toHaveText(label(lang, 'Platonus-ты қоссаңыз, пәндер мен бағалар өзі түседі', 'Если подключить Platonus, предметы и оценки появятся сами'));
  await page.locator('#gradeEmptyConnect').click();
  await expect(page.locator('#platonusConnectForm')).toBeVisible();
});
