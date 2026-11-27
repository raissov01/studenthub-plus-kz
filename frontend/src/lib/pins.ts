/* «Бекітілгендер» and «Соңғы ашылғандар» of «Барлық қызметтер»: lists of module ids (lib/nav.ts), kept on this
   device. Pure list rules here (tested in pins.test.ts); the React hook with the guarded storage is components/pins.ts.
   Until the student pins something, a default set stands in (the modules most students open first). */
import { moduleById, moduleOn, type NavCtx, type NavModule } from '@/lib/nav';

export const PIN_MAX = 8;
export const RECENT_MAX = 8;
/** shown while the student has not chosen any pins yet */
/** the 2×4 grid of «Бүгін» (owner's choice): Кесте, Бағалар, Оқу құралдары, Анықтама, Гранттар, Тағылымдама, Курстар,
    Клубтар (tasks stay one tap away: «Оқу», «Күнтізбе», «Барлығы»). Only a module switched off by its FEATURE_* flag is
    left out (lib/nav.ts moduleOn) */
export const DEFAULT_PINS = ['timetable', 'grades', 'tools', 'certificates', 'grants', 'internships', 'courses', 'clubs'];

/** pin or unpin; a ninth pin is refused (the list stays as it was) */
export function togglePin(list: string[], id: string): { list: string[]; ok: boolean } {
  if (list.includes(id)) return { list: list.filter(x => x !== id), ok: true };
  if (list.length >= PIN_MAX) return { list, ok: false };
  return { list: [...list, id], ok: true };
}

/** the module just opened goes first; duplicates go, the oldest falls off */
export function pushRecent(list: string[], id: string): string[] {
  return [id, ...list.filter(x => x !== id)].slice(0, RECENT_MAX);
}

/** keep what is a known id, once, at most `max` */
export function cleanIds(v: unknown, max: number): string[] {
  if (!Array.isArray(v)) return [];
  const out: string[] = [];
  // an id of a merged entry (menu cleanup) becomes the id of the entry that took its place
  for (const x of v as unknown[]) {
    const id = typeof x === 'string' ? moduleById(x)?.id : undefined;
    if (id && !out.includes(id)) out.push(id);
  }
  return out.slice(0, max);
}

/** the modules behind the ids that are switched on (a pin stays while its section happens to be empty: the student, or
    the owner's default grid, chose it) */
export function resolveIds(ids: string[], c: NavCtx): NavModule[] {
  return ids.map(id => moduleById(id)).filter((x): x is NavModule => !!x && moduleOn(x, c));
}
