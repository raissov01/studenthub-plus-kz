'use client';
/* «Барлық бөлімдер»: every module in the five tabs' groups (lib/nav.ts), as a side drawer. The tab bar and the hub
   pages are the main way around; this drawer opens only on request (window event OPEN_MENU, e.g. from a home tile). */
import { useEffect, useRef } from 'react';
import { useApp } from '@/components/app';
import { Logo } from '@/components/Logo';
import { Icon } from '@/components/ui';
import { openModule, useNavCtx, useSectionData } from '@/components/views/hub';

export { useSectionData };
import { HUBS, MORE_LABEL, hubMenu, moduleCount, type Hub, type NavModule } from '@/lib/nav';
import { NavMore } from '@/components/NavMore';
import { useIsCurrent } from '@/components/nav-current';
import Link from 'next/link';
import { usePathname } from 'next/navigation';
import { viewOfPath } from '@/lib/routes';
import type { IconName } from '@/lib/types';

export const OPEN_MENU = 'studenthub:menu';
export const openMenu = () => window.dispatchEvent(new Event(OPEN_MENU));

export type Item = [string, IconName, string];

/** the tab groups with their shown modules (Басты has none): the primary list and the «Тағы» group; shared by this
    drawer and the laptop sidebar */
export function useNavGroups(): { hub: Hub; items: NavModule[]; more: NavModule[] }[] {
  const ctx = useNavCtx();
  return HUBS.filter(h => h.id !== 'home').map(hub => { const m = hubMenu(hub.id, ctx); return { hub, items: m.primary, more: m.more }; });
}

/** «Басқару панелі»: shown apart at the bottom, only to an account with a console */
export function useConsoleEntry(): NavModule | undefined {
  const ctx = useNavCtx();
  return hubMenu('profile', ctx).console[0];
}

export function NavDrawer({ open, onClose }: { open: boolean; onClose: () => void }) {
  const app = useApp();
  const { tt } = app;
  const groups = useNavGroups();
  const adminEntry = useConsoleEntry();
  const isCur = useIsCurrent(viewOfPath(usePathname()) ?? 'home');
  const ctx = useNavCtx();
  const panel = useRef<HTMLDivElement>(null);
  const opener = useRef<Element | null>(null);

  // focus moves into the menu and back to whatever opened it; Escape closes
  useEffect(() => {
    if (!open) return;
    opener.current = document.activeElement;
    panel.current?.querySelector<HTMLElement>('button')?.focus();
    const on = (e: KeyboardEvent) => { if (e.key === 'Escape') onClose(); };
    window.addEventListener('keydown', on);
    document.body.style.overflow = 'hidden';
    return () => {
      window.removeEventListener('keydown', on);
      document.body.style.overflow = '';
      (opener.current as HTMLElement | null)?.focus?.();
    };
  }, [open, onClose]);

  if (!open) return null;
  return (
    <div className="drawer-back" onClick={e => { if (e.target === e.currentTarget) onClose(); }}>
      <div className="drawer" ref={panel} role="dialog" aria-modal="true" aria-label={tt('Барлық бөлімдер', 'Все разделы')} id="nav-drawer">
        <div className="drawer-head">
          <span className="brand"><Logo />SIVA</span>
          <button className="icon-btn" type="button" onClick={onClose} aria-label={tt('Жабу', 'Закрыть')}><Icon n="x" s={22} /></button>
        </div>
        <nav aria-label={tt('Бөлімдер', 'Разделы')}>
          {groups.map(({ hub, items, more }) => {
            const row = (x: NavModule) => (
              <button key={x.id} type="button" className="drawer-item" onClick={() => { onClose(); openModule(app, x); }}>
                <Icon n={x.icon} s={20} />
                <span className="drawer-label"><span>{tt(...x.label)}</span></span>
                {(n => (n ? <span className="drawer-count num" aria-hidden="true">{n}</span> : null))(moduleCount(x, ctx))}
              </button>
            );
            return (
              <section key={hub.id} className="drawer-group">
                <h2 className="drawer-title">{tt(...hub.label)}</h2>
                {items.map(row)}
                {more.length ? <NavMore id={`drawer-more-${hub.id}`} label={tt(...MORE_LABEL)} current={more.some(isCur)} className="drawer-more">{more.map(row)}</NavMore> : null}
              </section>
            );
          })}
          {adminEntry ? (
            <section className="drawer-group drawer-console">
              <button type="button" className="drawer-item" onClick={() => { onClose(); openModule(app, adminEntry); }}>
                <Icon n={adminEntry.icon} s={20} />
                <span className="drawer-label"><span>{tt(...adminEntry.label)}</span></span>
              </button>
            </section>
          ) : null}
          <section className="drawer-group drawer-console">
            <Link href="/welcome" className="drawer-item" onClick={onClose}>
              <Icon n="spark" s={20} />
              <span className="drawer-label"><span>{tt('SIVA туралы', 'О SIVA')}</span></span>
            </Link>
          </section>
        </nav>
      </div>
    </div>
  );
}
