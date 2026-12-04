'use client';
/* Page frame: sticky header (on a tab: search field / bell / avatar; elsewhere: back / title), the screen, the four-tab bar
   (Бүгін · Оқу · ЖИ · Барлығы; the profile is the header avatar), the bottom sheet and the toast.
   Screens render only after hydration: they depend on the device's data, date and clock, which the server cannot know. */
import { Suspense, useCallback, useEffect, useId, useRef, useState, type KeyboardEvent as ReactKeyboardEvent, type ReactNode } from 'react';
import { usePathname, useRouter, useSearchParams } from 'next/navigation';
import { SheetScope, useApp } from '@/components/app';
import { Logo } from '@/components/Logo';
import { Boot } from '@/components/Boot';
import { SideNav } from '@/components/SideNav';
import { useDesktop } from '@/lib/desktop';
import { ConsentSheet, SignInSheet } from '@/components/views/account';
import { Icon } from '@/components/ui';
import { Onboarding } from '@/components/views/profile';
import { hasAccount } from '@/components/views/common';
import { useInboxPoll } from '@/components/views/inbox';
import { onSessionEnded, useAccount } from '@/lib/account';
import { usePlatonusProfileFill } from '@/lib/platonus-fill';
import { badgeText } from '@/lib/inbox';
import { NetBanner, SessionBar, UpdateBar } from '@/components/Pwa';
import { InstallHint } from '@/components/InstallHint';
import { unreadCount } from '@/lib/domain';
import { IC, type IconName } from '@/lib/icons';
import { CHECKIN_KEY } from '@/lib/events';
import { isKnownPath, parseView, ROOTS, viewOfLegacyHash, viewOfPath } from '@/lib/routes';
import { moduleOfView, moduleTab, tabOfView, TABS } from '@/lib/nav';
import { noteRecent } from '@/components/pins';
import { useGuestXp } from '@/components/views/guestxp';
import { screenMeta, sectionTabTitle } from '@/lib/screens';
import { getState, useHydrated } from '@/lib/store';
import { useTelegram } from '@/lib/telegram';
import { initialOf } from '@/lib/format';

/** the header title: the screen's, or the active sub-tab's on a section (useSearchParams needs its own Suspense) */
function SectionTabTitle({ v, base, onTitle }: { v: string; base: string; onTitle: (t: string) => void }) {
  const { I } = useApp();
  const t = sectionTabTitle(v, useSearchParams().get('t'), { I }) || base;
  useEffect(() => { onTitle(t === base ? '' : t); return () => onTitle(''); }, [t, base, onTitle]);
  return <>{t}</>;
}

export function Shell({ children }: { children: ReactNode }) {
  const app = useApp();
  const { S, ui, I, L, tt, go, back, sheet, toastMsg, closeSheet, content, openSheet, setActiveTab, fromOf, setUi } = app;
  const hydrated = useHydrated();
  const tg = useTelegram();
  const pathname = usePathname();
  const routed = viewOfPath(pathname);
  // an unknown path shows the 404 screen: the header and the tab title say so instead of «Бүгін»
  const v = routed ?? (isKnownPath(pathname) ? 'home' : 'notfound');
  const meta = screenMeta(v, { I, S, ui });
  const name = meta.name;
  // a section opened on a sub-tab (/internships?t=grants) is titled by the tab; set by <SectionTabTitle> below
  const [tabTitle, setTabTitle] = useState('');
  const title = tabTitle || meta.title;
  // the five tabs (lib/nav.ts) have no back button; everything else has one
  const root = ROOTS.includes(name);

  // the tab that lights up: the tab itself; a module's own tab (timetable -> Оқу); a shared screen (a job, a search,
  // an AI tool) stays under the tab the student came from, else its usual tab
  const from = hydrated ? fromOf(pathname) : '';
  const tabRoot = root ? name : moduleTab(name) || (ROOTS.includes(from) && from) || tabOfView(name) || '';
  useEffect(() => { setActiveTab(tabRoot); }, [tabRoot, setActiveTab]);
  // «Соңғы ашылғандар» of «Барлығы»: every module screen opened, however it was reached (a tile, search, a link)
  useEffect(() => {
    if (!hydrated) return;
    const x = moduleOfView(v);
    if (x) noteRecent(x.id);
  }, [hydrated, v]);

  // the five tabs (and search) are fetched ahead, so a tap shows the next screen (or its loading state) at once
  const router = useRouter();
  useEffect(() => {
    if (!hydrated) return;
    const id = setTimeout(() => { ['/', '/learn', '/ai', '/all', '/profile', '/search'].forEach(h => router.prefetch(h)); }, 1500);
    return () => clearTimeout(id);
  }, [hydrated, router]);

  // old #/job/j1 links land on the real path (on load, and if such a link is followed inside the page)
  useEffect(() => {
    const redirect = () => {
      if (/^#tgWebApp/.test(window.location.hash)) return; // Telegram's launch parameters, not an old link
      // QR check-in link outside Telegram: SITE_URL/#/checkin?t=ci_… (the token rides along to /checkin)
      const ci = /^#\/?checkin\?(?:.*&)?t=(ci_[A-Za-z0-9_-]+)/.exec(window.location.hash);
      if (ci) { try { window.sessionStorage.setItem(CHECKIN_KEY, ci[1]); } catch { /* ignore */ } }
      const hv = viewOfLegacyHash(window.location.hash);
      if (hv) go(hv, { replace: true });
    };
    redirect();
    window.addEventListener('hashchange', redirect);
    return () => window.removeEventListener('hashchange', redirect);
  }, [go]);

  // language, theme and tab title follow the state
  // inside Telegram the theme follows Telegram (features/telegram applies it)
  useEffect(() => {
    const r = document.documentElement;
    r.lang = S.lang;
    if (tg.app) return;
    if (S.theme === 'light' || S.theme === 'dark') r.setAttribute('data-theme', S.theme);
    else r.removeAttribute('data-theme');
  }, [S.lang, S.theme, tg.app]);
  useEffect(() => {
    // the prerendered <title> is Kazakh and Next may put it back after hydration (streamed metadata): keep ours
    // a vacancy or an opportunity names the tab (history, bookmarks, sharing), the header keeps the generic «Мүмкіндік»
    const [n, id] = parseView(v);
    const item = n === 'opp' ? content.opportunities.find(x => x.id === id) : n === 'job' ? content.jobs.find(x => x.id === id) : undefined;
    const base = name === 'home' ? 'SIVA' : `${item ? L(item.title) : title} — SIVA`;
    // a screen may own the tab title for a while (the focus timer shows the time left): data-title-override on <html>
    const apply = () => { const want = document.documentElement.dataset.titleOverride || base; if (document.title !== want) document.title = want; };
    apply();
    const watch = new MutationObserver(apply);
    watch.observe(document.head, { subtree: true, childList: true, characterData: true });
    return () => watch.disconnect();
  }, [name, title, v, content, L]);

  // the header title is the page's <h1>, unless the screen has its own (a job, an event, a club…): one h1 per page
  const [pageH1, setPageH1] = useState(false);
  useEffect(() => {
    const m = document.getElementById('main');
    if (!m) return;
    const on = () => setPageH1(!!m.querySelector('h1'));
    on();
    const watch = new MutationObserver(on);
    watch.observe(m, { subtree: true, childList: true });
    return () => watch.disconnect();
  }, []);

  // header border once the page scrolls
  const [scrolled, setScrolled] = useState(false);
  useEffect(() => {
    const on = () => setScrolled(window.scrollY > 4);
    on();
    window.addEventListener('scroll', on, { passive: true });
    return () => window.removeEventListener('scroll', on);
  }, []);

  // first visit: the onboarding sheet, only on the home screen (never over a deep link) and only once a load;
  // it can be closed or put off («Кейінірек»), and that counts as seen, so it never comes back on its own
  // a Platonus-linked student is not asked what the server already knows: the fill marks the device onboarded first
  usePlatonusProfileFill();
  const asked = useRef(false);
  const accLoaded = useAccount().loaded;
  useEffect(() => {
    if (!hydrated || S.onboarded || asked.current || name !== 'home' || !routed) return;
    // wait for the account answer (at most 2.5 s) before deciding the sheet is needed
    const id = setTimeout(() => { asked.current = true; if (!getState().onboarded && !document.querySelector('.sheet')) openSheet(<Onboarding />); }, accLoaded ? 300 : 2500);
    return () => clearTimeout(id);
    // later resets open it themselves
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [hydrated, name, routed, accLoaded, S.onboarded]);

  // laptop: «/» focuses the screen's search box (or opens «Іздеу»), like most web apps
  const desktop = useDesktop();
  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      // ⌘K / Ctrl+K: «Іздеу» from anywhere (its «Бөлімдер» results reach every module), even from a text field
      if ((e.metaKey || e.ctrlKey) && !e.altKey && !e.shiftKey && e.key.toLowerCase() === 'k' && !sheet) {
        e.preventDefault();
        const box = document.querySelector<HTMLInputElement>('#sq');
        if (box) { box.focus(); box.select(); return; }
        setUi({ sqFocus: true });
        go('search');
        return;
      }
      if (e.key !== '/' || e.metaKey || e.ctrlKey || e.altKey || sheet) return;
      const t = e.target as HTMLElement | null;
      if (t && (t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName))) return;
      const box = document.querySelector<HTMLInputElement>('#sq, #hq');
      e.preventDefault();
      if (box?.id === 'sq') { box.focus(); return; }
      setUi({ sqFocus: true });
      go('search');
    };
    window.addEventListener('keydown', on);
    return () => window.removeEventListener('keydown', on);
  }, [sheet, go, setUi]);

  // «sign in again» after a session ended: a layer over the page and over any open sheet, so nothing typed is lost
  const [relogin, setRelogin] = useState<ReactNode>(null);
  const closeRelogin = useCallback(() => setRelogin(null), []);
  useEffect(() => onSessionEnded(() => setRelogin(<SignInSheet />)), []);

  // Escape closes a sheet (the sign-in layer first)
  useEffect(() => {
    if (!sheet && !relogin) return;
    const on = (e: KeyboardEvent) => { if (e.key === 'Escape') { if (relogin) closeRelogin(); else closeSheet(); } };
    window.addEventListener('keydown', on);
    return () => window.removeEventListener('keydown', on);
  }, [sheet, closeSheet, relogin, closeRelogin]);

  // badge: the device's own unread notices + the account inbox (GET /api/me inboxUnread), kept fresh by the poll
  const acc = useAccount();
  useInboxPoll();
  const unread = hydrated ? unreadCount(S, I, content) + (hasAccount(acc) ? acc.inboxUnread : 0) : 0;
  const badge = badgeText(unread);
  // guest XP on this device, claimed into the account once after sign-in (lib/guestxp.ts)
  useGuestXp();
  // the four tabs (lib/nav.ts TABS); notifications open from the header bell, the profile from the avatar
  const tabs: [string, IconName, string][] = TABS.map(h => [h.id, h.icon, tt(...h.label)]);

  return (
    <>
      <a className="skip-link" href="#main" onClick={e => { e.preventDefault(); document.getElementById('main')?.focus(); }}>{tt('Негізгі мазмұнға өту', 'Перейти к содержимому')}</a>
      <header className={`top${scrolled ? ' scrolled' : ''}${root ? ' is-root' : ''}`} id="top">
        <div className="top-row">
          <button className="icon-btn" id="back" type="button" onClick={back} aria-label={tt('Артқа', 'Назад')} hidden={root || !!tg.app}>
            <Icon n="back" s={24} />
          </button>
          {(() => {
            const Title = pageH1 ? 'div' : 'h1';
            // a tab on a phone: the header is a search field (the page keeps its name for screen readers); «Барлығы» has
            // its own service search, so it keeps its title instead of a second field
            const field = root && !desktop && name !== 'all';
            return (
              <>
                <Title className={field ? 'top-title sr-only' : 'top-title'} id="title">
                  {name === 'home'
                    ? hydrated ? tt('Бүгін', 'Сегодня') : <span className="brand"><Logo />SIVA</span>
                    : <Suspense fallback={meta.title}><SectionTabTitle v={v} base={meta.title} onTitle={setTabTitle} /></Suspense>}
                </Title>
                {field ? (
                  <button type="button" className="top-search" id="topSearch" onClick={() => { setUi({ sqFocus: true }); go('search'); }}>
                    <Icon n="search" s={18} /><span>{tt('Не іздеп жатырсыз?', 'Что ищете?')}</span>
                  </button>
                ) : null}
              </>
            );
          })()}
          {/* the bell: unread personal notifications only; on every tab, and on every screen of a laptop */}
          <button className="icon-btn" id="mine-btn" type="button" hidden={!root && !desktop}
            onClick={() => go('notif')}
            aria-label={badge ? tt(`Хабарламалар, ${unread} оқылмаған`, `Уведомления, ${unread} непрочитанных`) : tt('Хабарламалар', 'Уведомления')}>
            <svg viewBox="0 0 24 24" width="23" height="23" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"
              dangerouslySetInnerHTML={{ __html: IC.bell }} />
            <span className="count" id="mine-count" aria-hidden="true" hidden={!badge}>{badge}</span>
          </button>
          {/* «Мен»: the profile hub, behind a round avatar (the photo, else the initial) */}
          <button className="top-avatar" id="me-btn" type="button" hidden={!root && !desktop} onClick={() => go('profile')}
            aria-current={name === 'profile' ? 'page' : undefined} aria-label={tt('Профиль', 'Профиль')}>
            {/* eslint-disable-next-line @next/next/no-img-element -- a local data: URL from this device */}
            {hydrated && S.photo ? <img src={S.photo} alt="" /> : <span aria-hidden="true">{hydrated ? initialOf(S.profile.name || acc.user?.name || '', tt('Студент', 'Студент')) : ''}</span>}
          </button>
        </div>
      </header>
      <aside className="sidenav" aria-label={tt('Бөлімдер', 'Разделы')}>
        {hydrated && desktop ? (
          <SideNav v={v} tabRoot={tabRoot}
            onSignIn={acc.loaded && !hasAccount(acc) ? () => openSheet(acc.user ? <ConsentSheet /> : <SignInSheet />) : undefined} />
        ) : null}
      </aside>
      <main id="main" tabIndex={-1} data-screen={name} className={/^\/quiz\/[^/]+\/host$/.test(pathname) ? 'quiz-host-main' : undefined}>{hydrated ? <><InstallHint /><NetBanner /><SessionBar onSignIn={() => setRelogin(<SignInSheet />)} />{children}</> : null}</main>
      {hydrated ? <Boot root={root} /> : null}
      <nav className="tabbar" aria-label={tt('Негізгі мәзір', 'Главное меню')}>
        <div className="tabbar-in">
          {tabs.map(([k, i, l]) => (
            <button key={k} className={k === 'ai' ? 'tab tab-ai' : 'tab'} type="button" id={`tab-${k}`} aria-current={k === tabRoot ? (k === name ? 'page' : 'true') : undefined} onClick={() => go(k)}>
              <span className="pill"><Icon n={i} s={22} /></span><span>{l}</span>
            </button>
          ))}
        </div>
      </nav>
      {sheet ? <SheetDialog onClose={closeSheet} closeLabel={tt('Жабу', 'Закрыть')} fallbackLabel={tt('Терезе', 'Окно')}>{sheet}</SheetDialog> : null}
      {relogin ? (
        <SheetScope openSheet={setRelogin} closeSheet={closeRelogin}>
          <SheetDialog layer onClose={closeRelogin} closeLabel={tt('Жабу', 'Закрыть')} fallbackLabel={tt('Терезе', 'Окно')}>{relogin}</SheetDialog>
        </SheetScope>
      ) : null}
      <UpdateBar />
      {toastMsg ? (
        <div className={`toast${toastMsg.action ? ' toast-act' : ''}`} role="status" key={toastMsg.key}>
          <span>{toastMsg.text}</span>
          {toastMsg.action ? <button type="button" className="toast-btn" onClick={toastMsg.action.run}>{toastMsg.action.label}</button> : null}
        </div>
      ) : null}
    </>
  );
}

const CLOSE_NAMES = new Set(['Жабу', 'Закрыть', 'Close']);
const FOCUSABLE = 'a[href], button:not([disabled]), input:not([disabled]):not([type="hidden"]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])';

/** the bottom sheet (a centred dialog on a laptop): named by its first heading, focus moves in on open, stays inside
    while it is open (Tab wraps) and goes back to whatever opened it on close; a 44px close button in the corner */
function SheetDialog({ children, onClose, closeLabel, fallbackLabel, layer }: { children: ReactNode; onClose: () => void; closeLabel: string; fallbackLabel: string; layer?: boolean }) {
  const uid = useId();
  const box = useRef<HTMLDivElement>(null);
  const [labelId, setLabelId] = useState<string | undefined>(undefined);
  const [ownClose, setOwnClose] = useState(false);
  // focus in once, back out on unmount
  useEffect(() => {
    const opener = document.activeElement as HTMLElement | null;
    const el = box.current;
    if (el) {
      const first = [...el.querySelectorAll<HTMLElement>(FOCUSABLE)].find(x => !x.classList.contains('sheet-x') && x.offsetParent !== null);
      (first && !/^(INPUT|TEXTAREA|SELECT)$/.test(first.tagName) ? first : el).focus({ preventScroll: true });
    }
    return () => { if (opener && document.contains(opener)) opener.focus({ preventScroll: true }); };
  }, []);
  // the accessible name follows the content (sheets replace each other in place)
  useEffect(() => {
    // a sheet that has its own «Жабу» button keeps it; the corner one would only repeat it
    const own = [...(box.current?.querySelectorAll<HTMLElement>('button:not(.sheet-x)') ?? [])]
      .some(b => CLOSE_NAMES.has((b.getAttribute('aria-label') || b.textContent || '').trim()));
    setOwnClose(own);
    const h = box.current?.querySelector<HTMLElement>('h1, h2, h3');
    if (!h) { setLabelId(undefined); return; }
    if (!h.id) h.id = `${uid}-title`;
    setLabelId(h.id);
  }, [children]);
  const onKey = (e: ReactKeyboardEvent<HTMLDivElement>) => {
    if (e.key !== 'Tab' || !box.current) return;
    const items = [...box.current.querySelectorAll<HTMLElement>(FOCUSABLE)].filter(x => x.offsetParent !== null);
    if (!items.length) return;
    const first = items[0], last = items[items.length - 1];
    if (e.shiftKey && (document.activeElement === first || document.activeElement === box.current)) { e.preventDefault(); last.focus(); }
    else if (!e.shiftKey && document.activeElement === last) { e.preventDefault(); first.focus(); }
  };
  return (
    <div className={layer ? 'sheet-back sheet-layer' : 'sheet-back'} onClick={e => { if (e.target === e.currentTarget) onClose(); }}>
      <div className="sheet" role="dialog" aria-modal="true" aria-labelledby={labelId} aria-label={labelId ? undefined : fallbackLabel}
        ref={box} tabIndex={-1} onKeyDown={onKey}>
        <div className="grab"></div>
        {ownClose ? null : <button type="button" className="icon-btn sheet-x" onClick={onClose} aria-label={closeLabel}><Icon n="x" s={22} /></button>}
        {children}
      </div>
    </div>
  );
}
