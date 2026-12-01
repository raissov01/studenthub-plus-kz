/* Every screen except the content pages with their own metadata (job, opportunity, event) and the device-local
   ones (plan, deck) and /match/<job id>. All paths are known at build time; anything else is a plain 404. */
import type { Metadata } from 'next';
import { notFound } from 'next/navigation';
import { Screen } from '@/components/Screen';
import { DOCS } from '@/lib/data/static';
import { GUIDE_CORE as GUIDES } from '@/features/journey/data/guide-core';
import { PROGRAMME_KEYS } from '@/features/doccheck/meta';
import { PROG_TYPES } from '@/features/doccheck/guide';
import { i18n } from '@/lib/format';
import { staticSlugs, viewOfPath } from '@/lib/routes';
import { screenMeta } from '@/lib/screens';
import { JsonLd } from '@/components/JsonLd';
import { siteGraph } from '@/lib/jsonld';
import { DEFAULT_DESCRIPTION, HOME_TITLE, PAGE_DESCRIPTIONS, pageMeta, robotsFor, SEO_TEXT } from '@/lib/seo';
import { defaults, UI_INIT } from '@/lib/defaults';

export function generateStaticParams() {
  return [...staticSlugs().map(slug => ({ slug })), ...DOCS.map(d => ({ slug: ['doc', d.id] })), ...GUIDES.map(g => ({ slug: ['journey', g.key] })),
    ...PROGRAMME_KEYS.map(k => ({ slug: ['prep', k] })), ...PROG_TYPES.map(t => ({ slug: ['docguide', t] }))];
}

export const dynamicParams = false;

const viewOf = (slug: string[] = []) => viewOfPath('/' + slug.map(encodeURIComponent).join('/'));

export async function generateMetadata({ params }: PageProps<'/[[...slug]]'>): Promise<Metadata> {
  const { slug } = await params;
  const v = viewOf(slug);
  if (!v) return {};
  const path = '/' + (slug || []).join('/');
  if (v === 'home') return { ...pageMeta({ title: HOME_TITLE, description: SEO_TEXT.kk.description, path: '/' }), title: { absolute: HOME_TITLE } };
  const kk = i18n('kk');
  const { title } = screenMeta(v, { I: kk, S: defaults('kk'), ui: UI_INIT });
  // allowlist: only the public pages (lib/seo.ts PUBLIC_PAGES) are indexed; every other screen (profile, account, admin,
  // device-local tools, share links ...) is noindex, so a new screen is private by default
  return { ...pageMeta({ title: `${title} — SIVA`, description: PAGE_DESCRIPTIONS[path] ?? DEFAULT_DESCRIPTION, path }), title, ...robotsFor(path) };
}

export default async function Page({ params }: PageProps<'/[[...slug]]'>) {
  const { slug } = await params;
  const v = viewOf(slug);
  if (!v) notFound();
  return <>{v === 'home' ? <JsonLd data={siteGraph()} /> : null}<Screen v={v} /></>;
}
