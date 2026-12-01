import { ldString } from '@/lib/jsonld';

/** one JSON-LD block, rendered on the server (visible without JavaScript) */
export function JsonLd({ data }: { data: unknown }) {
  return <script type="application/ld+json" dangerouslySetInnerHTML={{ __html: ldString(data) }} />;
}
