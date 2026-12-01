/* Pages that hold several screens as tabs (components/views/tabbed.tsx): the menu lists one entry, the screens that
   used to be entries of their own are its tabs. The tab rides in the URL (/tools?t=cards); every old URL (/cards,
   /gpa, /privacy…) still opens the same page with its tab already chosen, so no link breaks. Pure: no React. */
import type { FeatureName } from '@/lib/config';

export type Pair = [string, string];

export interface PageTab {
  id: string;
  label: Pair;
  /** the screen (view name) that used to be this tab's own page; it opens the page on this tab */
  view?: string;
  /** shown only while every one of these switches is on */
  flags?: FeatureName[];
  /** shown only to a signed-in account */
  account?: boolean;
  /** shown only while the server offers the Platonus link (config platonusConnect) */
  platonus?: boolean;
}
export interface TabPage {
  id: string;
  /** the view name the page lives at (the first tab's old screen, or a new one for «Оқу құралдары») */
  view: string;
  label: Pair;
  tabs: PageTab[];
  /** old screens that were a tab of this page and are not any more: view name -> the tab that opens instead */
  aliases?: Record<string, string>;
}

export const PAGES: TabPage[] = [
  {
    id: 'tools', view: 'tools', label: ['Оқу құралдары', 'Учебные инструменты'],
    // «Оқу материалдары» was a list of links to the tabs here, to «Курстар» and to the interview prep: the page is gone
    // and /materials opens the first tab
    aliases: { materials: 'notes' },
    tabs: [
      { id: 'notes', view: 'notes', label: ['Конспектілер', 'Конспекты'] },
      { id: 'cards', view: 'cards', label: ['Карточкалар', 'Карточки'] },
      { id: 'review', view: 'review', label: ['Қайталау', 'Повторение'] },
      { id: 'files', label: ['Файлдан оқу', 'Учёба по файлам'], flags: ['studyai', 'quiz'] },
      { id: 'exam', view: 'exam', label: ['Емтиханға дайындық', 'Подготовка к экзамену'] },
      { id: 'books', label: ['Менің кітаптарым', 'Мои книги'], flags: ['reader'] },
    ],
  },
  {
    id: 'journey', view: 'journey', label: ['Менің жолым', 'Мой путь'],
    tabs: [
      { id: 'journey', view: 'journey', label: ['Студенттік жол', 'Студенческий путь'] },
      { id: 'roadmap', view: 'roadmap', label: ['Даму жоспары', 'План развития'] },
    ],
  },
  {
    id: 'certificates', view: 'certificates', label: ['Анықтама мен құжаттар', 'Справки и документы'],
    tabs: [
      { id: 'certificates', view: 'certificates', label: ['Анықтама', 'Справка'] },
      { id: 'docs', view: 'docs', label: ['Құжаттар', 'Документы'] },
    ],
  },
  {
    id: 'grades', view: 'grades', label: ['Бағалар', 'Оценки'],
    tabs: [
      { id: 'grades', view: 'grades', label: ['Бағалар', 'Оценки'] },
      { id: 'gpa', view: 'gpa', label: ['GPA калькулятор', 'Калькулятор GPA'] },
      { id: 'platonus', label: ['Platonus', 'Platonus'], account: true, platonus: true },
    ],
  },
  {
    id: 'applications', view: 'applications', label: ['Менің өтінімдерім', 'Мои отклики'],
    tabs: [
      { id: 'applications', view: 'applications', label: ['Менің өтінімдерім', 'Мои отклики'] },
      { id: 'alerts', view: 'alerts', label: ['Сақталған іздеулер', 'Сохранённые поиски'], flags: ['alerts'] },
    ],
  },
  {
    id: 'feedback', view: 'feedback', label: ['Ұсыныс және шағым', 'Предложения и жалобы'],
    tabs: [
      { id: 'feedback', view: 'feedback', label: ['Ұсыныс және шағым', 'Предложения и жалобы'], flags: ['feedback'] },
      { id: 'surveys', view: 'surveys', label: ['Сауалнамалар', 'Опросы'], flags: ['surveys'] },
    ],
  },
  {
    id: 'portfolio', view: 'portfolio', label: ['Жетістіктер', 'Достижения'],
    tabs: [
      { id: 'portfolio', view: 'portfolio', label: ['Жетістіктер', 'Достижения'] },
      { id: 'points', view: 'points', label: ['Ұпай', 'Баллы'], flags: ['points'] },
    ],
  },
  {
    id: 'settings', view: 'settings', label: ['Параметрлер', 'Параметры'],
    tabs: [
      { id: 'settings', view: 'settings', label: ['Параметрлер', 'Параметры'] },
      { id: 'privacy', view: 'privacy', label: ['Құпиялылық', 'Конфиденциальность'] },
      { id: 'mine', view: 'mine', label: ['Іс-әрекет тарихы', 'История действий'] },
    ],
  },
  {
    id: 'edit', view: 'edit', label: ['Жеке ақпарат', 'Личные данные'],
    tabs: [
      { id: 'edit', view: 'edit', label: ['Жеке ақпарат', 'Личные данные'] },
      { id: 'verify', label: ['Студент мәртебесі', 'Статус студента'], flags: ['verify'], account: true },
    ],
  },
];

/** the page whose menu entry is this module (its id is the page's id) */
export const pageOfModule = (id: string) => PAGES.find(p => p.id === id);

/** the page a view name belongs to: its own address or the old address of one of its tabs ('gpa' -> grades) */
export function pageOfView(name: string): TabPage | undefined {
  return PAGES.find(p => p.view === name) ?? PAGES.find(p => p.tabs.some(t => t.view === name) || (!!p.aliases && Object.hasOwn(p.aliases, name)));
}

/** what a tab needs: the switches and the account */
export interface TabEnv { features: Partial<Record<FeatureName, boolean>>; signedIn: boolean; platonus?: boolean }

export const tabOn = (t: PageTab, e: TabEnv) => (!t.flags || t.flags.every(f => e.features[f])) && (!t.account || e.signedIn) && (!t.platonus || !!e.platonus);

/** the tabs offered */
export const visiblePageTabs = (p: TabPage, e: TabEnv) => p.tabs.filter(t => tabOn(t, e));

/** the tab to show, among the offered ones: the one the URL asks for (?t=), else the one of the old screen's name,
    else the first offered (the first of all when none is: the screen itself then shows what is switched off) */
export function pickPageTab(p: TabPage, name: string, t: string | null | undefined, e: TabEnv): string {
  const vis = visiblePageTabs(p, e);
  if (t && vis.some(x => x.id === t)) return t;
  const own = p.tabs.find(x => x.view === name) ?? p.tabs.find(x => !!p.aliases && Object.hasOwn(p.aliases, name) && x.id === p.aliases[name]);
  if (own && vis.includes(own)) return own.id;
  return (vis[0] ?? p.tabs[0]).id;
}

/** the view id that opens a page on a tab: the first tab is the plain address */
export const pageTabView = (p: TabPage, tab: string) => (tab === p.tabs[0].id ? p.view : `${p.view}?t=${encodeURIComponent(tab)}`);

/** the tab the URL asks for (?t=) when only the sign-in keeps it from being offered: a signed-out viewer who followed
    a link to it (Профиль → Platonus) is taken to sign-in, and once signed in the same URL lands on the tab. null: not
    that case (no such tab, a switch is off, or the viewer is signed in already) */
export function signInGatedTab(p: TabPage, t: string | null | undefined, e: TabEnv): string | null {
  const tab = t ? p.tabs.find(x => x.id === t) : undefined;
  if (!tab || !tab.account || e.signedIn) return null;
  return tabOn(tab, { ...e, signedIn: true }) ? tab.id : null;
}
