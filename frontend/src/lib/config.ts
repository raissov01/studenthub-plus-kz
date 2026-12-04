/* Runtime switches. The client loads GET /api/config on start and retries after a failure. Screens read the
   last usable config through useConfig() and gates also check where it came from. */
import { useSyncExternalStore } from 'react';
import { tr } from '@/lib/i18n';
import { onRetry } from '@/lib/netstate';
import type { Lang } from '@/lib/types';

export interface Config {
  /** where «Қате не алаяқтық туралы хабарлау» leads; a t.me link gets the item prefilled as ?text= */
  reportUrl: string;
  /** Telegram bot username without @, empty until the bot is public */
  botUsername: string;
  /** the WhatsApp bot's public number, digits only («7701…»), '' while FEATURE_WHATSAPP is off or the number is not set */
  botNumber: string;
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
  /** «Студент ағыны» takes new posts, comments and reactions (SOCIAL_WRITE_ENABLED, default true); false = read-only:
      the composer and the comment boxes hide (docs/SOCIAL.md) */
  socialWrite: boolean;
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
    /** «Коворкинг»: seat booking with a QR sticker per seat (FEATURE_COWORKING, lib/coworking-api.ts) */
    coworking?: boolean;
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
    /** «Сіздің кезеңіңіз»: the current stage of «Студенттік жол» on the home screen (FEATURE_JOURNEY, on by default) */
    journey?: boolean;
    /** «Қателерді карточкаға»: a quiz result's wrong answers become one FSRS deck per quiz (FEATURE_MISTAKECARDS, off by default; docs/MISTAKECARDS.md) */
    mistakecards?: boolean;
    /** «Менің әлсіз жерлерім» in the quiz history: the student's own most-missed subjects and questions (FEATURE_WEAKSPOTS, off by default; docs/WEAKSPOTS.md) */
    weakspots?: boolean;
    /** «Студент ағыны» /feed (FEATURE_SOCIAL_FEED, off by default; docs/SOCIAL.md); the API may still answer 404 to an account outside the preview */
    social_feed?: boolean;
    /** «Сен үшін», the personalized tab of the social feed (FEATURE_SOCIAL_REC, docs/SOCIAL_REC.md) */
    social_rec?: boolean;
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
    /** sign-up in the WhatsApp chat, the one-time Platonus link and «WhatsApp арқылы кіру» (FEATURE_WA_SIGNUP; needs both switches above; docs/WA_SIGNUP.md) */
    wa_signup?: boolean;
    /** «Фокус»: a 25 / 50 minute or own work + rest timer tied to a subject, minutes kept on the device (FEATURE_FOCUS, off by default; docs/FOCUS.md) */
    focus?: boolean;
    /** «Оқу белсенділігі»: 12-week grid of days and the week line from the device's study log (FEATURE_STUDYLOG, off by default; docs/FOCUS.md) */
    studylog?: boolean;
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
  socialWrite: true,
  features: { events: false, ambassador: false, mentors: false, market: false, portfolio: false, b2b: false, quiz: false, points: false, cafe: false, print: false, surveys: false, feedback: false, wellbeing: false, lostfound: false, courseqa: false, roommates: false, clubs: false, coworking: false, feeds: false, streak: false, fairs: false, assignments: false, verify: false, groups: false, campus: false, studyai: false, alerts: false, docreq: false, quizhw: false, offline: true, deandash: false, feed: false, journey: true, reader: true, examsim: false, notebook: false, subject_reviews: false, katu_timetable: false, whatsapp: false, whatsapp_private: false, wa_signup: false, focus: false, studylog: false, mistakecards: false, weakspots: false, social_feed: false, social_rec: false },
};

export type FeatureName = keyof Config['features'];

/* ---------- runtime copy, filled from GET /api/config ---------- */
type ConfigState = {
  config: Config;
  source: 'unknown' | 'unavailable' | 'cache' | 'server';
  pending: boolean;
};
const DEFAULT_CONFIG: Config = { ...CONFIG, features: { ...CONFIG.features } };
const SERVER_STATE: ConfigState = { config: DEFAULT_CONFIG, source: 'unknown', pending: false };
let state = SERVER_STATE;
let inFlight: Promise<void> | undefined;
let unregisterRetry: (() => void) | undefined;
const listeners = new Set<() => void>();
const subscribe = (l: () => void) => { listeners.add(l); return () => { listeners.delete(l); }; };

function publish(next: ConfigState) {
  // Plain helpers like reportHref also read the live values.
  if (next.config !== state.config) Object.assign(CONFIG, next.config);
  state = next;
  listeners.forEach(l => l());
}

const str = (v: unknown, fb: string) => (typeof v === 'string' ? v : fb);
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

function parseConfig(value: unknown): Config | null {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return null;
  const j = value as Record<string, unknown>;
  if (!j.features || typeof j.features !== 'object' || Array.isArray(j.features)) return null;
  const switches = j.features as Record<string, unknown>;
  if (Object.values(switches).some(enabled => typeof enabled !== 'boolean')) return null;

  const features = { ...DEFAULT_CONFIG.features };
  for (const key of Object.keys(features) as FeatureName[]) {
    const enabled = switches[key];
    if (typeof enabled === 'boolean') features[key] = enabled;
  }
  return {
    reportUrl: str(j.reportUrl, '') || DEFAULT_CONFIG.reportUrl,
    botUsername: str(j.botUsername, DEFAULT_CONFIG.botUsername).replace(/^@/, ''),
    botNumber: str(j.botNumber, '').replace(/\D/g, '').slice(0, 15),
    marketSeason: season(j.marketSeason),
    emailAuth: j.emailAuth === true,
    googleLogin: j.googleLogin === true,
    platonusConnect: j.platonusConnect === true,
    platonusLogin: j.platonusLogin === true,
    platonusUniversities: platonusUniversities(j.platonusUniversities),
    webPush: webPush(j.webPush),
    sampleShops: j.sampleShops === true,
    mapSatellite: mapSatellite(j.mapSatellite),
    socialWrite: j.socialWrite !== false,
    features,
  };
}

/** the last /api/config answer, so a page opened without internet keeps the switches it had (e.g. events → tickets) */
const CONFIG_KEY = 'studenthub.config';
function cachedConfig(): Config | null {
  try { return parseConfig(JSON.parse(window.localStorage.getItem(CONFIG_KEY) || 'null')); } catch { return null; }
}

async function fetchConfig() {
  publish({ ...state, pending: true });
  try {
    if (navigator.onLine === false) throw new Error('offline');
    const r = await fetch('/api/config', {
      cache: 'no-store', headers: { accept: 'application/json' }, signal: AbortSignal.timeout(15_000),
    });
    if (!r.ok) throw new Error('config ' + r.status);
    const raw: unknown = await r.json();
    const config = parseConfig(raw);
    if (!config) throw new Error('invalid config');
    try { window.localStorage.setItem(CONFIG_KEY, JSON.stringify(raw)); } catch { /* storage is optional */ }
    window.removeEventListener('online', retryOnReconnect);
    unregisterRetry?.();
    unregisterRetry = undefined;
    publish({ config, source: 'server', pending: false });
  } catch {
    const cached = state.source === 'cache' ? state.config : cachedConfig();
    publish({ config: cached ?? DEFAULT_CONFIG, source: cached ? 'cache' : 'unavailable', pending: false });
  }
}

function retryOnReconnect() {
  // A request started before reconnection may still fail. Let it settle before trying again.
  void (inFlight ?? Promise.resolve()).then(loadConfig);
}

/** Coalesce simultaneous loads. After a healthy response the page has its runtime config. */
export function loadConfig(): Promise<void> {
  if (typeof window === 'undefined' || state.source === 'server') return Promise.resolve();
  if (inFlight) return inFlight;
  if (!unregisterRetry) {
    unregisterRetry = onRetry(loadConfig);
    window.addEventListener('online', retryOnReconnect);
  }
  inFlight = Promise.resolve().then(fetchConfig).finally(() => { inFlight = undefined; });
  return inFlight;
}

export function useConfig(): Config {
  return useSyncExternalStore(subscribe, () => state.config, () => DEFAULT_CONFIG);
}
export function useConfigState(): ConfigState {
  return useSyncExternalStore(subscribe, () => state, () => SERVER_STATE);
}
export const featureOn = (c: Config, f: FeatureName) => !!c.features[f];
/** the essential screens' read cache (lib/offline.ts) is on unless the server switched it off */
export const offlineReadsOn = () => state.config.features.offline !== false;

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
