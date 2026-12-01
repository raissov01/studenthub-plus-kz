import type { MetadataRoute } from 'next';
import { absoluteUrl, langAlternates, PUBLIC_PAGES } from '@/lib/seo';

/* Only the public pages (lib/seo.ts PUBLIC_PAGES): canonical URLs, no trailing slash, no query. hreflang lists the page
   itself, since the app has one URL per page and switches the language on the device. */
export default function sitemap(): MetadataRoute.Sitemap {
  return PUBLIC_PAGES.map(p => {
    const url = absoluteUrl(p.path);
    const langs = langAlternates(p.path);
    return {
      url, changeFrequency: p.changeFrequency, priority: p.priority,
      alternates: { languages: Object.fromEntries(Object.keys(langs).map(l => [l, url])) },
    };
  });
}
