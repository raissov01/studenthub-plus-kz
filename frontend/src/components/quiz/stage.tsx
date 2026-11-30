'use client';

import { useEffect, useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { useApp } from '@/components/app';

/** A focused, fixed-viewport surface for an active quiz question. */
export function QuizStage({ active, children }: { active: boolean; children: ReactNode }) {
  const { tt } = useApp();
  const [host, setHost] = useState<HTMLElement | null>(null);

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

  if (!active || !host) return null;
  return createPortal(
    <section className="quiz quiz-stage" role="dialog" aria-modal="true" aria-label={tt('Сұрақ кезеңі', 'Этап вопроса')}>
      {children}
    </section>,
    host,
  );
}
