import type { Metadata } from 'next';
import type { ReactNode } from 'react';
import { SimGate } from '@/components/sim/common';
import '@/components/sim/sim.css';

/* Exam simulators (FEATURE_EXAMSIM, docs/exam-sim.md). Static like the rest of the app: the switch is read in the
   browser from /api/config (SimGate shows «not found» while it is off), and every /api/exam route answers 404 then. */
export const metadata: Metadata = {
  title: 'Емтихан симуляторлары',
  robots: { index: false, follow: false },
};

export default function Layout({ children }: { children: ReactNode }) {
  return <SimGate>{children}</SimGate>;
}
