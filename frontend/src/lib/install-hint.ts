/* «Жүктеп алыңыз — интернетсіз де ашылады» (docs/PWA.md → «Орнату туралы белгі»): which install hint, if any, a
   phone browser shows. Pure: the browser facts and the stored dismissal are arguments (install-hint.test.ts); the
   chip and the iOS sheet are components/InstallHint.tsx.

   - installed (display-mode standalone / iOS navigator.standalone), a laptop, or a dismissed hint: nothing;
   - Android Chrome (and the other browsers that fire beforeinstallprompt): «android», one tap installs;
   - iPhone / iPad Safari: «ios», a small sheet «Бөлісу → Басты экранға қосу»;
   - inside Telegram (the Mini App or its in-app browser) and other in-app browsers, where installing is not
     possible: «open-browser», «браузерде ашыңыз»;
   - any other phone browser (Firefox Android, an already installed Chrome that fires no prompt): nothing.

   Dismissal is remembered on the device: the hint comes back once, 14 days after the first «×», and never after
   the second. */

export type HintKind = 'android' | 'ios' | 'open-browser';

export interface HintEnv {
  ua: string;
  /** maxTouchPoints: iPadOS 13+ reports itself as a Mac with touch */
  touch: number;
  standalone: boolean;
  /** opened from Telegram (lib webapp launchedFromTelegram) */
  telegram: boolean;
  /** a beforeinstallprompt event was caught */
  canPrompt: boolean;
}

export interface Dismissal { at: number; n: number }

export const HINT_KEY = 'siva.installHint';
export const REASK_DAYS = 14;
const DAY = 86_400_000;

export const isIOSUA = (ua: string, touch: number) => /iPad|iPhone|iPod/.test(ua) || (/Macintosh/.test(ua) && touch > 1);
export const isAndroidUA = (ua: string) => /Android/i.test(ua);
/** a phone or tablet browser, not a laptop */
export const isMobileUA = (ua: string, touch: number) => isIOSUA(ua, touch) || isAndroidUA(ua) || /Mobile/.test(ua);
/** in-app browsers that cannot install a web app (Telegram's Android WebView, Instagram, Facebook, TikTok, VK) */
export const inAppUA = (ua: string) => /Telegram|Instagram|FBAN|FBAV|FB_IAB|musical_ly|BytedanceWebview|VKClient|; wv\)/i.test(ua);

/** may the hint show again given how and when it was dismissed */
export function dismissedNow(d: Dismissal | null, now: number): boolean {
  if (!d) return false;
  if (d.n >= 2) return true;
  return now - d.at < REASK_DAYS * DAY;
}

export function hintKind(env: HintEnv, d: Dismissal | null, now: number): HintKind | null {
  if (env.standalone || !isMobileUA(env.ua, env.touch) || dismissedNow(d, now)) return null;
  if (env.telegram || inAppUA(env.ua)) return 'open-browser';
  // Safari, and since iOS 16.4 Chrome / Firefox / Edge on iOS too: «Бөлісу → Басты экранға қосу»
  if (isIOSUA(env.ua, env.touch)) return 'ios';
  if (env.canPrompt) return 'android';
  return null;
}

/** the stored dismissal, or null (none, unreadable) */
export function parseDismissal(raw: string | null): Dismissal | null {
  if (!raw) return null;
  try {
    const v = JSON.parse(raw) as Partial<Dismissal> | null;
    if (!v || typeof v.at !== 'number' || !Number.isFinite(v.at) || typeof v.n !== 'number') return null;
    return { at: v.at, n: Math.max(1, Math.floor(v.n)) };
  } catch { return null; }
}

/** «×» pressed (or the install finished / was declined in the browser's own dialog) */
export const dismiss = (d: Dismissal | null, now: number): Dismissal => ({ at: now, n: (d?.n ?? 0) + 1 });
