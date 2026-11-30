import { AccountGate } from '@/components/quiz/common';
import { QuizEditor } from '@/components/quiz/editor';
export default async function Page({ searchParams }: { searchParams: Promise<{ notes?: string; import?: string }> }) {
  const query = await searchParams;
  return (
    <AccountGate>
      <QuizEditor notes={query.notes === '1'} importCode={query.import || ''} />
    </AccountGate>
  );
}
