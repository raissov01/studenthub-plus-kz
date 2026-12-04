/* View ids (the legacy router's vocabulary: 'job:j1', 'opps:intern', 'map:near', ...) <-> real URL paths.
   Shared by the server (catch-all route, metadata) and the client (navigation, header, legacy #/ links). */

import { resolveMovedView, viewOfSearchCat } from '@/lib/sections';

export const parseView = (v: string): [string, string] => {
  const i = v.indexOf(':');
  return i < 0 ? [v, ''] : [v.slice(0, i), v.slice(i + 1)];
};

/** screens that take no URL parameter */
export const PLAIN = [
  'quiz', 'search', 'notif', 'profile', 'services', 'materials', 'saved', 'mine', 'ai', 'chat', 'resume', 'interview',
  'exam', 'cards', 'study', 'match', 'edit', 'gpa', 'docs', 'admission', 'pay', 'portfolio', 'settings', 'map', 'bonus',
  'roadmap', 'useful', 'privacy', 'admin', 'market', 'mentors', 'ambassador', 'checkin', 'organize',
  'employer', 'university', 'announcements', 'suggest', 'suggestions', 'calendar', 'points',
  'subjects', 'notes', 'review', 'timetable', 'cafe', 'print', 'surveys', 'feedback', 'wellbeing',
  'voice', 'lostfound', 'qa', 'campus', 'roommates', 'clubs', 'club', 'coworking', 'grades', 'applications', 'group',
  'booth', 'v', 'certificates', 'alerts', 'tools', 'opportunities', 'learn', 'campus-life', 'foryou', 'journey', 'masters', 'grad-internships', 'all', 'sim', 'focus', 'feed',
] as const;
/** screens that need an id */
export const WITH_ID = ['quiz', 'sim', 'journey', 'prep', 'docguide', 'job', 'opp', 'event', 'plan', 'deck', 'read', 'doc', 'match', 'market', 'mentors', 'ambassador', 'admin', 'certificate', 'organize', 'employer', 'cafe', 'print', 'coworking'] as const;
/** fixed sub-screens served by the catch-all route (market/<id>, organize/<id>, certificate/<code> have their own dynamic routes) */
export const SUB_SCREENS = [
  'admin:health', 'admin:queue', 'admin:reports', 'admin:mentors', 'admin:ambassadors', 'admin:market',
  'ambassador:apply', 'ambassador:mentors', 'ambassador:rating', 'mentors:become', 'mentors:me',
  'admin:employers', 'admin:staff', 'admin:content', 'admin:points', 'admin:cafe', 'cafe:staff', 'cafe:orders', 'admin:clubs',
  'admin:print', 'print:staff', 'print:jobs',
  'admin:coworking', 'coworking:seat',
  'admin:feeds', 'admin:appeals',
  'admin:users', 'admin:audit', 'admin:roles', 'admin:exports', 'admin:voice', 'admin:moderation', 'admin:shop',
  'admin:verify', 'admin:docs', 'admin:university', 'admin:timetable',
] as const;
/** screens whose parameter is a sub-path ('employer:jobs/12/edit' <-> /employer/jobs/12/edit); served by app/employer/[...rest],
    app/admin/content/[...rest] ('admin:content/new?kind=jobs' <-> /admin/content/new?kind=jobs: a query string rides along)
    and the quiz routes */
export const MULTI_SEGMENT = ['employer', 'admin', 'quiz', 'sim'] as const;
/** the four tabs (lib/nav.ts TABS): no back button. Notifications open from the header bell, the profile from the header
    avatar, the category pages /opportunities and /campus-life from «Барлығы» (each with a back button). */
export const ROOTS = ['home', 'learn', 'ai', 'all'];
/** device-local study screens whose item id rides in the query ('notes:n1' <-> /notes?id=n1), so the one saved
    page (/notes, /subjects, /review) opens every note, subject and review session offline */
export const QUERY_ID = ['subjects', 'notes', 'review', 'surveys', 'lostfound', 'qa', 'campus', 'roommates', 'club', 'grades', 'group', 'alerts', 'focus', 'feed'] as const;

const FIXED: Record<string, string> = {
  home: '/',
  opps: '/jobs',
  'opps:jobs': '/jobs',
  'opps:intern': '/internships',
  'opps:grants': '/grants',
  'opps:events': '/events',
  'opps:courses': '/courses',
  bonus: '/discounts',
  notif: '/notifications',
  map: '/map',
  'map:campus': '/map',
  'map:near': '/map/near',
};
const SEGMENT: Record<string, string> = { opp: 'opportunity' };
const FIXED_BACK: Record<string, string> = Object.fromEntries(
  Object.entries(FIXED).filter(([v]) => v !== 'opps' && v !== 'map:campus').map(([v, p]) => [p, v]),
);
const SEGMENT_BACK: Record<string, string> = Object.fromEntries(Object.entries(SEGMENT).map(([v, s]) => [s, v]));

export function pathOf(v: string): string {
  v = resolveMovedView(v); // 'opps:intern?t=grants' -> 'opps:grants'
  if (v in FIXED) return FIXED[v];
  // a section with its sub-tab: 'opps:intern?t=mobility' -> /internships?t=mobility
  const q = v.indexOf('?');
  if (q > 0 && /^(opps|bonus)(:|\?)/.test(v)) return pathOf(v.slice(0, q)) + v.slice(q);
  const [n, prm] = parseView(v);
  // the old search categories now live in the sections ('search:grant' -> /grants)
  if (n === 'search') { const sv = viewOfSearchCat(prm); return sv ? pathOf(sv) : '/search'; }
  if (n === 'opps') return FIXED['opps:jobs'];
  // café: a menu is /cafe?id=<café>, an order /cafe/orders?id=<order> ('cafe:o12'): static pages, the id rides in the query
  if (n === 'cafe' && /^\d+$/.test(prm)) return '/cafe?id=' + prm;
  if (n === 'cafe' && /^o\d+$/.test(prm)) return '/cafe/orders?id=' + prm.slice(1);
  // coworking: a space is /coworking?id=<slug> ('coworking:<slug>'), a seat sticker's page /coworking/seat?t=<token> ('coworking:seat/<token>'):
  // static pages, the slug and the token ride in the query
  if (n === 'coworking' && prm && prm !== 'seat') {
    const seat = /^seat\/(.+)$/.exec(prm);
    return seat ? '/coworking/seat?t=' + encodeURIComponent(seat[1]) : '/coworking?id=' + encodeURIComponent(prm);
  }
  // print shop: a shop is /print?id=<shop>, a job /print/jobs?id=<job> ('print:j7')
  if (n === 'print' && /^\d+$/.test(prm)) return '/print?id=' + prm;
  if (n === 'print' && /^j\d+$/.test(prm)) return '/print/jobs?id=' + prm.slice(1);
  if ((QUERY_ID as readonly string[]).includes(n) && prm) return '/' + n + '?id=' + encodeURIComponent(prm);
  if ((MULTI_SEGMENT as readonly string[]).includes(n) && prm) {
    const q = prm.indexOf('?');
    const sub = q < 0 ? prm : prm.slice(0, q), query = q < 0 ? '' : prm.slice(q);
    return '/' + n + '/' + sub.split('/').map(encodeURIComponent).join('/') + query;
  }
  return '/' + (SEGMENT[n] || n) + (prm ? '/' + encodeURIComponent(prm) : '');
}

/** the first segments of the routes that have their own app/ folder or frame and are answered by their own page (some are
    not screens of viewOfPath: the landing, public portfolios, the exam runner, /wa-link ...) */
const OWN_ROUTES = ['welcome', 'p', 'wa-link', 'seo-verify', 'sim', 'quiz', 'admin', 'employer', 'market', 'certificate', 'organize', 'job', 'event',
  'opportunity', 'match', 'plan', 'deck', 'read', 'doc', 'journey', 'prep', 'docguide'];

/** false for a path no page answers (it ends in the 404 screen); the proxy gives those a real HTTP 404 and the frame titles them */
export function isKnownPath(pathname: string): boolean {
  if (viewOfPath(pathname) !== null) return true;
  const first = pathname.split('/').filter(Boolean)[0];
  return !!first && OWN_ROUTES.includes(first);
}

/** URL path -> view id, or null when the path is not a screen */
export function viewOfPath(pathname: string): string | null {
  const clean = pathname.replace(/\/+$/, '') || '/';
  if (clean in FIXED_BACK) return FIXED_BACK[clean];
  const parts = clean.split('/').filter(Boolean).map(s => {
    try { return decodeURIComponent(s); } catch { return s; }
  });
  if (parts.length === 0) return 'home';
  const name = SEGMENT_BACK[parts[0]] || parts[0];
  if (parts.length === 1) {
    if (name === 'notif' || name === 'bonus') return null; // only reachable under their own paths
    return (PLAIN as readonly string[]).includes(name) ? name : null;
  }
  if (parts.length === 2 && (WITH_ID as readonly string[]).includes(name) && parts[0] !== 'opp') return `${name}:${parts[1]}`;
  if (parts.length > 2 && (MULTI_SEGMENT as readonly string[]).includes(name)) return `${name}:${parts.slice(1).join('/')}`;
  return null;
}

/** Old single-file links: '#/job/j1', '#/opportunity/o2', '#/jobs', '#/opps/courses', '#/map/near', '#/search/all' */
export function viewOfLegacyHash(hash: string): string | null {
  // an in-page anchor of the current screen (the reader's #page=12), not an old #/screen link
  if (/^#[a-z]+=/i.test(hash || '')) return null;
  // a comment anchor of the post page (/feed?id=…#c-<uuid>, the reply notification's link)
  if (/^#c-[0-9a-f-]{36}$/i.test(hash || '')) return null;
  const path = (hash || '').replace(/^#\/?/, '').replace(/\?.*$/, '');
  if (!path) return null;
  const legacyFixed: Record<string, string> = { jobs: 'opps:jobs', internships: 'opps:intern', grants: 'opps:grants', events: 'opps:events', discounts: 'bonus' };
  if (path in legacyFixed) return legacyFixed[path];
  const i = path.indexOf('/');
  const n = i < 0 ? path : path.slice(0, i);
  let prm = i < 0 ? '' : path.slice(i + 1);
  try { prm = decodeURIComponent(prm); } catch { /* keep raw */ }
  const name = n === 'opportunity' ? 'opp' : n === 'notifications' ? 'notif' : n;
  const known = name === 'home' || name === 'opps' || (PLAIN as readonly string[]).includes(name) || (WITH_ID as readonly string[]).includes(name);
  if (!known) return 'home';
  return prm ? `${name}:${prm}` : name;
}

/** every parameterless screen, for generateStaticParams of the catch-all route */
export function staticSlugs(): string[][] {
  const views = ['home', 'opps:jobs', 'opps:intern', 'opps:grants', 'opps:events', 'opps:courses', 'map:near', ...PLAIN, ...SUB_SCREENS];
  const seen = new Set<string>();
  const out: string[][] = [];
  for (const v of views) {
    const p = pathOf(v);
    if (seen.has(p)) continue;
    seen.add(p);
    out.push(p.split('/').filter(Boolean));
  }
  return out;
}
