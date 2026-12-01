import { QuizPlayer } from '@/components/quiz/live';
export const metadata = { robots: { index: false, follow: false } };
export default async function Page({ params }: { params: Promise<{ code: string }> }) {
  return <QuizPlayer code={(await params).code} />;
}
