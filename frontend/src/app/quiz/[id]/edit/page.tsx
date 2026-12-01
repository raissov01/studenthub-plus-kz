import { AccountGate } from '@/components/quiz/common';
import { QuizEditor } from '@/components/quiz/editor';
export const metadata = { robots: { index: false, follow: false } };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  return (
    <AccountGate>
      <QuizEditor id={(await params).id} />
    </AccountGate>
  );
}
