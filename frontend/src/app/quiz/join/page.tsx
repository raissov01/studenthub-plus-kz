import { QuizJoin } from '@/components/quiz/live';
export const metadata = { robots: { index: false, follow: false } };
export default async function Page({ searchParams }: { searchParams: Promise<{ code?: string }> }) {
  return <QuizJoin initialCode={(await searchParams).code} />;
}
