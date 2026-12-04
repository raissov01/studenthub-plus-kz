'use client';
import { useEffect, useState } from 'react';
import { renderErrorText, reportClientError } from '@/lib/client-errors';

/* The last resort: the root layout itself failed, so there is no app context, no stylesheet and no dictionary. Flat
   inline styles (solid colours, a 1px border) and the three languages written out; the language comes from the saved state. */
const T = {
  kk: { h: 'Қосымша ашылмады', p: 'Бір нәрсе дұрыс жұмыс істемеді. Қайта көріңіз.', retry: 'Қайта көру', home: 'Бүгінге өту' },
  ru: { h: 'Приложение не открылось', p: 'Что-то пошло не так. Попробуйте снова.', retry: 'Попробовать снова', home: 'Перейти к «Сегодня»' },
  en: { h: 'The app did not open', p: 'Something went wrong. Please try again.', retry: 'Try again', home: 'Go to Today' },
} as const;

function savedLang(): keyof typeof T {
  try {
    const s = JSON.parse(localStorage.getItem('studenthub.v1') || localStorage.getItem('studygo.v1') || '{}');
    if (s.lang === 'ru' || s.lang === 'en') return s.lang;
  } catch { /* unreadable storage: the default language */ }
  return 'kk';
}

const btn = { display: 'inline-block', minHeight: 44, padding: '12px 20px', borderRadius: 12, font: 'inherit', fontWeight: 600, textDecoration: 'none', cursor: 'pointer', boxSizing: 'border-box' as const };

export default function GlobalError({ error, reset }: { error: Error & { digest?: string }; reset: () => void }) {
  // AppRoot (and its window listeners) is gone here: post the error straight to /api/client-errors
  useEffect(() => { reportClientError(renderErrorText(error)); }, [error]);
  // read once; on the server the default (this page is client-rendered after the failure, so the saved language shows at once)
  const [lang] = useState<keyof typeof T>(() => (typeof window === 'undefined' ? 'kk' : savedLang()));
  const t = T[lang];
  return (
    <html lang={lang} suppressHydrationWarning>
      <body style={{ margin: 0, background: '#FFFFFF', color: '#1D1930', font: '16px/1.5 system-ui, sans-serif' }}>
        <main style={{ maxWidth: 420, margin: '0 auto', padding: '64px 20px', textAlign: 'center' }}>
          <h1 style={{ fontSize: 22, margin: '0 0 8px' }}>{t.h}</h1>
          <p style={{ color: '#615B78', margin: '0 0 24px' }}>{t.p}</p>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
            <button type="button" onClick={reset} style={{ ...btn, background: '#5B45C9', color: '#FFFFFF', border: '1px solid #5B45C9' }}>{t.retry}</button>
            {/* a full page load: this layout is broken, so a client transition cannot be trusted */}
            {/* eslint-disable-next-line @next/next/no-html-link-for-pages */}
            <a href="/" style={{ ...btn, background: '#FFFFFF', color: '#5B45C9', border: '1px solid #D9D3E6' }}>{t.home}</a>
          </div>
        </main>
      </body>
    </html>
  );
}
