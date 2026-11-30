import { QuizGame } from '@/components/quiz/game';
export const metadata = { robots: { index: false, follow: false } };
export default async function Page({ params }: { params: Promise<{code: string}> }) {
  const {code} = await params;
  return <QuizGame id="0" guest={code} />;
}
