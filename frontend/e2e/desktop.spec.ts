import type { Page } from '@playwright/test';
import { test, expect, onboard, fits, seedTimetable } from './fixtures';
import { config } from './content';
import { none, signedIn } from './admin-helpers';

/* The laptop layout (≥1024px, app/desktop.css + components/SideNav.tsx), run only in the kk-1280 project:
   the sidebar replaces the bottom tabs and the menu, the home is a dashboard, sheets are centred dialogs,
   search filters sit in a side panel, a detail page has a right rail. */

test('sidebar: the five tabs as collapsible groups that never overflow, active state, ⌘K, collapse to icons remembered', async ({ page }) => {
  await onboard(page, 'kk');
  await expect(page.locator('.tabbar')).toBeHidden();
  await expect(page.locator('#search-btn')).toBeHidden();
  const side = page.locator('.sidenav');
  await expect(side).toBeVisible();
  await expect(side.getByRole('button', { name: 'Басты бет', exact: true })).toHaveAttribute('aria-current', 'page');
  for (const name of ['Мүмкіндіктер', 'Оқу', 'Кампус', 'Мен']) await expect(side.getByRole('button', { name, exact: true })).toBeVisible();
  // only the current tab's group is open: on home none, so the column fits a short window without scrolling
  await expect(side.getByRole('button', { name: 'Жұмыс', exact: true })).toHaveCount(0);
  expect(await side.evaluate(el => el.scrollHeight <= el.clientHeight + 1)).toBe(true);

  const fold = side.getByRole('button', { name: 'Мүмкіндіктер: ашу' });
  await expect(fold).toHaveAttribute('aria-expanded', 'false');
  await fold.click();
  await expect(side.getByRole('button', { name: 'Мүмкіндіктер: жию' })).toHaveAttribute('aria-expanded', 'true');
  for (const name of ['Жұмыс', 'Тағылымдама', 'Іс-шаралар']) await expect(side.getByRole('button', { name, exact: true })).toBeVisible();
  // the rarely used modules sit in a collapsed «Тағы» group: a button with aria-expanded / aria-controls
  const more = side.getByRole('button', { name: 'Тағы', exact: true }).first();
  await expect(more).toHaveAttribute('aria-expanded', 'false');
  await expect(side.getByRole('button', { name: 'Жеңілдіктер', exact: true })).toHaveCount(0);
  await more.focus();
  await page.keyboard.press('Enter');
  await expect(more).toHaveAttribute('aria-expanded', 'true');
  await expect(page.locator('#' + (await more.getAttribute('aria-controls')))).toBeVisible();
  await expect(side.getByRole('button', { name: 'Жеңілдіктер', exact: true })).toBeVisible();
  await side.getByRole('button', { name: 'Тағылымдама', exact: true }).click();
  await expect(page).toHaveURL(/\/internships$/);
  await expect(side.getByRole('button', { name: 'Тағылымдама', exact: true })).toHaveAttribute('aria-current', 'page');
  await expect(side.getByRole('button', { name: 'Басты бет', exact: true })).not.toHaveAttribute('aria-current', 'page');
  // «Тағылымдама» keeps the same panel | list geometry as its sibling sections; its kinds are the tabs, said in the panel
  await expect(page.getByRole('complementary', { name: 'Сүзгілер' })).toContainText('Бұл бөлімде қосымша сүзгі жоқ');
  await expect(page.locator('.filter-btn')).toHaveCount(0);
  // «Жұмыс»: the filters in a side panel instead of a sheet
  await side.getByRole('button', { name: 'Жұмыс', exact: true }).click();
  await expect(page).toHaveURL(/\/jobs$/);
  const panel = page.getByRole('complementary', { name: 'Сүзгілер' });
  await expect(panel).toBeVisible();
  await expect(page.locator('.filter-btn')).toHaveCount(0);
  await expect(panel.locator('#fCity')).toBeVisible();
  await fits(page);

  // a hub page from its group row; then a module of another group
  await side.getByRole('button', { name: 'Оқу', exact: true }).click();
  await expect(page).toHaveURL(/\/learn$/);
  await expect(side.getByRole('button', { name: 'Оқу', exact: true })).toHaveAttribute('aria-current', 'page');
  await side.locator('#side-g-learn').getByRole('button', { name: 'Тағы', exact: true }).click();
  await side.getByRole('button', { name: 'Күнтізбе', exact: true }).click();
  await expect(page).toHaveURL(/\/calendar$/);
  await expect(side.getByRole('button', { name: 'Күнтізбе', exact: true })).toHaveAttribute('aria-current', 'page');

  // every group open at once: the column scrolls, the sign-in entry (signed out: the only block in the footer) stays reachable
  for (const name of ['Мүмкіндіктер', 'Кампус', 'Мен']) {
    const b = side.getByRole('button', { name: `${name}: ашу` });
    if (await b.count()) await b.click();
  }
  await page.setViewportSize({ width: 1280, height: 600 });
  await side.locator('.side-signin').scrollIntoViewIfNeeded();
  await expect(side.locator('.side-signin')).toBeInViewport();
  await fits(page);
  await page.setViewportSize({ width: 1280, height: 800 });

  // ⌘K / Ctrl+K: search from anywhere
  await page.keyboard.press('Control+k');
  await expect(page).toHaveURL(/\/search$/);
  await expect(page.locator('#sq')).toBeFocused();

  // collapse: labels leave the layout but stay as accessible names; the choice survives a reload
  const wide = (await side.boundingBox())!.width;
  await side.getByRole('button', { name: 'Мәзірді жию' }).click();
  await expect.poll(async () => (await side.boundingBox())!.width).toBeLessThan(wide / 2);
  await expect(side.getByRole('button', { name: 'Оқу', exact: true })).toBeVisible();
  await page.reload();
  await expect(page.locator('html')).toHaveAttribute('data-side', 'mini');
  await side.getByRole('button', { name: 'Мәзірді ашу' }).click();
  await expect(page.locator('html')).not.toHaveAttribute('data-side', 'mini');
});

test('home is a dashboard grid; «/» focuses search', async ({ page }) => {
  await onboard(page, 'kk');
  await seedTimetable(page);
  const classes = page.locator('#homeClasses'), week = page.locator('#homeWeek');
  await expect(classes).toBeVisible();
  await expect(week).toBeVisible();
  await expect(page.locator('#homeQuick')).toBeVisible();
  // the week takes the whole width above today's classes (seven readable days)
  const a = (await classes.boundingBox())!, b = (await week.boundingBox())!;
  expect(b.y + b.height).toBeLessThanOrEqual(a.y + 1);
  expect(b.width).toBeGreaterThan(a.width * 1.5);
  await expect(week.locator('.hw-day')).toHaveCount(7);
  await expect(week.locator('.hw-day[aria-current="date"]')).toHaveCount(1);
  await fits(page);

  await page.locator('#title').click();
  await page.keyboard.press('/');
  await expect(page).toHaveURL(/\/search$/);
  await expect(page.locator('#sq')).toBeFocused();
});

test('a sheet opens as a centred dialog; a detail page has a right rail', async ({ page }) => {
  await onboard(page, 'kk');
  await page.goto('/calendar');
  await page.getByRole('button', { name: 'Іс-шара қосу', exact: true }).click();
  const dialog = page.getByRole('dialog');
  await expect(dialog).toBeVisible();
  const box = (await dialog.boundingBox())!;
  const vp = page.viewportSize()!;
  expect(box.width).toBeLessThanOrEqual(560);
  expect(vp.height - (box.y + box.height)).toBeGreaterThan(16); // not glued to the bottom edge
  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();

  await page.goto('/opportunity/e2e-intern');
  const rail = page.locator('.detail-rail');
  await expect(rail).toBeVisible();
  await expect(rail.getByRole('button', { name: 'Сақтау және мерзімді бақылау' })).toBeVisible();
  const main = (await page.locator('.detail-main').boundingBox())!, r = (await rail.boundingBox())!;
  expect(r.x).toBeGreaterThan(main.x + main.width - 1);
  await fits(page);
});

/* ---------- laptop layouts for places, the week strip and detail pages (components/desk.tsx) ---------- */
const cafeBase = { id: 3, nameKk: 'Тест кофейня', nameRu: 'Тест кофейня', building: 'Бас ғимарат', placeKk: '1-қабат', placeRu: '1 этаж', openTime: '08:00', closeTime: '20:00', openDays: [1, 2, 3, 4, 5, 6, 7], slotMinutes: 10, slotCapacity: 6, leadMinutes: 10, active: true, paymentMode: 'both', isDemo: false, openNow: true, payments: ['pickup', 'kaspi'] };
const menuOf = (cafe: typeof cafeBase) => ({
  cafe, categories: [{ id: 1, nameKk: 'Кофе', nameRu: 'Кофе', sort: 1, active: true }],
  items: [{ id: 11, cafeId: cafe.id, categoryId: 1, nameKk: 'Латте', nameRu: 'Латте', descKk: '', descRu: '', price: 100000, available: true, archived: false, sort: 1, options: [] }],
  slots: [{ at: '2030-01-01T07:20:00Z', full: false }],
});
async function cafeApi(page: Page, ref: { cafes: typeof cafeBase[] }) {
  await page.route('**/api/config', r => r.fulfill({ json: { ...config, features: { ...config.features, cafe: true } } }));
  await page.route('**/api/cafes', r => r.fulfill({ json: { cafes: ref.cafes } }));
  await page.route(/\/api\/cafes\/\d+\/menu$/, r => {
    const id = Number(/cafes\/(\d+)\//.exec(r.request().url())![1]);
    return r.fulfill({ json: menuOf(ref.cafes.find(c => c.id === id) ?? ref.cafes[0]) });
  });
}

test('café: one place is a workspace (menu + cart); several are an open-first card grid', async ({ page }) => {
  const ref = { cafes: [cafeBase] };
  await cafeApi(page, ref);
  await onboard(page, 'kk');
  await page.goto('/cafe');
  await expect(page.locator('#cafeHead')).toContainText('Тест кофейня');
  const panel = page.locator('#cafeCartPanel');
  await expect(panel).toBeVisible();
  await expect(panel.getByRole('button', { name: /Тапсырыс беру/ })).toBeDisabled();
  await page.getByRole('button', { name: 'Латте: себетке қосу' }).click();
  await expect(panel).toContainText('Латте');
  await expect(panel.getByRole('button', { name: /Тапсырыс беру/ })).toBeEnabled();
  const menu = (await page.locator('.cafe-items').boundingBox())!, cart = (await panel.boundingBox())!;
  expect(cart.x).toBeGreaterThan(menu.x + menu.width - 1);
  await fits(page);

  ref.cafes = [{ ...cafeBase, id: 5, nameKk: 'Жабық кофейня', openNow: false }, cafeBase, { ...cafeBase, id: 6, nameKk: 'Үшінші' }];
  await page.goto('/cafe');
  const cards = page.locator('#cafeGrid .place-card');
  await expect(cards).toHaveCount(3);
  await expect(cards.last()).toContainText('Жабық кофейня'); // open first
  const a = (await cards.nth(0).boundingBox())!, b = (await cards.nth(1).boundingBox())!;
  expect(Math.abs(a.y - b.y)).toBeLessThan(2); // side by side
  await cards.first().click();
  await expect(page).toHaveURL(/\/cafe\?id=\d+$/);
  await fits(page);
});

test('week strip: long names wrap instead of shrinking; the full title stays in the accessible name', async ({ page }) => {
  await onboard(page, 'kk');
  await page.evaluate(() => {
    const s = JSON.parse(localStorage.getItem('studenthub.v1') || '{}');
    s.timetable = [0, 1, 2, 3, 4, 5, 6].flatMap(wd => ['Микроэкономика және макроэкономика негіздері', 'Философия', 'Статистика', 'Экология'].map((name, i) => ({ id: `l${wd}${i}`, name, wd, t: `${8 + i * 2}:00`.padStart(5, '0'), end: '23:50', room: '1', kind: 'Дәріс' })));
    localStorage.setItem('studenthub.v1', JSON.stringify(s));
  });
  await page.reload();
  const week = page.locator('#homeWeek');
  const day = week.locator('.hw-day').first();
  await expect(day.locator('.hw-more')).toHaveText('+1');
  await expect(day).toHaveAttribute('aria-label', /Микроэкономика және макроэкономика негіздері/);
  const name = day.locator('.hw-name').first();
  expect((await name.boundingBox())!.width).toBeGreaterThan(90);
  const lines = await name.evaluate(el => Math.round(el.getBoundingClientRect().height / parseFloat(getComputedStyle(el).lineHeight)));
  expect(lines).toBe(2);
  await fits(page);
});

test('event page: description in the column, facts and sign-up in a right rail', async ({ page }) => {
  const ev = {
    id: 9001, title_kk: 'Жастар форумы', title_ru: null, desc_kk: 'Сипаттама мәтіні', desc_ru: null, cat: 'career', starts_at: '2030-01-10T10:00:00Z', ends_at: '2030-01-10T13:00:00Z',
    university: 'Сейфуллин университеті', building_id: null, place_text: 'Акт залы', capacity: null, walk_in_allowed: true, gives_cert: false, teams_enabled: false,
    status: 'published', created_by: 1, checkin_started_at: null, finished_at: null, created_at: '2029-12-01', registered: 3, waitlist: 0, checked_in: 0, spots_left: null, can_manage: false,
  };
  await page.route('**/api/config', r => r.fulfill({ json: { ...config, features: { ...config.features, events: true } } }));
  const lists: string[] = [];
  await page.route(/\/api\/events(\?.*)?$/, r => { lists.push(new URL(r.request().url()).search); return r.fulfill({ json: { events: [ev, { ...ev, id: 9002, title_kk: 'Ұқсас кездесу' }] } }); });
  await page.route(/\/api\/events\/9001(\?.*)?$/, r => r.fulfill({ json: { event: ev } }));
  await page.route(/\/api\/events\/9001\/attendees/, r => r.fulfill({ json: { count: 3 } }));
  await onboard(page, 'kk');
  await page.goto('/event/9001');
  const rail = page.getByRole('complementary', { name: 'Іс-шара туралы' });
  await expect(rail).toBeVisible();
  await expect(rail.getByRole('button', { name: 'Тіркелу' })).toBeVisible();
  await expect(page.locator('.desk-main')).toContainText('Сипаттама мәтіні');
  await expect(page.locator('.ev-similar')).toContainText('Ұқсас кездесу');
  // similar events: a capped, same-university list from the server, not every event
  expect(lists).toContain('?limit=12&university=' + encodeURIComponent('Сейфуллин университеті'));
  const main = (await page.locator('.desk-main').boundingBox())!, r = (await rail.boundingBox())!;
  expect(r.x).toBeGreaterThan(main.x + main.width - 1);
  await fits(page);
});

test('clubs: search and filters in a left panel; the cart button is a solid primary action', async ({ page }) => {
  const base = { name_ru: null, summary_ru: null, about_kk: null, about_ru: null, university: 'U', room: null, schedule_ru: null, leader_title_ru: null, leader_contact: null, leader_contact_public: false, telegram_url: null, instagram_url: null, join_mode: 'request', join_link: null, recruiting: false, status: 'active', source_url: null, verified_at: null, schedule_kk: null, leader_title_kk: null, building_id: null, summary_kk: null, members: 0 };
  await page.route('**/api/config', r => r.fulfill({ json: { ...config, features: { ...config.features, clubs: true, cafe: true } } }));
  await page.route(/\/api\/clubs(\?.*)?$/, r => r.fulfill({ json: { clubs: [{ ...base, id: 1, name_kk: 'Дебат клубы', direction: 'debate' }, { ...base, id: 2, name_kk: 'Спорт клубы', direction: 'sport' }] } }));
  await onboard(page, 'kk');
  await page.goto('/clubs');
  const panel = page.getByRole('complementary', { name: 'Сүзгілер' });
  await expect(panel.locator('#clubQ')).toBeVisible();
  const list = (await page.locator('#clubList').boundingBox())!, side = (await panel.boundingBox())!;
  expect(list.x).toBeGreaterThan(side.x + side.width - 1);
  await panel.locator('#clubQ').fill('Спорт');
  await expect(page.locator('#clubList .club-card')).toHaveCount(1);
  await fits(page);

  const ref = { cafes: [cafeBase] };
  await cafeApi(page, ref);
  await page.goto('/cafe');
  await page.getByRole('button', { name: 'Латте: себетке қосу' }).click();
  const btn = page.locator('#cafeCart');
  const [bg, primary] = await btn.evaluate(el => [getComputedStyle(el).backgroundColor, getComputedStyle(document.documentElement).getPropertyValue('--primary')]);
  expect(bg).not.toBe('rgba(0, 0, 0, 0)');
  expect(primary.trim()).not.toBe('');
  const solid = await btn.evaluate(el => { const p = document.createElement('span'); p.style.color = 'var(--primary)'; document.body.append(p); const c = getComputedStyle(p).color; p.remove(); return getComputedStyle(el).backgroundColor === c; });
  expect(solid).toBe(true);
});

test('settings: a section list with deep links; edit profile: grouped fields, live card, save bar', async ({ page }) => {
  await onboard(page, 'kk');
  await page.goto('/settings?s=data');
  const nav = page.getByRole('navigation', { name: 'Баптаулар бөлімдері' });
  await expect(nav.getByRole('link', { name: 'Деректер' })).toHaveAttribute('aria-current', 'page');
  await expect(page.locator('#settingsPane')).toContainText('Барлық деректерді өшіру');
  await nav.getByRole('link', { name: 'Тіл' }).click();
  await expect(page).toHaveURL(/\/settings\?s=lang$/);
  await expect(page.locator('#settingsPane #langSwitch')).toBeVisible();
  await fits(page);

  await page.goto('/edit');
  await expect(page.locator('.edit-group')).toHaveCount(4);
  await page.locator('#fName').fill('Дана Серікқызы');
  await expect(page.locator('.edit-preview')).toContainText('Дана Серікқызы');
  const bar = page.locator('.edit-bar');
  await expect(bar.getByRole('button', { name: 'Сақтау' })).toBeInViewport();
  await bar.getByRole('button', { name: 'Сақтау' }).click();
  await expect.poll(async () => (await page.evaluate(() => JSON.parse(localStorage.getItem('studenthub.v1') || '{}'))).profile?.name).toBe('Дана Серікқызы');
});

test('console: on a laptop /admin shows one full menu, and the queue points AI feed items to bulk publishing', async ({ page }) => {
  const lang = 'kk' as const;
  const t = (kk: string) => kk;
  // the device's own choice (full sidebar) is stored before /admin and must survive it
  await signedIn(page, lang, 'student', ['moderator']);
  await page.route('**/api/console/me', route => route.fulfill({ json: { ...none, moderator: true, moderation: { pending: 177, reports: 0 } } }));
  await page.route('**/api/admin/**', route => {
    const path = new URL(route.request().url()).pathname;
    if (path === '/api/admin/queue') return route.fulfill({ json: { pendingByKind: { feed_item: 177 }, items: [{
      id: 9, kind: 'feed_item', payload: { title_kk: 'Hurford Youth Fellows', source: 'Opportunity Desk' }, submitted_by: null, university: null,
      status: 'pending', created_at: '2026-11-08T10:00:00Z', age_hours: 216, author: null, checklist: null,
    }] } });
    return route.fulfill({ status: 403, json: { error: { code: 'forbidden' } } });
  });
  await onboard(page, lang);
  await page.goto('/admin/queue');
  // the admin section list is the only list with labels; the app sidebar is down to icons (labels stay for screen readers)
  await expect(page.locator('.adm-nav')).toBeVisible();
  // the primary entries are always listed; the rest sit in groups that are collapsed until asked for (and remembered)
  const adm = page.locator('.adm-nav');
  for (const n of [t('Модерация кезегі'), t('Шағымдар'), t('Контент')]) await expect(adm.getByRole('button', { name: n, exact: true })).toBeVisible();
  const grp = adm.getByRole('button', { name: t('Модерация'), exact: true });
  await expect(grp).toHaveAttribute('aria-expanded', 'false');
  await expect(adm.getByRole('button', { name: t('Жұмыс орны'), exact: true })).toHaveCount(0);
  await grp.click();
  await expect(grp).toHaveAttribute('aria-expanded', 'true');
  await expect(page.locator('#' + (await grp.getAttribute('aria-controls')))).toBeVisible();
  await expect(adm.getByRole('button', { name: t('Жұмыс орны'), exact: true })).toBeVisible();
  await page.reload();
  await expect(adm.getByRole('button', { name: t('Модерация'), exact: true })).toHaveAttribute('aria-expanded', 'true');
  await adm.getByRole('button', { name: t('Модерация'), exact: true }).click();
  const sideW = await page.locator('.sidenav').evaluate(el => el.getBoundingClientRect().width);
  expect(sideW).toBeLessThan(100);
  await expect(page.locator('.side-toggle')).toBeHidden();
  await expect(page.getByText(t('ЖИ жинады') + ' · Opportunity Desk')).toBeVisible();
  await expect(page.getByText(t('Автор аккаунтын өшірген'))).toHaveCount(0);
  await page.locator('.adm-main').getByRole('button', { name: t('Жаппай жариялауға өту') }).click();
  await expect(page).toHaveURL(/\/admin\/feeds$/);
  await fits(page);
  // leaving /admin gives the sidebar back its full width, and the saved choice was not touched
  await page.goto('/');
  await expect.poll(() => page.locator('.sidenav').evaluate(el => el.getBoundingClientRect().width)).toBeGreaterThan(200);
  await expect(page.locator('.side-toggle')).toHaveAttribute('aria-pressed', 'false');
  // a device that chose icons keeps that after /admin too
  await page.locator('.side-toggle').click();
  await page.goto('/admin/queue');
  await expect(page.locator('.adm-nav')).toBeVisible();
  await page.goto('/');
  await expect.poll(() => page.locator('.sidenav').evaluate(el => el.getBoundingClientRect().width)).toBeLessThan(100);
  await expect(page.locator('.side-toggle')).toHaveAttribute('aria-pressed', 'true');
});
