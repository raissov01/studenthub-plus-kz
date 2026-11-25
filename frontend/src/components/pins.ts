'use client';
/* The device's «Бекітілгендер» and «Соңғы ашылғандар» (lib/pins.ts), shared by «Барлығы», «Бүгін» and the laptop
   sidebar. localStorage, every read and write guarded: a private window or blocked storage just shows the defaults
   and forgets on reload. One in-page event keeps every open list in step. */
import { useCallback, useSyncExternalStore } from 'react';
import { cleanIds, DEFAULT_PINS, PIN_MAX, pushRecent, RECENT_MAX, resolveIds, togglePin } from '@/lib/pins';
import { useNavCtx } from '@/components/views/hub';

const PINS = 'studenthub.pins';
const RECENT = 'studenthub.recent';
const EVT = 'studenthub:pins';

function read(key: string): string | null {
  try { return localStorage.getItem(key); } catch { return null; }
}
function write(key: string, v: string[]) {
  try { localStorage.setItem(key, JSON.stringify(v)); } catch { /* storage blocked: kept for this page only */ }
  mem[key] = JSON.stringify(v);
  window.dispatchEvent(new Event(EVT));
}
/** what was written while storage refused it */
const mem: Record<string, string> = {};
const raw = (key: string) => read(key) ?? mem[key] ?? null;

function subscribe(on: () => void) {
  window.addEventListener(EVT, on);
  window.addEventListener('storage', on);
  return () => { window.removeEventListener(EVT, on); window.removeEventListener('storage', on); };
}
const parse = (s: string | null): unknown => { if (s == null) return null; try { return JSON.parse(s); } catch { return null; } };

/** [pins, chosen, toggle]: the pinned ids (the defaults until the student changes them); toggle answers false when the
    list is full */
export function usePins(): { pins: string[]; chosen: boolean; toggle: (id: string) => boolean } {
  const s = useSyncExternalStore(subscribe, () => raw(PINS), () => null);
  const ctx = useNavCtx();
  const chosen = s != null && Array.isArray(parse(s));
  // the defaults as shown right now (one of the two «Анықтама» modules, nothing switched off): the list a first edit starts from
  const defaults = resolveIds(DEFAULT_PINS, ctx).map(x => x.id).slice(0, PIN_MAX);
  const pins = chosen ? cleanIds(parse(s), PIN_MAX) : defaults;
  const base = defaults.join(',');
  const toggle = useCallback((id: string) => {
    const cur = parse(raw(PINS));
    const r = togglePin(Array.isArray(cur) ? cleanIds(cur, PIN_MAX) : (base ? base.split(',') : []), id);
    if (r.ok) write(PINS, r.list);
    return r.ok;
  }, [base]);
  return { pins, chosen, toggle };
}

export function useRecent(): string[] {
  const s = useSyncExternalStore(subscribe, () => raw(RECENT), () => null);
  return cleanIds(parse(s), RECENT_MAX);
}

/** remember that a module was opened */
export function noteRecent(id: string) {
  const cur = cleanIds(parse(raw(RECENT)), RECENT_MAX);
  if (cur[0] === id) return;
  write(RECENT, pushRecent(cur, id));
}
