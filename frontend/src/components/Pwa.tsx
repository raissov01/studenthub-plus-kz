'use client';
/* Offline support UI (docs/PWA.md): service worker registration, the «no internet» line on top of every screen and
   new versions apply by themselves when the current screen is safe to reload (lib/pwa.ts autoApply). */
import { useEffect, useSyncExternalStore } from 'react';
import { usePathname } from 'next/navigation';
import { useApp } from '@/components/app';
import { refreshMe, useAccount } from '@/lib/account';
import { loadConfig, useConfigState } from '@/lib/config';
import { reloadGroups } from '@/lib/groupstore';
import { refreshQuietly } from '@/lib/content-client';
import { onRetry, retryAll, useNetState } from '@/lib/netstate';
import { updatedLabel } from '@/lib/offline';
import { registerServiceWorker, useOnline } from '@/lib/pwa';
import { ROOTS, viewOfPath } from '@/lib/routes';

export function PwaRegister() {
  useEffect(() => {
    // after the page has loaded, so the worker's own downloads never compete with the first paint
    if (document.readyState === 'complete') { registerServiceWorker(); return; }
    window.addEventListener('load', registerServiceWorker, { once: true });
    return () => window.removeEventListener('load', registerServiceWorker);
  }, []);
  return null;
}

const noSub = () => () => {};
const WIFI_OFF = 'M2 2l20 20M8.5 16.4a5 5 0 0 1 7 0M5 12.9a10 10 0 0 1 5.2-2.7M19 12.9a10 10 0 0 0-2.3-1.6M1.4 9a15 15 0 0 1 4.4-2.7M10.7 5.1A15 15 0 0 1 22.6 9M12 20h.01';
const SERVER = 'M4 4h16v6H4zM4 14h16v6H4zM8 7h.01M8 17h.01';

/** Configuration can fail independently of the feed and the rest of the API. */
export function ConfigRetryBanner({ showCached = false }: { showCached?: boolean }) {
  const { L, tt } = useApp();
  const { source, pending } = useConfigState();
  if (source !== 'unavailable' && !(showCached && source === 'cache')) return null;
  return (
    <div className="offline-bar" data-net="config">
      <span className="offline-text" role="status">
        {pending
          ? L({ kk: 'Қызметтер тізімі жүктеліп жатыр…', ru: 'Загружаем список сервисов…', en: 'Loading available services…' })
          : L({ kk: 'Қызметтер тізімі жүктелмеді', ru: 'Не удалось загрузить список сервисов', en: 'Could not load available services' })}
      </span>
      <button className="offline-retry" type="button" aria-disabled={pending || undefined} onClick={() => {
        if (!pending) void loadConfig();
      }}>{tt('Қайта көру', 'Попробовать снова')}</button>
    </div>
  );
}

export function NetBanner() {
  const pathname = usePathname();
  const primaryTab = ROOTS.includes(viewOfPath(pathname ?? '') ?? '');
  return <><ConfigRetryBanner showCached={primaryTab} /><ConnectionBanner /></>;
}

/** The line on top of every screen when the saved copy is what the student sees (docs/PWA.md → «Емтихан аптасы»):
    no internet, or the internet works but the server is down / slow / unreachable — said in those words, with the
    time of the last answer from the server («соңғы жаңарту 08:42») and, for the server case, «Қайталау». Offline it is
    one thin line, «Офлайн · жаңартылды 08:42». */
function ConnectionBanner() {
  const { tt } = useApp();
  const online = useOnline();
  const net = useNetState();
  // «Қайталау» also refreshes the account, the student's groups and the feed (each screen's own load registers itself)
  useEffect(() => {
    const offs = [onRetry(() => { void refreshMe(); }), onRetry(() => { void reloadGroups(); }), onRetry(refreshQuietly)];
    return () => offs.forEach(off => off());
  }, []);
  const now = useSyncExternalStore(noSub, () => Math.floor(Date.now() / 60_000) * 60_000, () => 0);
  const when = net.lastOk ? updatedLabel(net.lastOk, now || net.lastOk) : '';
  if (online && !net.problem) return null;
  // no internet: one thin line «Офлайн · жаңартылды 08:42» (the owner's wording); every screen shows its saved copy
  if (!online) {
    return (
      <div className="offline-bar offline-thin" role="status" data-net="offline">
        <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
          <path d={WIFI_OFF} />
        </svg>
        <span className="offline-text">
          {when
            ? <>{tt('Офлайн', 'Офлайн')} · {tt('жаңартылды', 'обновлено')} <span className="num">{when}</span></>
            : tt('Офлайн — сақталған деректер көрсетілуде', 'Офлайн — показаны сохранённые данные')}
        </span>
      </div>
    );
  }
  const text = net.problem === 'server' ? tt('Сервер уақытша істемей тұр — сақталған деректер көрсетілуде', 'Сервер временно не работает — показаны сохранённые данные')
      : net.problem === 'timeout' ? tt('Сервер баяу жауап беріп жатыр — сақталған деректер көрсетілуде', 'Сервер отвечает медленно — показаны сохранённые данные')
        : tt('Серверге жету мүмкін болмады — сақталған деректер көрсетілуде', 'Не удалось связаться с сервером — показаны сохранённые данные');
  return (
    <div className="offline-bar" role="status" data-net={net.problem}>
      <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
        <path d={SERVER} />
      </svg>
      <span className="offline-text">
        <span>{text}</span>
        {when ? <span className="offline-when"> · {tt('соңғы жаңарту', 'последнее обновление')} <span className="num">{when}</span></span> : null}
      </span>
      <button className="offline-retry" type="button" onClick={retryAll}>{tt('Қайталау', 'Повторить')}</button>
    </div>
  );
}

/** A request answered 401 while the student was signed in: the session ran out. The page — and any sheet with what
    they typed — stays; «Қайта кіру» opens the sign-in over it (components/Shell.tsx, a separate layer). */
export function SessionBar({ onSignIn }: { onSignIn: () => void }) {
  const { tt } = useApp();
  const acc = useAccount();
  if (!acc.sessionExpired || !acc.user) return null;
  return (
    <div className="offline-bar session-bar" role="alert">
      <span className="offline-text">{tt('Кіру мерзімі бітті. Қайта кіріңіз — жазғаныңыз орнында қалады.', 'Сессия истекла. Войдите снова — введённое останется на месте.')}</span>
      <button className="offline-retry" type="button" onClick={onSignIn}>{tt('Қайта кіру', 'Войти снова')}</button>
    </div>
  );
}

/** The «new version» bar is gone: updates apply by themselves (lib/pwa.ts autoApply). Kept as a no-op so the
    shell's markup does not change. */
export function UpdateBar() {
  return null;
}
