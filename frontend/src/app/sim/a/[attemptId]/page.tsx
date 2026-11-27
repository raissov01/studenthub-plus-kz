import { notFound } from 'next/navigation';
import { SimRunner } from '@/components/sim/runner';

/* The runner fills the screen without the app shell (components/AppRoot.tsx isBare). */
export default async function Page({ params }: { params: Promise<{ attemptId: string }> }) {
  const id = Number((await params).attemptId);
  if (!Number.isSafeInteger(id) || id <= 0) notFound();
  return <SimRunner attemptId={id} />;
}
