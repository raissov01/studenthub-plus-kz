/* The campus map data and logic (lib/campus-map.ts). Run: npx tsx --test src/lib/campus-map.test.ts */
import { test } from 'node:test';
import assert from 'node:assert/strict';
import raw from './data/campus-map.json';
import prov from './data/campus-map.provenance.json';
import { INSTITUTES } from './data/katu';
import { BUILDINGS } from './data/campus';
import {
  applyFixes, facingBearing, fieldMatches, fold, hoursText, inAstana, openNow, roomToBuilding, routeLinks, searchMap,
  type CampusMapData, type LngLat,
} from './campus-map';
import { contrast, mapStyle, PALETTES, tileConfig, ATTRIBUTION } from './map-style';

const data = raw as unknown as CampusMapData;
const cyr = /[А-Яа-яӘәҒғҚқҢңӨөҰұҮүҺһІі]/;

test('data: every building has a centroid in Astana, an outline (or a stated reason), names in kk and ru', () => {
  assert.ok(data.buildings.length >= 18, `${data.buildings.length} buildings`);
  const ids = new Set<string>();
  for (const b of data.buildings) {
    assert.ok(!ids.has(b.id), `duplicate id ${b.id}`); ids.add(b.id);
    assert.ok(inAstana(b.centroid), `${b.id} centroid ${b.centroid}`);
    assert.ok(b.name.kk.trim() && b.name.ru.trim() && cyr.test(b.name.kk) && cyr.test(b.name.ru), `${b.id} names`);
    if (b.polygon) {
      assert.ok(b.polygon.length >= 4, `${b.id} polygon too short`);
      assert.deepEqual(b.polygon[0], b.polygon[b.polygon.length - 1], `${b.id} ring not closed`);
      for (const p of b.polygon) assert.ok(inAstana(p as LngLat), `${b.id} vertex ${p}`);
    } else assert.ok(b.noPolygon, `${b.id}: no outline and no reason`);
    for (const k of b.institutes) assert.ok(INSTITUTES.some(i => i.key === k), `${b.id}: unknown institute ${k}`);
    assert.equal(b.institutesConfirmed, false, 'the faculty -> institute mapping is ours until the university confirms it');
    for (const e of b.entrances) assert.ok(inAstana(e.at), `${b.id} entrance`);
  }
  // the outline count does not silently drop (3 campus objects have none: 62/1, «Жастар», the warehouse)
  assert.ok(data.buildings.filter(b => b.polygon).length >= 15);
});

test('data: the old building ids b1–b15 all exist (events, clubs, lost & found point at them)', () => {
  for (const b of BUILDINGS) assert.ok(data.buildings.some(x => x.id === b.id), b.id);
});

test('data: places are inside Astana, in a known category, with unique ids; hours are well-formed', () => {
  assert.ok(data.pois.length >= 20, `${data.pois.length} places`);
  assert.equal(new Set(data.pois.map(p => p.id)).size, data.pois.length);
  for (const p of data.pois) {
    assert.ok(inAstana(p.at), `${p.id} at ${p.at}`);
    assert.match(p.id, /^g\d{6,20}$/);
    assert.ok(['canteen', 'library', 'medical', 'atm', 'print', 'shop', 'gym', 'pharmacy'].includes(p.cat), p.cat);
    if (p.hours && p.hours !== '24/7') {
      for (const [d, spans] of Object.entries(p.hours)) {
        assert.ok(['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'].includes(d), d);
        for (const [a, b] of spans!) assert.match(`${a}-${b}`, /^\d\d:\d\d-\d\d:\d\d$/);
      }
    }
    if (p.building) assert.ok(data.buildings.some(b => b.id === p.building), `${p.id} -> ${p.building}`);
  }
});

test('provenance: every building and place has its source page and fetch time; rights and OSM noted', () => {
  assert.match(prov.rights, /2GIS/);
  assert.match(prov.rights, /OpenStreetMap/);
  assert.ok(prov.pages.length > 5);
  for (const b of data.buildings) {
    const p = prov.buildings.find(x => x.id === b.id);
    assert.ok(p, `no provenance for ${b.id}`);
    if (b.src.geometry === '2gis') {
      assert.ok(p.source_urls.length && p.source_urls.every(u => u.startsWith('https://2gis.kz/')), `${b.id} urls`);
      assert.ok(p.fetched_at.length, `${b.id} fetched_at`);
    }
  }
  for (const x of data.pois) {
    const p = prov.pois.find(y => y.id === x.id);
    assert.ok(p && p.source_url.startsWith('https://2gis.kz/') && p.fetched_at, `no provenance for ${x.id}`);
  }
  assert.ok(Array.isArray(prov.osm_mismatches));
});

test('data: facts only — no photos, reviews, ratings, contacts or 2GIS branding', () => {
  const s = JSON.stringify(raw);
  for (const bad of ['photo', 'review', 'rating', 'phone', 'http', '2ГИС', '2GIS']) assert.ok(!s.includes(bad), `data file contains «${bad}»`);
});

/* ---------- search ---------- */

const ids = (q: string) => searchMap(data, q).map(h => h.item.id);
const first = (q: string) => ids(q)[0];

test('search: what students call it, in kk and ru, with Kazakh letters or without', () => {
  assert.deepEqual(new Set(ids('техфак').slice(0, 2)), new Set(['b3', 'b5']));
  assert.equal(first('агроном'), 'b7');
  assert.equal(first('Агрономия корпусы'), 'b7');
  assert.equal(first('5 корпус'), 'b7');
  assert.equal(first('5-корпус'), 'b7');
  assert.ok(!ids('5 корпус').includes('b2'), '«5 этаж» of 2 корпус is not «5 корпус»');
  assert.equal(first('Бейбітшілік 73'), 'b8');
  assert.equal(first('Бейбитшилик 73'), 'b8');
  assert.equal(first('бас корпус'), 'b1');
  assert.equal(first('Главный корпус'), 'b1');
  assert.equal(first('Жеңіс 62'), 'b1');
  assert.ok(!ids('Жеңіс 62').includes('b3'), '«62» is not «62В»');
  assert.equal(first('62Б'), 'b5');
  assert.equal(first('отдел кадров'), 'b1');
  assert.equal(first('ветфак'), 'b2');
  assert.equal(first('ЦОО'), 'c6');
  assert.equal(first('№5 жатақхана'), 'b10');
  assert.equal(first('общежитие 5'), 'b10');
});

test('search: institutes of the current structure find their buildings', () => {
  assert.ok(ids('Инжиниринг және тамақ').includes('b5'));
  assert.ok(ids('Институт энергетики').includes('b1'));
  assert.ok(ids('Жер ресурстары және сәулет').includes('b8'));
});

test('search: places by name and category', () => {
  const canteens = searchMap(data, 'асхана').filter(h => h.type === 'poi');
  assert.ok(canteens.length >= 2 && canteens.every(h => h.type === 'poi' && h.item.cat === 'canteen'));
  assert.ok(searchMap(data, 'банкомат').some(h => h.type === 'poi' && h.item.cat === 'atm'));
  assert.deepEqual(searchMap(data, '   '), []);
});

test('fold and fieldMatches', () => {
  assert.equal(fold('  Бейбітшілік көшесі, 73 '), 'беибитшилик кошеси 73');
  assert.ok(fieldMatches('Әлия Молдағұлова көшесі, 27', 'молдагулова 27'));
  assert.ok(!fieldMatches('Әлия Молдағұлова көшесі, 27Г', 'молдагулова 27'));
  assert.ok(!fieldMatches('2 корпус; 2515 кабинет; 5 этаж', '5 корпус'), 'order matters');
});

/* ---------- route links ---------- */

test('route links: 2GIS lon,lat; Google and Yandex lat,lon; walking; no keys', () => {
  const r = routeLinks([71.40969, 51.187007]);
  assert.equal(r.dgis, 'dgis://2gis.ru/routeSearch/rsType/pedestrian/to/71.40969,51.187007');
  assert.equal(r.gisWeb, 'https://2gis.kz/astana/directions/points/%7C71.40969%2C51.187007');
  assert.equal(r.google, 'https://www.google.com/maps/dir/?api=1&destination=51.187007%2C71.40969&travelmode=walking');
  assert.equal(r.yandex, 'https://yandex.kz/maps/?rtext=~51.187007%2C71.40969&rtt=pd');
  for (const u of Object.values(r)) assert.ok(!/key=|apikey/i.test(u));
  // rounding to 6 decimals, no float noise
  assert.equal(routeLinks([71.1234567891, 51.0000001]).google, 'https://www.google.com/maps/dir/?api=1&destination=51%2C71.123457&travelmode=walking');
});

/* ---------- hours ---------- */

test('hours: grouped days in each language, open now in Astana time', () => {
  const h = { Mon: [['09:00', '13:00'], ['15:00', '18:00']], Tue: [['09:00', '13:00'], ['15:00', '18:00']], Wed: [['09:00', '13:00'], ['15:00', '18:00']],
    Thu: [['09:00', '13:00'], ['15:00', '18:00']], Fri: [['09:00', '13:00'], ['15:00', '18:00']], Sat: [['10:00', '14:00']] } as never;
  assert.equal(hoursText(h, 'kk'), 'Дс–Жм 09:00–13:00, 15:00–18:00; Сб 10:00–14:00');
  assert.equal(hoursText(h, 'ru'), 'Пн–Пт 09:00–13:00, 15:00–18:00; Сб 10:00–14:00');
  assert.equal(hoursText('24/7', 'kk'), 'Тәулік бойы');
  assert.equal(hoursText(null, 'kk'), '');
  // 2026-11-30 is a Monday; 05:30 UTC = 10:30 in Astana
  assert.equal(openNow(h, new Date('2026-11-30T05:30:00Z')), true);
  assert.equal(openNow(h, new Date('2026-11-30T08:30:00Z')), false, '13:30 lunch break');
  assert.equal(openNow(h, new Date('2026-12-06T05:30:00Z')), false, 'Sunday');
  assert.equal(openNow({ Mon: [['20:00', '02:00']] }, new Date('2026-11-30T16:00:00Z')), true, 'past midnight');
  assert.equal(openNow(null, new Date()), null);
});

/* ---------- the room rule (unconfirmed) ---------- */

test('roomToBuilding: NFRR = building N, floor F (rule confirmed); the building of a number confirmed only from 2GIS', () => {
  assert.deepEqual(roomToBuilding('2405'), { code: '2405', corp: 2, floor: 4, building: 'b2', buildingConfirmed: true });
  assert.deepEqual(roomToBuilding('1414'), { code: '1414', corp: 1, floor: 4, building: 'b1', buildingConfirmed: true });
  assert.deepEqual(roomToBuilding('2-109'), { code: '2109', corp: 2, floor: 1, building: 'b2', buildingConfirmed: true });
  assert.deepEqual(roomToBuilding('4214'), { code: '4214', corp: 4, floor: 2, building: 'b5', buildingConfirmed: false }, '4 = 62Б is our guess');
  assert.equal(roomToBuilding('5301')?.building, 'b7');
  assert.equal(roomToBuilding('6110')?.building, 'b8');
  for (const c of ['3201', '7101', '8210']) assert.deepEqual([roomToBuilding(c)?.building, roomToBuilding(c)?.buildingConfirmed], [null, false], c);
  assert.equal(roomToBuilding('207'), null, '3 digits carry no building');
  for (const bad of ['', 'abc', '12345', '0101', '1012', 'ауд. 1414']) assert.equal(roomToBuilding(bad), null, bad);
  // the rule fits every 2GIS comment that has both a room and a floor
  for (const b of data.buildings) for (const o of b.offices) {
    const m = o.where.match(/(\d{4})\D[^;]*кабинет; (\d) этаж/);
    if (m && b.corp) assert.deepEqual([roomToBuilding(m[1])?.corp, roomToBuilding(m[1])?.floor], [b.corp, +m[2]], o.where);
  }
  // the data agrees: corpConfirmed only for 1, 2, 5, 6
  for (const b of data.buildings) assert.equal(b.corpConfirmed, !!b.corp && [1, 2, 5, 6].includes(b.corp), b.id);
});

test('owner decisions: №6 (Армандастар 2/2) and №8 (27Д) on the map; PE at Потанин 16/1 is a place, not a building', () => {
  const c3 = data.buildings.find(b => b.id === 'c3')!;
  assert.match(c3.address!.ru, /2\/2/);
  assert.equal(c3.name.kk, '№6 жатақхана');
  assert.match(data.buildings.find(b => b.id === 'c6')!.address!.ru, /27д/);
  assert.ok(!data.buildings.some(b => /Потанин/.test(b.address?.ru ?? '')));
  const pe = searchMap(data, 'Спорт зал Потанина 16/1')[0];
  assert.equal(pe?.type, 'poi');
  assert.match((pe!.item as { nameKk?: string }).nameKk!, /Сарыарқа спорт кешені — дене шынықтыру сабақтары/);
  assert.equal(searchMap(data, 'дене шынықтыру')[0]?.item.id, pe!.item.id);
  // outlines and provenance agree: no outline means no outline source
  for (const b of data.buildings) assert.equal(b.src.geometry === null, b.polygon === null, b.id);
});

/* ---------- corrections ---------- */

test('applyFixes: name, point, hours, note; «gone» hides; bad points ignored', () => {
  const pid = data.pois[0].id;
  const d = applyFixes(data, [
    { target: 'b8', patch: { name: { kk: '6 корпус' }, note: 'Кіреберіс аулада' } },
    { target: 'b1', patch: { at: [37.6, 55.7] } },
    { target: pid, patch: { hours: 'Дс–Жм 08:00–20:00', name: { ru: 'Жаңа ат' } } },
    { target: 'b15', patch: { gone: true } },
  ]);
  const b8 = d.buildings.find(b => b.id === 'b8')!;
  assert.equal(b8.name.kk, '6 корпус');
  assert.equal(b8.name.ru, data.buildings.find(b => b.id === 'b8')!.name.ru, 'the other language stays');
  assert.equal(b8.note, 'Кіреберіс аулада');
  assert.deepEqual(d.buildings.find(b => b.id === 'b1')!.centroid, data.buildings.find(b => b.id === 'b1')!.centroid, 'Moscow ignored');
  assert.equal(d.pois.find(p => p.id === pid)!.hoursText, 'Дс–Жм 08:00–20:00');
  assert.equal(d.pois.find(p => p.id === pid)!.name, 'Жаңа ат');
  assert.ok(!d.buildings.some(b => b.id === 'b15'));
  // a corrected point is the route target: the old entrances go
  const moved = applyFixes(data, [{ target: 'b2', patch: { at: [71.4101, 51.1881] } }]).buildings.find(b => b.id === 'b2')!;
  assert.deepEqual(moved.centroid, [71.4101, 51.1881]);
  assert.deepEqual(moved.entrances, []);
  assert.equal(data.buildings.find(b => b.id === 'b8')!.name.kk, 'Сәулет корпусы', 'the static data is not mutated');
  assert.equal(applyFixes(data, []), data);
  assert.equal(applyFixes(data, null), data);
});

/* ---------- tiles ---------- */

test('tiles: OpenFreeMap by default, a self-hosted TileJSON (pmtiles serve) by config; attribution always', () => {
  const def = tileConfig({});
  assert.equal(def.tilejson, 'https://tiles.openfreemap.org/planet');
  assert.equal(def.provider, 'openfreemap');
  const own = tileConfig({ NEXT_PUBLIC_MAP_TILEJSON: 'https://tiles.example.kz/astana.json', NEXT_PUBLIC_MAP_GLYPHS: 'https://tiles.example.kz/fonts/{fontstack}/{range}.pbf' });
  assert.equal(own.provider, 'self');
  assert.equal(own.tilejson, 'https://tiles.example.kz/astana.json');
  const s = mapStyle(def);
  assert.equal(s.version, 8);
  assert.ok(s.sources.base);
  assert.match(ATTRIBUTION, /© .*OpenStreetMap.* contributors/);
  assert.ok(String(JSON.stringify(s)).includes('OpenMapTiles'));
  // flat colours: no blur, no gradient shading; city volumes only from zoom 15 and only with a tile height
  assert.ok(!JSON.stringify(s).match(/blur|"fill-extrusion-vertical-gradient":true/));
  const city = s.layers.find(l => l.id === 'building-3d')!;
  assert.equal(city.type, 'fill-extrusion');
  assert.equal(city.minzoom, 15);
});

test('3D: the tilt looks at the main building from its entrance side (Жеңіс даңғылы, the west)', () => {
  const b1 = data.buildings.find(b => b.id === 'b1')!;
  const br = facingBearing(b1);
  assert.ok(br > 45 && br < 135, `bearing ${br}: the camera looks east, the west front faces the viewer`);
  assert.equal(facingBearing(undefined), 0);
});

test('map styles: «SIVA» and «Кешкі қала»; labels ≥ 4.5:1 on their halo and on the land; flat (no blur)', () => {
  for (const [name, P] of Object.entries(PALETTES)) {
    assert.ok(contrast(P.label, P.labelHalo) >= 4.5, `${name}: label on halo ${contrast(P.label, P.labelHalo).toFixed(2)}`);
    assert.ok(contrast(P.label, P.ground) >= 4.5, `${name}: label on land ${contrast(P.label, P.ground).toFixed(2)}`);
    const s = mapStyle(tileConfig({}), name as 'siva' | 'evening');
    assert.equal(s.layers.find(l => l.id === 'ground')!.paint!['background-color' as never], P.ground);
    assert.ok(!JSON.stringify(s).match(/blur|"fill-extrusion-vertical-gradient":true/));
  }
  assert.equal(contrast('#000000', '#FFFFFF').toFixed(0), '21');
});
