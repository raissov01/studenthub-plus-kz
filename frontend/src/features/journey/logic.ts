// «Студенттік жол»: the stages of study, the guides in each, their progress (the shared «Даму жоспары» state),
// the live feed items that match a guide, and the «Шетелде магистратура» helpers: GPA scales, the chance estimate,
// the deadline calendar and the upcoming deadlines. Pure: no React, no storage. Tested in logic.test.ts.

import { GRADES } from '@/lib/data/static';
import type { FeedItem } from '@/lib/feed';
import type { RoadmapState } from '../roadmap/logic';
import { GUIDE_CORE as GUIDES, type GuideCore as Guide } from './data/guide-core';
import type { FeedHook, Stage } from './data/guides';
import type { Scholarship } from './data/scholarships';
import type { University } from './data/universities';

export const STAGES: Stage[] = ['y1', 'y2', 'y3', 'y4', 'grad'];
export const GUIDE_BY_KEY: Record<string, Guide> = Object.fromEntries(GUIDES.map((g) => [g.key, g]));

/** the profile's course -> its stage: 1–3 -> y1–y3, 4 and above (5–6-year programmes) -> y4; not set -> null */
export function stageOfCourse(course: number | null | undefined): Stage | null {
  return course && course >= 1 ? STAGES[Math.min(Math.floor(course), 4) - 1] : null;
}

export const guidesOf = (stage: Stage, list: Guide[] = GUIDES) => list.filter((g) => g.stages.includes(stage));

export type GuideState = 'todo' | 'started' | 'done';
/** steps ticked for a guide (the plan's `done` list, indexes past the end ignored) */
export function guideProgress(r: RoadmapState, g: Guide): { done: number; total: number; state: GuideState } {
  const total = g.steps.length;
  const done = new Set((r.done[g.key] ?? []).filter((i) => i >= 0 && i < total)).size;
  return { done, total, state: total > 0 && done >= total ? 'done' : done > 0 ? 'started' : 'todo' };
}

/** guides of a stage finished / all */
export function stageProgress(r: RoadmapState, stage: Stage, list: Guide[] = GUIDES): { done: number; total: number } {
  const gs = guidesOf(stage, list);
  return { done: gs.filter((g) => guideProgress(r, g).state === 'done').length, total: gs.length };
}

/** the next guides to work on in a stage: not finished, the ones already started first, then in guide order */
export function nextGuides(r: RoadmapState, stage: Stage, n = 3, list: Guide[] = GUIDES): Guide[] {
  const open = guidesOf(stage, list).filter((g) => guideProgress(r, g).state !== 'done');
  return [...open.filter((g) => guideProgress(r, g).state === 'started'), ...open.filter((g) => guideProgress(r, g).state === 'todo')].slice(0, n);
}

/* ---------- live feed ---------- */

const low = (s: string | null | undefined) => (s ?? '').toLowerCase();

/** the content's own words -> the opportunity-feed category vocabulary the guides use (docs/feeds.md: internship,
    job, conference, competition, scholarship, …) */
const TAG_ALIAS: Record<string, string> = {
  intern: 'internship', company: 'internship', jobs: 'job', conf: 'conference', contest: 'competition', workandtravel: 'summer',
};

/** what a feed item can be matched by: its feed group, kind, type, subtype, feed category, event category (+ aliases) */
export function itemTags(x: FeedItem): string[] {
  const raw = [x.group, x.kind, x.opp?.type, x.opp?.subtype, x.opp?.feed?.category, x.job?.subtype, x.event?.cat].filter((t): t is string => !!t).map(low);
  return [...new Set([...raw, ...raw.map((t) => TAG_ALIAS[t]).filter((t): t is string => !!t)])];
}

/** the item's searchable text in both languages */
export function itemText(x: FeedItem): string {
  const o = x.opp, j = x.job, e = x.event;
  const parts = o ? [o.title.kk, o.title.ru, o.org.kk, o.org.ru, o.desc.kk, o.desc.ru]
    : j ? [j.title.kk, j.title.ru, j.org.kk, j.org.ru, j.desc.kk, j.desc.ru]
      : e ? [e.title_kk, e.title_ru, e.desc_kk, e.desc_ru] : [];
  return parts.map(low).join('\n');
}

/** How well an item matches a guide's hook: 0 = no match. Keywords narrow: when the hook has keywords, one of them
    must be in the item's text (a category hit then only ranks it higher); with categories only, a category hit is enough. */
export function hookScore(x: FeedItem, hook: FeedHook | undefined): number {
  if (!hook) return 0;
  const cats = (hook.categories ?? []).map(low).filter(Boolean);
  const kws = (hook.keywords ?? []).map(low).filter(Boolean);
  if (!cats.length && !kws.length) return 0;
  const tags = itemTags(x);
  const cat = cats.some((c) => tags.includes(c));
  if (kws.length) {
    const text = itemText(x);
    return kws.some((k) => text.includes(k)) ? (cat ? 2 : 1) : 0;
  }
  return cat ? 1 : 0;
}

/** «Қазір ашық»: feed items matching the hook, best match first, then in the feed's own order; at most `limit` */
export function feedMatches(items: FeedItem[], hook: FeedHook | undefined, limit = 5): FeedItem[] {
  return items.map((x, i) => ({ x, i, s: hookScore(x, hook) })).filter((m) => m.s > 0)
    .sort((a, b) => b.s - a.s || a.i - b.i).slice(0, limit).map((m) => m.x);
}

/** the nearest open deadline among the feed items matching any of these guides */
export function nearestDeadline(items: FeedItem[], guides: Guide[]): { item: FeedItem; guide: Guide } | null {
  let best: { item: FeedItem; guide: Guide } | null = null;
  for (const g of guides) {
    for (const x of items) {
      if (!Number.isFinite(x.left) || x.left < 0 || hookScore(x, g.feed) === 0) continue;
      if (!best || x.left < best.item.left) best = { item: x, guide: g };
    }
  }
  return best;
}

/* ---------- GPA scales ---------- */

export type GpaScale = '4' | '100';

/** a 100-point average -> the 4.0 scale by the national letter table (95–100 = 4.0, 90–94 = 3.67, …, <50 = 0) */
export function gpa4From100(p: number): number {
  for (const [, pts, range] of GRADES) {
    const lo = parseInt(range, 10);
    if (p >= lo) return pts;
  }
  return 0;
}

/** a typed GPA on either scale -> 4.0 scale, or null when it is not a valid number for that scale */
export function toGpa4(raw: string | number | null | undefined, scale: GpaScale): number | null {
  const v = typeof raw === 'number' ? raw : parseFloat(String(raw ?? '').replace(',', '.'));
  if (!Number.isFinite(v) || v < 0) return null;
  if (scale === '4') return v <= 4 ? v : null;
  return v <= 100 ? gpa4From100(v) : null;
}

/* ---------- chance estimate ---------- */

export type Applicant = {
  /** 4.0 scale */
  gpa: number | null;
  ielts: number | null;
  toefl: number | null;
  age: number | null;
  work: number | null;
  field: string | null;
};
export type Req = 'gpa' | 'lang' | 'age' | 'work' | 'field';
export type Gap = { k: 'gpa'; need: number } | { k: 'lang'; ielts?: number; toefl?: number } | { k: 'age'; max: number } | { k: 'work'; need: number } | { k: 'field' };
export type Verdict = { status: 'fit' | 'short' | 'unknown'; gaps: Gap[]; unknown: Req[] };

const ANY_FIELD = ['any', 'all', '*'];
/** «by the official priority list» (Болашақ): the field can't be checked here, it stays unknown */
const LIST_FIELD = ['priority'];

/** One requirement check per known requirement; a requirement the applicant left empty is «unknown».
    fit: every stated requirement is met; short: at least one is not; unknown: nothing failed but something was not given,
    or nothing can be checked at all. */
function verdict(checks: { k: Req; ok: boolean | null; gap: Gap }[]): Verdict {
  const gaps = checks.filter((c) => c.ok === false).map((c) => c.gap);
  const unknown = checks.filter((c) => c.ok === null).map((c) => c.k);
  // nothing checkable (only a free-text note): no promise either way
  return { status: gaps.length ? 'short' : unknown.length || !checks.length ? 'unknown' : 'fit', gaps, unknown };
}

/** language: IELTS or TOEFL, whichever the scholarship accepts and the applicant has */
function langCheck(need: { ielts?: number; toefl?: number }, a: Applicant): boolean | null {
  if (need.ielts == null && need.toefl == null) return true;
  const byI = need.ielts != null && a.ielts != null ? a.ielts >= need.ielts : null;
  const byT = need.toefl != null && a.toefl != null ? a.toefl >= need.toefl : null;
  if (byI || byT) return true;
  if (byI === false || byT === false) return false;
  return null;
}

/** a minimum GPA above 4 is read as a 100-point score */
const minGpa4 = (m: number) => (m > 4 ? gpa4From100(m) : m);

export function assessScholarship(s: Scholarship, a: Applicant): Verdict {
  const r = s.req, checks: { k: Req; ok: boolean | null; gap: Gap }[] = [];
  if (r.minGpa != null) checks.push({ k: 'gpa', ok: a.gpa == null ? null : a.gpa >= minGpa4(r.minGpa) - 1e-9, gap: { k: 'gpa', need: r.minGpa } });
  if (r.ielts != null || r.toefl != null) checks.push({ k: 'lang', ok: langCheck(r, a), gap: { k: 'lang', ielts: r.ielts, toefl: r.toefl } });
  if (r.maxAge != null) checks.push({ k: 'age', ok: a.age == null ? null : a.age <= r.maxAge, gap: { k: 'age', max: r.maxAge } });
  if (r.workYears != null && r.workYears > 0) checks.push({ k: 'work', ok: a.work == null ? null : a.work >= r.workYears, gap: { k: 'work', need: r.workYears } });
  const fields = (s.fields ?? []).map(low);
  if (fields.length && !fields.some((f) => ANY_FIELD.includes(f))) {
    const listed = fields.some((f) => LIST_FIELD.includes(f));
    checks.push({ k: 'field', ok: listed || !a.field ? null : fields.includes(low(a.field)), gap: { k: 'field' } });
  }
  return verdict(checks);
}

/** a university: only its language requirement is compared (the rest is too varied to check) */
export function assessUniversity(u: University, a: Applicant): Verdict {
  if (u.ielts == null && u.toefl == null) return { status: 'unknown', gaps: [], unknown: [] };
  return verdict([{ k: 'lang', ok: langCheck(u, a), gap: { k: 'lang', ielts: u.ielts, toefl: u.toefl } }]);
}

/* ---------- scholarships catalog ---------- */

export type ScholarshipFilter = { country: string; funding: '' | 'full' | 'partial'; field: string };
/** country is matched by its Russian name (the L objects carry no code) */
export function filterScholarships(list: Scholarship[], f: ScholarshipFilter): Scholarship[] {
  return list.filter((s) => s.level.includes('master')
    && (!f.country || s.country.ru === f.country)
    && (!f.funding || s.funding === f.funding)
    && (!f.field || !s.fields?.length || s.fields.some((x) => ANY_FIELD.includes(low(x)) || LIST_FIELD.includes(low(x)) || low(x) === low(f.field))));
}

/** distinct values for the filters */
export const scholarshipCountries = (list: Scholarship[]) => [...new Map(list.map((s) => [s.country.ru, s.country])).values()];
export const scholarshipFields = (list: Scholarship[]) => [...new Set(list.flatMap((s) => s.fields ?? []).filter((f) => !ANY_FIELD.includes(low(f)) && !LIST_FIELD.includes(low(f))))].sort();

/** `deadline.months` are the months applications are usually taken. A month is the last one of its window when the
    next month is not in the list (a window may wrap over New Year); all 12 months = no closing month. */
export const closingMonths = (months: number[]) => (months.length >= 12 ? [] : months.filter((m) => !months.includes(m % 12 + 1)));

/** the month (1–12) a window that is open in `from` closes in: `from` itself or the next closing month after it;
    null when applications are taken all year */
export function nextClosingMonth(months: number[], from: number): number | null {
  const closing = closingMonths(months);
  for (let k = 0; k < 12; k++) { const m = (from - 1 + k) % 12 + 1; if (closing.includes(m)) return m; }
  return null;
}

/** The yearly strip: for each month (1–12) the scholarships whose application window is open in it, split into
    those whose window closes that month (closing) and the rest (open). */
export function monthStrip(list: Scholarship[]): { month: number; closing: Scholarship[]; open: Scholarship[] }[] {
  return Array.from({ length: 12 }, (_, i) => {
    const m = i + 1;
    const inWindow = list.filter((s) => s.deadline.months.includes(m));
    return { month: m, closing: inWindow.filter((s) => closingMonths(s.deadline.months).includes(m)), open: inWindow.filter((s) => !closingMonths(s.deadline.months).includes(m)) };
  });
}

/* ---------- universities catalog ---------- */

export type UniSort = 'deadline' | 'acceptance';
export type UniFilter = { country: string; level: 'master' | 'bachelor'; fullGrant: boolean; maxTuition: number | null; sort: UniSort };

const pad = (n: number) => String(n).padStart(2, '0');
const ymd = (y: number, m: number, d: number) => `${y}-${pad(m)}-${pad(d)}`;

/** the next date (on or after today, YYYY-MM-DD) of a recurring «DD-MM» day, or null for a malformed one */
export function nextOccurrence(ddmm: string | undefined, today: string): string | null {
  const m = /^(\d{1,2})-(\d{1,2})$/.exec(ddmm ?? '');
  if (!m) return null;
  const d = +m[1], mo = +m[2];
  if (mo < 1 || mo > 12 || d < 1 || d > 31) return null;
  const y = +today.slice(0, 4);
  const lastDay = (yy: number) => new Date(Date.UTC(yy, mo, 0)).getUTCDate();
  const at = (yy: number) => ymd(yy, mo, Math.min(d, lastDay(yy)));
  return at(y) >= today ? at(y) : at(y + 1);
}

/** a university's nearest coming deadline (early or main) */
export function uniNextDeadline(u: University, today: string): { date: string; kind: 'early' | 'main' } | null {
  const c = (['early', 'main'] as const).map((kind) => ({ kind, date: nextOccurrence(u.deadlines?.[kind], today) }))
    .filter((x): x is { kind: 'early' | 'main'; date: string } => !!x.date).sort((a, b) => a.date.localeCompare(b.date));
  return c[0] ?? null;
}

export function filterUniversities(list: University[], f: UniFilter, today: string): University[] {
  const out = list.filter((u) => u.levels.includes(f.level)
    && (!f.country || u.country === f.country)
    && (!f.fullGrant || !!u.fullGrant)
    && (f.maxTuition == null || (u.tuitionUsd != null && u.tuitionUsd <= f.maxTuition)));
  const dl = (u: University) => uniNextDeadline(u, today)?.date ?? '9999';
  return out.sort(f.sort === 'acceptance'
    ? (a, b) => (b.acceptance ?? -1) - (a.acceptance ?? -1) || a.name.localeCompare(b.name)
    : (a, b) => dl(a).localeCompare(dl(b)) || a.name.localeCompare(b.name));
}

/* ---------- upcoming deadlines ---------- */

export type Upcoming = { date: string; days: number; approx: boolean } & ({ kind: 'scholarship'; s: Scholarship } | { kind: 'university'; u: University; which: 'early' | 'main' });

const dayNo = (s: string) => Date.parse(s + 'T00:00:00Z') / 86_400_000;

/** A scholarship's next deadline: its exact `next` date when that is still ahead, else the last day of the month its
    application window next closes in (approx: the data only knows months). */
export function scholarshipNextDeadline(s: Scholarship, today: string): { date: string; approx: boolean } | null {
  if (s.deadline.next && /^\d{4}-\d{2}-\d{2}$/.test(s.deadline.next) && s.deadline.next >= today) return { date: s.deadline.next, approx: false };
  const y = +today.slice(0, 4);
  const dates = closingMonths(s.deadline.months.filter((m) => m >= 1 && m <= 12)).map((m) => {
    const end = (yy: number) => ymd(yy, m, new Date(Date.UTC(yy, m, 0)).getUTCDate());
    return end(y) >= today ? end(y) : end(y + 1);
  }).sort();
  return dates.length ? { date: dates[0], approx: true } : null;
}

/** scholarships and universities with a deadline in the next `days` days, nearest first */
export function upcomingDeadlines(schs: Scholarship[], unis: University[], today: string, days = 60): Upcoming[] {
  const out: Upcoming[] = [];
  const left = (d: string) => Math.round(dayNo(d) - dayNo(today));
  for (const s of schs) {
    const n = scholarshipNextDeadline(s, today);
    if (n && left(n.date) <= days) out.push({ kind: 'scholarship', s, date: n.date, approx: n.approx, days: left(n.date) });
  }
  for (const u of unis) {
    for (const which of ['early', 'main'] as const) {
      const d = nextOccurrence(u.deadlines?.[which], today);
      if (d && left(d) <= days) out.push({ kind: 'university', u, which, date: d, approx: false, days: left(d) });
    }
  }
  return out.sort((a, b) => a.date.localeCompare(b.date) || (a.kind === 'scholarship' ? a.s.name : a.u.name).localeCompare(b.kind === 'scholarship' ? b.s.name : b.u.name));
}
