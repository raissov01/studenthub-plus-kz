'use client';
/* A menu entry that holds several screens as tabs (lib/pages.ts): «Оқу құралдары» (notes, cards, review, files,
   exam prep, books), «Менің жолым» (student path + development plan), «Анықтама мен құжаттар», «Бағалар» (+ GPA, Platonus), «Менің өтінімдерім» (+ saved searches), «Ұсыныс және шағым» (+ surveys),
   «Жетістіктер» (+ points), «Параметрлер» (+ privacy, history), «Жеке ақпарат» (+ student status).
   A thin wrapper: the tab bar and the existing screens, which are not changed. The tab lives in the URL (?t=) and is
   written without a navigation, like the sub-tabs of the sections (views/search.tsx); an old address (/cards, /gpa…)
   opens the page with its tab chosen. */
import { Suspense, useEffect, useRef, useState, type KeyboardEvent, type ReactNode } from 'react';
import { useSearchParams } from 'next/navigation';
import { useApp } from '@/components/app';
import { Icon } from '@/components/ui';
import { ConsentSheet, SignInSheet } from '@/components/views/account';
import { useAccount } from '@/lib/account';
import { useConfig } from '@/lib/config';
import { pageOfView, pageTabView, pickPageTab, signInGatedTab, visiblePageTabs, type TabPage } from '@/lib/pages';
import { pathOf } from '@/lib/routes';
import { Cards, Exam } from '@/components/views/ai';
import { Docs, Edit, Gpa, Portfolio, Settings } from '@/components/views/profile';
import { Journey } from '@/components/views/journey';
import { Roadmap } from '@/components/views/roadmap';
import { Mine } from '@/components/views/opps';
import { Privacy } from '@/components/views/privacy';
import { Points } from '@/components/views/points';
import { GradesScreen } from '@/components/views/grades';
import { ApplicationsScreen } from '@/components/views/applications';
import { AlertsScreen } from '@/components/views/alerts';
import { FeedbackScreen, SurveysScreen } from '@/components/views/voice';
import { NotesScreen } from '@/components/views/notes';
import { ReviewScreen } from '@/components/views/review';
import { StudyFromFilesSheet } from '@/components/views/study-files';
import { VerifySection } from '@/components/views/verify';
import { CertificatesScreen, PlatonusScreen } from '@/components/views/platonus-data';
import { hasAccount, useFeature } from '@/components/views/common';
import dynamic from 'next/dynamic';

/* «Менің кітаптарым» reads the library catalogue (big): its own chunk, loaded only on that tab */
const MyBooks = dynamic(() => import('@/components/views/useful-files').then(m => m.MyBooks), { ssr: false });

/** «Файлдан оқу»: the sheet that makes cards, a summary and a quiz from a file, offered from a tab of its own */
function FilesTab() {
  const { tt, openSheet } = useApp();
  const studyai = useFeature('studyai'), quiz = useFeature('quiz');
  if (!studyai || !quiz) return null;
  return (
    <section className="section" id="studyFilesTab">
      <p className="muted small">{tt('Карточка, конспект, квиз файлдан', 'Карточки, конспект, квиз из файла')}</p>
      <button className="btn block" type="button" id="studyFilesOpen" onClick={() => openSheet(<StudyFromFilesSheet />)}>
        <Icon n="spark" s={18} /> {tt('Файлдан: карточка, конспект, тест', 'Из файла: карточки, конспект, тест')}
      </button>
    </section>
  );
}

const SCREENS: Record<string, () => ReactNode> = {
  notes: () => <NotesScreen />,
  cards: () => <Cards />,
  review: () => <ReviewScreen />,
  files: () => <FilesTab />,
  exam: () => <Exam />,
  books: () => <MyBooks tab />,
  journey: () => <Journey />,
  roadmap: () => <Roadmap />,
  certificates: () => <CertificatesScreen />,
  docs: () => <Docs />,
  grades: () => <GradesScreen />,
  gpa: () => <Gpa />,
  platonus: () => <PlatonusScreen />,
  applications: () => <ApplicationsScreen />,
  alerts: () => <AlertsScreen />,
  feedback: () => <FeedbackScreen />,
  surveys: () => <SurveysScreen />,
  portfolio: () => <Portfolio />,
  points: () => <Points />,
  settings: () => <Settings />,
  privacy: () => <Privacy />,
  mine: () => <Mine />,
  edit: () => <Edit />,
  verify: () => <VerifySection />,
};

function Body({ page, name }: { page: TabPage; name: string }) {
  const { tt, go, openSheet } = useApp();
  const cfg = useConfig();
  const acc = useAccount();
  const sp = useSearchParams();
  const box = useRef<HTMLDivElement>(null);
  const env = { features: cfg.features, signedIn: hasAccount(acc), platonus: cfg.platonusConnect };
  const tabs = visiblePageTabs(page, env);
  // The tab lives in state, updated at once on a click or key; useSearchParams catches up with history.replaceState
  // a little later. A URL change is adopted when it is the live URL (an outside navigation, «back»); a stale
  // in-between value is skipped (the same scheme as the section sub-tabs).
  const urlT = sp.get('t');
  const [st, setSt] = useState({ urlT, tab: urlT });
  if (st.urlT !== urlT) {
    const live = new URLSearchParams(window.location.search).get('t');
    setSt(live === urlT ? { urlT, tab: urlT } : { ...st, urlT });
  }
  const cur = pickPageTab(page, name, st.tab, env);
  // a signed-out viewer who followed a link to an account-only tab (Профиль → Platonus): the sign-in sheet opens once;
  // after signing in the URL's tab appears and is the one shown
  const gated = acc.loaded ? signInGatedTab(page, urlT, env) : null;
  const asked = useRef<string | null>(null);
  useEffect(() => {
    if (!gated) { asked.current = null; return; }
    if (asked.current === gated) return;
    asked.current = gated;
    openSheet(acc.user ? <ConsentSheet /> : <SignInSheet />);
  }, [gated, acc.user, openSheet]);
  const pick = (id: string) => {
    if (id === cur) return;
    setSt(s => ({ ...s, tab: id }));
    const target = pageTabView(page, id);
    // on the page's own address the tab is written into the URL; from an old address (/gpa) the page opens at its own
    if (name === page.view) { try { window.history.replaceState(null, '', pathOf(target)); } catch { /* ignore */ } } else go(target, { replace: true });
  };
  // the active tab sits in the middle of the scrolling row, so a row that does not fit never hides it (a cut-off neighbour hints at more)
  useEffect(() => {
    const raf = requestAnimationFrame(() => {
      box.current?.querySelector<HTMLElement>('[aria-selected="true"]')?.scrollIntoView?.({ block: 'nearest', inline: 'center', behavior: 'auto' });
    });
    return () => cancelAnimationFrame(raf);
  }, [cur]);
  const onKey = (e: KeyboardEvent<HTMLDivElement>) => {
    const focused = (e.target as HTMLElement).id.replace(`pt-${page.id}-`, '');
    const i = Math.max(0, tabs.findIndex(t => t.id === (tabs.some(x => x.id === focused) ? focused : cur)));
    let n = -1;
    if (e.key === 'ArrowRight') n = (i + 1) % tabs.length;
    else if (e.key === 'ArrowLeft') n = (i - 1 + tabs.length) % tabs.length;
    else if (e.key === 'Home') n = 0;
    else if (e.key === 'End') n = tabs.length - 1;
    if (n < 0) return;
    e.preventDefault();
    pick(tabs[n].id);
    box.current?.querySelector<HTMLElement>(`#pt-${page.id}-${tabs[n].id}`)?.focus();
  };
  const many = tabs.length > 1;
  return (
    <div className="tabbed" id={`page-${page.id}`}>
      {many ? (
        <div className="subtabs tabbed-bar" role="tablist" aria-label={tt(...page.label)} ref={box} onKeyDown={onKey}>
          {tabs.map(t => (
            <button key={t.id} id={`pt-${page.id}-${t.id}`} className="subtab" type="button" role="tab" aria-selected={t.id === cur}
              aria-controls={`ptp-${page.id}`} tabIndex={t.id === cur ? 0 : -1} onClick={() => pick(t.id)}>{tt(...t.label)}</button>
          ))}
        </div>
      ) : null}
      <div id={`ptp-${page.id}`} {...(many ? { role: 'tabpanel', 'aria-labelledby': `pt-${page.id}-${cur}` } : {})}>
        <div key={cur}>{SCREENS[cur]()}</div>
      </div>
    </div>
  );
}

/** the screen of a page with tabs, for the view name it was opened by ('gpa' -> «Бағалар» on its GPA tab) */
export function TabbedPage({ name }: { name: string }) {
  const page = pageOfView(name);
  if (!page) return null;
  return <Suspense fallback={null}><Body key={page.id} page={page} name={name} /></Suspense>;
}
