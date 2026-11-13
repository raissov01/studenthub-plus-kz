'use client';
/* The hamburger menu: every section in four groups, so the home screen does not have to show them all.
   Opens from the header on the root screens and from the home «Барлығы» tile (window event OPEN_MENU). */
import { useEffect, useRef } from 'react';
import { useApp } from '@/components/app';
import { Logo } from '@/components/Logo';
import { Icon } from '@/components/ui';
import { useConfig } from '@/lib/config';
import { useAccount } from '@/lib/account';
import { liveTabs, SECTIONS, sectionCount, sectionOfView, sectionShown, type SectionData, type SectionId } from '@/lib/sections';
import type { IconName } from '@/lib/types';

export const OPEN_MENU = 'studenthub:menu';
export const openMenu = () => window.dispatchEvent(new Event(OPEN_MENU));

/** destination view, icon, label and (sections) how many items it holds */
export type Item = [string, IconName, string, number?];
const SECTION_MENU: [SectionId, IconName][] = [['jobs', 'briefcase'], ['intern', 'globe'], ['events', 'ticket'], ['courses', 'course'], ['deals', 'tag']];

/** what the section counts are taken from: the feed and the switches (lib/sections.ts SectionData) */
export function useSectionData(): SectionData {
  const { content } = useApp();
  const cfg = useConfig();
  return {
    jobs: content.jobs, opportunities: content.opportunities, events: content.events ?? [], discounts: content.discounts,
    clubs: !!(cfg.features as Partial<Record<string, boolean>>).clubs, market: !!cfg.features.market,
    loading: content.source === 'loading',
  };
}

/** the menu's groups of destinations, shared by the phone menu and the laptop sidebar (components/SideNav.tsx).
    An Opportunities section with nothing in it (no jobs, no discounts today) is left out; the others carry their count. */
export function useNavGroups(): [string, Item[]][] {
  const { tt } = useApp();
  const cfg = useConfig();
  const data = useSectionData();
  const acc = useAccount();
  const role = acc.user?.role;
  const hasConsole = !!acc.user && (role === 'admin' || !!acc.console || !!acc.user.scopes?.length);
  return [
    // the sections, each with its own sub-tabs (lib/sections.ts), listed under the name
    [tt('Мүмкіндіктер', 'Возможности'), SECTION_MENU.filter(([id]) => sectionShown(id, data)).map(([id, icon]): Item => {
      const n = data.loading ? null : sectionCount(id, data);
      return n ? [SECTIONS[id].view, icon, tt(...SECTIONS[id].label), n] : [SECTIONS[id].view, icon, tt(...SECTIONS[id].label)];
    })],
    [tt('Оқу', 'Учёба'), [
      ['materials', 'book', tt('Оқу материалдары', 'Учебные материалы')],
      ['ai', 'spark', tt('ЖИ көмекші', 'AI-помощник')],
      ...(cfg.features.quiz ? [['quiz', 'cards', tt('Квиздер', 'Квизы')] as Item] : []),
      ['roadmap', 'target', tt('Даму жоспары', 'План развития')],
      ['timetable', 'timetable', tt('Сабақ кестесі', 'Расписание занятий')],
      ...(cfg.features.courseqa ? [['qa', 'qa', tt('Сұрақ-жауап', 'Вопросы и ответы')] as Item] : []),
    ]],
    [tt('Университет', 'Университет'), [
      ['services', 'building', tt('Университет қызметтері', 'Услуги университета')],
      ['map', 'map', tt('Кампус картасы', 'Карта кампуса')],
      ...(cfg.features.cafe ? [['cafe', 'cup', tt('Кофехана', 'Кофейня')] as Item] : []),
      ...(cfg.features.print ? [['print', 'printer', tt('Полиграфия', 'Полиграфия')] as Item] : []),
      ...(cfg.features.lostfound ? [['lostfound', 'lostfound', tt('Табылған заттар', 'Бюро находок')] as Item] : []),
      ...(cfg.features.campus ? [['campus', 'users', tt('Кампус сұрақтары', 'Вопросы кампуса')] as Item] : []),
    ]],
    [tt('Менікі', 'Моё'), [
      ['saved', 'bookmark', tt('Сақталғандар', 'Сохранённое')],
      ['settings', 'gear', tt('Параметрлер', 'Параметры')],
      ...(cfg.features.feedback ? [['feedback', 'feedback', tt('Ұсыныс және шағым', 'Предложения и жалобы')] as Item] : []),
      ...(hasConsole ? [['admin', 'dashboard', tt('Басқару панелі', 'Панель управления')] as Item] : []),
    ]],
  ];
}

export function NavDrawer({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { tt, go } = useApp();
  const groups = useNavGroups();
  const data = useSectionData();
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
      <div className="drawer" ref={panel} role="dialog" aria-modal="true" aria-label={tt('Мәзір', 'Меню')} id="nav-drawer">
        <div className="drawer-head">
          <span className="brand"><Logo />SIVA</span>
          <button className="icon-btn" type="button" onClick={onClose} aria-label={tt('Жабу', 'Закрыть')}><Icon n="x" s={22} /></button>
        </div>
        <nav aria-label={tt('Бөлімдер', 'Разделы')}>
          {groups.map(([title, items]) => (
            <section key={title} className="drawer-group">
              <h2 className="drawer-title">{title}</h2>
              {items.map(([to, icon, label, count]) => {
                const [n, prm] = to.split(':');
                const sec = sectionOfView(n, prm ?? '');
                const tabs = sec ? liveTabs(sec, data) : [];
                const subId = 'dsub-' + to.replace(/\W/g, '-');
                return (
                  <button key={to} type="button" className="drawer-item" onClick={() => { onClose(); go(to); }} aria-describedby={tabs.length > 1 ? subId : undefined}>
                    <Icon n={icon} s={20} />
                    <span className="drawer-label"><span>{label}</span>
                      {tabs.length > 1 ? <span className="drawer-sub" id={subId} aria-hidden="true">{tabs.map(t => tt(...t.label)).join(' · ')}</span> : null}</span>
                    {count ? <span className="drawer-count num" aria-hidden="true">{count}</span> : null}
                  </button>
                );
              })}
            </section>
          ))}
        </nav>
      </div>
    </div>
  );
}
