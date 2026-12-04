import type { Metadata } from 'next';
import { NotFound } from '@/components/views/common';

// the framework answers an unknown path after the shell has streamed (HTTP 200), so the page itself must say noindex
export const metadata: Metadata = { title: 'Бет табылмады — SIVA', robots: { index: false, follow: false } };

/* Unknown paths (and routes of features not built yet, e.g. /employer) get the app's neutral «Мұндай бет жоқ»
   screen inside the normal frame instead of the bare framework 404. */
export default function NotFoundPage() {
  return <NotFound />;
}
