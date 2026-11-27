/* The big sections (Жұмыс, Тағылымдама, Гранттар мен стипендиялар, Іс-шаралар, Курстар, Жеңілдіктер) and their own sub-tabs.
   Each section lives at its own URL (/jobs, /internships, /grants, /events, /courses, /discounts); the sub-tab rides in the
   query string (/jobs?t=youth), so the prerendered pages stay static and a link or «back» lands on the same tab.
   Where an item goes is decided here from its data (Job.subtype, Opportunity.type + subtype, event cat), with a
   default when the optional field is absent (docs/CONTENT.md, «Бөлімдер мен ішкі қойындылар»). Pure: no React. */
import type { Job, Opportunity } from '@/lib/types';

export type SectionId = 'jobs' | 'intern' | 'grants' | 'events' | 'courses' | 'deals';
export type Pair = [string, string];

export interface SectionTab { id: string; label: Pair }
export interface Section { id: SectionId; view: string; label: Pair; tabs: SectionTab[] }

export const SECTIONS: Record<SectionId, Section> = {
  jobs: {
    id: 'jobs', view: 'opps:jobs', label: ['Жұмыс', 'Работа'],
    tabs: [
      { id: 'parttime', label: ['Қосымша жұмыс', 'Подработка'] },
      { id: 'youth', label: ['Жастар практикасы', 'Молодёжная практика'] },
      { id: 'fulltime', label: ['Тұрақты жұмыс', 'Постоянная работа'] },
    ],
  },
  intern: {
    id: 'intern', view: 'opps:intern', label: ['Тағылымдама', 'Стажировки'],
    tabs: [
      { id: 'company', label: ['Компаниядағы тағылымдама', 'Стажировки в компаниях'] },
      { id: 'practice', label: ['Практика', 'Практика'] },
      { id: 'research', label: ['Зерттеу', 'Исследования'] },
      { id: 'camps', label: ['Лагерь мен саммиттер', 'Лагеря и саммиты'] },
      { id: 'wat', label: ['Work & Travel', 'Work & Travel'] },
    ],
  },
  grants: {
    id: 'grants', view: 'opps:grants', label: ['Гранттар мен стипендиялар', 'Гранты и стипендии'],
    tabs: [
      { id: 'grants', label: ['Гранттар мен стипендиялар', 'Гранты и стипендии'] },
      { id: 'mobility', label: ['Академиялық ұтқырлық', 'Академическая мобильность'] },
      { id: 'exchange', label: ['Алмасу бағдарламалары', 'Программы обмена'] },
    ],
  },
  events: {
    id: 'events', view: 'opps:events', label: ['Іс-шаралар', 'Мероприятия'],
    tabs: [
      { id: 'all', label: ['Барлығы', 'Все'] },
      { id: 'contests', label: ['Байқаулар', 'Конкурсы'] },
      { id: 'hackathons', label: ['Хакатондар', 'Хакатоны'] },
      { id: 'clubs', label: ['Клубтар', 'Клубы'] },
      { id: 'conf', label: ['Конференциялар мен форумдар', 'Конференции и форумы'] },
    ],
  },
  courses: { id: 'courses', view: 'opps:courses', label: ['Курстар', 'Курсы'], tabs: [] },
  deals: {
    id: 'deals', view: 'bonus', label: ['Жеңілдіктер', 'Скидки'],
    tabs: [
      { id: 'deals', label: ['Жеңілдіктер', 'Скидки'] },
      { id: 'free', label: ['Тегін беремін', 'Отдам даром'] },
    ],
  },
};
export const SECTION_IDS = Object.keys(SECTIONS) as SectionId[];
export const isSectionId = (k: string | null | undefined): k is SectionId => !!k && k in SECTIONS;

/** the section a view id shows ('opps:intern' -> 'intern', 'bonus' -> 'deals'); a '?t=' suffix is ignored */
export function sectionOfView(name: string, prm: string): SectionId | undefined {
  if (name === 'bonus') return 'deals';
  if (name !== 'opps') return undefined;
  const p = prm.replace(/\?.*$/, '');
  return isSectionId(p) && p !== 'deals' ? p : 'jobs';
}

/** «Тағылымдама» and «Гранттар мен стипендиялар» used to be one page: /internships?t=grants|mobility|exchange.
    Those tabs now live in /grants; an old view id or link is resolved here ('opps:intern?t=mobility' -> 'opps:grants?t=mobility'). */
export const MOVED_TABS = ['grants', 'mobility', 'exchange'] as const;
export function resolveMovedView(v: string): string {
  const m = /^opps:intern\?t=([^&#]*)/.exec(v);
  if (!m || !(MOVED_TABS as readonly string[]).includes(m[1])) return v;
  return sectionView('grants', m[1]);
}

/** the view id of a section and sub-tab; the default (first) tab gets no query, so the plain old URL stays canonical */
export function sectionView(id: SectionId, tab?: string): string {
  const s = SECTIONS[id];
  return tab && s.tabs.length && tab !== s.tabs[0].id ? `${s.view}?t=${encodeURIComponent(tab)}` : s.view;
}

/** what the data and switches allow on this device */
export interface TabCtx { jobs: Pick<Job, 'subtype'>[]; clubs: boolean; market: boolean }

/** the sub-tabs shown: «Тұрақты жұмыс» only when such a job exists, «Клубтар» behind FEATURE_CLUBS,
    «Тегін беремін» behind FEATURE_MARKET */
export function visibleTabs(id: SectionId, c: TabCtx): SectionTab[] {
  return SECTIONS[id].tabs.filter(t => {
    if (id === 'jobs' && t.id === 'fulltime') return c.jobs.some(j => jobTab(j) === 'fulltime');
    if (id === 'events' && t.id === 'clubs') return c.clubs;
    if (id === 'deals' && t.id === 'free') return c.market;
    return true;
  });
}

/** the tab the URL asks for when it is shown, else the first one */
export function pickTab(tabs: SectionTab[], t: string | null | undefined): string {
  return tabs.find(x => x.id === t)?.id ?? tabs[0]?.id ?? '';
}

/* ---------- where an item goes ---------- */
export const JOB_SUBTYPES = ['parttime', 'youthpractice', 'fulltime'] as const;
export const OPP_SUBTYPES = ['exchange', 'workandtravel', 'scholarship', 'competition', 'hackathon', 'camp', 'summit', 'research', 'practice', 'conference'] as const;

/** Job.subtype: 'youthpractice' -> «Жастар практикасы», 'fulltime' -> «Тұрақты жұмыс», anything else (or none) -> «Қосымша жұмыс» */
export function jobTab(j: Pick<Job, 'subtype'>): 'parttime' | 'youth' | 'fulltime' {
  return j.subtype === 'youthpractice' ? 'youth' : j.subtype === 'fulltime' ? 'fulltime' : 'parttime';
}

/** Opportunity type + subtype -> section and sub-tab.
    subtype 'competition' -> Іс-шаралар / Байқаулар, 'hackathon' -> Іс-шаралар / Хакатондар (whatever the type);
    'workandtravel' -> Work & Travel; 'camp' / 'summit' -> Лагерь мен саммиттер; 'research' -> Зерттеу (academic tabs come first);
    'practice' -> Практика (its own list, not «Компаниядағы тағылымдама»); 'conference' -> Іс-шаралар / Конференциялар;
    type company -> Тағылымдама / Компаниядағы тағылымдама; in «Гранттар мен стипендиялар»: mobility -> Академиялық ұтқырлық,
    intl -> Алмасу бағдарламалары, grant (no subtype, or 'scholarship') -> Гранттар мен стипендиялар. */
export function oppPlace(o: Pick<Opportunity, 'type' | 'subtype'>): { section: 'intern' | 'grants' | 'events'; tab: string } {
  if (o.subtype === 'competition') return { section: 'events', tab: 'contests' };
  if (o.subtype === 'hackathon') return { section: 'events', tab: 'hackathons' };
  if (o.subtype === 'workandtravel') return { section: 'intern', tab: 'wat' };
  if (o.subtype === 'camp' || o.subtype === 'summit') return { section: 'intern', tab: 'camps' };
  if (o.subtype === 'research') return { section: 'intern', tab: 'research' };
  if (o.subtype === 'practice') return { section: 'intern', tab: 'practice' };
  if (o.subtype === 'conference') return { section: 'events', tab: 'conf' };
  switch (o.type) {
    case 'mobility': return { section: 'grants', tab: 'mobility' };
    case 'intl': return { section: 'grants', tab: 'exchange' };
    case 'grant': return { section: 'grants', tab: 'grants' };
    default: return { section: 'intern', tab: 'company' };
  }
}

/** event cat -> the sub-tabs of «Іс-шаралар» it shows under (besides «Барлығы») */
export const EVENT_TAB_CATS: Record<string, string[]> = {
  contests: ['contest'],
  hackathons: ['hackathon'],
  conf: ['conf', 'career'],
};
export const eventInTab = (cat: string, tab: string) => tab === 'all' || (EVENT_TAB_CATS[tab] ?? []).includes(cat);

/** old /search?k=<category> links -> the section view that now holds them (null: stay on «Іздеу») */
export function viewOfSearchCat(k: string | null | undefined): string | null {
  switch (k) {
    case 'jobs': return sectionView('jobs');
    case 'intern': return sectionView('intern');
    case 'mobility': return sectionView('grants', 'mobility');
    case 'grant': return sectionView('grants');
    case 'events': return sectionView('events');
    case 'courses': return sectionView('courses');
    case 'deals': return sectionView('deals');
    case 'market': return sectionView('deals', 'free');
    default: return null;
  }
}

/* ---------- counts: a section or sub-tab with nothing in it is not offered ---------- */
/** the feed a count is taken from (lib/types Content, plus the switches) */
export interface SectionData extends TabCtx {
  opportunities: Pick<Opportunity, 'type' | 'subtype'>[];
  events: { cat: string }[];
  discounts: unknown[];
  /** the feed has not arrived yet: nothing is hidden, nothing is counted */
  loading?: boolean;
}

/** how many items a sub-tab holds; null = not countable (clubs, the market, courses), always offered */
export function tabCount(id: SectionId, tab: string, d: SectionData): number | null {
  switch (id) {
    case 'jobs': return d.jobs.filter(j => jobTab(j) === tab).length;
    case 'intern': case 'grants': return d.opportunities.filter(o => { const p = oppPlace(o); return p.section === id && p.tab === tab; }).length;
    case 'events':
      if (tab === 'clubs') return null;
      return d.events.filter(e => eventInTab(e.cat, tab)).length
        + d.opportunities.filter(o => { const p = oppPlace(o); return p.section === 'events' && (tab === 'all' || p.tab === tab); }).length;
    case 'deals': return tab === 'deals' ? d.discounts.length : null;
    default: return null;
  }
}

/** how many items a whole section holds; null = not countable (courses) */
export function sectionCount(id: SectionId, d: SectionData): number | null {
  switch (id) {
    case 'jobs': return d.jobs.length;
    case 'intern': case 'grants': return d.opportunities.filter(o => oppPlace(o).section === id).length;
    case 'events': return tabCount('events', 'all', d);
    case 'deals': return d.discounts.length;
    default: return null;
  }
}

/** the sub-tabs offered: visibleTabs without the empty ones (at least one stays, so a direct link still lands somewhere) */
export function liveTabs(id: SectionId, d: SectionData): SectionTab[] {
  const tabs = visibleTabs(id, d);
  if (d.loading) return tabs;
  const live = tabs.filter(t => tabCount(id, t.id, d) !== 0);
  return live.length ? live : tabs.slice(0, 1);
}

/** a section is in the menu when it holds something, or has a tab that is not counted (clubs, the market) */
export function sectionShown(id: SectionId, d: SectionData): boolean {
  if (d.loading) return true;
  const n = sectionCount(id, d);
  if (n === null || n > 0) return true;
  return visibleTabs(id, d).some(t => tabCount(id, t.id, d) === null);
}
