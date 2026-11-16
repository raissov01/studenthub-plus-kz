'use client';
/* The laptop sidebar (≥1024px, lib/desktop.ts): the same five tabs as the phone tab bar (lib/nav.ts), each tab a
   collapsible group of its modules, so the list never runs past the window: only the current tab's group is open
   by default, the rest open on request, and the column scrolls if a student opens them all. Search (⌘K / Ctrl+K)
   and notifications sit on top, the profile block at the bottom. Collapsible to icons; remembered on the device.
   Rendered by the Shell only on a wide window. */
import { useState, type ReactNode } from 'react';
import { useApp } from '@/components/app';
import { Logo } from '@/components/Logo';
import { Icon } from '@/components/ui';
import { useConsoleEntry, useNavGroups } from '@/components/NavDrawer';
import { NavMore } from '@/components/NavMore';
import { openModule, useNavCtx } from '@/components/views/hub';
import { useAccount } from '@/lib/account';
import { useAdmNav, useSideMini } from '@/lib/desktop';
import { parseView } from '@/lib/routes';
import { initialOf } from '@/lib/format';
import { sectionOfView } from '@/lib/sections';
import { MODULES, MORE_LABEL, menuModule, moduleCount, type NavModule } from '@/lib/nav';
import type { IconName } from '@/lib/icons';

/** the same destination: 'opps:jobs?t=youth' is the «Жұмыс» section */
export function sameView(a: string, b: string): boolean {
  const [an, ap] = parseView(a), [bn, bp] = parseView(b);
  if (an !== bn) return false;
  const as = sectionOfView(an, ap), bs = sectionOfView(bn, bp);
  if (as || bs) return as === bs && (ap.split('?t=')[1] ?? '') === (bp.split('?t=')[1] ?? '');
  return (ap || '') === (bp || '');
}

export function SideNav({ v, tabRoot, unread, badge, onSignIn }: { v: string; tabRoot: string; unread: number; badge: string; onSignIn?: () => void }) {
  const app = useApp();
  const { S, tt, go, ui } = app;
  const groups = useNavGroups();
  const adminEntry = useConsoleEntry();
  const ctx = useNavCtx();
  const acc = useAccount();
  const [saved, setMini] = useSideMini();
  // /admin brings its own section list (views/admin-layout.tsx, desktop.css): the sidebar is icons-only there
  const adm = useAdmNav();
  const mini = saved || adm;
  // a group the student folded or unfolded keeps that; otherwise only the current tab's group is open
  const [open, setOpen] = useState<Record<string, boolean>>({});

  const here = parseView(v)[0];
  const name = S.profile.name || acc.user?.name || tt('Студент', 'Студент');
  const initial = initialOf(name, tt('Студент', 'Студент'));
  const onNotif = here === 'notif';
  const onSearch = here === 'search';
  const vq = v + (here === 'opps' && typeof window !== 'undefined' ? window.location.search : '');
  // the one module item that matches this screen (the calendar on its tasks view is «Тапсырмалар»; a screen that
  // lives inside another one's page, like the GPA calculator, lights up that page's item)
  const is = (x: NavModule) => {
    if (x.id === 'assignments') return here === 'calendar' && ui.calView === 'tasks';
    if (x.id === 'calendar') return here === 'calendar' && ui.calView !== 'tasks';
    return sameView(x.view, vq);
  };
  const isCur = (x: NavModule) => is(x) || MODULES.some(y => y.slot === 'sub' && !y.searchOnly && menuModule(y) === x && is(y));
  const item = (key: string, icon: IconName, label: string, current: boolean, onClick: () => void, extra?: ReactNode) => (
    <button key={key} type="button" className="side-item" aria-current={current ? 'page' : undefined} onClick={onClick} title={mini ? label : undefined}>
      <Icon n={icon} s={20} /><span className="side-label">{label}</span>{extra}
    </button>
  );
  const row = (x: NavModule) => item(x.id, x.icon, tt(...x.label), isCur(x), () => openModule(app, x),
    (n => (n ? <span className="side-num num" aria-hidden="true">{n}</span> : undefined))(moduleCount(x, ctx)));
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
          {item('home', 'home', tt('Басты бет', 'Главная'), here === 'home', () => go('home'))}
          {item('search', 'search', tt('Іздеу', 'Поиск'), onSearch, () => go('search'),
            <kbd className="side-kbd" aria-hidden="true">⌘K</kbd>)}
          {item('notif', 'bell', tt('Хабарламалар', 'Уведомления'), onNotif, () => go('notif'),
            badge ? <span className="side-count" aria-label={tt(`${unread} оқылмаған`, `${unread} непрочитанных`)}>{badge}</span> : null)}
        </div>
        {groups.map(({ hub, items, more }) => {
          const isOpen = (open[hub.id] ?? hub.id === tabRoot) && !mini;
          const listId = `side-g-${hub.id}`;
          const hubCur = here === hub.id;
          return (
            <div key={hub.id} className="side-group side-hub" role="group" aria-label={tt(...hub.label)}>
              <div className="side-hub-row">
                {item('hub-' + hub.id, hub.icon, tt(...hub.label), hubCur, () => go(hub.id))}
                {items.length && !mini ? (
                  <button type="button" className="icon-btn side-fold" aria-expanded={isOpen} aria-controls={listId}
                    aria-label={isOpen ? tt(`${tt(...hub.label)}: жию`, `${tt(...hub.label)}: свернуть`) : tt(`${tt(...hub.label)}: ашу`, `${tt(...hub.label)}: развернуть`)}
                    onClick={() => setOpen(o => ({ ...o, [hub.id]: !isOpen }))}>
                    <Icon n="chev" s={16} />
                  </button>
                ) : null}
              </div>
              {isOpen ? (
                <div className="side-sub" id={listId}>
                  {items.map(row)}
                  {more.length ? (
                    <NavMore id={`side-more-${hub.id}`} label={tt(...MORE_LABEL)} current={more.some(isCur)} className="side-more" listClass="side-more-list">
                      {more.map(row)}
                    </NavMore>
                  ) : null}
                </div>
              ) : null}
            </div>
          );
        })}
        {adminEntry ? <div className="side-group side-console">{row(adminEntry)}</div> : null}
      </nav>
      <div className="side-foot">
        <button type="button" className="side-me" onClick={() => go('profile')} title={mini ? name : undefined}>
          <span className="side-avatar" aria-hidden="true">{initial}</span>
          <span className="side-label side-me-txt"><b>{name}</b><span>{S.profile.course ? tt(`${S.profile.course}-курс`, `${S.profile.course} курс`) : tt('Профиль', 'Профиль')}</span></span>
        </button>
        {onSignIn ? <button type="button" className="btn ghost side-signin" onClick={onSignIn} title={mini ? tt('Кіру', 'Вход') : undefined}><Icon n="user" s={18} /><span className="side-label">{tt('Кіру', 'Вход')}</span></button> : null}
      </div>
    </div>
  );
}
