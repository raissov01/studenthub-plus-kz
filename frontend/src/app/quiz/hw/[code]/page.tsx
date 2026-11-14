import type { Metadata } from 'next';
import { HomeworkScreen } from '@/components/quiz/homework';
type Props = { params: Promise<{ code: string }> };
// a homework link is private to its students: no title in the metadata, never indexed
export const metadata: Metadata = { title: 'SIVA', robots: { index: false, follow: false } };
export default async function Page({ params }: Props) {
  return <HomeworkScreen code={(await params).code} />;
}
