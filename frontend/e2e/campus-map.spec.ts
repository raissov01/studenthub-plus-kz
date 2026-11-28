/* The real campus map (docs/CAMPUS_MAP.md), mocked API. (1) Base tiles blocked (the fixture's default): the offline
   plan shows with «Қайталау»; search «техфак» finds both Техфак buildings; the sheet has the three route links with
   the right coordinate order. (2) Tiles mocked (empty vector tiles): MapLibre loads our buildings as labelled
   outlines; a label opens the sheet. (3) «Қате бар»: a guest is asked to sign in; a student sends a reason and a
   comment; the daily limit's message is shown. */
import type { Page } from '@playwright/test';
import { test, expect, onboard, fits, label } from './fixtures';
import { config } from './content';
import raw from '../src/lib/data/campus-map.json';
import type { Lang } from '../src/lib/types';

type B = { id: string; name: { kk: string; ru: string }; centroid: [number, number]; entrances: { at: [number, number] }[] };
const buildings = (raw as unknown as { buildings: B[] }).buildings;
const b = (id: string) => buildings.find(x => x.id === id)!;
const at = (x: B) => x.entrances[0]?.at ?? x.centroid;
const nm = (x: B, lang: Lang) => (lang === 'ru' ? x.name.ru : x.name.kk);

test.beforeEach(async ({}, info) => {
  test.skip(info.project.name.endsWith('-360'), 'checked at 390 px');
});

const student = (lang: Lang) => ({ id: 905, telegramId: 77, email: null, emailVerified: false, platonusLinked: false, username: 'aru', name: 'Аружан', lang, role: 'student',
  university: 'Сейфуллин университеті', faculty: null, course: 2, city: null, consentAt: '2026-10-01T00:00:00Z', isAdult: true, createdAt: '2026-10-01T00:00:00Z', scopes: [], blocked: false });

async function tilesOk(page: Page) {
  // a TileJSON whose tiles are empty: the base map is blank, but it "loads", so MapLibre stays on
  await page.route('https://tiles.openfreemap.org/**', route => {
    const u = new URL(route.request().url());
    if (u.pathname === '/planet') {
      return route.fulfill({ json: { tilejson: '3.0.0', tiles: ['https://tiles.openfreemap.org/planet/{z}/{x}/{y}.pbf'], minzoom: 0, maxzoom: 14,
        vector_layers: ['park', 'landcover', 'water', 'waterway', 'building', 'transportation', 'transportation_name', 'place'].map(id => ({ id, fields: {} })) } });
    }
    return route.fulfill({ status: 200, contentType: 'application/x-protobuf', body: Buffer.alloc(0) });
  });
}

test('tiles blocked: the offline plan, search «техфак», the sheet with 2GIS / Google / Yandex routes', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await onboard(page, lang);
  await page.goto('/map');
  await expect(page.locator('.map-fallback')).toBeVisible();
  await expect(page.locator('#planBox')).toBeVisible();
  await expect(page.locator('.map-fallback').getByRole('button', { name: t('Қайталау', 'Повторить') })).toBeVisible();

  await page.locator('#mapQ').fill('техфак');
  const hits = page.locator('#mapHits .map-hit');
  await expect(hits.first()).toBeVisible();
  const found = await hits.evaluateAll(els => els.map(e => (e as HTMLElement).dataset.building).filter(Boolean));
  expect(found.slice(0, 2).sort()).toEqual(['b3', 'b5']);
  await fits(page);

  await page.locator('#mapHits [data-building="b5"]').click();
  const sheet = page.locator('article.map-info.in-sheet[data-building="b5"]');
  await expect(sheet.getByRole('heading', { name: nm(b('b5'), lang) })).toBeVisible();
  await expect(sheet).toContainText(t('Инжиниринг және тамақ технологиялары институты', 'Институт инжиниринга и пищевых технологий'));
  const [lon, lat] = at(b('b5'));
  const gis = sheet.getByRole('link', { name: new RegExp(t('2GIS-те маршрут', 'Маршрут в 2GIS')) });
  await expect(gis).toHaveAttribute('href', `https://2gis.kz/astana/directions/points/%7C${lon}%2C${lat}`);
  await expect(gis).toHaveAttribute('data-dgis', `dgis://2gis.ru/routeSearch/rsType/pedestrian/to/${lon},${lat}`);
  await expect(sheet.getByRole('link', { name: /Google Maps/ })).toHaveAttribute('href', `https://www.google.com/maps/dir/?api=1&destination=${lat}%2C${lon}&travelmode=walking`);
  await expect(sheet.getByRole('link', { name: new RegExp(t('Яндекс Карталар', 'Яндекс Карты')) })).toHaveAttribute('href', `https://yandex.kz/maps/?rtext=~${lat}%2C${lon}&rtt=pd`);
  await fits(page);

  // other names find buildings too: «5 корпус», the street address in either spelling
  await page.keyboard.press('Escape');
  await page.locator('#mapQ').fill('5 корпус');
  await expect(page.locator('#mapHits .map-hit').first()).toHaveAttribute('data-building', 'b7');
  await page.locator('#mapQ').fill('Бейбитшилик 73');
  await expect(page.locator('#mapHits .map-hit').first()).toHaveAttribute('data-building', 'b8');
});

test('tiles mocked: MapLibre shows our buildings with labels; a label opens the sheet', async ({ page, lang }) => {
  await onboard(page, lang);
  await tilesOk(page);
  await page.goto('/map');
  await expect(page.locator('.gl-wrap[data-mode="gl"]')).toBeVisible({ timeout: 20_000 });
  await expect(page.locator('.map-fallback')).toHaveCount(0);
  await expect(page.locator('.maplibregl-ctrl-attrib')).toContainText('OpenStreetMap');
  const label7 = page.locator('.gl-label[data-building="b7"]');
  await expect(label7).toHaveAttribute('aria-label', new RegExp('^' + nm(b('b7'), lang)));
  await expect(label7).toBeVisible(); // far out it is the «5» badge, close in the full name
  await label7.click();
  await expect(page.locator('article.map-info.in-sheet[data-building="b7"]')).toBeVisible();
  await fits(page);
});

test('«Қате бар»: a guest is asked to sign in; a student sends a reason; the daily limit is shown', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await onboard(page, lang);
  await page.goto('/map');
  await page.locator('#mapQ').fill('агроном');
  await page.locator('#mapHits [data-building="b7"]').click();
  await page.locator('article.map-info.in-sheet').getByRole('button', { name: t('Қате бар', 'Есть ошибка') }).click();
  await expect(page.getByRole('heading', { name: t('Картадағы қате', 'Ошибка на карте') })).toBeVisible();
  await expect(page.getByRole('button', { name: t('Telegram арқылы кір', 'Войти через Telegram') })).toBeVisible();

  // signed in
  const sent: Record<string, unknown>[] = [];
  await page.route('**/api/me', r => r.fulfill({ json: { user: student(lang), needsConsent: false, inboxUnread: 0 } }));
  await page.route('**/api/me/notifications**', r => r.fulfill({ json: { items: [], unread: 0 } }));
  await page.route('**/api/campus-map/reports', async r => {
    sent.push(r.request().postDataJSON());
    if (sent.length > 1) return r.fulfill({ status: 429, json: { error: { code: 'limit', message: t('Бүгін картаға жеткілікті хабарлама жібердіңіз. Ертең қайталаңыз.', 'На сегодня вы отправили достаточно сообщений о карте. Повторите завтра.') } } });
    return r.fulfill({ status: 201, json: { id: 1, status: 'pending' } });
  });
  await page.goto('/map');
  await page.locator('#mapQ').fill('агроном');
  await page.locator('#mapHits [data-building="b7"]').click();
  await page.locator('article.map-info.in-sheet').getByRole('button', { name: t('Қате бар', 'Есть ошибка') }).click();
  const send = page.getByRole('button', { name: t('Жіберу', 'Отправить'), exact: true });
  await expect(send).toBeDisabled();
  await page.getByRole('radio', { name: t('Басқа', 'Другое') }).check();
  await expect(send).toBeDisabled(); // «Басқа» needs a comment
  await page.getByRole('radio', { name: t('Аты қате', 'Неверное название') }).check();
  await page.locator('#mapReportText').fill('Студенттер «5 корпус» дейді');
  await send.click();
  await expect(page.getByText(t('Рахмет! Модератор тексереді', 'Спасибо! Модератор проверит'))).toBeVisible();
  expect(sent[0]).toEqual({ target: 'b7', name: nm(b('b7'), lang), reason: 'name', text: 'Студенттер «5 корпус» дейді' });

  // the next one today: the server's limit message
  await page.locator('#mapHits [data-building="b7"]').click();
  await page.locator('article.map-info.in-sheet').getByRole('button', { name: t('Қате бар', 'Есть ошибка') }).click();
  await page.getByRole('radio', { name: t('Жұмыс уақыты өзгерген', 'Изменились часы работы') }).check();
  await page.getByRole('button', { name: t('Жіберу', 'Отправить'), exact: true }).click();
  await expect(page.getByText(t('Бүгін картаға жеткілікті хабарлама жібердіңіз', 'На сегодня вы отправили достаточно сообщений о карте'))).toBeVisible();
  await fits(page);
});

test('corrections from the moderators are applied over the data', async ({ page, lang }) => {
  await onboard(page, lang);
  await page.route('**/api/campus-map/fixes', r => r.fulfill({ json: { fixes: [{ target: 'b8', patch: { name: { kk: 'Алтыншы корпус', ru: 'Шестой корпус' } } }, { target: 'b15', patch: { gone: true } }] } }));
  await page.goto('/map');
  await page.locator('#mapQ').fill('Бейбітшілік 73');
  await expect(page.locator('#mapHits [data-building="b8"]')).toContainText(lang === 'ru' ? 'Шестой корпус' : 'Алтыншы корпус');
  await page.locator('#mapQ').fill('');
  await expect(page.locator('#mapRes [data-building="b1"]')).toBeVisible();
  await expect(page.locator('#mapRes [data-building="b15"]')).toHaveCount(0);
});

test('3D tilt and the map style: toggles, remembered on the device; screenshots at 390 px', async ({ page, lang }, info) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await onboard(page, lang);
  await tilesOk(page);
  await page.goto('/map');
  const map = page.locator('#campusMap');
  await expect(page.locator('.gl-wrap[data-mode="gl"]')).toBeVisible({ timeout: 20_000 });
  // opens top-down, like 2GIS
  await expect(map).toHaveAttribute('data-view', '2d');
  const b3 = page.locator('#map3d');
  await expect(b3).toHaveAttribute('aria-pressed', 'false');
  const shot = async (name: string) => {
    if (info.project.name !== 'kk-390') return;
    await page.waitForTimeout(1200);
    await map.screenshot({ path: `../docs/design/campus-map/${name}-390.png` });
  };
  await map.scrollIntoViewIfNeeded();
  await shot('siva-2d');
  await b3.click();
  await expect(map).toHaveAttribute('data-view', '3d');
  await expect(b3).toHaveAttribute('aria-pressed', 'true');
  await shot('siva-3d');
  // remembered: the next visit opens tilted
  await page.reload();
  await expect(page.locator('#campusMap')).toHaveAttribute('data-view', '3d', { timeout: 20_000 });
  // the compass returns to north and pitch 0
  await page.locator('.maplibregl-ctrl-compass').click();
  await expect(page.locator('#campusMap')).toHaveAttribute('data-view', '2d');

  // «Кешкі қала»: a second colour style, remembered
  const ev = page.locator('.map-style-sw [data-style="evening"]');
  await expect(ev).toHaveText(t('Кешкі қала', 'Вечерний город'));
  await ev.click();
  await expect(ev).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('.gl-wrap[data-mode="gl"] #campusMap')).toBeVisible({ timeout: 20_000 });
  await shot('evening-2d');
  await page.locator('#map3d').click();
  await expect(page.locator('#campusMap')).toHaveAttribute('data-view', '3d');
  await shot('evening-3d');
  await page.reload();
  await expect(page.locator('.map-style-sw [data-style="evening"]')).toHaveAttribute('aria-pressed', 'true');
  await fits(page);
});

const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64');

test('satellite: hidden without config; with it, «Спутник» shows the raster under our outlines with its credit', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await onboard(page, lang);
  await tilesOk(page);
  await page.goto('/map');
  await expect(page.locator('.gl-wrap[data-mode="gl"]')).toBeVisible({ timeout: 20_000 });
  await expect(page.locator('.map-base-sw')).toHaveCount(0);

  // the CSP allows a satellite origin only when the build names it (NEXT_PUBLIC_MAP_SATELLITE_ORIGIN); the e2e build names
  // none, so the mocked tiles come from our own host (https of 'self')
  const host = new URL(page.url()).host;
  await page.route('**/api/config', r => r.fulfill({ json: { ...config, mapSatellite: {
    tiles: `https://${host}/sat-e2e/{z}/{x}/{y}.png`, attribution: '© Mapbox © Maxar', maxzoom: 19 } } }));
  let tiles = 0;
  await page.route(`https://${host}/sat-e2e/**`, r => { tiles++; return r.fulfill({ status: 200, contentType: 'image/png', body: PNG }); });
  await page.reload();
  const sat = page.locator('.map-base-sw [data-base="satellite"]');
  await expect(sat).toHaveText(t('Спутник', 'Спутник'));
  await sat.click();
  await expect(sat).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('#campusMap')).toHaveAttribute('data-base', 'satellite', { timeout: 20_000 });
  await page.locator('.maplibregl-ctrl-attrib-button').click().catch(() => undefined);
  await expect(page.locator('.maplibregl-ctrl-attrib')).toContainText('Maxar');
  await expect.poll(() => tiles).toBeGreaterThan(0);
  // our buildings stay on top, as outlines with labels
  await expect(page.locator('.gl-label[data-building="b1"]')).toBeVisible();
  await expect(page.locator('#map3d')).toHaveCount(0); // no volumes on the satellite
  // remembered
  await page.reload();
  await expect(page.locator('#campusMap')).toHaveAttribute('data-base', 'satellite', { timeout: 20_000 });
  await page.locator('.map-base-sw [data-base="scheme"]').click();
  await expect(page.locator('#campusMap')).toHaveAttribute('data-base', 'scheme', { timeout: 20_000 });
});

test.describe('without the service worker (its cache would answer before page.route)', () => {
test.use({ serviceWorkers: 'block' });
test('«Қайталау» after the data failed to load (offline) loads it again', async ({ page, lang }) => {
  await onboard(page, lang);
  let blocked = 0;
  // the data file is its own chunk: fail it once, as a dropped connection would
  await page.route('**/_next/static/chunks/*.js', async route => {
    const res = await route.fetch();
    const body = await res.text();
    if (!blocked && body.includes('centroid') && body.includes('noPolygon')) { blocked++; return route.abort('internetdisconnected'); }
    return route.fulfill({ response: res, body });
  });
  await page.goto('/map');
  await expect(page.locator('.map-fallback')).toHaveAttribute('data-why', 'data');
  expect(blocked).toBe(1);
  await page.locator('.map-fallback').getByRole('button', { name: label(lang, 'Қайталау', 'Повторить') }).click();
  // the data is back (search works); the tiles are still blocked by the fixture, so the plan stays, not «loading» forever
  await page.locator('#mapQ').fill('техфак');
  await expect(page.locator('#mapHits [data-building="b5"]')).toBeVisible();
  await expect(page.locator('.map-fallback')).toBeVisible();
  await expect(page.locator('.gl-loading')).toHaveCount(0);
});
});

test('TileJSON answers but every tile fails: the plan, not a blank map', async ({ page, lang }) => {
  await onboard(page, lang);
  await page.route('https://tiles.openfreemap.org/**', route => {
    const u = new URL(route.request().url());
    if (u.pathname === '/planet') return route.fulfill({ json: { tilejson: '3.0.0', tiles: ['https://tiles.openfreemap.org/planet/{z}/{x}/{y}.pbf'], minzoom: 0, maxzoom: 14, vector_layers: [] } });
    return route.fulfill({ status: 503, body: 'busy' });
  });
  await page.goto('/map');
  await expect(page.locator('.map-fallback')).toBeVisible({ timeout: 20_000 });
  await expect(page.locator('#planBox')).toBeVisible();
});

test('the PE sports hall (Потанин 16/1) is found by the timetable\'s words', async ({ page, lang }) => {
  await onboard(page, lang);
  await page.goto('/map');
  await page.locator('#mapQ').fill('Спорт зал Потанина 16/1');
  const row = page.locator('#mapHits .map-hit').first();
  await expect(row).toHaveAttribute('data-poi', 'g70000001031505032');
  await row.click();
  await expect(page.locator('article.map-info.in-sheet[data-poi="g70000001031505032"]')).toContainText(
    lang === 'kk' ? 'Сарыарқа спорт кешені — дене шынықтыру сабақтары' : 'Спорткомплекс «Сарыарка» — занятия по физкультуре');
});
