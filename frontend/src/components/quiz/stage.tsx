'use client';

import { useEffect, useRef, useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { useApp } from '@/components/app';

/** A focused, fixed-viewport surface for an active quiz question. */
export function QuizStage({ active, children }: { active: boolean; children: ReactNode }) {
  const { tt } = useApp();
  const [host, setHost] = useState<HTMLElement | null>(null);
  const stage = useRef<HTMLElement>(null);

  useEffect(() => {
    const element = document.createElement('div');
    element.className = 'quiz-stage-host';
    document.body.append(element);
    const frame = window.requestAnimationFrame(() => setHost(element));
    return () => {
      window.cancelAnimationFrame(frame);
      element.remove();
    };
  }, []);

  useEffect(() => {
    if (!active || !host) return;
    const bodyOverflow = document.body.style.overflow;
    const rootOverflow = document.documentElement.style.overflow;
    const previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    const outside = Array.from(document.body.children).filter((element) => element !== host) as HTMLElement[];
    const inertBefore = outside.map((element) => [element, element.inert] as const);

    document.body.style.overflow = 'hidden';
    document.documentElement.style.overflow = 'hidden';
    outside.forEach((element) => { element.inert = true; });
    host.querySelector<HTMLElement>('[data-stage-focus]')?.focus({ preventScroll: true });

    return () => {
      document.body.style.overflow = bodyOverflow;
      document.documentElement.style.overflow = rootOverflow;
      inertBefore.forEach(([element, wasInert]) => { element.inert = wasInert; });
      previousFocus?.focus({ preventScroll: true });
    };
  }, [active, host]);

  // The question scroller runs under the floating glass bars; their heights pad it so nothing is hidden behind them.
  useEffect(() => {
    const section = stage.current;
    if (!active || !host || !section || typeof ResizeObserver === 'undefined') return;
    let bars: Element[] = [];
    const measure = () => {
      const top = section.querySelector<HTMLElement>('.quiz-stage-bar'), bottom = section.querySelector<HTMLElement>('.quiz-stage-footer');
      section.style.setProperty('--quiz-stage-top', `${top?.offsetHeight ?? 0}px`);
      section.style.setProperty('--quiz-stage-bottom', `${bottom?.offsetHeight ?? 0}px`);
    };
    const resize = new ResizeObserver(measure);
    const watch = () => {
      const next = Array.from(section.querySelectorAll('.quiz-stage-bar, .quiz-stage-footer'));
      if (next.length === bars.length && next.every((bar, i) => bar === bars[i])) return;
      bars.forEach((bar) => resize.unobserve(bar));
      bars = next;
      bars.forEach((bar) => resize.observe(bar));
      measure();
    };
    const mutations = new MutationObserver(watch);
    watch();
    mutations.observe(section, { childList: true, subtree: true });
    return () => { resize.disconnect(); mutations.disconnect(); };
  }, [active, host]);

  if (!active || !host) return null;
  return createPortal(
    <section ref={stage} className="quiz quiz-stage" role="dialog" aria-modal="true" aria-label={tt('Сұрақ кезеңі', 'Этап вопроса')}>
      {children}
    </section>,
    host,
  );
}
