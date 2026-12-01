/* Structured data (schema.org JSON-LD) for the public pages. Pure functions: tested in jsonld.test.ts.
   Nothing here is invented: FAQPage is built from the questions that are on the landing page (features/landing/faq.ts),
   there are no ratings or reviews, and SIVA is described as an unofficial student-made app. */
import { absoluteUrl, BRAND_ALTERNATE_NAMES, SEO_TEXT, SITE_NAME, SITE_URL } from '@/lib/seo';

const ORG_ID = `${SITE_URL}/#organization`;
const SITE_ID = `${SITE_URL}/#website`;
const APP_ID = `${SITE_URL}/#app`;
const lv = (lang: 'kk' | 'ru' | 'en') => ({ '@language': lang, '@value': SEO_TEXT[lang].description });

/** Organization + WebSite (with the site search) + WebApplication, for «/» and /welcome */
export function siteGraph() {
  return {
    '@context': 'https://schema.org',
    '@graph': [
      {
        '@type': 'Organization', '@id': ORG_ID, name: SITE_NAME, alternateName: BRAND_ALTERNATE_NAMES, url: SITE_URL,
        logo: { '@type': 'ImageObject', url: `${SITE_URL}/icons/icon-512.png`, width: 512, height: 512 },
        description: 'Unofficial student-made app for students in Kazakhstan.',
      },
      {
        '@type': 'WebSite', '@id': SITE_ID, name: SITE_NAME, alternateName: BRAND_ALTERNATE_NAMES, url: SITE_URL,
        inLanguage: ['kk', 'ru', 'en'], publisher: { '@id': ORG_ID },
        potentialAction: { '@type': 'SearchAction', target: { '@type': 'EntryPoint', urlTemplate: `${SITE_URL}/search?q={search_term_string}` }, 'query-input': 'required name=search_term_string' },
      },
      {
        '@type': 'WebApplication', '@id': APP_ID, name: SITE_NAME, alternateName: BRAND_ALTERNATE_NAMES, url: absoluteUrl('/welcome'),
        applicationCategory: 'EducationalApplication', operatingSystem: 'Any (web browser)', browserRequirements: 'Requires JavaScript',
        inLanguage: ['kk', 'ru', 'en'], isAccessibleForFree: true, publisher: { '@id': ORG_ID },
        description: [lv('kk'), lv('ru'), lv('en')],
        audience: { '@type': 'Audience', audienceType: 'University students (pilot: Seifullin Kazakh Agro Technical University)' },
        offers: { '@type': 'Offer', price: '0', priceCurrency: 'KZT' },
      },
    ],
  };
}

/** FAQPage from [question, answer] pairs that are visible on the page */
export function faqPage(items: [string, string][], lang: 'kk' | 'ru' | 'en' = 'kk') {
  return {
    '@context': 'https://schema.org',
    '@type': 'FAQPage', inLanguage: lang,
    mainEntity: items.map(([q, a]) => ({ '@type': 'Question', name: q, acceptedAnswer: { '@type': 'Answer', text: a } })),
  };
}

/** JSON for a <script type="application/ld+json">: "<" is escaped so the data can never close the tag */
export const ldString = (data: unknown) => JSON.stringify(data).replace(/</g, '\\u003c');
