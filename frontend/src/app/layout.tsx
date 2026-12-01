import type { Metadata, Viewport } from 'next';
import { AppRoot } from '@/components/AppRoot';
import { landingGateScript } from '@/features/landing/gate';
import { BRAND_ALTERNATE_NAMES, DEFAULT_DESCRIPTION, DEFAULT_TITLE, SITE_NAME, SITE_URL, verificationMeta } from '@/lib/seo';
import './globals.css';
import './desktop.css';

// The root layout is static: prerendered once at build time with every tab (app/[[...slug]]). The feed is loaded
// in the browser (lib/content-client.ts), so a tap never waits for a server render. Only the pages that need
// per-item metadata (job, opportunity, event, /p/<slug>) render on the server, on their own.

export const metadata: Metadata = {
  metadataBase: new URL(SITE_URL),
  title: { default: SITE_NAME, template: '%s — SIVA' },
  description: DEFAULT_DESCRIPTION,
  applicationName: SITE_NAME,
  // the brand as people type it into a search box; the verification tags appear only when GSC_VERIFY / YANDEX_VERIFY
  // were set when the site was built (the HTML-file method needs no rebuild: app/seo-verify)
  keywords: ['SIVA', ...BRAND_ALTERNATE_NAMES, 'студент көмекшісі', 'ҚАТУ', 'Сейфуллин университеті'],
  verification: verificationMeta(),
  manifest: '/manifest.webmanifest',
  icons: {
    icon: [
      { url: '/icons/icon.svg', type: 'image/svg+xml' },
      { url: '/icons/icon-32.png', sizes: '32x32', type: 'image/png' },
      { url: '/favicon.ico', sizes: 'any' },
    ],
    apple: [{ url: '/icons/icon-180.png', sizes: '180x180' }],
  },
  openGraph: {
    type: 'website', siteName: SITE_NAME, url: '/', title: DEFAULT_TITLE, description: DEFAULT_DESCRIPTION, locale: 'kk_KZ', alternateLocale: ['ru_RU', 'en_US'],
    images: [{ url: '/og.png', width: 1200, height: 630, alt: 'SIVA (Сива) — студент көмекшісі' }],
  },
  twitter: { card: 'summary_large_image', title: DEFAULT_TITLE, description: DEFAULT_DESCRIPTION, images: ['/og.png'] },
};

export const viewport: Viewport = {
  width: 'device-width',
  initialScale: 1,
  viewportFit: 'cover',
  themeColor: '#FFFFFF',
};

/* Runs before first paint: theme and language from the saved state (incl. the old studygo.v1 key), so a dark-theme
   or Russian user does not see a flash of the defaults;
   a laptop sidebar collapsed to icons (lib/desktop.ts) stays collapsed without a jump. */
const bootScript = `try{var s=localStorage.getItem('studenthub.v1')||localStorage.getItem('studygo.v1');var d=document.documentElement;if(localStorage.getItem('studenthub.side')==='mini')d.setAttribute('data-side','mini');if(s){s=JSON.parse(s);if(s.theme==='dark'||s.theme==='light')d.setAttribute('data-theme',s.theme);if(s.lang==='ru'||s.lang==='en')d.lang=s.lang;}else{d.setAttribute('data-theme','light');}}catch(e){}`;

export default function RootLayout({ children }: LayoutProps<'/'>) {
  return (
    <html lang="kk" data-theme="light" suppressHydrationWarning>
      <head>
        <script dangerouslySetInnerHTML={{ __html: bootScript }} />
        {/* first visit on «/»: to the public landing /welcome before anything is painted (features/landing/gate.ts) */}
        <script dangerouslySetInnerHTML={{ __html: landingGateScript }} />
        <link rel="preconnect" href="https://fonts.googleapis.com" />
        <link rel="preconnect" href="https://fonts.gstatic.com" crossOrigin="" />
        {/* eslint-disable-next-line @next/next/no-page-custom-font -- kept from the legacy page (Fira Sans Extra Condensed) */}
        <link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=Fira+Sans+Extra+Condensed:wght@500;600;700&display=swap" />
      </head>
      <body>
        <AppRoot>{children}</AppRoot>
      </body>
    </html>
  );
}
