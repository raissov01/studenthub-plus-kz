'use client';
import type { ReactNode } from 'react';
import { usePathname } from 'next/navigation';
import { ClientErrorReporter } from '@/components/ClientErrorReporter';
import { AppProvider } from '@/components/app';
import { Shell } from '@/components/Shell';
import { PwaRegister } from '@/components/Pwa';

/** pages shown to people outside the app (the public portfolio /p/<slug>): server-rendered, no app chrome, no onboarding;
    and the exam simulator's test runner /sim/a/<id>, which has its own exam chrome (components/sim/runner.tsx) */
const isBare = (path: string | null) => !!path && (/^\/p\//.test(path) || /^\/sim\/a\/\d+\/?$/.test(path));

/** the public landing /welcome: its own page frame (features/landing), no app chrome, no onboarding */
const isLanding = (path: string | null) => path === '/welcome' || path === '/welcome/';

export function AppRoot({ children }: { children: ReactNode }) {
  const pathname = usePathname();
  return (
    <AppProvider>
      <PwaRegister />
      <ClientErrorReporter />
      {isLanding(pathname) ? children : isBare(pathname) ? <main id="main" className="bare">{children}</main> : <Shell>{children}</Shell>}
    </AppProvider>
  );
}
