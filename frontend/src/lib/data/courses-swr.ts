/* Free courses from the owner's Telegram channel «study with raissov» (t.me/studywithme_r): only courses with a direct link
   (affiliate redirect links are left out). Dedupe against COURSES by URL happens in lib/data/static.ts. */
import type { Course } from '@/lib/types';

export const COURSES_SWR: Course[] = [
  { id: 'sw1', title: { kk: 'Әлеуметтік-эмоционалды оқытуға кіріспе (SEL)', ru: 'Введение в социально-эмоциональное обучение (SEL)', en: 'Introduction to Social and Emotional Learning (SEL)' },
    platform: 'CASEL', url: 'https://leadingschoolwidesel.casel.org/courses/take/intro-to-sel/downloads/34164593-welcome', weeks: 3, cert: 'free', spec: ['all'], skills: ['comm'] },
  { id: 'sw2', title: { kk: 'Құндылықтарға негізделген білім беру', ru: 'Образование, основанное на ценностях', en: 'Values-based Education' },
    platform: 'Articulate Rise', url: 'https://rise.articulate.com/share/MWJCUT5EqmPH6rvFFO1_wvA4e9mVkzMM#/', weeks: 2, cert: 'free', spec: ['all'], skills: [] },
];
