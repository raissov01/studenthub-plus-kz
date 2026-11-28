'use client';
/* «Жүктеп алыңыз — интернетсіз де ашылады» (docs/PWA.md → «Орнату туралы белгі»): a small chip on top of the screen in
   a phone browser. Android Chrome: one tap opens the browser's own install dialog (beforeinstallprompt). iPhone / iPad:
   a sheet «Бөлісу → Басты экранға қосу». Telegram and other in-app browsers, where installing cannot work:
   «Браузерде ашыңыз». «×» hides it on this device; it comes back once after 14 days (lib/install-hint.ts). Nothing is
   asked or opened on its own: every step is a tap. */
import { useState, useSyncExternalStore, type ReactNode } from 'react';
import { useApp } from '@/components/app';
import { launchedFromTelegram, telegram } from '@/features/telegram/webapp';
import { dismiss, hintKind, HINT_KEY, parseDismissal } from '@/lib/install-hint';
import { isStandalone } from '@/lib/push';

interface InstallPromptEvent extends Event {
  prompt(): Promise<void>;
  userChoice: Promise<{ outcome: 'accepted' | 'dismissed' }>;
}

/* The browser fires beforeinstallprompt once, often before React has mounted: catch it as soon as this module loads. */
let deferred: InstallPromptEvent | null = null;
const listeners = new Set<() => void>();
const notify = () => listeners.forEach(l => l());
if (typeof window !== 'undefined') {
  window.addEventListener('beforeinstallprompt', e => {
    e.preventDefault(); // no mini-infobar: our chip asks only when the student taps it
    deferred = e as InstallPromptEvent;
    notify();
  });
  window.addEventListener('appinstalled', () => { deferred = null; remember(true); notify(); });
}
const noSub = () => () => {};
const subscribe = (l: () => void) => { listeners.add(l); return () => { listeners.delete(l); }; };

function readDismissal() {
  try { return parseDismissal(window.localStorage.getItem(HINT_KEY)); } catch { return null; }
}
/** «×» / the browser's dialog answered; `forever` after an install */
function remember(forever = false) {
  try {
    const d = dismiss(readDismissal(), Date.now());
    window.localStorage.setItem(HINT_KEY, JSON.stringify(forever ? { ...d, n: 2 } : d));
  } catch { /* storage blocked: the chip may show again next time */ }
}

const SHARE = 'M12 3v12M8 7l4-4 4 4M6 11H5a1 1 0 0 0-1 1v8a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1v-8a1 1 0 0 0-1-1h-1';
const DOWNLOAD = 'M12 4v11M7 10l5 5 5-5M5 20h14';
const PLUS = 'M12 5v14M5 12h14';

export function InstallHint() {
  const { tt, openSheet } = useApp();
  const canPrompt = useSyncExternalStore(subscribe, () => !!deferred, () => false);
  const [hidden, setHidden] = useState(false);
  // the static shell renders no chip; on the client the facts are read (the minute is enough for the 14 days)
  const now = useSyncExternalStore(noSub, () => Math.floor(Date.now() / 60_000) * 60_000, () => 0);
  const kind = now ? hintKind({
    ua: navigator.userAgent || '', touch: navigator.maxTouchPoints || 0,
    standalone: isStandalone(), telegram: launchedFromTelegram(), canPrompt,
  }, readDismissal(), now) : null;
  if (!kind || hidden) return null;

  const close = () => { remember(); setHidden(true); };
  const act = async () => {
    if (kind === 'android' && deferred) {
      const ev = deferred;
      deferred = null;
      try {
        await ev.prompt();
        const { outcome } = await ev.userChoice;
        remember(outcome === 'accepted');
      } catch { remember(); }
      setHidden(true);
      return;
    }
    if (kind === 'ios') { openSheet(<IosInstallSheet />); return; }
    const app = await telegram();
    const url = window.location.origin + window.location.pathname + window.location.search;
    if (app?.openLink) { app.openLink(url); return; }
    openSheet(<OpenInBrowserSheet url={url} />);
  };

  const text = kind === 'open-browser'
    ? tt('Браузерде ашыңыз — орнатуға болады', 'Откройте в браузере — можно установить')
    : tt('Жүктеп алыңыз — интернетсіз де ашылады', 'Установите — откроется и без интернета');
  return (
    <div className="install-chip" id="installHint" data-kind={kind}>
      <button type="button" className="install-chip-main" onClick={() => { void act(); }}>
        <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d={kind === 'ios' ? SHARE : DOWNLOAD} /></svg>
        <span>{text}</span>
      </button>
      <button type="button" className="install-chip-x" id="installHintClose" onClick={close} aria-label={tt('Жабу', 'Закрыть')}>
        <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" aria-hidden="true"><path d="M6 6l12 12M18 6 6 18" /></svg>
      </button>
    </div>
  );
}

function Step({ n, icon, children }: { n: number; icon?: string; children: ReactNode }) {
  return (
    <li className="install-step">
      <span className="install-step-n num" aria-hidden="true">{n}</span>
      <span className="install-step-t">{children}</span>
      {icon ? <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d={icon} /></svg> : null}
    </li>
  );
}

/** iPhone / iPad: Safari cannot install from a button, only from its share sheet */
export function IosInstallSheet() {
  const { tt, closeSheet } = useApp();
  return (
    <div className="install-sheet" id="iosInstall">
      <h2>{tt('Басты экранға қосу', 'Добавить на экран «Домой»')}</h2>
      <p className="small muted">{tt('SIVA қолданба сияқты ашылады: кесте, бағалар мен соңғы деректер интернетсіз де көрінеді.', 'SIVA откроется как приложение: расписание, оценки и последние данные видны и без интернета.')}</p>
      <ol className="install-steps">
        <Step n={1} icon={SHARE}>{tt('Төменгі панельде «Бөлісу» батырмасын басыңыз', 'Нажмите «Поделиться» на нижней панели')}</Step>
        <Step n={2} icon={PLUS}>{tt('«Басты экранға қосу» таңдаңыз', 'Выберите «На экран „Домой“»')}</Step>
        <Step n={3}>{tt('Оң жақ жоғарыдағы «Қосу» батырмасын басыңыз', 'Нажмите «Добавить» справа вверху')}</Step>
      </ol>
      <p className="note">{tt('Орнатқан соң сабақ пен жаңа баға туралы хабарлама қосуға болады (iOS 16.4 және жаңасы): Баптаулар → Хабарламалар.', 'После установки можно включить уведомления о парах и новых оценках (iOS 16.4 и новее): Настройки → Уведомления.')}</p>
      <button type="button" className="btn" onClick={closeSheet}>{tt('Түсінікті', 'Понятно')}</button>
    </div>
  );
}

/** in-app browsers (Instagram, a Telegram WebView): the student opens the link in Chrome / Safari themselves */
function OpenInBrowserSheet({ url }: { url: string }) {
  const { tt, toast, closeSheet } = useApp();
  const copy = async () => {
    try { await navigator.clipboard.writeText(url); toast(tt('Сілтеме көшірілді', 'Ссылка скопирована')); } catch { /* the link is on screen */ }
  };
  return (
    <div className="install-sheet" id="openInBrowser">
      <h2>{tt('Браузерде ашыңыз', 'Откройте в браузере')}</h2>
      <p className="small muted">{tt('Бұл қолданбаның ішкі браузерінде SIVA орнатылмайды. Мәзірден (⋮ не ···) «Браузерде ашу» таңдаңыз, сосын сол жерден орнатыңыз.', 'Во встроенном браузере этого приложения SIVA не устанавливается. В меню (⋮ или ···) выберите «Открыть в браузере» и установите оттуда.')}</p>
      <p className="install-url num">{url}</p>
      <div className="btn-row">
        <button type="button" className="btn" onClick={() => { void copy(); }}>{tt('Сілтемені көшіру', 'Скопировать ссылку')}</button>
        <button type="button" className="btn ghost" onClick={closeSheet}>{tt('Жабу', 'Закрыть')}</button>
      </div>
    </div>
  );
}
