/* /wa-link#t=<token>: the one-time link the SIVA WhatsApp bot sends for connecting Platonus (docs/WA_SIGNUP.md).
   The token lives in the URL fragment (never sent to the server or a Referer); opening the page spends nothing, the
   student confirms with a button. Not indexed, not cached by referrers. */
import type { Metadata } from 'next';
import { WaLink } from '@/features/wa-link/WaLink';

export const metadata: Metadata = { title: 'WhatsApp', robots: { index: false, follow: false }, referrer: 'no-referrer' };

export default function Page() {
  return <WaLink />;
}
