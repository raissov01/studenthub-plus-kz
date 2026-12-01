import { AccountGate } from '@/components/quiz/common';
import { QuizEditor } from '@/components/quiz/editor';
export const metadata = { robots: { index: false, follow: false } };
export default async function Page({ searchParams }: { searchParams: Promise<{ notes?: string; import?: string; ready?: string }> }) {
  const query = await searchParams;
  return (
    <AccountGate>
      <QuizEditor notes={query.notes === '1'} importCode={query.import || ''} ready={query.ready === '1'} />
    </AccountGate>
  );
}
