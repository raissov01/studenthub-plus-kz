'use client';
import type { ReactNode } from 'react';
import { usePathname } from 'next/navigation';
import { ClientErrorReporter } from '@/components/ClientErrorReporter';
import { AppProvider } from '@/components/app';
import { Shell } from '@/components/Shell';
import { ConfigRetryBanner, PwaRegister } from '@/components/Pwa';

/** the public landing /welcome: its own page frame (features/landing), no app chrome, no onboarding */
const isLanding = (path: string | null) => path === '/welcome' || path === '/welcome/';

export function AppRoot({ children }: { children: ReactNode }) {
  const pathname = usePathname();
  // Public portfolios and the exam runner have their own page frames.
  const bareExam = /^\/sim\/a\/\d+\/?$/.test(pathname ?? '');
  const bare = bareExam || pathname?.startsWith('/p/') || pathname === '/wa-link' || pathname === '/wa-link/';
  return (
    <AppProvider>
      <PwaRegister />
      <ClientErrorReporter />
      {isLanding(pathname) ? children : bare ? (
        <main id="main" className="bare">{bareExam && <ConfigRetryBanner />}{children}</main>
      ) : <Shell>{children}</Shell>}
    </AppProvider>
  );
}
