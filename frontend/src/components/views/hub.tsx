'use client';
/* The «Оқу» tab (/learn: the academic core as tiles), the «Мен» list under the profile header, and the list pages of the
   categories Мүмкіндіктер (/opportunities) and Кампус (/campus-life), opened from «Барлығы»: their primary modules with
   descriptions and counts, then the collapsed «Тағы» group with the rarely used ones (lib/nav.ts).
   Modules switched off or with no content right now are not listed, in «Тағы» either. */
import { useMemo } from 'react';
import Link from 'next/link';
import { useApp, type App } from '@/components/app';
import { Icon, Row, SectionHead } from '@/components/ui';
import { NavMore } from '@/components/NavMore';
import { FeedPreview, useFeedPreviewShown } from '@/components/views/feed';
import { useConfig } from '@/lib/config';
import { useAccount } from '@/lib/account';
import { hubById, hubMenu, learnLayout, MORE_LABEL, searchModules, tileLabel, type HubId, type NavCtx, type NavModule } from '@/lib/nav';
import { Tile, TileGrid, usePinToggle } from '@/components/views/tiles';
import type { SectionData } from '@/lib/sections';
import { ConsentSheet, SignInSheet } from '@/components/views/account';
import { hasAccount } from '@/components/views/common';
import { useSocialOn } from '@/lib/social-api';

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
/** `askSocial`: this screen lists «Студент ағыны» and may ask /api/social whether it is open (lib/social-api.ts) */
export function useNavCtx(askSocial = false): NavCtx {
  const cfg = useConfig();
  const acc = useAccount();
  const sections = useSectionData();
  const role = acc.user?.role;
  const hasConsole = !!acc.user && (role === 'admin' || !!acc.console || !!acc.user.scopes?.length);
  const platonus = !!cfg.platonusConnect;
  const social = useSocialOn(useApp().lang, askSocial);
  return useMemo(() => ({ features: cfg.features, sections, signedIn: !!acc.user, console: hasConsole, platonus, social }), [cfg.features, sections, acc.user, hasConsole, platonus, social]);
}

/** open a module */
export function openModule(app: Pick<App, 'go'>, x: NavModule) {
  app.go(x.view);
}

export function HubScreen({ hub }: { hub: Exclude<HubId, 'profile'> }) {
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

/** the «Мен» modules under the profile header (the profile page is the «Мен» tab), then «SIVA туралы» */
export function MeHub() {
  const { tt, openSheet } = useApp();
  const acc = useAccount();
  return (
    <div className="hub hub-me" id="hub-profile">
      {/* signed out: «Кіру» first (the phone header has no sign-in button: the avatar leads here) */}
      {acc.loaded && !hasAccount(acc) ? (
        <section className="section hub-sec hub-signin">
          <div className="group">
            <button type="button" className="row" id="meSignIn" onClick={() => openSheet(acc.user ? <ConsentSheet /> : <SignInSheet />)}>
              <span className="ico"><Icon n="user" /></span>
              <span className="row-main"><span className="row-title">{tt('Кіру', 'Вход')}</span><span className="row-sub">{tt('Деректер барлық құрылғыда сақталады', 'Данные сохранятся на всех устройствах')}</span></span>
              <span className="chev"><Icon n="chev" s={18} /></span>
            </button>
          </div>
        </section>
      ) : null}
      <HubBody hub="profile" />
      <section className="section hub-sec hub-about">
        <div className="group">
          <Link href="/welcome" className="row" id="meAbout">
            <span className="ico"><Icon n="info" /></span>
            <span className="row-main"><span className="row-title">{tt('SIVA туралы', 'О SIVA')}</span><span className="row-sub">{tt('Не істей алады, кім жасады', 'Что умеет и кто сделал')}</span></span>
            <span className="chev"><Icon n="chev" s={18} /></span>
          </Link>
        </div>
      </section>
    </div>
  );
}

/** the «Оқу» tab: the academic core as tiles, the study tools as a row of shortcuts, the rest as a short list */
export function LearnScreen() {
  const app = useApp();
  const { tt } = app;
  const ctx = useNavCtx();
  const { main, tools, more } = learnLayout(ctx);
  const onPin = usePinToggle();
  return (
    <div className="hub hub-learn" id="hub-learn">
      <section className="section hub-sec" aria-label={tt('Оқу', 'Учёба')}>
        <TileGrid label={tt('Оқу', 'Учёба')}>{main.map(x => <Tile key={x.id} x={x} onPin={onPin} />)}</TileGrid>
      </section>
      {tools.length ? (
        <section className="section hub-sec" id="learnTools" aria-labelledby="learnToolsH">
          <SectionHead title={<span id="learnToolsH">{tt('Оқу құралдары', 'Учебные инструменты')}</span>} />
          <div className="chips learn-tools">
            {tools.map(x => (
              <button key={x.id} type="button" className="chip" data-mod={x.id} data-name={tt(...x.label)} onClick={() => openModule(app, x)}>
                <Icon n={x.icon} s={16} /> {tt(...tileLabel(x))}
              </button>
            ))}
          </div>
        </section>
      ) : null}
      <button type="button" className="row learn-ai" onClick={() => app.go('ai')}>
        <span className="ico"><Icon n="spark" /></span>
        <span className="row-main"><span className="row-title">{tt('ЖИ-ден сұрау', 'Спросить ИИ')}</span><span className="row-sub">{tt('Тақырыпты түсіндір, емтиханға квиз жаса', 'Объяснить тему, сделать квиз к экзамену')}</span></span>
        <span className="chev"><Icon n="chev" s={18} /></span>
      </button>
      {more.length ? (
        <section className="section hub-sec" aria-label={tt('Тағы', 'Ещё')}>
          <div className="group">{more.map(x => <Row key={x.id} icon={x.icon} title={tt(...x.label)} sub={tt(...x.desc)} onClick={() => openModule(app, x)} />)}</div>
        </section>
      ) : null}
    </div>
  );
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
  const ctx = useNavCtx(hub === 'campus-life');
  const menu = hubMenu(hub, ctx);
  const previewShown = useFeedPreviewShown(hub === 'opportunities');
  // the «Сен үшін» preview above the list is that page's heading and «Барлығын көру»: no second row to the same page
  const primary = hub === 'opportunities' && previewShown ? menu.primary.filter(x => x.id !== 'foryou') : menu.primary;
  const more = menu.more;
  const h = hubById(hub)!;
  const row = (x: NavModule) => (
    <Row key={x.id} icon={x.icon} title={tt(...x.label)} sub={tt(...x.desc)} onClick={() => openModule(app, x)} />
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
  const ctx = useNavCtx(true);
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
