/* «Студент ағыны» (the Reddit + Threads style social feed, docs/api/social.md) on the client: the API shapes and the pure
   logic the screens use — the comment tree, the optimistic reaction reducer, the reaction model of each A/B variant
   («votes» ▲▼ like Reddit, «likes» ♥ like Threads), the feed query, link detection, relative time, the deadline badge
   and the composer's checks (the server decides; these only warn before sending). Pure: no React, no fetch. */

/* ---------- API shapes (docs/api/social.md) ---------- */

export type ReactionVariant = 'votes' | 'likes';
/** 'foryou' = «Сен үшін», the personalized tab (FEATURE_SOCIAL_REC): the server orders it, `sort` does not apply */
export type FeedTopic = 'all' | 'following' | 'foryou' | (string & {});
export type FeedSort = 'hot' | 'new' | 'top';
export type FeedPeriod = 'day' | 'week' | 'month' | 'all';
export type CommentSort = 'top' | 'new';
export type Vote = -1 | 0 | 1;
/** the nine report categories (docs/api/social.md, Deviation 30); bullying, personal_data and self_harm are urgent */
export type ReportReason = 'spam' | 'abuse' | 'bullying' | 'personal_data' | 'self_harm' | 'scam' | 'cheating' | 'wrong' | 'other';
export const REPORT_REASONS: ReportReason[] = ['spam', 'abuse', 'bullying', 'personal_data', 'self_harm', 'scam', 'cheating', 'wrong', 'other'];
/** the report sheet's label of each reason [kk, ru] (also the admins' appeals screen) */
export const REASON_TEXT: Record<ReportReason, [string, string]> = {
  spam: ['Спам не жарнама', 'Спам или реклама'],
  abuse: ['Қорлау, дөрекілік', 'Оскорбления, грубость'],
  bullying: ['Буллинг: біреуді әдейі қудалау', 'Травля: целенаправленные нападки на человека'],
  personal_data: ['Жеке дерек: телефон, ЖСН, мекенжай', 'Личные данные: телефон, ИИН, адрес'],
  self_harm: ['Өзіне зиян келтіру не дағдарыс белгісі', 'Признаки самоповреждения или кризиса'],
  scam: ['Алаяқтық не жалған мүмкіндік', 'Мошенничество или фейковая возможность'],
  cheating: ['Емтихан жауабы, академиялық алаяқтық', 'Ответы на экзамен, академическое мошенничество'],
  wrong: ['Қате не ескі ақпарат', 'Неверная или устаревшая информация'],
  other: ['Басқа себеп', 'Другая причина'],
};
/** one counted report of these hides a student's item at once, and it comes first in the moderators' queue */
export const isUrgentReason = (r: ReportReason) => r === 'bullying' || r === 'personal_data' || r === 'self_harm';
/** what the author of a held or removed item sees (Deviation 31): why, and the one appeal */
export interface SocialModeration {
  hold: 'filter' | 'reports' | 'trust' | null;
  reason: ReportReason | null;
  appeal: 'none' | 'open' | 'upheld' | 'reversed';
  can_appeal: boolean;
}
/** the helplines of the crisis card shown after a «self-harm» report (Kazakhstan) */
export const KZ_HELPLINES = ['150', '111', '112'] as const;

export interface SocialTopic { slug: string; title_kk: string; title_ru: string; icon: string; followed: boolean; post_count: number }
export interface SocialTopicRef { slug: string; title_kk: string; title_ru: string }
export interface SocialAuthor { type: 'channel' | 'user'; name: string; handle: string | null; avatar_url: string | null; verified: boolean }
export interface SocialImage { url: string; w: number; h: number }
export interface SocialLink { url: string; title: string; domain: string }
export interface PostCounts { up: number; down: number; likes: number; comments: number }
export interface PostMy { vote: Vote; liked: boolean; saved: boolean; is_author: boolean }
export type ItemStatus = 'published' | 'pending' | 'removed';
/** votes and total are null while the viewer may not see the results (not voted, not the author, still open) */
export interface PollOption { id: number; text: string; votes: number | null }
export interface SocialPoll { options: PollOption[]; total: number | null; closes_at: string; closed: boolean; my_choice: number | null }
export type PollDays = 1 | 3 | 7;
export interface SocialPost {
  id: string; kind: 'channel' | 'student'; author: SocialAuthor; topic: SocialTopicRef; title: string | null; body: string;
  images: SocialImage[]; link: SocialLink | null; source_url: string | null; deadline: string | null; created_at: string;
  counts: PostCounts; my: PostMy; status: ItemStatus;
  /** other channels that posted the same opportunity; their posts are merged into this one (Deviation 27) */
  also_in?: SocialAlsoIn[];
  /** null (or missing on an older server) when the post has no poll */
  poll?: SocialPoll | null;
  /** «Неге көрсетілді»: only on a post of the personalized tab, and only when there is a true reason */
  why?: PostWhy | null;
  /** only for the author of a held or removed post */
  moderation?: SocialModeration | null;
}
export interface SocialAlsoIn { name: string; handle: string | null; url: string | null }
/** one of the 11 explanation codes with its sentence (the part after «Неге көрсетілді:») */
export interface PostWhy { code: string; text_kk: string; text_ru: string }
export interface CommentCounts { up: number; down: number; likes: number }
export interface CommentMy { vote: Vote; liked: boolean; is_author: boolean }
export interface SocialComment {
  id: string; post_id: string; parent_id: string | null; depth: number; author: SocialAuthor; body: string; created_at: string;
  counts: CommentCounts; my: CommentMy; status: ItemStatus;
  /** the viewer muted this student: shown collapsed as «Жасырылған пайдаланушы» until opened (Deviation 26) */
  muted?: boolean;
  /** only for the author of a held or removed comment (a moderator's removal keeps the text for its author) */
  moderation?: SocialModeration | null;
}
/** GET /api/social/mutes: a channel or a student the viewer hid (students carry no handle) */
export interface SocialMute { id: string; type: 'channel' | 'user'; name: string; handle: string | null; avatar_url: string | null; created_at: string }
/** POST /api/social/mutes names the author by one of their items, never by an account id */
export type MuteTarget = { post_id: string } | { comment_id: string };
/** `personalized` and `session_id` come with topic=foryou: false = the plain hot feed (a visitor, or personalization
    switched off); the session id is what the impressions of this ranking are logged under */
export interface FeedPage { posts: SocialPost[]; next_cursor: string | null; reaction_variant: ReactionVariant; personalized?: boolean; session_id?: string }
/** GET /posts/{id} and the comments list carry the viewer's variant too (a deep link has no feed answer) */
export interface PostAnswer { post: SocialPost; reaction_variant: ReactionVariant }
export interface CommentsAnswer { comments: SocialComment[]; reaction_variant: ReactionVariant }
/** POST /posts answers 201 with the post only */
export interface CreatedPost { post: SocialPost }
export interface ReactAnswer<C, M> { counts: C; my: M }
export interface UploadedImage { id: string; url: string; w: number; h: number }
export interface NewPost { topic: string; title?: string; body: string; link_url?: string; image_ids?: string[]; poll?: { options: string[]; days: PollDays } }
/** POST /posts/{id}/poll answers the poll as the voter now sees it (with the results) */
export interface PollAnswer { poll: SocialPoll }

/** GET /api/social/me: the viewer's trust level (docs/SOCIAL.md), what it allows today and what the next level needs */
export interface SocialLimits { posts_per_day: number; comments_per_day: number; posts_left: number; comments_left: number; links: boolean; images: boolean }
export interface NextLevelHint { level: number; days_left: number; comments_left: number; activity_left: number; reactions_left: number; clean_days_left: number }
export interface SocialMe { trust_level: 0 | 1 | 2; limits: SocialLimits; next_level_hint: NextLevelHint | null; demoted_until: string | null; posts_held: boolean }

/** why links or images are locked (null = both are open): a moderator's removal within 7 days, or a new account;
    `links` / `images` = that one is locked (the server's limits are separate) */
export interface TrustLock { demoted: boolean; days: number; comments: number; links: boolean; images: boolean }
export function trustLock(me: SocialMe | null): TrustLock | null {
  if (!me || (me.limits.links && me.limits.images)) return null;
  const h = me.next_level_hint;
  return { demoted: !!me.demoted_until, days: h?.days_left ?? 0, comments: h?.comments_left ?? 0, links: !me.limits.links, images: !me.limits.images };
}

export const isVariant = (v: unknown): v is ReactionVariant => v === 'votes' || v === 'likes';

/* ---------- limits (the server's; docs/api/social.md) ---------- */

export const SOCIAL_LIMITS = {
  bodyMin: 10, body: 4000, title: 200, link: 500, images: 4, imageBytes: 5 * 1024 * 1024, comment: 2000, note: 500, depth: 3, deadlineDays: 30,
  pollMin: 2, pollMax: 4, pollOption: 80,
};
export const POLL_DAYS: PollDays[] = [1, 3, 7];
export const POLL_DEFAULT_DAYS: PollDays = 3;

/* ---------- feed query ---------- */

export interface FeedQuery { topic: FeedTopic; sort: FeedSort; period: FeedPeriod; cursor?: string | null; limit?: number }
/** /api/social/feed?… — the period only rides with «top» */
export function feedPath(q: FeedQuery): string {
  const p = new URLSearchParams();
  p.set('topic', q.topic || 'all');
  if (q.topic !== 'foryou') {
    p.set('sort', q.sort);
    if (q.sort === 'top') p.set('period', q.period);
  }
  if (q.cursor) p.set('cursor', q.cursor);
  p.set('limit', String(q.limit ?? 20));
  return '/api/social/feed?' + p.toString();
}

/** whether two posts surely have the same author: a channel by its name and handle; a student has no public id
    (Deviation 5), so only the post itself counts (the rest leave the list on the next load) */
export function sameAuthor(a: SocialPost, b: SocialPost): boolean {
  if (a.id === b.id) return true;
  return a.author.type === 'channel' && b.author.type === 'channel' && a.author.name === b.author.name && a.author.handle === b.author.handle;
}

/** the list without the posts of the author just muted (kept by the caller for «undo») */
export const withoutAuthor = (list: SocialPost[], of: SocialPost) => list.filter(p => !sameAuthor(p, of));

/** the other channels of a merged post with a usable link each, one per name */
export function alsoInLinks(p: SocialPost): { name: string; href: string | null }[] {
  const seen = new Set<string>();
  const out: { name: string; href: string | null }[] = [];
  for (const a of p.also_in ?? []) {
    const name = (a.name || a.handle || '').trim();
    if (!name || seen.has(name)) continue;
    seen.add(name);
    out.push({ name, href: safeHref(a.url) });
  }
  return out;
}

/** posts of the next page that are not on the list yet (a cursor page may overlap after new posts arrive) */
export function mergePage(list: SocialPost[], page: SocialPost[]): SocialPost[] {
  const seen = new Set(list.map(p => p.id));
  return [...list, ...page.filter(p => !seen.has(p.id))];
}

/* ---------- «Сен үшін»: the reason line and the impression log ---------- */

/** English of each explanation code (the server writes Kazakh and Russian; the card already names the topic) */
const WHY_EN: Record<string, string> = {
  follow_topic: 'you follow this topic',
  affinity_topic: 'you often engage with posts on this topic',
  affinity_author: 'you often engage with posts from this author',
  opp_faculty: 'an opportunity for your faculty',
  opp_deadline: 'the application deadline is close',
  cohort_fac: 'actively read in your faculty',
  cohort_course: 'popular among students of your year',
  uni_trend: 'popular among students of your university',
  popular: 'widely read',
  explore_new: 'a new post — be one of the first to see it',
  explore_topic: 'a topic new to you. Not for you? Mark it «Not interested»',
};
/** the sentence of a reason in the UI language ('' when there is none to show) */
export function whyText(why: PostWhy | null | undefined, lang: string): string {
  if (!why || typeof why.code !== 'string') return '';
  if (lang === 'kk') return why.text_kk || '';
  if (lang === 'en') return WHY_EN[why.code] || why.text_ru || '';
  return why.text_ru || '';
}

export interface ImpressionItem { post_id: string; dwell_ms: number; opened: boolean }
interface Seen { since: number | null; visible: boolean; unsent: number; total: number; sent: number; reported: boolean; opened: boolean; openedSent: boolean }

/** What the feed logs for the personalized tab (POST /api/social/impressions): a post counts once it was on screen for
    `minMs` in all (or was opened); every batch carries the time it stayed visible since the previous batch, at most
    `maxMs` per post over the session. Pure: the caller tells when a card enters or leaves the viewport, when the page
    is hidden, and asks for a batch on a timer and on pagehide. */
export class ImpressionTracker {
  private posts = new Map<string, Seen>();
  private paused = false;
  constructor(private opts: { now?: () => number; minMs?: number; maxMs?: number; batch?: number } = {}) {}
  private now() { return (this.opts.now ?? Date.now)(); }
  private get(id: string): Seen {
    let s = this.posts.get(id);
    if (!s) { s = { since: null, visible: false, unsent: 0, total: 0, sent: 0, reported: false, opened: false, openedSent: false }; this.posts.set(id, s); }
    return s;
  }
  private settle(s: Seen, t: number) {
    if (s.since === null) return;
    const d = Math.max(0, t - s.since);
    s.unsent += d; s.total += d;
    s.since = t;
  }
  /** the card is at least half visible */
  show(id: string) {
    const s = this.get(id);
    s.visible = true;
    if (s.since === null && !this.paused) s.since = this.now();
  }
  /** the card left the viewport (or was removed) */
  hide(id: string) {
    const s = this.posts.get(id);
    if (!s) return;
    this.settle(s, this.now());
    s.visible = false; s.since = null;
  }
  /** «толығырақ», the post page or its link was opened from the card */
  open(id: string) { this.get(id).opened = true; }
  /** the page went to the background: clocks stop, what was visible is remembered */
  pause() {
    if (this.paused) return;
    const t = this.now();
    for (const s of this.posts.values()) { this.settle(s, t); s.since = null; }
    this.paused = true;
  }
  resume() {
    if (!this.paused) return;
    this.paused = false;
    const t = this.now();
    for (const s of this.posts.values()) if (s.visible) s.since = t;
  }
  /** the next batch (at most `batch` posts; the rest wait for the following one). A post that has not been visible for
      `minMs` yet keeps its time until it has. */
  flush(): ImpressionItem[] {
    const t = this.now(), min = this.opts.minMs ?? 1000, max = this.opts.maxMs ?? 60_000, cap = this.opts.batch ?? 50;
    const out: ImpressionItem[] = [];
    for (const [id, s] of this.posts) {
      if (out.length >= cap) break;
      this.settle(s, t);
      const open = s.opened && !s.openedSent;
      if (s.total < min && !s.opened) continue;
      const dwell = Math.min(Math.round(s.unsent), Math.max(0, max - s.sent));
      // after the first report a post is sent again only with more time on screen or a new «opened»
      if (s.reported && dwell <= 0 && !open) { s.unsent = 0; continue; }
      out.push({ post_id: id, dwell_ms: dwell, opened: s.opened });
      s.reported = true; s.sent += dwell; s.unsent = 0;
      if (s.opened) s.openedSent = true;
    }
    return out;
  }
}

/* ---------- reactions ---------- */

/** what the reaction control of a variant shows: the score with the student's vote, or the hearts with «liked» */
export type ReactionView = { kind: 'votes'; score: number; vote: Vote } | { kind: 'likes'; likes: number; liked: boolean };
export function reactionView(variant: ReactionVariant, counts: { up: number; down: number; likes: number }, my: { vote: Vote; liked: boolean }): ReactionView {
  return variant === 'votes' ? { kind: 'votes', score: counts.up - counts.down, vote: my.vote } : { kind: 'likes', likes: counts.likes, liked: my.liked };
}

/** ▲ on an up-vote (or ▼ on a down-vote) takes the vote back; otherwise it becomes that vote */
export const nextVote = (current: Vote, pressed: 1 | -1): Vote => (current === pressed ? 0 : pressed);

export type ReactAction = { type: 'vote'; value: Vote } | { type: 'like'; liked: boolean } | { type: 'save'; saved: boolean };
interface Reactable { counts: { up: number; down: number; likes: number }; my: { vote: Vote; liked: boolean; saved?: boolean } }

/** the optimistic answer to a reaction: counts and «my» move at once; the server's answer replaces them, an error puts
    the previous state back. Pure, so a double tap or a late answer cannot push a count below zero. */
export function reactReducer<T extends Reactable>(s: T, a: ReactAction): T {
  const c = { ...s.counts }, my = { ...s.my };
  if (a.type === 'vote') {
    if (my.vote === a.value) return s;
    if (my.vote === 1) c.up = Math.max(0, c.up - 1);
    if (my.vote === -1) c.down = Math.max(0, c.down - 1);
    if (a.value === 1) c.up += 1;
    if (a.value === -1) c.down += 1;
    my.vote = a.value;
  } else if (a.type === 'like') {
    if (my.liked === a.liked) return s;
    c.likes = Math.max(0, c.likes + (a.liked ? 1 : -1));
    my.liked = a.liked;
  } else {
    if (my.saved === undefined || my.saved === a.saved) return s;
    my.saved = a.saved;
  }
  return { ...s, counts: c, my };
}

/** Serializes the requests of one reaction target (per kind: vote / like / save): while one is in flight only the latest
    intent is remembered and sent after it, so the server ends in the state of the last tap. `snap` is whatever the caller
    needs to put back (taken when the kind went from idle to busy); a failure drops the remembered intent. `last` tells
    whether the answer belongs to the newest tap, i.e. may be applied over the optimistic state. */
export function createReactQueue<A extends { type: string }, R, S>(
  send: (a: A) => Promise<R>,
  on: { done: (a: A, r: R, last: boolean) => void; fail: (a: A, e: unknown, snap: S) => void },
) {
  const st = new Map<string, { busy: boolean; next?: A; snap?: S }>();
  const run = async (a: A, s: { busy: boolean; next?: A; snap?: S }): Promise<void> => {
    for (let cur: A | undefined = a; cur; ) {
      let r: R;
      try { r = await send(cur); } catch (e) { s.next = undefined; s.busy = false; on.fail(cur, e, s.snap as S); return; }
      const n: A | undefined = s.next;
      s.next = undefined;
      on.done(cur, r, !n);
      cur = n;
    }
    s.busy = false;
  };
  return (a: A, snap: S): void => {
    let s = st.get(a.type);
    if (!s) { s = { busy: false }; st.set(a.type, s); }
    if (s.busy) { s.next = a; return; }
    s.busy = true;
    s.snap = snap;
    void run(a, s);
  };
}

/** the server's counts and «my» over an item (the reply of /vote, /like, /save) */
export function withReaction<T extends { counts: object; my: object }>(s: T, r: { counts: Partial<T['counts']>; my: Partial<T['my']> }): T {
  return { ...s, counts: { ...s.counts, ...r.counts }, my: { ...s.my, ...r.my } };
}

/* ---------- comment tree ---------- */

export interface CommentNode { c: SocialComment; depth: number; children: CommentNode[] }

/** The thread from the flat list (server order kept among siblings). Depth is counted on the client and capped at 3: a
    deeper reply hangs under its depth-3 ancestor, as the server attaches it. A reply whose parent is missing (or a loop)
    becomes a top-level comment, so nothing the server sent is lost. */
export function buildTree(list: SocialComment[], maxDepth = SOCIAL_LIMITS.depth): CommentNode[] {
  const byId = new Map(list.map(c => [c.id, c]));
  const nodes = new Map<string, CommentNode>();
  const roots: CommentNode[] = [];
  // the chain of ancestors that exist; a loop or a missing parent ends it
  const chain = (c: SocialComment): SocialComment[] => {
    const out: SocialComment[] = [];
    const seen = new Set([c.id]);
    let p = c.parent_id ? byId.get(c.parent_id) : undefined;
    while (p && !seen.has(p.id)) { out.unshift(p); seen.add(p.id); p = p.parent_id ? byId.get(p.parent_id) : undefined; }
    // a loop: the chain does not reach a root, so the comment is a root itself
    if (p) return [];
    return out;
  };
  for (const c of list) {
    const anc = chain(c);
    const depth = Math.min(anc.length, maxDepth);
    nodes.set(c.id, { c, depth, children: [] });
  }
  for (const c of list) {
    const node = nodes.get(c.id)!;
    const anc = chain(c);
    if (!anc.length) { roots.push(node); continue; }
    // the nearest ancestor that still has room for children
    const parent = anc[Math.min(anc.length, maxDepth) - 1];
    nodes.get(parent.id)!.children.push(node);
  }
  return roots;
}

/** every reply under a node (for «N жауап» on a collapsed thread) */
export const countReplies = (n: CommentNode): number => n.children.reduce((s, x) => s + 1 + countReplies(x), 0);

/** a comment the server soft-deleted («[deleted]» kept because it has replies) or removed */
/** a placeholder: deleted by its author or removed (except the author's own view of a moderator's removal, which keeps
    the text with the reason and the appeal) */
export const isDeletedComment = (c: SocialComment) => c.body === '[deleted]' || (c.status === 'removed' && !c.moderation);

/* ---------- text ---------- */

export type Segment = { t: 'text'; v: string } | { t: 'link'; v: string; href: string };
const LINK_RE = /\b(?:https?:\/\/|www\.|t\.me\/)[^\s<>"]+/gi;
const TRAIL = '.,!?;:\'"»)]';
const count = (s: string, ch: string) => s.split(ch).length - 1;
/** plain text with its links cut out (http(s)://, www., t.me/); trailing punctuation stays text, except a closing
    bracket whose opening one is inside the URL: (see https://x.kz/a_(b)) */
export function splitLinks(text: string): Segment[] {
  const out: Segment[] = [];
  let last = 0;
  for (const m of text.matchAll(LINK_RE)) {
    let raw = m[0];
    const start = m.index ?? 0;
    while (raw && TRAIL.includes(raw[raw.length - 1])) {
      const ch = raw[raw.length - 1];
      if (ch === ')' && count(raw, '(') >= count(raw, ')')) break;
      if (ch === ']' && count(raw, '[') >= count(raw, ']')) break;
      raw = raw.slice(0, -1);
    }
    if (!raw || /^(https?:\/\/|www\.|t\.me\/)$/i.test(raw)) continue;
    const href = safeHref(/^https?:\/\//i.test(raw) ? raw : 'https://' + raw);
    if (!href) continue;
    if (start > last) out.push({ t: 'text', v: text.slice(last, start) });
    out.push({ t: 'link', v: raw, href });
    last = start + raw.length;
  }
  if (last < text.length) out.push({ t: 'text', v: text.slice(last) });
  return out;
}

/** a link from the API or a post that may be opened: http(s) with a host, otherwise null (javascript:, data:, junk) */
export function safeHref(u: string | null | undefined): string | null {
  if (!u || !/^https?:\/\//i.test(u)) return null;
  try { const x = new URL(u); return (x.protocol === 'https:' || x.protocol === 'http:') && x.hostname ? u : null; } catch { return null; }
}

/** rel of every link a student or a channel wrote */
export const UGC_REL = 'noopener noreferrer nofollow ugc';

/** a long body is clamped on the card with «толығырақ» */
export const needsClamp = (body: string, chars = 280, lines = 6) => Array.from(body).length > chars || body.split('\n').length > lines;

/** «t.me/studygrants/7673» from the source link (attribution under a channel post) */
export const shortUrl = (u: string) => u.replace(/^https?:\/\//i, '').replace(/^www\./i, '').replace(/\/$/, '');

/** an image or avatar is shown only from our own origin (the page's CSP allows img-src 'self'); others are left out */
export function ownMedia(url: string | null | undefined, origin = ''): string | null {
  if (!url) return null;
  if (url.startsWith('/') && !/^\/[\/\\]/.test(url)) return url;
  if (origin && url.startsWith(origin + '/')) return url;
  return null;
}

/* ---------- time ---------- */

export type RelTime = { unit: 'now' } | { unit: 'min' | 'h' | 'd'; n: number } | { unit: 'date'; date: Date };
/** «қазір», «5 мин», «3 сағ», «2 күн», then the date (a week and older) */
export function relTime(iso: string, now = Date.now()): RelTime {
  const t = Date.parse(iso);
  if (!Number.isFinite(t)) return { unit: 'now' };
  const s = Math.max(0, Math.floor((now - t) / 1000));
  if (s < 60) return { unit: 'now' };
  if (s < 3600) return { unit: 'min', n: Math.floor(s / 60) };
  if (s < 86_400) return { unit: 'h', n: Math.floor(s / 3600) };
  if (s < 7 * 86_400) return { unit: 'd', n: Math.floor(s / 86_400) };
  return { unit: 'date', date: new Date(t) };
}

/** today in Asia/Almaty, YYYY-MM-DD */
export const almatyYmd = (now = Date.now()) => new Date(now + 5 * 3600_000).toISOString().slice(0, 10);

/** days to a deadline when it is within 30 days (0 = today); null when it passed, is further away or is not a date */
export function deadlineDays(ymd: string | null, today = almatyYmd()): number | null {
  if (!ymd || !/^\d{4}-\d{2}-\d{2}$/.test(ymd)) return null;
  const d = Math.round((Date.parse(ymd + 'T00:00:00Z') - Date.parse(today + 'T00:00:00Z')) / 86_400_000);
  return d >= 0 && d <= SOCIAL_LIMITS.deadlineDays ? d : null;
}

/* ---------- composer ---------- */

/** the poll fields are optional: a draft saved before polls existed has none (and a stored draft is not trusted) */
export interface PostDraft { topic: string; title: string; body: string; link: string; poll?: boolean; options?: string[]; days?: number }
export type DraftIssue = 'topic' | 'title' | 'body_short' | 'body_long' | 'link' | 'images' | 'uploading' | 'poll_few' | 'poll_long' | 'poll_dup';

function safeEncodedLength(v: string): number {
  try { return encodeURI(v).length; } catch { return Infinity; } // a lone surrogate cannot be encoded
}
const len = (s: string) => Array.from(s.trim()).length;
/** an optional link: http(s) with a host */
export function linkOk(s: string): boolean {
  const v = s.trim();
  if (!v) return true;
  // the server stores the percent-encoded form (Cyrillic ~3x) in a 500-char column, so the limit is on that
  if (!/^https?:\/\//i.test(v) || safeEncodedLength(v) > SOCIAL_LIMITS.link) return false;
  try { return !!new URL(v).hostname.includes('.'); } catch { return false; }
}

/** what keeps the draft from being sent ([] = ready) */
export function draftIssues(d: PostDraft, images = 0, uploading = 0): DraftIssue[] {
  const out: DraftIssue[] = [];
  if (!d.topic) out.push('topic');
  if (len(d.title) > SOCIAL_LIMITS.title) out.push('title');
  const n = len(d.body);
  if (n < SOCIAL_LIMITS.bodyMin) out.push('body_short');
  if (n > SOCIAL_LIMITS.body) out.push('body_long');
  if (!linkOk(d.link)) out.push('link');
  if (images > SOCIAL_LIMITS.images) out.push('images');
  if (uploading > 0) out.push('uploading');
  if (d.poll) {
    const opts = pollOptions(d);
    if (opts.length < SOCIAL_LIMITS.pollMin) out.push('poll_few');
    if (opts.some(o => Array.from(o).length > SOCIAL_LIMITS.pollOption)) out.push('poll_long');
    if (new Set(opts.map(o => o.toLowerCase())).size < opts.length) out.push('poll_dup');
  }
  return out;
}

/** the poll's filled options of a draft, one line each (empty inputs are left out, as the server folds line breaks) */
export function pollOptions(d: PostDraft): string[] {
  const raw = Array.isArray(d.options) ? d.options : [];
  return raw.filter((o): o is string => typeof o === 'string').map(o => o.replace(/\s+/g, ' ').trim()).filter(Boolean).slice(0, SOCIAL_LIMITS.pollMax);
}

/** the inputs the composer shows: at least two, at most four (a stored draft may hold anything) */
export function pollInputs(d: PostDraft): string[] {
  const raw = (Array.isArray(d.options) ? d.options : []).map(o => (typeof o === 'string' ? o : '')).slice(0, SOCIAL_LIMITS.pollMax);
  while (raw.length < SOCIAL_LIMITS.pollMin) raw.push('');
  return raw;
}

/** the duration of a draft's poll: 1, 3 or 7 days, 3 otherwise */
export const pollDays = (d: PostDraft): PollDays => (POLL_DAYS.includes(d.days as PollDays) ? (d.days as PollDays) : POLL_DEFAULT_DAYS);

/** the POST /api/social/posts body: optional fields only when filled */
export function draftBody(d: PostDraft, imageIds: string[]): NewPost {
  const b: NewPost = { topic: d.topic, body: d.body.trim() };
  if (d.title.trim()) b.title = d.title.trim();
  if (d.link.trim()) b.link_url = d.link.trim();
  if (imageIds.length) b.image_ids = imageIds.slice(0, SOCIAL_LIMITS.images);
  if (d.poll) b.poll = { options: pollOptions(d), days: pollDays(d) };
  return b;
}

/* ---------- polls ---------- */

export interface PollRow { id: number; text: string; votes: number; pct: number; mine: boolean; lead: boolean }
/** what a poll shows: the results (once the server sends the counts) or the choice; percents are whole numbers of
    the total (0 when nobody voted), the leading options are marked once there are votes */
export type PollView =
  | { kind: 'results'; rows: PollRow[]; total: number; closed: boolean }
  | { kind: 'choose'; options: PollOption[] };
export function pollView(p: SocialPoll): PollView {
  if (p.total === null || p.options.some(o => o.votes === null)) return { kind: 'choose', options: p.options };
  const total = Math.max(0, p.total);
  const top = Math.max(0, ...p.options.map(o => o.votes ?? 0));
  const rows = p.options.map(o => {
    const votes = Math.max(0, o.votes ?? 0);
    return { id: o.id, text: o.text, votes, pct: total ? Math.round((votes * 100) / total) : 0, mine: p.my_choice === o.id, lead: top > 0 && votes === top };
  });
  return { kind: 'results', rows, total, closed: p.closed };
}

/** the time a poll still runs: null once it closed (by the flag or the clock) */
export function pollLeft(p: SocialPoll, now = Date.now()): { unit: 'd' | 'h' | 'min'; n: number } | null {
  const t = Date.parse(p.closes_at);
  if (p.closed || !Number.isFinite(t) || t <= now) return null;
  const min = Math.ceil((t - now) / 60_000);
  if (min < 60) return { unit: 'min', n: min };
  if (min < 24 * 60) return { unit: 'h', n: Math.floor(min / 60) };
  return { unit: 'd', n: Math.floor(min / (24 * 60)) };
}

/** an image the upload endpoint takes: jpeg/png/webp up to 5 MB (larger ones are shrunk in the browser first) */
export const imageTypeOk = (type: string) => /^image\/(jpeg|png|webp)$/.test(type);

/* ---------- comment anchors ---------- */

/** the element id of a comment, the #c-<id> of the reply notification's link (/feed?id=<post>#c-<comment>) */
export const commentDomId = (id: string) => 'c-' + id;
/** the comment id a location hash points at, or null (anything but #c-<uuid>) */
export function anchoredComment(hash: string | null | undefined): string | null {
  const m = /^#c-([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})$/i.exec(hash ?? '');
  return m ? m[1].toLowerCase() : null;
}
