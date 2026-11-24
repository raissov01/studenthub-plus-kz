/* «Сен үшін / Для тебя»: one ranked feed on top of the Opportunities hub (FEATURE_FEED).
   It mixes open opportunities, vacancies and upcoming events (not courses, not discounts) into one list:
   academic items first (grants, mobility, research, olympiads), then what the profile and the deadlines say.
   Vacancies are capped at JOB_SHARE of the list so «Работа» never drowns the study items. Pure: no React;
   tested in lib/feed.test.ts. The per-item match score is lib/foryou.ts scoreItem (profile filled), else 0. */
import type { Matchable } from '@/lib/alerts';
import type { IconName } from '@/lib/icons';
import { hideSeen, scoreItem, WEIGHTS, type ForYouInput, type Signal } from '@/lib/foryou';
import { oppPlace } from '@/lib/sections';
import type { ContentEvent, Job, Opportunity, Pair } from '@/lib/types';

export type FeedGroup = 'academic' | 'intern' | 'events' | 'jobs';
export type FeedFilter = 'all' | FeedGroup;
export const FEED_GROUPS: FeedGroup[] = ['academic', 'intern', 'events', 'jobs'];
export const FEED_FILTERS: FeedFilter[] = ['all', ...FEED_GROUPS];
export const isFeedFilter = (v: string | null | undefined): v is FeedFilter => !!v && (FEED_FILTERS as string[]).includes(v);

/** chip and badge labels */
export const FEED_LABEL: Record<FeedFilter, Pair> = {
  all: ['Барлығы', 'Все'],
  academic: ['Академиялық', 'Учёба'],
  intern: ['Тағылымдама', 'Стажировки'],
  events: ['Іс-шаралар', 'Мероприятия'],
  jobs: ['Жұмыс', 'Работа'],
};

/** What an item is, finer than its group (an «academic» item can be a scholarship, a photo contest or an exchange) */
export type FeedKind = 'scholarship' | 'grant' | 'contest' | 'mobility' | 'internship' | 'practice' | 'research' | 'job' | 'event';
export const KIND_LABEL: Record<FeedKind, Pair> = {
  scholarship: ['Грант / стипендия', 'Грант / стипендия'],
  // a grant-type record with no subtype or category: could be a scholarship or a contest, so it stays neutral
  grant: ['Грант / байқау', 'Грант / конкурс'],
  contest: ['Байқау', 'Конкурс'],
  mobility: ['Ұтқырлық', 'Мобильность'],
  internship: ['Тағылымдама', 'Стажировка'],
  practice: ['Практика', 'Практика'],
  research: ['Зерттеу', 'Исследования'],
  job: ['Жұмыс', 'Работа'],
  event: ['Іс-шара', 'Мероприятие'],
};
export const KIND_ICON: Record<FeedKind, IconName> = {
  scholarship: 'award', grant: 'award', contest: 'trophy', mobility: 'globe', internship: 'building', practice: 'building', research: 'book', job: 'briefcase', event: 'ticket',
};
const SUBTYPE_KIND: Record<string, FeedKind> = {
  scholarship: 'scholarship', competition: 'contest', hackathon: 'contest', exchange: 'mobility', workandtravel: 'internship',
  camp: 'event', summit: 'event', research: 'research', practice: 'practice', conference: 'event',
};
/** Opportunity.feed.category (AI-structured items; FEED_CATS) */
const CATEGORY_KIND: Record<string, FeedKind> = {
  scholarship: 'scholarship', grant: 'scholarship', competition: 'contest', olympiad: 'contest', hackathon: 'contest', startup: 'contest',
  mobility: 'mobility', exchange: 'mobility', summer: 'mobility', internship: 'internship', research: 'research', job: 'job',
  camp: 'event', summit: 'event', conference: 'event', volunteer: 'event', practice: 'practice',
};
const TYPE_KIND: Record<string, FeedKind> = { grant: 'grant', mobility: 'mobility', intl: 'mobility', company: 'internship' };

/** The kind of a feed item: an opportunity by its subtype, else the category of a feed item, else its type;
    a vacancy is a job; an event is a contest (cat contest, hackathon) or an event. */
export function feedKind(x: Pick<FeedItem, 'kind' | 'opp' | 'event'>): FeedKind {
  if (x.kind === 'job') return 'job';
  if (x.kind === 'event') return x.event && (x.event.cat === 'contest' || x.event.cat === 'hackathon') ? 'contest' : 'event';
  const o = x.opp;
  return (o?.subtype && SUBTYPE_KIND[o.subtype]) || (o?.feed && CATEGORY_KIND[o.feed.category]) || (o && TYPE_KIND[o.type]) || 'internship';
}

/** added to an academic item: larger than any realistic gap between two non-academic items, so study leads */
export const ACADEMIC_BONUS = 60;
/** added when the deadline (an event: the start) is within URGENT_DAYS */
export const URGENCY_BONUS = 20;
export const URGENT_DAYS = 14;
/** vacancies are at most this share of the ordered list; never two in a window of four */
export const JOB_SHARE = 0.25;

export interface FeedItem {
  /** unique across kinds: 'opp:o1', 'job:j1', 'event:7' */
  key: string;
  kind: 'opp' | 'job' | 'event';
  id: string;
  /** the view that opens it (go()) */
  go: string;
  group: FeedGroup;
  /** days to the deadline (an event: to its start); Infinity when there is none */
  left: number;
  deadline: string | null;
  score: number;
  signals: Signal[];
  reason: Pair | null;
  opp?: Opportunity;
  job?: Job;
  event?: ContentEvent;
}

export interface FeedInput {
  opportunities: Opportunity[];
  jobs: Job[];
  events: ContentEvent[];
  /** YYYY-MM-DD on this device */
  today: string;
  /** the profile, saved items and searches (lib/alerts.tsx useForYou); null: the profile is not filled enough, the match is 0 */
  rank: ForYouInput | null;
  /** «Көрілгенді жасыру»: pages opened on this device (id -> time); applied before ranking and the job quota */
  seen?: Record<string, number>;
  hideSeen?: boolean;
}

const OPP_ACADEMIC_TYPES = ['grant', 'mobility', 'intl'];
const OPP_ACADEMIC_SUBTYPES = ['research', 'scholarship', 'exchange', 'competition'];

/** The group of an opportunity. A subtype that names a place outside study decides first (hackathon -> events;
    workandtravel, camp, summit -> intern); then olympiads/contests, research, scholarships, exchanges and the
    grant / mobility / intl types are academic; the rest (company internships) is intern. Uses lib/sections oppPlace. */
export function oppGroup(o: Pick<Opportunity, 'type' | 'subtype'>): FeedGroup {
  if (o.subtype === 'hackathon' || o.subtype === 'conference') return 'events';
  if (o.subtype === 'workandtravel' || o.subtype === 'camp' || o.subtype === 'summit') return 'intern';
  if (OPP_ACADEMIC_SUBTYPES.includes(o.subtype ?? '') || OPP_ACADEMIC_TYPES.includes(o.type)) return 'academic';
  return oppPlace(o).section === 'events' ? 'events' : 'intern';
}

const dayNo = (ymd: string) => Date.parse(ymd + 'T00:00:00Z') / 86_400_000;
const daysBetween = (from: string, to: string) => Math.round(dayNo(to) - dayNo(from));
const ymdOf = (s: string | null | undefined) => (s && /^\d{4}-\d{2}-\d{2}/.test(s) ? s.slice(0, 10) : null);
/** the device-local calendar day of an ISO timestamp */
function localDay(iso: string | null | undefined): string | null {
  if (!iso) return null;
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return ymdOf(iso);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
}

const order = (a: FeedItem, b: FeedItem) =>
  (b.score - a.score) || (a.left === b.left ? 0 : a.left < b.left ? -1 : 1) || a.key.localeCompare(b.key);

/** Jobs into the ordered rest: a job takes the slot i only when the jobs so far stay within JOB_SHARE of the first i + 1
    items (so the first job is the 4th item) and the previous job is at least 4 places back (never two in a window of four); jobs left once nothing else remains go last. */
function withJobQuota(sorted: FeedItem[]): FeedItem[] {
  const rest = sorted.filter(x => x.group !== 'jobs');
  const jobs = sorted.filter(x => x.group === 'jobs');
  const out: FeedItem[] = [];
  let r = 0, j = 0, last = -4;
  while (r < rest.length) {
    const jobOk = j < jobs.length && Math.floor((out.length + 1) * JOB_SHARE) > j && out.length - last >= 4;
    if (jobOk && order(jobs[j], rest[r]) < 0) { last = out.length; out.push(jobs[j++]); } else out.push(rest[r++]);
  }
  return out.concat(jobs.slice(j));
}

/** the feed, best first: open opportunities, vacancies and upcoming events with their group and score */
export function feedItems(x: FeedInput): FeedItem[] {
  const items: FeedItem[] = [];
  // scoreItem already adds WEIGHTS.deadline for a close deadline; the feed's own URGENCY_BONUS replaces it, so it counts once
  const base = (m: Matchable) => {
    if (!x.rank) return { score: 0, signals: [] as Signal[], reason: null };
    const b = scoreItem(m, x.rank);
    return { ...b, score: b.score - (b.signals.includes('deadline') ? WEIGHTS.deadline : 0) };
  };
  const urgent = (left: number) => (left >= 0 && left <= URGENT_DAYS ? URGENCY_BONUS : 0);

  for (const o of hideSeen(x.opportunities, x.seen, !!x.hideSeen)) {
    const deadline = ymdOf(o.deadline);
    const left = deadline ? daysBetween(x.today, deadline) : Infinity;
    if (left < 0) continue;
    const group = oppGroup(o);
    const b = base({ kind: 'opportunities', item: o });
    items.push({
      key: 'opp:' + o.id, kind: 'opp', id: o.id, go: 'opp:' + o.id, group, left, deadline, opp: o,
      score: b.score + (group === 'academic' ? ACADEMIC_BONUS : 0) + urgent(left), signals: b.signals, reason: b.reason,
    });
  }
  for (const j of hideSeen(x.jobs, x.seen, !!x.hideSeen)) {
    const deadline = ymdOf(j.deadline);
    const left = deadline ? daysBetween(x.today, deadline) : Infinity;
    if (left < 0) continue;
    const b = base({ kind: 'jobs', item: j });
    items.push({ key: 'job:' + j.id, kind: 'job', id: j.id, go: 'job:' + j.id, group: 'jobs', left, deadline, job: j, score: b.score + urgent(left), signals: b.signals, reason: b.reason });
  }
  for (const e of x.events) {
    const start = localDay(e.starts_at);
    const end = localDay(e.ends_at) ?? start;
    // upcoming: not over yet (an event that is running today still counts)
    if (!start || !end || daysBetween(x.today, end) < 0) continue;
    const left = Math.max(0, daysBetween(x.today, start));
    const id = String(e.id);
    items.push({ key: 'event:' + id, kind: 'event', id, go: 'event:' + id, group: 'events', left, deadline: start, event: e, score: urgent(left), signals: [], reason: null });
  }
  return withJobQuota(items.sort(order));
}

/** a chip's items; a single group keeps its own order, the job quota only matters in «all» */
export const filterFeed = (items: FeedItem[], f: FeedFilter): FeedItem[] => (f === 'all' ? items : items.filter(x => x.group === f));

/** how many items each chip would show */
export function feedCounts(items: FeedItem[]): Record<FeedFilter, number> {
  const n: Record<FeedFilter, number> = { all: items.length, academic: 0, intern: 0, events: 0, jobs: 0 };
  for (const x of items) n[x.group]++;
  return n;
}
