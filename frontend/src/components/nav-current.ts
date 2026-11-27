'use client';
/* Which menu item is the current screen: shared by the laptop sidebar and the phone drawer. The calendar (with its tasks
   view) is one entry; a screen that lives inside another one's page (the GPA calculator inside «Бағалар») lights
   up that page's item. */
import { parseView } from '@/lib/routes';
import { sectionOfView } from '@/lib/sections';
import { MODULES, menuModule, moduleHoldingView, type NavModule } from '@/lib/nav';

/** the same destination: 'opps:jobs?t=youth' is the «Жұмыс» section */
export function sameView(a: string, b: string): boolean {
  const [an, ap] = parseView(a), [bn, bp] = parseView(b);
  if (an !== bn) return false;
  const as = sectionOfView(an, ap), bs = sectionOfView(bn, bp);
  if (as || bs) return as === bs && (ap.split('?t=')[1] ?? '') === (bp.split('?t=')[1] ?? '');
  return (ap || '') === (bp || '');
}

export function useIsCurrent(v: string): (x: NavModule) => boolean {
  const here = parseView(v)[0];
  const vq = v + (here === 'opps' && typeof window !== 'undefined' ? window.location.search : '');
  const is = (x: NavModule) => {
    // a tab of the entry's page (/docs of «Анықтама мен құжаттар») or a merged screen (/announcements) lights its entry up
    if (moduleHoldingView(here)?.id === x.id) return true;
    return sameView(x.view, vq);
  };
  return (x: NavModule) => is(x) || MODULES.some(y => y.slot === 'sub' && !y.searchOnly && menuModule(y) === x && is(y));
}
