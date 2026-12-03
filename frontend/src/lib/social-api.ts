'use client';
/* Every call of «Студент ағыны» to /api/social (docs/api/social.md), typed, plus the on/off probe. The feature has no
   switch in /api/config: the API itself answers 404 when FEATURE_SOCIAL_FEED is off (or this account is not in the
   preview list), so the entry points show only after GET /api/social/topics answered 200. */
import { useEffect, useSyncExternalStore } from 'react';
import { api, apiUpload, ApiError, useAccount, type Lang } from '@/lib/account';
import { track } from '@/features/analytics/track';
import {
  feedPath, isVariant, type CommentCounts, type CommentMy, type CommentSort, type CommentsAnswer, type FeedPage, type FeedQuery, type NewPost,
  type PostAnswer, type PostCounts, type PostMy, type ReactAnswer, type ReactionVariant, type ReportReason, type SocialComment, type SocialTopic,
  type UploadedImage, type Vote,
} from '@/lib/social';

export type * from '@/lib/social';

/** the API said «no such thing»: the feature is off for this viewer (or the item is gone) */
export const isOff = (e: unknown) => e instanceof ApiError && e.status === 404;

type PostReact = ReactAnswer<PostCounts, PostMy>;
type CommentReact = ReactAnswer<CommentCounts, CommentMy>;
const post = <T>(path: string, body: unknown, lang: Lang) => api<T>(path, { method: 'POST', body, lang });
const enc = encodeURIComponent;

export const socialApi = {
  topics: (lang: Lang) => api<{ topics: SocialTopic[] }>('/api/social/topics', { lang }),
  follow: (slug: string, on: boolean, lang: Lang) => api<{ followed: boolean }>(`/api/social/topics/${enc(slug)}/follow`, { method: on ? 'POST' : 'DELETE', lang }),
  feed: (q: FeedQuery, lang: Lang, signal?: AbortSignal) => api<FeedPage>(feedPath(q), { lang, signal }),
  post: (id: string, lang: Lang) => api<PostAnswer>(`/api/social/posts/${enc(id)}`, { lang }),
  create: (body: NewPost, lang: Lang) => post<PostAnswer>('/api/social/posts', body, lang),
  remove: (id: string, lang: Lang) => api<void>(`/api/social/posts/${enc(id)}`, { method: 'DELETE', lang }),
  vote: (id: string, value: Vote, lang: Lang) => post<PostReact>(`/api/social/posts/${enc(id)}/vote`, { value }, lang),
  like: (id: string, liked: boolean, lang: Lang) => post<PostReact>(`/api/social/posts/${enc(id)}/like`, { liked }, lang),
  save: (id: string, saved: boolean, lang: Lang) => post<PostReact>(`/api/social/posts/${enc(id)}/save`, { saved }, lang),
  comments: (postId: string, sort: CommentSort, lang: Lang) => api<CommentsAnswer>(`/api/social/posts/${enc(postId)}/comments?sort=${sort}`, { lang }),
  comment: (postId: string, body: string, parentId: string | null, lang: Lang) =>
    post<{ comment: SocialComment }>(`/api/social/posts/${enc(postId)}/comments`, parentId ? { body, parent_id: parentId } : { body }, lang),
  removeComment: (id: string, lang: Lang) => api<void>(`/api/social/comments/${enc(id)}`, { method: 'DELETE', lang }),
  commentVote: (id: string, value: Vote, lang: Lang) => post<CommentReact>(`/api/social/comments/${enc(id)}/vote`, { value }, lang),
  commentLike: (id: string, liked: boolean, lang: Lang) => post<CommentReact>(`/api/social/comments/${enc(id)}/like`, { liked }, lang),
  report: (target: 'post' | 'comment', id: string, reason: ReportReason, note: string, lang: Lang) =>
    post<void>('/api/social/report', note ? { target, id, reason, note } : { target, id, reason }, lang),
  upload: (file: Blob, name: string, lang: Lang) => {
    const fd = new FormData();
    fd.append('file', file, name);
    return apiUpload<UploadedImage>('/api/social/images', fd, lang);
  },
};

/* ---------- the reaction variant ---------- */

/* The feed answer carries the viewer's A/B variant; the post and comments answers do not (yet). The last one seen is
   kept for this tab, so a post opened from the feed reacts in the same variant; a post opened from a shared link asks
   the feed for one post to learn it. */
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
let asking: Promise<void> | null = null;
/** the viewer's variant (null until known); asks the feed once when nothing was seen in this tab */
export function useVariant(lang: Lang): ReactionVariant | null {
  const v = useSyncExternalStore(f => { variantSubs.add(f); return () => { variantSubs.delete(f); }; }, readVariant, () => null);
  useEffect(() => {
    if (v || asking) return;
    asking = socialApi.feed({ topic: 'all', sort: 'new', period: 'all', limit: 1 }, lang).then(r => rememberVariant(r.reaction_variant), () => {}).finally(() => { asking = null; });
  }, [v, lang]);
  return v;
}

/* ---------- analytics (docs/api/social.md «Analytics events»; every event carries the variant) ---------- */

export type SocialEvent = 'social_feed_view' | 'social_post_open' | 'social_react' | 'social_comment' | 'social_post_create' | 'social_dwell';
export function trackSocial(name: SocialEvent, v: ReactionVariant | null, props: Record<string, string | number> = {}) {
  track(name, { ...props, variant: v ?? 'unknown' });
}

/* ---------- on/off probe ---------- */

export type SocialState = 'unknown' | 'on' | 'off' | 'error';
interface Probe { uid: number; state: SocialState; topics: SocialTopic[] }
let probe: Probe | null = null;
let running: { uid: number; p: Promise<void> } | null = null;
const probeSubs = new Set<() => void>();
const emit = () => probeSubs.forEach(f => f());

/** GET /api/social/topics for this account (0 = signed out): 200 = on, 404 = off, anything else = error (asked again
    on the next screen that needs it). The topics of the answer are kept for the feed screen. */
export function ensureProbe(uid: number, lang: Lang, force = false): Promise<void> {
  if (!force && probe?.uid === uid && probe.state !== 'error') return Promise.resolve();
  if (running?.uid === uid) return running.p;
  const p = socialApi.topics(lang).then(
    r => { probe = { uid, state: 'on', topics: Array.isArray(r?.topics) ? r.topics : [] }; },
    e => { probe = { uid, state: isOff(e) ? 'off' : 'error', topics: [] }; },
  ).finally(() => { if (running?.uid === uid) running = null; emit(); });
  running = { uid, p };
  return p;
}

/** the topics the probe (or a later reload) saw, for this account */
export function setProbeTopics(uid: number, topics: SocialTopic[]) {
  probe = { uid, state: 'on', topics };
  emit();
}

const snap = () => probe;
/** whether «Студент ағыны» is open to this viewer: 'unknown' while the account or the probe is loading */
export function useSocial(lang: Lang): { state: SocialState; topics: SocialTopic[]; uid: number; retry: () => void } {
  const acc = useAccount();
  const uid = acc.loaded ? acc.user?.id ?? 0 : -1;
  const p = useSyncExternalStore(f => { probeSubs.add(f); return () => { probeSubs.delete(f); }; }, snap, () => null);
  useEffect(() => { if (uid >= 0) void ensureProbe(uid, lang); }, [uid, lang]);
  const mine = p && p.uid === uid ? p : null;
  return { state: mine?.state ?? 'unknown', topics: mine?.topics ?? [], uid, retry: () => { if (uid >= 0) void ensureProbe(uid, lang, true); } };
}

/** for the menus: true only after a 200 */
export function useSocialOn(lang: Lang): boolean {
  return useSocial(lang).state === 'on';
}
