import type { Metadata } from 'next';
import { connection } from 'next/server';
import { Screen } from '@/components/Screen';
import { OppGone } from '@/components/views/common';
import { OPP_TYPES } from '@/lib/data/static';
import { getOpportunity } from '@/lib/content';
import { pageMeta } from '@/lib/seo';

export async function generateMetadata({ params }: PageProps<'/opportunity/[id]'>): Promise<Metadata> {
  // Content can be published after build time, including when the API was offline during build.
  await connection();
  const { id } = await params;
  const o = await getOpportunity(id);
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
  // no longer in the feed)
  if (!(await getOpportunity(id))) return <OppGone />;
  return <Screen v={`opp:${id}`} />;
}
