'use client';
/* The hub pages of the tabs Мүмкіндіктер (/opportunities), Оқу (/learn) and Кампус (/campus-life): the tab's primary
   modules (at most six, academic first), then the collapsed «Тағы» group with the rarely used ones (lib/nav.ts).
   Modules switched off or with no content right now are not listed, in «Тағы» either. */
import { useMemo } from 'react';
import { useApp, type App } from '@/components/app';
import { Icon, Row, SectionHead } from '@/components/ui';
import { NavMore } from '@/components/NavMore';
import { FeedPreview, useFeedPreviewShown } from '@/components/views/feed';
import { useConfig } from '@/lib/config';
import { useAccount } from '@/lib/account';
import { hubById, hubMenu, MORE_LABEL, moduleCount, searchModules, type HubId, type NavCtx, type NavModule } from '@/lib/nav';
import type { SectionData } from '@/lib/sections';

/** what the section counts are taken from: the feed and the switches (lib/sections.ts SectionData) */
export function useSectionData(): SectionData {
  const { content } = useApp();
  const cfg = useConfig();
  return useMemo(() => ({
    jobs: content.jobs, opportunities: content.opportunities, events: content.events ?? [], discounts: content.discounts,
    clubs: !!(cfg.features as Partial<Record<string, boolean>>).clubs, market: !!cfg.features.market,
    loading: content.source === 'loading',
  }), [content, cfg.features]);
}

/** what decides which modules show, from the live switches, the account and the feed */
export function useNavCtx(): NavCtx {
  const cfg = useConfig();
  const acc = useAccount();
  const sections = useSectionData();
  const role = acc.user?.role;
  const hasConsole = !!acc.user && (role === 'admin' || !!acc.console || !!acc.user.scopes?.length);
  return useMemo(() => ({ features: cfg.features, sections, signedIn: !!acc.user, console: hasConsole }), [cfg.features, sections, acc.user, hasConsole]);
}

/** open a module (the «Тапсырмалар» module opens the calendar on its tasks view) */
export function openModule(app: Pick<App, 'go' | 'setUi'>, x: NavModule) {
  if (x.calView) app.setUi({ calView: x.calView });
  app.go(x.view);
}

export function HubScreen({ hub }: { hub: Exclude<HubId, 'home' | 'profile'> }) {
  const app = useApp();
  const { tt } = app;
  return (
    <div className="hub" id={`hub-${hub}`}>
      <HubBody hub={hub} />
      <button type="button" className="row hub-search" onClick={() => app.go('search')}>
        <span className="ico"><Icon n="search" /></span>
        <span className="row-main"><span className="row-title">{tt('Бөлім таппадыңыз ба? Іздеу', 'Не нашли раздел? Поиск')}</span></span>
      </button>
    </div>
  );
}

/** the «Мен» modules under the profile header (the profile page is the «Мен» tab) */
export function MeHub() {
  return <div className="hub hub-me" id="hub-profile"><HubBody hub="profile" /></div>;
}

/** «Басқару панелі»: for an account with a console only, at the very bottom of «Мен», apart from its list */
export function MeConsole() {
  const app = useApp();
  const x = hubMenu('profile', useNavCtx()).console[0];
  if (!x) return null;
  return (
    <section className="section hub-sec hub-console" aria-label={app.tt(...x.label)}>
      <div className="group"><Row icon={x.icon} title={app.tt(...x.label)} sub={app.tt(...x.desc)} onClick={() => openModule(app, x)} /></div>
    </section>
  );
}

function HubBody({ hub }: { hub: Exclude<HubId, 'home'> }) {
  const app = useApp();
  const { tt } = app;
  const ctx = useNavCtx();
  const menu = hubMenu(hub, ctx);
  const previewShown = useFeedPreviewShown(hub === 'opportunities');
  // the «Сен үшін» preview above the list is that page's heading and «Барлығын көру»: no second row to the same page
  const primary = hub === 'opportunities' && previewShown ? menu.primary.filter(x => x.id !== 'foryou') : menu.primary;
  const more = menu.more;
  const h = hubById(hub)!;
  const row = (x: NavModule) => (
    <Row key={x.id} icon={x.icon} title={tt(...x.label)} sub={tt(...x.desc)} onClick={() => openModule(app, x)}
      end={(n => (n ? <span className="badge b-line num hub-count">{n}</span> : undefined))(moduleCount(x, ctx))} />
  );
  const group = (items: NavModule[], key: string) => (
    <section key={key} className="section hub-sec" aria-label={tt(...h.label)}>
      <div className="group">{items.map(row)}</div>
    </section>
  );
  return (
    <>
      {hub === 'opportunities' ? <FeedPreview /> : null}
      {primary.length ? group(primary, 'main') : null}
      {more.length ? (
        <section className="section hub-sec hub-more">
          <NavMore id={`hub-more-${hub}`} label={tt(...MORE_LABEL)} className="hub-more-box"><div className="group">{more.map(row)}</div></NavMore>
        </section>
      ) : null}
    </>
  );
}

/** «Бөлімдер»: the modules a search query names (lib/nav.ts searchModules), above the content results of «Іздеу» */
export function ModuleResults({ q }: { q: string }) {
  const app = useApp();
  const { tt } = app;
  const ctx = useNavCtx();
  const hits = searchModules(q, ctx);
  if (!hits.length) return null;
  return (
    <section className="section" id="sMods" aria-labelledby="sModsH">
      <SectionHead title={<span id="sModsH">{tt('Бөлімдер', 'Разделы')}</span>} />
      <div className="group">
        {hits.slice(0, 8).map(x => (
          <Row key={x.id} icon={x.icon} title={tt(...x.label)} sub={`${tt(...hubById(x.hub)!.label)} · ${tt(...x.desc)}`} onClick={() => openModule(app, x)} />
        ))}
      </div>
    </section>
  );
}
