'use client';
/* Every call of «Студент ағыны» to /api/social (docs/api/social.md), typed, plus the on/off switch: `features.social_feed`
   of /api/config, then the API itself (404 for an account outside the preview list), so the entry points show only
   after GET /api/social/topics answered 200. */
import { useEffect, useSyncExternalStore } from 'react';
import { api, apiUpload, ApiError, authHeaders, useAccount, type Lang } from '@/lib/account';
import { useConfigState } from '@/lib/config';
import { track } from '@/features/analytics/track';
import {
  feedPath, isVariant, type ImpressionItem, type CommentCounts, type CreatedPost, type CommentMy, type CommentSort, type CommentsAnswer, type FeedPage, type FeedQuery, type NewPost,
  type PollAnswer, type PostAnswer, type PostCounts, type PostMy, type ReactAnswer, type ReactionVariant, type ReportReason, type SocialComment, type SocialTopic,
  type MuteTarget, type SocialMe, type SocialMute, type UploadedImage, type Vote,
} from '@/lib/social';

export type * from '@/lib/social';

/** the API said «no such thing»: the feature is off for this viewer (or the item is gone) */
export const isOff = (e: unknown) => e instanceof ApiError && e.status === 404;

type PostReact = ReactAnswer<PostCounts, PostMy>;
type CommentReact = ReactAnswer<CommentCounts, CommentMy>;
const post = <T>(path: string, body: unknown, lang: Lang) => api<T>(path, { method: 'POST', body, lang });
const enc = encodeURIComponent;

export const socialApi = {
  me: (lang: Lang) => api<SocialMe>('/api/social/me', { lang }),
  topics: (lang: Lang) => api<{ topics: SocialTopic[] }>('/api/social/topics', { lang }),
  follow: (slug: string, on: boolean, lang: Lang) => api<{ followed: boolean }>(`/api/social/topics/${enc(slug)}/follow`, { method: on ? 'POST' : 'DELETE', lang }),
  feed: (q: FeedQuery, lang: Lang, signal?: AbortSignal) => api<FeedPage>(feedPath(q), { lang, signal }),
  post: (id: string, lang: Lang) => api<PostAnswer>(`/api/social/posts/${enc(id)}`, { lang }),
  create: (body: NewPost, lang: Lang) => post<CreatedPost>('/api/social/posts', body, lang),
  remove: (id: string, lang: Lang) => api<void>(`/api/social/posts/${enc(id)}`, { method: 'DELETE', lang }),
  vote: (id: string, value: Vote, lang: Lang) => post<PostReact>(`/api/social/posts/${enc(id)}/vote`, { value }, lang),
  like: (id: string, liked: boolean, lang: Lang) => post<PostReact>(`/api/social/posts/${enc(id)}/like`, { liked }, lang),
  save: (id: string, saved: boolean, lang: Lang) => post<PostReact>(`/api/social/posts/${enc(id)}/save`, { saved }, lang),
  pollVote: (id: string, optionId: number, lang: Lang) => post<PollAnswer>(`/api/social/posts/${enc(id)}/poll`, { option_id: optionId }, lang),
  comments: (postId: string, sort: CommentSort, lang: Lang) => api<CommentsAnswer>(`/api/social/posts/${enc(postId)}/comments?sort=${sort}`, { lang }),
  comment: (postId: string, body: string, parentId: string | null, lang: Lang) =>
    post<{ comment: SocialComment }>(`/api/social/posts/${enc(postId)}/comments`, parentId ? { body, parent_id: parentId } : { body }, lang),
  removeComment: (id: string, lang: Lang) => api<void>(`/api/social/comments/${enc(id)}`, { method: 'DELETE', lang }),
  commentVote: (id: string, value: Vote, lang: Lang) => post<CommentReact>(`/api/social/comments/${enc(id)}/vote`, { value }, lang),
  commentLike: (id: string, liked: boolean, lang: Lang) => post<CommentReact>(`/api/social/comments/${enc(id)}/like`, { liked }, lang),
  report: (target: 'post' | 'comment', id: string, reason: ReportReason, note: string, lang: Lang) =>
    post<void>('/api/social/report', note ? { target, id, reason, note } : { target, id, reason }, lang),
  /** «Қайта қарауды сұрау»: one appeal of a removal or a hide by reports, with an optional note (≤ 500) */
  appeal: (target: 'post' | 'comment', id: string, note: string, lang: Lang) =>
    post<{ appeal: 'open' }>('/api/social/appeal', note ? { target, id, note } : { target, id }, lang),
  mutes: (lang: Lang) => api<{ mutes: SocialMute[] }>('/api/social/mutes', { lang }),
  mute: (target: MuteTarget, lang: Lang) => post<{ mute: SocialMute }>('/api/social/mutes', target, lang),
  unmute: (id: string, lang: Lang) => api<void>('/api/social/mutes', { method: 'DELETE', body: { id }, lang }),
  /** «Қызық емес» on a post of the personalized tab, and its undo */
  hide: (id: string, on: boolean, lang: Lang) => api<{ hidden: boolean }>(`/api/social/posts/${enc(id)}/hide`, { method: on ? 'POST' : 'DELETE', lang }),
  /** the «Жекелендірілген ұсыныстар» switch (404 while FEATURE_SOCIAL_REC is off) */
  settings: (lang: Lang) => api<{ personalize: boolean }>('/api/social/settings', { lang }),
  setSettings: (personalize: boolean, lang: Lang) => api<{ personalize: boolean }>('/api/social/settings', { method: 'PUT', body: { personalize }, lang }),
  upload: (file: Blob, name: string, lang: Lang) => {
    const fd = new FormData();
    fd.append('file', file, name);
    return apiUpload<UploadedImage>('/api/social/images', fd, lang);
  },
};

/* ---------- impressions («Сен үшін», docs/SOCIAL_REC.md) ---------- */

/** One batch to POST /api/social/impressions. Never through api(): a background log must not raise the «session
    ended» sheet or an error toast, and its failure loses nothing the student did. `leaving` = the page is going away:
    sendBeacon (a cookie session), else fetch with keepalive (the Mini App's token header). */
export function sendImpressions(sessionId: string, items: ImpressionItem[], leaving = false, surface?: 'post'): void {
  if (!items.length || typeof window === 'undefined') return;
  const body = JSON.stringify(surface ? { session_id: sessionId, surface, items } : { session_id: sessionId, items });
  const auth = authHeaders();
  // a beacon that throws (a policy, a body over the quota) or is refused falls through to the keepalive fetch
  try {
    if (leaving && !auth.authorization && typeof navigator !== 'undefined' && typeof navigator.sendBeacon === 'function'
      && navigator.sendBeacon('/api/social/impressions', new Blob([body], { type: 'application/json' }))) return;
  } catch { /* try the fetch */ }
  try {
    void fetch('/api/social/impressions', { method: 'POST', credentials: 'same-origin', keepalive: true, headers: { ...auth, 'content-type': 'application/json' }, body }).catch(() => { /* a lost batch */ });
  } catch { /* storage or network policy: nothing to do */ }
}

/** a session id for the impressions of a list the server did not rank (the common feed, a topic, the post page) */
export function viewSessionId(): string {
  const c = typeof crypto !== 'undefined' ? crypto : null;
  if (c && typeof c.randomUUID === 'function') return c.randomUUID();
  const b = new Uint8Array(16);
  if (c) c.getRandomValues(b); else for (let i = 0; i < 16; i++) b[i] = Math.floor(Math.random() * 256);
  b[6] = (b[6] & 0x0f) | 0x40; b[8] = (b[8] & 0x3f) | 0x80;
  const h = Array.from(b, x => x.toString(16).padStart(2, '0')).join('');
  return `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20)}`;
}

/* ---------- the reaction variant ---------- */

/* The feed, post and comments answers carry the viewer's A/B variant (docs/api/social.md, Deviation 16). The last one
   seen is kept for this tab, so a screen shows the reactions of the variant it already knows while its own answer
   loads; the answer then wins (the assignment may change once, after signing in). */
const VARIANT_KEY = 'studenthub.social.variant';
let variant: ReactionVariant | null = null;
const variantSubs = new Set<() => void>();
export function rememberVariant(v: unknown) {
  if (!isVariant(v) || v === variant) return;
  variant = v;
  try { sessionStorage.setItem(VARIANT_KEY, v); } catch { /* private mode */ }
  variantSubs.forEach(f => f());
}
function readVariant(): ReactionVariant | null {
  if (variant) return variant;
  try { const v = sessionStorage.getItem(VARIANT_KEY); if (isVariant(v)) variant = v; } catch { /* ignore */ }
  return variant;
}
/** the viewer's variant as last answered by the API (null until a social answer arrived in this tab) */
export function useVariant(): ReactionVariant | null {
  return useSyncExternalStore(f => { variantSubs.add(f); return () => { variantSubs.delete(f); }; }, readVariant, () => null);
}

/* ---------- analytics (docs/api/social.md Deviation 17: the server's whitelist, backend/internal/analytics) ---------- */

/** the properties each event may carry besides the variant; anything else would be dropped by the server */
export interface SocialEventProps {
  social_feed_view: { topic: string; sort: string };
  social_post_open: { id: string };
  social_react: { kind: string };
  social_comment: Record<string, never>;
  social_post_create: Record<string, never>;
  social_poll_vote: Record<string, never>;
  social_dwell: { ms: number };
}
export type SocialEvent = keyof SocialEventProps;
/** an event of the reaction experiment; without a known variant it is not sent (the summary counts per variant) */
export function trackSocial<K extends SocialEvent>(name: K, v: ReactionVariant | null, props: SocialEventProps[K]) {
  if (!isVariant(v)) return;
  track(name, { ...props, variant: v });
}

/* ---------- on/off ---------- */

/* Two switches: `features.social_feed` of /api/config (nothing is asked of /api/social while it is off), then the API
   itself, which answers 404 to an account outside the preview list (Deviation 1). The answer of GET
   /api/social/topics is kept in sessionStorage for a few minutes, so the menus know it without asking on every
   screen; only the screens that show the entry (Барлығы, Кампус, search, /feed) ask. */
export type SocialState = 'unknown' | 'on' | 'off' | 'error';
interface Probe { uid: number; state: SocialState; topics: SocialTopic[]; at: number }
const PROBE_KEY = 'studenthub.social.probe';
const PROBE_TTL = 10 * 60_000;
let probe: Probe | null = null;
let running: { uid: number; p: Promise<void> } | null = null;
const probeSubs = new Set<() => void>();
const emit = () => probeSubs.forEach(f => f());

function store(p: Probe | null) {
  probe = p;
  try {
    if (p && p.state !== 'error') sessionStorage.setItem(PROBE_KEY, JSON.stringify(p));
    else sessionStorage.removeItem(PROBE_KEY);
  } catch { /* private mode */ }
}
function cached(uid: number): Probe | null {
  if (probe?.uid === uid) return probe;
  try {
    const p = JSON.parse(sessionStorage.getItem(PROBE_KEY) || 'null') as Probe | null;
    if (p && p.uid === uid && (p.state === 'on' || p.state === 'off') && Date.now() - p.at < PROBE_TTL && Array.isArray(p.topics)) { probe = p; return p; }
  } catch { /* ignore */ }
  return null;
}

/** GET /api/social/topics for this account (0 = signed out): 200 = on, 404 = off, anything else = error (asked again
    on the next screen that needs it). The topics of the answer are kept for the feed screen. */
export function ensureProbe(uid: number, lang: Lang, force = false): Promise<void> {
  const c = cached(uid);
  if (!force && c && c.state !== 'error' && Date.now() - c.at < PROBE_TTL) return Promise.resolve();
  if (running?.uid === uid) return running.p;
  const p = socialApi.topics(lang).then(
    r => { store({ uid, state: 'on', topics: Array.isArray(r?.topics) ? r.topics : [], at: Date.now() }); },
    e => { store({ uid, state: isOff(e) ? 'off' : 'error', topics: [], at: Date.now() }); },
  ).finally(() => { if (running?.uid === uid) running = null; emit(); });
  running = { uid, p };
  return p;
}

/** the topics the probe (or a later reload) saw, for this account */
export function setProbeTopics(uid: number, topics: SocialTopic[]) {
  store({ uid, state: 'on', topics, at: Date.now() });
  emit();
}

const snap = () => probe;
/** whether «Студент ағыны» is open to this viewer: 'unknown' while the config, the account or the probe is loading.
    `ask` = this screen shows the entry and may ask the API; otherwise only a recent answer is used. */
export function useSocial(lang: Lang, ask = true): { state: SocialState; topics: SocialTopic[]; uid: number; retry: () => void } {
  const acc = useAccount();
  const cfg = useConfigState();
  const switchOn = cfg.config.features.social_feed !== false;
  // a config that has not loaded yet, or could not load, says nothing about the switch
  const cfgKnown = cfg.source !== 'unknown';
  const uid = acc.loaded ? acc.user?.id ?? 0 : -1;
  const p = useSyncExternalStore(f => { probeSubs.add(f); return () => { probeSubs.delete(f); }; }, snap, () => null);
  // without a config that says the switch is on, /api/social is not probed and no stored answer is trusted
  const cfgOn = cfgKnown && cfg.source !== 'unavailable' && switchOn;
  const mayAsk = ask && cfgOn && uid >= 0;
  useEffect(() => { if (mayAsk) void ensureProbe(uid, lang); }, [mayAsk, uid, lang]);
  const mine = uid >= 0 ? (p && p.uid === uid ? p : cached(uid)) : null;
  const retry = () => { if (mayAsk) void ensureProbe(uid, lang, true); };
  if (!cfgKnown) return { state: 'unknown', topics: [], uid, retry };
  if (!cfgOn) return { state: 'off', topics: [], uid, retry };
  return { state: mine?.state ?? 'unknown', topics: mine?.topics ?? [], uid, retry };
}

/** for the menus: true only after a 200 (`ask`: this screen lists the entry and may ask the API) */
export function useSocialOn(lang: Lang, ask = false): boolean {
  return useSocial(lang, ask).state === 'on';
}
