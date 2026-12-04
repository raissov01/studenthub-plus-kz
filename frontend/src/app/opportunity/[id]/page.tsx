import type { Metadata } from 'next';
import { connection } from 'next/server';
import { Screen } from '@/components/Screen';
import { OppGone } from '@/components/views/common';
import { OPP_TYPES } from '@/lib/data/static';
import { getContent } from '@/lib/content';
import { pageMeta } from '@/lib/seo';

/** `unavailable`: the API did not answer (error or timeout), so whether the item is gone is unknown */
async function lookup(id: string) {
  const c = await getContent();
  if (c.source === 'unavailable') return { unavailable: true, o: null } as const;
  return { unavailable: false, o: c.opportunities.find(o => o.id === id) ?? null } as const;
}

export async function generateMetadata({ params }: PageProps<'/opportunity/[id]'>): Promise<Metadata> {
  // Content can be published after build time, including when the API was offline during build.
  await connection();
  const { id } = await params;
  const { unavailable, o } = await lookup(id);
  // the API is down: no claim either way (never «expired» or noindex for an item that may well be live)
  if (unavailable) return {};
  // gone or expired: the page says so and stays out of the index
  if (!o) return { title: 'Мерзімі өтті — SIVA', robots: { index: false, follow: false } };
  const until = o.deadline ? ` Өтінім мерзімі: ${o.deadline}.` : '';
  return pageMeta({
    title: o.title.kk,
    description: `${OPP_TYPES[o.type]?.[0] ?? ''} · ${o.org.kk}.${until} ${o.desc.kk}`,
    path: `/opportunity/${encodeURIComponent(o.id)}`,
    type: 'article',
  });
}

export default async function Page({ params }: PageProps<'/opportunity/[id]'>) {
  await connection();
  const { id } = await params;
  // unknown or expired (past deadline): a notice, not a silent redirect to an unrelated list (the item, and so its category, is
  // no longer in the feed). Only when the API really answered: if it did not, the screen loads the feed in the browser instead
  // (an «expired» notice here would be wrong, and the service worker would keep it).
  const { unavailable, o } = await lookup(id);
  if (!unavailable && !o) return <OppGone />;
  return <Screen v={`opp:${id}`} />;
}
