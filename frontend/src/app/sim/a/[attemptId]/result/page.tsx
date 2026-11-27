import { notFound } from 'next/navigation';
import { SimResult } from '@/components/sim/results';

export default async function Page({ params }: { params: Promise<{ attemptId: string }> }) {
  const id = Number((await params).attemptId);
  if (!Number.isSafeInteger(id) || id <= 0) notFound();
  return <SimResult attemptId={id} />;
}
