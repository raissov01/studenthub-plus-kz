import type { Page } from '@playwright/test';
import { test, expect, onboard, fits, label, deviceState, seedTimetable, hubRow, openTab, openFromHub } from './fixtures';
import { config, opportunity } from './content';
import { CONFIG } from '../src/lib/config';
import { LEGACY_DESTINATIONS, MODULES, menuModule, moduleHoldingView } from '../src/lib/nav';
import type { Lang } from '../src/lib/types';

/* The information architecture (src/lib/nav.ts): five tabs (Бүгін · Оқу · ЖИ · Барлығы · Мен), «Барлық қызметтер»
   with search, pins and recents, the category pages, every module reachable from «Барлығы» / its page and from search
   «Бөлімдер», switched-off modules hidden; guest XP and the profile checklist. */

const ALL_ON = Object.fromEntries(Object.keys(CONFIG.features).map(k => [k, true]));

/** every switch on; the few calls the shell and home make with them on are answered empty */
async function allOn(page: Page) {
  await page.route('**/api/config', r => r.fulfill({ json: { ...config, features: ALL_ON } }));
  await page.route(/\/api\/(cafes|print\/shops)(\?.*)?$/, r => r.fulfill({ json: { cafes: [], shops: [] } }));
  await page.route(/\/api\/events(\?.*)?$/, r => r.fulfill({ json: { events: [] } }));
  await page.route(/\/api\/clubs(\?.*)?$/, r => r.fulfill({ json: { clubs: [] } }));
  await page.route(/\/api\/market\/items(\?.*)?$/, r => r.fulfill({ json: { items: [], nextBefore: null } }));
}

test('four tabs: Бүгін · Оқу · ЖИ · Барлығы, aria-current, focus order; the «Оқу» tiles; the profile behind the avatar', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await onboard(page, lang);
  const bar = page.getByRole('navigation', { name: t('Негізгі мәзір', 'Главное меню') });
  const names = [t('Бүгін', 'Сегодня'), t('Оқу', 'Учёба'), t('ЖИ', 'ИИ'), t('Барлығы', 'Все')];
  await expect(bar.getByRole('button')).toHaveText(names);
  await expect(bar.getByRole('button', { name: names[0], exact: true })).toHaveAttribute('aria-current', 'page');
  // focus order follows the bar, left to right
  await bar.getByRole('button', { name: names[0], exact: true }).focus();
  for (const n of names.slice(1)) {
    await page.keyboard.press('Tab');
    await expect(bar.getByRole('button', { name: n, exact: true })).toBeFocused();
  }
  // every tab bar button is a 44px target
  for (const b of await bar.getByRole('button').all()) expect((await b.boundingBox())!.height).toBeGreaterThanOrEqual(44);
  await fits(page);

  // «Оқу»: the academic core as tiles (timetable first), the study tools as shortcuts; no back button on a tab
  await openTab(page, 'learn');
  await expect(bar.getByRole('button', { name: names[1], exact: true })).toHaveAttribute('aria-current', 'page');
  await expect(bar.locator('[aria-current]')).toHaveCount(1);
  await expect(page.locator('#back')).toBeHidden();
  await expect.poll(async () => (await page.locator('#hub-learn .svc').evaluateAll(els => els.map(e => e.getAttribute('data-mod')))).slice(0, 6))
    .toEqual(['timetable', 'grades', 'tools', 'subjects', 'calendar', 'journey']);
  await expect(page.locator('#learnTools [data-mod="notes"]')).toBeVisible();
  await fits(page);

  // «ЖИ»: the assistant, a tab of its own
  await openTab(page, 'ai');
  await expect(bar.getByRole('button', { name: names[2], exact: true })).toHaveAttribute('aria-current', 'page');
  await expect(page.locator('#back')).toBeHidden();

  // «Мен»: the round avatar of the header (on every tab, with the bell and the search field); notifications and
  // «SIVA туралы» are here now; it has a back button and lights no tab
  await expect(page.locator('#topSearch')).toBeVisible();
  await expect(page.locator('#me-btn')).toHaveAccessibleName(t('Профиль', 'Профиль'));
  expect((await page.locator('#me-btn').boundingBox())!.height).toBeGreaterThanOrEqual(44);
  await openTab(page, 'profile');
  await expect(page.locator('#back')).toBeVisible();
  await expect(hubRow(page, t('Хабарламалар', 'Уведомления'))).toHaveCount(1);
  await expect(page.locator('#meAbout')).toHaveAttribute('href', '/welcome');
  await fits(page);
});

test('«Барлығы»: search filters the services, pins (edit mode, kept on the device), recents, category pages with «Тағы»', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await onboard(page, lang);
  const bar = page.getByRole('navigation', { name: t('Негізгі мәзір', 'Главное меню') });
  await openTab(page, 'all');
  await expect(page.locator('#title')).toHaveText(t('Барлық қызметтер', 'Все сервисы'));
  await expect(page.locator('#back')).toBeHidden();
  // four categories as tile grids; the default pins until the student picks their own
  for (const c of ['learn', 'opportunities', 'campus-life', 'profile']) await expect(page.locator(`#all-cat-${c} .svc`).first()).toBeVisible();
  const pinned = page.locator('#allPinned .svc');
  await expect(pinned.first()).toBeVisible();
  expect(await pinned.count()).toBeLessThanOrEqual(8);
  await expect(page.locator('#allPinned [data-mod="timetable"]')).toBeVisible();
  // no catalogue count badges on tiles
  await expect(page.locator('.svc .num')).toHaveCount(0);
  await fits(page);

  // search: Russian or Kazakh, one list
  await page.locator('#aq').fill(t('карта', 'карта'));
  await expect(page.locator('#allResults [data-mod="map"]')).toBeVisible();
  await expect(page.locator('#allPinned')).toHaveCount(0);
  await page.locator('#aq').fill('');

  // edit mode: a tap unpins; remembered after a reload
  await page.getByRole('button', { name: t('Өзгерту', 'Изменить'), exact: true }).click();
  await expect(page.locator('#allPinned [data-mod="timetable"]')).toHaveAttribute('aria-pressed', 'true');
  await page.locator('#allPinned [data-mod="timetable"]').click();
  await expect(page.locator('#allPinned [data-mod="timetable"]')).toHaveCount(0);
  await expect(page.locator('#all-cat-learn [data-mod="timetable"]')).toHaveAttribute('aria-pressed', 'false');
  await expect(page.locator('#all-cat-campus-life [data-mod="map"]')).toHaveAttribute('aria-pressed', 'false');
  await page.locator('#all-cat-campus-life [data-mod="map"]').click(); // pins it, at the end
  await expect(page.locator('#all-cat-campus-life [data-mod="map"]')).toHaveAttribute('aria-pressed', 'true');
  await page.getByRole('button', { name: t('Дайын', 'Готово'), exact: true }).click();
  await page.reload();
  await expect.poll(async () => (await page.locator('#allPinned .svc').evaluateAll(els => els.map(e => e.getAttribute('data-mod')))).slice(-1)).toEqual(['map']);
  await expect(page.locator('#allPinned [data-mod="timetable"]')).toHaveCount(0);
  // «Бүгін» shows the same pins
  await page.goto('/');
  await expect(page.locator('#homePins [data-mod="map"]')).toBeVisible();
  await expect(page.locator('#homePins [data-mod="timetable"]')).toHaveCount(0);
  await page.goto('/all');

  // recents: a module opened from a tile comes back under «Соңғы ашылғандар»; the tab stays lit as the location
  await page.locator('#all-cat-campus-life [data-mod="map"]').click();
  await expect(page).toHaveURL(/\/map$/);
  await expect(bar.getByRole('button', { name: t('Барлығы', 'Все'), exact: true })).toHaveAttribute('aria-current', 'true');
  await expect(page.locator('#back')).toBeVisible();
  await page.goBack();
  await expect(page.locator('#allRecent [data-mod="map"]')).toBeVisible();

  // the category pages: a short primary list, then the collapsed «Тағы» group, remembered on this device
  for (const [tab, title, first, more] of [
    ['opportunities', t('Мүмкіндіктер', 'Возможности'), [t('Тағылымдама', 'Стажировки'), t('Іс-шаралар', 'Мероприятия'), t('Жұмыс', 'Работа')], [t('Мүмкіндік ұсыну', 'Предложить возможность')]],
    ['campus-life', t('Кампус', 'Кампус'), [t('Университет қызметтері', 'Услуги университета'), t('Кампус картасы', 'Карта кампуса')], []],
  ] as [('opportunities' | 'campus-life'), string, string[], string[]][]) {
    await openTab(page, tab, { more: false });
    await expect(page.locator('#title')).toHaveText(title);
    await expect(page.locator('#back')).toBeVisible();
    await expect(bar.getByRole('button', { name: t('Барлығы', 'Все'), exact: true })).toHaveAttribute('aria-current', 'true');
    const primary = page.locator('.hub-sec:not(.hub-more) .row-title');
    expect(await primary.count()).toBeLessThanOrEqual(6);
    await expect.poll(async () => (await primary.allInnerTexts()).slice(0, first.length)).toEqual(first);
    const toggle = page.locator('.hub .nav-more-btn');
    if (more.length) {
      await expect(toggle).toHaveText(t('Тағы', 'Ещё'));
      await expect(toggle).toHaveAttribute('aria-expanded', 'false');
      for (const m of more) await expect(hubRow(page, m)).toHaveCount(0);
      await toggle.click();
      await expect(toggle).toHaveAttribute('aria-expanded', 'true');
      const id = await toggle.getAttribute('aria-controls');
      await expect(page.locator(`#${id}`)).toBeVisible();
      for (const m of more) await expect(hubRow(page, m)).toHaveCount(1);
      await page.reload();
      await expect(page.locator('.hub .nav-more-btn')).toHaveAttribute('aria-expanded', 'true');
      await page.locator('.hub .nav-more-btn').click();
      await expect(page.locator('.hub .nav-more-btn')).toHaveAttribute('aria-expanded', 'false');
    } else {
      await expect(toggle).toHaveCount(0);
    }
    await fits(page);
  }
});

test('«Бүгін»: 2×4 grid, 2×2 actions, the day block (reminded deadlines only), recents, the deadline banner', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await onboard(page, lang);
  // the owner's default grid: Кесте, Бағалар, Оқу құралдары, Анықтама, Гранттар, Тағылымдама, Курстар, Клубтар; only a module
  // switched off by its flag is left out (e2e: FEATURE_CLUBS off)
  await expect.poll(async () => page.locator('#homePins .svc').evaluateAll(els => els.map(e => e.getAttribute('data-mod'))))
    .toEqual(['timetable', 'grades', 'tools', 'certificates', 'grants', 'internships', 'courses']);
  await expect(page.locator('#homeActions .home-act')).toHaveText([t('ЖИ-ден сұра', 'Спроси ИИ'), t('GPA симулятор', 'Симулятор GPA'), t('Анықтама алу', 'Получить справку'), 'Platonus']);
  await expect(page.locator('#homePins [data-mod="tools"] .svc-label')).toHaveText(t('Оқу құралы', 'Инструменты'));
  await expect(page.locator('#homeActions .home-act')).toHaveCount(4);
  // no «Барлық қызметтер» row above the grid: the «Барлығы» tab is the way to all of them
  await expect(page.locator('#homePins').getByRole('button', { name: t('Барлық қызметтер', 'Все сервисы') })).toHaveCount(0);
  // the tiles: one style (a primary-soft square, the icon in the primary colour), not a different colour each
  expect(new Set(await page.locator('#homePins .svc-ico').evaluateAll(els => els.map(e => getComputedStyle(e).backgroundColor))).size).toBe(1);
  // nothing to show today: no timetable card on home, one compact row instead; the catalogue's deadlines stay away
  await expect(page.locator('#nextClass')).toHaveCount(0);
  await expect(page.locator('#addTimetable')).toHaveCount(0);
  await expect(page.locator('#homeToday .today-list #todayEmpty')).toContainText(t('Бүгінгі сабақтар белгісіз', 'Пары на сегодня неизвестны'));
  await expect(page.locator('#homeBanner')).toHaveCount(0); // no Platonus offered in e2e, nothing reminded
  await expect(page.locator('#homeDeadlines')).toHaveCount(0);
  await page.locator('nav.tabbar #tab-all').click();
  await expect(page).toHaveURL(/\/all$/);
  // a module opened shows up in the «Соңғы ашылғандар» row of «Бүгін»
  await page.locator('#all-cat-campus-life [data-mod="map"]').click();
  await expect(page).toHaveURL(/\/map$/);
  await page.goto('/');
  await expect(page.locator('#homeRecent [data-mod="map"]')).toBeVisible();
  // a reminded catalogue deadline (pinned to the calendar) becomes the banner and a row of the day block
  const oppTitle = t('Зерттеу тағылымдамасы', 'Исследовательская стажировка');
  await page.goto('/internships');
  await page.getByRole('button', { name: t('Күнтізбеге қосу: ', 'Добавить в календарь: ') + oppTitle }).click();
  await page.goto('/');
  await expect(page.locator('#homeBanner')).toContainText(oppTitle);
  await expect(page.locator('#homeToday .today-list #homeDeadlines').getByRole('button', { name: new RegExp(oppTitle) })).toBeVisible();
  await expect(page.locator('#todayEmpty')).toHaveCount(0);
  // the order: banner, grid, actions, «Бүгін», «Соңғы ашылғандар»
  const order = await page.locator('main > *').evaluateAll(els => els.map(e => e.id).filter(Boolean));
  expect(order.slice(0, 5)).toEqual(['homeBanner', 'homePins', 'homeActions', 'homeToday', 'homeRecent']);
  // with a timetable: the next class is the first row of the day block
  await seedTimetable(page);
  await expect(page.locator('#homeToday .today-list > .today-row').first()).toHaveAttribute('id', 'nextClass');
  await fits(page);
});

test('phones: no page wider than the screen on any tab, the tab bar on screen before and after a scroll', async ({ page, lang }) => {
  await onboard(page, lang);
  await seedTimetable(page);
  for (const width of [360, 412]) {
    await page.setViewportSize({ width, height: 780 });
    for (const path of ['/', '/learn', '/ai', '/all', '/profile']) {
      await page.goto(path);
      await expect(page.locator('main > :not(script)').first()).toBeVisible(); // the landing carries a JSON-LD script first
      const r = await page.evaluate(() => ({ sw: document.scrollingElement!.scrollWidth, iw: innerWidth,
        wide: [...document.querySelectorAll('*')].filter(e => e.getBoundingClientRect().right > innerWidth + 1).map(e => e.tagName + '#' + e.id + '.' + e.className).slice(0, 5) }));
      expect(r.sw, `${width}px ${path}: ${r.wide.join(', ')}`).toBeLessThanOrEqual(r.iw);
      if (path === '/profile') continue;
      const bar = page.locator('nav.tabbar');
      await expect(bar).toBeInViewport();
      await page.mouse.wheel(0, 2000);
      await expect(bar).toBeInViewport();
      const box = (await bar.boundingBox())!;
      expect(Math.round(box.y + box.height)).toBe(780);
    }
  }
});

test('every former menu destination and every orphan module is reachable: its page (tile or row) and search «Бөлімдер»', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  test.setTimeout(240_000); // ~30 destinations, two pages each
  await allOn(page);
  await onboard(page, lang);
  const L = (p: [string, string]) => (lang === 'ru' ? p[1] : p[0]);
  for (const v of LEGACY_DESTINATIONS) {
    if (v === 'admin') continue; // needs an account with a panel (unit test: lib/nav.test.ts)
    const mod = (MODULES.find(x => x.view === v) ?? moduleHoldingView(v))!;
    // its tile in «Барлық қызметтер» (a module inside another page: that page's tile), with the full name
    const owner = menuModule(mod);
    await page.goto('/all');
    await expect(page.locator(`#all-cat-${owner.hub} [data-mod="${owner.id}"]`), `${v} in «Барлығы»`).toHaveAttribute('data-name', L(owner.label));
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

test('«Оқу құралдары» and the other merged pages: one entry, tabs in the URL, every old address opens its tab', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await allOn(page);
  await onboard(page, lang);
  const tabs = (name: string) => page.getByRole('tablist', { name }).getByRole('tab');
  // the hub row opens the page on its first tab; the tab is written into the URL and survives a reload
  await openFromHub(page, 'learn', t('Оқу құралдары', 'Учебные инструменты'));
  await expect(page).toHaveURL(/\/tools$/);
  const names = [t('Конспектілер', 'Конспекты'), t('Карточкалар', 'Карточки'), t('Қайталау', 'Повторение'), t('Файлдан оқу', 'Учёба по файлам'), t('Емтиханға дайындық', 'Подготовка к экзамену'), t('Менің кітаптарым', 'Мои книги')];
  await expect(tabs(t('Оқу құралдары', 'Учебные инструменты'))).toHaveText(names);
  await expect(tabs(t('Оқу құралдары', 'Учебные инструменты')).first()).toHaveAttribute('aria-selected', 'true');
  await page.getByRole('tab', { name: names[1], exact: true }).click();
  await expect(page).toHaveURL(/\/tools\?t=cards$/);
  await page.reload();
  await expect(page.getByRole('tab', { name: names[1], exact: true })).toHaveAttribute('aria-selected', 'true');
  await page.getByRole('tab', { name: names[1], exact: true }).press('ArrowRight');
  await expect(page.getByRole('tab', { name: names[2], exact: true })).toHaveAttribute('aria-selected', 'true');
  await fits(page);
  // the old addresses still open, each on its own tab
  for (const [path, tab, list] of [
    ['/notes', names[0], t('Оқу құралдары', 'Учебные инструменты')], ['/cards', names[1], t('Оқу құралдары', 'Учебные инструменты')], ['/review', names[2], t('Оқу құралдары', 'Учебные инструменты')],
    ['/materials', names[0], t('Оқу құралдары', 'Учебные инструменты')], ['/exam', names[4], t('Оқу құралдары', 'Учебные инструменты')],
    ['/journey', t('Студенттік жол', 'Студенческий путь'), t('Менің жолым', 'Мой путь')], ['/roadmap', t('Даму жоспары', 'План развития'), t('Менің жолым', 'Мой путь')],
    ['/certificates', t('Анықтама', 'Справка'), t('Анықтама мен құжаттар', 'Справки и документы')], ['/docs', t('Құжаттар', 'Документы'), t('Анықтама мен құжаттар', 'Справки и документы')],
    ['/gpa', t('GPA калькулятор', 'Калькулятор GPA'), t('Бағалар', 'Оценки')], ['/grades', t('Бағалар', 'Оценки'), t('Бағалар', 'Оценки')],
    ['/privacy', t('Құпиялылық', 'Конфиденциальность'), t('Параметрлер', 'Параметры')], ['/mine', t('Іс-әрекет тарихы', 'История действий'), t('Параметрлер', 'Параметры')],
    ['/surveys', t('Сауалнамалар', 'Опросы'), t('Ұсыныс және шағым', 'Предложения и жалобы')], ['/alerts', t('Сақталған іздеулер', 'Сохранённые поиски'), t('Менің өтінімдерім', 'Мои отклики')],
    ['/points', t('Ұпай', 'Баллы'), t('Жетістіктер', 'Достижения')],
  ] as const) {
    await page.goto(path);
    await expect(page.getByRole('tablist', { name: list }).getByRole('tab', { name: tab, exact: true }), path).toHaveAttribute('aria-selected', 'true');
  }
  // from an old address a tab click moves to the page's own address
  await page.goto('/gpa');
  await page.getByRole('tab', { name: t('Бағалар', 'Оценки'), exact: true }).click();
  await expect(page).toHaveURL(/\/grades$/);
  await page.getByRole('tab', { name: t('GPA калькулятор', 'Калькулятор GPA'), exact: true }).click();
  await expect(page).toHaveURL(/\/grades\?t=gpa$/);
  // «Хакатондар» and «Мансап жәрмеңкелері» are tabs of «Іс-шаралар»; search still finds them by name
  await page.goto('/search?q=' + encodeURIComponent(t('Хакатондар', 'Хакатоны')));
  await page.locator('#sMods .row', { hasText: t('Хакатондар', 'Хакатоны') }).first().click();
  await expect(page).toHaveURL(/\/events\?t=hackathons$/);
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
  await page.getByRole('button', { name: t('Сақтау', 'Сохранить'), exact: true }).first().click();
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
  await expect(page).toHaveURL(/\/calendar$/); // the calendar opened on its tasks view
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
