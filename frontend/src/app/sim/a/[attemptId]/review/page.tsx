import { notFound } from 'next/navigation';
import { SimReview } from '@/components/sim/review';

export default async function Page({ params }: { params: Promise<{ attemptId: string }> }) {
  const id = Number((await params).attemptId);
  if (!Number.isSafeInteger(id) || id <= 0) notFound();
  return <SimReview attemptId={id} />;
}
