/* The language of a device that has never chosen one (first visit): its browser language. Kazakh and Russian map to
   themselves, English to English, the other post-Soviet / Cyrillic ones students use to Russian, anything else to
   Kazakh (the site's own language). A language the student picked is stored with the profile and always wins: this is
   asked only when there is no stored state (lib/store.ts load). */
import type { Lang } from '@/lib/types';

const RU_LIKE = new Set(['ru', 'uk', 'be']);

export function deviceLang(langs: readonly (string | null | undefined)[]): Lang {
  for (const raw of langs) {
    const base = String(raw ?? '').toLowerCase().split(/[-_]/)[0];
    if (base === 'kk') return 'kk';
    if (base === 'en') return 'en';
    if (RU_LIKE.has(base)) return 'ru';
  }
  return 'kk';
}

/** navigator.languages (or .language), never throwing on a locked-down browser */
export function browserLang(nav: { languages?: readonly string[]; language?: string } | undefined = typeof navigator === 'undefined' ? undefined : navigator): Lang {
  try { return deviceLang(nav?.languages?.length ? nav.languages : [nav?.language]); } catch { return 'kk'; }
}
