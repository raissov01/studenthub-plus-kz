/* The install hint's decisions (lib/install-hint.ts). Run: npx tsx --test src/lib/install-hint.test.ts */
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { dismiss, dismissedNow, hintKind, parseDismissal, REASK_DAYS, type HintEnv } from './install-hint';

const ANDROID = 'Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36';
const IPHONE = 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_4 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.4 Mobile/15E148 Safari/604.1';
const IPAD = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.4 Safari/605.1.15';
const LAPTOP = 'Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36';
const TG_ANDROID = 'Mozilla/5.0 (Linux; Android 14; SM-A546E Build/UP1A; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/131.0 Mobile Safari/537.36 Telegram-Android/11.4.2';
const INSTAGRAM = IPHONE + ' Instagram 340.0.0.22.109';
const env = (over: Partial<HintEnv>): HintEnv => ({ ua: ANDROID, touch: 5, standalone: false, telegram: false, canPrompt: false, ...over });
const NOW = Date.UTC(2026, 10, 28, 6, 0);
const DAY = 86_400_000;

test('Android Chrome with a beforeinstallprompt: one-tap install; without one (installed already, Firefox): nothing', () => {
  assert.equal(hintKind(env({ canPrompt: true }), null, NOW), 'android');
  assert.equal(hintKind(env({ canPrompt: false }), null, NOW), null);
});

test('iPhone and iPad Safari: the «Бөлісу → Басты экранға қосу» sheet', () => {
  assert.equal(hintKind(env({ ua: IPHONE }), null, NOW), 'ios');
  assert.equal(hintKind(env({ ua: IPAD, touch: 5 }), null, NOW), 'ios');
  assert.equal(hintKind(env({ ua: IPAD, touch: 0 }), null, NOW), null, 'a real Mac is a laptop');
});

test('installed (standalone) and laptops: nothing', () => {
  assert.equal(hintKind(env({ standalone: true, canPrompt: true }), null, NOW), null);
  assert.equal(hintKind(env({ ua: IPHONE, standalone: true }), null, NOW), null);
  assert.equal(hintKind(env({ ua: LAPTOP, touch: 0, canPrompt: true }), null, NOW), null);
});

test('Telegram and other in-app browsers: «open in the browser» instead of an install that cannot work', () => {
  assert.equal(hintKind(env({ telegram: true, canPrompt: true }), null, NOW), 'open-browser');
  assert.equal(hintKind(env({ ua: TG_ANDROID }), null, NOW), 'open-browser');
  assert.equal(hintKind(env({ ua: INSTAGRAM }), null, NOW), 'open-browser');
  assert.equal(hintKind(env({ ua: IPHONE, telegram: true }), null, NOW), 'open-browser');
});

test('dismissal: hidden for 14 days, back once, never after the second «×»', () => {
  const first = dismiss(null, NOW);
  assert.deepEqual(first, { at: NOW, n: 1 });
  assert.equal(hintKind(env({ canPrompt: true }), first, NOW + DAY), null);
  assert.equal(hintKind(env({ canPrompt: true }), first, NOW + (REASK_DAYS - 1) * DAY), null);
  assert.equal(hintKind(env({ canPrompt: true }), first, NOW + REASK_DAYS * DAY), 'android', 'shown again once');
  const second = dismiss(first, NOW + REASK_DAYS * DAY);
  assert.equal(second.n, 2);
  assert.equal(dismissedNow(second, NOW + 400 * DAY), true, 'never again');
  assert.equal(hintKind(env({ ua: IPHONE }), second, NOW + 400 * DAY), null);
});

test('a stored dismissal that cannot be read counts as none', () => {
  assert.equal(parseDismissal(null), null);
  assert.equal(parseDismissal('{oops'), null);
  assert.equal(parseDismissal('{"at":"x","n":1}'), null);
  assert.deepEqual(parseDismissal(JSON.stringify({ at: NOW, n: 2 })), { at: NOW, n: 2 });
});
