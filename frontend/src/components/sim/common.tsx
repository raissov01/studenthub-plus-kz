'use client';
/* Shared bits of the exam simulator pages: the feature gate, the account gate, glyphs (own SVG, no product logos),
   inline math and the «unofficial, made by students» disclaimer every catalogue and score screen carries. */
import { useEffect, type ReactNode } from 'react';
import { useApp } from '@/components/app';
import { Empty } from '@/components/ui';
import { NotFound } from '@/components/views/common';
import { SignInSheet, ConsentSheet } from '@/components/views/account';
import { loadMe, useAccount } from '@/lib/account';
import { loadConfig, useConfig, useConfigReady } from '@/lib/config';
import { mathParts, scripts } from '@/lib/sim/html';
import type { SectionKind } from '@/lib/exam-api';

export function SimGate({ children }: { children: ReactNode }) {
  const config = useConfig(), ready = useConfigReady();
  const { tt } = useApp();
  // the test runner has no app shell (AppRoot isBare), so nothing else boots the switches and the account there;
  // both loads run once per page and are no-ops when the shell already did them
  useEffect(() => { void loadConfig(); void loadMe(); }, []);
  if (!ready) return <p role="status">{tt('Жүктелуде…', 'Загрузка…')}</p>;
  if (!config.features.examsim) return <NotFound />;
  return <>{children}</>;
}

/** sign-in and consent come first: attempts are stored on the account */
export function NeedAccount({ children }: { children: ReactNode }) {
  const acc = useAccount();
  const { tt, openSheet } = useApp();
  if (!acc.loaded) return <p role="status">{tt('Жүктелуде…', 'Загрузка…')}</p>;
  if (!acc.user || acc.needsConsent)
    return (
      <Empty action={<button className="btn" onClick={() => openSheet(acc.user ? <ConsentSheet /> : <SignInSheet />)}>{acc.user ? tt('Келісім беру', 'Дать согласие') : tt('Кіру', 'Войти')}</button>}>
        {tt('Сынақ тапсыру және нәтижені сақтау үшін аккаунт керек.', 'Чтобы пройти пробный тест и сохранить результат, нужен аккаунт.')}
      </Empty>
    );
  return <>{children}</>;
}

export function Disclaimer() {
  const { tt } = useApp();
  return (
    <p className="sim-disc">
      <G n="info" />
      <span>{tt(
        'SIVA — студенттер жасаған бейресми қосымша; IELTS, SAT ұйымдастырушыларымен байланысы жоқ. Сұрақтар SIVA-ның өз материалы, балл — болжам.',
        'SIVA — неофициальное приложение, созданное студентами; не связано с организаторами IELTS и SAT. Вопросы — собственные материалы SIVA, балл — прогноз.',
      )}</span>
    </p>
  );
}

/** section names in the UI language (the test content itself stays English) */
export function useSectionName() {
  const { tt } = useApp();
  return (k: SectionKind | string) => ({
    rw: tt('Оқу және жазу', 'Чтение и письмо'),
    math: tt('Математика', 'Математика'),
    listening: tt('Тыңдалым', 'Аудирование'),
    reading: tt('Оқылым', 'Чтение'),
    writing: tt('Жазылым', 'Письмо'),
    speaking: tt('Айтылым', 'Говорение'),
  } as Record<string, string>)[k] ?? k;
}

/** sections the runner can sit now; the rest arrive in later slices and show «жақында» */
export const SUPPORTED_SECTIONS: readonly string[] = ['rw', 'math', 'reading'];
export const examName = (code: string) => (code === 'sat' ? 'SAT' : code === 'ielts_academic' ? 'IELTS Academic' : code);

/** «$x^2$» as text with superscripts (KaTeX later) */
export function MathText({ text }: { text: string }) {
  return (
    <>
      {mathParts(text).map((p, i) =>
        p.math ? (
          <span key={i} className="xr-math sim-math">
            {scripts(p.text).map((s, j) => (s.pos === 'sup' ? <sup key={j}>{s.text}</sup> : s.pos === 'sub' ? <sub key={j}>{s.text}</sub> : <span key={j}>{s.text}</span>))}
          </span>
        ) : (
          <span key={i}>{p.text}</span>
        ),
      )}
    </>
  );
}

const PATHS: Record<string, ReactNode> = {
  clock: <><circle cx="12" cy="12" r="9" /><path d="M12 7v5l3 2" /></>,
  flag: <><path d="M5 21V4" /><path d="M5 4h11l-2 4 2 4H5" /></>,
  calc: <><rect x="5" y="3" width="14" height="18" rx="2" /><path d="M8 7h8M8 12h.01M12 12h.01M16 12h.01M8 16h.01M12 16h.01M16 16h.01" /></>,
  formula: <><path d="M4 6h8M8 6l-3 12M14 10l6 8M20 10l-6 8" /></>,
  aa: <><path d="M3 18 8 6l5 12M5 14h6" /><path d="M14 18l3.5-8 3.5 8M15.2 15.5h4.6" /></>,
  wifioff: <><path d="M2 8.8a15 15 0 0 1 4.2-2.6M9.9 5.2A15 15 0 0 1 22 8.8M5 12.9a10 10 0 0 1 5.2-2.7M16.8 11a10 10 0 0 1 2.2 1.9M8.5 16.4a5 5 0 0 1 7 0M12 20h.01M3 3l18 18" /></>,
  lock: <><rect x="5" y="11" width="14" height="10" rx="2" /><path d="M8 11V8a4 4 0 0 1 8 0v3" /></>,
  check: <path d="m5 12 5 5 9-10" />,
  x: <path d="M6 6l12 12M18 6 6 18" />,
  left: <path d="m15 6-6 6 6 6" />,
  right: <path d="m9 6 6 6-6 6" />,
  up: <path d="m6 15 6-6 6 6" />,
  coffee: <><path d="M4 9h13v5a5 5 0 0 1-5 5H9a5 5 0 0 1-5-5V9Z" /><path d="M17 11h1.5a2.5 2.5 0 0 1 0 5H17M8 3v3M12 3v3" /></>,
  info: <><circle cx="12" cy="12" r="9" /><path d="M12 11v5M12 8h.01" /></>,
  strike: <><path d="M4 12h16" /><path d="M7 7a4 3 0 0 1 9-1M8 17a4 3 0 0 0 8 1" /></>,
  grid: <><rect x="4" y="4" width="6" height="6" rx="1" /><rect x="14" y="4" width="6" height="6" rx="1" /><rect x="4" y="14" width="6" height="6" rx="1" /><rect x="14" y="14" width="6" height="6" rx="1" /></>,
  more: <path d="M5 12h.01M12 12h.01M19 12h.01" />,
  hl: <><path d="m9 11-5 5v4h4l5-5" /><path d="m13 7 4 4-5 5-4-4z" /></>,
};
/** a 24-px line glyph (aria-hidden: buttons carry their own label) */
export function G({ n, s = 20 }: { n: keyof typeof PATHS | string; s?: number }) {
  return (
    <svg width={s} height={s} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
      {PATHS[n]}
    </svg>
  );
}
