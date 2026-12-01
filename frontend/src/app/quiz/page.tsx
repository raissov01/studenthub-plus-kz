import type { Metadata } from 'next';
import { QuizCatalog } from '@/components/quiz/catalog';
import { pageMeta } from '@/lib/seo';

const TITLE = 'Квиз — SIVA (Сива)';
export const metadata: Metadata = { ...pageMeta({
  title: TITLE,
  description: 'SIVA квизі: емтиханға дайындық тесттері, өз квизіңді жасау және достармен бірге ойнау. Студенттер жасаған ресми емес қосымша, тегін.',
  path: '/quiz',
}), title: { absolute: TITLE } };

export default async function Page({ searchParams }: { searchParams: Promise<{ tab?: string }> }) {
  return <QuizCatalog initialTab={(await searchParams).tab} />;
}
