/* /welcome: the public landing (features/landing). Static and indexable: no cookies(), headers() or request-time data;
   the numbers come from the repo's data at build time (features/landing/stats.ts). Language follows the device on the
   client; the prerendered HTML is Kazakh. */
import type { Metadata } from 'next';
import { JsonLd } from '@/components/JsonLd';
import { FAQ } from '@/features/landing/faq';
import { Landing } from '@/features/landing/Landing';
import { landingStats } from '@/features/landing/stats';
import { faqPage, siteGraph } from '@/lib/jsonld';
import { pageMeta, SEO_TEXT } from '@/lib/seo';

export const metadata: Metadata = { ...pageMeta({ title: SEO_TEXT.kk.title, description: SEO_TEXT.kk.description, path: '/welcome' }), title: { absolute: SEO_TEXT.kk.title } };

export default function WelcomePage() {
  return (
    <>
      <JsonLd data={siteGraph()} />
      <JsonLd data={faqPage(FAQ.map(([qk, , ak]) => [qk, ak] as [string, string]))} />
      <Landing stats={landingStats()} />
    </>
  );
}
