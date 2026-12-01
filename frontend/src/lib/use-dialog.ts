'use client';
/* Shared behaviour of an in-page modal dialog (WCAG 2.2: 2.1.2 no keyboard trap beyond Escape, 2.4.3 focus order):
   focus moves in on open, Tab / Shift+Tab wrap inside, Escape closes (even from a text field), and focus goes back to
   whatever opened it. Usage: const { ref, onKeyDown } = useDialog<HTMLDivElement>(onClose);
   <div role="dialog" aria-modal="true" ref={ref} tabIndex={-1} onKeyDown={onKeyDown}> … */
import { useEffect, useRef, type KeyboardEvent as ReactKeyboardEvent } from 'react';

export const DIALOG_FOCUSABLE = 'a[href], button:not([disabled]), input:not([disabled]):not([type="hidden"]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])';

export const visibleFocusables = (root: HTMLElement) => [...root.querySelectorAll<HTMLElement>(DIALOG_FOCUSABLE)].filter(x => x.getClientRects().length > 0);

/** the Tab-wrap and Escape rules, apart from React so they can be unit tested */
export function dialogKeyAction(key: string, shift: boolean, items: number, activeIndex: number): 'close' | 'first' | 'last' | null {
  if (key === 'Escape') return 'close';
  if (key !== 'Tab' || !items) return null;
  if (shift && activeIndex <= 0) return 'last';
  if (!shift && activeIndex === items - 1) return 'first';
  return null;
}

export function useDialog<T extends HTMLElement = HTMLDivElement>(onClose: () => void, opts: { autoFocus?: boolean } = {}) {
  const ref = useRef<T>(null);
  const close = useRef(onClose);
  useEffect(() => { close.current = onClose; });
  const autoFocus = opts.autoFocus !== false;
  useEffect(() => {
    const opener = document.activeElement as HTMLElement | null;
    const el = ref.current;
    // a field inside may already have taken focus (autoFocus / own effect): keep it
    if (autoFocus && el && !el.contains(document.activeElement)) (visibleFocusables(el)[0] ?? el).focus({ preventScroll: true });
    return () => { if (opener && opener !== document.body && document.contains(opener)) opener.focus({ preventScroll: true }); };
  }, [autoFocus]);
  const onKeyDown = (e: ReactKeyboardEvent<HTMLElement>) => {
    const root = ref.current;
    if (!root) return;
    const items = visibleFocusables(root);
    const act = dialogKeyAction(e.key, e.shiftKey, items.length, items.indexOf(document.activeElement as HTMLElement));
    if (!act) return;
    e.preventDefault();
    if (act === 'close') { e.stopPropagation(); close.current(); }
    else (act === 'first' ? items[0] : items[items.length - 1]).focus();
  };
  return { ref, onKeyDown };
}
