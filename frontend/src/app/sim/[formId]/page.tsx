import { notFound } from 'next/navigation';
import { SimIntro } from '@/components/sim/intro';

export default async function Page({ params }: { params: Promise<{ formId: string }> }) {
  const id = Number((await params).formId);
  if (!Number.isSafeInteger(id) || id <= 0) notFound();
  return <SimIntro formId={id} />;
}
