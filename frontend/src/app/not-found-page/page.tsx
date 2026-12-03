import { notFound } from 'next/navigation';

/* Not a page anyone links to: src/proxy.ts rewrites every path no page answers to this one. A route of its own (not
   under the catch-all, which streams its shell under loading.tsx and so has sent 200 before it can say 404) answers
   with the real HTTP 404 and renders app/not-found.tsx, with its noindex. */
export const dynamic = 'force-dynamic';

export default function NotFoundRoute() {
  notFound();
}
