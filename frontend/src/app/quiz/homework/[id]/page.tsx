import type { Metadata } from 'next';
import { HomeworkReportScreen } from '@/components/quiz/homework';
type Props = { params: Promise<{ id: string }> };
export const metadata: Metadata = { title: 'SIVA', robots: { index: false, follow: false } };
export default async function Page({ params }: Props) {
  return <HomeworkReportScreen id={(await params).id} />;
}
