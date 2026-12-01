/* Shared metadata: site URL, the default card, per-page Open Graph / Twitter tags, the list of public (indexable)
   pages and the search-engine verification helpers. SIVA is an unofficial student-made app: nothing here may call it
   official, and the university is named only as «for students of», never with its logo. */
import type { Metadata } from 'next';

export const SITE_URL = (process.env.NEXT_PUBLIC_SITE_URL || 'https://studenthub.studywithraissov.com').replace(/\/+$/, '');
export const SITE_NAME = 'SIVA';
/** how people type the name into a search box */
export const BRAND_ALTERNATE_NAMES = ['Сива', 'Siva'];

/* Titles and descriptions in the three app languages. The prerendered HTML is Kazakh (lang="kk"); ru and en feed the
   Open Graph alternates, the JSON-LD and the trilingual block of the landing. */
export const SEO_TEXT = {
  kk: {
    title: 'SIVA (Сива) — студент көмекшісі: кесте, бағалар, гранттар',
    description: 'SIVA (Сива) — студенттер жасаған ресми емес көмекші: сабақ кестесі, бағалар (Platonus), квиз, анықтама, гранттар мен мерзімдер. ҚАТУ студенттеріне арналған, тегін.',
  },
  ru: {
    title: 'SIVA (Сива) — помощник студента: расписание, оценки, гранты',
    description: 'SIVA (Сива) — неофициальное приложение, которое делают студенты: расписание, оценки (Platonus), квиз, справки, гранты и дедлайны. Для студентов КАТУ им. Сейфуллина, бесплатно.',
  },
  en: {
    title: 'SIVA (Siva) — student assistant: timetable, grades, grants',
    description: 'SIVA (Siva) is an unofficial student-made app: timetable, grades (Platonus), quizzes, certificates, grants and deadlines. For students of Seifullin Kazakh Agro Technical University. Free.',
  },
} as const;

export const DEFAULT_TITLE = SEO_TEXT.kk.title;
export const DEFAULT_DESCRIPTION = SEO_TEXT.kk.description;
/** «/»: the app shell; its title differs from the landing's so the two pages do not compete for one snippet */
export const HOME_TITLE = 'SIVA (Сива) — студент қосымшасы: кесте, мерзімдер, жұмыс';
const OG_IMAGE = { url: '/og.png', width: 1200, height: 630, alt: 'SIVA (Сива) — студент көмекшісі' };

const clip = (s: string, n = 200) => (s.length > n ? s.slice(0, n - 1).trimEnd() + '…' : s);

/** hreflang: the app serves one URL per page and switches the language on the device, so the only honest entries are
    the Kazakh page itself and x-default (both self-references, no duplicated language URLs) */
export const langAlternates = (path: string) => ({ 'kk-KZ': path, 'x-default': path });

/** title/description plus matching og:* and twitter:* (child metadata replaces openGraph wholesale, so it is complete here) */
export function pageMeta({ title, description, path, type = 'website' }: { title: string; description: string; path: string; type?: 'website' | 'article' }): Metadata {
  const d = clip(description);
  return {
    title,
    description: d,
    alternates: { canonical: path, languages: langAlternates(path) },
    openGraph: { type, siteName: SITE_NAME, url: path, title, description: d, images: [OG_IMAGE], locale: 'kk_KZ', alternateLocale: ['ru_RU', 'en_US'] },
    twitter: { card: 'summary_large_image', title, description: d, images: [OG_IMAGE.url] },
  };
}

/** Pages that may be indexed and go into sitemap.xml: public, same for everybody, no account needed. Everything else
    (profile, account, admin, employer, share links, exam simulator ...) is noindex: see isIndexablePath. */
export const PUBLIC_PAGES: { path: string; priority: number; changeFrequency: 'daily' | 'weekly' | 'monthly' }[] = [
  { path: '/welcome', priority: 1, changeFrequency: 'weekly' },
  { path: '/', priority: 0.9, changeFrequency: 'daily' },
  { path: '/quiz', priority: 0.8, changeFrequency: 'weekly' },
  { path: '/grants', priority: 0.8, changeFrequency: 'weekly' },
  { path: '/masters', priority: 0.8, changeFrequency: 'monthly' },
  { path: '/useful', priority: 0.7, changeFrequency: 'monthly' },
  { path: '/jobs', priority: 0.7, changeFrequency: 'daily' },
  { path: '/internships', priority: 0.7, changeFrequency: 'weekly' },
  { path: '/courses', priority: 0.6, changeFrequency: 'weekly' },
  { path: '/events', priority: 0.6, changeFrequency: 'daily' },
  { path: '/discounts', priority: 0.6, changeFrequency: 'weekly' },
  { path: '/grad-internships', priority: 0.6, changeFrequency: 'monthly' },
  { path: '/opportunities', priority: 0.6, changeFrequency: 'weekly' },
  { path: '/campus-life', priority: 0.5, changeFrequency: 'weekly' },
  { path: '/materials', priority: 0.6, changeFrequency: 'monthly' },
  { path: '/map', priority: 0.5, changeFrequency: 'monthly' },
  { path: '/privacy', priority: 0.2, changeFrequency: 'monthly' },
];
/** a description of its own for each public page (kk), so no two snippets repeat; pages not listed use the default */
export const PAGE_DESCRIPTIONS: Record<string, string> = {
  '/grants': 'Гранттар мен стипендиялар: талаптары, мерзімдері және өтінім беру жолы бір тізімде. SIVA (Сива) — студенттер жасаған ресми емес қосымша.',
  '/masters': 'Шетелде магистратура: бағдарламалар, талаптар, мерзімдер және құжаттар. SIVA (Сива) студенттерге арналған ресми емес көмекші.',
  '/grad-internships': 'Шетелде тағылымдама мен тәжірибе бағдарламалары: талаптары мен мерзімдері. SIVA (Сива) — студент көмекшісі, тегін.',
  '/useful': 'Кітапхана мен оқу материалдары: кітаптар, емтиханға және IELTS-ке дайындық. SIVA (Сива) — студенттер жасаған ресми емес қосымша.',
  '/jobs': 'Студенттерге арналған жұмыс пен вакансиялар. SIVA (Сива) — студент көмекшісі, ресми емес қосымша.',
  '/internships': 'Студенттерге тағылымдама мен тәжірибеден өту мүмкіндіктері. SIVA (Сива) — студенттер жасаған ресми емес қосымша.',
  '/courses': 'Тегін курстар: тіл, IT және емтиханға дайындық. SIVA (Сива) — студент көмекшісі.',
  '/events': 'Студенттерге арналған іс-шаралар, байқаулар мен хакатондар. SIVA (Сива) — ресми емес студент қосымшасы.',
  '/discounts': 'Студенттік билетпен жеңілдіктер: қайда және қанша екені тізімде. SIVA (Сива) — студент көмекшісі.',
  '/opportunities': 'Студент мүмкіндіктері бір жерде: жұмыс, тағылымдама, гранттар, курстар мен байқаулар. SIVA (Сива) — ресми емес қосымша.',
  '/campus-life': 'Кампус өмірі: клубтар, іс-шаралар, жеңілдіктер және кампус картасы. SIVA (Сива) — студент көмекшісі.',
  '/materials': 'Оқу құралдары: емтиханға дайындық, карточкалар, тесттер және материалдар. SIVA (Сива) — студент көмекшісі.',
  '/map': 'Кампус картасы: корпустар мен аудиториялар. SIVA (Сива) — студенттер жасаған ресми емес қосымша.',
};

const PUBLIC_SET = new Set(PUBLIC_PAGES.map(p => p.path));

/** a clean, query-free path of a public page (trailing slash and case are not variants of it) */
export const isIndexablePath = (path: string) => PUBLIC_SET.has(path);

/** the `robots` metadata of a screen: nothing for a public page, noindex for every other one */
export const robotsFor = (path: string): Pick<Metadata, 'robots'> => (isIndexablePath(path) ? {} : { robots: { index: false, follow: false } });

export const absoluteUrl = (path: string) => SITE_URL + (path === '/' ? '' : path);

/* Search-engine verification. A meta tag in the static HTML is fixed when the site is built; the HTML-file methods are
   served by app/seo-verify at run time from the environment, so the codes can be added with a restart, no rebuild. */
export const verificationMeta = (env: NodeJS.ProcessEnv = process.env): Metadata['verification'] | undefined => {
  const google = (env.GSC_VERIFY || '').trim();
  const yandex = (env.YANDEX_VERIFY || '').trim();
  if (!google && !yandex) return undefined;
  return { ...(google ? { google } : {}), ...(yandex ? { yandex } : {}) };
};

/** the verification file a search engine asked for -> its body, or null when it is not the configured one.
    GSC_HTML_FILE = google1234abcd.html, YANDEX_HTML_FILE = yandex_1234abcd.html (the names the consoles give). */
export function verificationFile(name: string, env: NodeJS.ProcessEnv = process.env): string | null {
  const g = (env.GSC_HTML_FILE || '').trim();
  const y = (env.YANDEX_HTML_FILE || '').trim();
  if (g && /^google[a-z0-9]+\.html$/i.test(g) && name === g) return `google-site-verification: ${g}`;
  if (y && /^yandex_[a-z0-9]+\.html$/i.test(y) && name === y) {
    const code = y.replace(/^yandex_/i, '').replace(/\.html$/i, '');
    return `<html><head><meta http-equiv="Content-Type" content="text/html; charset=UTF-8"></head><body>Verification: ${code}</body></html>`;
  }
  return null;
}

/** IndexNow key (Yandex, Bing): the file /<key>.txt holds the key. Public by design. */
export const INDEXNOW_KEY = 'b7d1e2c94a6f4d3a8e5c0f21a9d64b73';
