/* Autosave for long forms: what the student types is kept as a local draft (localStorage, this device only) and put
   back when they come back to the form — after navigating away, closing the tab or an app crash. Cleared when the
   form is sent, by «Тазалау», after DRAFT_DAYS, and with «delete all data» (store.resetState → clearDrafts).

   The pure part (readDraft / writeDraft / pruneDrafts) takes the storage and the clock as arguments so it is tested
   without a DOM; useDraft wires it to React. Drafts never leave the device. */
import { useCallback, useEffect, useRef, useState } from 'react';

export const DRAFT_PREFIX = 'studenthub.draft.';
export const DRAFT_DAYS = 14;
const MAX_CHARS = 50_000;

export interface KV { getItem(k: string): string | null; setItem(k: string, v: string): void; removeItem(k: string): void; readonly length: number; key(i: number): string | null }
interface Stored { v: unknown; at: number }

const fresh = (s: Stored, now: number) => now - s.at < DRAFT_DAYS * 86_400_000;

/** the saved value of `key`, or null (missing, expired, unreadable) */
export function readDraft<T>(ls: KV, key: string, now: number): T | null {
  try {
    const s = JSON.parse(ls.getItem(DRAFT_PREFIX + key) || 'null') as Stored | null;
    if (!s || typeof s !== 'object' || typeof s.at !== 'number' || !('v' in s)) return null;
    if (!fresh(s, now)) { ls.removeItem(DRAFT_PREFIX + key); return null; }
    return s.v as T;
  } catch { return null; }
}

/** saves `value`; `empty` (the form's untouched state) removes the draft instead. Too big a draft is not kept. */
export function writeDraft(ls: KV, key: string, value: unknown, empty: unknown, now: number): void {
  try {
    const json = JSON.stringify(value);
    if (json === JSON.stringify(empty) || json.length > MAX_CHARS) { ls.removeItem(DRAFT_PREFIX + key); return; }
    ls.setItem(DRAFT_PREFIX + key, JSON.stringify({ v: value, at: now }));
  } catch { /* storage full or blocked: typing still works */ }
}

export function dropDraft(ls: KV, key: string): void {
  try { ls.removeItem(DRAFT_PREFIX + key); } catch { /* ignore */ }
}

/** removes expired drafts (all of them with `all`) */
export function pruneDrafts(ls: KV, now: number, all = false): void {
  try {
    const keys: string[] = [];
    for (let i = 0; i < ls.length; i++) { const k = ls.key(i); if (k?.startsWith(DRAFT_PREFIX)) keys.push(k); }
    for (const k of keys) {
      let s: Stored | null = null;
      try { s = JSON.parse(ls.getItem(k) || 'null'); } catch { /* unreadable */ }
      if (all || !s || typeof s.at !== 'number' || !fresh(s, now)) ls.removeItem(k);
    }
  } catch { /* ignore */ }
}

/** merges a stored object into the form's current shape: only known keys of the same type are taken */
export function mergeDraft<T>(base: T, saved: unknown): T {
  if (typeof base === 'string') return (typeof saved === 'string' ? saved : base) as T;
  if (!base || typeof base !== 'object' || !saved || typeof saved !== 'object' || Array.isArray(base)) return base;
  const out = { ...(base as Record<string, unknown>) };
  for (const [k, v] of Object.entries(saved as Record<string, unknown>)) {
    if (k in out && typeof v === typeof out[k]) out[k] = v;
  }
  return out as T;
}

const storage = (): KV | null => { try { return typeof window === 'undefined' ? null : window.localStorage; } catch { return null; } };

/** «delete all data» */
export function clearDrafts(): void { const ls = storage(); if (ls) pruneDrafts(ls, Date.now(), true); }

export interface DraftState {
  /** the form was refilled from a saved draft */
  restored: boolean;
  /** forget the draft (after sending, or «Тазалау»); the form keeps its text until the caller resets it */
  clear: () => void;
}

/** Keeps `value` (a string or a flat object of the form's fields) as the draft `key` and, once on mount, calls
    `restore` with the saved draft when there is one. Writes are debounced and flushed when the page hides. */
export function useDraft<T>(key: string, value: T, restore: (v: T) => void): DraftState {
  const [restored, setRestored] = useState(false);
  const empty = useRef(value);
  const latest = useRef(value);
  const done = useRef(false);
  const first = useRef(true);
  const cleared = useRef(false);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const restoreRef = useRef(restore);
  useEffect(() => { restoreRef.current = restore; });

  const flush = useCallback(() => {
    clearTimeout(timer.current);
    const ls = storage();
    if (!ls || !done.current || cleared.current) return;
    writeDraft(ls, key, latest.current, empty.current, Date.now());
  }, [key]);

  useEffect(() => {
    const ls = storage();
    if (ls) {
      pruneDrafts(ls, Date.now());
      const saved = readDraft<unknown>(ls, key, Date.now());
      if (saved !== null) {
        const v = mergeDraft(empty.current, saved);
        if (JSON.stringify(v) !== JSON.stringify(empty.current)) {
          latest.current = v;
          restoreRef.current(v);
          setRestored(true);
        }
      }
    }
    done.current = true;
    const hide = () => flush();
    const vis = () => { if (document.visibilityState === 'hidden') flush(); };
    window.addEventListener('pagehide', hide);
    document.addEventListener('visibilitychange', vis);
    return () => { window.removeEventListener('pagehide', hide); document.removeEventListener('visibilitychange', vis); flush(); };
  }, [key, flush]);

  useEffect(() => {
    if (first.current) { first.current = false; return; } // the mount: nothing typed yet (or just restored)
    if (JSON.stringify(value) !== JSON.stringify(latest.current)) cleared.current = false;
    latest.current = value;
    clearTimeout(timer.current);
    timer.current = setTimeout(flush, 400);
  }, [value, flush]);

  const clear = useCallback(() => {
    clearTimeout(timer.current);
    cleared.current = true;
    setRestored(false);
    const ls = storage();
    if (ls) dropDraft(ls, key);
  }, [key]);

  return { restored, clear };
}
