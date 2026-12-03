import { NextResponse, type NextRequest } from 'next/server';
import { isKnownPath } from '@/lib/routes';

/* A path no page answers gets a real HTTP 404. The catch-all route streams its shell under loading.tsx, so the
   framework's own notFound() would already have sent 200 (a soft 404 that search engines index). The rewrite to a path
   that matches no route renders app/not-found.tsx (the same «Мұндай бет жоқ» screen, noindex) with status 404. */
export function proxy(req: NextRequest) {
  const { pathname } = req.nextUrl;
  if (isKnownPath(pathname)) return NextResponse.next();
  // the request's own URL with another path: only a destination on the request's own origin is answered inside the app
  const url = req.nextUrl.clone();
  url.pathname = '/not-found-page';
  return NextResponse.rewrite(url, { status: 404 });
}

// not the API, the framework's files, or anything with an extension (robots.txt, sitemap.xml, sw.js, manifest, icons)
export const config = { matcher: ['/((?!api/|_next/|.*\\..*).*)'] };
