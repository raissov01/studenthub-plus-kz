/* Runtime switches. These are the defaults; the client loads GET /api/config once on start and replaces them
   (loadConfig). Screens read them through useConfig() so they re-render when the server's values arrive. */
import { useSyncExternalStore } from 'react';
import { tr } from '@/lib/i18n';
import type { Lang } from '@/lib/types';

export interface Config {
  /** where «Қате не алаяқтық туралы хабарлау» leads; a t.me link gets the item prefilled as ?text= */
  reportUrl: string;
  /** Telegram bot username without @, empty until the bot is public */
  botUsername: string;
  /** «Көшіп жатырсың ба?» period of the market (MARKET_SEASON), null when none */
  marketSeason: { from: string; to: string; active: boolean } | null;
  /** email + password sign-in is offered (the server can deliver codes) */
  emailAuth: boolean;
  /** «Sign in with Google» is offered (FEATURE_GOOGLE_LOGIN and the OAuth client on the server, docs/GOOGLE_LOGIN.md) */
  googleLogin: boolean;
  /** the student can connect their Platonus account and the server keeps the encrypted session (FEATURE_PLATONUS_LOGIN +
      FEATURE_PLATONUS_IMPORT + PLATONUS_SESSION_KEY, docs/PLATONUS.md): the card in Settings → Аккаунт */
  platonusConnect: boolean;
  /** «Platonus арқылы кіру» is offered on the sign-in screen (FEATURE_PLATONUS_LOGIN) */
  platonusLogin: boolean;
  /** universities whose Platonus may be connected: id + short name (the addresses stay on the server) */
  platonusUniversities: { id: string; name: string; names: Partial<Record<'kk' | 'ru' | 'en', string>> }[];
  /** Web Push (FEATURE_WEBPUSH + VAPID keys on the server): «Браузер хабарламалары» in settings, docs/PUSH.md */
  webPush: { enabled: boolean; publicKey: string };
  /** sample («Демо») cafés and print shops are listed (SHOW_SAMPLE_SHOPS on the server, a demo build only); otherwise
      real students see «coming soon» until a real partner joins (lib/shops.ts) */
  sampleShops: boolean;
  /** the campus map's satellite raster (MAP_SATELLITE_* on the server, docs/CAMPUS_MAP.md); null hides «Спутник» */
  mapSatellite: { tiles: string; attribution: string; maxzoom: number } | null;
  /** the WhatsApp bot's number, digits only (WA_BOT_NUMBER); the server sends it only while FEATURE_WHATSAPP is on, else '' */
  botNumber?: string;
  features: {
    events: boolean;
    ambassador: boolean;
    mentors: boolean;
    market: boolean;
    portfolio: boolean;
    b2b: boolean;
    quiz: boolean;
    /** «Ұпайлар / Баллы»: XP, streak, coins and the rewards shop (FEATURE_POINTS) */
    points: boolean;
    /** «Кофе / Кофейня»: campus café pre-ordering (FEATURE_CAFE) */
    cafe: boolean;
    /** «Полиграфия»: campus print / copy shop, uploads and the queue (FEATURE_PRINT) */
    print: boolean;
    /** «Сауалнамалар / Опросы» (FEATURE_SURVEYS) */
    surveys: boolean;
    /** anonymous suggestions and complaints + staff inbox (FEATURE_FEEDBACK) */
    feedback: boolean;
    /** «Әл-ауқат / Благополучие» (FEATURE_WELLBEING) */
    wellbeing: boolean;
    /** «Табылған заттар» (FEATURE_LOSTFOUND) */
    lostfound: boolean;
    /** «Пән бойынша сұрақ-жауап» (FEATURE_COURSEQA) */
    courseqa: boolean;
    /** «Пәтерлес» (FEATURE_ROOMMATES) */
    roommates: boolean;
    /** verified student status and the live student card (FEATURE_VERIFY, lib/verify.ts) */
    verify: boolean;
    /** quiz homework: a quiz assigned to a study group or by link, with a deadline and attempts (FEATURE_QUIZHW) */
    quizhw?: boolean;
    /** «Кампус сұрақтары»: closed per-university Q&A feed with polls, anonymous mode (FEATURE_CAMPUS) */
    campus?: boolean;
    /** «Клубтар»: university clubs catalogue, club pages, join requests (FEATURE_CLUBS) */
    clubs: boolean;
    /** automatic opportunity feed from Telegram channels and websites (FEATURE_FEEDS, docs/feeds.md) */
    feeds: boolean;
    /** spec 08 «kind streak»: evening reminder, milestones, session pause, 2 freezes (FEATURE_STREAK, needs points) */
    streak?: boolean;
    /** spec 10 career-fair booths: exhibitors, booth QR check-in, next-day summary (FEATURE_FAIRS, needs events) */
    fairs?: boolean;
    /** spec 02 assignment reminders on the server (FEATURE_ASSIGNMENTS, on by default there) */
    assignments?: boolean;
    /** study groups: the starosta's group timetable, one-day changes, announcements (FEATURE_GROUPS, on by default; docs/groups.md) */
    groups?: boolean;
    /** «Файлдан оқу» (cards, summary, practice quiz from an uploaded file, with page citations) and «Неге қате?»
        explanations in quiz results (FEATURE_STUDYAI, on by default; needs quiz) */
    studyai?: boolean;
    /** saved searches with new-match alerts, «Сізге сәйкес» order, «Көрілгенді жасыру» (FEATURE_ALERTS, on by default; docs/ALERTS.md) */
    alerts?: boolean;
    /** «Құжаттарым»: справка requests with status, processed by the university's staff (FEATURE_DOCREQ; docs/DOCREQ.md) */
    docreq?: boolean;
    /** exam week (docs/PWA.md): the essential screens' last answers are kept per account and shown, with their time,
        when the network or the server fails (FEATURE_OFFLINE, on by default; lib/offline.ts) */
    offline?: boolean;
    /** the university / dean's office dashboard at /admin/university: aggregates only, cells under 5 hidden (FEATURE_DEANDASH, off by default; docs/DEANDASH.md) */
    deandash?: boolean;
    /** «Сен үшін / Для тебя»: one ranked feed on top of the opportunities hub, academic first (FEATURE_FEED, off by default; lib/feed.ts) */
    feed?: boolean;
    /** «Сенің кезеңің»: the current stage of «Студенттік жол» on the home screen (FEATURE_JOURNEY, on by default) */
    journey?: boolean;
    /** the in-app book reader /read/<id> for the library's PDFs: marks, text mode, export (FEATURE_READER, on by default; docs/READER.md) */
    reader?: boolean;
    /** «Емтихан симуляторлары»: timed SAT / IELTS Academic practice mocks at /sim (FEATURE_EXAMSIM, off by default; docs/exam-sim.md) */
    examsim?: boolean;
    /** «Кітаптан сұра»: AI answers only from a book with page citations, study outputs, own uploads (FEATURE_NOTEBOOK, off by default; docs/NOTEBOOK.md) */
    notebook?: boolean;
    /** «Пәндерге пікір»: anonymous ratings and moderated tips about a subject from students who took it, shown from 5 reviews (FEATURE_SUBJECT_REVIEWS, off by default; docs/SUBJECT_REVIEWS.md) */
    subject_reviews?: boolean;
    /** the official KATU lesson timetables imported daily into the group timetable: «Сабақ кестесі», «Бүгін», picker (FEATURE_KATU_TIMETABLE, off by default; docs/KATU_TIMETABLE.md) */
    katu_timetable?: boolean;
    /** the WhatsApp bot: «WhatsApp қосу» in Settings → Хабарламалар (FEATURE_WHATSAPP, off by default; docs/WHATSAPP_BOT.md) */
    whatsapp?: boolean;
    /** the WhatsApp private chat's account features (link code, timetable, grades, certificates): FEATURE_WHATSAPP_PRIVATE, off by default */
    whatsapp_private?: boolean;
  };
}

export const CONFIG: Config = {
  reportUrl: 'https://t.me/raissov01',
  botUsername: '',
  botNumber: '',
  marketSeason: null,
  emailAuth: false,
  googleLogin: false,
  platonusConnect: false,
  platonusLogin: false,
  platonusUniversities: [],
  webPush: { enabled: false, publicKey: '' },
  sampleShops: false,
  mapSatellite: null,
  features: { events: false, ambassador: false, mentors: false, market: false, portfolio: false, b2b: false, quiz: false, points: false, cafe: false, print: false, surveys: false, feedback: false, wellbeing: false, lostfound: false, courseqa: false, roommates: false, clubs: false, feeds: false, streak: false, fairs: false, assignments: false, verify: false, groups: false, campus: false, studyai: false, alerts: false, docreq: false, quizhw: false, offline: true, deandash: false, feed: false, journey: true, reader: true, examsim: false, notebook: false, subject_reviews: false, katu_timetable: false, whatsapp: false, whatsapp_private: false },
};

export type FeatureName = keyof Config['features'];

/* ---------- runtime copy, filled from GET /api/config ---------- */
let loaded = false;
/** true once /api/config answered (or failed): until then a switched-off feature and a slow API look the same */
let ready = false;
const listeners = new Set<() => void>();
const subscribe = (l: () => void) => { listeners.add(l); return () => { listeners.delete(l); }; };
let snapshot: Config = CONFIG;

const str = (v: unknown, fb: string) => (typeof v === 'string' ? v : fb);
const markReady = () => { if (!ready) { ready = true; listeners.forEach(l => l()); } };
/** an https tile template with {z}/{x}/{y} and a credit, else null */
export function mapSatellite(v: unknown): Config['mapSatellite'] {
  if (!v || typeof v !== 'object') return null;
  const o = v as Record<string, unknown>;
  const tiles = str(o.tiles, ''), attribution = str(o.attribution, '').trim();
  if (!/^https:\/\//.test(tiles) || !['{z}', '{x}', '{y}'].every(k => tiles.includes(k)) || !attribution) return null;
  const z = typeof o.maxzoom === 'number' && o.maxzoom >= 1 && o.maxzoom <= 22 ? Math.round(o.maxzoom) : 19;
  return { tiles, attribution, maxzoom: z };
}
function platonusUniversities(v: unknown): Config['platonusUniversities'] {
  if (!Array.isArray(v)) return [];
  const out: Config['platonusUniversities'] = [];
  for (const x of v) {
    const o = x as { id?: unknown; name?: unknown; names?: Record<string, unknown> } | null;
    if (!o || typeof o.id !== 'string' || !/^[a-z0-9_-]{1,32}$/.test(o.id) || typeof o.name !== 'string') continue;
    const names: Config['platonusUniversities'][number]['names'] = {};
    for (const l of ['kk', 'ru', 'en'] as const) { const n = o.names?.[l]; if (typeof n === 'string') names[l] = n.slice(0, 60); }
    out.push({ id: o.id, name: o.name.slice(0, 60), names });
  }
  return out;
}
function season(v: unknown): Config['marketSeason'] {
  if (!v || typeof v !== 'object') return null;
  const s = v as Record<string, unknown>;
  return typeof s.from === 'string' && typeof s.to === 'string' ? { from: s.from, to: s.to, active: !!s.active } : null;
}

function webPush(v: unknown): Config['webPush'] {
  const w = v && typeof v === 'object' ? (v as Record<string, unknown>) : {};
  return w.enabled === true && typeof w.publicKey === 'string' && w.publicKey ? { enabled: true, publicKey: w.publicKey } : { enabled: false, publicKey: '' };
}

/** the last /api/config answer, so a page opened without internet keeps the switches it had (e.g. events → tickets) */
const CONFIG_KEY = 'studenthub.config';
function cachedConfig(): unknown {
  try { return JSON.parse(window.localStorage.getItem(CONFIG_KEY) || 'null'); } catch { return null; }
}

/** Fetch /api/config once per page load. No network: the last saved answer; any other failure: the defaults above. */
export async function loadConfig(): Promise<void> {
  if (loaded || typeof window === 'undefined') return;
  loaded = true;
  let j: Partial<Config> & { features?: Record<string, unknown> };
  try {
    if (navigator.onLine === false) throw new Error('offline');
    // a server that is down or hangs keeps the saved switches too, or every feature would look switched off
    const r = await fetch('/api/config', { headers: { accept: 'application/json' }, signal: AbortSignal.timeout(15_000) });
    if (!r.ok) throw new Error('config ' + r.status);
    j = await r.json();
    try { window.localStorage.setItem(CONFIG_KEY, JSON.stringify(j)); } catch { /* ignore */ }
  } catch {
    const c = cachedConfig();
    if (!c || typeof c !== 'object') { markReady(); return; }
    j = c as typeof j;
  }
  try {
    const features = { ...CONFIG.features };
    for (const k of Object.keys(features) as FeatureName[]) if (typeof j.features?.[k] === 'boolean') features[k] = j.features[k] as boolean;
    // CONFIG is mutated in place so plain helpers (reportHref) see the server's values too
    Object.assign(CONFIG, {
      reportUrl: str(j.reportUrl, '') || CONFIG.reportUrl,
      botUsername: str(j.botUsername, CONFIG.botUsername).replace(/^@/, ''),
      botNumber: str(j.botNumber, '').replace(/\D/g, ''),
      marketSeason: season(j.marketSeason),
      emailAuth: j.emailAuth === true,
      googleLogin: j.googleLogin === true,
      platonusConnect: j.platonusConnect === true,
      platonusLogin: j.platonusLogin === true,
      platonusUniversities: platonusUniversities(j.platonusUniversities),
      webPush: webPush(j.webPush),
      sampleShops: j.sampleShops === true,
      mapSatellite: mapSatellite(j.mapSatellite),
      features,
    });
    snapshot = { ...CONFIG, features: { ...features } };
    ready = true;
    listeners.forEach(l => l());
  } catch { /* unexpected shape: defaults */ }
  markReady();
}

const DEFAULT_SNAPSHOT: Config = { ...CONFIG, features: { ...CONFIG.features } };
export function useConfig(): Config {
  return useSyncExternalStore(subscribe, () => snapshot, () => DEFAULT_SNAPSHOT);
}
export function useConfigReady(): boolean {
  return useSyncExternalStore(subscribe, () => ready, () => false);
}
export const featureOn = (c: Config, f: FeatureName) => !!c.features[f];
/** the essential screens' read cache (lib/offline.ts) is on unless the server switched it off */
export const offlineReadsOn = () => snapshot.features.offline !== false;

/** Report link with the item prefilled where the target supports it. */
export function reportHref(itemId: string, kind: string, pageUrl: string, lang: Lang): string {
  const text = tr(lang, `Қате не алаяқтық: ${kind} ${itemId}\n${pageUrl}\n`, `Ошибка или мошенничество: ${kind} ${itemId}\n${pageUrl}\n`);
  try {
    const u = new URL(CONFIG.reportUrl);
    if (u.hostname === 't.me') u.searchParams.set('text', text);
    else u.searchParams.set('id', itemId);
    return u.toString();
  } catch {
    return CONFIG.reportUrl;
  }
}

/** «Серіктес болу»: the same contact as reportHref (a t.me link gets the text prefilled), for a café or print shop
    that wants to take orders through SIVA */
export function partnerHref(kind: 'cafe' | 'print', lang: Lang): string {
  const what = kind === 'cafe' ? tr(lang, 'кофехана', 'кофейня') : tr(lang, 'полиграфия', 'полиграфия');
  const text = tr(lang, `SIVA серіктесі болғым келеді (${what}).\nАтауы мен орны: `, `Хочу стать партнёром SIVA (${what}).\nНазвание и адрес: `);
  try {
    const u = new URL(CONFIG.reportUrl);
    if (u.hostname === 't.me') u.searchParams.set('text', text);
    return u.toString();
  } catch {
    return CONFIG.reportUrl;
  }
}
