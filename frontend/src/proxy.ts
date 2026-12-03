import { NextResponse, type NextRequest } from 'next/server';
import { isKnownPath } from '@/lib/routes';

/* A path no page answers gets a real HTTP 404. The catch-all route streams its shell under loading.tsx, so the
   framework's own notFound() would already have sent 200 (a soft 404 that search engines index). The rewrite to a path
   that matches no route renders app/not-found.tsx (the same «Мұндай бет жоқ» screen, noindex) with status 404. */
export function proxy(req: NextRequest) {
  const { pathname } = req.nextUrl;
  if (isKnownPath(pathname)) return NextResponse.next();
  // the origin the client used (Host / X-Forwarded-Host): a rewrite to any other origin, even «localhost» for 127.0.0.1, is
  // proxied over the network instead of being answered inside the app
  const host = req.headers.get('x-forwarded-host') || req.headers.get('host') || req.nextUrl.host;
  const proto = req.headers.get('x-forwarded-proto') || req.nextUrl.protocol.replace(':', '');
  return NextResponse.rewrite(new URL('/_not-found-page', `${proto}://${host}`), { status: 404 });
}

// not the API, the framework's files, or anything with an extension (robots.txt, sitemap.xml, sw.js, manifest, icons)
export const config = { matcher: ['/((?!api/|_next/|.*\\..*).*)'] };
