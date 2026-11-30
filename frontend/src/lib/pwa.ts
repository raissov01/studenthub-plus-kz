/* Offline support on the client (docs/PWA.md): the connectivity flag, the service worker registration with the
   «new version ready» signal, and a way to ask the worker to keep a page for offline use. The worker itself is the
   hand-written public/sw.js. */
import { useLayoutEffect, useSyncExternalStore } from 'react';

/* ---------- connectivity ---------- */
const subscribeOnline = (l: () => void) => {
  window.addEventListener('online', l);
  window.addEventListener('offline', l);
  return () => { window.removeEventListener('online', l); window.removeEventListener('offline', l); };
};
/** false only when the browser knows it has no network (navigator.onLine); the server always renders «online» */
export const isOnline = () => typeof navigator === 'undefined' || navigator.onLine !== false;
export function useOnline(): boolean {
  return useSyncExternalStore(subscribeOnline, isOnline, () => true);
}

/* ---------- service worker ---------- */
/** a new worker installed and waiting to apply */
let waiting: ServiceWorker | null = null;
let requested: ServiceWorker | null = null;
let reloadPending = false;
let reloading = false;
let watchingUpdates = false;
const reloadDeferrals = new Set<symbol>();
const updListeners = new Set<() => void>();
const subscribeUpdate = (l: () => void) => { updListeners.add(l); return () => { updListeners.delete(l); }; };
function setWaiting(w: ServiceWorker | null) {
  if (waiting === w) return;
  waiting = w;
  updListeners.forEach(l => l());
  autoApply();
}

/** true while the student is editing a focused field */
function editing(): boolean {
  const el = typeof document !== 'undefined' ? document.activeElement : null;
  if (!el) return false;
  const tag = el.tagName;
  return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || (el as HTMLElement).isContentEditable;
}

const afterFocusOut = () => { setTimeout(autoApply, 300); };

/** Hold updates and their reloads while the current screen has work that depends on this document staying open. */
export function deferPwaReload(): () => void {
  const deferral = Symbol();
  reloadDeferrals.add(deferral);
  return () => {
    // Let navigation, focus restoration and any new deferral finish before retrying.
    if (reloadDeferrals.delete(deferral) && !reloadDeferrals.size) setTimeout(resumeUpdates, 0);
  };
}

export function usePwaReloadDeferral(active: boolean): void {
  useLayoutEffect(() => active ? deferPwaReload() : undefined, [active]);
}

function resumeUpdates(): void {
  if (reloading || reloadDeferrals.size) return;
  if (waiting || reloadPending) {
    autoApply();
    return;
  }
  if (!watchingUpdates) return;
  // The registration may already have a waiting worker even if this tab missed its updatefound event.
  const serviceWorker = navigator.serviceWorker;
  void serviceWorker.getRegistration().then(reg => {
    const worker = reg?.waiting;
    if (worker?.state === 'installed' && serviceWorker.controller) setWaiting(worker);
  }).catch(() => {});
}

/** Apply automatically when the screen is safe and any focused editor has blurred or its tab is hidden. */
function autoApply(): void {
  if (typeof document === 'undefined') return;
  const canApply = !reloading && !reloadDeferrals.size && (reloadPending || (waiting && waiting !== requested));
  if (canApply && editing() && document.visibilityState === 'visible') {
    document.addEventListener('focusout', afterFocusOut, true);
    document.addEventListener('visibilitychange', autoApply);
    return;
  }
  document.removeEventListener('focusout', afterFocusOut, true);
  document.removeEventListener('visibilitychange', autoApply);
  if (!canApply) return;
  if (reloadPending) {
    reloading = true;
    window.location.reload();
  } else if (waiting?.state === 'installed') {
    requested = waiting;
    waiting.postMessage({ type: 'SKIP_WAITING' });
  }
}
export function useUpdateReady(): boolean {
  return useSyncExternalStore(subscribeUpdate, () => !!waiting, () => false);
}

/** where a worker may run: production builds over https, or on this machine (http://localhost for testing) */
function swAllowed(): boolean {
  if (process.env.NODE_ENV !== 'production') return false;
  if (typeof window === 'undefined' || !('serviceWorker' in navigator)) return false;
  const { protocol, hostname } = window.location;
  return protocol === 'https:' || hostname === 'localhost' || hostname === '127.0.0.1' || hostname === '[::1]';
}

let registered = false;
/** Register /sw.js once. The build id rides in the URL, so every deploy installs a new worker and new caches. */
export function registerServiceWorker(): void {
  if (registered || !swAllowed()) return;
  registered = true;
  const build = process.env.NEXT_PUBLIC_BUILD_ID || 'dev';
  const time = process.env.NEXT_PUBLIC_BUILD_TIME || '0';
  const serviceWorker = navigator.serviceWorker;
  let controller = serviceWorker.controller;
  serviceWorker.addEventListener('controllerchange', () => {
    const next = serviceWorker.controller;
    if (!next || next === controller) return;
    // The first install claims this document. A replacement can also be activated by another tab.
    const requestedHere = requested !== null;
    const shouldReload = controller !== null && (requestedHere || reloadDeferrals.size > 0 || waiting === next);
    controller = next;
    if (shouldReload) reloadPending = true;
    requested = null;
    if (waiting === next) setWaiting(null);
    else if (shouldReload) autoApply();
    if (!requestedHere) keepLoadedAssets();
  });
  // a page that is older than the running worker (its saved copy was served because the network was slow) must not
  // register its own, older build: that installed the old worker as an "update" and showed «Жаңа нұсқа дайын» again
  if (isOlderThanController(time)) return;
  watchingUpdates = true;
  serviceWorker.register(`/sw.js?v=${encodeURIComponent(build)}&t=${encodeURIComponent(time)}`, { scope: '/', updateViaCache: 'none' }).then(reg => {
    const track = (w: ServiceWorker | null) => {
      if (!w) return;
      const check = () => {
        if (w.state === 'installed' && serviceWorker.controller) setWaiting(w);
        if (w.state === 'redundant' && waiting === w) setWaiting(null);
      };
      check();
      w.addEventListener('statechange', check);
    };
    track(reg.waiting);
    track(reg.installing);
    reg.addEventListener('updatefound', () => track(reg.installing ?? reg.waiting));
    // a long-open tab (Telegram keeps the Mini App alive) still learns about a deploy
    const poll = () => { if (document.visibilityState === 'visible' && isOnline()) reg.update().catch(() => {}); };
    document.addEventListener('visibilitychange', poll);
    setInterval(poll, 30 * 60_000);
  }).catch(() => { /* no worker: the site works as before, only without offline pages */ });
}

/** the running worker's build time (the t= in its script URL) is newer than this page's build */
export function isOlderThanController(time: string, scriptURL = typeof navigator !== 'undefined' ? navigator.serviceWorker?.controller?.scriptURL : undefined): boolean {
  if (!scriptURL) return false;
  try {
    const t = Number(new URL(scriptURL).searchParams.get('t') || 0);
    return t > 0 && Number(time) > 0 && t > Number(time);
  } catch { return false; }
}

function keepLoadedAssets(): void {
  try {
    const c = navigator.serviceWorker.controller;
    const urls = performance.getEntriesByType('resource').map(e => e.name)
      .filter(u => u.startsWith(window.location.origin + '/_next/static/')).map(u => new URL(u).pathname);
    if (c && urls.length) c.postMessage({ type: 'CACHE_ASSETS', urls });
  } catch { /* ignore */ }
}

/** Apply a pending update when the current screen is safe. */
export const acceptUpdate = () => autoApply();

/** Ask the worker to keep these same-origin pages for offline use (e.g. /event/12 once its ticket is saved).
    No-op without a controlling worker or without network. */
export function keepPagesOffline(paths: string[]): void {
  try {
    const c = typeof navigator !== 'undefined' ? navigator.serviceWorker?.controller : null;
    if (c && isOnline() && paths.length) c.postMessage({ type: 'CACHE_PAGES', urls: paths });
  } catch { /* ignore */ }
}
