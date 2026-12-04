'use client';
/* The frame of every /admin screen. On a phone it is just the screen (the console home's cards are the menu). From
   1024px it adds a left section list for the person's own rights and Ctrl+K / ⌘K to jump to a section. The list
   is built from the account alone (role, scopes), so it makes no request; the server still checks each screen. */
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { useApp } from '@/components/app';
import { Icon } from '@/components/ui';
import { useFeature } from '@/components/views/common';
import { canScope, useAccount } from '@/lib/account';
import type { IconName } from '@/lib/icons';
import { setAdmNav } from '@/lib/desktop';
import { NavMore } from '@/components/NavMore';

type Item = { view: string; icon: IconName; label: string };

/** the section list: the primary entries (each only for the person who has the right), then the rest in groups that
    are collapsed by default (the group of the current page opens by itself) */
function useNav(): { primary: Item[]; groups: [string, string, Item[]][] } {
  const { tt } = useApp();
  const acc = useAccount();
  const f = {
    cafe: useFeature('cafe'), print: useFeature('print'), clubs: useFeature('clubs'), coworking: useFeature('coworking'), feeds: useFeature('feeds'), market: useFeature('market'),
    verify: useFeature('verify'), social: useFeature('social_feed'), katu: useFeature('katu_timetable'), docreq: useFeature('docreq'), dean: useFeature('deandash'), points: useFeature('points'), b2b: useFeature('b2b'), amb: useFeature('ambassador'), mentors: useFeature('mentors'),
  };
  const surveys = useFeature('surveys'), feedback = useFeature('feedback'), wellbeing = useFeature('wellbeing');
  const voice = surveys || feedback || wellbeing;
  const u = acc.user;
  const admin = u?.role === 'admin', mod = canScope(u, 'moderator');
  const staff = admin || u?.role === 'university_staff';
  const primary: Item[] = [{ view: 'admin', icon: 'home', label: admin ? tt('Шолу', 'Обзор') : tt('Менің панельдерім', 'Мои панели') }];
  if (mod) primary.push({ view: 'admin:queue', icon: 'check', label: tt('Модерация кезегі', 'Очередь модерации') });
  if (mod && f.feeds) primary.push({ view: 'admin:feeds', icon: 'spark', label: tt('Мүмкіндіктер ағыны', 'Лента возможностей') });
  if (mod) primary.push(
    { view: 'admin:reports', icon: 'bell', label: tt('Шағымдар', 'Жалобы') },
    { view: 'admin:content', icon: 'file', label: tt('Контент', 'Контент') },
  );
  if (admin) primary.push({ view: 'admin:users', icon: 'user', label: tt('Қолданушылар', 'Пользователи') });
  const groups: [string, string, Item[]][] = [];
  const put = (key: string, title: string, list: Item[]) => { if (list.length) groups.push([key, title, list]); };
  put('manage', tt('Басқару', 'Управление'), [
    ...(admin ? [
      { view: 'admin:roles', icon: 'shield' as IconName, label: tt('Рөлдер мен құқықтар', 'Роли и права') },
      { view: 'admin:audit', icon: 'clock' as IconName, label: tt('Әрекеттер журналы', 'Журнал действий') },
      { view: 'admin:exports', icon: 'doc' as IconName, label: tt('CSV экспорт', 'Экспорт CSV') },
      { view: 'admin:health', icon: 'bolt' as IconName, label: tt('Денсаулық', 'Состояние системы') },
      ...(f.katu ? [{ view: 'admin:timetable', icon: 'timetable' as IconName, label: tt('ҚАТУ ресми кестесі', 'Официальное расписание КАТУ') }] : []),
    ] : []),
    ...(f.verify && staff ? [{ view: 'admin:verify', icon: 'shield' as IconName, label: tt('Студент мәртебесін растау', 'Подтверждение статуса студента') }] : []),
    ...(f.dean && staff ? [{ view: 'admin:university', icon: 'chart' as IconName, label: tt('Университет көрсеткіштері', 'Показатели университета') }] : []),
    ...(f.docreq && staff ? [{ view: 'admin:docs', icon: 'file' as IconName, label: tt('Анықтама өтініштері', 'Заявки на справки') }] : []),
  ]);
  put('moderation', tt('Модерация', 'Модерация'), mod ? [
    ...(admin ? [] : [{ view: 'admin:moderation', icon: 'shield' as IconName, label: tt('Жұмыс орны', 'Рабочее место') }]),
    ...(f.market ? [{ view: 'admin:market', icon: 'gift' as IconName, label: tt('Тегін заттар', 'Отдам даром') }] : []),
    ...(admin && f.social ? [{ view: 'admin:appeals', icon: 'flag' as IconName, label: tt('Ағын апелляциялары', 'Апелляции ленты') }] : []),
  ] : []);
  put('sections', tt('Бөлімдер', 'Разделы'), admin ? [
    ...(voice ? [{ view: 'admin:voice', icon: 'chat' as IconName, label: tt('Студент дауысы', 'Голос студентов') }] : []),
    ...(f.cafe ? [{ view: 'admin:cafe', icon: 'cup' as IconName, label: tt('Кофеханалар', 'Кофейни') }] : []),
    ...(f.print ? [{ view: 'admin:print', icon: 'file' as IconName, label: tt('Полиграфиялар', 'Полиграфии') }] : []),
    ...(f.clubs ? [{ view: 'admin:clubs', icon: 'user' as IconName, label: tt('Клубтар', 'Клубы') }] : []),
    ...(f.coworking ? [{ view: 'admin:coworking', icon: 'building' as IconName, label: tt('Коворкингтер', 'Коворкинги') }] : []),
    ...(f.b2b ? [{ view: 'admin:employers', icon: 'briefcase' as IconName, label: tt('Жұмыс берушілер', 'Работодатели') },
      { view: 'admin:staff', icon: 'cap' as IconName, label: tt('Университет қызметкерлері', 'Сотрудники университетов') }] : []),
    ...(f.amb ? [{ view: 'admin:ambassadors', icon: 'award' as IconName, label: tt('Амбассадорлар', 'Амбассадоры') }] : []),
    ...(f.mentors ? [{ view: 'admin:mentors', icon: 'cap' as IconName, label: tt('Менторларды жұптау', 'Подбор менторов') }] : []),
    ...(f.points ? [{ view: 'admin:points', icon: 'trophy' as IconName, label: tt('Ұпайлар мен сыйлықтар', 'Баллы и награды') }] : []),
  ] : []);
  return { primary, groups };
}

/** Ctrl+K / ⌘K: type a section name, Enter to open */
function Palette({ items, onClose }: { items: Item[]; onClose: () => void }) {
  const { tt, go } = useApp();
  const [q, setQ] = useState('');
  const [i, setI] = useState(0);
  const list = useMemo(() => items.filter(x => x.label.toLowerCase().includes(q.trim().toLowerCase())), [items, q]);
  const pick = (x: Item | undefined) => { if (x) { onClose(); go(x.view); } };
  return (
    <div className="adm-palette-back" onClick={e => { if (e.target === e.currentTarget) onClose(); }}>
      <div className="adm-palette" role="dialog" aria-modal="true" aria-label={tt('Бөлімге өту', 'Перейти к разделу')}>
        <input className="input" autoFocus aria-label={tt('Бөлім атауы', 'Название раздела')} placeholder={tt('Бөлім атауы…', 'Название раздела…')} value={q}
          onChange={e => { setQ(e.target.value); setI(0); }}
          onKeyDown={e => {
            if (e.key === 'Escape') onClose();
            else if (e.key === 'ArrowDown') { e.preventDefault(); setI(n => Math.min(n + 1, list.length - 1)); }
            else if (e.key === 'ArrowUp') { e.preventDefault(); setI(n => Math.max(n - 1, 0)); }
            else if (e.key === 'Enter') { e.preventDefault(); pick(list[i]); }
          }} />
        <ul role="listbox" aria-label={tt('Бөлімдер', 'Разделы')}>
          {list.map((x, n) => (
            <li key={x.view} role="option" aria-selected={n === i}>
              <button type="button" onClick={() => pick(x)} onMouseEnter={() => setI(n)}><Icon n={x.icon} s={18} /> {x.label}</button>
            </li>
          ))}
          {!list.length ? <li className="small muted">{tt('Табылмады', 'Не найдено')}</li> : null}
        </ul>
        <p className="tiny muted">↑ ↓ · Enter · Esc</p>
      </div>
    </div>
  );
}

export function AdminLayout({ view, children }: { view: string; children: ReactNode }) {
  const { tt, go } = useApp();
  const acc = useAccount();
  const { primary, groups } = useNav();
  const [palette, setPalette] = useState(false);
  const items = [...primary, ...groups.flatMap(([, , x]) => x)];
  const signed = !!acc.user;
  const open = useRef(setPalette);
  useEffect(() => {
    if (!signed) return;
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k' && window.matchMedia('(min-width: 1024px)').matches) { e.preventDefault(); e.stopPropagation(); open.current(p => !p); }
    };
    // capture phase: on the console this palette owns Ctrl/⌘K, the app-wide «Іздеу» shortcut (Shell) never sees it
    window.addEventListener('keydown', onKey, true);
    return () => window.removeEventListener('keydown', onKey, true);
  }, [signed]);
  const base = view.replace(/\?.*$/, '');
  const showNav = signed && items.length > 1;
  const navItem = (x: Item) => (
    <button key={x.view} type="button" className="adm-nav-item" aria-current={base === x.view ? 'page' : undefined} onClick={() => go(x.view)}>
      <Icon n={x.icon} s={18} /> <span>{x.label}</span>
    </button>
  );
  useEffect(() => { setAdmNav(showNav); return () => setAdmNav(false); }, [showNav]);
  return (
    <div className="adm-layout">
      {showNav ? (
        <nav className="adm-nav" aria-label={tt('Басқару бөлімдері', 'Разделы управления')}>
          <button className="adm-k" type="button" onClick={() => setPalette(true)}><Icon n="search" s={16} /> {tt('Бөлімге өту', 'Перейти к разделу')} <kbd>Ctrl K</kbd></button>
          <div className="adm-nav-group">
            {primary.map(navItem)}
          </div>
          {groups.map(([key, title, list]) => (
            <NavMore key={key} id={`adm-${key}`} label={title} current={list.some(x => x.view === base)} className="adm-nav-group adm-more">
              {list.map(navItem)}
            </NavMore>
          ))}
        </nav>
      ) : null}
      <div className="adm-main">{children}</div>
      {palette ? <Palette items={items} onClose={() => setPalette(false)} /> : null}
    </div>
  );
}
