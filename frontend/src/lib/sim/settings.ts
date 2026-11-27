/* Display settings (S27): contrast mode and text size. The API stores bw|wb|yb and regular|large|xlarge
   (attempts.settings); the CSS uses data-exam-contrast="std|wob|yob" and data-exam-text="m|l|xl" (design.md §2–3).
   The last choice is also this device's default for the next attempt. */
import type { ApiContrast, ApiSettings, ApiTextSize } from '@/lib/exam-api';

export type Contrast = 'std' | 'wob' | 'yob';
export type TextSize = 'm' | 'l' | 'xl';
export interface Display { contrast: Contrast; text: TextSize }
export const DEFAULT_DISPLAY: Display = { contrast: 'std', text: 'm' };

const C2API: Record<Contrast, ApiContrast> = { std: 'bw', wob: 'wb', yob: 'yb' };
const T2API: Record<TextSize, ApiTextSize> = { m: 'regular', l: 'large', xl: 'xlarge' };
const API2C = Object.fromEntries(Object.entries(C2API).map(([k, v]) => [v, k])) as Record<ApiContrast, Contrast>;
const API2T = Object.fromEntries(Object.entries(T2API).map(([k, v]) => [v, k])) as Record<ApiTextSize, TextSize>;

export const toApi = (d: Partial<Display>): ApiSettings => ({
  ...(d.contrast ? { contrast: C2API[d.contrast] } : {}),
  ...(d.text ? { text_size: T2API[d.text] } : {}),
});

/** the attempt's saved settings over the device default */
export function fromApi(s: ApiSettings | null | undefined, fallback: Display = DEFAULT_DISPLAY): Display {
  return {
    contrast: (s?.contrast && API2C[s.contrast]) || fallback.contrast,
    text: (s?.text_size && API2T[s.text_size]) || fallback.text,
  };
}

const KEY = 'siva.sim.display';
export function savedDisplay(): Display {
  try {
    const j = JSON.parse(window.localStorage.getItem(KEY) || 'null') as Partial<Display> | null;
    return {
      contrast: j?.contrast && j.contrast in C2API ? j.contrast : DEFAULT_DISPLAY.contrast,
      text: j?.text && j.text in T2API ? j.text : DEFAULT_DISPLAY.text,
    };
  } catch { return DEFAULT_DISPLAY; }
}
export function saveDisplay(d: Display) {
  try { window.localStorage.setItem(KEY, JSON.stringify(d)); } catch { /* private mode */ }
}
