'use client';
/* The hub pages of the tabs Мүмкіндіктер (/opportunities), Оқу (/learn) and Кампус (/campus-life): the tab's modules
   in a few segments (lib/nav.ts), filtered with a chip row («Барлығы» + one chip per segment, kept in ?s= so a link or
   «back» lands on the same segment). Modules switched off or with no content right now are not listed. */
import { useMemo, useState } from 'react';
import { useApp, type App } from '@/components/app';
import { Icon, Row, SectionHead } from '@/components/ui';
import { useConfig } from '@/lib/config';
import { useAccount } from '@/lib/account';
import { hubById, hubSections, searchModules, type HubId, type NavCtx, type NavModule } from '@/lib/nav';
import { oppPlace } from '@/lib/sections';

/** what decides which modules show, from the live switches, the account and the feed */
export function useNavCtx(): NavCtx {
  const cfg = useConfig();
  const acc = useAccount();
  const { content } = useApp();
  const role = acc.user?.role;
  const hasConsole = !!acc.user && (role === 'admin' || !!acc.console || !!acc.user.scopes?.length);
  const known = content.source !== 'loading' && content.source !== 'unavailable';
  const jobs = content.jobs.length, discounts = content.discounts.length;
  return useMemo(() => ({
    features: cfg.features,
    counts: known ? { jobs, discounts } : undefined,
    signedIn: !!acc.user,
    console: hasConsole,
  }), [cfg.features, known, jobs, discounts, acc.user, hasConsole]);
}

/** open a module (the «Тапсырмалар» module opens the calendar on its tasks view) */
export function openModule(app: Pick<App, 'go' | 'setUi'>, x: NavModule) {
  if (x.calView) app.setUi({ calView: x.calView });
  app.go(x.view);
}

/** a module row's count, where the feed knows it */
function useCounts(): Record<string, number> {
  const { content } = useApp();
  return useMemo((): Record<string, number> => {
    if (content.source === 'loading' || content.source === 'unavailable') return {};
    const places = content.opportunities.map(oppPlace);
    return {
      jobs: content.jobs.length,
      internships: places.filter(p => p.section === 'intern').length,
      grants: places.filter(p => p.section === 'intern' && p.tab === 'grants').length,
      discounts: content.discounts.length,
    };
  }, [content]);
}

const SEG_KEY = 's';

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

/** the «Мен» modules under the profile header (the profile page is the «Мен» tab); «Ұпай» already has its row in
    «Менің прогресім» above */
export function MeHub() {
  return <div className="hub hub-me" id="hub-profile"><HubBody hub="profile" skip={ME_SKIP} chips={false} /></div>;
}
const ME_SKIP = ['points'];

function HubBody({ hub, skip, chips = true }: { hub: Exclude<HubId, 'home'>; skip?: string[]; chips?: boolean }) {
  const app = useApp();
  const { tt } = app;
  const ctx = useNavCtx();
  const counts = useCounts();
  const sections = hubSections(hub, ctx)
    .map(sec => (skip ? { ...sec, items: sec.items.filter(x => !skip.includes(x.id)) } : sec))
    .filter(sec => sec.items.length > 0);
  const h = hubById(hub)!;
  // the segment the URL asks for (?s=week); screens render only in the browser (Shell), so it is read at once
  const [seg, setSeg] = useState(() => {
    try {
      const s = new URLSearchParams(window.location.search).get(SEG_KEY) || '';
      return h.segs.some(x => x.id === s) ? s : '';
    } catch { return ''; }
  });
  const pick = (id: string) => {
    setSeg(id);
    try { window.history.replaceState(window.history.state, '', window.location.pathname + (id ? `?${SEG_KEY}=${id}` : '')); } catch { /* ignore */ }
  };
  const cur = sections.some(s => s.id === seg) ? seg : '';
  const shown = cur ? sections.filter(s => s.id === cur) : sections;
  return (
    <>
      {chips && sections.length > 1 ? (
        <div className="chips wrap hub-segs" role="group" aria-label={tt(`${tt(...h.label)}: бөлімдер`, `${tt(...h.label)}: разделы`)}>
          <button type="button" className="chip" aria-pressed={cur === ''} onClick={() => pick('')}>{tt('Барлығы', 'Все')}</button>
          {sections.map(s => (
            <button key={s.id} type="button" className="chip" aria-pressed={cur === s.id} onClick={() => pick(s.id)}>{tt(...s.label)}</button>
          ))}
        </div>
      ) : null}
      {shown.map(s => (
        <section key={s.id} className="section hub-sec" aria-labelledby={`hubh-${s.id}`}>
          <SectionHead title={<span id={`hubh-${s.id}`}>{tt(...s.label)}</span>} />
          <div className="group">
            {s.items.map(x => (
              <Row key={x.id} icon={x.icon} title={tt(...x.label)} sub={tt(...x.desc)} onClick={() => openModule(app, x)}
                end={counts[x.id] ? <span className="badge b-line num">{counts[x.id]}</span> : undefined} />
            ))}
          </div>
        </section>
      ))}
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
