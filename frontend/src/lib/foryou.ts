/* «Сізге сәйкес / Подходит вам»: a deterministic per-profile order of vacancies and opportunities (FEATURE_ALERTS).
   Runs on the device (the profile lives there). The same inputs always give the same order and the same one-line
   reason, the strongest signal: faculty, course, skills, city, likeness to saved items, a saved search, recency,
   a close deadline. Shown only when the profile is at least half filled (analysis P0: a match with nothing behind it
   breaks trust). Pure; tested in lib/foryou.test.ts. */
import { matchesSaved, type Matchable, type SavedSearch } from '@/lib/alerts';
import type { Pair, Profile } from '@/lib/types';

/** the profile completeness (lib/domain profileFill) from which the ranking is offered */
export const FOR_YOU_MIN_FILL = 50;
export const forYouAvailable = (fill: number) => fill >= FOR_YOU_MIN_FILL;

export type Signal = 'faculty' | 'search' | 'city' | 'skills' | 'course' | 'similar' | 'remote' | 'fresh' | 'deadline';

/** points per signal; the order of this list breaks ties between equal signals */
export const WEIGHTS: Record<Signal, number> = { faculty: 30, search: 20, city: 15, skills: 8, course: 10, similar: 10, remote: 6, fresh: 8, deadline: 6 };
const ORDER: Signal[] = ['faculty', 'search', 'city', 'skills', 'course', 'similar', 'remote', 'fresh', 'deadline'];

export const REASONS: Record<Signal, Pair> = {
  faculty: ['Факультетіңізге сай', 'Подходит вашему факультету'],
  search: ['Сақталған іздеуіңізге сай', 'Подходит под ваш сохранённый поиск'],
  city: ['Қалаңызда', 'В вашем городе'],
  skills: ['Дағдыларыңызға сай', 'Подходит вашим навыкам'],
  course: ['Курсыңызға сай', 'Подходит вашему курсу'],
  similar: ['Сақтағандарыңызға ұқсас', 'Похоже на сохранённое'],
  remote: ['Қашықтан, қай қалада болсаңыз да', 'Удалённо, из любого города'],
  fresh: ['Жаңа жарияланған', 'Опубликовано недавно'],
  deadline: ['Өтінім мерзімі жақын', 'Скоро срок подачи'],
};

export interface ForYouInput {
  profile: Pick<Profile, 'spec' | 'course' | 'skills' | 'city'>;
  /** ♥ saved opportunities and vacancies: id -> time */
  saved: Record<string, number>;
  /** saved items themselves (for «like what you saved»): their type and organisation */
  savedItems: Matchable[];
  searches: Pick<SavedSearch, 'query' | 'scope' | 'filters'>[];
  /** YYYY-MM-DD (Almaty) */
  today: string;
}

export interface ForYou { score: number; signals: Signal[]; reason: Pair | null }

const days = (from: string, to: string) => Math.round((Date.parse(to + 'T00:00:00Z') - Date.parse(from + 'T00:00:00Z')) / 86_400_000);
const ymd = (s: string | null | undefined) => (s && /^\d{4}-\d{2}-\d{2}/.test(s) ? s.slice(0, 10) : null);

/** the score of one item and the signals behind it, strongest first */
export function scoreItem(m: Matchable, x: ForYouInput): ForYou {
  const got: Partial<Record<Signal, number>> = {};
  const p = x.profile;
  const it = m.item;
  if (p.spec && it.spec.includes(p.spec)) got.faculty = WEIGHTS.faculty;
  if (m.kind === 'opportunities' && m.item.req?.course && p.course) {
    if (p.course >= m.item.req.course) got.course = WEIGHTS.course;
  }
  const skills = m.kind === 'jobs' ? m.item.skills : (m.item.req?.skills ?? []);
  const have = skills.filter(k => p.skills.includes(k)).length;
  if (have) got.skills = Math.min(3, have) * WEIGHTS.skills;
  if (p.city && it.city === p.city) got.city = WEIGHTS.city;
  else if (it.city === 'remote') got.remote = WEIGHTS.remote;
  const like = (s: Matchable) => s.item.id !== it.id && (
    (s.kind === 'opportunities' && m.kind === 'opportunities' && s.item.type === m.item.type) || (!!s.item.org.ru && s.item.org.ru === it.org.ru));
  if (!x.saved[it.id] && x.savedItems.some(like)) got.similar = WEIGHTS.similar;
  if (x.searches.some(s => matchesSaved(s, m, x.today))) got.search = WEIGHTS.search;
  const posted = ymd(it.posted_at);
  if (posted) {
    const age = days(posted, x.today);
    if (age >= 0 && age <= 7) got.fresh = WEIGHTS.fresh;
  }
  const dl = ymd(it.deadline);
  if (dl) {
    const left = days(x.today, dl);
    if (left >= 0 && left <= 14) got.deadline = WEIGHTS.deadline;
  }
  const signals = ORDER.filter(s => got[s] != null).sort((a, b) => (got[b]! - got[a]!) || ORDER.indexOf(a) - ORDER.indexOf(b));
  const score = signals.reduce((n, s) => n + got[s]!, 0);
  return { score, signals, reason: signals.length ? REASONS[signals[0]] : null };
}

/** the items, best first: score, then the closer deadline, then id — the same input gives the same order */
export function rankForYou<T extends Matchable>(items: T[], x: ForYouInput): (T & ForYou)[] {
  const far = '9999-12-31';
  return items.map(m => ({ ...m, ...scoreItem(m, x) }))
    .sort((a, b) => (b.score - a.score) || (ymd(a.item.deadline) || far).localeCompare(ymd(b.item.deadline) || far) || a.item.id.localeCompare(b.item.id));
}

/** «Көрілгенді жасыру»: drop items whose page the student has opened */
export const hideSeen = <T extends { id: string }>(list: T[], seen: Record<string, number> | undefined, on: boolean) =>
  on && seen ? list.filter(x => !seen[x.id]) : list;

/** keep the newest `max` seen marks (the store would otherwise grow forever) */
export function pruneSeen(seen: Record<string, number>, max = 500): Record<string, number> {
  const e = Object.entries(seen);
  if (e.length <= max) return seen;
  return Object.fromEntries(e.sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0])).slice(0, max));
}
