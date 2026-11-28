/* The real campus map (docs/CAMPUS_MAP.md): pure logic over the data file lib/data/campus-map.json (2GIS facts with the
   2GIS director's permission + OSM, built by tools/campus-2gis) and the moderators' corrections (GET /api/campus-map/fixes).
   Search over the three names of a building, route links to 2GIS / Google / Yandex, opening hours, the room-number rule.
   Tested in campus-map.test.ts. The data file is only ever imported dynamically (loadCampusMap): the map page's chunk. */
import type { Lang, LText } from '@/lib/types';
import { instituteByKey } from '@/lib/data/katu';

export type LngLat = [number, number];
export type MapKind = 'study' | 'dorm' | 'other';
export type PoiCat = 'canteen' | 'library' | 'medical' | 'atm' | 'print' | 'shop' | 'gym' | 'pharmacy';
export type DayKey = 'Mon' | 'Tue' | 'Wed' | 'Thu' | 'Fri' | 'Sat' | 'Sun';
export type Hours = '24/7' | Partial<Record<DayKey, [string, string][]>>;

export interface MapBuilding {
  id: string; kind: MapKind;
  /** what students call it (the big name) */
  name: { kk: string; ru: string };
  /** what they type: old faculty names (2GIS), «5 корпус», «техфак», street + number */
  aliases: string[];
  /** keys of katu-structure.json; the old faculty -> institute mapping is ours, not the university's */
  institutes: string[]; institutesConfirmed: boolean;
  /** teaching building number used in room codes (1 = Бас корпус); null when unknown */
  corp: number | null;
  /** the corp number is tied to this building by 2GIS («1 корпус»…); false = our guess (4 = 62Б), shown «расталмаған» */
  corpConfirmed: boolean;
  address: { kk: string; ru: string } | null;
  floors: number | null;
  centroid: LngLat; polygon: LngLat[] | null;
  entrances: { at: LngLat; from?: LngLat }[];
  /** 2GIS branches inside (Russian, as 2GIS has them): «отдел кадров», «1303 кабинет; 3 этаж» */
  offices: { ru: string; where: string; gis: string }[];
  /** geometry: where the outline is from (null without one); point: where the centroid is from */
  src: { geometry: '2gis' | 'osm' | null; point: '2gis' | 'osm' | null; gis: string | null; osm: string | null };
  noPolygon?: string;
  /** from a moderator's correction */
  note?: string; hoursText?: string;
}
export interface MapPoi {
  id: string; cat: PoiCat; name: string; address: string; where: string; at: LngLat;
  hours: Hours | null; building: string | null; src: { gis: string };
  /** what students also call it («Спорт зал Потанина 16/1» in the timetable) */
  aliases?: string[];
  /** from a moderator's correction */
  nameKk?: string; note?: string; hoursText?: string;
}
export interface CampusMapData { version: number; built_at: string; buildings: MapBuilding[]; pois: MapPoi[] }
export interface MapFix { target: string; patch: { name?: { kk?: string; ru?: string }; hours?: string; at?: LngLat; gone?: boolean; note?: string } }

export const loadCampusMap = (): Promise<CampusMapData> => import('@/lib/data/campus-map.json').then(m => m.default as unknown as CampusMapData);

/** Astana's box (also the server's check of a corrected point) */
export const ASTANA = { south: 51.0, west: 71.2, north: 51.3, east: 71.7 };
export const inAstana = ([lon, lat]: LngLat) => lat >= ASTANA.south && lat <= ASTANA.north && lon >= ASTANA.west && lon <= ASTANA.east;
/** the main campus: centre and bounds the map opens on */
export const CAMPUS_CENTER: LngLat = [71.41178, 51.18692];
export const CAMPUS_BOUNDS: [LngLat, LngLat] = [[71.4075, 51.1848], [71.4165, 51.1888]];

export const POI_CAT: Record<PoiCat, { l: [string, string]; icon: 'food' | 'book' | 'health' | 'tenge' | 'printer' | 'cart' | 'sport' | 'pill' }> = {
  canteen: { l: ['Асхана', 'Столовая'], icon: 'food' },
  library: { l: ['Кітапхана', 'Библиотека'], icon: 'book' },
  medical: { l: ['Медпункт', 'Медпункт'], icon: 'health' },
  atm: { l: ['Банкомат', 'Банкомат'], icon: 'tenge' },
  print: { l: ['Басып шығару', 'Печать'], icon: 'printer' },
  shop: { l: ['Дүкен', 'Магазин'], icon: 'cart' },
  gym: { l: ['Спортзал', 'Спортзал'], icon: 'sport' },
  pharmacy: { l: ['Дәріхана', 'Аптека'], icon: 'pill' },
};

/* ---------- corrections ---------- */

/** the data with the moderators' corrections on top: a new name / point / hours / note; «gone» hides the item */
export function applyFixes(d: CampusMapData, fixes: MapFix[] | null | undefined): CampusMapData {
  if (!fixes || !fixes.length) return d;
  const by = new Map(fixes.filter(f => f && typeof f.target === 'string' && f.patch && typeof f.patch === 'object').map(f => [f.target, f.patch]));
  const okAt = (a: unknown): a is LngLat => Array.isArray(a) && a.length === 2 && a.every(n => typeof n === 'number' && Number.isFinite(n)) && inAstana(a as LngLat);
  const str = (s: unknown) => (typeof s === 'string' && s.trim() ? s.trim() : undefined);
  const buildings = d.buildings.flatMap(b => {
    const p = by.get(b.id);
    if (!p) return [b];
    if (p.gone === true) return [];
    const n = { ...b, name: { kk: str(p.name?.kk) ?? b.name.kk, ru: str(p.name?.ru) ?? b.name.ru } };
    // a corrected point is the route target too: the old entrances no longer apply
    if (okAt(p.at)) { n.centroid = p.at; n.entrances = []; }
    if (str(p.note)) n.note = str(p.note);
    if (str(p.hours)) n.hoursText = str(p.hours);
    return [n];
  });
  const pois = d.pois.flatMap(x => {
    const p = by.get(x.id);
    if (!p) return [x];
    if (p.gone === true) return [];
    const n = { ...x, name: str(p.name?.ru) ?? x.name };
    if (str(p.name?.kk)) n.nameKk = str(p.name?.kk);
    if (okAt(p.at)) n.at = p.at;
    if (str(p.note)) n.note = str(p.note);
    if (str(p.hours)) n.hoursText = str(p.hours);
    return [n];
  });
  return { ...d, buildings, pois };
}

/* ---------- search ---------- */

const FOLD: Record<string, string> = { 'ә': 'а', 'ғ': 'г', 'қ': 'к', 'ң': 'н', 'ө': 'о', 'ұ': 'у', 'ү': 'у', 'һ': 'х', 'і': 'и', 'ё': 'е', 'й': 'и' };
/** lower case, Kazakh letters folded to their Russian look-alikes (Бейбітшілік = Бейбитшилик), punctuation -> spaces */
export function fold(s: string): string {
  return s.toLowerCase().replace(/[әғқңөұүһіёй]/g, c => FOLD[c]).replace(/[^\p{L}\p{N}]+/gu, ' ').trim();
}
const words = (s: string) => fold(s).split(' ').filter(Boolean);

/** every query word in order inside one field; a number must be the whole word («62» is not «62В»), a word may be the
    start of one («агроном» -> «Агрономия») */
export function fieldMatches(field: string, query: string): boolean {
  const q = words(query), f = words(field);
  if (!q.length) return false;
  let i = 0;
  for (const w of f) {
    const want = q[i];
    if (/^\d+$/.test(want) ? w === want : w.startsWith(want)) i++;
    if (i === q.length) return true;
  }
  return false;
}

export type MapHit = { type: 'building'; item: MapBuilding; score: number } | { type: 'poi'; item: MapPoi; score: number };

/** the fields a building is found by, best first: its name, aliases, institutes, number + address, offices inside */
function buildingFields(b: MapBuilding): [number, string[]][] {
  const inst = b.institutes.map(k => instituteByKey(k)?.name).filter(Boolean).flatMap(n => [n!.kk, n!.ru]);
  const num = b.corp ? [`${b.corp} корпус`, `корпус ${b.corp}`] : [];
  return [
    [100, [b.name.kk, b.name.ru]],
    [80, b.aliases.concat(num)],
    [60, inst],
    [50, b.address ? [b.address.kk, b.address.ru] : []],
    [30, b.offices.map(o => o.ru + ' ' + o.where)],
  ];
}

/** buildings and places matching q (kk / ru / mixed), best first; [] for an empty query */
export function searchMap(d: CampusMapData, q: string): MapHit[] {
  if (!fold(q)) return [];
  const hits: MapHit[] = [];
  for (const b of d.buildings) {
    let score = 0;
    for (const [s, fields] of buildingFields(b)) if (fields.some(f => fieldMatches(f, q))) { score = s; break; }
    if (score && fold(b.name.kk) === fold(q)) score += 20;
    if (score) hits.push({ type: 'building', item: b, score });
  }
  for (const p of d.pois) {
    const cat = POI_CAT[p.cat].l;
    const score = [p.name, p.nameKk ?? '', ...(p.aliases ?? [])].some(f => fieldMatches(f, q)) ? 70 : cat.some(f => fieldMatches(f, q)) ? 40 : fieldMatches(p.address, q) ? 20 : 0;
    if (score) hits.push({ type: 'poi', item: p, score });
  }
  return hits.sort((a, b) => b.score - a.score);
}

/* ---------- route links (no keys; mind the coordinate order) ---------- */

export interface RouteLinks {
  /** 2GIS app scheme: lon,lat (help.2gis.com «deeplink»), walking, from the current place */
  dgis: string;
  /** 2GIS web fallback, also lon,lat: «|» = no start point (undocumented format, seen on 2gis.kz) */
  gisWeb: string;
  /** Google Maps URLs: destination=lat,lon (developers.google.com/maps/documentation/urls) */
  google: string;
  /** Yandex Maps: rtext=~lat,lon (empty start = here), rtt=pd walking */
  yandex: string;
}
const c6 = (n: number) => String(Math.round(n * 1e6) / 1e6);
export function routeLinks([lon, lat]: LngLat): RouteLinks {
  const lo = c6(lon), la = c6(lat);
  return {
    dgis: `dgis://2gis.ru/routeSearch/rsType/pedestrian/to/${lo},${la}`,
    gisWeb: `https://2gis.kz/astana/directions/points/%7C${lo}%2C${la}`,
    google: `https://www.google.com/maps/dir/?api=1&destination=${la}%2C${lo}&travelmode=walking`,
    yandex: `https://yandex.kz/maps/?rtext=~${la}%2C${lo}&rtt=pd`,
  };
}

/* ---------- opening hours ---------- */

const DAYS: DayKey[] = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'];
const DAY_L: Record<DayKey, [string, string]> = { Mon: ['Дс', 'Пн'], Tue: ['Сс', 'Вт'], Wed: ['Ср', 'Ср'], Thu: ['Бс', 'Чт'], Fri: ['Жм', 'Пт'], Sat: ['Сб', 'Сб'], Sun: ['Жс', 'Вс'] };

/** «Дс–Жм 09:00–18:00; Сб 10:00–14:00» (days with the same hours grouped); '' when unknown */
export function hoursText(h: Hours | null | undefined, lang: Lang): string {
  if (!h) return '';
  const ru = lang === 'ru';
  if (h === '24/7') return ru ? 'Круглосуточно' : lang === 'en' ? 'Open 24/7' : 'Тәулік бойы';
  const day = (d: DayKey) => (lang === 'en' ? d : DAY_L[d][ru ? 1 : 0]);
  const span = (d: DayKey) => (h[d] ?? []).map(([a, b]) => `${a}–${b}`).join(', ');
  const parts: string[] = [];
  let i = 0;
  while (i < 7) {
    const s = span(DAYS[i]);
    let j = i;
    while (j + 1 < 7 && span(DAYS[j + 1]) === s) j++;
    if (s) parts.push(`${day(DAYS[i])}${j > i ? '–' + day(DAYS[j]) : ''} ${s}`);
    i = j + 1;
  }
  return parts.join('; ');
}

/** open at `now` (Astana time, UTC+5) by the 2GIS hours; null when the hours are unknown */
export function openNow(h: Hours | null | undefined, now: Date): boolean | null {
  if (!h) return null;
  if (h === '24/7') return true;
  const t = new Date(now.getTime() + 5 * 3600e3);
  const d = DAYS[(t.getUTCDay() + 6) % 7], m = t.getUTCHours() * 60 + t.getUTCMinutes();
  const mins = (s: string) => { const [a, b] = s.split(':').map(Number); return a * 60 + b; };
  return (h[d] ?? []).some(([a, b]) => { const s = mins(a), e = mins(b); return e > s ? m >= s && m < e : m >= s || m < e; });
}

/* ---------- room numbers (rule confirmed by the owner 2026-11-28; not wired to the timetable yet) ---------- */

/** teaching building number -> building id. 1, 2, 5, 6: 2GIS address comments («1 корпус; 1414 кабинет; 4 этаж»,
    «5 корпус», «6 корпус»); 4 = 62Б only from the old campus data (not confirmed). 3, 7, 8 are not in 2GIS: unmapped. */
export const CORP_BUILDING: Record<number, string> = { 1: 'b1', 2: 'b2', 4: 'b5', 5: 'b7', 6: 'b8' };
export const CORP_CONFIRMED = new Set([1, 2, 5, 6]);

export interface RoomPlace { code: string; corp: number; floor: number; building: string | null; buildingConfirmed: boolean }
/** The room code rule (confirmed by the owner): a 4-digit NFRR (or N-FRR) is building N, floor F, room RR — «2405» =
    2 корпус, 4 қабат; «1414» = 1 корпус, 4 қабат. It also fits every 2GIS comment (1414/4, 1217/2, 1303/3, 2109/1,
    2515/5, 2601/6). Which building a number is: CORP_BUILDING; `buildingConfirmed` false for a guessed one (4). 3-digit
    codes («207» in 62Б) carry no building number: null. A hook for the official timetable import: nothing calls it yet. */
export function roomToBuilding(code: string): RoomPlace | null {
  const m = String(code ?? '').trim().match(/^(\d)\s*[-–]?\s*(\d)(\d{2})$/);
  if (!m) return null;
  const corp = +m[1], floor = +m[2];
  if (corp === 0 || floor === 0) return null;
  return { code: `${m[1]}${m[2]}${m[3]}`, corp, floor, building: CORP_BUILDING[corp] ?? null, buildingConfirmed: CORP_CONFIRMED.has(corp) };
}

/** the bearing that puts a building's main entrance towards the viewer: the camera looks the way one walks in */
export function facingBearing(b: MapBuilding | undefined): number {
  const e = b?.entrances[0];
  if (!e?.from) return 0;
  const [x0, y0] = e.from, [x1, y1] = e.at;
  const deg = Math.atan2((x1 - x0) * Math.cos(y1 * Math.PI / 180), y1 - y0) * 180 / Math.PI;
  return Math.round(((deg % 360) + 360) % 360);
}

/* ---------- names ---------- */

export const instituteNames = (b: MapBuilding, lang: Lang): string[] =>
  b.institutes.map(k => instituteByKey(k)?.name).filter(Boolean).map(n => (lang === 'ru' ? n!.ru : lang === 'en' ? n!.en : n!.kk));
/** «4 корпус · Жеңіс даңғылы, 62Б» */
export const numberAndAddress = (b: MapBuilding, L: (t: LText) => string, corpWord: (n: number) => string) =>
  [b.corp ? corpWord(b.corp) : '', b.address ? L(b.address) : ''].filter(Boolean).join(' · ');
