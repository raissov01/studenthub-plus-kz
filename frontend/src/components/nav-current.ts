'use client';
/* Which menu item is the current screen: shared by the laptop sidebar and the phone drawer. The calendar on its tasks
   view is «Тапсырмалар»; a screen that lives inside another one's page (the GPA calculator inside «Бағалар») lights
   up that page's item. */
import { useApp } from '@/components/app';
import { parseView } from '@/lib/routes';
import { sectionOfView } from '@/lib/sections';
import { MODULES, menuModule, type NavModule } from '@/lib/nav';

/** the same destination: 'opps:jobs?t=youth' is the «Жұмыс» section */
export function sameView(a: string, b: string): boolean {
  const [an, ap] = parseView(a), [bn, bp] = parseView(b);
  if (an !== bn) return false;
  const as = sectionOfView(an, ap), bs = sectionOfView(bn, bp);
  if (as || bs) return as === bs && (ap.split('?t=')[1] ?? '') === (bp.split('?t=')[1] ?? '');
  return (ap || '') === (bp || '');
}

export function useIsCurrent(v: string): (x: NavModule) => boolean {
  const { ui } = useApp();
  const here = parseView(v)[0];
  const vq = v + (here === 'opps' && typeof window !== 'undefined' ? window.location.search : '');
  const is = (x: NavModule) => {
    if (x.id === 'assignments') return here === 'calendar' && ui.calView === 'tasks';
    if (x.id === 'calendar') return here === 'calendar' && ui.calView !== 'tasks';
    return sameView(x.view, vq);
  };
  return (x: NavModule) => is(x) || MODULES.some(y => y.slot === 'sub' && !y.searchOnly && menuModule(y) === x && is(y));
}
