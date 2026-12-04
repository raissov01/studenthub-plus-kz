import type { MetadataRoute } from 'next';
import { SITE_URL } from '@/lib/seo';

/* Everything is crawlable except the API, the licensed library files (/files/, signed-in only and X-Robots-Tag: noindex at
   the edge Caddy, docs/READER.md) and the account / staff / share-link areas, which are also noindex
   (lib/seo.ts isIndexablePath, per-page metadata). AI search crawlers follow the same rules as any other bot. */
export default function robots(): MetadataRoute.Robots {
  return {
    rules: [{ userAgent: '*', allow: '/', disallow: ['/api/', '/files/', '/admin', '/employer', '/organize', '/wa-link', '/sim', '/seo-verify'] }],
    sitemap: `${SITE_URL}/sitemap.xml`,
    host: SITE_URL,
  };
}
