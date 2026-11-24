'use client';
/* The laptop sidebar (≥1024px, lib/desktop.ts): search (⌘K / Ctrl+K) on top, the same four tabs as the phone tab bar
   (lib/nav.ts TABS) as flat items, then the student's «Бекітілгендер» (components/pins.ts) as a short list. Everything
   else is in «Барлығы» and search; notifications are the header bell, the profile the header avatar. Collapsible to
   icons; remembered on the device. Rendered by the Shell only on a wide window. */
import { type ReactNode } from 'react';
import { useApp } from '@/components/app';
import { Logo } from '@/components/Logo';
import { Icon } from '@/components/ui';
import { sameView, useIsCurrent } from '@/components/nav-current';
import { usePins } from '@/components/pins';
import { openModule, useNavCtx } from '@/components/views/hub';
import { useAdmNav, useSideMini } from '@/lib/desktop';
import { parseView } from '@/lib/routes';
import { TABS, type NavModule } from '@/lib/nav';
import { resolveIds } from '@/lib/pins';
import type { IconName } from '@/lib/icons';

export { sameView };

export function SideNav({ v, tabRoot, onSignIn }: { v: string; tabRoot: string; onSignIn?: () => void }) {
  const app = useApp();
  const { tt, go, setUi } = app;
  const ctx = useNavCtx();
  const { pins } = usePins();
  const pinned = resolveIds(pins, ctx);
  const [saved, setMini] = useSideMini();
  // /admin brings its own section list (views/admin-layout.tsx, desktop.css): the sidebar is icons-only there
  const adm = useAdmNav();
  const mini = saved || adm;

  const here = parseView(v)[0];
  const isCur = useIsCurrent(v);
  const item = (key: string, icon: IconName, label: string, current: 'page' | 'true' | undefined, onClick: () => void, extra?: ReactNode, cls = '') => (
    <button key={key} type="button" className={`side-item${cls}`} aria-current={current} onClick={onClick} title={mini ? label : undefined}>
      <Icon n={icon} s={20} /><span className="side-label">{label}</span>{extra}
    </button>
  );
  // no count badges for catalogue sizes (owner rule): badges only for unread personal notifications (the header bell)
  const row = (x: NavModule) => item(x.id, x.icon, tt(...x.label), isCur(x) ? 'page' : undefined, () => openModule(app, x));
  return (
    <div className="side-in">
      <div className="side-head">
        <span className="brand side-brand"><Logo /><span className="side-label">SIVA</span></span>
        <button type="button" className="icon-btn side-toggle" onClick={() => setMini(!saved)} aria-pressed={mini}
          aria-label={mini ? tt('Мәзірді ашу', 'Развернуть меню') : tt('Мәзірді жию', 'Свернуть меню')} title={mini ? tt('Мәзірді ашу', 'Развернуть меню') : tt('Мәзірді жию', 'Свернуть меню')}>
          <Icon n="menu" s={20} />
        </button>
      </div>
      <nav className="side-nav" aria-label="SIVA">
        <div className="side-group">
          {item('search', 'search', tt('Іздеу', 'Поиск'), here === 'search' ? 'page' : undefined, () => { setUi({ sqFocus: true }); go('search'); },
            <kbd className="side-kbd" aria-hidden="true">⌘K</kbd>, ' side-search')}
        </div>
        <div className="side-group side-tabs">
          {TABS.map(t => item('tab-' + t.id, t.icon, tt(...t.label), t.id === tabRoot ? (t.id === here ? 'page' : 'true') : undefined, () => go(t.id), undefined, t.id === 'ai' ? ' side-ai' : ''))}
        </div>
        {pinned.length ? (
          <div className="side-group side-pins" role="group" aria-labelledby="sidePinsH">
            <span className="side-title side-label" id="sidePinsH">{tt('Бекітілгендер', 'Закреплённые')}</span>
            {pinned.map(row)}
          </div>
        ) : null}
      </nav>
      {/* the profile is the round avatar in the header; signed out, the sign-in entry stays at the bottom */}
      {onSignIn ? (
        <div className="side-foot">
          <button type="button" className="btn ghost side-signin" onClick={onSignIn} title={mini ? tt('Кіру', 'Вход') : undefined}><Icon n="user" s={18} /><span className="side-label">{tt('Кіру', 'Вход')}</span></button>
        </div>
      ) : null}
    </div>
  );
}
