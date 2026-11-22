/* /welcome: the public landing (features/landing). Static and indexable: no cookies(), headers() or request-time data;
   the numbers come from the repo's data at build time (features/landing/stats.ts). Language follows the device on the
   client; the prerendered HTML is Kazakh. */
import type { Metadata } from 'next';
import { Landing } from '@/features/landing/Landing';
import { landingStats } from '@/features/landing/stats';
import { pageMeta } from '@/lib/seo';

const TITLE = 'SIVA — студенттерге арналған ресми емес қосымша';
const DESCRIPTION = 'Студенттер жасаған ресми емес қосымша: сабақ кестесі, мерзімдер, GPA, гранттар мен стипендиялар, шетелде оқу, тегін курстар, клубтар, жеңілдіктер және оқу материалдары. Тегін. Қазір пилот: С. Сейфуллин атындағы ҚАТУ.';

export const metadata: Metadata = { ...pageMeta({ title: TITLE, description: DESCRIPTION, path: '/welcome' }), title: { absolute: TITLE } };

export default function WelcomePage() {
  return <Landing stats={landingStats()} />;
}
