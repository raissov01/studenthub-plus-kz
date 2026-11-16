'use client';
/* Open/closed state of a collapsible menu group («Тағы», the admin groups), remembered per device in localStorage.
   Every read and write is guarded: private windows and blocked storage just fall back to the default. */
import { useCallback, useState } from 'react';

const KEY = 'studenthub.navopen';

function readAll(): Record<string, boolean> {
  try {
    const o = JSON.parse(localStorage.getItem(KEY) || '{}');
    return o && typeof o === 'object' ? o : {};
  } catch { return {}; }
}

/** [open, set]: `open` is what the student chose on this device, else `dflt` */
export function useStoredOpen(id: string, dflt = false): [boolean, (v: boolean) => void] {
  // the menus render in the browser only (Shell), so the device's choice is read at once
  const [saved, setSaved] = useState<boolean | undefined>(() => { const v = typeof window === 'undefined' ? undefined : readAll()[id]; return typeof v === 'boolean' ? v : undefined; });
  const set = useCallback((v: boolean) => {
    setSaved(v);
    try { localStorage.setItem(KEY, JSON.stringify({ ...readAll(), [id]: v })); } catch { /* ignore */ }
  }, [id]);
  return [saved ?? dflt, set];
}
