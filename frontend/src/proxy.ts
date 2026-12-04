import { NextResponse, type NextRequest } from 'next/server';
import { isKnownPath } from '@/lib/routes';

/* A path no page answers gets a real HTTP 404 with noindex. The catch-all route streams its shell under loading.tsx, so
   the framework's own notFound() has already sent 200 by then (a soft 404 search engines index), and a rewrite to a
   not-found route is proxied over the network by `next start`. So the proxy answers itself: a small self-contained page
   (flat, no stylesheet or script files to load) in the language saved on the device, with the way back to «Бүгін». */
const TEXT = {
  kk: { title: 'Бет табылмады', h: 'Мұндай бет жоқ.', p: 'Сілтеме қате немесе бет жойылған.', home: 'Басты бетке' },
  ru: { title: 'Страница не найдена', h: 'Такой страницы нет.', p: 'Ссылка неверна или страница удалена.', home: 'На главную' },
  en: { title: 'Page not found', h: 'There is no such page.', p: 'The link is wrong or the page was removed.', home: 'Go to the home page' },
} as const;

const PAGE = `<!DOCTYPE html>
<html lang="kk"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex, nofollow"><title>${TEXT.kk.title} — SIVA</title>
<style>
:root{color-scheme:light dark;--bg:#FFFFFF;--text:#1D1930;--muted:#615B78;--primary:#5B45C9;--line:#D9D3E6}
@media (prefers-color-scheme:dark){:root{--bg:#14111D;--text:#EDE9F7;--muted:#ABA4C2;--primary:#BBA9FF;--line:#4A4163}}
html[data-theme=light]{--bg:#FFFFFF;--text:#1D1930;--muted:#615B78;--primary:#5B45C9;--line:#D9D3E6}
html[data-theme=dark]{--bg:#14111D;--text:#EDE9F7;--muted:#ABA4C2;--primary:#BBA9FF;--line:#4A4163}
body{margin:0;background:var(--bg);color:var(--text);font:16px/1.5 system-ui,sans-serif}
main{max-width:420px;margin:0 auto;padding:72px 20px;text-align:center}
h1{font-size:22px;margin:0 0 8px}p{color:var(--muted);margin:0 0 24px}
a{display:inline-block;min-height:44px;box-sizing:border-box;padding:10px 22px;border:1px solid var(--primary);border-radius:12px;color:var(--primary);font-weight:600;text-decoration:none}
a:focus-visible{outline:2px solid var(--primary);outline-offset:2px}
</style></head>
<body><main id="main"><h1 id="nfH">${TEXT.kk.h}</h1><p id="nfP">${TEXT.kk.p}</p><a id="nfA" href="/">${TEXT.kk.home}</a></main>
<script>try{var T=${JSON.stringify(TEXT)},l='kk',s=localStorage.getItem('studenthub.v1')||localStorage.getItem('studygo.v1'),d=document.documentElement;
if(s){s=JSON.parse(s);if(s.lang==='ru'||s.lang==='en')l=s.lang;if(s.theme==='dark'||s.theme==='light')d.setAttribute('data-theme',s.theme)}
else if(/^ru/i.test(navigator.language))l='ru';else if(/^en/i.test(navigator.language))l='en';
var t=T[l];d.lang=l;document.title=t.title+' \\u2014 SIVA';document.getElementById('nfH').textContent=t.h;document.getElementById('nfP').textContent=t.p;document.getElementById('nfA').textContent=t.home}catch(e){}</script>
</body></html>`;

export function proxy(req: NextRequest) {
  if (isKnownPath(req.nextUrl.pathname)) return NextResponse.next();
  return new NextResponse(req.method === 'HEAD' ? null : PAGE, {
    status: 404,
    headers: { 'content-type': 'text/html; charset=utf-8', 'cache-control': 'no-store', 'x-robots-tag': 'noindex, nofollow' },
  });
}

// not the API, the framework's files, or anything with an extension (robots.txt, sitemap.xml, sw.js, manifest, icons)
export const config = { matcher: ['/((?!api(?:/|$)|_next/|.*\\..*).*)'] };
