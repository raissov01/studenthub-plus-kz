import { QuizGame } from '@/components/quiz/game';
export const metadata = { robots: { index: false, follow: false } };
export default async function Page({ params, searchParams }: { params: Promise<{ id: string }>; searchParams: Promise<{ share?: string }> }) {
  const [p, s] = await Promise.all([params, searchParams]);
  return <QuizGame key={p.id} id={p.id} share={s.share} />;
}
