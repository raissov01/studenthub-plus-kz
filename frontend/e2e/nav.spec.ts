import type { Page } from '@playwright/test';
import { test, expect, onboard, fits, label, deviceState, seedTimetable, hubRow, openTab } from './fixtures';
import { config, opportunity } from './content';
import { CONFIG } from '../src/lib/config';
import { LEGACY_DESTINATIONS, MODULES } from '../src/lib/nav';
import type { Lang } from '../src/lib/types';

/* The information architecture (src/lib/nav.ts): five tabs with hub pages, every module reachable from its hub and
   from search «Бөлімдер», switched-off modules hidden; guest XP and the profile checklist. */

const ALL_ON = Object.fromEntries(Object.keys(CONFIG.features).map(k => [k, true]));

/** every switch on; the few calls the shell and home make with them on are answered empty */
async function allOn(page: Page) {
  await page.route('**/api/config', r => r.fulfill({ json: { ...config, features: ALL_ON } }));
  await page.route(/\/api\/(cafes|print\/shops)(\?.*)?$/, r => r.fulfill({ json: { cafes: [], shops: [] } }));
  await page.route(/\/api\/events(\?.*)?$/, r => r.fulfill({ json: { events: [] } }));
  await page.route(/\/api\/clubs(\?.*)?$/, r => r.fulfill({ json: { clubs: [] } }));
  await page.route(/\/api\/market\/items(\?.*)?$/, r => r.fulfill({ json: { items: [], nextBefore: null } }));
}

test('five tabs: hub pages with segments, aria-current, focus order', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await onboard(page, lang);
  const bar = page.getByRole('navigation', { name: 'SIVA' });
  const names = [t('Басты', 'Главная'), t('Мүмкіндіктер', 'Возможности'), t('Оқу', 'Учёба'), t('Кампус', 'Кампус'), t('Мен', 'Я')];
  await expect(bar.getByRole('button')).toHaveText(names);
  await expect(bar.getByRole('button', { name: names[0], exact: true })).toHaveAttribute('aria-current', 'page');
  // focus order follows the bar, left to right
  await bar.getByRole('button', { name: names[0], exact: true }).focus();
  for (const n of names.slice(1)) {
    await page.keyboard.press('Tab');
    await expect(bar.getByRole('button', { name: n, exact: true })).toBeFocused();
  }
  await fits(page);

  for (const [tab, title, segs] of [
    ['opportunities', names[1], [t('Мансап', 'Карьера'), t('Гранттар мен курстар', 'Гранты и курсы'), t('Іс-шаралар', 'Мероприятия')]],
    ['learn', names[2], [t('Кесте', 'Расписание'), t('Пәндер мен бағалар', 'Предметы и оценки'), t('ЖИ және дайындық', 'ИИ и подготовка')]],
    ['campus-life', names[3], [t('Қауымдастық', 'Сообщество'), t('Орындар мен қызметтер', 'Места и сервисы')]],
  ] as [('opportunities' | 'learn' | 'campus-life'), string, string[]][]) {
    await openTab(page, tab);
    await expect(bar.getByRole('button', { name: title, exact: true })).toHaveAttribute('aria-current', 'page');
    await expect(bar.locator('[aria-current]')).toHaveCount(1);
    await expect(page.locator('#title')).toHaveText(title);
    await expect(page.locator('#back')).toBeHidden();
    const chips = page.getByRole('group', { name: new RegExp(`^${title}`) });
    // switched-off modules leave whole segments out (campus: «Көмек және дауыс» is all switched off in e2e)
    if (segs.length > 1) {
      await expect(chips.getByRole('button')).toHaveText([t('Барлығы', 'Все'), ...segs]);
      await chips.getByRole('button', { name: segs[1], exact: true }).click();
      await expect(chips.getByRole('button', { name: segs[1], exact: true })).toHaveAttribute('aria-pressed', 'true');
      await expect(page.locator('.hub-sec')).toHaveCount(1);
      await expect(page.locator('.hub-sec h2')).toHaveText(segs[1]);
      await expect(page).toHaveURL(/\?s=\w+$/);
      await page.reload();
      await expect(page.locator('.hub-sec h2')).toHaveText(segs[1]);
      await chips.getByRole('button', { name: t('Барлығы', 'Все'), exact: true }).click();
      await expect(page.locator('.hub-sec')).toHaveCount(segs.length);
    } else {
      await expect(chips).toHaveCount(0);
      await expect(page.locator('.hub-sec h2')).toHaveText(segs);
    }
    await fits(page);
  }
  // a module inside a tab: the tab stays marked as the current location (not the current page)
  await hubRow(page, t('Кампус картасы', 'Карта кампуса')).click();
  await expect(page).toHaveURL(/\/map$/);
  await expect(bar.getByRole('button', { name: names[3], exact: true })).toHaveAttribute('aria-current', 'true');
  await expect(page.locator('#back')).toBeVisible();
});

test('every former menu destination and every orphan module is reachable: its hub row and search «Бөлімдер»', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  test.setTimeout(240_000); // ~30 destinations, two pages each
  await allOn(page);
  await onboard(page, lang);
  const L = (p: [string, string]) => (lang === 'ru' ? p[1] : p[0]);
  for (const v of LEGACY_DESTINATIONS) {
    if (v === 'admin') continue; // needs an account with a panel (unit test: lib/nav.test.ts)
    const mod = MODULES.find(x => x.view === v)!;
    // the hub row
    await page.goto('/' + mod.hub);
    await expect(hubRow(page, L(mod.label)), `${v} in /${mod.hub}`).toHaveCount(1);
    // search finds it by name under «Бөлімдер»
    await page.goto('/search?q=' + encodeURIComponent(L(mod.label)));
    const mods = page.locator('#sMods');
    await expect(mods.getByRole('heading', { name: t('Бөлімдер', 'Разделы') })).toBeVisible();
    await expect(mods.locator('.row-title', { hasText: new RegExp(`^${L(mod.label).replace(/[()]/g, '\\$&')}$`) }), `${v} found by search`).toHaveCount(1);
  }
  // a search hit opens the module (screens that need no server)
  for (const [q, url] of [[t('Бағалар', 'Оценки'), /\/grades$/], [t('Сабақ кестесі', 'Расписание занятий'), /\/timetable$/], ['общежитие', /\/roommates$/]] as const) {
    await page.goto('/search?q=' + encodeURIComponent(q));
    if (url.source.includes('roommates')) await page.route(/\/api\/roommates/, r => r.fulfill({ json: { listings: [], mine: [], requests: [] } }));
    await page.locator('#sMods .row').first().click();
    await expect(page).toHaveURL(url);
  }
});

test('switched-off modules are hidden from hubs and search; old URLs of the rest keep working', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await onboard(page, lang); // e2e config: café, print, clubs, market, points… off
  await openTab(page, 'campus-life');
  for (const off of [t('Кофехана', 'Кофейня'), 'Полиграфия', t('Клубтар', 'Клубы'), t('Тегін заттар', 'Отдам даром'), t('Пәтерлес', 'Соседи по жилью')]) {
    await expect(hubRow(page, off)).toHaveCount(0);
  }
  await expect(hubRow(page, t('Кампус картасы', 'Карта кампуса'))).toHaveCount(1);
  await openTab(page, 'learn');
  await expect(hubRow(page, t('Квиздер', 'Квизы'))).toHaveCount(0);
  await expect(hubRow(page, t('Менің тобым', 'Моя группа'))).toHaveCount(0);
  await page.goto('/search?q=' + encodeURIComponent(t('Кофехана', 'Кофейня')));
  await expect(page.locator('#sMods')).toHaveCount(0);
  // the old menu URLs and the old tab URLs still open their screens
  for (const [path, title] of [['/search', t('Іздеу', 'Поиск')], ['/calendar', t('Күнтізбе', 'Календарь')], ['/jobs', t('Жұмыс', 'Работа')], ['/discounts', t('Жеңілдіктер', 'Скидки')], ['/map/near', t('Жақын маңда', 'Рядом с кампусом')]] as const) {
    await page.goto(path);
    await expect(page.locator('#title')).toHaveText(title);
  }
});

/* ---------- guest XP ---------- */
const summary = { xp: 45, level: 1, levelXp: 0, nextLevelXp: 100, coins: 0, streak: { days: 1, best: 1, freezes: 0, maxFreezes: 1, freezeCost: 20, activeToday: true },
  today: { xp: 45, coins: 0, xpCap: 150, coinsCap: 30 }, tasks: [], settings: { leaderboardOptOut: false, studyGroup: null }, recent: [] };

async function pointsOn(page: Page, lang: Lang, ref: { user: Record<string, unknown> | null }) {
  const claims: unknown[] = [];
  await page.route('**/api/config', r => r.fulfill({ json: { ...config, features: { ...config.features, points: true } } }));
  await page.route('**/api/me', r => r.fulfill({ json: ref.user ? { user: { id: 601, name: 'Аружан Тест', role: 'student', lang, consentAt: '2026-01-01', isAdult: true, createdAt: '2026-11-14T00:00:00Z', ...ref.user }, needsConsent: false, inboxUnread: 0 } : { user: null, needsConsent: false } }));
  await page.route('**/api/points/**', async r => {
    const req = r.request();
    const path = new URL(req.url()).pathname;
    if (req.method() === 'POST' && path === '/api/points/guest') { claims.push(req.postDataJSON()); return r.fulfill({ json: { award: { xp: 20, coins: 0, reason: 'guest_claim' }, me: summary } }); }
    if (req.method() === 'POST' && path === '/api/points/claim') { claims.push(req.postDataJSON()); return r.fulfill({ json: { award: { xp: 50, coins: 0, reason: 'profile_setup' }, me: summary } }); }
    if (path === '/api/points/daily') return r.fulfill({ json: { award: { xp: 0, coins: 0, duplicate: true, reason: 'daily_open' }, me: summary } });
    if (path === '/api/points/me') return r.fulfill({ json: summary });
    return r.fulfill({ status: 501, json: { error: { code: 'unmocked_points' } } });
  });
  await page.route(/\/api\/me\/inbox/, r => r.fulfill({ json: { items: [], unread: 0 } }));
  return claims;
}

test('guest XP: first actions earn XP on the device, the chip shows it, sign-in claims it once', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const ref: { user: Record<string, unknown> | null } = { user: null };
  const claims = await pointsOn(page, lang, ref);
  await onboard(page, lang);
  await expect(page.locator('#guestPointsChip')).toHaveCount(0); // nothing earned yet: no chip
  await seedTimetable(page);
  const chip = page.locator('#guestPointsChip');
  await expect(chip).toContainText('10');
  await expect(chip).toHaveAccessibleName(t('Құрылғыдағы 10 XP. Сақтау үшін кіріңіз', '10 XP на устройстве. Войдите, чтобы сохранить'));
  // saving an opportunity: +10
  await page.goto('/opportunity/' + opportunity.id);
  await page.getByRole('button', { name: t('Сақтау және мерзімді бақылау', 'Сохранить и следить за сроком') }).first().click();
  await page.goto('/points');
  const card = page.locator('#guestXp');
  await expect(card.getByRole('heading')).toHaveText(t('Сізде құрылғыда 20 XP бар', 'У вас 20 XP на устройстве'));
  await expect(card.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '20');
  await expect(card.getByRole('button', { name: new RegExp(t('Кестеге сабақ қосу.*орындалды', 'Добавить пару в расписание.*выполнено')) })).toBeVisible();
  await fits(page);
  // the profile «Ұпай» row carries the same number
  await openTab(page, 'profile');
  await expect(page.locator('#progressRows')).toContainText('20 XP');
  expect(claims).toEqual([]);

  // sign-in: the device sends the action names once, then forgets them
  ref.user = {};
  await page.goto('/');
  await expect.poll(() => claims.length).toBe(1);
  const body = claims[0] as { key: string; actions: string[] };
  expect(body.actions).toEqual(['class', 'save']);
  expect(body.key).toMatch(/^[A-Za-z0-9_-]{8,64}$/);
  expect(Object.keys(body).sort()).toEqual(['actions', 'key']); // never a number from the device
  await expect(page.locator('.toast')).toContainText('+20 XP');
  await expect.poll(() => page.evaluate(() => JSON.parse(localStorage.getItem('studenthub.guestxp') || '{}'))).toMatchObject({ actions: {}, done: true });
  await page.reload();
  await expect(page.locator('#pointsChip')).toBeVisible();
  await page.waitForTimeout(500);
  expect(claims.length).toBe(1);
  // signed out again on this device: it does not count a second time
  ref.user = null;
  await page.reload();
  await expect(page.locator('#guestPointsChip')).toHaveCount(0);
  expect((await deviceState(page)).timetable.length).toBeGreaterThan(0);
});

test('profile: «3 қадам → +50 XP» checklist with a ring, progress rows, claim once', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const ref: { user: Record<string, unknown> | null } = { user: null };
  const claims = await pointsOn(page, lang, ref);
  await onboard(page, lang);
  await openTab(page, 'profile');
  const card = page.locator('#setupSteps');
  await expect(card.getByRole('heading')).toHaveText(t('3 қадам → +50 XP', '3 шага → +50 XP'));
  // signed out: faculty and course from onboarding count, the other two need an account
  await expect(card.getByRole('img')).toHaveAccessibleName(t('3 қадамның 1-і орындалды', 'Выполнено 1 из 3'));
  await expect(card.getByRole('button', { name: new RegExp(`^${t('Кіру', 'Войти')}:`) })).toHaveCount(2);
  const rows = page.locator('#progressRows .row-title');
  await expect(rows).toHaveText([t('Ұпай', 'Баллы'), t('Өтінімдерім', 'Мои отклики'), t('Бағалар', 'Оценки'), t('Тапсырмалар', 'Задания')]);
  await page.locator('#progressRows .row', { hasText: t('Тапсырмалар', 'Задания') }).click();
  await expect(page).toHaveURL(/\/calendar$/);
  await expect(page.getByRole('button', { name: t('Тапсырмалар', 'Задачи'), exact: true })).toHaveAttribute('aria-pressed', 'true');
  await page.goBack();
  await fits(page);

  // signed in with everything on the account: 3/3, one claim, then the card goes away
  ref.user = { university: 'Сейфуллин университеті', faculty: 'Экономика', course: 2, telegramId: 7001 };
  await page.reload();
  await expect(card.getByRole('img')).toHaveAccessibleName(t('3 қадамның 3-і орындалды', 'Выполнено 3 из 3'));
  await card.getByRole('button', { name: t('+50 XP алу', 'Получить +50 XP') }).click();
  await expect(page.locator('.toast')).toContainText('+50 XP');
  await expect(card).toHaveCount(0);
  expect(claims).toEqual([{ action: 'profile_setup', ref: 'profile' }]);
});
