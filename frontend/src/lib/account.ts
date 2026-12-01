'use client';
/* Optional account (docs/ACCOUNTS.md): Telegram, or email + password (docs/api/email-auth.md). The device profile works without it; the account only exists for
   actions that need the shared database. Session: an HttpOnly cookie set by the API; inside a Telegram Mini App the
   cookie may be blocked, so the token returned by /api/auth/telegram/webapp is kept in memory only and sent as
   «Authorization: Bearer». */
import { useSyncExternalStore } from 'react';
import { isOnline } from '@/lib/pwa';
import { clearTickets } from '@/lib/tickets';
import { clearReadCache, dropCached, failKind, isTransient, READ_TIMEOUT_MS, readCacheable, readCached, savedAccount, writeCached, type FailKind, type KV } from '@/lib/offline';
import { reportFail, reportOk } from '@/lib/netstate';
import { offlineReadsOn } from '@/lib/config';
import { apiLang, tr } from '@/lib/i18n';
import type { Lang } from '@/lib/types';

export type Role = 'student' | 'ambassador' | 'admin' | 'university_staff' | 'employer';
export interface AccountUser {
  id: number;
  /** null for an email-only account */
  telegramId: number | null;
  /** null until email sign-in is set up */
  email: string | null;
  emailVerified: boolean;
  /** a Google account is linked («Sign in with Google», docs/GOOGLE_LOGIN.md); absent from old replies */
  googleLinked?: boolean;
  /** a Platonus account is linked (a sign-in method; may be the only one) */
  platonusLinked?: boolean;
  username: string | null;
  name: string | null;
  lang: Lang;
  university: string | null;
  faculty: string | null;
  /** programme code (data/katu.ts) and study group imported from Platonus */
  speciality?: string | null;
  studyGroup?: string | null;
  course: number | null;
  city: string | null;
  role: Role;
  consentAt: string | null;
  isAdult: boolean | null;
  createdAt: string;
  /** scoped admin rights (admin_grants: 'moderator'); null in sign-in replies */
  scopes?: string[] | null;
  /** an admin restricted the account: reads work, writes answer 403 account_restricted */
  blocked?: boolean;
  /** the student status was confirmed (spec 05); false for everyone until verification exists, absent from old replies.
      The digital student card shows «Расталмаған» unless it is true. */
  studentVerified?: boolean;
}
/** inboxUnread: unread in-site inbox items (GET /api/me, docs/api/inbox.md); 0 when signed out.
    console: the account has at least one /admin panel (a role, a scoped grant or a staff row) */
export interface AccountState {
  loaded: boolean; user: AccountUser | null; needsConsent: boolean; inboxUnread: number; console?: boolean;
  /** verified student status (FEATURE_VERIFY, lib/verify.ts); verifiedUntil = ISO time it runs out */
  studentVerified?: boolean; verifiedUntil?: string | null;
  /** the account comes from the copy saved on this device (the server could not be reached on start): when that
      copy was fetched (ms), 0 for a live answer. lib/offline.ts */
  savedAt?: number;
  /** a request answered 401 while signed in: the session ran out. The page stays; components/Pwa.tsx SessionBar asks
      to sign in again over it, so nothing typed is lost. Cleared by the next answer with an account. */
  sessionExpired?: boolean;
}

let token = '';
let state: AccountState = { loaded: false, user: null, needsConsent: false, inboxUnread: 0 };
const SERVER: AccountState = state;
const listeners = new Set<() => void>();
const subscribe = (l: () => void) => { listeners.add(l); return () => { listeners.delete(l); }; };
/** Identifies the owner of device work. Each sign-out, owner/consent change or explicit erase retires pending work. */
export interface DeviceSession { uid: number; ready: boolean; canSync: boolean; generation: number }
const initialSession: DeviceSession = { uid: 0, ready: false, canSync: false, generation: 0 };
let deviceSession = initialSession;
export const getDeviceSession = () => deviceSession;
export const useDeviceSession = () => useSyncExternalStore(subscribe, getDeviceSession, () => initialSession);
export const subscribeAccount = subscribe;
export function retireDeviceWork() {
  deviceSession = { ...deviceSession, generation: deviceSession.generation + 1 };
  listeners.forEach(l => l());
  if (!deviceSession.ready) void loadMe(true);
}

function set(next: Partial<AccountState>) {
  state = { ...state, ...next };
  const uid = state.user?.id ?? 0;
  const canSync = !!uid && !state.needsConsent;
  if (deviceSession.uid !== uid || deviceSession.ready !== state.loaded || deviceSession.canSync !== canSync) {
    deviceSession = { uid, ready: state.loaded, canSync, generation: deviceSession.generation + 1 };
  }
  listeners.forEach(l => l());
}
export const getAccount = () => state;
/** an admin, or a holder of the scoped right (admin_grants); the server re-checks every request */
export const canScope = (u: AccountUser | null | undefined, scope: string) => !!u && (u.role === 'admin' || !!u.scopes?.includes(scope));
/** the inbox endpoints answer the fresh unread count (GET /api/me/inbox, POST /api/me/inbox/read) */
export function setInboxUnread(n: number) {
  if (!state.user || !Number.isFinite(n) || n < 0 || n === state.inboxUnread) return;
  set({ inboxUnread: n });
}
export function useAccount(): AccountState {
  return useSyncExternalStore(subscribe, () => state, () => SERVER);
}

export class ApiError extends Error {
  /** seconds from the Retry-After header of a 429, 0 otherwise */
  retryAfter = 0;
  /** offline / network / timeout / server / session (401) / client (other 4xx): lib/offline.ts failKind */
  readonly kind: FailKind;
  /** `detail`: the whole `error` object, for the extra fields some endpoints add (admin content: `field`, `path`) */
  constructor(public status: number, public code: string, message: string, public detail: Record<string, unknown> = {}, public data?: unknown) {
    super(message);
    this.kind = failKind(status, code);
  }
}

/* One wording per kind of failure, so «no internet» is never said when the internet works (review F1). */
const MSG = {
  offline: ['Интернет жоқ — бұл әрекетке интернет керек.', 'Нет интернета — для этого нужно подключение.'],
  network: ['Серверге жету мүмкін болмады. Интернет бар болса — ақау бізде, сәлден соң қайталаңыз.', 'Не удалось связаться с сервером. Если интернет есть — проблема у нас, повторите чуть позже.'],
  timeout: ['Сервер тым ұзақ жауап беріп жатыр. Қайталап көріңіз.', 'Сервер отвечает слишком долго. Попробуйте ещё раз.'],
  server: ['Серверде уақытша ақау — интернетіңіз дұрыс. Сәлден соң қайталаңыз.', 'Временный сбой на сервере — с вашим интернетом всё в порядке. Повторите чуть позже.'],
  session: ['Кіру мерзімі бітті — қайта кіріңіз. Жазғаныңыз өшпейді.', 'Сессия истекла — войдите снова. Введённое не пропадёт.'],
} as const;
const msg = (k: keyof typeof MSG, lang?: Lang) => tr(lang ?? 'kk', MSG[k][0], MSG[k][1]);
/** the friendly text for a kind of failure (components/views/common.tsx ErrorState) */
export const failText = (k: FailKind, lang?: Lang) => (k === 'client' ? tr(lang ?? 'kk', 'Болмады. Кейінірек қайталаңыз.', 'Не получилось. Попробуйте позже.') : msg(k, lang));

/** the device knows it has no network: fail at once with a clear reason instead of a long timeout */
const offlineError = (lang?: Lang) => new ApiError(0, 'offline', msg('offline', lang));

const endedListeners = new Set<() => void>();
/** a write answered 401 while signed in (the session ran out): components/Shell.tsx opens «sign in again» over the page */
export function onSessionEnded(fn: () => void): () => void {
  endedListeners.add(fn);
  return () => { endedListeners.delete(fn); };
}

/** a read (not a write) found the session over and the page needs the sign-in layer now, e.g. the certificate form's search */
export function askSignIn() { if (state.user) endedListeners.forEach(l => l()); }

/** a fetch that never got an answer: the caller's abort, our read timeout, or no route to the server */
function noAnswer(e: unknown, lang?: Lang): ApiError {
  const name = e instanceof DOMException || e instanceof Error ? e.name : '';
  if (name === 'TimeoutError') return new ApiError(0, 'timeout', msg('timeout', lang));
  if (name === 'AbortError') return new ApiError(0, 'aborted', msg('network', lang));
  return new ApiError(0, 'network', isOnline() ? msg('network', lang) : msg('offline', lang));
}

/** a GET gives up after READ_TIMEOUT_MS (and still honours the caller's own signal) */
function readSignal(signal?: AbortSignal): AbortSignal | undefined {
  if (typeof AbortSignal === 'undefined' || typeof AbortSignal.timeout !== 'function') return signal;
  const t = AbortSignal.timeout(READ_TIMEOUT_MS);
  if (!signal) return t;
  return typeof AbortSignal.any === 'function' ? AbortSignal.any([signal, t]) : signal;
}

// A cookie session is shared by every tab. This marker only invalidates stale views; GET /api/me resolves identity.
export const COOKIE_OWNER = 'studenthub.cookieOwner';
const storage = (): KV | null => { try { return typeof window === 'undefined' ? null : window.localStorage; } catch { return null; } };

function cookieOwner(): string | null {
  try { return storage()?.getItem(COOKIE_OWNER) ?? null; } catch { return null; }
}
function publishCookieOwner(uid: number) {
  try { if (!token) storage()?.setItem(COOKIE_OWNER, String(uid)); } catch { /* storage unavailable */ }
}

/** Mini App sessions slide: a Bearer request may come back with a fresh token in X-Session-Token (docs/ACCOUNTS.md).
    It replaces the in-memory token (never stored); cookie sessions are renewed by the server itself. */
export const SESSION_TOKEN_HEADER = 'x-session-token';
/** the Mini App Bearer header (empty with a cookie session), for the few calls that use fetch directly (the AI chat) */
export const authHeaders = (): Record<string, string> => (token ? { authorization: `Bearer ${token}` } : {});
export { renew as renewSession };
function renew(r: Response) {
  const fresh = r.headers.get(SESSION_TOKEN_HEADER)?.trim();
  if (fresh && token) token = fresh;
}

/** fetch against our API with the session (cookie, or the in-memory Mini App token) and the UI language */
export async function api<T = unknown>(path: string, opts: { method?: string; body?: unknown; lang?: Lang; cache?: RequestCache; signal?: AbortSignal; headers?: Record<string, string> } = {}): Promise<T> {
  const started = deviceSession;
  // extra headers first: accept, content-type and the session token always win (exam simulator: X-Exam-Session)
  const headers: Record<string, string> = { ...opts.headers, accept: 'application/json' };
  if (opts.body !== undefined) headers['content-type'] = 'application/json';
  if (token) headers.authorization = `Bearer ${token}`;
  if (opts.lang) headers['accept-language'] = apiLang(opts.lang);
  const method = (opts.method || 'GET').toUpperCase();
  const read = method === 'GET';
  if (!isOnline()) throw offlineError(opts.lang);
  let r: Response;
  try {
    r = await fetch(path, { method, cache: opts.cache, signal: read ? readSignal(opts.signal) : opts.signal, headers, credentials: 'same-origin', body: opts.body === undefined ? undefined : JSON.stringify(opts.body) });
  } catch (e) {
    const err = noAnswer(e, opts.lang);
    if (read && err.code !== 'aborted') reportFail(err.kind);
    throw err;
  }
  if (started === deviceSession) renew(r);
  let j: unknown = null;
  try { j = await r.json(); } catch { /* empty body */ }
  if (!r.ok) {
    const e = (j as { error?: { code?: string; message?: string } & Record<string, unknown> } | null)?.error;
    const code = e?.code || 'http_' + r.status;
    const kind = failKind(r.status, code);
    let text = e?.message || tr(opts.lang ?? 'kk', 'Болмады. Кейінірек қайталаңыз.', 'Не получилось. Попробуйте позже.');
    // a crash, a proxy's 502 page or a timeout says what happened in words, not «error»; an endpoint's own 5xx reason stays
    if ((kind === 'server' || kind === 'timeout') && (!e?.message || code === 'internal' || code === 'unavailable' || code.startsWith('http_'))) text = msg(kind, opts.lang);
    if (started === deviceSession && kind === 'session' && state.user && !/^\/api\/(?:me|auth\/)/.test(path)) {
      text = msg('session', opts.lang);
      if (!state.sessionExpired) set({ sessionExpired: true });
      // the student just pressed «send»: ask to sign in again right away (a background read only shows the bar)
      if (!read) endedListeners.forEach(l => l());
    }
    if (kind === 'server' || kind === 'timeout') { if (read) reportFail(kind); } else reportOk();
    const err = new ApiError(r.status, code, text, e ?? {}, j);
    const ra = Number(r.headers.get('retry-after'));
    if (Number.isFinite(ra) && ra > 0) err.retryAfter = Math.ceil(ra);
    throw err;
  }
  reportOk();
  if (started === deviceSession && read && readCacheable(path) && offlineReadsOn()) {
    const uid = path === '/api/me' ? (j as MeResp | null)?.user?.id : state.user?.id;
    const ls = storage();
    // a session token never goes to storage (sign-in replies carry one; GET /api/me does not, but be sure)
    const keep = path === '/api/me' && j && typeof j === 'object' ? { ...(j as MeResp), token: undefined } : j;
    if (ls && uid) writeCached(ls, path, uid, keep, Date.now());
  }
  return j as T;
}

/** Reject retired work locally. The server also compares the expected account with the actual cookie or Bearer. */
export async function deviceApi<T>(session: DeviceSession, path: string, opts: Parameters<typeof api>[1] = {}): Promise<T> {
  const check = () => {
    if (!session.canSync || session !== deviceSession) throw new ApiError(412, 'account_changed', 'Account changed');
  };
  check();
  const data = await api<T>(path, { ...opts, headers: { ...opts.headers, 'X-Siva-Account': String(session.uid) } });
  check();
  return data;
}

/** A read of an essential screen (lib/offline.ts readCacheable): the live answer, or — when the device is offline or
    the server is down / slow — the copy this account saved last time, with its time («соңғы жаңарту 08:42»).
    Anything else (401, 403, 404, no saved copy) throws as api() does. */
export async function apiRead<T>(path: string, opts: { lang?: Lang; signal?: AbortSignal } = {}): Promise<{ data: T; savedAt: number }> {
  try {
    return { data: await api<T>(path, { ...opts, cache: 'no-store' }), savedAt: 0 };
  } catch (e) {
    const uid = state.user?.id;
    const ls = storage();
    if (e instanceof ApiError && isTransient(e.kind) && uid && ls && offlineReadsOn()) {
      const saved = readCached<T>(ls, path, uid, Date.now());
      if (saved) return { data: saved.data, savedAt: saved.at };
    }
    throw e;
  }
}

/** forget every saved answer (sign-out, account deletion, «delete all data», another account) */
export function dropSavedReads() {
  const ls = storage();
  if (ls) clearReadCache(ls);
}

/** multipart upload (market photos) with the same session and error handling as api() */
export async function apiUpload<T = unknown>(path: string, form: FormData, lang?: Lang): Promise<T> {
  const headers: Record<string, string> = { accept: 'application/json' };
  if (token) headers.authorization = `Bearer ${token}`;
  if (lang) headers['accept-language'] = apiLang(lang);
  if (!isOnline()) throw offlineError(lang);
  let r: Response;
  try {
    r = await fetch(path, { method: 'POST', headers, credentials: 'same-origin', body: form });
  } catch {
    throw new ApiError(0, 'network', tr(lang ?? 'kk', 'Серверге қосылу мүмкін болмады. Интернетті тексеріңіз.', 'Нет связи с сервером. Проверьте интернет.'));
  }
  renew(r);
  let j: unknown = null;
  try { j = await r.json(); } catch { /* empty body */ }
  if (!r.ok) {
    const e = (j as { error?: { code?: string; message?: string } & Record<string, unknown> } | null)?.error;
    throw new ApiError(r.status, e?.code || 'http_' + r.status, e?.message || (tr(lang ?? 'kk', 'Болмады. Кейінірек қайталаңыз.', 'Не получилось. Попробуйте позже.')), e ?? {}, j);
  }
  return j as T;
}

/** Authenticated binary reads (private quiz media also needs the Mini App Bearer token). */
export async function apiBlob(path: string, lang: Lang): Promise<Blob> {
  const headers: Record<string, string> = { 'accept-language': apiLang(lang) };
  if (token) headers.authorization = `Bearer ${token}`;
  let r: Response;
  try { r = await fetch(path, { headers, credentials: 'same-origin' }); }
  catch { throw new ApiError(0, 'network', tr(lang ?? 'kk', 'Серверге қосылу мүмкін болмады.', 'Нет связи с сервером.')); }
  if (!r.ok) throw new ApiError(r.status, 'http_' + r.status, tr(lang ?? 'kk', 'Медиа жүктелмеді.', 'Не удалось загрузить медиа.'));
  return r.blob();
}

/** a file the API serves only with the session (CSV export): fetched and saved through a blob link */
export async function apiDownload(path: string, filename: string, lang?: Lang): Promise<void> {
  const headers: Record<string, string> = {};
  if (token) headers.authorization = `Bearer ${token}`;
  if (lang) headers['accept-language'] = apiLang(lang);
  if (!isOnline()) throw offlineError(lang);
  const r = await fetch(path, { headers, credentials: 'same-origin' });
  renew(r);
  if (!r.ok) throw new ApiError(r.status, 'http_' + r.status, tr(lang ?? 'kk', 'Файлды жүктеу мүмкін болмады.', 'Не удалось скачать файл.'));
  const url = URL.createObjectURL(await r.blob());
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

type MeResp = { user: AccountUser | null; needsConsent: boolean; token?: string; inboxUnread?: number; console?: boolean; studentVerified?: boolean; verifiedUntil?: string | null };
/* sign-in and profile replies carry no inboxUnread: the last known count stays until the next GET /api/me */
/* replies other than GET /api/me carry no scopes / block: keep the last known ones for the same account */
const withRights = (u: AccountUser | null): AccountUser | null =>
  u && u.scopes == null && state.user?.id === u.id ? { ...u, scopes: state.user.scopes, blocked: state.user.blocked } : u;
const apply = (r: MeResp, live = true) => {
  if (live) publishCookieOwner(r.user?.id ?? 0);
  set({
    loaded: true, savedAt: 0, sessionExpired: false, user: withRights(r.user), needsConsent: !!r.user && r.needsConsent,
    inboxUnread: !r.user ? 0 : typeof r.inboxUnread === 'number' ? r.inboxUnread : state.user?.id === r.user.id ? state.inboxUnread : 0,
    console: !r.user ? false : typeof r.console === 'boolean' ? r.console : state.user?.id === r.user.id ? state.console : false,
    studentVerified: !r.user ? false : typeof r.studentVerified === 'boolean' ? r.studentVerified : state.user?.id === r.user.id ? state.studentVerified : false,
    verifiedUntil: !r.user ? null : r.studentVerified !== undefined ? r.verifiedUntil ?? null : state.user?.id === r.user.id ? state.verifiedUntil ?? null : null,
  });
};

/** GET /api/me once on start; failures mean «not signed in». A definite «nobody» from the server also drops the
    offline ticket copies (lib/tickets.ts); a network failure keeps them. */
let loading: Promise<void> | null = null;
export function loadMe(force = false): Promise<void> {
  if (loading && !force) return loading;
  const started = deviceSession;
  loading = api<MeResp>('/api/me').then(r => {
    if (started !== deviceSession) return;
    if (!r.user) forget();
    apply(r);
  }, e => {
    if (started !== deviceSession) return;
    // the server could not be reached (offline, down, slow): open with the account saved here, so the student's
    // groups, card and timetable stay on screen. A definite answer later (refreshMe) replaces it.
    const ls = storage();
    const saved = e instanceof ApiError && isTransient(e.kind) && ls && offlineReadsOn() ? savedAccount<MeResp>(ls, Date.now()) : null;
    const owner = token ? null : cookieOwner();
    if (saved?.data?.user && (owner === null || owner === String(saved.data.user.id))) {
      apply(saved.data, false);
      set({ savedAt: saved.at });
      return;
    }
    set({ loaded: true, user: null, needsConsent: false, inboxUnread: 0 });
  });
  return loading;
}

/** the server said «nobody is signed in»: the device copies of this account's data go */
function forget() {
  clearTickets();
  dropSavedReads();
}

/** quiet re-check of GET /api/me (focus, visibility, the inbox poll): only a real answer changes the state, so a
    network hiccup never looks like a sign-out */
let refreshing: Promise<void> | null = null;
export function refreshMe(): Promise<void> {
  if (refreshing) return refreshing;
  const started = deviceSession;
  refreshing = api<MeResp>('/api/me').then(r => {
    if (started !== deviceSession) return;
    if (!r.user) forget();
    apply(r);
  }, () => { /* keep the state */ })
    .finally(() => { refreshing = null; });
  return refreshing;
}

if (typeof window !== 'undefined') {
  window.addEventListener('storage', event => {
    if (event.key !== COOKIE_OWNER || token) return;
    const owner = cookieOwner();
    if (owner === null || (deviceSession.ready && owner === String(deviceSession.uid))) return;
    set({ loaded: false, user: null, needsConsent: false, inboxUnread: 0 });
    void loadMe(true);
  });
}

const refParam = () => {
  try { return window.localStorage.getItem('studenthub.ref') || ''; } catch { return ''; }
};

/** Mini App: the initData Telegram signed. The referral the device came with goes along (server may record it). */
export async function signInWebApp(initData: string, lang?: Lang): Promise<AccountState> {
  const r = await api<MeResp>('/api/auth/telegram/webapp', { method: 'POST', body: { initData, ref: refParam() }, lang });
  if (r.token) token = r.token;
  apply(r);
  return state;
}

/** Login Widget: the object Telegram passed to data-onauth. The server removes our extra `ref`
    field before checking Telegram's hash, so it can travel in the same body. */
export async function signInWidget(user: Record<string, unknown>, lang: Lang): Promise<AccountState> {
  const ref = refParam();
  const r = await api<MeResp>('/api/auth/telegram/widget', { method: 'POST', body: ref ? { ...user, ref } : user, lang });
  apply(r);
  return state;
}

/* ---------- WhatsApp (docs/WA_SIGNUP.md) ----------
   «WhatsApp арқылы кіру»: the number gets a 6-digit code from the bot; the answer to the request never says whether the
   number has an account. The one-time Platonus link (/wa-link) is consumed with a button, never by opening the page. */
/** ask the bot to send a sign-in code to the number; ttl = seconds the code works */
export async function waRequestCode(phone: string, lang: Lang): Promise<{ ttlSeconds: number }> {
  const r = await api<{ ttlSeconds?: number }>('/api/auth/whatsapp/request', { method: 'POST', body: { phone }, lang });
  return { ttlSeconds: typeof r?.ttlSeconds === 'number' ? r.ttlSeconds : 300 };
}

/** the code from WhatsApp: signs in (cookie) and returns the new account state */
export async function waVerifyCode(phone: string, code: string, lang: Lang): Promise<AccountState> {
  return session('/api/auth/whatsapp/verify', { phone, code }, lang, true);
}

/** what a one-time link opens, without spending it: the account's name, the last two digits of its number and its id */
export interface WaLinkInfo { name: string; tail: string; userId: number }
export async function waPeekLink(token: string, lang: Lang): Promise<WaLinkInfo> {
  const r = await api<Partial<WaLinkInfo>>('/api/auth/whatsapp/link/peek', { method: 'POST', body: { token }, lang });
  return { name: typeof r?.name === 'string' ? r.name : '', tail: typeof r?.tail === 'string' ? r.tail : '', userId: typeof r?.userId === 'number' ? r.userId : 0 };
}

/** the bot sends a 6-digit confirmation code to the account's own WhatsApp chat (nothing is spent) */
export async function waSendLinkCode(token: string, lang: Lang): Promise<void> {
  await api('/api/auth/whatsapp/link/code', { method: 'POST', body: { token }, lang });
}

/** spend the link with the code from WhatsApp: the session cookie is set, the answer names the page to open.
    replace: the browser is signed in as another account and the student confirmed switching */
export async function waConsumeLink(token: string, code: string, replace: boolean, lang: Lang): Promise<string> {
  const r = await api<{ redirect?: string }>('/api/auth/whatsapp/link', { method: 'POST', body: { token, code, replace }, lang });
  return typeof r?.redirect === 'string' ? r.redirect : '';
}

/* ---------- email + password (docs/api/email-auth.md) ----------
   Passwords, codes and the address live only in component state for the screen that needs them; nothing here is
   stored. Email sign-in answers with the cookie only (no bearer token). */
export type { Lang };
export interface Sent { ok: true; resendAfter: number }
export type CodePurpose = 'verify_email' | 'reset_password';

/** sign-in endpoints answer {user, needsConsent} and set the cookie; a stale Mini App token must not shadow it */
async function session(path: string, body: unknown, lang: Lang, dropToken = false): Promise<AccountState> {
  const r = await api<MeResp>(path, { method: 'POST', body, lang });
  if (dropToken) token = '';
  apply(r);
  return state;
}

export const emailRegister = (email: string, password: string, lang: Lang) => {
  const ref = refParam();
  return api<Sent>('/api/auth/email/register', { method: 'POST', body: ref ? { email, password, lang, ref } : { email, password, lang }, lang });
};
/** verify needs the password typed at registration (or at the login that found the address unconfirmed) */
export const emailVerify = (email: string, code: string, password: string, lang: Lang) =>
  session('/api/auth/email/verify', { email, code, password }, lang, true);
/** 403 email_not_verified means the password was right and a fresh code went out */
export const emailLogin = (email: string, password: string, lang: Lang) =>
  session('/api/auth/email/login', { email, password }, lang, true);
export const emailResend = (email: string, purpose: CodePurpose, lang: Lang) =>
  api<Sent>('/api/auth/email/resend', { method: 'POST', body: { email, purpose }, lang });
export const resetRequest = (email: string, lang: Lang) =>
  api<Sent>('/api/auth/email/reset/request', { method: 'POST', body: { email }, lang });
/** every other device is signed out; this one gets a new cookie */
export const resetConfirm = (email: string, code: string, newPassword: string, lang: Lang) =>
  session('/api/auth/email/reset/confirm', { email, code, newPassword }, lang, true);
export const changePassword = (currentPassword: string, newPassword: string, lang: Lang) =>
  session('/api/me/password', { currentPassword, newPassword }, lang, true);
/** add the first address (sets a password) or change it (confirms the current password); a code goes to the address */
export const linkEmail = (email: string, pw: { password: string } | { currentPassword: string }, lang: Lang) =>
  api<Sent>('/api/me/email', { method: 'POST', body: { email, ...pw }, lang });
/** replacing an earlier address signs out other devices (the old Mini App token dies too); adding the first does not */
export const confirmEmail = (code: string, lang: Lang) =>
  session('/api/me/email/confirm', { code }, lang, !!state.user?.email);

/* ---------- Google (docs/GOOGLE_LOGIN.md) ----------
   A full-page round trip through the server: GET /api/auth/google/start sends the browser to Google, the callback
   sets the session cookie and comes back to `next` with ?google=<status> (see GOOGLE_STATUS in views/account.tsx). */
/** where the «Google» button leads: back to this page afterwards; link = attach Google to the signed-in account */
export function googleStartUrl(lang: Lang, link = false): string {
  const q = new URLSearchParams();
  q.set('next', typeof window === 'undefined' ? '/' : window.location.pathname + window.location.search);
  q.set('lang', apiLang(lang));
  if (link) q.set('link', '1');
  else { const ref = refParam(); if (ref) q.set('ref', ref); }
  return `/api/auth/google/start?${q}`;
}
/** DELETE /api/me/google: end existing sessions on unlink, or 409 last_method when Google is the only way in. */
export async function unlinkGoogle(lang: Lang): Promise<boolean> {
  const started = deviceSession;
  const r = await api<MeResp & { signedOut?: boolean }>('/api/me/google', {
    method: 'DELETE', lang, headers: { 'X-Siva-Account': String(started.uid) },
  });
  const signedOut = r.signedOut === true;
  if (started === deviceSession) {
    if (signedOut) clearLocalSession();
    else apply({ ...r, needsConsent: state.needsConsent });
  }
  return signedOut;
}

/* ---------- Platonus (docs/PLATONUS.md): the stored session of the student's university account ---------- */
export type PlatonusStatus = {
  connected: boolean;
  status: 'none' | 'active' | 'expired';
  university?: string;
  /** masked login, like «b.***li»; the login and the password are never shown or kept */
  loginMask?: string;
  connectedAt: string | null;
  lastCheckedAt: string | null;
  /** why an expired link expired: the session ran out (SIVA could not sign in again now) or the password changed */
  reason?: 'session' | 'password_changed';
};
export const getPlatonusStatus = (lang: Lang, signal?: AbortSignal) => api<PlatonusStatus>('/api/me/platonus', { lang, signal });
/** POST /api/me/platonus: the password goes to the university's Platonus once and is not kept; only the session is.
    Answers the refreshed user, which carries the verified-student mark. */
export async function connectPlatonus(body: { university: string; login: string; password: string }, lang: Lang): Promise<'active' | 'skipped' | 'error'> {
  // import: ["session"] is the student's explicit choice to keep the session (without it the server stores nothing)
  const r = await api<MeResp & { platonusImport?: { status?: string } }>('/api/me/platonus', { method: 'POST', body: { ...body, import: ['session'] }, lang });
  apply({ ...r, needsConsent: state.needsConsent });
  const s = r.platonusImport?.status;
  return s === 'active' ? 'active' : s === 'skipped' ? 'skipped' : 'error';
}
/** POST /api/auth/platonus: the first successful sign-in is the registration. `keep` is the student's tick «connect my
    Platonus data»: it sends import ["session"], which the server honours only for an account that already gave consent
    (a new account answers needsConsent and `imported: 'skipped'`). The password is only in this call's body. */
export async function platonusSignIn(body: { university: string; login: string; password: string; keep: boolean }, lang: Lang): Promise<{ needsConsent: boolean; imported: 'none' | 'active' | 'skipped' | 'error' }> {
  const ref = refParam();
  const r = await api<MeResp & { platonusImport?: { status?: string } }>('/api/auth/platonus', {
    method: 'POST', lang,
    body: { university: body.university, login: body.login, password: body.password, lang: apiLang(lang), ...(ref ? { ref } : {}), ...(body.keep ? { import: ['session'] } : {}) },
  });
  token = ''; // a stale Mini App token must not shadow the new cookie session
  apply(r);
  const s = r.platonusImport?.status;
  return { needsConsent: state.needsConsent, imported: s === 'active' ? 'active' : s === 'skipped' ? 'skipped' : s ? 'error' : 'none' };
}
/** forgets the stored session; with another sign-in method the Platonus link goes too, so the user is reloaded */
export async function disconnectPlatonus(lang: Lang): Promise<PlatonusStatus> {
  const r = await api<PlatonusStatus>('/api/me/platonus', { method: 'DELETE', lang });
  // the saved grades belong to the link that is gone (lib/offline.ts)
  const ls = storage();
  if (ls) dropCached(ls, '/api/me/platonus/data');
  await loadMe(true);
  return r;
}

export async function signOut(all: boolean, lang: Lang): Promise<void> {
  await api('/api/auth/logout', { method: 'POST', body: { all }, lang });
  clearLocalSession();
}

function clearLocalSession() {
  token = '';
  forget();
  publishCookieOwner(0);
  set({ user: null, needsConsent: false, inboxUnread: 0 });
}

export async function giveConsent(isAdult: boolean | null, lang: Lang): Promise<void> {
  apply(await api<MeResp>('/api/me/consent', { method: 'POST', body: isAdult === null ? {} : { isAdult }, lang }));
}

/** Only these fields ever leave the device; GPA and phone never do (the server refuses them anyway). */
export interface SyncFields { name: string; lang: Lang; university: string; faculty: string; course: number; city: string }
export async function syncProfile(f: SyncFields, lang: Lang): Promise<void> {
  const body = { name: f.name, lang: apiLang(f.lang), university: f.university, faculty: f.faculty, course: f.course, city: f.city };
  apply(await api<MeResp>('/api/me', { method: 'PATCH', body, lang }));
}

/** GET /api/me/export saved as a JSON file */
export async function downloadExport(lang: Lang): Promise<void> {
  const data = await api('/api/me/export', { lang });
  const blob = new Blob([JSON.stringify(data, null, 2)], { type: 'application/json' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = 'siva-data.json';
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export async function deleteAccount(lang: Lang): Promise<void> {
  await api('/api/me', { method: 'DELETE', body: { confirm: 'DELETE' }, lang });
  token = '';
  forget();
  publishCookieOwner(0);
  set({ user: null, needsConsent: false, inboxUnread: 0 });
}
