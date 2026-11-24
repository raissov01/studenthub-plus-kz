/* The in-app reader for a library book (FEATURE_READER, docs/READER.md). The book id comes from the static catalogue
   (lib/data/files-swr); the reader itself is a lazy chunk (features/reader). Rendered on demand, like /deck/<id>. */
import { Screen } from '@/components/Screen';

export const metadata = { robots: { index: false } };

export default async function Page({ params }: PageProps<'/read/[id]'>) {
  const { id } = await params;
  return <Screen v={`read:${/^\d{1,12}$/.test(id) ? id : '0'}`} />;
}
